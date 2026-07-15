// Package nano 提供面向游戏开发者的最小公开入口。
package nano

import (
	"time"

	"github.com/QTTQ/nano-master/app"
	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/equipment"
	"github.com/QTTQ/nano-master/game"
	godotprotocol "github.com/QTTQ/nano-master/godot"
	"github.com/QTTQ/nano-master/guild"
	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/mail"
	"github.com/QTTQ/nano-master/matchmaking"
	"github.com/QTTQ/nano-master/skills"
	"github.com/QTTQ/nano-master/world"
)

// Version 表示当前框架版本。
const Version = "0.7.0"

const (
	ActorKindPlayer               = world.ActorKindPlayer
	ActorKindMonster              = world.ActorKindMonster
	GuildRoleOfficer              = guild.RoleOfficer
	GuildApplicationStatusPending = guild.ApplicationStatusPending
)

type (
	App               = app.App
	Config            = app.Config
	Content           = game.Content
	Map               = game.Map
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
	ItemStack         = inventory.ItemStack
	MailMessage       = mail.Message
	MailInboxQuery    = mail.InboxQuery
	MailTemplate      = mail.Template
	MailTemplateData  = mail.TemplateData
	EquipmentTemplate = equipment.Template
	MatchProfile      = matchmaking.MatchProfile
	SkillDefinition   = skills.Definition
)

// New 创建游戏应用。
func New(cfg Config) *App { return app.New(cfg) }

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

// NewMemoryConnection 创建适合测试和本地演示的内存连接。
func NewMemoryConnection(id string) *connection.Memory { return connection.NewMemory(id) }

// NewItemStack 创建物品堆叠。
func NewItemStack(itemID string, quantity int) ItemStack {
	return ItemStack{ItemID: itemID, Quantity: quantity}
}

// NewMailMessage 创建基础邮件。
func NewMailMessage(subject, body string) MailMessage {
	return MailMessage{Subject: subject, Body: body}
}

// NewPrediction 创建 Godot 客户端预测状态。
func NewPrediction(position Position) *Prediction { return godotprotocol.NewPrediction(position) }

// InterpolatePosition 计算两份权威快照之间的渲染位置。
func InterpolatePosition(from, to Position, fraction float64) Position {
	return godotprotocol.InterpolatePosition(from, to, fraction)
}
