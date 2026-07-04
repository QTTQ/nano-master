package shardrepo_test

import (
	"errors"
	"strings"
	"testing"

	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/storage/shardrepo"
)

type shardSnapshotRepositoryStub struct {
	snapshots map[string]rt.PlayerSnapshot
	loadCalls []string
	saveCalls []string
}

func (r *shardSnapshotRepositoryStub) Load(playerID string) (rt.PlayerSnapshot, error) {
	r.loadCalls = append(r.loadCalls, playerID)
	if r.snapshots == nil {
		return rt.PlayerSnapshot{}, nil
	}
	return r.snapshots[playerID], nil
}

func (r *shardSnapshotRepositoryStub) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	if r.snapshots == nil {
		r.snapshots = map[string]rt.PlayerSnapshot{}
	}
	r.saveCalls = append(r.saveCalls, playerID)
	r.snapshots[playerID] = snapshot
	return nil
}

func (r *shardSnapshotRepositoryStub) SaveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64) (rt.PlayerSnapshot, error) {
	current := r.snapshots[playerID]
	if current.Version != expectedVersion {
		return rt.PlayerSnapshot{}, rt.ErrPlayerSnapshotVersionConflict
	}
	snapshot.PlayerID = playerID
	snapshot.Version = expectedVersion + 1
	if err := r.Save(playerID, snapshot); err != nil {
		return rt.PlayerSnapshot{}, err
	}
	return snapshot, nil
}

func TestPlayerSnapshotRepositoryRoutesLoadAndSaveByShard(t *testing.T) {
	east := &shardSnapshotRepositoryStub{
		snapshots: map[string]rt.PlayerSnapshot{
			"east-hero": {
				PlayerID: "east-hero",
				ZoneID:   "east-zone",
				SceneID:  "east-scene",
				Version:  2,
			},
		},
	}
	west := &shardSnapshotRepositoryStub{}

	repo, err := shardrepo.NewPlayerSnapshotRepository(
		rt.PlayerSnapshotShardRouterFunc(func(playerID string) (string, error) {
			if strings.HasPrefix(playerID, "east-") {
				return "east", nil
			}
			return "west", nil
		}),
		map[string]rt.VersionedPlayerSnapshotRepository{
			"east": east,
			"west": west,
		},
	)
	if err != nil {
		t.Fatalf("new sharded snapshot repo: %v", err)
	}

	loaded, err := repo.Load("east-hero")
	if err != nil {
		t.Fatalf("load east snapshot: %v", err)
	}
	if loaded.ZoneID != "east-zone" || len(east.loadCalls) != 1 || len(west.loadCalls) != 0 {
		t.Fatalf("expected east shard load only, got loaded=%+v east=%v west=%v", loaded, east.loadCalls, west.loadCalls)
	}

	saved, err := repo.SaveVersioned("west-hero", rt.PlayerSnapshot{
		PlayerID: "west-hero",
		ZoneID:   "west-zone",
		SceneID:  "west-scene",
	}, 0)
	if err != nil {
		t.Fatalf("save west snapshot: %v", err)
	}
	if saved.Version != 1 {
		t.Fatalf("expected saved version 1, got %d", saved.Version)
	}
	if len(west.saveCalls) != 1 || west.snapshots["west-hero"].ZoneID != "west-zone" {
		t.Fatalf("expected west shard save only, got calls=%v snapshot=%+v", west.saveCalls, west.snapshots["west-hero"])
	}
}

func TestPlayerSnapshotRepositoryReturnsShardError(t *testing.T) {
	repo, err := shardrepo.NewPlayerSnapshotRepository(
		rt.PlayerSnapshotShardRouterFunc(func(string) (string, error) {
			return "missing", nil
		}),
		map[string]rt.VersionedPlayerSnapshotRepository{},
	)
	if err != nil {
		t.Fatalf("new sharded snapshot repo: %v", err)
	}

	_, err = repo.Load("hero")
	if !errors.Is(err, rt.ErrPlayerSnapshotShardNotFound) {
		t.Fatalf("expected shard not found error, got %v", err)
	}
}

func TestModuloPlayerSnapshotShardRouterRejectsEmptyPlayerID(t *testing.T) {
	router, err := shardrepo.NewModuloPlayerSnapshotShardRouter("shard-a", "shard-b")
	if err != nil {
		t.Fatalf("new modulo router: %v", err)
	}

	if _, err := router.RoutePlayerSnapshotShard(""); err == nil {
		t.Fatalf("expected empty player id to fail")
	}
}
