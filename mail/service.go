package mail

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QTTQ/nano-masterai/inventory"
)

var (
	// ErrMailNotFound 表示邮件不存在。
	ErrMailNotFound = errors.New("mail not found")
	// ErrMailAlreadyClaimed 表示附件已经领取过。
	ErrMailAlreadyClaimed = errors.New("mail attachments already claimed")
	// ErrMailHasUnclaimedAttachments 表示该邮件仍有未领取附件，不能直接删除。
	ErrMailHasUnclaimedAttachments = errors.New("mail has unclaimed attachments")
	// ErrMailTemplateNotFound 表示指定邮件模板不存在。
	ErrMailTemplateNotFound = errors.New("mail template not found")
	// ErrInvalidMailTemplate 表示邮件模板配置不合法。
	ErrInvalidMailTemplate = errors.New("invalid mail template")
)

// Message 表示一封玩家邮件。
type Message struct {
	TemplateID  string                `json:"templateId,omitempty"`
	ID          string                `json:"id"`
	Subject     string                `json:"subject"`
	Body        string                `json:"body"`
	Attachments []inventory.ItemStack `json:"attachments,omitempty"`
	SentAt      time.Time             `json:"sentAt"`
	ExpiresAt   time.Time             `json:"expiresAt,omitempty"`
	ReadAt      time.Time             `json:"readAt,omitempty"`
	ClaimedAt   time.Time             `json:"claimedAt,omitempty"`
}

// Template 表示一份可复用的邮件模板。
// 这里采用轻量字符串占位方案，既能覆盖欢迎信、补偿信、活动信，又不会把框架绑死在某种脚本系统上。
type Template struct {
	ID              string                `json:"id"`
	SubjectTemplate string                `json:"subjectTemplate"`
	BodyTemplate    string                `json:"bodyTemplate"`
	Attachments     []inventory.ItemStack `json:"attachments,omitempty"`
	ExpiresAfter    time.Duration         `json:"expiresAfter,omitempty"`
}

// TemplateData 表示模板渲染时使用的简单键值参数。
type TemplateData map[string]string

// InboxQuery 表示一次信箱查询的轻量过滤条件。
// 该模型只保留客户端和管理面板最常用的开关，避免把框架耦合到复杂搜索 DSL。
type InboxQuery struct {
	UnreadOnly         bool `json:"unreadOnly,omitempty"`
	UnclaimedOnly      bool `json:"unclaimedOnly,omitempty"`
	HasAttachmentsOnly bool `json:"hasAttachmentsOnly,omitempty"`
	IncludeExpired     bool `json:"includeExpired,omitempty"`
}

// ClaimAllResult 表示一次一键领取的聚合结果。
type ClaimAllResult struct {
	MailIDs     []string              `json:"mailIds"`
	Attachments []inventory.ItemStack `json:"attachments"`
}

// Notifier 表示在线通知出口。
// 邮件系统不直接依赖具体连接实现，而是通过这个接口回推在线事件。
type Notifier interface {
	NotifyPlayer(playerID, eventType string, payload interface{}) error
}

// Repository 定义邮件服务的仓储替换点。
// 业务方可以把信箱内容映射到数据库、对象存储或其他持久化介质。
type Repository interface {
	Inbox(playerID string) ([]Message, error)
	SaveInbox(playerID string, inbox []Message) error
}

// TemplateRepository 定义邮件模板目录的可选仓储接口。
// 模板目录是全局数据，不跟随单个玩家信箱存取，因此单独拆出这个可选扩展点。
type TemplateRepository interface {
	LoadTemplates() ([]Template, error)
	SaveTemplates(templates []Template) error
}

// Service 提供玩家邮件的通用内存实现。
// 它负责投递、已读和附件领取，业务侧可以继续在外层封装模板、运营规则和持久化。
type Service struct {
	mu              sync.RWMutex
	inboxes         map[string][]Message
	loaded          map[string]bool
	templates       map[string]Template
	templatesLoaded bool
	nextID          atomic.Uint64
	inv             *inventory.Service
	notifier        Notifier
	repo            Repository
}

