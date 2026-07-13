# Framework Core Simplification Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the framework lifecycle-safe and easier to consume without changing existing gameplay behavior.

**Architecture:** Transport servers own their listener, cancellation and active connections. World and app public boundaries reject invalid state rather than panicking. Operations-only closed-result reporting is isolated from the gameplay runtime and kept behind compatibility adapters.

**Tech Stack:** Go 1.25, standard `net`/`net/http`, Go testing and race detector.

---

### Task 1: Make TCP lifecycle cancellable and safe

**Files:**
- Modify: `transport/tcp_server.go`
- Create: `transport/tcp_server_test.go`

- [ ] **Step 1: Write failing tests**

```go
func TestTCPServerContextCancellationClosesListener(t *testing.T) {
    ctx, cancel := context.WithCancel(context.Background())
    server := NewTCPServer("127.0.0.1:0", func(net.Conn) {})
    if err := server.Start(ctx); err != nil { t.Fatal(err) }
    cancel()
    eventually(t, func() bool { return server.Addr() == "" })
}

func TestTCPServerStopIsIdempotent(t *testing.T) {
    server := NewTCPServer("127.0.0.1:0", func(net.Conn) {})
    if err := server.Start(context.Background()); err != nil { t.Fatal(err) }
    if err := server.Stop(context.Background()); err != nil { t.Fatal(err) }
    if err := server.Stop(context.Background()); err != nil { t.Fatal(err) }
}
```

- [ ] **Step 2: Verify tests fail**

Run: `go test ./transport -run 'TestTCPServer(ContextCancellationClosesListener|StopIsIdempotent)' -count=1`

Expected: FAIL because `Addr` does not exist and cancellation is ignored.

- [ ] **Step 3: Implement the minimal lifecycle owner**

```go
type TCPServer struct {
    mu sync.Mutex
    addr string
    listener net.Listener
    handler func(net.Conn)
    cancel context.CancelFunc
    connections map[net.Conn]struct{}
    done chan struct{}
}

func (s *TCPServer) Addr() string { /* return active listener address or empty */ }
func (s *TCPServer) Start(ctx context.Context) error { /* listen once; launch accept loop; cancel on ctx.Done */ }
func (s *TCPServer) Stop(ctx context.Context) error { /* cancel, close listener/connections, await done or ctx */ }
```

- [ ] **Step 4: Verify tests pass**

Run: `go test ./transport -run 'TestTCPServer' -count=1`

Expected: PASS.

### Task 2: Align HTTP lifecycle semantics

**Files:**
- Modify: `transport/ws_server.go`
- Modify: `transport/ws_server_test.go`

- [ ] **Step 1: Write failing tests**

```go
func TestWSServerStartReturnsAndContextStopsServer(t *testing.T) {
    ctx, cancel := context.WithCancel(context.Background())
    server := NewWSServer("127.0.0.1:0", "/ws", nil)
    if err := server.Start(ctx); err != nil { t.Fatal(err) }
    cancel()
    eventually(t, func() bool { return server.Addr() == "" })
}
```

- [ ] **Step 2: Verify test fails**

Run: `go test ./transport -run TestWSServerStartReturnsAndContextStopsServer -count=1`

Expected: FAIL because `Start` blocks and `Addr` does not exist.

- [ ] **Step 3: Implement non-blocking HTTP serving**

```go
func (s *WSServer) Start(ctx context.Context) error {
    listener, err := net.Listen("tcp", s.server.Addr)
    if err != nil { return err }
    // store listener under lock, serve in a goroutine, ignore http.ErrServerClosed
    // call Stop(context.Background()) when ctx is cancelled
    return nil
}
```

- [ ] **Step 4: Verify tests pass**

Run: `go test ./transport -count=1`

Expected: PASS.

### Task 3: Guard world construction boundaries

**Files:**
- Modify: `world/scene.go`
- Modify: `world/world.go`
- Modify: `world/zone.go`
- Modify: `world/scene_test.go`

- [ ] **Step 1: Write failing tests**

```go
func TestSceneStartRejectsNonPositiveInterval(t *testing.T) {
    scene := world.NewScene("invalid", 0)
    if err := scene.Start(context.Background()); err == nil {
        t.Fatal("expected invalid interval error")
    }
}

func TestWorldAndZoneIgnoreNilChildren(t *testing.T) {
    world := world.NewWorld()
    world.AddZone(nil)
    if len(world.Zones()) != 0 { t.Fatal("nil zone was added") }
}
```

