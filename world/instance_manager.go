package world

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/game"
)

var (
	// ErrInstanceFull 表示共享副本已经达到内容配置的人数上限。
	ErrInstanceFull = errors.New("instance is full")
	// ErrInstanceGroupConflict 表示同一队伍运行键试图进入另一种副本。
	ErrInstanceGroupConflict = errors.New("instance group already runs another instance")
)

type managedInstance struct {
	instanceID string
	run        *InstanceRun
	members    map[string]struct{}
	maxPlayers int
	cancel     context.CancelFunc
}

// InstanceManager 管理单进程内按队伍共享的小型副本。
type InstanceManager struct {
	mu       sync.Mutex
	content  game.Content
	interval time.Duration
	runs     map[string]*managedInstance
}

// NewInstanceManager 创建内存副本管理器。
func NewInstanceManager(content game.Content, interval time.Duration) *InstanceManager {
	return &InstanceManager{content: content.Clone(), interval: interval, runs: map[string]*managedInstance{}}
}

// Join 原子加入或创建队伍副本；created 表示本次创建了新的运行对象。
func (m *InstanceManager) Join(ctx context.Context, groupID, instanceID, playerID string) (*InstanceRun, bool, error) {
	if m == nil || groupID == "" || instanceID == "" || playerID == "" {
		return nil, false, errors.New("valid instance join is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.runs[groupID]; current != nil {
		if current.instanceID != instanceID {
			return nil, false, ErrInstanceGroupConflict
		}
		if _, joined := current.members[playerID]; joined {
			return current.run, false, nil
		}
		if len(current.members) >= current.maxPlayers {
			return nil, false, ErrInstanceFull
		}
		current.members[playerID] = struct{}{}
		return current.run, false, nil
	}
	definition, ok := m.content.Instance(instanceID)
	if !ok {
		return nil, false, errors.New("instance content not found")
	}
	runID := fmt.Sprintf("%s:%s", instanceID, groupID)
	run, err := newInstanceRunFromContentWithSceneID(m.content, instanceID, runID, m.interval)
	if err != nil {
		return nil, false, err
	}
	runContext, cancel := context.WithCancel(ctx)
	if err := run.Scene().Start(runContext); err != nil {
		cancel()
		return nil, false, err
	}
	m.runs[groupID] = &managedInstance{
		instanceID: instanceID,
		run:        run,
		members:    map[string]struct{}{playerID: {}},
		maxPlayers: definition.MaxPlayers,
		cancel:     cancel,
	}
	return run, true, nil
}

// Leave 把成员移出共享副本；最后一名成员离开时回收运行记录并停止场景。
func (m *InstanceManager) Leave(groupID, playerID string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.runs[groupID]
	if current == nil {
		return false
	}
	if _, exists := current.members[playerID]; !exists {
		return false
	}
	delete(current.members, playerID)
	if len(current.members) == 0 {
		current.cancel()
		delete(m.runs, groupID)
	}
	return true
}

// Members 返回队伍副本的稳定成员列表。
func (m *InstanceManager) Members(groupID string) []string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.runs[groupID]
	if current == nil {
		return nil
	}
	members := make([]string, 0, len(current.members))
	for playerID := range current.members {
		members = append(members, playerID)
	}
	sort.Strings(members)
	return members
}

// Run 返回队伍当前持有的副本运行对象。
func (m *InstanceManager) Run(groupID string) *InstanceRun {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.runs[groupID]; current != nil {
		return current.run
	}
	return nil
}
