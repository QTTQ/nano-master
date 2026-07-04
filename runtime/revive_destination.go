package runtime

// ReviveDestinationKind 表示一次复活落点的逻辑类别。
// 当前先区分墓地和安全区，后续可以继续扩展为营地、据点或脚本动态落点。
type ReviveDestinationKind string

const (
	// ReviveDestinationKindGraveyard 表示玩家会在墓地或复活点一类安全落点重生。
	ReviveDestinationKindGraveyard ReviveDestinationKind = "graveyard"
	// ReviveDestinationKindSafeZone 表示玩家会在安全区或营地一类非战斗落点重生。
	ReviveDestinationKindSafeZone ReviveDestinationKind = "safe_zone"
)

// ReviveDestination 表示一次可配置的复活落点。
// 它允许业务层按玩家、模式或剧情决定复活应落到哪个 zone/scene/坐标，而不是一律回出生点。
type ReviveDestination struct {
	Kind    ReviveDestinationKind `json:"kind,omitempty"`
	ZoneID  string                `json:"zoneId,omitempty"`
	SceneID string                `json:"sceneId,omitempty"`
	X       int                   `json:"x,omitempty"`
	Y       int                   `json:"y,omitempty"`
}

// SetPlayerReviveDestination 设置玩家当前使用的复活落点。
// 业务层可以在死亡前后把玩家切到墓地、安全区或临时营地等不同复活语义。
func (r *Runtime) SetPlayerReviveDestination(playerID string, destination ReviveDestination) {
	if playerID == "" {
		return
	}
	r.reviveDestinationMu.Lock()
	defer r.reviveDestinationMu.Unlock()
	r.reviveDestinations[playerID] = destination
}

// ClearPlayerReviveDestination 清理玩家当前配置的复活落点。
// 清理后，玩家会回退到 Actor 自身的出生点复活。
func (r *Runtime) ClearPlayerReviveDestination(playerID string) {
	if playerID == "" {
		return
	}
	r.reviveDestinationMu.Lock()
	defer r.reviveDestinationMu.Unlock()
	delete(r.reviveDestinations, playerID)
}

// PlayerReviveDestination 返回玩家当前配置的复活落点。
func (r *Runtime) PlayerReviveDestination(playerID string) (ReviveDestination, bool) {
	if playerID == "" {
		return ReviveDestination{}, false
	}
	r.reviveDestinationMu.RLock()
	defer r.reviveDestinationMu.RUnlock()
	destination, ok := r.reviveDestinations[playerID]
	return destination, ok
}
