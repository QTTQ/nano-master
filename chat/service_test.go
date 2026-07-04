package chat_test

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/chat"
)

type stubDispatcher struct {
	message   chat.Message
	delivered int
	target    string
	zoneID    string
	sceneID   string
	partyID   string
	guildID   string
}

func (d *stubDispatcher) SendToPlayer(targetID string, message chat.Message) (int, error) {
	d.message = message
	d.target = targetID
	d.delivered = 1
	return 1, nil
}

func (d *stubDispatcher) SendToScene(zoneID, sceneID string, message chat.Message) (int, error) {
	d.message = message
	d.zoneID = zoneID
	d.sceneID = sceneID
	d.delivered = 2
	return 2, nil
}

func (d *stubDispatcher) SendToParty(partyID string, message chat.Message) (int, error) {
	d.message = message
	d.partyID = partyID
	d.delivered = 3
	return 3, nil
}

func (d *stubDispatcher) SendToGuild(guildID string, message chat.Message) (int, error) {
	d.message = message
	d.guildID = guildID
	d.delivered = 4
	return 4, nil
}

func (d *stubDispatcher) SendToWorld(message chat.Message) (int, error) {
	d.message = message
	d.delivered = 5
	return 5, nil
}

func TestServiceDispatchesMessagesToAllChannelKinds(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := chat.New(dispatcher)

	if msg, delivered, err := svc.Player("hero-2", "hero-1", "hi"); err != nil {
		t.Fatalf("player chat: %v", err)
	} else if delivered != 1 || msg.Kind != chat.KindPlayer || dispatcher.target != "hero-2" {
		t.Fatalf("unexpected player chat result: delivered=%d kind=%s target=%s", delivered, msg.Kind, dispatcher.target)
	}

	if msg, delivered, err := svc.Scene("zone-1", "scene-1", "hero-1", "scene hi"); err != nil {
		t.Fatalf("scene chat: %v", err)
	} else if delivered != 2 || msg.Kind != chat.KindScene || dispatcher.zoneID != "zone-1" || dispatcher.sceneID != "scene-1" {
		t.Fatalf("unexpected scene chat result: delivered=%d kind=%s zone=%s scene=%s", delivered, msg.Kind, dispatcher.zoneID, dispatcher.sceneID)
	}

	if msg, delivered, err := svc.Party("party-1", "hero-1", "party hi"); err != nil {
		t.Fatalf("party chat: %v", err)
	} else if delivered != 3 || msg.Kind != chat.KindParty || dispatcher.partyID != "party-1" {
		t.Fatalf("unexpected party chat result: delivered=%d kind=%s party=%s", delivered, msg.Kind, dispatcher.partyID)
	}

	if msg, delivered, err := svc.Guild("guild-1", "hero-1", "guild hi"); err != nil {
		t.Fatalf("guild chat: %v", err)
	} else if delivered != 4 || msg.Kind != chat.KindGuild || dispatcher.guildID != "guild-1" {
		t.Fatalf("unexpected guild chat result: delivered=%d kind=%s guild=%s", delivered, msg.Kind, dispatcher.guildID)
	}

	if msg, delivered, err := svc.World("hero-1", "world hi"); err != nil {
		t.Fatalf("world chat: %v", err)
	} else if delivered != 5 || msg.Kind != chat.KindWorld {
		t.Fatalf("unexpected world chat result: delivered=%d kind=%s", delivered, msg.Kind)
	}

	if dispatcher.message.SenderID != "hero-1" || dispatcher.message.Body != "world hi" {
		t.Fatalf("expected last dispatched message to keep sender/body, got %+v", dispatcher.message)
	}
}

func TestServiceStoresChannelHistorySeparately(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := chat.New(dispatcher)

	sceneMessage, _, err := svc.Scene("zone-1", "scene-1", "hero-1", "scene hi")
	if err != nil {
		t.Fatalf("scene chat: %v", err)
	}
	worldMessage, _, err := svc.World("hero-2", "world hi")
	if err != nil {
		t.Fatalf("world chat: %v", err)
	}

	sceneHistory := svc.History(chat.SceneChannel("zone-1", "scene-1"), 10)
	if len(sceneHistory) != 1 || sceneHistory[0].ID != sceneMessage.ID {
		t.Fatalf("expected scene history to keep only scene message, got %+v", sceneHistory)
	}

	worldHistory := svc.History(chat.WorldChannel(), 10)
	if len(worldHistory) != 1 || worldHistory[0].ID != worldMessage.ID {
		t.Fatalf("expected world history to keep only world message, got %+v", worldHistory)
	}
}

