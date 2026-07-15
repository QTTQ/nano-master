package app_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	nano "github.com/QTTQ/nano-master"
	"github.com/QTTQ/nano-master/app"
	"github.com/QTTQ/nano-master/auction"
	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/gm"
	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/social"
	"github.com/QTTQ/nano-master/trade"
)

func TestZeroValueAppCreatesOneRuntimeConcurrently(t *testing.T) {
	var application app.App
	results := make(chan *rt.Runtime, 32)
	var group sync.WaitGroup
	for range 32 {
		group.Add(1)
		go func() { defer group.Done(); results <- application.Runtime() }()
	}
	group.Wait()
	close(results)
	var first *rt.Runtime
	for runtime := range results {
		if runtime == nil {
			t.Fatal("expected zero-value App to create runtime")
		}
		if first == nil {
			first = runtime
		}
		if runtime != first {
			t.Fatal("expected one runtime instance")
		}
	}
}

type appTradeArchiveRepositoryStub struct {
	saved map[string]trade.ArchiveRecord
}

func (s *appTradeArchiveRepositoryStub) SaveTradeArchive(record trade.ArchiveRecord) error {
	if s.saved == nil {
		s.saved = map[string]trade.ArchiveRecord{}
	}
	s.saved[record.SessionID] = record
	return nil
}

func (s *appTradeArchiveRepositoryStub) LoadTradeArchive(sessionID string) (trade.ArchiveRecord, bool, error) {
	record, ok := s.saved[sessionID]
	return record, ok, nil
}

func (s *appTradeArchiveRepositoryStub) QueryTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveQueryResult, error) {
	items := make([]trade.ArchiveRecord, 0, len(s.saved))
	for _, record := range s.saved {
		if query.AuditTag != "" && !appHasAuditTag(record.AuditTags, query.AuditTag) {
			continue
		}
		items = append(items, record)
	}
	return rt.TradeArchiveQueryResult{Items: items, Total: len(items), Limit: len(items)}, nil
}

func (s *appTradeArchiveRepositoryStub) SummarizeTradeArchives(query rt.TradeArchiveQuery) (rt.TradeArchiveSummary, error) {
	result, _ := s.QueryTradeArchives(query)
	summary := rt.TradeArchiveSummary{
		Total:                result.Total,
		ByStatus:             map[trade.Status]int{},
		ByCloseReason:        map[trade.CloseReason]int{},
		ByRejectionCode:      map[string]int{},
		ByRejectedByPlayerID: map[string]int{},
		ByAuditTag:           map[string]int{},
	}
	for _, record := range result.Items {
		summary.ByStatus[record.Status]++
		if record.Closure != nil {
			summary.ByCloseReason[record.Closure.Reason]++
		}
		for _, tag := range appUniqueAuditTags(record.AuditTags) {
			summary.ByAuditTag[tag]++
		}
	}
	return summary, nil
}

type appClosedAuctionListingRepositoryStub struct {
	saved map[string]auction.Listing
}

func (s *appClosedAuctionListingRepositoryStub) SaveClosedListing(listing auction.Listing) error {
	if s.saved == nil {
		s.saved = map[string]auction.Listing{}
	}
	s.saved[listing.ID] = listing
	return nil
}

func (s *appClosedAuctionListingRepositoryStub) LoadClosedListing(listingID string) (auction.Listing, bool, error) {
	listing, ok := s.saved[listingID]
	return listing, ok, nil
}

func (s *appClosedAuctionListingRepositoryStub) QueryClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingQueryResult, error) {
	items := make([]auction.Listing, 0, len(s.saved))
	for _, listing := range s.saved {
		if query.AuditTag != "" && !appHasAuditTag(listing.AuditTags, query.AuditTag) {
			continue
		}
		items = append(items, listing)
	}
	return rt.ClosedAuctionListingQueryResult{Items: items, Total: len(items), Limit: len(items)}, nil
}

func (s *appClosedAuctionListingRepositoryStub) SummarizeClosedListings(query rt.ClosedAuctionListingQuery) (rt.ClosedAuctionListingSummary, error) {
	result, _ := s.QueryClosedListings(query)
	summary := rt.ClosedAuctionListingSummary{
		Total:      result.Total,
		ByStatus:   map[auction.Status]int{},
		ByAuditTag: map[string]int{},
	}
	for _, listing := range result.Items {
		summary.ByStatus[listing.Status]++
		for _, tag := range appUniqueAuditTags(listing.AuditTags) {
			summary.ByAuditTag[tag]++
		}
	}
	return summary, nil
}

func appHasAuditTag(tags []string, target string) bool {
	for _, tag := range tags {
		if tag == target {
			return true
		}
	}
	return false
}

func appUniqueAuditTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

func TestAppCanStartAndStopTwice(t *testing.T) {
	cfg := app.Config{}

	for i := 0; i < 2; i++ {
		a := app.New(cfg)
		if err := a.Start(context.Background()); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		if err := a.Stop(context.Background()); err != nil {
			t.Fatalf("stop %d: %v", i, err)
		}
	}
	a := nano.New(nano.Config{})
	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("start via root package: %v", err)
	}
	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("stop via root package: %v", err)
	}
	if a.Inventory() == nil {
		t.Fatalf("expected inventory service from app")
	}
	if a.Mail() == nil {
		t.Fatalf("expected mail service from app")
	}
	if a.Broadcast() == nil {
		t.Fatalf("expected broadcast service from app")
	}
	if a.Social() == nil {
		t.Fatalf("expected social service from app")
	}
	if a.Matchmaking() == nil {
		t.Fatalf("expected matchmaking service from app")
	}
	if a.Equipment() == nil {
		t.Fatalf("expected equipment service from app")
	}
	if a.Warehouse() == nil {
		t.Fatalf("expected warehouse service from app")
	}
	if a.Chat() == nil {
		t.Fatalf("expected chat service from app")
	}
	if a.Guild() == nil {
		t.Fatalf("expected guild service from app")
	}
	if a.GM() == nil {
		t.Fatalf("expected gm service from app")
	}
}

func TestAppExposesWorldRiskHelpers(t *testing.T) {
	a := app.New(app.Config{})

	defaultSnapshot := a.ExportStateSyncWorldRisk()
	explicitSnapshot := a.ExportStateSyncWorldRiskPreset("default")
	if defaultSnapshot.Preset != rt.StateSyncHealthSnapshotPresetDefault {
		t.Fatalf("expected default world risk preset, got %+v", defaultSnapshot)
	}
	if defaultSnapshot.Version != explicitSnapshot.Version {
		t.Fatalf("expected default and explicit world risk export to keep same version, got default=%+v explicit=%+v", defaultSnapshot, explicitSnapshot)
	}

	comparison := a.CompareStateSyncWorldRisk(rt.StateSyncHealthSnapshot{}, rt.StateSyncHealthSnapshot{})
	if comparison.Conclusion != rt.StateSyncWorldRiskConclusionUnchanged {
		t.Fatalf("expected empty world risk comparison to stay unchanged, got %+v", comparison)
	}
}

func TestAppExposesStateSyncHealthTrendHelpers(t *testing.T) {
	a := app.New(app.Config{})
	a.SetStateSyncHealthTrendWindowSize(2)

	snapshot := a.CaptureStateSyncHealthTrend("default")
	if snapshot.Preset != rt.StateSyncHealthSnapshotPresetDefault {
		t.Fatalf("expected captured trend snapshot to normalize default preset, got %+v", snapshot)
	}

	window := a.StateSyncHealthTrend("default")
	if window.Preset != rt.StateSyncHealthSnapshotPresetDefault {
		t.Fatalf("expected app trend window to expose default preset, got %+v", window)
	}
	if window.WindowSize != 2 {
		t.Fatalf("expected app trend window size 2, got %+v", window)
	}
	if len(window.Entries) != 1 {
		t.Fatalf("expected app trend window to keep captured snapshot, got %+v", window)
	}
}

