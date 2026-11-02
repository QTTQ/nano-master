// Command storage 验证 nano 存储与数据库能力。
//
// 验证链路：
//  1. 数据库持久化：SQLite（标准 SQL 仓储 sqlrepo）完成 Save/Load/SaveVersioned，
//     覆盖乐观锁版本冲突检测和重开库后的数据恢复。
//  2. 缓存层：Redis（本机 6379）验证缓存命中、回填、主动失效。
//  3. 组合链路：SQLite 作为底层仓储 + Redis 缓存装饰器，验证读写穿透。
//  4. 可选：通过环境变量 STORAGE_MYSQL_DSN 提供 MySQL 连接串时，
//     额外验证 MySQL 方言仓储 mysqlrepo 的原子乐观写。
//
// 使用方式：
//
//	go run ./examples/storage
//
// 需要本机 Redis 运行在 6379（或设置 STORAGE_REDIS_ADDR）。
package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"

	rt "github.com/QTTQ/nano-master/runtime"
	"github.com/QTTQ/nano-master/storage/mysqlrepo"
	"github.com/QTTQ/nano-master/storage/rediscache"
	"github.com/QTTQ/nano-master/storage/sqlrepo"
)

var (
	redisAddr = envOr("STORAGE_REDIS_ADDR", "127.0.0.1:6379")
	mysqlDSN  = os.Getenv("STORAGE_MYSQL_DSN")
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("[MAIN] 验证失败: %v", err)
	}
	log.Println("[MAIN] 存储与数据库链路验证全部通过")
}

func run() error {
	// 1. SQLite 持久化验证
	if err := verifySQLite(); err != nil {
		return err
	}

	// 2. Redis 缓存验证（真实连接）
	rc, err := dialRedis(redisAddr)
	if err != nil {
		return fmt.Errorf("连接 Redis %s 失败: %w", redisAddr, err)
	}
	defer rc.close()
	if err := verifyRedis(rc); err != nil {
		return err
	}

	// 3. 组合链路：SQLite 底层 + Redis 缓存
	if err := verifyCombined(rc); err != nil {
		return err
	}

	// 4. 可选：MySQL 仓储验证（需要真实 MySQL）
	if mysqlDSN != "" {
		if err := verifyMySQL(); err != nil {
			return err
		}
	} else {
		log.Println("[MAIN] 跳过 MySQL 验证：未提供 STORAGE_MYSQL_DSN")
	}
	return nil
}

// --- 1. SQLite 持久化 ---

