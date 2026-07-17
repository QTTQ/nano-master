package world

import "github.com/QTTQ/nano-master/game"

// DropRoller 返回 [0,totalWeight) 范围内的随机值。
type DropRoller func(totalWeight int) int

// ConfiguredDropHandler 接收怪物首次死亡事件及其解析出的权威掉落。
type ConfiguredDropHandler func(death ActorDiedEvent, drop game.DropEntry)

// ConfiguredDropDriver 通过场景版本事件监听怪物死亡并解析内容掉落。
type ConfiguredDropDriver struct {
	content game.Content
	roll    DropRoller
	handle  ConfiguredDropHandler
	cursor  uint64
}

// NewConfiguredDropDriver 创建配置化死亡掉落驱动器。
func NewConfiguredDropDriver(content game.Content, roller DropRoller, handler ConfiguredDropHandler) *ConfiguredDropDriver {
	return &ConfiguredDropDriver{content: content.Clone(), roll: roller, handle: handler}
}

func (d *ConfiguredDropDriver) initializeDriver(scene *Scene) {
	if d == nil || scene == nil {
		return
	}
	// 驱动从注册时刻开始消费，不能把事件窗口中的历史死亡补发给后来加入的会话。
	d.cursor = scene.version.Load()
}

// Tick 消费当前 Tick 已产生的死亡事件，每个版本只处理一次。
func (d *ConfiguredDropDriver) Tick(scene *Scene) {
	if d == nil || scene == nil || d.roll == nil || d.handle == nil {
		return
	}
	events, _ := scene.RecentEventsAfter(d.cursor, 0)
	for _, update := range events {
		if update.Version > d.cursor {
			d.cursor = update.Version
		}
		death, ok := update.Event.(ActorDiedEvent)
		if !ok || death.Kind != ActorKindMonster {
			continue
		}
		templateID := death.TemplateID
		if templateID == "" {
			templateID = death.ActorID
		}
		monster, ok := d.content.Monster(templateID)
		if !ok || monster.DropTableID == "" {
			continue
		}
		table, ok := d.content.DropTable(monster.DropTableID)
		if !ok {
			continue
		}
		total := 0
		for _, entry := range table.Entries {
			if entry.Weight > 0 {
				total += entry.Weight
			}
		}
		if total <= 0 {
			continue
		}
		drop, ok := table.Pick(d.roll(total))
		if ok {
			d.handle(death, drop)
		}
	}
}