func TestAppExposesCombatStageViewHelpers(t *testing.T) {
	a := app.New(app.Config{})

	policy := a.CombatStateRecoveryPolicy()
	if !policy.RestoreControls || !policy.ClearActiveSkillCastOnRecover {
		t.Fatalf("expected app to expose runtime combat recovery policy, got %+v", policy)
	}

	view := a.CombatStageView("missing-player")
	if view.PlayerID != "missing-player" || view.Stage != rt.CombatStageIdle {
		t.Fatalf("expected missing player stage view to stay idle with requested id, got %+v", view)
	}
	if view.LastTransition != nil {
		t.Fatalf("expected missing player stage view to have no transition, got %+v", view.LastTransition)
	}

	sceneViews := a.SceneCombatStageViews("missing-zone", "missing-scene")
	if sceneViews != nil {
		t.Fatalf("expected empty scene combat stage views to be nil, got %+v", sceneViews)
	}

	if _, err := a.SceneCombatSummary("missing-zone", "missing-scene", 8); err == nil {
		t.Fatalf("expected missing scene combat summary to return error")
	}
}

func TestAppExposesCombatSnapshotAndTransitionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	snapshot := a.BuildCombatStateSnapshot("missing-player")
	if snapshot.Stage != rt.CombatStageIdle || snapshot.LastTransition != nil {
		t.Fatalf("expected missing player combat snapshot to stay empty/idle, got %+v", snapshot)
	}

	transition := a.LastCombatStateTransition("missing-player")
	if transition != nil {
		t.Fatalf("expected missing player to expose nil last combat transition, got %+v", transition)
	}

	if _, err := a.CombatRelation("missing-player", "missing-target"); err == nil {
		t.Fatalf("expected missing player combat relation to return error")
	}
}

func TestAppExposesPartyManagementHelpers(t *testing.T) {
	a := app.New(app.Config{})

	party, err := a.CreateParty("leader-app", "member-app-a")
	if err != nil {
		t.Fatalf("create party from app: %v", err)
	}
	if err := a.AddPartyMember(party.ID, "member-app-b"); err != nil {
		t.Fatalf("add party member from app: %v", err)
	}
	if err := a.TransferPartyLeadership(party.ID, "leader-app", "member-app-a"); err != nil {
		t.Fatalf("transfer party leadership from app: %v", err)
	}
	if err := a.KickPartyMember(party.ID, "member-app-a", "member-app-b"); err != nil {
		t.Fatalf("kick party member from app: %v", err)
	}
	if err := a.LeaveParty("member-app-a"); err != nil {
		t.Fatalf("leave party from app: %v", err)
	}

	snapshot, ok := a.Social().Party(party.ID)
	if !ok {
		t.Fatalf("expected app party snapshot")
	}
	if snapshot.LeaderID != "leader-app" || len(snapshot.Members) != 1 || snapshot.Members[0] != "leader-app" {
		t.Fatalf("expected remaining leader-app to own final party state, got %+v", snapshot)
	}
}

func TestAppExposesPartyInviteAndApplicationHelpers(t *testing.T) {
	a := app.New(app.Config{})

	party, err := a.CreateParty("leader-app")
	if err != nil {
		t.Fatalf("create party from app: %v", err)
	}
	invite, err := a.InviteToParty(party.ID, "leader-app", "invited-app")
	if err != nil {
		t.Fatalf("invite to party from app: %v", err)
	}
	if invite.Status != social.PartyInviteStatusPending {
		t.Fatalf("expected pending invite from app helper, got %+v", invite)
	}
	updated, err := a.AcceptPartyInvite(invite.ID, "invited-app")
	if err != nil {
		t.Fatalf("accept invite from app: %v", err)
	}
	if len(updated.Members) != 2 {
		t.Fatalf("expected app invite acceptance to add member, got %+v", updated)
	}

	secondParty, err := a.CreateParty("leader-app-2")
	if err != nil {
		t.Fatalf("create second party from app: %v", err)
	}
	application, err := a.ApplyToParty(secondParty.ID, "applicant-app")
	if err != nil {
		t.Fatalf("apply to party from app: %v", err)
	}
	if application.Status != social.PartyApplicationStatusPending {
		t.Fatalf("expected pending application from app helper, got %+v", application)
	}
	updated, err = a.AcceptPartyApplication(application.ID, "leader-app-2")
	if err != nil {
		t.Fatalf("accept application from app: %v", err)
	}
	if len(updated.Members) != 2 {
		t.Fatalf("expected app application acceptance to add member, got %+v", updated)
	}
}

func TestAppExposesGuildApplicationAndPermissionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	info, err := a.CreateGuild("App Guild", "guild-leader", "guild-officer")
	if err != nil {
		t.Fatalf("create guild from app: %v", err)
	}
	if err := a.SetGuildRoleByActor(info.ID, "guild-leader", "guild-officer", nano.GuildRoleOfficer); err != nil {
		t.Fatalf("promote officer from app: %v", err)
	}
	application, err := a.ApplyToGuild(info.ID, "guild-applicant")
	if err != nil {
		t.Fatalf("apply to guild from app: %v", err)
	}
	if application.Status != nano.GuildApplicationStatusPending {
		t.Fatalf("expected pending guild application from app helper, got %+v", application)
	}
	updatedGuild, err := a.ApproveGuildApplication(application.ID, "guild-officer")
	if err != nil {
		t.Fatalf("approve guild application from app: %v", err)
	}
	if len(updatedGuild.Members) != 3 {
		t.Fatalf("expected approved guild applicant to join, got %+v", updatedGuild)
	}
}

func TestAppExposesMailTemplateAndBatchHelpers(t *testing.T) {
	a := app.New(app.Config{})

	if err := a.Mail().SetTemplate(nano.MailTemplate{
		ID:              "stored-welcome",
		SubjectTemplate: "stored {{name}}",
		BodyTemplate:    "reward {{count}}",
	}); err != nil {
		t.Fatalf("set stored mail template from app service: %v", err)
	}

	msg, err := a.SendTemplateMail("mail-template-app", nano.MailTemplate{
		ID:              "welcome",
		SubjectTemplate: "hello {{name}}",
		BodyTemplate:    "gift {{count}}",
	}, nano.MailTemplateData{
		"name":  "hero",
		"count": "3",
	})
	if err != nil {
		t.Fatalf("send template mail from app: %v", err)
	}
	if msg.TemplateID != "welcome" || msg.Subject != "hello hero" {
		t.Fatalf("expected rendered template mail from app helper, got %+v", msg)
	}

	stored, err := a.SendTemplateMailByID("mail-template-app", "stored-welcome", nano.MailTemplateData{
		"name":  "hero",
		"count": "5",
	})
	if err != nil {
		t.Fatalf("send stored template mail from app: %v", err)
	}
	if stored.TemplateID != "stored-welcome" || stored.Subject != "stored hero" {
		t.Fatalf("expected stored template mail from app helper, got %+v", stored)
	}

	sent, err := a.SendBatchMail([]string{"mail-batch-a", "mail-batch-b", "mail-batch-a"}, nano.MailMessage{
		Subject: "batch",
		Body:    "notice",
	})
	if err != nil {
		t.Fatalf("send batch mail from app: %v", err)
	}
	if len(sent) != 2 {
		t.Fatalf("expected app batch helper to deduplicate players, got %+v", sent)
	}
}

