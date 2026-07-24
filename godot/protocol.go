package godot

import "errors"

// HeartbeatCommand 是客户端发送的轻量应用层心跳。
// WebSocket 控制帧仍由底层库处理，这个消息用于刷新游戏会话在线时间并测量往返延迟。
type HeartbeatCommand struct {
	ClientTime int64 `json:"clientTime,omitempty"`
}

// HeartbeatAck 是服务端返回的心跳确认。
type HeartbeatAck struct {
	ClientTime int64 `json:"clientTime,omitempty"`
	ServerTime int64 `json:"serverTime"`
}

// LoginCommand 请求把 Godot 客户端绑定到一个游戏玩家。
type LoginCommand struct {
	PlayerID string `json:"playerId"`
}

// Validate 校验登录身份。
func (command LoginCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("login player id is required")
	}
	return nil
}

// InputCommand 是 Godot 客户端提交给权威世界的一条输入。
// 客户端只表达意图和本地序号，位置、碰撞与伤害始终由服务端裁定。
type InputCommand struct {
	PlayerID string `json:"playerId"`
	Sequence uint64 `json:"sequence"`
	MoveX    int    `json:"moveX"`
	MoveY    int    `json:"moveY"`
}

// SkillCommand 是 Godot 客户端提交的技能释放意图。
// 它不包含伤害等结算数据，服务端必须从 game 内容包解析技能规则。
type SkillCommand struct {
	PlayerID string `json:"playerId"`
	Sequence uint64 `json:"sequence"`
	TargetID string `json:"targetId"`
	SkillID  string `json:"skillId"`
}

// PickupCommand 请求拾取服务端快照中的一个场景掉落。
type PickupCommand struct {
	PlayerID string `json:"playerId"`
	Sequence uint64 `json:"sequence"`
	DropID   string `json:"dropId"`
}

// PartyAction 是 Godot 队伍命令动作。
type PartyAction string

// PartyActionJoin 表示玩家请求加入当前演示队伍。
const PartyActionJoin PartyAction = "join"

// PartyCommand 请求执行轻量队伍动作。
type PartyCommand struct {
	PlayerID string      `json:"playerId"`
	Action   PartyAction `json:"action"`
}

// Validate 校验队伍意图。
func (command PartyCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("party player id is required")
	}
	if command.Action != PartyActionJoin {
		return errors.New("unsupported party action")
	}
	return nil
}

// PartyState 是返回给 Godot 的轻量队伍状态。
type PartyState struct {
	LeaderID string   `json:"leaderId"`
	Members  []string `json:"members"`
}

// InstanceCommand 请求进入一个内容配置副本。
type InstanceCommand struct {
	PlayerID   string `json:"playerId"`
	Sequence   uint64 `json:"sequence"`
	InstanceID string `json:"instanceId"`
}

// ReturnCommand 请求从已完成副本返回大地图。
type ReturnCommand struct {
	PlayerID string `json:"playerId"`
	Sequence uint64 `json:"sequence"`
}

// Validate 校验返回意图。
func (command ReturnCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("return player id is required")
	}
	if command.Sequence == 0 {
		return errors.New("return sequence must be positive")
	}
	return nil
}

// Validate 校验副本进入意图。
func (command InstanceCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("instance player id is required")
	}
	if command.Sequence == 0 {
		return errors.New("instance sequence must be positive")
	}
	if command.InstanceID == "" {
		return errors.New("instance id is required")
	}
	return nil
}

// Validate 校验拾取意图。
func (command PickupCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("pickup player id is required")
	}
	if command.Sequence == 0 {
		return errors.New("pickup sequence must be positive")
	}
	if command.DropID == "" {
		return errors.New("pickup drop id is required")
	}
	return nil
}

// Validate 校验技能意图的稳定身份字段。
func (command SkillCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("skill player id is required")
	}
	if command.Sequence == 0 {
		return errors.New("skill sequence must be positive")
	}
	if command.TargetID == "" {
		return errors.New("skill target id is required")
	}
	if command.SkillID == "" {
		return errors.New("skill id is required")
	}
	return nil
}

// Validate 拒绝无法用于确认和纠偏的输入载荷。
func (command InputCommand) Validate() error {
	if command.PlayerID == "" {
		return errors.New("input player id is required")
	}
	if command.Sequence == 0 {
		return errors.New("input sequence must be positive")
	}
	return nil
}

// StateSnapshot 是服务端发送给 Godot 的最小权威状态。
// AcknowledgedSequence 让客户端丢弃已经被服务端消费的预测输入。
type StateSnapshot struct {
	SceneID              string         `json:"sceneId"`
	Tick                 uint64         `json:"tick"`
	AcknowledgedSequence uint64         `json:"acknowledgedSequence"`
	Player               Position       `json:"player"`
	Health               int            `json:"health"`
	Resource             int            `json:"resource"`
	Alive                bool           `json:"alive"`
	Actors               []ActorState   `json:"actors"`
	Drops                []DropState    `json:"drops"`
	Inventory            map[string]int `json:"inventory"`
	Instance             *InstanceState `json:"instance,omitempty"`
}

// InstanceState 是 Godot 显示副本波次与完成状态的最小视图。
type InstanceState struct {
	ID        string `json:"id"`
	Wave      int    `json:"wave"`
	Completed bool   `json:"completed"`
}

// ActorState 是 Godot 渲染和 AOI 实体管理使用的权威实体状态。
type ActorState struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Position Position `json:"position"`
	Health   int      `json:"health"`
	MaxHP    int      `json:"maxHP"`
	Alive    bool     `json:"alive"`
}

// DropState 是 Godot 场景中可展示和拾取的权威掉落。
type DropState struct {
	ID       string   `json:"id"`
	ItemID   string   `json:"itemId"`
	Quantity int      `json:"quantity"`
	Position Position `json:"position"`
}

// Position 是 Godot 同步协议使用的二维格子位置。
type Position struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Prediction 保存客户端尚未被权威服务器确认的本地输入。
// 它只重放未确认意图，因此服务端快照始终是最终真相。
type Prediction struct {
	position Position
	pending  []InputCommand
}

// NewPrediction 用当前权威位置创建预测状态。
func NewPrediction(position Position) *Prediction { return &Prediction{position: position} }

// ApplyLocal 应用一条本地输入并记录它，供收到确认快照后重放。
func (p *Prediction) ApplyLocal(command InputCommand) Position {
	p.position = applyInput(p.position, command)
	p.pending = append(p.pending, command)
	return p.position
}

// Reconcile 用权威位置替换预测基线，移除已确认输入并重放余下输入。
func (p *Prediction) Reconcile(snapshot StateSnapshot) Position {
	p.position = snapshot.Player
	remaining := p.pending[:0]
	for _, command := range p.pending {
		if command.Sequence > snapshot.AcknowledgedSequence {
			remaining = append(remaining, command)
			p.position = applyInput(p.position, command)
		}
	}
	p.pending = remaining
	return p.position
}

func applyInput(position Position, command InputCommand) Position {
	position.X += command.MoveX
	position.Y += command.MoveY
	return position
}

// InterpolatePosition 在两份权威快照之间计算 Godot 的渲染位置。
// fraction 会被限制在 0 到 1，避免网络时间估计异常时出现越界渲染。
func InterpolatePosition(from, to Position, fraction float64) Position {
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	return Position{X: from.X + int(float64(to.X-from.X)*fraction), Y: from.Y + int(float64(to.Y-from.Y)*fraction)}
}
