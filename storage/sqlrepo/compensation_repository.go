package sqlrepo

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/storage/idgen"
)

// compensationIDAttempts 是生成补偿任务 ID 时的最大重试次数。
const compensationIDAttempts = 8

// CompensationTaskStore 提供基于 database/sql 的补偿任务仓储样板。
// 它把补偿任务落到独立表中，方便跨重启、跨节点回放以及后续接入真实后台任务治理。
type CompensationTaskStore struct {
	db *sql.DB
}

// NewCompensationTaskStore 创建一个 SQL 风格的补偿任务仓储。
// 调用时会自动初始化所需表结构，方便直接拿来做本地样板或集成测试。
func NewCompensationTaskStore(db *sql.DB) (*CompensationTaskStore, error) {
	if db == nil {
		return nil, errors.New("sql db is required")
	}
	store := &CompensationTaskStore{db: db}
	if err := store.init(); err != nil {
		return nil, err
	}
	return store, nil
}

// CreateCompensationTask 创建一条补偿任务。
func (s *CompensationTaskStore) CreateCompensationTask(task rt.CompensationTask) (rt.CompensationTask, error) {
	now := time.Now()
	task = normalizeSQLCompensationTask(task, now)
	if task.ID == "" {
		// 补偿任务承载玩家资产补偿，ID 碰撞会让新任务按主键静默覆盖旧任务，
		// 因此生成后必须确认尚未被占用；idgen 已保证进程内不重复，这里只做落库前的兜底。
		for attempt := 0; attempt < compensationIDAttempts; attempt++ {
			candidate := idgen.New("comp")
			if _, exists := s.LoadCompensationTask(candidate); !exists {
				task.ID = candidate
				break
			}
		}
		if task.ID == "" {
			return rt.CompensationTask{}, errors.New("compensation task id generation exhausted")
		}
	}
	if err := s.save(task); err != nil {
		return rt.CompensationTask{}, err
	}
	return task, nil
}

// LoadCompensationTask 按任务 ID 读取一条补偿任务。
func (s *CompensationTaskStore) LoadCompensationTask(taskID string) (rt.CompensationTask, bool) {
	row := s.db.QueryRow(`
SELECT task_json
FROM compensation_tasks
WHERE task_id = ?
`, taskID)

	var payload []byte
	if err := row.Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rt.CompensationTask{}, false
		}
		return rt.CompensationTask{}, false
	}
	var task rt.CompensationTask
	if err := json.Unmarshal(payload, &task); err != nil {
		return rt.CompensationTask{}, false
	}
	return task, true
}

// ListDueCompensationTasks 列出当前到期可回放的补偿任务。
func (s *CompensationTaskStore) ListDueCompensationTasks(limit int, now time.Time) []rt.CompensationTask {
	query := `
SELECT task_json
FROM compensation_tasks
WHERE status != ? AND next_attempt_at <= ?
ORDER BY created_at ASC, task_id ASC
`
	args := []any{string(rt.CompensationTaskStatusCompleted), now.UnixNano()}
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()

	out := make([]rt.CompensationTask, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			continue
		}
		var task rt.CompensationTask
		if err := json.Unmarshal(payload, &task); err != nil {
			continue
		}
		out = append(out, task)
	}
	return out
}

// QueryCompensationTasks 按条件筛选补偿任务。
// SQL 样板当前优先固定查询契约，先按创建顺序读取后再做 shard/kind/status 过滤，后续可替换成带索引的真实实现。
func (s *CompensationTaskStore) QueryCompensationTasks(query rt.CompensationTaskQuery) []rt.CompensationTask {
	rows, err := s.db.Query(`
SELECT task_json
FROM compensation_tasks
ORDER BY created_at ASC, task_id ASC
`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	out := make([]rt.CompensationTask, 0)
	skipped := 0
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			continue
		}
		var task rt.CompensationTask
		if err := json.Unmarshal(payload, &task); err != nil {
			continue
		}
		if !matchesSQLCompensationQuery(task, query) {
			continue
		}
		if query.Offset > 0 && skipped < query.Offset {
			skipped++
			continue
		}
		out = append(out, task)
		if query.Limit > 0 && len(out) >= query.Limit {
			break
		}
	}
	return out
}

// MarkCompensationTaskCompleted 把一条补偿任务标记为成功完成。
func (s *CompensationTaskStore) MarkCompensationTaskCompleted(taskID string) error {
	task, ok := s.LoadCompensationTask(taskID)
	if !ok {
		return rt.ErrCompensationTaskNotFound
	}
	task.Status = rt.CompensationTaskStatusCompleted
	task.UpdatedAt = time.Now()
	task.NextAttemptAt = time.Time{}
	return s.save(task)
}

// MarkCompensationTaskFailed 记录一次补偿任务失败，并把任务重新留在待回放状态。
func (s *CompensationTaskStore) MarkCompensationTaskFailed(taskID string, lastError string, nextAttemptAt time.Time) error {
	task, ok := s.LoadCompensationTask(taskID)
	if !ok {
		return rt.ErrCompensationTaskNotFound
	}
	task.Status = rt.CompensationTaskStatusPending
	task.Attempt++
	task.LastError = lastError
	task.UpdatedAt = time.Now()
	if nextAttemptAt.IsZero() {
		nextAttemptAt = task.UpdatedAt
	}
	task.NextAttemptAt = nextAttemptAt
	return s.save(task)
}

func (s *CompensationTaskStore) save(task rt.CompensationTask) error {
	payload, err := json.Marshal(task)
	if err != nil {
		return err
	}
	nextAttemptAt := task.NextAttemptAt.UnixNano()
	if task.NextAttemptAt.IsZero() {
		nextAttemptAt = 0
	}
	createdAt := task.CreatedAt.UnixNano()
	updatedAt := task.UpdatedAt.UnixNano()
	_, err = s.db.Exec(`
INSERT INTO compensation_tasks (task_id, status, next_attempt_at, created_at, updated_at, task_json)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(task_id) DO UPDATE SET
	status = excluded.status,
	next_attempt_at = excluded.next_attempt_at,
	updated_at = excluded.updated_at,
	task_json = excluded.task_json
`, task.ID, string(task.Status), nextAttemptAt, createdAt, updatedAt, payload)
	return err
}

func (s *CompensationTaskStore) init() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS compensation_tasks (
	task_id TEXT PRIMARY KEY,
	status TEXT NOT NULL,
	next_attempt_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	task_json BLOB NOT NULL
)
`)
	return err
}

func normalizeSQLCompensationTask(task rt.CompensationTask, now time.Time) rt.CompensationTask {
	if task.Status == "" {
		task.Status = rt.CompensationTaskStatusPending
	}
	if task.Attempt <= 0 {
		task.Attempt = 1
	}
	if task.NextAttemptAt.IsZero() {
		task.NextAttemptAt = now
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	return task
}

func matchesSQLCompensationQuery(task rt.CompensationTask, query rt.CompensationTaskQuery) bool {
	if query.Kind != "" && task.Kind != query.Kind {
		return false
	}
	if query.Status != "" && task.Status != query.Status {
		return false
	}
	if query.ShardID != "" {
		for _, target := range task.Targets {
			if target.ShardID == query.ShardID {
				return true
			}
		}
		return false
	}
	return true
}
