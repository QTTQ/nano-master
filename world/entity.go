package world

// ActorKind 表示场景内 Actor 的逻辑类别。
// 这里先收敛到玩家与怪物，后续可以继续扩展为召唤物、机关、投射物等。
type ActorKind string

const (
	// ActorKindPlayer 表示玩家 Actor。
	ActorKindPlayer ActorKind = "player"
	// ActorKindMonster 表示怪物 Actor。
	ActorKindMonster ActorKind = "monster"
)

// Entity 表示可以进入场景的通用实体。
type Entity interface {
	ID() string
	Kind() ActorKind
}

// PositionedEntity 允许实体声明出生坐标。
type PositionedEntity interface {
	SpawnPosition() (int, int)
}

// DurableEntity 允许实体声明初始生命值。
type DurableEntity interface {
	MaxHealth() int
}

// TemplatedEntity 允许运行时实体保留其内容模板身份。
// 副本中的 Actor ID 必须唯一，而掉落、AI 等规则仍应按稳定模板 ID 查询。
type TemplatedEntity interface {
	TemplateID() string
}

type playerEntity string

// Monster 表示一个基础怪物定义。
// 当前只保留刷怪和基础战斗所需的最小字段。
type Monster struct {
	id         string
	templateID string
	x          int
	y          int
	maxHP      int
}

// PlayerEntity 把一个玩家 ID 包装成通用实体。
func PlayerEntity(id string) Entity { return playerEntity(id) }

// NewMonster 创建一个基础怪物实体。
func NewMonster(id string, x, y, maxHP int) Monster {
	return Monster{
		id:         id,
		templateID: id,
		x:          x,
		y:          y,
		maxHP:      maxHP,
	}
}

// ID 返回玩家实体 ID。
func (p playerEntity) ID() string { return string(p) }

// Kind 返回玩家实体类别。
func (p playerEntity) Kind() ActorKind { return ActorKindPlayer }

// ID 返回怪物实体 ID。
func (m Monster) ID() string {
	return m.id
}

// TemplateID 返回怪物稳定的内容模板 ID。
func (m Monster) TemplateID() string {
	return m.templateID
}

// Kind 返回怪物实体类别。
func (m Monster) Kind() ActorKind {
	return ActorKindMonster
}

// SpawnPosition 返回怪物出生坐标。
func (m Monster) SpawnPosition() (int, int) {
	return m.x, m.y
}

// MaxHealth 返回怪物初始生命值。
func (m Monster) MaxHealth() int {
	return m.maxHP
}
