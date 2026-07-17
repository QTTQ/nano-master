package nano

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/game"
	godotprotocol "github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/world"
)

// GameEngine 是内容驱动 Godot 游戏的简洁组合入口。
// 它只装配权威世界、地图场景和 Godot 协议，不默认加载邮件、经济或运营服务。
type GameEngine struct {
	mu      sync.Mutex
	content game.Content
	world   *world.World
	scenes  map[string]*world.Scene
	cancel  context.CancelFunc
	started bool
}

// NewGame 按内容包一次创建全部地图场景。
func NewGame(content Content, interval time.Duration) (*GameEngine, error) {
	if interval <= 0 {
		return nil, errors.New("game tick interval must be positive")
	}
	ownedContent := content.Clone()
	if err := ownedContent.Validate(); err != nil {
		return nil, err
	}
	gameWorld := world.NewWorld()
	zone := world.NewZone("game")
	scenes := make(map[string]*world.Scene, len(ownedContent.Maps))
	for _, definition := range ownedContent.Maps {
		scene, err := world.NewSceneFromMapContent(definition, interval)
		if err != nil {
			return nil, err
		}
		scenes[definition.ID] = scene
		zone.AddScene(scene)
	}
	gameWorld.AddZone(zone)
	return &GameEngine{content: ownedContent, world: gameWorld, scenes: scenes}, nil
}

// Start 启动引擎持有的全部权威地图场景。
func (e *GameEngine) Start(ctx context.Context) error {
	if e == nil {
		return errors.New("game engine is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.started {
		return errors.New("game engine already started")
	}
	gameContext, cancel := context.WithCancel(ctx)
	for _, scene := range e.scenes {
		if err := scene.Start(gameContext); err != nil {
			cancel()
			return err
		}
	}
	e.cancel = cancel
	e.started = true
	return nil
}

// Stop 停止引擎持有的全部场景。
func (e *GameEngine) Stop() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
}

// Content 返回只读使用的内容包值。
func (e *GameEngine) Content() Content { return e.content.Clone() }

// World 返回权威世界。
func (e *GameEngine) World() *World { return e.world }

// Scene 返回指定内容地图对应的权威场景。
func (e *GameEngine) Scene(mapID string) *Scene { return e.scenes[mapID] }

// EnterPlayer 按地图出生点和内容默认技能把玩家加入权威场景。
// 同一玩家已经在地图内时返回错误，不会通过重复进入重置权威状态。
func (e *GameEngine) EnterPlayer(mapID, playerID string) (*world.SceneActor, error) {
	scene := e.Scene(mapID)
	if scene == nil || playerID == "" {
		return nil, errors.New("valid game player entry is required")
	}
	actor := scene.Enter(world.PlayerEntity(playerID))
	if actor == nil {
		return nil, errors.New("player already exists in game scene")
	}
	scene.RepositionPlayerToSpawn(playerID)
	if err := world.ConfigurePlayerSkillsFromContent(scene, playerID, e.content); err != nil {
		scene.LeaveActor(playerID)
		return nil, err
	}
	return actor, nil
}

// ApplyInput 把 Godot 移动意图提交到指定地图场景。
func (e *GameEngine) ApplyInput(mapID string, command InputCommand) error {
	scene := e.Scene(mapID)
	if scene == nil {
		return errors.New("game scene not found")
	}
	return godotprotocol.ApplyInput(scene, command)
}

// ApplySkill 把 Godot 技能意图提交到指定地图场景。
func (e *GameEngine) ApplySkill(mapID string, command SkillCommand) error {
	scene := e.Scene(mapID)
	if scene == nil {
		return errors.New("game scene not found")
	}
	return godotprotocol.ApplySkill(scene, e.content, command)
}

// Snapshot 构造指定玩家的 AOI 权威快照。
func (e *GameEngine) Snapshot(mapID, playerID string) (StateSnapshot, error) {
	scene := e.Scene(mapID)
	if scene == nil {
		return StateSnapshot{}, errors.New("game scene not found")
	}
	return godotprotocol.BuildStateSnapshot(scene, playerID, scene.AcknowledgedSequence(playerID))
}
