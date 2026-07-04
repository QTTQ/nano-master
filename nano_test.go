package nano_test

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai"
	"github.com/QTTQ/nano-masterai/gm"
	"github.com/QTTQ/nano-masterai/runtime"
)

func TestNewCreatesStartableApp(t *testing.T) {
	a := nano.New(nano.Config{})
	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("start app: %v", err)
	}
	if err := a.Stop(context.Background()); err != nil {
		t.Fatalf("stop app: %v", err)
	}
}

func TestRootBuildersComposeWorldGraph(t *testing.T) {
	world := nano.NewWorld()
	zone := nano.NewZone("zone-1")
	scene := nano.NewScene("scene-1", 10*time.Millisecond)

	zone.AddScene(scene)
	world.AddZone(zone)

	if world.Zone("zone-1") == nil {
		t.Fatalf("expected zone to be discoverable from world")
	}
	if world.Scene("zone-1", "scene-1") == nil {
		t.Fatalf("expected scene to be discoverable from world")
	}
}

func TestRootPackageExportsWorldRiskAliases(t *testing.T) {
	var snapshot nano.StateSyncWorldRiskSnapshot
	snapshot = nano.New(nano.Config{}).ExportStateSyncWorldRiskPreset("default")
	if snapshot.Preset != nano.StateSyncHealthSnapshotPresetDefault {
		t.Fatalf("expected root package to expose normalized world risk preset alias, got %+v", snapshot)
	}

	comparison := nano.New(nano.Config{}).CompareStateSyncWorldRisk(nano.StateSyncHealthSnapshot{}, nano.StateSyncHealthSnapshot{})
	if comparison.Conclusion != nano.StateSyncWorldRiskConclusionUnchanged {
		t.Fatalf("expected root package to expose world risk comparison alias, got %+v", comparison)
	}
}

func TestRootPackageExportsCombatStageAliases(t *testing.T) {
	var policy nano.CombatStateRecoveryPolicy
	if policy.RestoreControls || policy.ClearActiveSkillCastOnRecover {
		t.Fatalf("expected zero-value combat recovery policy alias to stay zero-value, got %+v", policy)
	}

	app := nano.New(nano.Config{})
	view := app.CombatStageView("nano-missing-player")
	if view.PlayerID != "nano-missing-player" || view.Stage != nano.CombatStageIdle {
		t.Fatalf("expected root app to expose combat stage view helper, got %+v", view)
	}

	sceneViews := app.SceneCombatStageViews("nano-missing-zone", "nano-missing-scene")
	if sceneViews != nil {
		t.Fatalf("expected empty root scene combat stage views to be nil, got %+v", sceneViews)
	}

	snapshot := app.BuildCombatStateSnapshot("nano-missing-player")
	if snapshot.Stage != nano.CombatStageIdle || snapshot.LastTransition != nil {
		t.Fatalf("expected root app to expose combat snapshot helper, got %+v", snapshot)
	}
	if transition := app.LastCombatStateTransition("nano-missing-player"); transition != nil {
		t.Fatalf("expected root app to expose nil last combat transition for missing player, got %+v", transition)
	}
}

func TestRootPackageExposesCombatDebugGMHelpers(t *testing.T) {
	if nano.CombatDebugGMCommandPlayerState != runtime.CombatDebugGMCommandPlayerState {
		t.Fatalf("expected root package to expose combat player-state gm command alias")
	}
	if nano.CombatDebugGMCommandSceneSummary != runtime.CombatDebugGMCommandSceneSummary {
		t.Fatalf("expected root package to expose combat scene-summary gm command alias")
	}

	app := nano.New(nano.Config{})
	if err := app.RegisterCombatDebugGMCommands(); err != nil {
		t.Fatalf("register combat debug gm commands from root app: %v", err)
	}
	result, err := app.GM().Execute(context.Background(), gm.Request{
		Name: nano.CombatDebugGMCommandPlayerState,
		Args: map[string]string{"playerId": "nano-missing-player"},
	})
	if err != nil {
		t.Fatalf("execute combat debug gm command from root app: %v", err)
	}
	snapshot, ok := result.Payload.(nano.CombatStateSnapshot)
	if !ok {
		t.Fatalf("expected root gm command to expose combat snapshot payload, got %#v", result.Payload)
	}
	if snapshot.Stage != nano.CombatStageIdle || snapshot.LastTransition != nil {
		t.Fatalf("expected missing player combat snapshot payload to stay idle/empty, got %+v", snapshot)
	}
}