func TestAppExposesEquipmentTemplateAndReplaceHelpers(t *testing.T) {
	a := app.New(app.Config{})

	if err := a.Inventory().Grant("equip-app", "bronze-sword-app", 1); err != nil {
		t.Fatalf("grant bronze sword from app: %v", err)
	}
	if err := a.Inventory().Grant("equip-app", "silver-sword-app", 1); err != nil {
		t.Fatalf("grant silver sword from app: %v", err)
	}
	a.Equipment().SetTemplate(nano.EquipmentTemplate{
		TemplateID: "sword-app",
		Slot:       "weapon",
	})
	if err := a.Equipment().BindItemTemplate("bronze-sword-app", "sword-app"); err != nil {
		t.Fatalf("bind bronze sword template from app: %v", err)
	}
	if err := a.Equipment().BindItemTemplate("silver-sword-app", "sword-app"); err != nil {
		t.Fatalf("bind silver sword template from app: %v", err)
	}

	entry, err := a.EquipItem("equip-app", "bronze-sword-app")
	if err != nil {
		t.Fatalf("equip item from app: %v", err)
	}
	if entry.Slot != "weapon" || entry.ItemID != "bronze-sword-app" {
		t.Fatalf("expected app equip helper to infer weapon slot, got %+v", entry)
	}

	replaced, err := a.ReplaceEquipment("equip-app", "weapon", "silver-sword-app")
	if err != nil {
		t.Fatalf("replace equipment from app: %v", err)
	}
	if replaced.ItemID != "bronze-sword-app" {
		t.Fatalf("expected app replace helper to return old item, got %+v", replaced)
	}
}

func TestAppExposesMatchmakingLifecycleHelpers(t *testing.T) {
	a := app.New(app.Config{})

	ticket, err := a.QueueMatch("app-arena-queue", "app-queue-a", "app-queue-b")
	if err != nil {
		t.Fatalf("queue match from app: %v", err)
	}

	queued, ok := a.QueuedMatch("app-queue-a")
	if !ok {
		t.Fatalf("expected queued match ticket from app")
	}
	if queued.ID != ticket.ID || queued.QueueID != "app-arena-queue" {
		t.Fatalf("expected queued app ticket %+v, got %+v", ticket, queued)
	}

	cancelled, ok, err := a.CancelMatch("app-queue-a")
	if err != nil {
		t.Fatalf("cancel match from app: %v", err)
	}
	if !ok {
		t.Fatalf("expected app cancel match to succeed")
	}
	if cancelled.ID != ticket.ID {
		t.Fatalf("expected cancelled app ticket %s, got %+v", ticket.ID, cancelled)
	}
	if _, ok := a.QueuedMatch("app-queue-a"); ok {
		t.Fatalf("expected queued ticket to disappear after app cancel")
	}
}

