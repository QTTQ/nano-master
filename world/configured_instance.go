package world

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/game"
)

// InstanceRun 管理一份配置化副本的当前波次和权威场景。
type InstanceRun struct {
	mu              sync.Mutex
	content         game.Content
	definition      game.Instance
	scene           *Scene
	waveIndex       int
	currentActorIDs []string
	completed       bool
}

// Scene 返回副本持有的权威场景。
func (r *InstanceRun) Scene() *Scene { return r.scene }

// Wave 返回当前波次，首波为 1。
func (r *InstanceRun) Wave() int { r.mu.Lock(); defer r.mu.Unlock(); return r.waveIndex + 1 }

// Completed 返回副本最后一波是否已经清空。
func (r *InstanceRun) Completed() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.completed }

// NewInstanceRunFromContent 创建副本运行对象并生成首波怪物。
func NewInstanceRunFromContent(content game.Content, instanceID string, interval time.Duration) (*InstanceRun, error) {
	return newInstanceRunFromContentWithSceneID(content, instanceID, instanceID, interval)
}

func newInstanceRunFromContentWithSceneID(content game.Content, instanceID, sceneID string, interval time.Duration) (*InstanceRun, error) {
	ownedContent := content.Clone()
	if err := ownedContent.Validate(); err != nil {
		return nil, err
	}
	instance, ok := ownedContent.Instance(instanceID)
	if !ok {
		return nil, errors.New("instance content not found")
	}
	mapDefinition, ok := ownedContent.Map(instance.MapID)
	if !ok {
		return nil, errors.New("instance map content not found")
	}
	scene, err := newSceneFromMapContentWithID(sceneID, mapDefinition, interval)
	if err != nil {
		return nil, err
	}
	run := &InstanceRun{content: ownedContent, definition: instance, scene: scene}
	if err := run.spawnWaveLocked(0); err != nil {
		return nil, err
	}
	return run, nil
}

// NewInstanceSceneFromContent 按副本配置创建场景并生成首波怪物。
func NewInstanceSceneFromContent(content game.Content, instanceID string, interval time.Duration) (*Scene, error) {
	run, err := NewInstanceRunFromContent(content, instanceID, interval)
	if err != nil {
		return nil, err
	}
	return run.Scene(), nil
}

// AdvanceWave 在当前波次全部死亡后生成下一波。
func (r *InstanceRun) AdvanceWave() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, actorID := range r.currentActorIDs {
		if actor := r.scene.Actor(actorID); actor != nil && actor.Alive() {
			return errors.New("instance current wave is still alive")
		}
	}
	next := r.waveIndex + 1
	if next >= len(r.definition.Waves) {
		r.completed = true
		return nil
	}
	return r.spawnWaveLocked(next)
}

func (r *InstanceRun) spawnWaveLocked(waveIndex int) error {
	if waveIndex < 0 || waveIndex >= len(r.definition.Waves) {
		return errors.New("instance wave is out of range")
	}
	actorIDs := make([]string, 0, len(r.definition.Waves[waveIndex].MonsterIDs))
	for index, monsterID := range r.definition.Waves[waveIndex].MonsterIDs {
		definition, ok := r.content.Monster(monsterID)
		if !ok {
			return errors.New("instance monster content not found")
		}
		actorID := fmt.Sprintf("%s:wave-%d:%s:%d", r.definition.ID, waveIndex+1, monsterID, index+1)
		monster, err := NewMonsterInstanceFromContent(actorID, definition)
		if err != nil {
			return err
		}
		r.scene.Enter(monster)
		if err := ConfigureMonsterSkillsFromContent(r.scene, actorID, definition, r.content); err != nil {
			return err
		}
		actorIDs = append(actorIDs, actorID)
		if definition.AIID != "" {
			driver, err := NewConfiguredAIDriverForMonster(actorID, definition.ID, r.content)
			if err != nil {
				return err
			}
			r.scene.AddDriver(driver)
		}
	}
	r.waveIndex = waveIndex
	r.currentActorIDs = actorIDs
	r.completed = false
	return nil
}
