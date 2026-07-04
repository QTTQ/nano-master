package broadcast

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Dispatcher 定义广播服务依赖的最小投递能力。
// 具体如何找到连接、过滤在线玩家，由运行时负责实现。
type Dispatcher interface {
	SendToPlayer(playerID, route string, payload interface{}) error
	SendToScene(zoneID, sceneID, route string, payload interface{}) (int, error)
	SendToZone(zoneID, route string, payload interface{}) (int, error)
	SendToWorld(route string, payload interface{}) (int, error)
}

// TargetKind 表示公告的投递范围。
// 当前增强版主要服务于系统公告，因此先围绕现有广播范围做统一建模。
type TargetKind string

const (
	// TargetPlayer 表示只投递给单个玩家。
	TargetPlayer TargetKind = "player"
	// TargetPlayers 表示按显式玩家列表定向投递。
	TargetPlayers TargetKind = "players"
	// TargetScene 表示投递给一个场景内的在线玩家。
	TargetScene TargetKind = "scene"
	// TargetZone 表示投递给一个区域内的在线玩家。
	TargetZone TargetKind = "zone"
	// TargetWorld 表示投递给全服在线玩家。
	TargetWorld TargetKind = "world"
)

// Target 描述一条公告的目标范围。
// 这里单独抽出目标结构，是为了让历史记录和定时任务都能复用同一份投递语义。
type Target struct {
	Kind      TargetKind
	PlayerID  string
	PlayerIDs []string
	ZoneID    string
	SceneID   string
}

// Template 表示一份轻量公告模板。
// 框架只负责最常用的字符串占位渲染，避免把公告系统过早耦合到复杂脚本或多语言引擎。
type Template struct {
	Route           string
	PayloadTemplate map[string]string
}

// TemplateData 表示公告模板渲染时使用的键值参数。
type TemplateData map[string]string

// Announcement 表示一条可立即投放或延后投放的公告记录。
// 它既是调度输入，也是历史输出，因此会同时保留计划时间和实际投递结果。
type Announcement struct {
	ID             string
	Route          string
	Payload        interface{}
	Target         Target
	DeliverAt      time.Time
	DeliveredAt    time.Time
	DeliveredCount int
}

type queuedAnnouncement struct {
	record   Announcement
	sequence uint64
}

// Service 提供广播与公告的统一公开入口。
type Service struct {
	dispatcher Dispatcher
	mu         sync.Mutex
	nextID     uint64
	nextSeq    uint64
	history    []Announcement
	scheduled  []queuedAnnouncement
}

// New 创建广播服务。
func New(dispatcher Dispatcher) *Service {
	return &Service{dispatcher: dispatcher}
}

// Player 向单个玩家推送消息。
func (s *Service) Player(playerID, route string, payload interface{}) error {
	if err := s.ensureDispatcher(); err != nil {
		return err
	}
	return s.dispatcher.SendToPlayer(playerID, route, payload)
}

// Scene 向指定场景内的在线玩家广播。
func (s *Service) Scene(zoneID, sceneID, route string, payload interface{}) (int, error) {
	if err := s.ensureDispatcher(); err != nil {
		return 0, err
	}
	return s.dispatcher.SendToScene(zoneID, sceneID, route, payload)
}

// Zone 向指定区域内的在线玩家广播。
func (s *Service) Zone(zoneID, route string, payload interface{}) (int, error) {
	if err := s.ensureDispatcher(); err != nil {
		return 0, err
	}
	return s.dispatcher.SendToZone(zoneID, route, payload)
}

// World 向全服在线玩家广播。
func (s *Service) World(route string, payload interface{}) (int, error) {
	if err := s.ensureDispatcher(); err != nil {
		return 0, err
	}
	return s.dispatcher.SendToWorld(route, payload)
}

