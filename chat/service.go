package chat

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrMuted 表示当前玩家在目标频道内仍处于禁言状态。
	ErrMuted = errors.New("chat sender is muted in channel")
)

// Kind 表示聊天频道类型。
type Kind string

const (
	// KindPlayer 表示私聊。
	KindPlayer Kind = "player"
	// KindScene 表示场景频道。
	KindScene Kind = "scene"
	// KindParty 表示队伍频道。
	KindParty Kind = "party"
	// KindGuild 表示公会频道。
	KindGuild Kind = "guild"
	// KindWorld 表示世界频道。
	KindWorld Kind = "world"
)

// Message 表示一条标准聊天消息。
// 聊天和系统广播不同，它总是带有明确的发言者和频道语义。
type Message struct {
	ID       string    `json:"id"`
	Kind     Kind      `json:"kind"`
	SenderID string    `json:"senderId"`
	Body     string    `json:"body"`
	SentAt   time.Time `json:"sentAt"`
}

// Channel 描述一条聊天消息所属的频道范围。
// 聊天历史和禁言都围绕频道建模，这样可以避免为每种频道维护一套重复接口。
type Channel struct {
	Kind     Kind
	TargetID string
	ZoneID   string
	SceneID  string
}

// MuteEntry 表示一条频道禁言记录。
// 这里保留禁言原因和过期时间，是为了让业务层能直接拿去做提示、管理面板或日志记录。
type MuteEntry struct {
	PlayerID  string
	Channel   Channel
	Reason    string
	MutedAt   time.Time
	ExpiresAt time.Time
}

// HistoryQuery 表示一次频道历史查询的轻量过滤条件。
// 聊天历史大多直接服务前端面板和 GM 检视，因此优先保留最常见的发言者和关键字过滤。
type HistoryQuery struct {
	SenderID string
	Keyword  string
}

// Dispatcher 定义聊天服务依赖的最小投递能力。
// 聊天服务只生成消息模型，具体找人和推连接由运行时负责。
type Dispatcher interface {
	SendToPlayer(targetID string, message Message) (int, error)
	SendToScene(zoneID, sceneID string, message Message) (int, error)
	SendToParty(partyID string, message Message) (int, error)
	SendToGuild(guildID string, message Message) (int, error)
	SendToWorld(message Message) (int, error)
}

// Service 提供聊天频道的统一公开入口。
// 它和广播服务分工不同：广播偏系统推送，聊天偏玩家发言。
type Service struct {
	dispatcher Dispatcher
	nextID     atomic.Uint64
	mu         sync.Mutex
	history    map[string][]Message
	mutes      map[string]map[string]MuteEntry
}

// New 创建聊天服务。
func New(dispatcher Dispatcher) *Service {
	return &Service{
		dispatcher: dispatcher,
		history:    map[string][]Message{},
		mutes:      map[string]map[string]MuteEntry{},
	}
}

// PlayerChannel 返回私聊目标对应的频道描述。
func PlayerChannel(targetID string) Channel {
	return Channel{Kind: KindPlayer, TargetID: targetID}
}

// SceneChannel 返回场景频道描述。
func SceneChannel(zoneID, sceneID string) Channel {
	return Channel{Kind: KindScene, ZoneID: zoneID, SceneID: sceneID}
}

// PartyChannel 返回队伍频道描述。
func PartyChannel(partyID string) Channel {
	return Channel{Kind: KindParty, TargetID: partyID}
}

// GuildChannel 返回公会频道描述。
func GuildChannel(guildID string) Channel {
	return Channel{Kind: KindGuild, TargetID: guildID}
}

// WorldChannel 返回世界频道描述。
func WorldChannel() Channel {
	return Channel{Kind: KindWorld}
}