- [ ] **Step 2: Verify tests fail**

Run: `go test ./world -run 'Test(SceneStartRejectsNonPositiveInterval|WorldAndZoneIgnoreNilChildren)' -count=1`

Expected: FAIL or panic with the current implementation.

- [ ] **Step 3: Add input guards**

```go
func (s *Scene) Start(ctx context.Context) error {
    if s.interval <= 0 { return errors.New("scene interval must be positive") }
    // retain existing start logic
}

func (w *World) AddZone(zone *Zone) { if zone == nil { return }; /* existing insert */ }
func (z *Zone) AddScene(scene *Scene) { if scene == nil { return }; /* existing insert */ }
```

- [ ] **Step 4: Verify tests pass**

Run: `go test ./world -count=1`

Expected: PASS.

### Task 4: Centralize App runtime creation

**Files:**
- Modify: `app/app.go`
- Modify: `app/app_test.go`

- [ ] **Step 1: Write failing concurrency test**

```go
func TestZeroValueAppCreatesOneRuntimeConcurrently(t *testing.T) {
    var app App
    runtimes := make(chan *rt.Runtime, 32)
    var group sync.WaitGroup
    for range 32 { group.Add(1); go func() { defer group.Done(); runtimes <- app.Runtime() }() }
    group.Wait(); close(runtimes)
    var first *rt.Runtime
    for runtime := range runtimes { if first == nil { first = runtime }; if runtime != first { t.Fatal("multiple runtimes created") } }
}
```

- [ ] **Step 2: Verify test fails under the race detector**

Run: `go test -race ./app -run TestZeroValueAppCreatesOneRuntimeConcurrently -count=1`

Expected: FAIL with a data race or multiple runtime values.

- [ ] **Step 3: Add one private initialization boundary**

```go
type App struct { cfg Config; runtime *rt.Runtime; runtimeOnce sync.Once }
func (a *App) runtimeOrCreate() *rt.Runtime { a.runtimeOnce.Do(func() { if a.runtime == nil { a.runtime = rt.New() } }); return a.runtime }
func (a *App) Runtime() *rt.Runtime { return a.runtimeOrCreate() }
```

- [ ] **Step 4: Replace direct lazy initialization and verify**

Run: `go test -race ./app -count=1`

Expected: PASS.

### Task 5: Split operations reporting by file responsibility and freeze deep APIs

**Files:**
- Modify: `runtime/closed_results.go`
- Create: `runtime/closed_results_poll.go`
- Create: `runtime/closed_results_report.go`
- Modify: `nano.go`
- Modify: `docs/manual/architecture.md`
- Test: `runtime/closed_results_compensation_test.go`

- [ ] **Step 1: Write a failing package-level delegation test**

```go
func TestClosedResultPollReportKeepsStableVersion(t *testing.T) {
    report := buildClosedResultPollReport(source, query, before)
    if report.Version == "" { t.Fatal("expected stable report version") }
}
```

- [ ] **Step 2: Verify test fails**

Run: `go test ./runtime -run TestClosedResultPollReportKeepsStableVersion -count=1`

Expected: FAIL because the focused builder does not exist.

- [ ] **Step 3: Split report-only helpers into focused files**

```go
// runtime/closed_results_poll.go owns snapshot, comparison and refresh helpers.
// runtime/closed_results_report.go owns JSON contracts and report assembly.
// runtime/closed_results.go retains domain queries and compatibility facades.
```

- [ ] **Step 4: Mark legacy deep APIs deprecated and stop adding root aliases**

Run: `go test ./runtime ./... -count=1`

Expected: PASS with unchanged JSON contracts.

### Task 6: Verify, document, and commit

**Files:**
- Modify: `docs/manual/architecture.md`

- [ ] **Step 1: Document the minimal public path**

```markdown
业务侧默认从 `nano.New`、`App.Runtime`、`Runtime.World` 与传输服务开始；运维报表属于 `runtime` 内的独立报表文件，不属于游戏运行时主路径。
```

- [ ] **Step 2: Run complete verification**

Run: `go test ./... && go test -race ./... && go vet ./...`

Expected: all commands exit 0.

- [ ] **Step 3: Review the diff and commit**

Run: `git diff --check && git status --short && git commit -am 'refactor: simplify framework core boundaries'`

Expected: no whitespace errors and a focused implementation commit.