func TestServiceHistoryReturnsLatestFirst(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := chat.New(dispatcher)

	first, _, err := svc.World("hero-1", "first")
	if err != nil {
		t.Fatalf("world first: %v", err)
	}
	second, _, err := svc.World("hero-1", "second")
	if err != nil {
		t.Fatalf("world second: %v", err)
	}
	third, _, err := svc.World("hero-1", "third")
	if err != nil {
		t.Fatalf("world third: %v", err)
	}

	history := svc.History(chat.WorldChannel(), 2)
	if len(history) != 2 {
		t.Fatalf("expected two history entries, got %d", len(history))
	}
	if history[0].ID != third.ID || history[1].ID != second.ID {
		t.Fatalf("expected latest-first world history, got %+v", history)
	}

	fullHistory := svc.History(chat.WorldChannel(), 10)
	if len(fullHistory) != 3 || fullHistory[2].ID != first.ID {
		t.Fatalf("expected full stable history order, got %+v", fullHistory)
	}
}

func TestServiceMuteBlocksChannelMessagesUntilExpired(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := chat.New(dispatcher)
	channel := chat.WorldChannel()

	mute, err := svc.Mute(channel, "hero-muted", time.Now().Add(time.Minute), "spam")
	if err != nil {
		t.Fatalf("mute player: %v", err)
	}
	if mute.PlayerID != "hero-muted" || mute.Channel.Kind != chat.KindWorld {
		t.Fatalf("unexpected mute result: %+v", mute)
	}

	if _, _, err := svc.World("hero-muted", "blocked"); !errors.Is(err, chat.ErrMuted) {
		t.Fatalf("expected muted world chat to fail with ErrMuted, got %v", err)
	}
	if dispatcher.delivered != 0 {
		t.Fatalf("expected muted message not to dispatch, got delivered=%d", dispatcher.delivered)
	}

	if _, err := svc.Mute(channel, "hero-expired", time.Now().Add(-time.Minute), "expired"); err != nil {
		t.Fatalf("mute expired player: %v", err)
	}
	if _, delivered, err := svc.World("hero-expired", "allowed"); err != nil {
		t.Fatalf("expired mute should not block world chat: %v", err)
	} else if delivered != 5 {
		t.Fatalf("expected expired mute message to dispatch, got delivered=%d", delivered)
	}
}

func TestServiceListCanFilterChannelHistory(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := chat.New(dispatcher)

	if _, _, err := svc.World("hero-1", "alpha notice"); err != nil {
		t.Fatalf("world first: %v", err)
	}
	target, _, err := svc.World("hero-2", "beta notice")
	if err != nil {
		t.Fatalf("world second: %v", err)
	}
	if _, _, err := svc.World("hero-2", "gamma"); err != nil {
		t.Fatalf("world third: %v", err)
	}

	filtered := svc.List(chat.WorldChannel(), chat.HistoryQuery{
		SenderID: "hero-2",
		Keyword:  "beta",
	}, 10)
	if len(filtered) != 1 || filtered[0].ID != target.ID {
		t.Fatalf("expected filtered history to return only target message, got %+v", filtered)
	}
}

func TestServiceTrimHistoryKeepsLatestMessages(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := chat.New(dispatcher)

	first, _, err := svc.World("hero-1", "first")
	if err != nil {
		t.Fatalf("world first: %v", err)
	}
	second, _, err := svc.World("hero-1", "second")
	if err != nil {
		t.Fatalf("world second: %v", err)
	}
	third, _, err := svc.World("hero-1", "third")
	if err != nil {
		t.Fatalf("world third: %v", err)
	}

	removed := svc.TrimHistory(chat.WorldChannel(), 2)
	if removed != 1 {
		t.Fatalf("expected one trimmed message, got %d", removed)
	}
	history := svc.History(chat.WorldChannel(), 10)
	if len(history) != 2 {
		t.Fatalf("expected two messages after trim, got %+v", history)
	}
	if history[0].ID != third.ID || history[1].ID != second.ID {
		t.Fatalf("expected trim to keep latest messages, got %+v", history)
	}
	if history[0].ID == first.ID || history[1].ID == first.ID {
		t.Fatalf("expected oldest message to be removed, got %+v", history)
	}
}
