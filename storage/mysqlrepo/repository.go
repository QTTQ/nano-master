// Package mysqlrepo 提供基于 MySQL 的玩家快照仓储实现。
//
// 它遵循 sqlrepo 相同的契约，使用 database/sql 标准接口，
// 允许接入任何兼容的 MySQL 驱动（如 go-sql-driver/mysql）。
//
// 使用方式：
//
//	import _ "github.com/go-sql-driver/mysql"
//	db, _ := sql.Open("mysql", "user:pass@tcp(127.0.0.1:3306)/game")
//	repo, _ := mysqlrepo.NewPlayerSnapshotRepository(db)
package mysqlrepo

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	rt "github.com/QTTQ/nano-master/runtime"
)

// PlayerSnapshotRepository 提供基于 MySQL 的玩家快照仓储。
// 它使用 INSERT ... ON DUPLICATE KEY UPDATE 实现乐观写入。
type PlayerSnapshotRepository struct {
	db *sql.DB
}

// NewPlayerSnapshotRepository 创建 MySQL 玩家快照仓储。
// 调用时会自动初始化所需表结构。
func NewPlayerSnapshotRepository(db *sql.DB) (*PlayerSnapshotRepository, error) {
	if db == nil {
		return nil, errors.New("mysql db is required")
	}
	repo := &PlayerSnapshotRepository{db: db}
	if err := repo.init(); err != nil {
		return nil, fmt.Errorf("mysqlrepo init: %w", err)
	}
	return repo, nil
}

func (r *PlayerSnapshotRepository) init() error {
	_, err := r.db.Exec(`
CREATE TABLE IF NOT EXISTS player_snapshots (
    player_id     VARCHAR(64) NOT NULL PRIMARY KEY,
    version       BIGINT UNSIGNED NOT NULL DEFAULT 0,
    snapshot_json MEDIUMTEXT NOT NULL,
    updated_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	return err
}

// Load 读取一个玩家快照。
func (r *PlayerSnapshotRepository) Load(playerID string) (rt.PlayerSnapshot, error) {
	row := r.db.QueryRow(
		`SELECT version, snapshot_json FROM player_snapshots WHERE player_id = ?`, playerID)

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
func (r *PlayerSnapshotRepository) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(
		`INSERT INTO player_snapshots (player_id, version, snapshot_json)
		 VALUES (?, ?, ?)
		 ON DUPLICATE KEY UPDATE version = VALUES(version), snapshot_json = VALUES(snapshot_json)`,
		playerID, snapshot.Version+1, payload)
	return err
}

// SaveVersioned 按预期版本保存一个玩家快照。
// 当当前版本与 expectedVersion 不一致时返回版本冲突错误。
func (r *PlayerSnapshotRepository) SaveVersioned(playerID string, snapshot rt.PlayerSnapshot, expectedVersion uint64) (rt.PlayerSnapshot, error) {
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}

	result, err := r.db.Exec(
		`INSERT INTO player_snapshots (player_id, version, snapshot_json)
		 VALUES (?, ?, ?)
		 ON DUPLICATE KEY UPDATE
		     version = IF(version = ?, version + 1, version),
		     snapshot_json = IF(version = ?, ?, snapshot_json)`,
		playerID, expectedVersion+1, payload,
		expectedVersion, expectedVersion, payload)
	if err != nil {
		return rt.PlayerSnapshot{}, err
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		// 检查是否版本冲突
		current, loadErr := r.Load(playerID)
		if loadErr == nil && current.Version != expectedVersion {
			return rt.PlayerSnapshot{}, fmt.Errorf("%w: expected %d, current %d",
				rt.ErrPlayerSnapshotVersionConflict, expectedVersion, current.Version)
		}
	}

	snapshot.Version = expectedVersion + 1
	return snapshot, nil
}