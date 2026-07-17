package game

import (
	"testing"
)

func TestContentValidateRequiresUniqueMapAndMonsterIDs(t *testing.T) {
	content := Content{
		Maps:     []Map{{ID: "field"}, {ID: "field"}},
		Monsters: []Monster{{ID: "slime"}, {ID: "slime"}},
	}
	if err := content.Validate(); err == nil {
		t.Fatal("expected duplicate content IDs to be rejected")
	}
}

func TestContentValidateRequiresReferencedSkillAndDropTable(t *testing.T) {
	content := Content{
		Monsters: []Monster{{ID: "slime", MaxHP: 1, Skills: []string{"missing-skill"}, DropTableID: "missing-drop"}},
	}
	if err := content.Validate(); err == nil {
		t.Fatal("expected missing content references to be rejected")
	}
}

func TestLoadDecodesAndValidatesContent(t *testing.T) {
	content, err := Load([]byte(`{"maps":[{"id":"field","width":8,"height":8,"spawn":{"x":1,"y":1}}],"skills":[{"id":"slash","damage":1}],"dropTables":[{"id":"slime-drop"}],"monsters":[{"id":"slime","maxHP":10,"skills":["slash"],"dropTableId":"slime-drop"}]}`))
	if err != nil {
		t.Fatalf("load content: %v", err)
	}
	if len(content.Monsters) != 1 || content.Monsters[0].ID != "slime" {
		t.Fatalf("unexpected content: %#v", content)
	}
}

func TestLoadRejectsUnknownJSONFields(t *testing.T) {
	_, err := Load([]byte(`{"maps":[{"id":"field","width":8,"height":8,"spawn":{"x":1,"y":1},"walkable":true}]}`))
	if err == nil {
		t.Fatal("unknown content field was silently accepted")
	}
}

func TestContentCloneAndQueriesDoNotShareNestedSlices(t *testing.T) {
	content := Content{
		Maps:       []Map{{ID: "field", Blocked: []Point{{X: 2, Y: 3}}}},
		Monsters:   []Monster{{ID: "slime", Skills: []string{"bite"}}},
		DropTables: []DropTable{{ID: "slime-drop", Entries: []DropEntry{{ItemID: "coin", Weight: 1}}}},
		Instances:  []Instance{{ID: "cave", Waves: []Wave{{MonsterIDs: []string{"slime"}}}}},
		Player:     PlayerDefaults{Skills: []string{"slash"}},
	}
	cloned := content.Clone()
	cloned.Maps[0].Blocked[0].X = 99
	cloned.Monsters[0].Skills[0] = "changed"
	cloned.DropTables[0].Entries[0].ItemID = "changed"
	cloned.Instances[0].Waves[0].MonsterIDs[0] = "changed"
	cloned.Player.Skills[0] = "changed"
	if content.Maps[0].Blocked[0].X != 2 || content.Monsters[0].Skills[0] != "bite" ||
		content.DropTables[0].Entries[0].ItemID != "coin" || content.Instances[0].Waves[0].MonsterIDs[0] != "slime" ||
		content.Player.Skills[0] != "slash" {
		t.Fatalf("content clone polluted source: %#v", content)
	}
	table, _ := content.DropTable("slime-drop")
	table.Entries[0].ItemID = "query-changed"
	instance, _ := content.Instance("cave")
	instance.Waves[0].MonsterIDs[0] = "query-changed"
	if content.DropTables[0].Entries[0].ItemID != "coin" || content.Instances[0].Waves[0].MonsterIDs[0] != "slime" {
		t.Fatal("content query returned shared nested slices")
	}
}

func TestContentValidateRequiresPositiveMonsterHealth(t *testing.T) {
	if err := (Content{Monsters: []Monster{{ID: "slime"}}}).Validate(); err == nil {
		t.Fatal("expected missing monster health to be rejected")
	}
}

