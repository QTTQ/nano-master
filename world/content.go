package world

import (
	"errors"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world/navigation"
)

// NewSceneFromMapContent 按地图内容创建带导航阻挡和玩家出生点的权威场景。
func NewSceneFromMapContent(definition game.Map, interval time.Duration) (*Scene, error) {
	return newSceneFromMapContentWithID(definition.ID, definition, interval)
}

func newSceneFromMapContentWithID(sceneID string, definition game.Map, interval time.Duration) (*Scene, error) {
	if sceneID == "" || definition.ID == "" || definition.Width <= 0 || definition.Height <= 0 {
		return nil, errors.New("valid map content is required")
	}
	blocked := make([]navigation.Coord, 0, len(definition.Blocked))
	for _, point := range definition.Blocked {
		blocked = append(blocked, navigation.Coord{X: point.X, Y: point.Y})
	}
	scene := NewScene(sceneID, interval)
	scene.SetNavigationGrid(navigation.NewGridMap(definition.Width, definition.Height, blocked))
	scene.SetPlayerSpawnPoints([]navigation.Coord{{X: definition.Spawn.X, Y: definition.Spawn.Y}})
	scene.SetAOIRadius(definition.AOIRadius)
	return scene, nil
}

// NewMonsterFromContent 将内容包中的怪物模板转换为可进入权威场景的实体。
// 这里不保留模板指针，保证运行时实体变化不会反向污染共享内容配置。
func NewMonsterFromContent(definition game.Monster) (Monster, error) {
	return NewMonsterInstanceFromContent(definition.ID, definition)
}

// NewMonsterInstanceFromContent 用唯一运行时 ID 创建某个怪物模板的实例。
func NewMonsterInstanceFromContent(actorID string, definition game.Monster) (Monster, error) {
	if actorID == "" {
		return Monster{}, errors.New("monster actor id is required")
	}
	if definition.ID == "" {
		return Monster{}, errors.New("monster content id is required")
	}
	if definition.MaxHP <= 0 {
		return Monster{}, errors.New("monster content max HP must be positive")
	}
	monster := NewMonster(actorID, definition.SpawnX, definition.SpawnY, definition.MaxHP)
	monster.templateID = definition.ID
	return monster, nil
}

// NewAttackCommandFromContent 将技能配置转换为权威攻击命令。
// 伤害由内容包定义，客户端只需引用技能 ID，不能自行声明结算数值。
func NewAttackCommandFromContent(targetID string, definition game.Skill) (AttackCommand, error) {
	if targetID == "" {
		return AttackCommand{}, errors.New("attack target id is required")
	}
	if definition.ID == "" {
		return AttackCommand{}, errors.New("skill content id is required")
	}
	if definition.Damage <= 0 {
		return AttackCommand{}, errors.New("skill content damage must be positive")
	}
	return AttackCommand{TargetID: targetID, Kind: CombatActionSkill, SkillID: definition.ID, Damage: definition.Damage}, nil
}

// ConfigurePlayerSkillsFromContent 把内容包中的玩家默认技能组装入权威场景。
func ConfigurePlayerSkillsFromContent(scene *Scene, playerID string, content game.Content) error {
	if scene == nil || playerID == "" {
		return errors.New("valid player scene is required")
	}
	skills := make([]game.Skill, 0, len(content.Player.Skills))
	for _, skillID := range content.Player.Skills {
		skill, ok := content.Skill(skillID)
		if !ok {
			return errors.New("player skill content not found")
		}
		skills = append(skills, skill)
	}
	return scene.ConfigureActorSkills(playerID, skills, content.Player.MaxResource)
}

// ConfigureMonsterSkillsFromContent 把怪物技能列表和 AI 攻击技能装入权威场景。
func ConfigureMonsterSkillsFromContent(scene *Scene, actorID string, definition game.Monster, content game.Content) error {
	if scene == nil || actorID == "" {
		return errors.New("valid monster scene is required")
	}
	ids := append([]string(nil), definition.Skills...)
	if definition.AIID != "" {
		ai, ok := content.AI(definition.AIID)
		if !ok {
			return errors.New("monster AI content not found")
		}
		ids = append(ids, ai.AttackSkillID)
	}
	seen := make(map[string]struct{}, len(ids))
	skills := make([]game.Skill, 0, len(ids))
	for _, skillID := range ids {
		if _, duplicated := seen[skillID]; duplicated {
			continue
		}
		seen[skillID] = struct{}{}
		skill, ok := content.Skill(skillID)
		if !ok {
			return errors.New("monster skill content not found")
		}
		skills = append(skills, skill)
	}
	return scene.ConfigureActorSkills(actorID, skills, definition.MaxResource)
}

// ResolveMonsterDrop 根据怪物内容引用的掉落表解析一条权威掉落。
func ResolveMonsterDrop(content game.Content, monsterID string, roll int) (game.DropEntry, bool, error) {
	monster, ok := content.Monster(monsterID)
	if !ok {
		return game.DropEntry{}, false, errors.New("monster content not found")
	}
	if monster.DropTableID == "" {
		return game.DropEntry{}, false, nil
	}
	table, ok := content.DropTable(monster.DropTableID)
	if !ok {
		return game.DropEntry{}, false, errors.New("monster drop table content not found")
	}
	drop, ok := table.Pick(roll)
	return drop, ok, nil
}