// Player 发送一条私聊消息。
func (s *Service) Player(targetID, senderID, body string) (Message, int, error) {
	if s.dispatcher == nil {
		return Message{}, 0, errors.New("chat dispatcher is not configured")
	}
	channel := PlayerChannel(targetID)
	if err := s.ensureCanSpeak(channel, senderID, time.Now()); err != nil {
		return Message{}, 0, err
	}
	message := s.newMessage(KindPlayer, senderID, body)
	delivered, err := s.dispatcher.SendToPlayer(targetID, message)
	if err == nil {
		s.appendHistory(channel, message)
	}
	return message, delivered, err
}

// Scene 发送一条场景频道消息。
func (s *Service) Scene(zoneID, sceneID, senderID, body string) (Message, int, error) {
	if s.dispatcher == nil {
		return Message{}, 0, errors.New("chat dispatcher is not configured")
	}
	channel := SceneChannel(zoneID, sceneID)
	if err := s.ensureCanSpeak(channel, senderID, time.Now()); err != nil {
		return Message{}, 0, err
	}
	message := s.newMessage(KindScene, senderID, body)
	delivered, err := s.dispatcher.SendToScene(zoneID, sceneID, message)
	if err == nil {
		s.appendHistory(channel, message)
	}
	return message, delivered, err
}

// Party 发送一条队伍频道消息。
func (s *Service) Party(partyID, senderID, body string) (Message, int, error) {
	if s.dispatcher == nil {
		return Message{}, 0, errors.New("chat dispatcher is not configured")
	}
	channel := PartyChannel(partyID)
	if err := s.ensureCanSpeak(channel, senderID, time.Now()); err != nil {
		return Message{}, 0, err
	}
	message := s.newMessage(KindParty, senderID, body)
	delivered, err := s.dispatcher.SendToParty(partyID, message)
	if err == nil {
		s.appendHistory(channel, message)
	}
	return message, delivered, err
}

// Guild 发送一条公会频道消息。
func (s *Service) Guild(guildID, senderID, body string) (Message, int, error) {
	if s.dispatcher == nil {
		return Message{}, 0, errors.New("chat dispatcher is not configured")
	}
	channel := GuildChannel(guildID)
	if err := s.ensureCanSpeak(channel, senderID, time.Now()); err != nil {
		return Message{}, 0, err
	}
	message := s.newMessage(KindGuild, senderID, body)
	delivered, err := s.dispatcher.SendToGuild(guildID, message)
	if err == nil {
		s.appendHistory(channel, message)
	}
	return message, delivered, err
}

// World 发送一条世界频道消息。
func (s *Service) World(senderID, body string) (Message, int, error) {
	if s.dispatcher == nil {
		return Message{}, 0, errors.New("chat dispatcher is not configured")
	}
	channel := WorldChannel()
	if err := s.ensureCanSpeak(channel, senderID, time.Now()); err != nil {
		return Message{}, 0, err
	}
	message := s.newMessage(KindWorld, senderID, body)
	delivered, err := s.dispatcher.SendToWorld(message)
	if err == nil {
		s.appendHistory(channel, message)
	}
	return message, delivered, err
}

// Mute 在指定频道内登记一条禁言记录。
// 过期时间允许为空；为空时代表直到业务层显式解除前都视为持续禁言。
func (s *Service) Mute(channel Channel, playerID string, expiresAt time.Time, reason string) (MuteEntry, error) {
	key, err := channelKey(channel)
	if err != nil {
		return MuteEntry{}, err
	}
	entry := MuteEntry{
		PlayerID:  playerID,
		Channel:   channel,
		Reason:    reason,
		MutedAt:   time.Now(),
		ExpiresAt: expiresAt,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mutes[key] == nil {
		s.mutes[key] = map[string]MuteEntry{}
	}
	s.mutes[key][playerID] = entry
	return entry, nil
}

// Unmute 解除指定频道内的玩家禁言。
func (s *Service) Unmute(channel Channel, playerID string) error {
	key, err := channelKey(channel)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if mutedPlayers := s.mutes[key]; mutedPlayers != nil {
		delete(mutedPlayers, playerID)
		if len(mutedPlayers) == 0 {
			delete(s.mutes, key)
		}
	}
	return nil
}

// History 返回指定频道的最新聊天历史。
// 历史结果默认按“最新优先”返回，便于聊天面板直接读取最近消息。
func (s *Service) History(channel Channel, limit int) []Message {
	key, err := channelKey(channel)
	if err != nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	messages := s.history[key]
	if len(messages) == 0 {
		return nil
	}

	size := len(messages)
	if limit > 0 && limit < size {
		size = limit
	}

	history := make([]Message, 0, size)
	for index := len(messages) - 1; index >= 0 && len(history) < size; index-- {
		history = append(history, messages[index])
	}
	return history
}

// List 返回按条件过滤后的频道历史。
// 结果沿用“最新优先”的顺序，调用方可以直接用于聊天面板或后台检索。
func (s *Service) List(channel Channel, query HistoryQuery, limit int) []Message {
	key, err := channelKey(channel)
	if err != nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	messages := s.history[key]
	if len(messages) == 0 {
		return nil
	}

	history := make([]Message, 0, len(messages))
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if !matchesHistoryQuery(message, query) {
			continue
		}
		history = append(history, message)
		if limit > 0 && len(history) >= limit {
			break
		}
	}
	return history
}