// New 创建邮件服务。
func New(inv *inventory.Service, notifier Notifier) *Service {
	return NewWithRepository(inv, notifier, nil)
}

// NewWithRepository 创建带仓储挂点的邮件服务。
func NewWithRepository(inv *inventory.Service, notifier Notifier, repo Repository) *Service {
	return &Service{
		inboxes:   map[string][]Message{},
		loaded:    map[string]bool{},
		templates: map[string]Template{},
		inv:       inv,
		notifier:  notifier,
		repo:      repo,
	}
}

// SendToPlayer 向指定玩家投递一封邮件。
func (s *Service) SendToPlayer(playerID string, message Message) (Message, error) {
	if playerID == "" {
		return Message{}, errors.New("player id is required")
	}

	msg := message
	if msg.ID == "" {
		msg.ID = fmt.Sprintf("mail-%d", s.nextID.Add(1))
	}
	if msg.SentAt.IsZero() {
		msg.SentAt = time.Now()
	}

	s.mu.Lock()
	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		s.mu.Unlock()
		return Message{}, err
	}
	s.inboxes[playerID] = append(s.inboxes[playerID], msg)
	if err := s.saveInboxLocked(playerID); err != nil {
		s.mu.Unlock()
		return Message{}, err
	}
	s.mu.Unlock()

	if s.notifier != nil {
		_ = s.notifier.NotifyPlayer(playerID, "mail_received", msg)
	}
	return msg, nil
}

// SendTemplateToPlayer 渲染一份模板邮件并投递给指定玩家。
// 模板渲染故意保持为简单占位替换，这样业务既容易上手，也能在外层自行接入更复杂的文案系统。
func (s *Service) SendTemplateToPlayer(playerID string, template Template, data TemplateData) (Message, error) {
	message := Message{
		TemplateID:  template.ID,
		Subject:     renderTemplate(template.SubjectTemplate, data),
		Body:        renderTemplate(template.BodyTemplate, data),
		Attachments: cloneStacks(template.Attachments),
	}
	if template.ExpiresAfter > 0 {
		message.ExpiresAt = time.Now().Add(template.ExpiresAfter)
	}
	return s.SendToPlayer(playerID, message)
}

// SendTemplateByID 按模板 ID 渲染并投递一封邮件。
// 这个入口面向运行时和业务层的常见用法：先维护模板目录，再按模板 ID 直接发信。
func (s *Service) SendTemplateByID(playerID, templateID string, data TemplateData) (Message, error) {
	template, ok := s.GetTemplate(templateID)
	if !ok {
		return Message{}, ErrMailTemplateNotFound
	}
	return s.SendTemplateToPlayer(playerID, template, data)
}

// SendBatchToPlayers 向多个玩家批量投递同一封邮件。
// 这里会按传入顺序稳定去重，适合活动公告、补偿发放和运营批量通知。
func (s *Service) SendBatchToPlayers(playerIDs []string, message Message) ([]Message, error) {
	seen := make(map[string]struct{}, len(playerIDs))
	sent := make([]Message, 0, len(playerIDs))
	for _, playerID := range playerIDs {
		if playerID == "" {
			continue
		}
		if _, ok := seen[playerID]; ok {
			continue
		}
		seen[playerID] = struct{}{}
		msg, err := s.SendToPlayer(playerID, cloneMessage(message))
		if err != nil {
			return sent, err
		}
		sent = append(sent, msg)
	}
	return sent, nil
}

