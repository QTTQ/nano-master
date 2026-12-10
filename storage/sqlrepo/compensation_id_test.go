package sqlrepo_test

import (
	"database/sql"
	"testing"
	"time"

	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/storage/sqlrepo"
)

// newCompensationDB 创建一个内存库并返回补偿任务仓储。
func newCompensationDB(t *testing.T) *sqlrepo.CompensationTaskStore {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo, err := sqlrepo.NewCompensationTaskStore(db)
	if err != nil {
		t.Fatalf("new sql compensation store: %v", err)
	}
	return repo
}

// TestCreateCompensationTasksInSameTickKeepsAllTasks 验证同一时钟粒度内连续创建的多条补偿任务
// 不会互相覆盖。
//
// 背景：补偿任务承载玩家快照保存等资产补偿请求，ID 碰撞会让后创建的任务
// 通过 ON CONFLICT 静默覆盖先创建的任务，导致玩家资产丢失且无人察觉。
// 时钟粒度较粗的平台（例如 Windows）上，连续调用 time.Now() 可能返回相同纳秒值，
// 因此生成算法必须在时间戳之外再引入进程内序号与随机熵。
func TestCreateCompensationTasksInSameTickKeepsAllTasks(t *testing.T) {
	repo := newCompensationDB(t)

	const total = 50
	created := make([]string, 0, total)
	for i := 0; i < total; i++ {
		task, err := repo.CreateCompensationTask(rt.CompensationTask{
			Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
			PlayerID: "hero-burst",
			Targets: []rt.CompensationTarget{
				{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-burst", ShardID: "shard-a"},
			},
			CreatedAt:     time.Unix(100, 0),
			NextAttemptAt: time.Unix(100, 0),
		})
		if err != nil {
			t.Fatalf("create task %d: %v", i, err)
		}
		created = append(created, task.ID)
	}

	seen := make(map[string]struct{}, total)
	for _, id := range created {
		if _, dup := seen[id]; dup {
			t.Fatalf("generated duplicate compensation task id %q within one burst", id)
		}
		seen[id] = struct{}{}
	}

	all := repo.QueryCompensationTasks(rt.CompensationTaskQuery{
		ShardID: "shard-a",
		Status:  rt.CompensationTaskStatusPending,
	})
	if len(all) != total {
		t.Fatalf("stored compensation tasks = %d, want %d（任务被静默覆盖）", len(all), total)
	}
}

// TestCreateCompensationTaskKeepsCallerProvidedID 验证调用方显式指定 ID 时不会被改写。
func TestCreateCompensationTaskKeepsCallerProvidedID(t *testing.T) {
	repo := newCompensationDB(t)

	task, err := repo.CreateCompensationTask(rt.CompensationTask{
		ID:       "comp-explicit",
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "hero-explicit",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "hero-explicit", ShardID: "shard-a"},
		},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if task.ID != "comp-explicit" {
		t.Fatalf("task id = %q, want comp-explicit", task.ID)
	}
}
