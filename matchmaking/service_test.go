package matchmaking_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/matchmaking"
)

func TestServiceQueuesPartiesAndCreatesProvisioningInstance(t *testing.T) {
	svc := matchmaking.New()

	if _, err := svc.Enqueue("dungeon-3", []string{"party-a-1", "party-a-2"}); err != nil {
		t.Fatalf("enqueue first party: %v", err)
	}
	if _, err := svc.Enqueue("dungeon-3", []string{"party-b-1"}); err != nil {
		t.Fatalf("enqueue second party: %v", err)
	}

	instance, matched, err := svc.Match("dungeon-3", matchmaking.MatchProfile{
		ZoneID:          "instance-zone",
		SceneTemplateID: "dungeon-template",
		MinPlayers:      3,
		MaxPlayers:      5,
	})
	if err != nil {
		t.Fatalf("match queue: %v", err)
	}
	if !matched {
		t.Fatalf("expected queued players to match")
	}
	if instance.QueueID != "dungeon-3" {
		t.Fatalf("expected queue id dungeon-3, got %s", instance.QueueID)
	}
	if instance.Status != matchmaking.InstanceStatusProvisioning {
		t.Fatalf("expected provisioning status, got %s", instance.Status)
	}
	if len(instance.PlayerIDs) != 3 {
		t.Fatalf("expected 3 matched players, got %d", len(instance.PlayerIDs))
	}
	wantPlayers := []string{"party-a-1", "party-a-2", "party-b-1"}
	for i, want := range wantPlayers {
		if instance.PlayerIDs[i] != want {
			t.Fatalf("expected player order %v, got %v", wantPlayers, instance.PlayerIDs)
		}
	}

	if _, matched, err := svc.Match("dungeon-3", matchmaking.MatchProfile{
		ZoneID:          "instance-zone",
		SceneTemplateID: "dungeon-template",
		MinPlayers:      2,
		MaxPlayers:      5,
	}); err != nil {
		t.Fatalf("second match queue: %v", err)
	} else if matched {
		t.Fatalf("expected queue to be empty after tickets are consumed")
	}
}

func TestServiceTracksQueuedTicketAndCancelsByPlayer(t *testing.T) {
	svc := matchmaking.New()

	ticket, err := svc.Enqueue("arena-3v3", []string{"queue-a", "queue-b"})
	if err != nil {
		t.Fatalf("enqueue queue ticket: %v", err)
	}

	queued, ok := svc.TicketOfPlayer("queue-a")
	if !ok {
		t.Fatalf("expected queued ticket for player queue-a")
	}
	if queued.ID != ticket.ID || queued.QueueID != "arena-3v3" {
		t.Fatalf("expected queued ticket %+v, got %+v", ticket, queued)
	}

	cancelled, ok := svc.CancelByPlayer("queue-a")
	if !ok {
		t.Fatalf("expected cancel by queued player to succeed")
	}
	if cancelled.ID != ticket.ID || len(cancelled.PlayerIDs) != 2 {
		t.Fatalf("expected cancelled ticket to match original ticket, got %+v", cancelled)
	}

	if _, ok := svc.TicketOfPlayer("queue-a"); ok {
		t.Fatalf("expected queue-a to leave queue after cancel")
	}
	if _, ok := svc.TicketOfPlayer("queue-b"); ok {
		t.Fatalf("expected queue-b to leave queue after team cancel")
	}
	if _, ok := svc.CancelByPlayer("queue-a"); ok {
		t.Fatalf("expected second cancel to report no queued ticket")
	}
}

func TestServiceRejectsDuplicateQueuedPlayers(t *testing.T) {
	svc := matchmaking.New()

	if _, err := svc.Enqueue("arena-3v3", []string{"dup-a", "dup-b"}); err != nil {
		t.Fatalf("enqueue initial ticket: %v", err)
	}

	if _, err := svc.Enqueue("arena-3v3", []string{"dup-a"}); !errors.Is(err, matchmaking.ErrPlayerAlreadyQueued) {
		t.Fatalf("expected duplicate player enqueue to fail with ErrPlayerAlreadyQueued, got %v", err)
	}
}