func TestAppExposesMatchmakingTimeoutHelpers(t *testing.T) {
	a := app.New(app.Config{})

	ticket, err := a.QueueMatch("app-timeout-queue", "app-timeout-a")
	if err != nil {
		t.Fatalf("queue timeout match from app: %v", err)
	}

	expired, err := a.ExpireQueuedMatches(ticket.QueuedAt.Add(3*time.Minute), 2*time.Minute)
	if err != nil {
		t.Fatalf("expire queued matches from app: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != ticket.ID {
		t.Fatalf("expected expired app ticket %s, got %+v", ticket.ID, expired)
	}
	if _, ok := a.QueuedMatch("app-timeout-a"); ok {
		t.Fatalf("expected app queued ticket to disappear after timeout")
	}
}

func TestAppExposesMatchmakingConfirmationHelpers(t *testing.T) {
	a := app.New(app.Config{})
	a.Runtime().SetMatchmakingConfig(0, 0, 2*time.Minute)

	worldZone := nano.NewZone("app-confirm-zone")
	lobby := nano.NewScene("app-confirm-lobby", 10*time.Millisecond)
	template := nano.NewScene("app-confirm-template", 10*time.Millisecond)
	worldZone.AddScene(lobby)
	worldZone.AddScene(template)
	a.Runtime().World().AddZone(worldZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.Start(ctx); err != nil {
		t.Fatalf("start app runtime: %v", err)
	}
	defer a.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := a.Runtime().ConnectPlayer(nano.NewMemoryConnection("app-confirm-a"), "app-confirm-a", "app-confirm-zone", "app-confirm-lobby"); err != nil {
		t.Fatalf("connect app confirm a: %v", err)
	}
	if _, err := a.Runtime().ConnectPlayer(nano.NewMemoryConnection("app-confirm-b"), "app-confirm-b", "app-confirm-zone", "app-confirm-lobby"); err != nil {
		t.Fatalf("connect app confirm b: %v", err)
	}
	if _, err := a.QueueMatch("app-confirm-queue", "app-confirm-a", "app-confirm-b"); err != nil {
		t.Fatalf("queue app confirmation match: %v", err)
	}

	instance, matched, err := a.MatchmakeWithConfirmation("app-confirm-queue", nano.MatchProfile{
		ZoneID:          "app-confirm-zone",
		SceneTemplateID: "app-confirm-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation from app: %v", err)
	}
	if !matched {
		t.Fatalf("expected app confirmation match to match")
	}

	if _, ready, err := a.ConfirmMatchEntry("app-confirm-a", instance.ID); err != nil {
		t.Fatalf("confirm app player a: %v", err)
	} else if ready {
		t.Fatalf("expected first app confirm not to activate instance")
	}
	activeInstance, ready, err := a.ConfirmMatchEntry("app-confirm-b", instance.ID)
	if err != nil {
		t.Fatalf("confirm app player b: %v", err)
	}
	if !ready || activeInstance.SceneID == "" {
		t.Fatalf("expected app confirmation flow to activate instance, got %+v ready=%v", activeInstance, ready)
	}
}

func TestAppExposesMatchmakingRejectAndRequeueHelpers(t *testing.T) {
	a := app.New(app.Config{})
	a.Runtime().SetMatchmakingConfig(0, 0, 2*time.Minute)

	worldZone := nano.NewZone("app-requeue-zone")
	lobby := nano.NewScene("app-requeue-lobby", 10*time.Millisecond)
	template := nano.NewScene("app-requeue-template", 10*time.Millisecond)
	worldZone.AddScene(lobby)
	worldZone.AddScene(template)
	a.Runtime().World().AddZone(worldZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.Start(ctx); err != nil {
		t.Fatalf("start app runtime: %v", err)
	}
	defer a.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	if _, err := a.Runtime().ConnectPlayer(nano.NewMemoryConnection("app-requeue-a"), "app-requeue-a", "app-requeue-zone", "app-requeue-lobby"); err != nil {
		t.Fatalf("connect app requeue a: %v", err)
	}
	if _, err := a.Runtime().ConnectPlayer(nano.NewMemoryConnection("app-requeue-b"), "app-requeue-b", "app-requeue-zone", "app-requeue-lobby"); err != nil {
		t.Fatalf("connect app requeue b: %v", err)
	}
	if _, err := a.QueueMatch("app-requeue-queue", "app-requeue-a", "app-requeue-b"); err != nil {
		t.Fatalf("queue app requeue match: %v", err)
	}

	instance, matched, err := a.MatchmakeWithConfirmation("app-requeue-queue", nano.MatchProfile{
		ZoneID:          "app-requeue-zone",
		SceneTemplateID: "app-requeue-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation from app: %v", err)
	}
	if !matched {
		t.Fatalf("expected app requeue confirmation match to match")
	}

	ticket, requeued, err := a.RejectMatchEntry("app-requeue-b", instance.ID, true)
	if err != nil {
		t.Fatalf("reject and requeue from app: %v", err)
	}
	if !requeued || ticket.QueueID != "app-requeue-queue" {
		t.Fatalf("expected app reject helper to requeue original party, got %+v requeued=%v", ticket, requeued)
	}
}

func TestAppExposesMatchQueueGroupHelper(t *testing.T) {
	a := app.New(app.Config{})
	a.SetMatchQueueGroup("app-flex-queue", "app-flex-bronze", "app-flex-silver")

	worldZone := nano.NewZone("app-flex-zone")
	lobby := nano.NewScene("app-flex-lobby", 10*time.Millisecond)
	template := nano.NewScene("app-flex-template", 10*time.Millisecond)
	worldZone.AddScene(lobby)
	worldZone.AddScene(template)
	a.Runtime().World().AddZone(worldZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.Start(ctx); err != nil {
		t.Fatalf("start app runtime: %v", err)
	}
	defer a.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}
	for _, playerID := range []string{"app-flex-a", "app-flex-b"} {
		if _, err := a.Runtime().ConnectPlayer(connection.NewMemory(playerID), playerID, "app-flex-zone", "app-flex-lobby"); err != nil {
			t.Fatalf("connect grouped app queue player %s: %v", playerID, err)
		}
	}

	if _, err := a.QueueMatch("app-flex-bronze", "app-flex-a"); err != nil {
		t.Fatalf("queue app bronze player: %v", err)
	}
	if _, err := a.QueueMatch("app-flex-silver", "app-flex-b"); err != nil {
		t.Fatalf("queue app silver player: %v", err)
	}

	instance, matched, err := a.Matchmake("app-flex-queue", nano.MatchProfile{
		ZoneID:          "app-flex-zone",
		SceneTemplateID: "app-flex-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("match app grouped queue: %v", err)
	}
	if !matched || instance.QueueID != "app-flex-queue" {
		t.Fatalf("expected app grouped queue helper to match through anchor queue, got %+v matched=%v", instance, matched)
	}
}

func TestAppExposesMatchConfirmationTimeoutRequeueHelper(t *testing.T) {
	a := app.New(app.Config{})
	a.Runtime().SetMatchmakingConfig(0, 10*time.Millisecond, 40*time.Millisecond)
	a.SetMatchConfirmationTimeoutRequeue(true, "")

	worldZone := nano.NewZone("app-timeout-requeue-zone")
	lobby := nano.NewScene("app-timeout-requeue-lobby", 10*time.Millisecond)
	template := nano.NewScene("app-timeout-requeue-template", 10*time.Millisecond)
	worldZone.AddScene(lobby)
	worldZone.AddScene(template)
	a.Runtime().World().AddZone(worldZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.Start(ctx); err != nil {
		t.Fatalf("start app runtime: %v", err)
	}
	defer a.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}
	if _, err := a.Runtime().ConnectPlayer(connection.NewMemory("app-timeout-requeue-a"), "app-timeout-requeue-a", "app-timeout-requeue-zone", "app-timeout-requeue-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := a.Runtime().ConnectPlayer(connection.NewMemory("app-timeout-requeue-b"), "app-timeout-requeue-b", "app-timeout-requeue-zone", "app-timeout-requeue-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := a.QueueMatch("app-timeout-requeue-queue", "app-timeout-requeue-a", "app-timeout-requeue-b"); err != nil {
		t.Fatalf("queue app timeout requeue match: %v", err)
	}

	if _, matched, err := a.MatchmakeWithConfirmation("app-timeout-requeue-queue", nano.MatchProfile{
		ZoneID:          "app-timeout-requeue-zone",
		SceneTemplateID: "app-timeout-requeue-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	}); err != nil {
		t.Fatalf("matchmake with confirmation from app: %v", err)
	} else if !matched {
		t.Fatalf("expected app timeout requeue flow to enter confirmation state")
	}

	time.Sleep(120 * time.Millisecond)
	queued, ok := a.QueuedMatch("app-timeout-requeue-a")
	if !ok || queued.QueueID != "app-timeout-requeue-queue" {
		t.Fatalf("expected app timeout requeue helper to put party back into original queue, got %+v ok=%v", queued, ok)
	}
}

func TestAppExposesMatchConfirmationRejectRequeueHelper(t *testing.T) {
	a := app.New(app.Config{})
	a.Runtime().SetMatchmakingConfig(0, 0, 2*time.Minute)
	a.SetMatchConfirmationRejectRequeue(true, "app-reject-fallback")

	worldZone := nano.NewZone("app-reject-fallback-zone")
	lobby := nano.NewScene("app-reject-fallback-lobby", 10*time.Millisecond)
	template := nano.NewScene("app-reject-fallback-template", 10*time.Millisecond)
	worldZone.AddScene(lobby)
	worldZone.AddScene(template)
	a.Runtime().World().AddZone(worldZone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.Start(ctx); err != nil {
		t.Fatalf("start app runtime: %v", err)
	}
	defer a.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}
	if _, err := a.Runtime().ConnectPlayer(connection.NewMemory("app-reject-fallback-a"), "app-reject-fallback-a", "app-reject-fallback-zone", "app-reject-fallback-lobby"); err != nil {
		t.Fatalf("connect player a: %v", err)
	}
	if _, err := a.Runtime().ConnectPlayer(connection.NewMemory("app-reject-fallback-b"), "app-reject-fallback-b", "app-reject-fallback-zone", "app-reject-fallback-lobby"); err != nil {
		t.Fatalf("connect player b: %v", err)
	}
	if _, err := a.QueueMatch("app-reject-source", "app-reject-fallback-a", "app-reject-fallback-b"); err != nil {
		t.Fatalf("queue app reject fallback match: %v", err)
	}

	instance, matched, err := a.MatchmakeWithConfirmation("app-reject-source", nano.MatchProfile{
		ZoneID:          "app-reject-fallback-zone",
		SceneTemplateID: "app-reject-fallback-template",
		MinPlayers:      2,
		MaxPlayers:      2,
	})
	if err != nil {
		t.Fatalf("matchmake with confirmation from app: %v", err)
	}
	if !matched {
		t.Fatalf("expected app reject fallback confirmation match to match")
	}

	ticket, requeued, err := a.RejectMatchEntry("app-reject-fallback-a", instance.ID, true)
	if err != nil {
		t.Fatalf("reject and fallback requeue from app: %v", err)
	}
	if !requeued || ticket.QueueID != "app-reject-fallback" {
		t.Fatalf("expected app reject helper to requeue original party into fallback queue, got %+v requeued=%v", ticket, requeued)
	}
}

func TestAppCanRegisterCombatDebugGMCommands(t *testing.T) {
	a := app.New(app.Config{})

	if err := a.RegisterCombatDebugGMCommands(); err != nil {
		t.Fatalf("register combat debug gm commands from app: %v", err)
	}
	result, err := a.GM().Execute(context.Background(), gm.Request{
		Name: rt.CombatDebugGMCommandPlayerState,
		Args: map[string]string{"playerId": "missing-player"},
	})
	if err != nil {
		t.Fatalf("execute combat debug gm command from app: %v", err)
	}
	snapshot, ok := result.Payload.(rt.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected app gm command to expose combat snapshot payload, got %#v", result.Payload)
	}
	if snapshot.Stage != rt.CombatStageIdle || snapshot.LastTransition != nil {
		t.Fatalf("expected missing player combat snapshot payload to stay idle/empty, got %+v", snapshot)
	}
}

func TestAppExposesCombatAttackObservationRuleHelpers(t *testing.T) {
	a := app.New(app.Config{})

	rules := a.ExportCombatAttackObservationRules()
	if len(rules) == 0 {
		t.Fatalf("expected combat attack observation rules from app")
	}
	if rules[0].Reason != "fatal_protected" || rules[0].ReasonType != rt.CombatTransitionReasonTypeNearDeath {
		t.Fatalf("expected first app-exported combat rule to be fatal_protected, got %+v", rules[0])
	}
	if err := a.ValidateCombatAttackObservationRules(); err != nil {
		t.Fatalf("expected app combat attack observation rules to validate, got %v", err)
	}

	first := a.ExportCombatAttackObservationRuleSnapshot()
	second := a.ExportCombatAttackObservationRuleSnapshot()
	if first.Version == "" || first.Version != second.Version {
		t.Fatalf("expected app-exported combat rule snapshots to keep stable version, got first=%+v second=%+v", first, second)
	}
	comparison := a.CompareCombatAttackObservationRuleSnapshots(first, second)
	if comparison.Changed {
		t.Fatalf("expected unchanged app-exported combat rule snapshots to compare as unchanged, got %+v", comparison)
	}

	report := a.ExportCombatAttackObservationRuleReport(rt.CombatAttackObservationRuleSnapshot{})
	if report.Snapshot.Version == "" {
		t.Fatalf("expected app-exported combat rule report to carry snapshot version, got %+v", report)
	}
	if !report.Valid {
		t.Fatalf("expected app-exported combat rule report to mark valid=true, got %+v", report)
	}
	if report.HealthConclusion != rt.CombatAttackObservationRuleReportHealthConclusionValid ||
		report.ChangeConclusion != rt.CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved ||
		report.ChangeScaleConclusion != rt.CombatAttackObservationRuleReportChangeScaleConclusionLarge ||
		report.ChangeProfileConclusion != rt.CombatAttackObservationRuleReportChangeProfileConclusionLargeAddedOrRemoved ||
		report.Conclusion != rt.CombatAttackObservationRuleReportConclusionHealthyChanged {
		t.Fatalf("expected app-exported combat rule report to expose stable conclusions, got %+v", report)
	}
	if len(report.ValidationErrors) != 0 {
		t.Fatalf("expected app-exported combat rule report validation to pass, got %+v", report)
	}
	if !report.Comparison.Changed {
		t.Fatalf("expected app-exported combat rule report to compare against empty snapshot as changed, got %+v", report.Comparison)
	}
}

func TestAppExposesReviveDestinationHelpers(t *testing.T) {
	a := app.New(app.Config{})

	destination := rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindSafeZone,
		ZoneID:  "safe-zone",
		SceneID: "safe-scene",
		X:       4,
		Y:       9,
	}
	a.SetPlayerReviveDestination("hero", destination)

	got, ok := a.PlayerReviveDestination("hero")
	if !ok || got != destination {
		t.Fatalf("expected app to expose revive destination helper, got ok=%v destination=%+v", ok, got)
	}

	a.ClearPlayerReviveDestination("hero")
	if _, ok := a.PlayerReviveDestination("hero"); ok {
		t.Fatalf("expected cleared revive destination not to remain visible")
	}

	sceneDestination := rt.ReviveDestination{
		Kind:    rt.ReviveDestinationKindGraveyard,
		ZoneID:  "zone-a",
		SceneID: "scene-a",
		X:       8,
		Y:       3,
	}
	a.SetSceneReviveDestination("zone-a", "scene-a", sceneDestination)
	gotScene, ok := a.SceneReviveDestination("zone-a", "scene-a")
	if !ok || gotScene != sceneDestination {
		t.Fatalf("expected app to expose scene revive destination helper, got ok=%v destination=%+v", ok, gotScene)
	}

	a.ClearSceneReviveDestination("zone-a", "scene-a")
	if _, ok := a.SceneReviveDestination("zone-a", "scene-a"); ok {
		t.Fatalf("expected cleared scene revive destination not to remain visible")
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollSnapshotHelpers(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}

	snapshot := a.ExportClosedResultTagBatchTrendDigestListPollSnapshot(source)
	if snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected app trend digest list poll snapshot helper to expose generated time, got %+v", snapshot)
	}
	if snapshot.Total != 4 || snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected app trend digest list poll snapshot helper to expose total and first version, got %+v", snapshot)
	}
	if snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 2 {
		t.Fatalf("expected app trend digest list poll snapshot helper to expose refresh distribution, got %+v", snapshot.ByRefreshConclusion)
	}

	filtered := a.FilterClosedResultTagBatchTrendDigestList(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	})
	filteredSnapshot := a.ExportClosedResultTagBatchTrendDigestListPollSnapshot(filtered)
	if filteredSnapshot.Total != 1 || filteredSnapshot.FirstVersion != "alpha" {
		t.Fatalf("expected app filtered trend digest list poll snapshot helper to preserve filtered summary, got %+v", filteredSnapshot)
	}
	if filteredSnapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 1 {
		t.Fatalf("expected app filtered trend digest list poll snapshot helper to expose filtered refresh distribution, got %+v", filteredSnapshot.ByRefreshConclusion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollSnapshotQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}

	snapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	})
	if snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected app trend digest list poll snapshot query helper to expose generated time, got %+v", snapshot)
	}
	if snapshot.Total != 2 || snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected app trend digest list poll snapshot query helper to preserve filtered summary, got %+v", snapshot)
	}
	if snapshot.ByRefreshConclusion[rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired] != 2 {
		t.Fatalf("expected app trend digest list poll snapshot query helper to expose limited refresh distribution, got %+v", snapshot.ByRefreshConclusion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollSnapshotComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  2,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 2,
		},
	}
	after := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  3,
		FirstVersion:           "beta",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired:    1,
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 2,
		},
	}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollSnapshots(before, after)
	if !comparison.Changed || comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged {
		t.Fatalf("expected app trend digest list poll snapshot comparison helper to expose mixed change conclusion, got %+v", comparison)
	}
	if !comparison.TotalChanged || !comparison.FirstVersionChanged || !comparison.RefreshDistributionChanged {
		t.Fatalf("expected app trend digest list poll snapshot comparison helper to expose stable change flags, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollSnapshotComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollSnapshotComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	if !comparison.Changed || !comparison.TotalChanged || !comparison.FirstVersionChanged || !comparison.FirstRefreshConclusionChanged {
		t.Fatalf("expected app trend digest list poll snapshot comparison query helper to expose baseline diff, got %+v", comparison)
	}
	if comparison.BeforeFirstVersion != "legacy" || comparison.AfterFirstVersion != "alpha" {
		t.Fatalf("expected app trend digest list poll snapshot comparison query helper to expose baseline and limited first version, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  2,
		FirstVersion:           "alpha",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired: 2,
		},
	}
	after := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  3,
		FirstVersion:           "beta",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired:    1,
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 2,
		},
	}

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollRefreshSuggestion(before, after)
	if !suggestion.Changed || !suggestion.RefreshSuggested || suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected app trend digest list poll refresh suggestion helper to require refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollSnapshotComparisonConclusionMixedChanged {
		t.Fatalf("expected app trend digest list poll refresh suggestion helper to expose mixed comparison conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	if !suggestion.Changed || !suggestion.RefreshSuggested || suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected app trend digest list poll refresh suggestion query helper to require refresh, got %+v", suggestion)
	}
	if suggestion.BeforeFirstVersion != "legacy" || suggestion.AfterFirstVersion != "alpha" {
		t.Fatalf("expected app trend digest list poll refresh suggestion query helper to expose baseline and limited first version, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report query helper to expose stable version, got %+v", report)
	}
	if report.Snapshot.GeneratedAt.IsZero() {
		t.Fatalf("expected app trend digest list poll report query helper to expose snapshot timestamp, got %+v", report)
	}
	if report.Snapshot.Total != 2 || report.Snapshot.FirstVersion != "alpha" {
		t.Fatalf("expected app trend digest list poll report query helper to expose limited snapshot, got %+v", report.Snapshot)
	}
	if !report.Comparison.FirstVersionChanged || !report.Comparison.FirstRefreshConclusionChanged || !report.Comparison.TotalChanged {
		t.Fatalf("expected app trend digest list poll report query helper to expose baseline diff, got %+v", report.Comparison)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected app trend digest list poll report query helper to require refresh, got %+v", report.Suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	before := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}

	first := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, before)
	second := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, before)
	if first.Version == "" {
		t.Fatalf("expected app trend digest list poll report version helper to expose non-empty version, got %+v", first)
	}
	if first.Version == second.Version {
		t.Fatalf("expected app trend digest list poll report version helper to change across query changes, got first=%+v second=%+v", first, second)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh suggestion helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version comparison query helper to expose version change, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh suggestion query helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report query helper to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report query helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh suggestion helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version comparison query helper to expose version change, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh suggestion helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh suggestion query helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version comparison query helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version comparison query helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion query helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh suggestion query helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	a := app.New(app.Config{})

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report helper to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report from empty comparison to expose stable version, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report query helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
		),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
			beforeRefreshRefreshRefreshReport,
		),
	)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
		),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
			beforeRefreshRefreshRefreshReport,
		),
	)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	a := app.New(app.Config{})

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report from empty comparison to expose stable version, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded,
			},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
		),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(
			source,
			query,
			beforeSnapshot,
			beforeReport,
			beforeRefreshReport,
			beforeRefreshRefreshReport,
			beforeRefreshRefreshRefreshReport,
		),
	)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose before/after versions, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose comparison conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose changed comparison, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	a := app.New(app.Config{})

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report from empty comparison to expose stable version, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose changed comparison, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper not to request refresh, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep no refresh needed, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "alpha" || comparison.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
	if comparison.BeforeVersion != "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report" || comparison.AfterVersion == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose before/after versions, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose comparison conclusion, got %+v", suggestion)
	}
	if suggestion.BeforeVersion != "alpha" || suggestion.AfterVersion != "beta" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose before/after versions, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose comparison conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	a := app.New(app.Config{})

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected empty app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report comparison to keep stable version, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper not to request refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep comparison change state, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportKeepsStableVersion(t *testing.T) {
	a := app.New(app.Config{})

	comparison := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	}

	first := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	second := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(comparison)
	if first.Version == "" || second.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report stable versions, got first=%+v second=%+v", first, second)
	}
	if first.Version != second.Version {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep stable version, got first=%+v second=%+v", first, second)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportFromEmptyComparisonKeepsVersion(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{})
	if report.Version == "" {
		t.Fatalf("expected empty app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report comparison to keep stable version, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper not to request refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpers(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "alpha"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "beta"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	before := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}
	after := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "same"}

	comparison := a.CompareClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersions(before, after)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose changed state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if comparison.Changed || comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged state, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version comparison query helper to keep unchanged conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpers(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to recommend refresh, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	suggestion := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestionQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshSuggestion(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if suggestion.Changed || suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper not to request refresh, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh suggestion query helper to keep no refresh needed, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpers(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Changed:        true,
		Conclusion:     rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionVersionChanged,
		BeforeVersion:  "alpha",
		AfterVersion:   "beta",
		VersionChanged: true,
	})
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportHelpersWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	report := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison{
		Conclusion:    rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparisonConclusionUnchanged,
		BeforeVersion: "same",
		AfterVersion:  "same",
	})
	if report.Version == "" {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to expose stable version, got %+v", report)
	}
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report helper not to request refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "gamma", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave}},
			{Version: "delta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded},
		},
	}
	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := rt.ClosedResultTagBatchTrendDigestListPollReport{Version: "legacy-report"}
	beforeRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport{Version: "legacy-refresh-report"}
	beforeRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-report"}
	beforeRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport{Version: "legacy-refresh-refresh-refresh-refresh-refresh-refresh-refresh-refresh-report"}

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded, rt.ClosedResultTagBatchAlertThemeBulkUpdateWave},
	}, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportQueryHelperWhenUnchanged(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       2,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{Version: "alpha", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
			{Version: "beta", RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended, AlertThemes: []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUpgraded}},
		},
	}
	query := rt.ClosedResultTagBatchTrendDigestListQuery{AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded}
	beforeSnapshot := a.QueryClosedResultTagBatchTrendDigestListPollSnapshot(source, query)
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, query, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport)
	beforeRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport)
	beforeRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshReport := a.ExportClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionComparison(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport),
	)
	beforeRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)
	beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(
		source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport,
	)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReportVersionRefreshReport(source, query, beforeSnapshot, beforeReport, beforeRefreshReport, beforeRefreshRefreshReport, beforeRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport, beforeRefreshRefreshRefreshRefreshRefreshRefreshRefreshRefreshReport)
	if report.Comparison.Changed || report.Comparison.VersionChanged {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper to keep unchanged comparison, got %+v", report)
	}
	if report.Suggestion.Changed || report.Suggestion.RefreshSuggested {
		t.Fatalf("expected unchanged app trend digest list poll report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report version refresh report query helper not to request refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReportQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)

	report := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if report.Version == "" {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report query helper to expose stable version, got %+v", report)
	}
	if !report.Comparison.Changed || !report.Comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report query helper to expose version change, got %+v", report)
	}
	if !report.Suggestion.Changed || !report.Suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report query helper to expose refresh suggestion, got %+v", report)
	}
	if report.Suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh report query helper to recommend refresh, got %+v", report)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestionQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)

	suggestion := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionRefreshSuggestion(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if !suggestion.Changed || !suggestion.RefreshSuggested {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh suggestion query helper to expose changed refresh state, got %+v", suggestion)
	}
	if suggestion.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh suggestion query helper to recommend refresh, got %+v", suggestion)
	}
	if suggestion.ComparisonConclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version refresh suggestion query helper to expose version changed conclusion, got %+v", suggestion)
	}
}

func TestAppExposesClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonQueryHelper(t *testing.T) {
	a := app.New(app.Config{})

	source := rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "alpha",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "beta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "gamma",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
			{
				Version:           "delta",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
			},
		},
	}

	beforeSnapshot := rt.ClosedResultTagBatchTrendDigestListPollSnapshot{
		Total:                  1,
		FirstVersion:           "legacy",
		FirstRefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
		ByRefreshConclusion: map[rt.ClosedResultTagBatchTrendRefreshConclusion]int{
			rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended: 1,
		},
	}
	beforeReport := a.QueryClosedResultTagBatchTrendDigestListPollReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot)
	beforeRefreshReport := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReport(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 2,
	}, beforeSnapshot, beforeReport)

	comparison := a.QueryClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparison(source, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		Limit: 3,
	}, beforeSnapshot, beforeReport, beforeRefreshReport)
	if !comparison.Changed || !comparison.VersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version comparison query helper to expose version change, got %+v", comparison)
	}
	if comparison.Conclusion != rt.ClosedResultTagBatchTrendDigestListPollReportVersionRefreshReportVersionComparisonConclusionVersionChanged {
		t.Fatalf("expected app trend digest list poll report version refresh report version comparison query helper to expose version changed conclusion, got %+v", comparison)
	}
}

