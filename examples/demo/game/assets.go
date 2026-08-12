package main

var (
	itemDefs = map[string]*ItemDef{
		"wooden_sword":  {ID: "wooden_sword", Name: "木剑", Category: ItemWeapon, AttackBonus: 3, Price: 10, Color: "#8B4513", Description: "初学者用的木剑"},
		"iron_sword":    {ID: "iron_sword", Name: "铁剑", Category: ItemWeapon, AttackBonus: 8, Price: 50, Color: "#808080", Description: "锋利的铁剑"},
		"steel_sword":   {ID: "steel_sword", Name: "钢剑", Category: ItemWeapon, AttackBonus: 15, Price: 200, Color: "#C0C0C0", Description: "精钢打造的剑"},
		"flame_sword":   {ID: "flame_sword", Name: "火焰剑", Category: ItemWeapon, AttackBonus: 25, Price: 500, Color: "#FF4500", Description: "附魔火焰之力"},
		"leather_armor": {ID: "leather_armor", Name: "皮甲", Category: ItemArmor, DefenseBonus: 3, Price: 15, Color: "#8B6914", Description: "轻便的皮甲"},
		"iron_armor":    {ID: "iron_armor", Name: "铁甲", Category: ItemArmor, DefenseBonus: 8, Price: 60, Color: "#696969", Description: "坚固的铁甲"},
		"steel_armor":   {ID: "steel_armor", Name: "钢甲", Category: ItemArmor, DefenseBonus: 15, Price: 250, Color: "#A9A9A9", Description: "精钢铠甲"},
		"dragon_armor":  {ID: "dragon_armor", Name: "龙鳞甲", Category: ItemArmor, DefenseBonus: 30, Price: 800, Color: "#FFD700", Description: "龙鳞制成的铠甲"},
		"ring_hp":       {ID: "ring_hp", Name: "生命戒指", Category: ItemAccessory, HPBonus: 50, Price: 30, Color: "#FF69B4", Description: "提升生命上限"},
		"ring_mp":       {ID: "ring_mp", Name: "魔力戒指", Category: ItemAccessory, MPBonus: 30, Price: 30, Color: "#87CEEB", Description: "提升魔力上限"},
		"ring_power":    {ID: "ring_power", Name: "力量戒指", Category: ItemAccessory, AttackBonus: 5, DefenseBonus: 5, Price: 100, Color: "#FF0000", Description: "攻防一体的戒指"},
		"hp_potion":     {ID: "hp_potion", Name: "生命药水", Category: ItemConsumable, Price: 5, Color: "#FF4444", Description: "恢复50点生命"},
		"mp_potion":     {ID: "mp_potion", Name: "魔力药水", Category: ItemConsumable, Price: 5, Color: "#4444FF", Description: "恢复30点魔力"},
		"slime_gel":     {ID: "slime_gel", Name: "史莱姆凝胶", Category: ItemMaterial, Price: 2, Color: "#32CD32", Description: "史莱姆掉落的粘液"},
		"wolf_fang":     {ID: "wolf_fang", Name: "狼牙", Category: ItemMaterial, Price: 5, Color: "#FFFFF0", Description: "狼的尖牙"},
		"treant_wood":   {ID: "treant_wood", Name: "树精之木", Category: ItemMaterial, Price: 10, Color: "#8B4513", Description: "树精的枝干"},
		"boss_core":     {ID: "boss_core", Name: "首领核心", Category: ItemMaterial, Price: 50, Color: "#FF00FF", Description: "首领的能量核心"},
	}

	monsterDefs = map[MonsterKind]*MonsterDef{
		MonsterSlime: {
			Kind: MonsterSlime, Name: "史莱姆", MaxHP: 30, Attack: 5, Defense: 1,
			ExpReward: 10, GoldReward: 2, Speed: 1.0, Color: "#32CD32", Size: 0.7, Shape: "circle",
			DropTable: []DropEntry{
				{ItemID: "slime_gel", Probability: 0.6},
				{ItemID: "hp_potion", Probability: 0.2},
			},
		},
		MonsterWolf: {
			Kind: MonsterWolf, Name: "狼", MaxHP: 60, Attack: 12, Defense: 3,
			ExpReward: 25, GoldReward: 5, Speed: 1.8, Color: "#8B4513", Size: 0.9, Shape: "triangle",
			DropTable: []DropEntry{
				{ItemID: "wolf_fang", Probability: 0.5},
				{ItemID: "wooden_sword", Probability: 0.1},
				{ItemID: "leather_armor", Probability: 0.1},
			},
		},
		MonsterTreant: {
			Kind: MonsterTreant, Name: "树精", MaxHP: 120, Attack: 20, Defense: 8,
			ExpReward: 60, GoldReward: 12, Speed: 0.6, Color: "#006400", Size: 1.2, Shape: "square",
			DropTable: []DropEntry{
				{ItemID: "treant_wood", Probability: 0.6},
				{ItemID: "iron_sword", Probability: 0.08},
				{ItemID: "iron_armor", Probability: 0.08},
				{ItemID: "ring_hp", Probability: 0.05},
			},
		},
		MonsterBoss: {
			Kind: MonsterBoss, Name: "暗影领主", MaxHP: 500, Attack: 40, Defense: 15,
			ExpReward: 200, GoldReward: 50, Speed: 0.8, Color: "#8B0000", Size: 1.5, Shape: "circle",
			DropTable: []DropEntry{
				{ItemID: "boss_core", Probability: 1.0},
				{ItemID: "flame_sword", Probability: 0.3},
				{ItemID: "dragon_armor", Probability: 0.3},
				{ItemID: "ring_power", Probability: 0.2},
			},
		},
	}

	skills = []*SkillDef{
		{ID: "fireball", Name: "火球术", Key: "Q", Damage: 30, MPCost: 15, Cooldown: 10, Range: 5, Color: "#FF4500", Description: "发射火球造成30点伤害"},
		{ID: "ice_lance", Name: "冰枪术", Key: "W", Damage: 20, MPCost: 10, Cooldown: 8, Range: 6, Color: "#00BFFF", Description: "冰枪造成20点伤害，附带减速"},
		{ID: "meteor", Name: "流星", Key: "E", Damage: 50, MPCost: 30, Cooldown: 20, Range: 4, Color: "#FFD700", Description: "召唤流星造成50点范围伤害"},
		{ID: "arcane_blast", Name: "奥术冲击", Key: "R", Damage: 40, MPCost: 25, Cooldown: 15, Range: 5, Color: "#9932CC", Description: "奥术能量冲击造成40点伤害"},
	}

	// 等级表：1-20级
	levelTable = []LevelEntry{
		{ExpNeeded: 0, HPGain: 0, MPGain: 0, AtkGain: 0, DefGain: 0},
		{ExpNeeded: 20, HPGain: 10, MPGain: 5, AtkGain: 2, DefGain: 1},
		{ExpNeeded: 50, HPGain: 12, MPGain: 6, AtkGain: 2, DefGain: 1},
		{ExpNeeded: 100, HPGain: 14, MPGain: 7, AtkGain: 3, DefGain: 2},
		{ExpNeeded: 180, HPGain: 16, MPGain: 8, AtkGain: 3, DefGain: 2},
		{ExpNeeded: 300, HPGain: 20, MPGain: 10, AtkGain: 4, DefGain: 2},
		{ExpNeeded: 500, HPGain: 25, MPGain: 12, AtkGain: 4, DefGain: 3},
		{ExpNeeded: 800, HPGain: 30, MPGain: 15, AtkGain: 5, DefGain: 3},
		{ExpNeeded: 1200, HPGain: 35, MPGain: 18, AtkGain: 5, DefGain: 4},
		{ExpNeeded: 1800, HPGain: 40, MPGain: 20, AtkGain: 6, DefGain: 4},
		{ExpNeeded: 2600, HPGain: 50, MPGain: 25, AtkGain: 7, DefGain: 5},
		{ExpNeeded: 3600, HPGain: 55, MPGain: 28, AtkGain: 8, DefGain: 5},
		{ExpNeeded: 5000, HPGain: 60, MPGain: 30, AtkGain: 8, DefGain: 6},
		{ExpNeeded: 7000, HPGain: 70, MPGain: 35, AtkGain: 9, DefGain: 6},
		{ExpNeeded: 10000, HPGain: 80, MPGain: 40, AtkGain: 10, DefGain: 7},
		{ExpNeeded: 14000, HPGain: 90, MPGain: 45, AtkGain: 11, DefGain: 8},
		{ExpNeeded: 20000, HPGain: 100, MPGain: 50, AtkGain: 12, DefGain: 9},
		{ExpNeeded: 30000, HPGain: 120, MPGain: 60, AtkGain: 14, DefGain: 10},
		{ExpNeeded: 50000, HPGain: 150, MPGain: 75, AtkGain: 16, DefGain: 12},
		{ExpNeeded: 100000, HPGain: 200, MPGain: 100, AtkGain: 20, DefGain: 15},
	}

	// 地图数据：35x20 网格，0=草地 1=水 2=森林 3=石地 4=墙
	mapData = [][]TileType{
		{4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4},
		{4, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 3, 3, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 3, 3, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4},
		{4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4},
	}

	// 怪物出生点
	monsterSpawns = []struct {
		Kind  MonsterKind
		X, Y  float64
		Count int
	}{
		{MonsterSlime, 5, 5, 3},
		{MonsterSlime, 15, 4, 2},
		{MonsterSlime, 8, 12, 2},
		{MonsterWolf, 10, 3, 2},
		{MonsterWolf, 20, 8, 2},
		{MonsterTreant, 22, 4, 1},
		{MonsterTreant, 6, 14, 1},
		{MonsterBoss, 28, 10, 1},
		{MonsterBoss, 12, 16, 1},
	}
)