func TestServiceExpiresTimedOutTickets(t *testing.T) {
	svc := matchmaking.New()

	ticket, err := svc.Enqueue("arena-timeout", []string{"timeout-a", "timeout-b"})
	if err != nil {
		t.Fatalf("enqueue timeout ticket: %v", err)
	}

	expired := svc.ExpireTickets(ticket.QueuedAt.Add(3*time.Minute), 2*time.Minute)
	if len(expired) != 1 {
		t.Fatalf("expected 1 expired ticket, got %d", len(expired))
	}
	if expired[0].ID != ticket.ID {
		t.Fatalf("expected expired ticket %s, got %+v", ticket.ID, expired[0])
	}
	if _, ok := svc.TicketOfPlayer("timeout-a"); ok {
		t.Fatalf("expected timeout-a to leave queue after expiration")
	}
	if _, ok := svc.TicketOfPlayer("timeout-b"); ok {
		t.Fatalf("expected timeout-b to leave queue after expiration")
	}
}

func TestServiceCanExportAndImportSnapshot(t *testing.T) {
	svc := matchmaking.New()

	queuedTicket, err := svc.Enqueue("snapshot-queue", []string{"snapshot-a", "snapshot-b"})
	if err != nil {
		t.Fatalf("enqueue snapshot ticket: %v", err)
	}
	instance, err := svc.CreateInstance("snapshot-zone", "snapshot-template", []string{"snapshot-inst-a", "snapshot-inst-b"})
	if err != nil {
		t.Fatalf("create snapshot instance: %v", err)
	}

	snapshot := svc.ExportSnapshot()
	if len(snapshot.Queues["snapshot-queue"]) != 1 {
		t.Fatalf("expected exported queue snapshot to contain 1 ticket, got %+v", snapshot.Queues)
	}
	if len(snapshot.Instances) != 1 {
		t.Fatalf("expected exported instance snapshot to contain 1 instance, got %+v", snapshot.Instances)
	}

	restored := matchmaking.New()
	if err := restored.ImportSnapshot(snapshot); err != nil {
		t.Fatalf("import snapshot: %v", err)
	}

	queued, ok := restored.TicketOfPlayer("snapshot-a")
	if !ok || queued.ID != queuedTicket.ID {
		t.Fatalf("expected restored queued ticket %s, got %+v ok=%v", queuedTicket.ID, queued, ok)
	}
	restoredInstance, ok := restored.Instance(instance.ID)
	if !ok {
		t.Fatalf("expected restored instance %s", instance.ID)
	}
	if !reflect.DeepEqual(restoredInstance.PlayerIDs, instance.PlayerIDs) || restoredInstance.SceneTemplateID != instance.SceneTemplateID {
		t.Fatalf("expected restored instance to match original, got %+v want %+v", restoredInstance, instance)
	}
}

func TestServiceCanMatchAcrossConfiguredQueueGroup(t *testing.T) {
	svc := matchmaking.New()
	svc.SetQueueGroup("arena-flex", "arena-bronze", "arena-silver")

	if _, err := svc.Enqueue("arena-bronze", []string{"cross-a"}); err != nil {
		t.Fatalf("enqueue bronze ticket: %v", err)
	}
	if _, err := svc.Enqueue("arena-silver", []string{"cross-b"}); err != nil {
		t.Fatalf("enqueue silver ticket: %v", err)
	}

	instance, matched, err := svc.Match("arena-flex", matchmaking.MatchProfile{
		ZoneID:          "cross-zone",
		SceneTemplateID: "cross-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("cross-queue match: %v", err)
	}
	if !matched {
		t.Fatalf("expected configured queue group to match across child queues")
	}
	if instance.QueueID != "arena-flex" {
		t.Fatalf("expected grouped match to use anchor queue arena-flex, got %s", instance.QueueID)
	}
	if !reflect.DeepEqual(instance.PlayerIDs, []string{"cross-a", "cross-b"}) {
		t.Fatalf("expected grouped match player order [cross-a cross-b], got %+v", instance.PlayerIDs)
	}
	if _, ok := svc.TicketOfPlayer("cross-a"); ok {
		t.Fatalf("expected bronze ticket to be consumed by grouped match")
	}
	if _, ok := svc.TicketOfPlayer("cross-b"); ok {
		t.Fatalf("expected silver ticket to be consumed by grouped match")
	}
}