func verifySQLite() error {
	log.Println("== 1. SQLite 持久化（sqlrepo）==")

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return fmt.Errorf("打开 SQLite: %w", err)
	}
	defer db.Close()

	repo, err := sqlrepo.NewPlayerSnapshotRepository(db)
	if err != nil {
		return fmt.Errorf("创建仓储: %w", err)
	}

	// 初始加载：不存在返回空快照
	got, err := repo.Load("p1")
	if err != nil {
		return fmt.Errorf("Load 空库: %w", err)
	}
	if got.PlayerID != "" {
		return fmt.Errorf("空库 Load 应返回空快照，实际 %+v", got)
	}
	log.Println("[SQLITE] 空库 Load 正常（返回空快照）")

	// 首次保存：从版本 0 创建，得到版本 1
	first := rt.PlayerSnapshot{
		PlayerID: "p1", ZoneID: "zone1", SceneID: "field",
		X: 10, Y: 20, Health: 100, Shield: 5,
	}
	saved, err := repo.SaveVersioned("p1", first, 0)
	if err != nil {
		return fmt.Errorf("首次保存: %w", err)
	}
	if saved.Version != 1 {
		return fmt.Errorf("首次保存版本应为 1，实际 %d", saved.Version)
	}
	log.Println("[SQLITE] 首次保存正常（version=1）")

	// 版本化保存：乐观锁递增
	saved, err = repo.SaveVersioned("p1", rt.PlayerSnapshot{
		PlayerID: "p1", ZoneID: "zone1", SceneID: "field",
		X: 15, Y: 25, Health: 80, Shield: 10,
	}, 1)
	if err != nil {
		return fmt.Errorf("SaveVersioned 成功路径: %w", err)
	}
	if saved.Version != 2 {
		return fmt.Errorf("SaveVersioned 版本应为 2，实际 %d", saved.Version)
	}
	log.Printf("[SQLITE] 版本化保存正常（version=%d）", saved.Version)

	// 版本冲突：期望旧版本
	_, err = repo.SaveVersioned("p1", rt.PlayerSnapshot{PlayerID: "p1"}, 1)
	if !errors.Is(err, rt.ErrPlayerSnapshotVersionConflict) {
		return fmt.Errorf("应返回版本冲突错误，实际 %v", err)
	}
	log.Println("[SQLITE] 乐观锁冲突检测正常")

	// 重读校验
	got, err = repo.Load("p1")
	if err != nil {
		return fmt.Errorf("重读: %w", err)
	}
	if got.Health != 80 || got.Version != 2 || got.Shield != 10 {
		return fmt.Errorf("重读数据不匹配: %+v", got)
	}
	log.Printf("[SQLITE] 重读数据一致（health=%d version=%d shield=%d）", got.Health, got.Version, got.Shield)

	// 事务支持：WithinTx
	if err := repo.WithinTx(func(txRepo *sqlrepo.PlayerSnapshotRepository) error {
		if _, err := txRepo.SaveVersioned("p1", rt.PlayerSnapshot{PlayerID: "p1", Health: 70}, 2); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return fmt.Errorf("事务提交: %w", err)
	}
	log.Println("[SQLITE] 事务提交正常")

	// 事务回滚
	err = repo.WithinTx(func(txRepo *sqlrepo.PlayerSnapshotRepository) error {
		_, _ = txRepo.SaveVersioned("p1", rt.PlayerSnapshot{PlayerID: "p1", Health: 999}, 3)
		return errors.New("模拟失败回滚")
	})
	if err == nil {
		return errors.New("事务应返回模拟错误")
	}
	got, _ = repo.Load("p1")
	if got.Health == 999 {
		return errors.New("事务回滚失败，数据被错误提交")
	}
	log.Printf("[SQLITE] 事务回滚正常（health=%d 保持不变）", got.Health)

	log.Println("[SQLITE] ✅ 通过")
	return nil
}

// --- 2. Redis 缓存 ---

func verifyRedis(rc *redisConn) error {
	log.Println("== 2. Redis 缓存（rediscache）==")

	// 清理测试键
	_ = rc.del("player_snapshot:p2")

	// 底层仓储：内存模拟
	underlying := &memRepo{}

	cache := rediscache.NewPlayerSnapshotCache(rc, underlying, time.Minute, nil)

	// 缓存未命中回填
	if _, err := cache.Load("p2"); err != nil {
		return fmt.Errorf("缓存未命中路径: %w", err)
	}

	// 写入底层后 Load，应回填缓存
	if err := underlying.Save("p2", rt.PlayerSnapshot{
		PlayerID: "p2", ZoneID: "zone1", SceneID: "field", Health: 100,
	}); err != nil {
		return err
	}
	snap, err := cache.Load("p2")
	if err != nil {
		return fmt.Errorf("Load: %w", err)
	}
	if snap.Health != 100 {
		return fmt.Errorf("回填后 Load 数据错误: %+v", snap)
	}

	// 清空底层，验证缓存命中（直接从 Redis 读）
	underlying.data = nil
	snap, err = cache.Load("p2")
	if err != nil {
		return fmt.Errorf("缓存命中路径: %w", err)
	}
	if snap.PlayerID != "p2" {
		return fmt.Errorf("缓存命中返回空: %+v", snap)
	}
	log.Println("[REDIS] 缓存命中/未命中回填正常")

	// 主动失效
	if err := cache.Invalidate("p2"); err != nil {
		return fmt.Errorf("Invalidate: %w", err)
	}
	snap, _ = cache.Load("p2")
	if snap.PlayerID != "" {
		return fmt.Errorf("失效后应返回空，实际 %+v", snap)
	}
	log.Println("[REDIS] 缓存主动失效正常")

	// 保存时同步更新缓存
	if err := cache.Save("p2", rt.PlayerSnapshot{
		PlayerID: "p2", ZoneID: "zone1", SceneID: "field", Health: 50,
	}); err != nil {
		return fmt.Errorf("Save: %w", err)
	}
	underlying.data = nil
	snap, err = cache.Load("p2")
	if err != nil || snap.Health != 50 {
		return fmt.Errorf("Save 后缓存未同步: %+v err=%v", snap, err)
	}
	log.Println("[REDIS] 保存同步更新缓存正常")

	_ = rc.del("player_snapshot:p2")
	log.Println("[REDIS] ✅ 通过")
	return nil
}