// SetTemplate 设置或覆盖一份邮件模板。
// 模板目录保持为轻量全局字典，适合欢迎信、补偿信、活动信这类通用邮件入口。
func (s *Service) SetTemplate(template Template) error {
	if template.ID == "" {
		return ErrInvalidMailTemplate
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureTemplatesLoadedLocked(); err != nil {
		return err
	}
	s.templates[template.ID] = cloneTemplate(template)
	return s.saveTemplatesLocked()
}

// GetTemplate 返回指定模板的当前快照。
func (s *Service) GetTemplate(templateID string) (Template, bool) {
	if templateID == "" {
		return Template{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureTemplatesLoadedLocked(); err != nil {
		return Template{}, false
	}
	template, ok := s.templates[templateID]
	if !ok {
		return Template{}, false
	}
	return cloneTemplate(template), true
}

// Templates 返回当前模板目录快照。
func (s *Service) Templates() []Template {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureTemplatesLoadedLocked()
	templates := make([]Template, 0, len(s.templates))
	for _, template := range s.templates {
		templates = append(templates, cloneTemplate(template))
	}
	sort.Slice(templates, func(i, j int) bool {
		return templates[i].ID < templates[j].ID
	})
	return templates
}

// DeleteTemplate 删除一份模板。
func (s *Service) DeleteTemplate(templateID string) bool {
	if templateID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureTemplatesLoadedLocked(); err != nil {
		return false
	}
	if _, ok := s.templates[templateID]; !ok {
		return false
	}
	delete(s.templates, templateID)
	_ = s.saveTemplatesLocked()
	return true
}

// Inbox 返回玩家当前信箱快照。
func (s *Service) Inbox(playerID string) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureInboxLoadedLocked(playerID)
	inbox := s.inboxes[playerID]
	out := make([]Message, 0, len(inbox))
	for _, msg := range inbox {
		out = append(out, cloneMessage(msg))
	}
	return out
}

// List 返回按条件过滤后的信箱快照。
func (s *Service) List(playerID string, query InboxQuery) []Message {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureInboxLoadedLocked(playerID)
	inbox := s.inboxes[playerID]
	out := make([]Message, 0, len(inbox))
	now := time.Now()
	for _, msg := range inbox {
		if !matchesInboxQuery(msg, query, now) {
			continue
		}
		out = append(out, cloneMessage(msg))
	}
	return out
}

// MarkRead 把指定邮件标记为已读。
func (s *Service) MarkRead(playerID, mailID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		return err
	}
	msg, ok := s.findMessageLocked(playerID, mailID)
	if !ok {
		return ErrMailNotFound
	}
	if msg.ReadAt.IsZero() {
		msg.ReadAt = time.Now()
	}
	return s.saveInboxLocked(playerID)
}

// MarkAllRead 批量把一个玩家当前未读邮件标记为已读。
// 返回值表示这次实际从“未读”切换到“已读”的邮件数量，方便上层做角标刷新或埋点统计。
func (s *Service) MarkAllRead(playerID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		return 0, err
	}
	inbox := s.inboxes[playerID]
	if len(inbox) == 0 {
		return 0, nil
	}
	now := time.Now()
	updated := 0
	for i := range inbox {
		if !inbox[i].ReadAt.IsZero() {
			continue
		}
		inbox[i].ReadAt = now
		updated++
	}
	if updated == 0 {
		return 0, nil
	}
	return updated, s.saveInboxLocked(playerID)
}

// Delete 删除一封邮件。
// 为避免玩家误删仍有奖励的信件，这里只允许删除无附件邮件或附件已经领取完的邮件。
func (s *Service) Delete(playerID, mailID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		return err
	}
	index := s.findMessageIndexLocked(playerID, mailID)
	if index < 0 {
		return ErrMailNotFound
	}
	msg := s.inboxes[playerID][index]
	if len(msg.Attachments) > 0 && msg.ClaimedAt.IsZero() {
		return ErrMailHasUnclaimedAttachments
	}
	inbox := s.inboxes[playerID]
	s.inboxes[playerID] = append(inbox[:index], inbox[index+1:]...)
	return s.saveInboxLocked(playerID)
}