func TestRootPackageExportsClosedResultRecoveryAliases(t *testing.T) {
	var tradeRepo nano.TradeArchiveRepository
	var closedRepo nano.ClosedAuctionListingRepository

	if tradeRepo != nil || closedRepo != nil {
		t.Fatalf("expected zero-value root repository aliases to be nil")
	}
	if nano.CompensationTaskKindTradeArchiveSave != runtime.CompensationTaskKindTradeArchiveSave {
		t.Fatalf("expected root package to expose trade archive compensation kind alias")
	}
	if nano.CompensationTaskKindClosedAuctionListingSave != runtime.CompensationTaskKindClosedAuctionListingSave {
		t.Fatalf("expected root package to expose closed auction compensation kind alias")
	}
	if nano.CompensationTargetKindTradeArchive != runtime.CompensationTargetKindTradeArchive {
		t.Fatalf("expected root package to expose trade archive compensation target alias")
	}
	if nano.CompensationTargetKindClosedAuctionListing != runtime.CompensationTargetKindClosedAuctionListing {
		t.Fatalf("expected root package to expose closed auction compensation target alias")
	}
}

func TestRootPackageExportsReviveDestinationAliases(t *testing.T) {
	if nano.ReviveDestinationKindGraveyard != runtime.ReviveDestinationKindGraveyard {
		t.Fatalf("expected root package to expose graveyard revive destination kind alias")
	}
	if nano.ReviveDestinationKindSafeZone != runtime.ReviveDestinationKindSafeZone {
		t.Fatalf("expected root package to expose safe zone revive destination kind alias")
	}

	destination := nano.ReviveDestination{
		Kind:    nano.ReviveDestinationKindSafeZone,
		ZoneID:  "zone",
		SceneID: "scene",
		X:       2,
		Y:       6,
	}
	if destination.Kind != runtime.ReviveDestinationKindSafeZone {
		t.Fatalf("expected root revive destination alias to map to runtime kind, got %+v", destination)
	}
}

func TestRootPackageExposesClosedResultQueryAPI(t *testing.T) {
	app := nano.New(nano.Config{})

	tradeRecords, err := app.QueryTradeArchives(nano.TradeArchiveQuery{PlayerID: "hero-nano"})
	if err != nil {
		t.Fatalf("query trade archives from root app: %v", err)
	}
	if tradeRecords.Total != 0 || tradeRecords.Offset != 0 || tradeRecords.Limit != 0 || tradeRecords.HasPrevious || tradeRecords.HasNext {
		t.Fatalf("expected empty runtime to return zero-value trade archive query result, got %+v", tradeRecords)
	}
	if tradeRecords.Items != nil {
		t.Fatalf("expected empty runtime to return nil trade archive items, got %+v", tradeRecords.Items)
	}

	closedListings, err := app.QueryClosedAuctionListings(nano.ClosedAuctionListingQuery{SellerID: "seller-nano"})
	if err != nil {
		t.Fatalf("query closed auction listings from root app: %v", err)
	}
	if closedListings.Total != 0 || closedListings.Offset != 0 || closedListings.Limit != 0 || closedListings.HasPrevious || closedListings.HasNext {
		t.Fatalf("expected empty runtime to return zero-value closed listing query result, got %+v", closedListings)
	}
	if closedListings.Items != nil {
		t.Fatalf("expected empty runtime to return nil closed listing items, got %+v", closedListings.Items)
	}
}