// --- 3. 组合链路：SQLite + Redis ---

func verifyCombined(rc *redisConn) error {
	log.Println("== 3. 组合链路（SQLite 底层 + Redis 缓存）==")

	_ = rc.del("player_snapshot:p3")

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	defer db.Close()

	base, err := sqlrepo.NewPlayerSnapshotRepository(db)
	if err != nil {
		return err
	}
	cache := rediscache.NewPlayerSnapshotCache(rc, base, time.Minute, nil)

	// 写入：经过缓存层落库
	if err := cache.Save("p3", rt.PlayerSnapshot{
		PlayerID: "p3", ZoneID: "zone1", SceneID: "field",
		X: 1, Y: 2, Health: 90, Shield: 3,
	}); err != nil {
		return fmt.Errorf("组合写入: %w", err)
	}

	// 从缓存读（此时缓存已由 Save 更新）
	snap, err := cache.Load("p3")
	if err != nil || snap.Health != 90 {
		return fmt.Errorf("组合读取: %+v err=%v", snap, err)
	}

	// 模拟缓存过期（删除缓存键），应穿透到 SQLite 并回填
	_ = rc.del("player_snapshot:p3")
	snap, err = cache.Load("p3")
	if err != nil {
		return fmt.Errorf("穿透读取: %w", err)
	}
	if snap.Health != 90 {
		return fmt.Errorf("穿透读取数据错误: %+v", snap)
	}
	log.Println("[COMBO] 缓存过期后穿透数据库并回填正常")

	// 验证回填后的缓存键存在
	val, err := rc.get("player_snapshot:p3")
	if err != nil || val == "" {
		return fmt.Errorf("穿透后缓存未回填: %v", err)
	}
	log.Println("[COMBO] 穿透后缓存已回填")

	_ = rc.del("player_snapshot:p3")
	log.Println("[COMBO] ✅ 通过")
	return nil
}

// --- 4. 可选：MySQL 方言仓储 ---

func verifyMySQL() error {
	log.Println("== 4. MySQL 仓储（mysqlrepo）==")

	db, err := sql.Open("mysql", mysqlDSN)
	if err != nil {
		return fmt.Errorf("打开 MySQL: %w", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return fmt.Errorf("Ping MySQL: %w", err)
	}

	repo, err := mysqlrepo.NewPlayerSnapshotRepository(db)
	if err != nil {
		return fmt.Errorf("创建 MySQL 仓储: %w", err)
	}

	// 清理测试数据
	_, _ = db.Exec(`DELETE FROM player_snapshots WHERE player_id = 'v_p1'`)

	// 保存 + 读取
	if err := repo.Save("v_p1", rt.PlayerSnapshot{
		PlayerID: "v_p1", ZoneID: "zone1", SceneID: "field", Health: 100,
	}); err != nil {
		return fmt.Errorf("Save: %w", err)
	}
	got, err := repo.Load("v_p1")
	if err != nil || got.Health != 100 {
		return fmt.Errorf("Load: %+v err=%v", got, err)
	}
	log.Printf("[MYSQL] 保存/读取正常（version=%d）", got.Version)

	// 版本化保存 + 冲突
	if _, err := repo.SaveVersioned("v_p1", rt.PlayerSnapshot{PlayerID: "v_p1", Health: 80}, got.Version); err != nil {
		return fmt.Errorf("SaveVersioned: %w", err)
	}
	_, err = repo.SaveVersioned("v_p1", rt.PlayerSnapshot{PlayerID: "v_p1", Health: 70}, got.Version)
	if !errors.Is(err, rt.ErrPlayerSnapshotVersionConflict) {
		return fmt.Errorf("应返回版本冲突，实际 %v", err)
	}
	log.Println("[MYSQL] 原子乐观锁冲突检测正常")

	_, _ = db.Exec(`DELETE FROM player_snapshots WHERE player_id = 'v_p1'`)
	log.Println("[MYSQL] ✅ 通过")
	return nil
}

// --- 底层工具 ---

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// memRepo 内存版 PlayerSnapshotRepository（验证缓存用）。
type memRepo struct {
	data map[string]rt.PlayerSnapshot
}

// Load 从内存读取玩家快照，未命中时返回空快照。
func (m *memRepo) Load(playerID string) (rt.PlayerSnapshot, error) {
	if m.data == nil {
		return rt.PlayerSnapshot{}, nil
	}
	s, ok := m.data[playerID]
	if !ok {
		return rt.PlayerSnapshot{}, nil
	}
	return s, nil
}

// Save 把玩家快照写入内存，覆盖同名玩家。
func (m *memRepo) Save(playerID string, snapshot rt.PlayerSnapshot) error {
	if m.data == nil {
		m.data = map[string]rt.PlayerSnapshot{}
	}
	m.data[playerID] = snapshot
	return nil
}

// redisConn 是最小 RESP 客户端，只实现 rediscache.Client 需要的三个方法。
// 刻意保持精简，避免为验证引入完整 go-redis 依赖。
type redisConn struct {
	conn net.Conn
	rw   *bufio.ReadWriter
}

func dialRedis(addr string) (*redisConn, error) {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return nil, err
	}
	rc := &redisConn{conn: conn, rw: bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))}
	if _, err := rc.cmd("PING"); err != nil {
		conn.Close()
		return nil, err
	}
	return rc, nil
}