// AnnounceWorld 立即向全服在线玩家投放一条公告，并写入公告历史。
// 这层能力面向系统公告、运营通知等需要留痕的场景，与普通一次性广播区分开来。
func (s *Service) AnnounceWorld(route string, payload interface{}) (Announcement, error) {
	record := s.newAnnouncement(Target{Kind: TargetWorld}, route, payload, time.Time{})
	delivered, err := s.dispatch(record.Target, record.Route, record.Payload)
	if err != nil {
		return Announcement{}, err
	}
	record.DeliveredCount = delivered
	record.DeliveredAt = time.Now()
	s.appendHistory(record)
	return record, nil
}

// AnnouncePlayers 立即向一组指定玩家投放一条公告，并写入公告历史。
// 它适合补偿、灰度通知和活动定向触达这类“明确白名单”的轻量场景。
func (s *Service) AnnouncePlayers(playerIDs []string, route string, payload interface{}) (Announcement, error) {
	record := s.newAnnouncement(Target{Kind: TargetPlayers, PlayerIDs: dedupePlayerIDs(playerIDs)}, route, payload, time.Time{})
	delivered, err := s.dispatch(record.Target, record.Route, record.Payload)
	if err != nil {
		return Announcement{}, err
	}
	record.DeliveredCount = delivered
	record.DeliveredAt = time.Now()
	s.appendHistory(record)
	return record, nil
}

// AnnouncePlayersTemplate 渲染一份公告模板，并向指定玩家列表定向投放。
func (s *Service) AnnouncePlayersTemplate(playerIDs []string, template Template, data TemplateData) (Announcement, error) {
	return s.AnnouncePlayers(playerIDs, template.Route, renderTemplatePayload(template.PayloadTemplate, data))
}

// ScheduleWorldAnnouncement 注册一条定时全服公告。
// 该方法只负责入队，不会自动启动后台协程；业务方可在主循环或定时器中显式调用 DispatchScheduled。
func (s *Service) ScheduleWorldAnnouncement(deliverAt time.Time, route string, payload interface{}) (Announcement, error) {
	if deliverAt.IsZero() {
		return Announcement{}, errors.New("broadcast deliver time is required")
	}
	if err := s.ensureDispatcher(); err != nil {
		return Announcement{}, err
	}
	record := s.newAnnouncement(Target{Kind: TargetWorld}, route, payload, deliverAt)

	s.mu.Lock()
	s.nextSeq++
	s.scheduled = append(s.scheduled, queuedAnnouncement{
		record:   record,
		sequence: s.nextSeq,
	})
	slices.SortFunc(s.scheduled, func(left, right queuedAnnouncement) int {
		if byTime := cmp.Compare(left.record.DeliverAt.UnixNano(), right.record.DeliverAt.UnixNano()); byTime != 0 {
			return byTime
		}
		return cmp.Compare(left.sequence, right.sequence)
	})
	s.mu.Unlock()
	return record, nil
}

// DispatchScheduled 投放所有已到期的定时公告，并返回本次成功投放的记录。
// 它采用显式拉取模型，避免框架内偷偷开启额外后台循环，便于游戏服把节奏挂到自己的主 Tick 上。
func (s *Service) DispatchScheduled(now time.Time) ([]Announcement, error) {
	if err := s.ensureDispatcher(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now()
	}

	due := s.popDueAnnouncements(now)
	if len(due) == 0 {
		return nil, nil
	}

	delivered := make([]Announcement, 0, len(due))
	for index, item := range due {
		record, err := s.deliverAnnouncement(item.record, now)
		if err != nil {
			s.requeueAnnouncements(append([]queuedAnnouncement{item}, due[index+1:]...))
			return delivered, err
		}
		delivered = append(delivered, record)
	}
	return delivered, nil
}

// AnnouncementHistory 返回最新公告历史快照。
// 历史以“最近投放优先”的顺序输出，方便公告面板和 GM 工具直接读取最近结果。
func (s *Service) AnnouncementHistory(limit int) []Announcement {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.history) == 0 {
		return nil
	}

	size := len(s.history)
	if limit > 0 && limit < size {
		size = limit
	}

	history := make([]Announcement, 0, size)
	for index := len(s.history) - 1; index >= 0 && len(history) < size; index-- {
		history = append(history, s.history[index])
	}
	return history
}

