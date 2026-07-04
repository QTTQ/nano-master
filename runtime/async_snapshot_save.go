package runtime

import (
	"errors"
	"sync"
	"time"
)

// AsyncSnapshotSaveConfig 定义异步玩家快照保存队列的行为。
// 它用于把断线或停服时的玩家聚合保存从主流程中解耦出来，并提供最小重试能力。
type AsyncSnapshotSaveConfig struct {
	Workers      int
	QueueSize    int
	RetryDelay   time.Duration
	MaxRetry     int
	FlushTimeout time.Duration
}

type asyncSnapshotSaveQueue struct {
	runtime  *Runtime
	config   AsyncSnapshotSaveConfig
	requests chan PlayerSnapshotSaveRequest
	pending  sync.WaitGroup
	workers  sync.WaitGroup
	mu       sync.Mutex
	started  bool
	closed   bool
	firstErr error
}

// EnableAsyncPlayerSnapshotSaves 启用异步玩家快照保存队列。
// 启用后，DisconnectPlayer 会优先把快照保存请求丢进队列，并在后台按重试策略处理。
func (r *Runtime) EnableAsyncPlayerSnapshotSaves(cfg AsyncSnapshotSaveConfig) {
	queue := newAsyncSnapshotSaveQueue(r, cfg)

	r.mu.Lock()
	r.asyncSnapshotSaveQueue = queue
	started := r.started && !r.stopped
	r.mu.Unlock()

	if started {
		queue.start()
	}
}

func newAsyncSnapshotSaveQueue(runtime *Runtime, cfg AsyncSnapshotSaveConfig) *asyncSnapshotSaveQueue {
	if cfg.Workers <= 0 {
		cfg.Workers = 1
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 64
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = 20 * time.Millisecond
	}
	if cfg.MaxRetry <= 0 {
		cfg.MaxRetry = 1
	}
	if cfg.FlushTimeout <= 0 {
		cfg.FlushTimeout = time.Second
	}
	return &asyncSnapshotSaveQueue{
		runtime:  runtime,
		config:   cfg,
		requests: make(chan PlayerSnapshotSaveRequest, cfg.QueueSize),
	}
}

func (r *Runtime) startAsyncSnapshotSaveQueue() {
	r.mu.Lock()
	queue := r.asyncSnapshotSaveQueue
	r.mu.Unlock()
	if queue != nil {
		queue.start()
	}
}

func (r *Runtime) stopAsyncSnapshotSaveQueue() error {
	r.mu.Lock()
	queue := r.asyncSnapshotSaveQueue
	r.mu.Unlock()
	if queue == nil {
		return nil
	}
	return queue.stop()
}

func (r *Runtime) enqueueAsyncPlayerSnapshotSave(request PlayerSnapshotSaveRequest) bool {
	r.mu.Lock()
	queue := r.asyncSnapshotSaveQueue
	r.mu.Unlock()
	if queue == nil {
		return false
	}
	return queue.enqueue(request)
}

func (q *asyncSnapshotSaveQueue) start() {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.started || q.closed {
		return
	}
	q.started = true
	for i := 0; i < q.config.Workers; i++ {
		q.workers.Add(1)
		go q.worker()
	}
}

func (q *asyncSnapshotSaveQueue) enqueue(request PlayerSnapshotSaveRequest) bool {
	q.mu.Lock()
	started := q.started
	closed := q.closed
	q.mu.Unlock()

	if !started || closed || request.PlayerID == "" {
		return false
	}
	q.pending.Add(1)
	select {
	case q.requests <- request:
		return true
	default:
		q.pending.Done()
		return false
	}
}

func (q *asyncSnapshotSaveQueue) worker() {
	defer q.workers.Done()

	for request := range q.requests {
		var err error
		for attempt := 0; attempt <= q.config.MaxRetry; attempt++ {
			err = q.runtime.savePlayerSnapshotRequestNow(request)
			if err == nil {
				break
			}
			if attempt == q.config.MaxRetry {
				q.recordError(joinErrors(err, q.runtime.recordPlayerSnapshotCompensationTask(request, err)))
				break
			}
			time.Sleep(q.config.RetryDelay)
		}
		q.pending.Done()
	}
}

func (q *asyncSnapshotSaveQueue) stop() error {
	done := make(chan struct{})
	go func() {
		q.pending.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(q.config.FlushTimeout):
		q.recordError(errors.New("async snapshot save queue flush timeout"))
	}

	q.mu.Lock()
	if !q.closed {
		q.closed = true
		close(q.requests)
	}
	q.mu.Unlock()

	q.workers.Wait()

	q.mu.Lock()
	defer q.mu.Unlock()
	return q.firstErr
}

func (q *asyncSnapshotSaveQueue) recordError(err error) {
	if err == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.firstErr == nil {
		q.firstErr = err
	}
}

func joinError(current error, next error) error {
	if current != nil {
		return current
	}
	return next
}
