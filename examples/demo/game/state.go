package main

// 地形类型
type TileType int

// 地形类型常量
const (
	TileGrass  TileType = iota
	TileWater
	TileForest
	TileStone
	TileWall
)

// 怪物种类
type MonsterKind int

// 怪物种类常量
const (
	MonsterSlime  MonsterKind = iota
	MonsterWolf
	MonsterTreant
	MonsterBoss
)

// 装备槽位
type EquipSlot string

// 装备槽位常量
const (
	SlotWeapon   EquipSlot = "weapon"
	SlotArmor    EquipSlot = "armor"
	SlotAccessory EquipSlot = "accessory"
)

// 物品类型
type ItemCategory string

// 物品类型常量
const (
	ItemWeapon    ItemCategory = "weapon"
	ItemArmor     ItemCategory = "armor"
	ItemAccessory ItemCategory = "accessory"
	ItemConsumable ItemCategory = "consumable"
	ItemMaterial  ItemCategory = "material"
)

// ItemDef 物品定义
type ItemDef struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Category     ItemCategory `json:"category"`
	AttackBonus  int          `json:"attackBonus,omitempty"`
	DefenseBonus int          `json:"defenseBonus,omitempty"`
	HPBonus      int          `json:"hpBonus,omitempty"`
	MPBonus      int          `json:"mpBonus,omitempty"`
	Price        int          `json:"price"`
	Description  string       `json:"description"`
	Color        string       `json:"color"`
}

// MonsterDef 怪物定义
type MonsterDef struct {
	Kind       MonsterKind `json:"kind"`
	Name       string      `json:"name"`
	MaxHP      int         `json:"maxHP"`
	Attack     int         `json:"attack"`
	Defense    int         `json:"defense"`
	ExpReward  int         `json:"expReward"`
	GoldReward int         `json:"goldReward"`
	Speed      float64     `json:"speed"`
	Color      string      `json:"color"`
	Size       float64     `json:"size"`
	Shape      string      `json:"shape"` // circle, triangle, square
	DropTable  []DropEntry `json:"dropTable"`
}

// DropEntry 掉落表条目
type DropEntry struct {
	ItemID      string  `json:"itemId"`
	Probability float64 `json:"probability"` // 0-1
}

// PlayerData 玩家游戏数据（框架 SceneActor 未覆盖的部分）
type PlayerData struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	HP         int     `json:"hp"`
	MaxHP      int     `json:"maxHP"`
	MP         int     `json:"mp"`
	MaxMP      int     `json:"maxMP"`
	Level      int     `json:"level"`
	Exp        int     `json:"exp"`
	ExpNext    int     `json:"expNext"`
	Gold       int     `json:"gold"`
	Attack     int     `json:"attack"`
	Defense    int     `json:"defense"`
	Speed      float64 `json:"speed"`
	Weapon     string  `json:"weapon"`
	Armor      string  `json:"armor"`
	Accessory  string  `json:"accessory"`
	TargetID   string  `json:"targetId,omitempty"`
	AutoAttack bool    `json:"autoAttack"`
	Online     bool    `json:"online"`

	// 出生保护（剩余 tick 数），保护期内怪物不会攻击
	SpawnProtectionTicks int64 `json:"-"`
}

// EffectiveAttack 计算含装备加成的攻击值
func (p *PlayerData) EffectiveAttack(itemDefs map[string]*ItemDef) int {
	atk := p.Attack
	if p.Weapon != "" {
		if def, ok := itemDefs[p.Weapon]; ok {
			atk += def.AttackBonus
		}
	}
	if p.Accessory != "" {
		if def, ok := itemDefs[p.Accessory]; ok {
			atk += def.AttackBonus
		}
	}
	return atk
}

// EffectiveDefense 计算含装备加成的防御值
func (p *PlayerData) EffectiveDefense(itemDefs map[string]*ItemDef) int {
	def := p.Defense
	if p.Armor != "" {
		if d, ok := itemDefs[p.Armor]; ok {
			def += d.DefenseBonus
		}
	}
	if p.Accessory != "" {
		if d, ok := itemDefs[p.Accessory]; ok {
			def += d.DefenseBonus
		}
	}
	return def
}

// MonsterState 怪物运行时状态
type MonsterState struct {
	ID          string      `json:"id"`
	Kind        MonsterKind `json:"kind"`
	X           float64     `json:"x"`
	Y           float64     `json:"y"`
	HP          int         `json:"hp"`
	MaxHP       int         `json:"maxHP"`
	Alive       bool        `json:"alive"`
	TargetID    string      `json:"targetId,omitempty"`
	RespawnAt   int64       `json:"respawnAt,omitempty"`
	SpawnX      float64     `json:"spawnX"`
	SpawnY      float64     `json:"spawnY"`
	WanderDir   int         `json:"-"`
	WanderTicks int         `json:"-"`
}

// DropItem 掉落物
type DropItem struct {
	ID       string  `json:"id"`
	ItemID   string  `json:"itemId"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	OwnerID  string  `json:"ownerId,omitempty"`
	PickupAt int64   `json:"pickupAt"`
}

// SkillDef 技能定义
type SkillDef struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Key         string  `json:"key"` // Q/W/E/R
	Damage      int     `json:"damage"`
	MPCost      int     `json:"mpCost"`
	Cooldown    int     `json:"cooldown"` // ticks
	Range       float64 `json:"range"`
	Description string  `json:"description"`
	Color       string  `json:"color"`
}

// LevelEntry 经验等级表条目
type LevelEntry struct {
	ExpNeeded int `json:"expNeeded"`
	HPGain    int `json:"hpGain"`
	MPGain    int `json:"mpGain"`
	AtkGain   int `json:"atkGain"`
	DefGain   int `json:"defGain"`
}

// DropOnMap 掉落物在地图上的表示
type DropOnMap struct {
	ID     string  `json:"id"`
	ItemID string  `json:"itemId"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}