func (s *Service) ensureDispatcher() error {
	if s.dispatcher == nil {
		return errors.New("broadcast dispatcher is not configured")
	}
	return nil
}

func (s *Service) newAnnouncement(target Target, route string, payload interface{}, deliverAt time.Time) Announcement {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	return Announcement{
		ID:        "announcement-" + strconvFormatUint(s.nextID),
		Route:     route,
		Payload:   payload,
		Target:    target,
		DeliverAt: deliverAt,
	}
}

func (s *Service) dispatch(target Target, route string, payload interface{}) (int, error) {
	if err := s.ensureDispatcher(); err != nil {
		return 0, err
	}
	switch target.Kind {
	case TargetPlayer:
		if err := s.dispatcher.SendToPlayer(target.PlayerID, route, payload); err != nil {
			return 0, err
		}
		return 1, nil
	case TargetPlayers:
		delivered := 0
		for _, playerID := range dedupePlayerIDs(target.PlayerIDs) {
			if err := s.dispatcher.SendToPlayer(playerID, route, payload); err != nil {
				return delivered, err
			}
			delivered++
		}
		return delivered, nil
	case TargetScene:
		return s.dispatcher.SendToScene(target.ZoneID, target.SceneID, route, payload)
	case TargetZone:
		return s.dispatcher.SendToZone(target.ZoneID, route, payload)
	case TargetWorld:
		return s.dispatcher.SendToWorld(route, payload)
	default:
		return 0, errors.New("broadcast target kind is not supported")
	}
}

func (s *Service) appendHistory(record Announcement) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, record)
}

func (s *Service) popDueAnnouncements(now time.Time) []queuedAnnouncement {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := 0
	for index < len(s.scheduled) && !s.scheduled[index].record.DeliverAt.After(now) {
		index++
	}
	if index == 0 {
		return nil
	}

	due := slices.Clone(s.scheduled[:index])
	s.scheduled = slices.Clone(s.scheduled[index:])
	return due
}

func (s *Service) deliverAnnouncement(record Announcement, deliveredAt time.Time) (Announcement, error) {
	delivered, err := s.dispatch(record.Target, record.Route, record.Payload)
	if err != nil {
		return Announcement{}, err
	}
	record.DeliveredCount = delivered
	record.DeliveredAt = deliveredAt
	s.appendHistory(record)
	return record, nil
}

func (s *Service) requeueAnnouncements(items []queuedAnnouncement) {
	if len(items) == 0 {
		return
	}
	s.mu.Lock()
	s.scheduled = append(items, s.scheduled...)
	s.mu.Unlock()
}

func strconvFormatUint(value uint64) string {
	return strconv.FormatUint(value, 10)
}

func renderTemplatePayload(template map[string]string, data TemplateData) map[string]string {
	if len(template) == 0 {
		return nil
	}
	rendered := make(map[string]string, len(template))
	for key, value := range template {
		rendered[key] = renderTemplateString(value, data)
	}
	return rendered
}

func renderTemplateString(template string, data TemplateData) string {
	if template == "" || len(data) == 0 {
		return template
	}
	rendered := template
	for key, value := range data {
		rendered = strings.ReplaceAll(rendered, "{{"+key+"}}", value)
	}
	return rendered
}

func dedupePlayerIDs(playerIDs []string) []string {
	if len(playerIDs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(playerIDs))
	out := make([]string, 0, len(playerIDs))
	for _, playerID := range playerIDs {
		if playerID == "" {
			continue
		}
		if _, ok := seen[playerID]; ok {
			continue
		}
		seen[playerID] = struct{}{}
		out = append(out, playerID)
	}
	return out
}