// ClaimAttachments 领取指定邮件的附件。
func (s *Service) ClaimAttachments(playerID, mailID string) ([]inventory.ItemStack, error) {
	s.mu.Lock()
	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	msg, ok := s.findMessageLocked(playerID, mailID)
	if !ok {
		s.mu.Unlock()
		return nil, ErrMailNotFound
	}
	if !msg.ClaimedAt.IsZero() {
		s.mu.Unlock()
		return nil, ErrMailAlreadyClaimed
	}
	attachments := cloneStacks(msg.Attachments)
	if msg.ReadAt.IsZero() {
		msg.ReadAt = time.Now()
	}
	msg.ClaimedAt = time.Now()
	if err := s.saveInboxLocked(playerID); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Unlock()

	if s.inv != nil && len(attachments) > 0 {
		if err := s.inv.ApplyStacks(playerID, attachments); err != nil {
			return nil, err
		}
	}
	if s.notifier != nil {
		_ = s.notifier.NotifyPlayer(playerID, "mail_claimed", map[string]interface{}{
			"mailId":      mailID,
			"attachments": attachments,
		})
	}
	return attachments, nil
}

// ClaimAllAttachments 一次性领取一个玩家当前所有可领取邮件的附件。
// 这个入口适合常见的“一键领取”按钮，调用方不需要自己循环逐封领取。
func (s *Service) ClaimAllAttachments(playerID string) (ClaimAllResult, error) {
	s.mu.Lock()
	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		s.mu.Unlock()
		return ClaimAllResult{}, err
	}
	inbox := s.inboxes[playerID]
	if len(inbox) == 0 {
		s.mu.Unlock()
		return ClaimAllResult{}, nil
	}

	now := time.Now()
	result := ClaimAllResult{
		MailIDs:     make([]string, 0),
		Attachments: make([]inventory.ItemStack, 0),
	}
	updated := false
	for i := range inbox {
		msg := &inbox[i]
		if len(msg.Attachments) == 0 || !msg.ClaimedAt.IsZero() {
			continue
		}
		if msg.ReadAt.IsZero() {
			msg.ReadAt = now
		}
		msg.ClaimedAt = now
		result.MailIDs = append(result.MailIDs, msg.ID)
		result.Attachments = append(result.Attachments, cloneStacks(msg.Attachments)...)
		updated = true
	}
	if !updated {
		s.mu.Unlock()
		return ClaimAllResult{}, nil
	}
	if err := s.saveInboxLocked(playerID); err != nil {
		s.mu.Unlock()
		return ClaimAllResult{}, err
	}
	s.mu.Unlock()

	if s.inv != nil && len(result.Attachments) > 0 {
		if err := s.inv.ApplyStacks(playerID, result.Attachments); err != nil {
			return ClaimAllResult{}, err
		}
	}
	if s.notifier != nil {
		_ = s.notifier.NotifyPlayer(playerID, "mail_claimed_all", map[string]interface{}{
			"mailIds":     append([]string(nil), result.MailIDs...),
			"attachments": cloneStacks(result.Attachments),
		})
	}
	result.MailIDs = append([]string(nil), result.MailIDs...)
	result.Attachments = cloneStacks(result.Attachments)
	return result, nil
}

// ExpireInbox 清理一个玩家已经过期的邮件。
// 该入口不自带后台循环，便于业务按登录、定时任务或运维脚本显式推进邮件过期治理。
func (s *Service) ExpireInbox(playerID string, now time.Time) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureInboxLoadedLocked(playerID); err != nil {
		return nil, err
	}
	inbox := s.inboxes[playerID]
	if len(inbox) == 0 {
		return nil, nil
	}
	kept := make([]Message, 0, len(inbox))
	expired := make([]Message, 0)
	for _, msg := range inbox {
		if !msg.ExpiresAt.IsZero() && !now.Before(msg.ExpiresAt) {
			expired = append(expired, cloneMessage(msg))
			continue
		}
		kept = append(kept, msg)
	}
	if len(expired) == 0 {
		return nil, nil
	}
	s.inboxes[playerID] = kept
	if err := s.saveInboxLocked(playerID); err != nil {
		return nil, err
	}
	return expired, nil
}

