package sqlrepo

import (
	"database/sql"
	"encoding/json"
	"errors"

	rt "github.com/QTTQ/nano-masterai/runtime"
)

// PlayerSnapshotRepository 提供基于 database/sql 的玩家聚合仓储样板。
// 它用于说明真实数据库接入时应该如何围绕玩家聚合、版本号和乐观锁边界组织代码。
type PlayerSnapshotRepository struct {
	db *sql.DB
	tx *sql.Tx
}

// NewPlayerSnapshotRepository 创建一个 SQL 风格的玩家快照仓储。
// 调用时会自动初始化所需表结构，方便直接拿来做本地样板或集成测试。
func NewPlayerSnapshotRepository(db *sql.DB) (*PlayerSnapshotRepository, error) {
	if db == nil {
		return nil, errors.New("sql db is required")
	}
	repo := &PlayerSnapshotRepository{db: db}
	if err := repo.init(); err != nil {
		return nil, err
	}
	return repo, nil
}

// Load 读取一个玩家快照。
func (r *PlayerSnapshotRepository) Load(playerID string) (rt.PlayerSnapshot, error) {
	row := r.queryRow(`
SELECT version, snapshot_json
FROM player_snapshots
WHERE player_id = ?
`, playerID)

	var (
		version uint64
		payload []byte
	)
	if err := row.Scan(&version, &payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rt.PlayerSnapshot{}, nil
		}
		return rt.PlayerSnapshot{}, err
	}

	var snapshot rt.PlayerSnapshot
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		return rt.PlayerSnapshot{}, err
	}
	snapshot.Version = version
	return snapshot, nil
}

// Save 无条件保存一个玩家快照。
// 这个入口保留给简单样板和手工导入使用；需要并发保护时应优先使用 SaveVersioned。
func (r *PlayerSnapshotRepository) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	_, err := r.saveVersioned(playerID, snapshot, 0, false)
	return err
}

// SaveVersioned 按预期版本保存一个玩家快照。
// 当当前版本与 expectedVersion 不一致时返回版本冲突错误。
func (r *PlayerSnapshotRepository) SaveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64) (rt.PlayerSnapshot, error) {
	return r.saveVersioned(playerID, snapshot, expectedVersion, true)
}

func (r *PlayerSnapshotRepository) saveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64, checkVersion bool) (rt.PlayerSnapshot, error) {
	if r.tx != nil {
		return r.saveVersionedInTx(r.tx, playerID, snapshot, expectedVersion, checkVersion)
	}
	tx, err := r.db.Begin()
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	var currentVersion uint64
	row := tx.QueryRow(`
SELECT version
FROM player_snapshots
WHERE player_id = ?
`, playerID)
	switch err := row.Scan(&currentVersion); {
	case errors.Is(err, sql.ErrNoRows):
		currentVersion = 0
	case err != nil:
		return rt.PlayerSnapshot{}, err
	}

	if checkVersion && currentVersion != expectedVersion {
		return rt.PlayerSnapshot{}, rt.ErrPlayerSnapshotVersionConflict
	}

	nextVersion := snapshot.Version
	if checkVersion {
		nextVersion = expectedVersion + 1
	}
	if nextVersion == 0 {
		nextVersion = currentVersion
	}
	snapshot.PlayerID = playerID
	snapshot.Version = nextVersion

	payload, err := json.Marshal(snapshot)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}

	if currentVersion == 0 {
		_, err = tx.Exec(`
INSERT INTO player_snapshots (player_id, version, snapshot_json)
VALUES (?, ?, ?)
`, playerID, nextVersion, payload)
	} else {
		_, err = tx.Exec(`
UPDATE player_snapshots
SET version = ?, snapshot_json = ?
WHERE player_id = ?
`, nextVersion, payload, playerID)
	}
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}

	if err := tx.Commit(); err != nil {
		return rt.PlayerSnapshot{}, err
	}
	tx = nil
	return snapshot, nil
}

// WithinTx 在同一个 SQL 事务里执行一组聚合提交。
// 它用于为玩家快照保存、奖励发放或交易结算提供最小“同事务提交”样板。
func (r *PlayerSnapshotRepository) WithinTx(fn func(txRepo *PlayerSnapshotRepository) error) error {
	if r == nil {
		return errors.New("sql snapshot repo is required")
	}
	if r.db == nil {
		return errors.New("sql db is required")
	}
	if fn == nil {
		return nil
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	txRepo := &PlayerSnapshotRepository{
		db: r.db,
		tx: tx,
	}
	if err := fn(txRepo); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

// WithinPlayerSnapshotTx 以运行时通用接口暴露玩家快照事务入口。
// 保存编排层可以通过它复用 SQL 仓储已有的事务执行器，而不必感知具体仓储类型。
func (r *PlayerSnapshotRepository) WithinPlayerSnapshotTx(fn func(txRepo rt.PlayerSnapshotRepository) error) error {
	return r.WithinTx(func(txRepo *PlayerSnapshotRepository) error {
		return fn(txRepo)
	})
}

func (r *PlayerSnapshotRepository) init() error {
	_, err := r.exec(`
CREATE TABLE IF NOT EXISTS player_snapshots (
	player_id TEXT PRIMARY KEY,
	version INTEGER NOT NULL,
	snapshot_json BLOB NOT NULL
)
`)
	return err
}

func (r *PlayerSnapshotRepository) saveVersionedInTx(tx *sql.Tx, playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64, checkVersion bool) (rt.PlayerSnapshot, error) {
	var currentVersion uint64
	row := tx.QueryRow(`
SELECT version
FROM player_snapshots
WHERE player_id = ?
`, playerID)
	switch err := row.Scan(&currentVersion); {
	case errors.Is(err, sql.ErrNoRows):
		currentVersion = 0
	case err != nil:
		return rt.PlayerSnapshot{}, err
	}

	if checkVersion && currentVersion != expectedVersion {
		return rt.PlayerSnapshot{}, rt.ErrPlayerSnapshotVersionConflict
	}

	nextVersion := snapshot.Version
	if checkVersion {
		nextVersion = expectedVersion + 1
	}
	if nextVersion == 0 {
		nextVersion = currentVersion
	}
	snapshot.PlayerID = playerID
	snapshot.Version = nextVersion

	payload, err := json.Marshal(snapshot)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}

	if currentVersion == 0 {
		_, err = tx.Exec(`
INSERT INTO player_snapshots (player_id, version, snapshot_json)
VALUES (?, ?, ?)
`, playerID, nextVersion, payload)
	} else {
		_, err = tx.Exec(`
UPDATE player_snapshots
SET version = ?, snapshot_json = ?
WHERE player_id = ?
`, nextVersion, payload, playerID)
	}
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}
	return snapshot, nil
}

func (r *PlayerSnapshotRepository) queryRow(query string, args ...any) *sql.Row {
	if r.tx != nil {
		return r.tx.QueryRow(query, args...)
	}
	return r.db.QueryRow(query, args...)
}

func (r *PlayerSnapshotRepository) exec(query string, args ...any) (sql.Result, error) {
	if r.tx != nil {
		return r.tx.Exec(query, args...)
	}
	return r.db.Exec(query, args...)
}
