// Package nano 提供面向游戏开发者的最小公开入口。
package nano

import (
	"time"

	"github.com/QTTQ/nano-master/game"
	godotprotocol "github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/world"
)

// Version 表示当前框架版本。
const Version = "0.8.0"

// Actor 类别常量直接复用 world 定义，方便最小接入代码避免重复导入。
const (
	ActorKindPlayer  = world.ActorKindPlayer
	ActorKindMonster = world.ActorKindMonster
)

// 以下类型别名构成根包的精简公开 API，底层职责仍由各专用包承担。
type (
	Content           = game.Content
	Map               = game.Map
	Point             = game.Point
	MonsterDefinition = game.Monster
	Skill             = game.Skill
	AI                = game.AI
	DropTable         = game.DropTable
	DropEntry         = game.DropEntry
	Instance          = game.Instance
	Wave              = game.Wave
	InputCommand      = godotprotocol.InputCommand
	LoginCommand      = godotprotocol.LoginCommand
	SkillCommand      = godotprotocol.SkillCommand
	PickupCommand     = godotprotocol.PickupCommand
	PartyCommand      = godotprotocol.PartyCommand
	PartyState        = godotprotocol.PartyState
	InstanceCommand   = godotprotocol.InstanceCommand
	ReturnCommand     = godotprotocol.ReturnCommand
	StateSnapshot     = godotprotocol.StateSnapshot
	Prediction        = godotprotocol.Prediction
	Position          = godotprotocol.Position
	World             = world.World
	Zone              = world.Zone
	Scene             = world.Scene
	Monster           = world.Monster
	MoveCommand       = world.MoveCommand
	ActorKind         = world.ActorKind
)

// LoadContent 从 JSON 加载并校验游戏内容包。
func LoadContent(data []byte) (Content, error) { return game.Load(data) }

// NewWorld 创建权威世界。
func NewWorld() *World { return world.NewWorld() }

// NewZone 创建世界区域。
func NewZone(id string) *Zone { return world.NewZone(id) }

// NewScene 创建固定 Tick 场景。
func NewScene(id string, interval time.Duration) *Scene { return world.NewScene(id, interval) }

// NewMonster 创建基础怪物实体。
func NewMonster(id string, x, y, maxHP int) Monster { return world.NewMonster(id, x, y, maxHP) }

// PlayerEntity 创建可直接进入权威场景的玩家实体。
func PlayerEntity(id string) world.Entity { return world.PlayerEntity(id) }

// NewPrediction 创建 Godot 客户端预测状态。
func NewPrediction(position Position) *Prediction { return godotprotocol.NewPrediction(position) }

// InterpolatePosition 计算两份权威快照之间的渲染位置。
func InterpolatePosition(from, to Position, fraction float64) Position {
	return godotprotocol.InterpolatePosition(from, to, fraction)
}
