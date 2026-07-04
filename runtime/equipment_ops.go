package runtime

import "github.com/QTTQ/nano-masterai/equipment"

// EquipItem 根据物品绑定的模板自动推导槽位并完成穿戴。
func (r *Runtime) EquipItem(playerID, itemID string) (equipment.Entry, error) {
	return r.equipment.EquipByItem(playerID, itemID)
}

// ReplaceEquipment 把指定槽位中的旧装备替换成一件新装备。
func (r *Runtime) ReplaceEquipment(playerID, slot, itemID string) (equipment.Entry, error) {
	return r.equipment.Replace(playerID, slot, itemID)
}