func (s *Service) ensureInboxLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	s.loaded[playerID] = true
	if s.repo == nil {
		return nil
	}

	inbox, err := s.repo.Inbox(playerID)
	if err != nil {
		return err
	}
	out := make([]Message, 0, len(inbox))
	for _, msg := range inbox {
		out = append(out, cloneMessage(msg))
	}
	s.inboxes[playerID] = out
	return nil
}

func (s *Service) ensureTemplatesLoadedLocked() error {
	if s.templatesLoaded {
		return nil
	}
	repo, ok := s.repo.(TemplateRepository)
	if !ok {
		s.templatesLoaded = true
		s.templates = map[string]Template{}
		return nil
	}
	templates, err := repo.LoadTemplates()
	if err != nil {
		return err
	}
	s.templates = map[string]Template{}
	for _, template := range templates {
		if template.ID == "" {
			continue
		}
		s.templates[template.ID] = cloneTemplate(template)
	}
	s.templatesLoaded = true
	return nil
}

func (s *Service) saveInboxLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	inbox := s.inboxes[playerID]
	out := make([]Message, 0, len(inbox))
	for _, msg := range inbox {
		out = append(out, cloneMessage(msg))
	}
	return s.repo.SaveInbox(playerID, out)
}

func (s *Service) saveTemplatesLocked() error {
	repo, ok := s.repo.(TemplateRepository)
	if !ok {
		return nil
	}
	templates := make([]Template, 0, len(s.templates))
	for _, template := range s.templates {
		templates = append(templates, cloneTemplate(template))
	}
	sort.Slice(templates, func(i, j int) bool {
		return templates[i].ID < templates[j].ID
	})
	return repo.SaveTemplates(templates)
}

func (s *Service) findMessageLocked(playerID, mailID string) (*Message, bool) {
	inbox := s.inboxes[playerID]
	for i := range inbox {
		if inbox[i].ID == mailID {
			return &inbox[i], true
		}
	}
	return nil, false
}

func (s *Service) findMessageIndexLocked(playerID, mailID string) int {
	inbox := s.inboxes[playerID]
	for i := range inbox {
		if inbox[i].ID == mailID {
			return i
		}
	}
	return -1
}

func cloneMessage(message Message) Message {
	message.Attachments = cloneStacks(message.Attachments)
	return message
}

func cloneTemplate(template Template) Template {
	template.Attachments = cloneStacks(template.Attachments)
	return template
}

func renderTemplate(template string, data TemplateData) string {
	if template == "" || len(data) == 0 {
		return template
	}
	rendered := template
	for key, value := range data {
		rendered = strings.ReplaceAll(rendered, "{{"+key+"}}", value)
	}
	return rendered
}

func matchesInboxQuery(msg Message, query InboxQuery, now time.Time) bool {
	if query.UnreadOnly && !msg.ReadAt.IsZero() {
		return false
	}
	if query.UnclaimedOnly && (!msg.ClaimedAt.IsZero() || len(msg.Attachments) == 0) {
		return false
	}
	if query.HasAttachmentsOnly && len(msg.Attachments) == 0 {
		return false
	}
	if !query.IncludeExpired && !msg.ExpiresAt.IsZero() && !now.Before(msg.ExpiresAt) {
		return false
	}
	return true
}

func cloneStacks(stacks []inventory.ItemStack) []inventory.ItemStack {
	out := make([]inventory.ItemStack, 0, len(stacks))
	for _, stack := range stacks {
		out = append(out, stack)
	}
	return out
}
