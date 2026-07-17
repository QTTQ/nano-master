// Package app 提供游戏进程的组合根。
package app

import (
	"context"
	"sync"

	rt "github.com/QTTQ/nano-master/runtime"
)

// App 只负责 Runtime 的创建和进程生命周期。
// 游戏能力通过 Runtime、game、world 和 godot 的明确边界使用，不在这里重复转发数百个方法。
type App struct {
	mu      sync.Mutex
	cfg     Config
	runtime *rt.Runtime
}

// New 创建游戏应用。
func New(cfg Config) *App { return &App{cfg: cfg, runtime: rt.New()} }

func (a *App) runtimeOrCreateLocked() *rt.Runtime {
	if a.runtime == nil {
		a.runtime = rt.New()
	}
	return a.runtime
}

// Start 启动应用持有的运行时。
// App 会串行化 Start 与 Stop，避免可选组合根把并发生命周期调用直接泄漏给 Runtime。
func (a *App) Start(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runtimeOrCreateLocked().Start(ctx)
}

// Stop 停止应用持有的运行时。
func (a *App) Stop(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runtime == nil {
		return nil
	}
	return a.runtime.Stop(ctx)
}

// Done 返回运行时停止信号；零值且未启动的 App 返回已关闭通道。
func (a *App) Done() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runtime == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return a.runtime.Done()
}

// Runtime 返回唯一运行时实例。
func (a *App) Runtime() *rt.Runtime {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runtimeOrCreateLocked()
}