// TrimHistory 把指定频道的历史裁剪为最近 keepLatest 条。
// 这个入口适合在聊天面板轮换、内存治理或 GM 清理时显式调用。
func (s *Service) TrimHistory(channel Channel, keepLatest int) int {
	key, err := channelKey(channel)
	if err != nil {
		return 0
	}
	if keepLatest < 0 {
		keepLatest = 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	messages := s.history[key]
	if len(messages) <= keepLatest {
		return 0
	}
	removed := len(messages) - keepLatest
	if keepLatest == 0 {
		delete(s.history, key)
		return removed
	}
	s.history[key] = append([]Message(nil), messages[removed:]...)
	return removed
}

func (s *Service) newMessage(kind Kind, senderID, body string) Message {
	return Message{
		ID:       fmt.Sprintf("chat-%d", s.nextID.Add(1)),
		Kind:     kind,
		SenderID: senderID,
		Body:     body,
		SentAt:   time.Now(),
	}
}

func (s *Service) ensureCanSpeak(channel Channel, senderID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := channelKey(channel)
	if err != nil {
		return err
	}

	mutedPlayers := s.mutes[key]
	if mutedPlayers == nil {
		return nil
	}

	entry, ok := mutedPlayers[senderID]
	if !ok {
		return nil
	}
	if !entry.ExpiresAt.IsZero() && !now.Before(entry.ExpiresAt) {
		delete(mutedPlayers, senderID)
		if len(mutedPlayers) == 0 {
			delete(s.mutes, key)
		}
		return nil
	}
	return ErrMuted
}

func (s *Service) appendHistory(channel Channel, message Message) {
	key, err := channelKey(channel)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history[key] = append(s.history[key], message)
}

func channelKey(channel Channel) (string, error) {
	switch channel.Kind {
	case KindPlayer:
		if channel.TargetID == "" {
			return "", errors.New("chat player channel target is required")
		}
		return "player:" + channel.TargetID, nil
	case KindScene:
		if channel.ZoneID == "" || channel.SceneID == "" {
			return "", errors.New("chat scene channel zone and scene are required")
		}
		return "scene:" + channel.ZoneID + ":" + channel.SceneID, nil
	case KindParty:
		if channel.TargetID == "" {
			return "", errors.New("chat party channel target is required")
		}
		return "party:" + channel.TargetID, nil
	case KindGuild:
		if channel.TargetID == "" {
			return "", errors.New("chat guild channel target is required")
		}
		return "guild:" + channel.TargetID, nil
	case KindWorld:
		return "world", nil
	default:
		return "", errors.New("chat channel kind is not supported")
	}
}

func matchesHistoryQuery(message Message, query HistoryQuery) bool {
	if query.SenderID != "" && message.SenderID != query.SenderID {
		return false
	}
	if query.Keyword != "" && !strings.Contains(message.Body, query.Keyword) {
		return false
	}
	return true
}
