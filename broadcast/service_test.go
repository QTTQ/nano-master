package broadcast_test

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/broadcast"
)

type stubDispatcher struct {
	worldCalls   int
	playerCalls  []string
	lastRoute    string
	lastPayload  interface{}
	worldTargets int
}

func (d *stubDispatcher) SendToPlayer(playerID, route string, payload interface{}) error {
	d.playerCalls = append(d.playerCalls, playerID)
	d.lastRoute = route
	d.lastPayload = payload
	return nil
}

func (d *stubDispatcher) SendToScene(zoneID, sceneID, route string, payload interface{}) (int, error) {
	return 0, nil
}

func (d *stubDispatcher) SendToZone(zoneID, route string, payload interface{}) (int, error) {
	return 0, nil
}

func (d *stubDispatcher) SendToWorld(route string, payload interface{}) (int, error) {
	d.worldCalls++
	d.lastRoute = route
	d.lastPayload = payload
	d.worldTargets = 8
	return d.worldTargets, nil
}

func TestServiceAnnounceWorldDeliversAndStoresHistory(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := broadcast.New(dispatcher)

	record, err := svc.AnnounceWorld("system.notice", map[string]string{"message": "server online"})
	if err != nil {
		t.Fatalf("announce world: %v", err)
	}

	if dispatcher.worldCalls != 1 || dispatcher.lastRoute != "system.notice" {
		t.Fatalf("expected one world dispatch, got calls=%d route=%s", dispatcher.worldCalls, dispatcher.lastRoute)
	}
	if record.ID == "" {
		t.Fatalf("expected announcement id to be assigned")
	}
	if record.Target.Kind != broadcast.TargetWorld {
		t.Fatalf("expected world target kind, got %s", record.Target.Kind)
	}
	if record.DeliveredCount != 8 {
		t.Fatalf("expected delivered count 8, got %d", record.DeliveredCount)
	}
	if record.DeliveredAt.IsZero() {
		t.Fatalf("expected delivered time to be recorded")
	}

	history := svc.AnnouncementHistory(0)
	if len(history) != 1 {
		t.Fatalf("expected one history record, got %d", len(history))
	}
	if history[0].ID != record.ID || history[0].DeliveredCount != 8 {
		t.Fatalf("unexpected history record: %+v", history[0])
	}
}

func TestServiceScheduledWorldAnnouncementDispatchesWhenDue(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := broadcast.New(dispatcher)
	deliverAt := time.Unix(200, 0)

	scheduled, err := svc.ScheduleWorldAnnouncement(deliverAt, "system.notice", "maintenance")
	if err != nil {
		t.Fatalf("schedule world announcement: %v", err)
	}
	if scheduled.DeliverAt != deliverAt {
		t.Fatalf("expected deliver at %v, got %v", deliverAt, scheduled.DeliverAt)
	}

	dispatched, err := svc.DispatchScheduled(deliverAt.Add(-time.Second))
	if err != nil {
		t.Fatalf("dispatch scheduled before due: %v", err)
	}
	if len(dispatched) != 0 {
		t.Fatalf("expected no announcement before due, got %+v", dispatched)
	}
	if dispatcher.worldCalls != 0 {
		t.Fatalf("expected no world dispatch before due, got %d", dispatcher.worldCalls)
	}

	dispatched, err = svc.DispatchScheduled(deliverAt)
	if err != nil {
		t.Fatalf("dispatch scheduled at due time: %v", err)
	}
	if len(dispatched) != 1 {
		t.Fatalf("expected one dispatched announcement, got %d", len(dispatched))
	}
	if dispatched[0].ID != scheduled.ID {
		t.Fatalf("expected scheduled announcement to be delivered, got %+v", dispatched[0])
	}
	if dispatched[0].DeliveredAt.Before(deliverAt) {
		t.Fatalf("expected delivered time not earlier than due time, got %v", dispatched[0].DeliveredAt)
	}
	if dispatcher.worldCalls != 1 {
		t.Fatalf("expected one world dispatch after due time, got %d", dispatcher.worldCalls)
	}

	history := svc.AnnouncementHistory(0)
	if len(history) != 1 || history[0].ID != scheduled.ID {
		t.Fatalf("expected scheduled announcement in history, got %+v", history)
	}
}

func TestServiceAnnouncementHistoryReturnsLatestFirst(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := broadcast.New(dispatcher)

	first, err := svc.AnnounceWorld("notice.first", "first")
	if err != nil {
		t.Fatalf("announce first: %v", err)
	}
	second, err := svc.AnnounceWorld("notice.second", "second")
	if err != nil {
		t.Fatalf("announce second: %v", err)
	}
	third, err := svc.AnnounceWorld("notice.third", "third")
	if err != nil {
		t.Fatalf("announce third: %v", err)
	}

	history := svc.AnnouncementHistory(2)
	if len(history) != 2 {
		t.Fatalf("expected two history records, got %d", len(history))
	}
	if history[0].ID != third.ID || history[1].ID != second.ID {
		t.Fatalf("expected latest-first history, got %+v", history)
	}
	if history[0].DeliveredAt.IsZero() || history[1].DeliveredAt.IsZero() {
		t.Fatalf("expected delivered metadata in history, got %+v", history)
	}
	if history[0].DeliveredCount != 8 || history[1].DeliveredCount != 8 {
		t.Fatalf("expected delivered counts in history, got %+v", history)
	}

	fullHistory := svc.AnnouncementHistory(10)
	if len(fullHistory) != 3 || fullHistory[2].ID != first.ID {
		t.Fatalf("expected full stable history order, got %+v", fullHistory)
	}
}

func TestServiceAnnouncePlayersTemplateRendersPayloadAndDeduplicatesRecipients(t *testing.T) {
	dispatcher := &stubDispatcher{}
	svc := broadcast.New(dispatcher)

	record, err := svc.AnnouncePlayersTemplate([]string{"hero-a", "hero-b", "hero-a"}, broadcast.Template{
		Route: "system.notice",
		PayloadTemplate: map[string]string{
			"title":   "欢迎 {{name}}",
			"message": "当前在线奖励 x{{count}}",
		},
	}, broadcast.TemplateData{
		"name":  "勇者",
		"count": "3",
	})
	if err != nil {
		t.Fatalf("announce players template: %v", err)
	}

	if len(dispatcher.playerCalls) != 2 {
		t.Fatalf("expected duplicate player ids to be deduplicated, got %+v", dispatcher.playerCalls)
	}
	if record.Target.Kind != broadcast.TargetPlayers {
		t.Fatalf("expected players target kind, got %s", record.Target.Kind)
	}
	if record.DeliveredCount != 2 {
		t.Fatalf("expected delivered count 2, got %d", record.DeliveredCount)
	}

	payload, ok := record.Payload.(map[string]string)
	if !ok {
		t.Fatalf("expected rendered payload as map[string]string, got %#v", record.Payload)
	}
	if payload["title"] != "欢迎 勇者" || payload["message"] != "当前在线奖励 x3" {
		t.Fatalf("expected rendered template payload, got %+v", payload)
	}

	history := svc.AnnouncementHistory(1)
	if len(history) != 1 || history[0].ID != record.ID {
		t.Fatalf("expected targeted announcement to enter history, got %+v", history)
	}
}