func TestContentValidateRejectsDropEntryWithInvalidWeight(t *testing.T) {
	content := Content{DropTables: []DropTable{{ID: "slime-drop", Entries: []DropEntry{{ItemID: "coin", Weight: 0}}}}}
	if err := content.Validate(); err == nil {
		t.Fatal("expected invalid drop weight to be rejected")
	}
}

func TestContentValidateRejectsMonsterWithUnknownAI(t *testing.T) {
	content := Content{Monsters: []Monster{{ID: "slime", MaxHP: 1, AIID: "missing-ai"}}}
	if err := content.Validate(); err == nil {
		t.Fatal("expected unknown AI to be rejected")
	}
}

func TestContentValidateRejectsSkillWithoutDamage(t *testing.T) {
	if err := (Content{Skills: []Skill{{ID: "slash"}}}).Validate(); err == nil {
		t.Fatal("expected skill damage to be required")
	}
}

func TestContentValidateRejectsInvalidAuthoritativeSkillRules(t *testing.T) {
	tests := []struct {
		name  string
		skill Skill
	}{
		{name: "negative range", skill: Skill{ID: "slash", Damage: 1, Range: -1}},
		{name: "negative cooldown", skill: Skill{ID: "slash", Damage: 1, CooldownMilliseconds: -1}},
		{name: "negative resource", skill: Skill{ID: "slash", Damage: 1, ResourceCost: -1}},
		{name: "unknown target", skill: Skill{ID: "slash", Damage: 1, Target: "anywhere"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := (Content{Skills: []Skill{test.skill}}).Validate(); err == nil {
				t.Fatal("expected invalid authoritative skill rule to be rejected")
			}
		})
	}
}

func TestContentValidateRequiresValidPlayerSkillLoadout(t *testing.T) {
	content := Content{
		Skills: []Skill{{ID: "slash", Damage: 1, ResourceCost: 3}},
		Player: PlayerDefaults{MaxResource: 2, Skills: []string{"slash", "missing"}},
	}
	if err := content.Validate(); err == nil {
		t.Fatal("expected invalid player skill loadout")
	}
	content.Player = PlayerDefaults{MaxResource: 3, Skills: []string{"slash"}}
	if err := content.Validate(); err != nil {
		t.Fatalf("valid player skill loadout: %v", err)
	}
}

func TestContentSkillReturnsCopyOfNamedDefinition(t *testing.T) {
	content := Content{Skills: []Skill{{ID: "slash", Damage: 3}}}
	skill, ok := content.Skill("slash")
	if !ok || skill.Damage != 3 {
		t.Fatalf("skill = %#v, ok = %v", skill, ok)
	}
}

func TestContentValidateRejectsAIWithUnknownAttackSkill(t *testing.T) {
	content := Content{AIs: []AI{{ID: "slime-ai", AggroRange: 2, AttackSkillID: "missing"}}}
	if err := content.Validate(); err == nil {
		t.Fatal("expected unknown AI attack skill to be rejected")
	}
}

func TestDropTablePickUsesConfiguredWeights(t *testing.T) {
	table := DropTable{ID: "slime-drop", Entries: []DropEntry{{ItemID: "coin", Weight: 2}, {ItemID: "gem", Weight: 1}}}
	item, ok := table.Pick(2)
	if !ok || item.ItemID != "gem" {
		t.Fatalf("item = %#v, ok = %v", item, ok)
	}
}

func TestContentValidateRejectsInstanceWithUnknownWaveMonster(t *testing.T) {
	content := Content{
		Maps:      []Map{{ID: "cave", Width: 8, Height: 8}},
		Instances: []Instance{{ID: "cave-run", MapID: "cave", MaxPlayers: 4, Waves: []Wave{{MonsterIDs: []string{"missing"}}}}},
	}
	if err := content.Validate(); err == nil {
		t.Fatal("expected unknown wave monster to be rejected")
	}
}