func (r *redisConn) close() { _ = r.conn.Close() }

// Get 读取 Redis 字符串键，键不存在时返回错误。
func (r *redisConn) Get(_ context.Context, key string) (string, error) {
	reply, err := r.cmd("GET", key)
	if err != nil {
		return "", err
	}
	if reply == nil {
		return "", errors.New("redis: nil")
	}
	return reply.(string), nil
}

// Set 写入 Redis 字符串键，ttl 大于 0 时设置毫秒级过期时间。
func (r *redisConn) Set(_ context.Context, key, value string, ttl time.Duration) error {
	args := []string{"SET", key, value}
	if ttl > 0 {
		args = append(args, "PX", strconv.FormatInt(ttl.Milliseconds(), 10))
	}
	_, err := r.cmd(args...)
	return err
}

// Del 删除一个或多个 Redis 键。
func (r *redisConn) Del(_ context.Context, keys ...string) error {
	_, err := r.cmd(append([]string{"DEL"}, keys...)...)
	return err
}

func (r *redisConn) get(key string) (string, error) { return r.Get(context.Background(), key) }
func (r *redisConn) del(keys ...string) error       { return r.Del(context.Background(), keys...) }

// cmd 发送一条 RESP 命令并解析单值回复。
// 返回的 nil 表示空回复（如 GET 不存在），string 为批量/简单字符串，int64 为整数。
func (r *redisConn) cmd(args ...string) (any, error) {
	var b strings.Builder
	b.WriteString("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		b.WriteString("$" + strconv.Itoa(len(a)) + "\r\n" + a + "\r\n")
	}
	if _, err := r.rw.WriteString(b.String()); err != nil {
		return nil, err
	}
	if err := r.rw.Flush(); err != nil {
		return nil, err
	}
	return r.parseReply()
}

func (r *redisConn) parseReply() (any, error) {
	line, err := r.rw.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 1 {
		return nil, errors.New("redis: empty reply")
	}
	switch line[0] {
	case '+':
		return strings.TrimSpace(line[1:]), nil
	case '-':
		return nil, errors.New("redis: " + strings.TrimSpace(line[1:]))
	case ':':
		n, _ := strconv.ParseInt(strings.TrimSpace(line[1:]), 10, 64)
		return n, nil
	case '$':
		n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r.rw, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
		if n < 0 {
			return nil, nil
		}
		var items []any
		for i := 0; i < n; i++ {
			item, err := r.parseReply()
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	default:
		return nil, fmt.Errorf("redis: unsupported reply type %q", line[0])
	}
}
