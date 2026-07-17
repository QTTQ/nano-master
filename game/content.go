package game

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Load 从 JSON 内容包解码并校验游戏规则定义。
func Load(data []byte) (Content, error) {
	var content Content
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&content); err != nil {
		return Content{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return Content{}, errors.New("content JSON must contain one document")
		}
		return Content{}, err
	}
	if err := content.Validate(); err != nil {
		return Content{}, err
	}
	return content, nil
}

// Skill 返回指定 ID 的技能定义副本。
func (c Content) Skill(id string) (Skill, bool) {
	for _, skill := range c.Skills {
		if skill.ID == id {
			return skill, true
		}
	}
	return Skill{}, false
}

// Monster 返回指定 ID 的怪物定义副本。
func (c Content) Monster(id string) (Monster, bool) {
	for _, monster := range c.Monsters {
		if monster.ID == id {
			return cloneMonster(monster), true
		}
	}
	return Monster{}, false
}

// Map 返回指定 ID 的地图定义副本。
func (c Content) Map(id string) (Map, bool) {
	for _, definition := range c.Maps {
		if definition.ID == id {
			return cloneMap(definition), true
		}
	}
	return Map{}, false
}

// AI 返回指定 ID 的 AI 定义副本。
func (c Content) AI(id string) (AI, bool) {
	for _, ai := range c.AIs {
		if ai.ID == id {
			return ai, true
		}
	}
	return AI{}, false
}

// DropTable 返回指定 ID 的掉落表定义副本。
func (c Content) DropTable(id string) (DropTable, bool) {
	for _, table := range c.DropTables {
		if table.ID == id {
			return cloneDropTable(table), true
		}
	}
	return DropTable{}, false
}

// Instance 返回指定 ID 的副本定义副本。
func (c Content) Instance(id string) (Instance, bool) {
	for _, instance := range c.Instances {
		if instance.ID == id {
			return cloneInstance(instance), true
		}
	}
	return Instance{}, false
}

// Content 是一份可加载游戏内容包的最小根对象。
// 具体玩法只依赖这份数据，不把地图和怪物定义写死在权威模拟代码中。
type Content struct {
	Maps       []Map          `json:"maps"`
	Monsters   []Monster      `json:"monsters"`
	Skills     []Skill        `json:"skills"`
	DropTables []DropTable    `json:"dropTables"`
	AIs        []AI           `json:"ais"`
	Instances  []Instance     `json:"instances"`
	Player     PlayerDefaults `json:"player"`
}

// Clone 返回与原内容包完全隔离的深拷贝。
// 框架持有长期内容状态时必须使用此值，避免调用方修改共享切片破坏已校验规则。
func (c Content) Clone() Content {
	cloned := Content{
		Maps:       append([]Map(nil), c.Maps...),
		Monsters:   append([]Monster(nil), c.Monsters...),
		Skills:     append([]Skill(nil), c.Skills...),
		DropTables: append([]DropTable(nil), c.DropTables...),
		AIs:        append([]AI(nil), c.AIs...),
		Instances:  append([]Instance(nil), c.Instances...),
		Player:     c.Player,
	}
	for index := range cloned.Maps {
		cloned.Maps[index] = cloneMap(cloned.Maps[index])
	}
	for index := range cloned.Monsters {
		cloned.Monsters[index] = cloneMonster(cloned.Monsters[index])
	}
	for index := range cloned.DropTables {
		cloned.DropTables[index] = cloneDropTable(cloned.DropTables[index])
	}
	for index := range cloned.Instances {
		cloned.Instances[index] = cloneInstance(cloned.Instances[index])
	}
	cloned.Player.Skills = append([]string(nil), c.Player.Skills...)
	return cloned
}

func cloneMap(definition Map) Map {
	definition.Blocked = append([]Point(nil), definition.Blocked...)
	return definition
}

func cloneMonster(definition Monster) Monster {
	definition.Skills = append([]string(nil), definition.Skills...)
	return definition
}

func cloneDropTable(table DropTable) DropTable {
	table.Entries = append([]DropEntry(nil), table.Entries...)
	return table
}

func cloneInstance(instance Instance) Instance {
	instance.Waves = append([]Wave(nil), instance.Waves...)
	for index := range instance.Waves {
		instance.Waves[index].MonsterIDs = append([]string(nil), instance.Waves[index].MonsterIDs...)
	}
	return instance
}

