package equipment

// Template 表示一类装备模板。
// 它描述“这类装备默认提供哪些属性、通常应该放在哪个槽位”，
// 让运行时可以把物品实例和策划模板拆开，而不是把所有属性都绑死在单个物品 ID 上。
type Template struct {
	TemplateID string         `json:"templateId"`
	Slot       string         `json:"slot,omitempty"`
	Modifiers  map[string]int `json:"modifiers,omitempty"`
}