func TestAppExposesClosedResultDashboardPresetAndProfileHelpers(t *testing.T) {
	a := app.New(app.Config{})

	tradeRepo := &appTradeArchiveRepositoryStub{
		saved: map[string]trade.ArchiveRecord{
			"trade-app-a": {
				SessionID:     "trade-app-a",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-b",
				Status:        trade.StatusRejected,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonRejected},
				AuditTags:     []string{"manual_review"},
			},
			"trade-app-b": {
				SessionID:     "trade-app-b",
				LeftPlayerID:  "player-a",
				RightPlayerID: "player-c",
				Status:        trade.StatusExpired,
				Closure:       &trade.ClosureSnapshot{Reason: trade.CloseReasonExpired},
				AuditTags:     []string{"needs_compensation"},
			},
		},
	}
	auctionRepo := &appClosedAuctionListingRepositoryStub{
		saved: map[string]auction.Listing{
			"auction-app-a": {
				ID:        "auction-app-a",
				SellerID:  "player-a",
				Status:    auction.StatusCancelled,
				AuditTags: []string{"manual_review"},
			},
			"auction-app-b": {
				ID:        "auction-app-b",
				SellerID:  "player-a",
				Status:    auction.StatusSold,
				AuditTags: []string{"manual_review", "taxed"},
			},
		},
	}
	a.Runtime().SetTradeArchiveRepository(tradeRepo)
	a.Runtime().SetClosedAuctionListingRepository(auctionRepo)

	preset, err := a.QueryClosedResultDashboardPreset(rt.ClosedResultDashboardPresetManualReview)
	if err != nil {
		t.Fatalf("query manual review preset from app: %v", err)
	}
	if preset.TotalClosedResults != 3 || preset.ByAuditTag["manual_review"] != 3 {
		t.Fatalf("expected app preset helper to expose manual review window, got %+v", preset)
	}

	profile, err := a.SummarizeClosedResultDashboardProfile(rt.ClosedResultDashboardQuery{})
	if err != nil {
		t.Fatalf("summarize dashboard profile from app: %v", err)
	}
	if profile.DominantAuditTag != "manual_review" || profile.DominantAuditTagCount != 3 {
		t.Fatalf("expected app profile helper to expose dominant audit theme, got %+v", profile)
	}

	mutation, err := a.AddClosedResultAuditTags(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{AuditTag: "manual_review"},
		Auction: rt.ClosedAuctionListingQuery{AuditTag: "manual_review"},
	}, []string{"needs_compensation", "manual_review"})
	if err != nil {
		t.Fatalf("add closed result audit tags from app: %v", err)
	}
	if mutation.TotalUpdated != 3 || mutation.TradeUpdated != 1 || mutation.AuctionUpdated != 2 {
		t.Fatalf("expected app add-tag helper to mutate manual review window, got %+v", mutation)
	}
	if !slices.Equal(tradeRepo.saved["trade-app-a"].AuditTags, []string{"manual_review", "needs_compensation"}) {
		t.Fatalf("expected app add-tag helper to update trade tags, got %+v", tradeRepo.saved["trade-app-a"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-app-a"].AuditTags, []string{"manual_review", "needs_compensation"}) {
		t.Fatalf("expected app add-tag helper to update first auction tags, got %+v", auctionRepo.saved["auction-app-a"].AuditTags)
	}
	if !slices.Equal(auctionRepo.saved["auction-app-b"].AuditTags, []string{"manual_review", "taxed", "needs_compensation"}) {
		t.Fatalf("expected app add-tag helper to update second auction tags, got %+v", auctionRepo.saved["auction-app-b"].AuditTags)
	}

	removed, err := a.RemoveClosedResultAuditTags(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{AuditTag: "needs_compensation"},
		Auction: rt.ClosedAuctionListingQuery{AuditTag: "needs_compensation"},
	}, []string{"needs_compensation"})
	if err != nil {
		t.Fatalf("remove closed result audit tags from app: %v", err)
	}
	if removed.TotalUpdated != 4 || removed.TradeUpdated != 2 || removed.AuctionUpdated != 2 {
		t.Fatalf("expected app remove-tag helper to mutate needs compensation window, got %+v", removed)
	}
	if !slices.Equal(tradeRepo.saved["trade-app-a"].AuditTags, []string{"manual_review"}) ||
		len(tradeRepo.saved["trade-app-b"].AuditTags) != 0 ||
		!slices.Equal(auctionRepo.saved["auction-app-a"].AuditTags, []string{"manual_review"}) ||
		!slices.Equal(auctionRepo.saved["auction-app-b"].AuditTags, []string{"manual_review", "taxed"}) {
		t.Fatalf("expected app remove-tag helper to clear target tag on current window, got tradeA=%+v tradeB=%+v auctionA=%+v auctionB=%+v",
			tradeRepo.saved["trade-app-a"].AuditTags,
			tradeRepo.saved["trade-app-b"].AuditTags,
			auctionRepo.saved["auction-app-a"].AuditTags,
			auctionRepo.saved["auction-app-b"].AuditTags,
		)
	}

	presetMutation, err := a.ApplyClosedResultAuditTagBatchPreset(rt.ClosedResultDashboardQuery{
		Trade:   rt.TradeArchiveQuery{AuditTag: "manual_review"},
		Auction: rt.ClosedAuctionListingQuery{AuditTag: "manual_review"},
	}, rt.ClosedResultAuditTagBatchPresetTaxed)
	if err != nil {
		t.Fatalf("apply closed result tag batch preset from app: %v", err)
	}
	if presetMutation.TotalUpdated != 2 || presetMutation.TradeUpdated != 1 || presetMutation.AuctionUpdated != 1 {
		t.Fatalf("expected app preset helper to map to manual review window, got %+v", presetMutation)
	}
	if !slices.Equal(tradeRepo.saved["trade-app-a"].AuditTags, []string{"manual_review", "taxed"}) ||
		!slices.Equal(auctionRepo.saved["auction-app-a"].AuditTags, []string{"manual_review", "taxed"}) ||
		!slices.Equal(auctionRepo.saved["auction-app-b"].AuditTags, []string{"manual_review", "taxed"}) {
		t.Fatalf("expected app preset helper to append taxed tag across current window, got tradeA=%+v auctionA=%+v auctionB=%+v",
			tradeRepo.saved["trade-app-a"].AuditTags,
			auctionRepo.saved["auction-app-a"].AuditTags,
			auctionRepo.saved["auction-app-b"].AuditTags,
		)
	}

	batchProfile := a.SummarizeClosedResultTagBatchProfile([]rt.ClosedResultTagBatchMutationSummary{
		mutation,
		removed,
		presetMutation,
	})
	if batchProfile.TotalMutations != 3 || batchProfile.TotalUpdated != 9 {
		t.Fatalf("expected app batch profile helper to aggregate mutation totals, got %+v", batchProfile)
	}
	if batchProfile.DominantActionMode != rt.ClosedResultTagBatchActionModeRemove ||
		batchProfile.DominantActionTag != "needs_compensation" ||
		batchProfile.DominantActionCount != 4 {
		t.Fatalf("expected app batch profile helper to expose dominant action, got %+v", batchProfile)
	}
	if !slices.Equal(batchProfile.AlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
		rt.ClosedResultTagBatchAlertThemeRemoveWave,
		rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected app batch profile helper to expose stable alert themes, got %+v", batchProfile.AlertThemes)
	}

	leaderboard := a.ListClosedResultTagBatchLeaderboard([]rt.ClosedResultTagBatchMutationSummary{
		mutation,
		removed,
		presetMutation,
	}, 2)
	if !slices.Equal(leaderboard, []rt.ClosedResultTagBatchActionCount{
		{Mode: rt.ClosedResultTagBatchActionModeRemove, Tag: "needs_compensation", Count: 4},
		{Mode: rt.ClosedResultTagBatchActionModeAdd, Tag: "manual_review", Count: 3},
	}) {
		t.Fatalf("expected app leaderboard helper to expose top hotspot actions, got %+v", leaderboard)
	}

	trendWindow := a.SummarizeClosedResultTagBatchTrendWindow([]rt.ClosedResultTagBatchProfileSummary{
		{
			GeneratedAt:         time.Date(2026, time.June, 26, 20, 0, 0, 0, time.UTC),
			TotalUpdated:        3,
			DominantActionMode:  rt.ClosedResultTagBatchActionModeAdd,
			DominantActionTag:   "manual_review",
			DominantActionCount: 2,
		},
		batchProfile,
	}, 0)
	if trendWindow.Conclusion != rt.ClosedResultTagBatchTrendConclusionUpgraded ||
		trendWindow.LatestTotalUpdated != batchProfile.TotalUpdated {
		t.Fatalf("expected app trend helper to expose upgraded window, got %+v", trendWindow)
	}
	if trendWindow.Version == "" {
		t.Fatalf("expected app trend helper to expose stable version, got %+v", trendWindow)
	}
	if !slices.Equal(trendWindow.AlertThemes, []rt.ClosedResultTagBatchAlertTheme{
		rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		rt.ClosedResultTagBatchAlertThemeNeedsCompensationHotspot,
		rt.ClosedResultTagBatchAlertThemeRemoveWave,
		rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
	}) {
		t.Fatalf("expected app trend helper to expose stable trend alert themes, got %+v", trendWindow.AlertThemes)
	}

	comparison := a.CompareClosedResultTagBatchTrendWindows(
		rt.ClosedResultTagBatchTrendWindow{Version: "before", LatestTotalUpdated: 3, LatestDominantCount: 2, Conclusion: rt.ClosedResultTagBatchTrendConclusionUnchanged},
		trendWindow,
	)
	if !comparison.RefreshSuggested || comparison.Conclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected app trend comparison helper to require refresh on changed upgraded window, got %+v", comparison)
	}

	digest := a.BuildClosedResultTagBatchTrendDigest(
		rt.ClosedResultTagBatchTrendWindow{
			Version:             "before",
			LatestTotalUpdated:  3,
			LatestDominantCount: 2,
			Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
			AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
		},
		trendWindow,
	)
	if digest.Version != trendWindow.Version ||
		digest.TrendConclusion != trendWindow.Conclusion ||
		digest.RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired {
		t.Fatalf("expected app trend digest helper to expose latest trend and refresh conclusion, got %+v", digest)
	}

	digestList := a.BuildClosedResultTagBatchTrendDigestList([]rt.ClosedResultTagBatchTrendDigestWindowPair{
		{
			Before: rt.ClosedResultTagBatchTrendWindow{
				Version:             "before",
				LatestTotalUpdated:  3,
				LatestDominantCount: 2,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			After: trendWindow,
		},
		{
			Before: rt.ClosedResultTagBatchTrendWindow{
				Version:             "same-version",
				LatestTotalUpdated:  1,
				LatestDominantCount: 1,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
			After: rt.ClosedResultTagBatchTrendWindow{
				Version:             "same-version",
				LatestTotalUpdated:  1,
				LatestDominantCount: 1,
				Conclusion:          rt.ClosedResultTagBatchTrendConclusionUnchanged,
				AlertThemes:         []rt.ClosedResultTagBatchAlertTheme{rt.ClosedResultTagBatchAlertThemeTrendUnchanged},
			},
		},
	})
	if digestList.Total != 2 || len(digestList.Items) != 2 {
		t.Fatalf("expected app trend digest list helper to expose item count, got %+v", digestList)
	}
	if digestList.Items[0].Version != trendWindow.Version ||
		digestList.Items[1].RefreshConclusion != rt.ClosedResultTagBatchTrendRefreshConclusionNoRefreshNeeded {
		t.Fatalf("expected app trend digest list helper to keep input order and refresh conclusion, got %+v", digestList.Items)
	}

	filteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		Limit:             1,
	})
	if filteredDigestList.Total != 1 || len(filteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list filter helper to keep one item, got %+v", filteredDigestList)
	}
	if filteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list filter helper to preserve first matching item, got %+v", filteredDigestList.Items)
	}

	themeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if themeFilteredDigestList.Total != 1 || len(themeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list theme filter helper to keep one item, got %+v", themeFilteredDigestList)
	}
	if themeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list theme filter helper to preserve matching item, got %+v", themeFilteredDigestList.Items)
	}

	comboFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertTheme:        rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		Limit:             1,
	})
	if comboFilteredDigestList.Total != 1 || len(comboFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list combo filter helper to keep one item, got %+v", comboFilteredDigestList)
	}
	if comboFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list combo filter helper to preserve first combo match, got %+v", comboFilteredDigestList.Items)
	}

	addedThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		AddedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if addedThemeFilteredDigestList.Total != 1 || len(addedThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list added-theme filter helper to keep one item, got %+v", addedThemeFilteredDigestList)
	}
	if addedThemeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list added-theme filter helper to preserve matching item, got %+v", addedThemeFilteredDigestList.Items)
	}

	removedThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RemovedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
	})
	if removedThemeFilteredDigestList.Total != 1 || len(removedThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list removed-theme filter helper to keep one removed-theme item, got %+v", removedThemeFilteredDigestList)
	}
	if removedThemeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list removed-theme filter helper to preserve matching item, got %+v", removedThemeFilteredDigestList.Items)
	}

	comboAddedThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AddedAlertTheme:   rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
	})
	if comboAddedThemeFilteredDigestList.Total != 1 || len(comboAddedThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list combo added-theme filter helper to keep one item, got %+v", comboAddedThemeFilteredDigestList)
	}
	if comboAddedThemeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list combo added-theme filter helper to preserve matching item, got %+v", comboAddedThemeFilteredDigestList.Items)
	}

	comboRemovedThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		RemovedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
	})
	if comboRemovedThemeFilteredDigestList.Total != 1 || len(comboRemovedThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list combo removed-theme filter helper to keep one item, got %+v", comboRemovedThemeFilteredDigestList)
	}
	if comboRemovedThemeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list combo removed-theme filter helper to preserve matching item, got %+v", comboRemovedThemeFilteredDigestList.Items)
	}

	limitedComboAddedThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AddedAlertTheme:   rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
		Limit:             1,
	})
	if limitedComboAddedThemeFilteredDigestList.Total != 1 || len(limitedComboAddedThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list limited combo added-theme filter helper to keep one item, got %+v", limitedComboAddedThemeFilteredDigestList)
	}
	if limitedComboAddedThemeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list limited combo added-theme filter helper to preserve first item, got %+v", limitedComboAddedThemeFilteredDigestList.Items)
	}

	limitedComboRemovedThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(digestList, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		RemovedAlertTheme: rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
		Limit:             1,
	})
	if limitedComboRemovedThemeFilteredDigestList.Total != 1 || len(limitedComboRemovedThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list limited combo removed-theme filter helper to keep one item, got %+v", limitedComboRemovedThemeFilteredDigestList)
	}
	if limitedComboRemovedThemeFilteredDigestList.Items[0].Version != trendWindow.Version {
		t.Fatalf("expected app trend digest list limited combo removed-theme filter helper to preserve first item, got %+v", limitedComboRemovedThemeFilteredDigestList.Items)
	}

	allThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       3,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version: "one",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version: "two",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "three",
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
				},
			},
		},
	}, rt.ClosedResultTagBatchTrendDigestListQuery{
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		AddedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		RemovedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
			rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		},
	})
	if allThemeFilteredDigestList.Total != 1 || len(allThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list all-theme filter helper to keep one item, got %+v", allThemeFilteredDigestList)
	}
	if allThemeFilteredDigestList.Items[0].Version != "two" {
		t.Fatalf("expected app trend digest list all-theme filter helper to preserve full-match item, got %+v", allThemeFilteredDigestList.Items)
	}

	comboAllThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       3,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "one",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
				},
			},
			{
				Version:           "two",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "three",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
		},
	}, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		AddedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		RemovedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
			rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		},
	})
	if comboAllThemeFilteredDigestList.Total != 1 || len(comboAllThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list combo all-theme filter helper to keep one item, got %+v", comboAllThemeFilteredDigestList)
	}
	if comboAllThemeFilteredDigestList.Items[0].Version != "two" {
		t.Fatalf("expected app trend digest list combo all-theme filter helper to preserve full-match item, got %+v", comboAllThemeFilteredDigestList.Items)
	}

	limitedComboAllThemeFilteredDigestList := a.FilterClosedResultTagBatchTrendDigestList(rt.ClosedResultTagBatchTrendDigestList{
		GeneratedAt: time.Now(),
		Total:       4,
		Items: []rt.ClosedResultTagBatchTrendDigest{
			{
				Version:           "one",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version:           "two",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
					rt.ClosedResultTagBatchAlertThemeTradePressure,
				},
			},
			{
				Version:           "three",
				RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRecommended,
				AlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				AddedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
					rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
				},
				RemovedAlertThemes: []rt.ClosedResultTagBatchAlertTheme{
					rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
					rt.ClosedResultTagBatchAlertThemeAuctionPressure,
				},
			},
			{
				Version: "four",
			},
		},
	}, rt.ClosedResultTagBatchTrendDigestListQuery{
		RefreshConclusion: rt.ClosedResultTagBatchTrendRefreshConclusionRefreshRequired,
		AlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		AddedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUpgraded,
			rt.ClosedResultTagBatchAlertThemeBulkUpdateWave,
		},
		RemovedAlertThemesAll: []rt.ClosedResultTagBatchAlertTheme{
			rt.ClosedResultTagBatchAlertThemeTrendUnchanged,
			rt.ClosedResultTagBatchAlertThemeAuctionPressure,
		},
		Limit: 1,
	})
	if limitedComboAllThemeFilteredDigestList.Total != 1 || len(limitedComboAllThemeFilteredDigestList.Items) != 1 {
		t.Fatalf("expected app trend digest list limited combo all-theme filter helper to keep one item, got %+v", limitedComboAllThemeFilteredDigestList)
	}
	if limitedComboAllThemeFilteredDigestList.Items[0].Version != "one" {
		t.Fatalf("expected app trend digest list limited combo all-theme filter helper to preserve first matching item, got %+v", limitedComboAllThemeFilteredDigestList.Items)
	}
}