// Map 描述可被 world 实例化的地图定义。
type Map struct {
	ID        string  `json:"id"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	AOIRadius int     `json:"aoiRadius"`
	Blocked   []Point `json:"blocked"`
	Spawn     Point   `json:"spawn"`
}

// Point 是内容配置使用的二维格子坐标。
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Monster 描述怪物模板的最小身份定义。
type Monster struct {
	ID          string   `json:"id"`
	MaxHP       int      `json:"maxHP"`
	MaxResource int      `json:"maxResource"`
	SpawnX      int      `json:"spawnX"`
	SpawnY      int      `json:"spawnY"`
	Skills      []string `json:"skills"`
	DropTableID string   `json:"dropTableId"`
	AIID        string   `json:"aiId"`
}

// Skill 描述技能模板的最小身份定义。
type Skill struct {
	ID                   string      `json:"id"`
	Damage               int         `json:"damage"`
	Range                int         `json:"range"`
	CooldownMilliseconds int         `json:"cooldownMilliseconds"`
	ResourceCost         int         `json:"resourceCost"`
	Target               SkillTarget `json:"target"`
}

// SkillTarget 描述服务端允许技能命中的目标关系。
type SkillTarget string

const (
	// SkillTargetEnemy 只允许命中不同 Actor 类别的目标。
	SkillTargetEnemy SkillTarget = "enemy"
	// SkillTargetAlly 只允许命中相同 Actor 类别的其他目标。
	SkillTargetAlly SkillTarget = "ally"
	// SkillTargetSelf 只允许命中施法者自己。
	SkillTargetSelf SkillTarget = "self"
)

// PlayerDefaults 描述新玩家进入权威世界时的内容驱动技能和资源初始值。
type PlayerDefaults struct {
	MaxResource int      `json:"maxResource"`
	Skills      []string `json:"skills"`
}

// EffectiveRange 返回技能实际使用的格子射程；未配置时兼容为近战一格。
func (s Skill) EffectiveRange() int {
	if s.Range == 0 {
		return 1
	}
	return s.Range
}

// EffectiveTarget 返回技能实际目标规则；未配置时兼容为敌对目标。
func (s Skill) EffectiveTarget() SkillTarget {
	if s.Target == "" {
		return SkillTargetEnemy
	}
	return s.Target
}

// AI 描述怪物行为模板的最小身份定义。
type AI struct {
	ID            string `json:"id"`
	AggroRange    int    `json:"aggroRange"`
	AttackSkillID string `json:"attackSkillId"`
}

// DropTable 描述掉落表模板的最小身份定义。
type DropTable struct {
	ID      string      `json:"id"`
	Entries []DropEntry `json:"entries"`
}

// DropEntry 描述掉落表中的一个候选物品和抽取权重。
type DropEntry struct {
	ItemID string `json:"itemId"`
	Weight int    `json:"weight"`
}

// Instance 描述一个可配置的小型多人副本。
type Instance struct {
	ID         string `json:"id"`
	MapID      string `json:"mapId"`
	MaxPlayers int    `json:"maxPlayers"`
	Waves      []Wave `json:"waves"`
}

// Wave 描述副本的一波怪物模板。
type Wave struct {
	MonsterIDs []string `json:"monsterIds"`
}

// Pick 根据预先生成的随机值选择一条掉落配置。
// roll 必须在总权重范围内；随机数来源由上层控制，便于服务器审计和测试复现。
func (t DropTable) Pick(roll int) (DropEntry, bool) {
	if roll < 0 {
		return DropEntry{}, false
	}
	current := 0
	for _, entry := range t.Entries {
		if entry.Weight <= 0 {
			continue
		}
		current += entry.Weight
		if roll < current {
			return entry, true
		}
	}
	return DropEntry{}, false
}

// Validate 校验内容包中的稳定 ID，阻止同名内容在启动后产生不确定的覆盖行为。
func (c Content) Validate() error {
	if err := validateUniqueIDs("map", mapIDs(c.Maps)); err != nil {
		return err
	}
	for _, definition := range c.Maps {
		if definition.Width <= 0 || definition.Height <= 0 {
			return fmt.Errorf("map %q dimensions must be positive", definition.ID)
		}
		if definition.AOIRadius < 0 {
			return fmt.Errorf("map %q AOI radius cannot be negative", definition.ID)
		}
		if !pointInMap(definition.Spawn, definition) {
			return fmt.Errorf("map %q spawn is out of bounds", definition.ID)
		}
		for _, point := range definition.Blocked {
			if !pointInMap(point, definition) {
				return fmt.Errorf("map %q blocked point is out of bounds", definition.ID)
			}
		}
	}
	if err := validateUniqueIDs("monster", monsterIDs(c.Monsters)); err != nil {
		return err
	}
	if err := validateUniqueIDs("skill", skillIDs(c.Skills)); err != nil {
		return err
	}
	for _, skill := range c.Skills {
		if skill.Damage <= 0 {
			return fmt.Errorf("skill %q damage must be positive", skill.ID)
		}
		if skill.Range < 0 {
			return fmt.Errorf("skill %q range cannot be negative", skill.ID)
		}
		if skill.CooldownMilliseconds < 0 {
			return fmt.Errorf("skill %q cooldown cannot be negative", skill.ID)
		}
		if skill.ResourceCost < 0 {
			return fmt.Errorf("skill %q resource cost cannot be negative", skill.ID)
		}
		switch skill.EffectiveTarget() {
		case SkillTargetEnemy, SkillTargetAlly, SkillTargetSelf:
		default:
			return fmt.Errorf("skill %q target rule is invalid", skill.ID)
		}
	}
	if err := validateUniqueIDs("drop table", dropTableIDs(c.DropTables)); err != nil {
		return err
	}
	if err := validateUniqueIDs("AI", aiIDs(c.AIs)); err != nil {
		return err
	}
	if err := validateUniqueIDs("instance", instanceIDs(c.Instances)); err != nil {
		return err
	}
	skills, drops, ais := makeIDSet(skillIDs(c.Skills)), makeIDSet(dropTableIDs(c.DropTables)), makeIDSet(aiIDs(c.AIs))
	maps, monsters := makeIDSet(mapIDs(c.Maps)), makeIDSet(monsterIDs(c.Monsters))
	for _, ai := range c.AIs {
		if ai.AggroRange <= 0 {
			return fmt.Errorf("AI %q aggro range must be positive", ai.ID)
		}
		if _, ok := skills[ai.AttackSkillID]; !ok {
			return fmt.Errorf("AI %q references unknown attack skill %q", ai.ID, ai.AttackSkillID)
		}
	}
	if c.Player.MaxResource < 0 {
		return errors.New("player max resource cannot be negative")
	}
	playerSkills := make(map[string]struct{}, len(c.Player.Skills))
	for _, skillID := range c.Player.Skills {
		if _, duplicated := playerSkills[skillID]; duplicated {
			return fmt.Errorf("duplicate player skill %q", skillID)
		}
		playerSkills[skillID] = struct{}{}
		skill, ok := c.Skill(skillID)
		if !ok {
			return fmt.Errorf("player references unknown skill %q", skillID)
		}
		if skill.ResourceCost > c.Player.MaxResource {
			return fmt.Errorf("player max resource cannot pay skill %q cost", skillID)
		}
	}
	for _, table := range c.DropTables {
		for _, entry := range table.Entries {
			if entry.ItemID == "" {
				return fmt.Errorf("drop table %q item id is required", table.ID)
			}
			if entry.Weight <= 0 {
				return fmt.Errorf("drop table %q item %q weight must be positive", table.ID, entry.ItemID)
			}
		}
	}
	for _, monster := range c.Monsters {
		if monster.MaxHP <= 0 {
			return fmt.Errorf("monster %q max HP must be positive", monster.ID)
		}
		if monster.MaxResource < 0 {
			return fmt.Errorf("monster %q max resource cannot be negative", monster.ID)
		}
		for _, skillID := range monster.Skills {
			skill, ok := c.Skill(skillID)
			if !ok {
				return fmt.Errorf("monster %q references unknown skill %q", monster.ID, skillID)
			}
			if skill.ResourceCost > monster.MaxResource {
				return fmt.Errorf("monster %q max resource cannot pay skill %q cost", monster.ID, skillID)
			}
		}
		if monster.DropTableID != "" {
			if _, ok := drops[monster.DropTableID]; !ok {
				return fmt.Errorf("monster %q references unknown drop table %q", monster.ID, monster.DropTableID)
			}
		}
		if monster.AIID != "" {
			if _, ok := ais[monster.AIID]; !ok {
				return fmt.Errorf("monster %q references unknown AI %q", monster.ID, monster.AIID)
			}
			ai, _ := c.AI(monster.AIID)
			attackSkill, _ := c.Skill(ai.AttackSkillID)
			if attackSkill.ResourceCost > monster.MaxResource {
				return fmt.Errorf("monster %q max resource cannot pay AI skill %q cost", monster.ID, attackSkill.ID)
			}
		}
	}
	for _, instance := range c.Instances {
		if _, ok := maps[instance.MapID]; !ok {
			return fmt.Errorf("instance %q references unknown map %q", instance.ID, instance.MapID)
		}
		if instance.MaxPlayers <= 0 {
			return fmt.Errorf("instance %q max players must be positive", instance.ID)
		}
		if len(instance.Waves) == 0 {
			return fmt.Errorf("instance %q requires waves", instance.ID)
		}
		for _, wave := range instance.Waves {
			for _, monsterID := range wave.MonsterIDs {
				if _, ok := monsters[monsterID]; !ok {
					return fmt.Errorf("instance %q references unknown monster %q", instance.ID, monsterID)
				}
			}
		}
	}
	return nil
}

func mapIDs(items []Map) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.ID
	}
	return ids
}

func monsterIDs(items []Monster) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.ID
	}
	return ids
}

func skillIDs(items []Skill) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}
func dropTableIDs(items []DropTable) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}
func aiIDs(items []AI) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}
func instanceIDs(items []Instance) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}
func makeIDSet(ids []string) map[string]struct{} {
	result := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		result[id] = struct{}{}
	}
	return result
}

func validateUniqueIDs(kind string, ids []string) error {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			return fmt.Errorf("%s id is required", kind)
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("duplicate %s id %q", kind, id)
		}
		seen[id] = struct{}{}
	}
	if kind == "" {
		return errors.New("content kind is required")
	}
	return nil
}

func pointInMap(point Point, definition Map) bool {
	return point.X >= 0 && point.Y >= 0 && point.X < definition.Width && point.Y < definition.Height
}
