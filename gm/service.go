package gm

import (
	"context"
	"errors"
	"sync"
)

var (
	// ErrEmptyCommandName 表示 GM 指令名不能为空。
	ErrEmptyCommandName = errors.New("gm command name is required")
	// ErrCommandNotFound 表示 GM 指令不存在。
	ErrCommandNotFound = errors.New("gm command not found")
)

// Request 表示一次 GM 指令请求。
type Request struct {
	Name string            `json:"name"`
	Args map[string]string `json:"args,omitempty"`
}

// Result 表示一次 GM 指令执行结果。
type Result struct {
	Message string      `json:"message,omitempty"`
	Payload interface{} `json:"payload,omitempty"`
}

// Handler 表示一条 GM 指令的处理函数。
type Handler func(ctx context.Context, req Request) (Result, error)

// Observer 表示 GM 执行后的观测挂点。
// 运行时可以用它接入日志、指标和审计，而不把这些逻辑写进命令处理函数。
type Observer interface {
	OnExecute(ctx context.Context, req Request, result Result, err error)
}

// Service 提供 GM 指令注册与执行的基础骨架。
// 当前实现只解决命令调度，不绑定权限、审计和传输协议。
type Service struct {
	mu       sync.RWMutex
	handlers map[string]Handler
	observer Observer
}

// New 创建 GM 服务。
func New() *Service {
	return &Service{
		handlers: map[string]Handler{},
	}
}

// SetObserver 设置 GM 执行观测器。
func (s *Service) SetObserver(observer Observer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observer = observer
}

// Register 注册一条 GM 指令。
func (s *Service) Register(name string, handler Handler) error {
	if name == "" || handler == nil {
		return ErrEmptyCommandName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[name] = handler
	return nil
}

// Execute 执行一条 GM 指令。
func (s *Service) Execute(ctx context.Context, req Request) (Result, error) {
	if req.Name == "" {
		return Result{}, ErrEmptyCommandName
	}

	s.mu.RLock()
	handler := s.handlers[req.Name]
	observer := s.observer
	s.mu.RUnlock()
	if handler == nil {
		return Result{}, ErrCommandNotFound
	}
	result, err := handler(ctx, req)
	if observer != nil {
		observer.OnExecute(ctx, req, result, err)
	}
	return result, err
}
