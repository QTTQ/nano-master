/**
 * NanoClient 是 Cocos Creator 3.x 可直接复制使用的 Nano WebSocket SDK。
 * 它只处理连接、心跳、命令序号、预测纠偏和快照事件，不依赖 Cocos 场景节点。
 */

export type NanoConnectionState = "disconnected" | "connecting" | "open" | "reconnecting";

export interface NanoPoint {
  x: number;
  y: number;
}

/** TurnActionKind 是回合制行动的命令类别，与服务端 godot.TurnActionKind 一一对应。 */
export type NanoTurnActionKind = "basic" | "skill";

/** NanoTurnParticipant 是回合战斗中一名参战者的权威状态。 */
export interface NanoTurnParticipant {
  actorId: string;
  side: string;
  health: number;
  maxHP: number;
  alive: boolean;
}

/** NanoTurnActionResult 是服务端最近一次结算的行动明细。 */
export interface NanoTurnActionResult {
  attackerId: string;
  targetId: string;
  skillId?: string;
  kind: string;
  /** 本次结算造成的伤害，由服务端业务公式决定。 */
  damage: number;
  /** 结算公式标签，由业务自定义，例如 "crit" / "blocked"。 */
  formula?: string;
  /** 结算时读取到的评级；敌方行动等不受评级驱动的情况为空。 */
  rating?: string;
}

/**
 * NanoTurnState 是服务端下发的回合战斗权威状态。
 *
 * 回合制状态必须以它为准，不能依赖事件流：服务端事件通道在消费不及时会丢弃事件，
 * 断线重连后也可能错过中间事件，而状态推送保证客户端总能收敛到正确的当前回合。
 */
export interface NanoTurnState {
  phase: string;
  round: number;
  maxRounds?: number;
  currentActorId?: string;
  currentSide?: string;
  ended: boolean;
  outcome?: string;
  /**
   * 当前行动者本次已提交的评级。
   *
   * 取值为 "pending" 时表示"没听清，请再念一遍"：不计失败、不耗回合，
   * 应当提示玩家重念而不是播放失败表现。
   */
  lastRating?: string;
  lastDamage?: number;
  /**
   * 最近一次结算的行动明细；尚未结算时为空。
   *
   * 表现层靠它决定飘字落在谁头上、播放哪种评级反馈：
   * 只有伤害数字时，客户端分不清"念错了所以 0 伤害"和"这一回合没出手"。
   */
  lastAction?: NanoTurnActionResult;
  participants?: NanoTurnParticipant[];
}

export interface NanoSnapshot {
  sceneId?: string;
  tick?: number;
  acknowledgedSequence?: number;
  player?: NanoPoint;
  actors?: Array<Record<string, unknown>>;
  drops?: Array<Record<string, unknown>>;
  [key: string]: unknown;
}

export interface NanoClientOptions {
  url: string;
  playerId: string;
  /**
   * 登录时附带的业务参数，会并入 login 载荷，重连时原样重发。
   *
   * 业务用它传一局战斗的上下文（例如打哪一关、参战方配置）；
   * 不传时服务端按默认局开战，旧用法不受影响。
   */
  loginExtras?: Record<string, unknown>;
  /**
   * 连接建立后是否自动发送框架的 login 命令，默认 true。
   *
   * 自己的账号体系不需要这条命令时设为 false，改为监听 connected 事件自行登录。
   */
  autoLogin?: boolean;
  reconnectDelayMs?: number;
  heartbeatIntervalMs?: number;
  heartbeatTimeoutMs?: number;
}

export interface NanoClientEvents {
  stateChanged: (state: NanoConnectionState) => void;
  connected: () => void;
  disconnected: () => void;
  snapshot: (snapshot: NanoSnapshot) => void;
  message: (type: string, payload: Record<string, unknown>) => void;
  heartbeat: (roundTripMs: number) => void;
  error: (error: Error) => void;
  /** turnState 在收到服务端回合状态时触发。 */
  turnState: (state: NanoTurnState) => void;
}

type EventName = keyof NanoClientEvents;
type EventHandler = (...args: any[]) => void;

/** NanoClient 提供 Cocos Creator 客户端的最小网络和同步能力。 */
export class NanoClient {
  // 数值型参数在构造时补默认值，所以对外按"必有"看待；
  // loginExtras 是纯可选的业务参数，保持可选，发送时再做空值兜底。
  private readonly options: Required<Omit<NanoClientOptions, "loginExtras">> &
    Pick<NanoClientOptions, "loginExtras">;
  private socket: WebSocket | undefined;
  private reconnectTimer: ReturnType<typeof setTimeout> | undefined;
  private heartbeatTimer: ReturnType<typeof setInterval> | undefined;
  private heartbeatDeadlineTimer: ReturnType<typeof setTimeout> | undefined;
  private readonly listeners = new Map<EventName, Set<EventHandler>>();
  private _state: NanoConnectionState = "disconnected";
  private _sequence = 0;
  private _authorityPosition: NanoPoint = { x: 0, y: 0 };
  private _predictedPosition: NanoPoint = { x: 0, y: 0 };
  private readonly _pendingInputs: Array<Record<string, unknown>> = [];
  private shouldReconnect = true;
  private awaitingLoginSnapshot = false;
  private heartbeatSentAt = 0;
  private _turnState: NanoTurnState | undefined;

  /** 创建一个尚未连接的客户端。 */
  constructor(options: NanoClientOptions) {
    this.options = {
      reconnectDelayMs: 1000,
      heartbeatIntervalMs: 5000,
      heartbeatTimeoutMs: 15000,
      autoLogin: true,
      ...options,
    };
  }

  /** 当前玩家标识。 */
  get playerId(): string {
    return this.options.playerId;
  }

  /**
   * 更新玩家标识。
   *
   * 身份要等自己的登录流程跑完才知道（例如账号登录后才拿到 id），
   * 而连接必须先建立才能登录，因此标识需要能在连接之后补上。
   */
  setPlayerId(playerId: string): void {
    this.options.playerId = playerId;
  }

  /**
   * 发送一条业务自定义消息。
   *
   * 信封格式与内置命令一致，因此连接、心跳与重连不需要为业务消息单独实现。
   * 未连接时返回 false，由调用方决定是排队还是提示。
   */
  sendMessage(type: string, payload: Record<string, unknown> = {}): boolean {
    return this.send(type, payload);
  }

  /** 当前连接状态。 */
  get state(): NanoConnectionState {
    return this._state;
  }

  /** 当前客户端序号。 */
  get sequence(): number {
    return this._sequence;
  }

  /** 当前服务端权威位置。 */
  get authorityPosition(): NanoPoint {
    return { ...this._authorityPosition };
  }

  /** 当前本地预测位置。 */
  get predictedPosition(): NanoPoint {
    return { ...this._predictedPosition };
  }

  /** 监听 SDK 事件。 */
  on<Event extends EventName>(event: Event, handler: NanoClientEvents[Event]): () => void {
    let handlers = this.listeners.get(event);
    if (!handlers) {
      handlers = new Set<EventHandler>();
      this.listeners.set(event, handlers);
    }
    handlers.add(handler as EventHandler);
    return () => handlers?.delete(handler as EventHandler);
  }

  /** 建立连接并自动登录。 */
  connect(): void {
    this.shouldReconnect = true;
    this.clearReconnectTimer();
    if (this.socket && this.socket.readyState !== WebSocket.CLOSED) {
      this.socket.close(1000, "replace connection");
    }
    this.setState("connecting");
    const socket = new WebSocket(this.options.url);
    this.socket = socket;
    socket.onopen = () => this.handleOpen(socket);
    socket.onmessage = (event) => this.handleMessage(event.data);
    socket.onerror = () => this.emit("error", new Error("Nano WebSocket error"));
    socket.onclose = () => this.handleClose(socket);
  }

  /** 停止自动重连并关闭连接。 */
  disconnect(): void {
    this.shouldReconnect = false;
    this.clearReconnectTimer();
    this.stopHeartbeat();
    this.socket?.close(1000, "client disconnect");
    this.socket = undefined;
    this.setState("disconnected");
  }

  /** 发送移动意图并立即更新本地预测位置。 */
  sendInput(moveX: number, moveY: number): number {
    const sequence = this.nextSequence();
    const command = { playerId: this.options.playerId, sequence, moveX, moveY };
    this._pendingInputs.push(command);
    this._predictedPosition = {
      x: this._predictedPosition.x + moveX,
      y: this._predictedPosition.y + moveY,
    };
    this.send("input", command);
    return sequence;
  }

  /** 发送技能意图。 */
  sendSkill(skillId: string, targetId: string): number {
    const sequence = this.nextSequence();
    this.send("skill", { playerId: this.options.playerId, sequence, skillId, targetId });
    return sequence;
  }

  /** 请求拾取一个权威掉落。 */
  sendPickup(dropId: string): number {
    const sequence = this.nextSequence();
    this.send("pickup", { playerId: this.options.playerId, sequence, dropId });
    return sequence;
  }

  /** 发送队伍动作。 */
  sendParty(action: string): void {
    this.send("party", { playerId: this.options.playerId, action });
  }

  /** 请求进入副本。 */
  sendInstance(instanceId: string): number {
    const sequence = this.nextSequence();
    this.send("instance", { playerId: this.options.playerId, sequence, instanceId });
    return sequence;
  }

  /** 请求返回大地图。 */
  sendReturn(): number {
    const sequence = this.nextSequence();
    this.send("return", { playerId: this.options.playerId, sequence });
    return sequence;
  }

  /**
   * 提交当前行动者的评级。
   *
   * effectID 是业务自定义凭证：低风险场景可以直接传评级字符串
   * （"perfect" / "good" / "fail" / "pending"），因为评测在端侧完成；
   * 高风险场景应当传录音标识或行动令牌，由服务端复核后再解析成评级。
   *
   * 评级必须在 sendTurnAction 之前提交：服务端在结算伤害时同步读取评级，
   * 没有评级就提交行动会被拒绝且不消耗回合。
   */
  sendTurnRating(effectId: string): boolean {
    return this.send("turn_rating", { playerId: this.options.playerId, effectId });
  }

  /**
   * 提交当前行动者的行动。
   *
   * 不传伤害：伤害始终由服务端裁定，客户端只能表达"打谁"和"用哪个技能"。
   * 评级为 "pending" 时服务端不会入队也不会推进回合，此时应当提示玩家重念。
   */
  sendTurnAction(targetId: string, kind: NanoTurnActionKind, skillId?: string): boolean {
    const payload: Record<string, unknown> = {
      playerId: this.options.playerId,
      targetId,
      kind,
    };
    if (skillId !== undefined) {
      payload.skillId = skillId;
    }
    return this.send("turn_action", payload);
  }

  /** 最近一次收到的回合状态；尚未收到时为 undefined。 */
  get turnState(): NanoTurnState | undefined {
    return this._turnState;
  }

  /**
   * 判断当前是否轮到本机玩家行动。
   *
   * 回合制表现层用它决定是否开放输入：敌方回合与战斗结束后都不应接受操作。
   */
  get isMyTurn(): boolean {
    const state = this._turnState;
    if (!state || state.ended) return false;
    return state.currentActorId === this.options.playerId;
  }

  /**
   * 判断最近一次评级是否为"待定，需要重念"。
   *
   * 待定不计失败、不耗回合，应当提示"没听清，请再念一遍"而不是播放失败表现。
   */
  get needsRetry(): boolean {
    const state = this._turnState;
    return !!state && !state.ended && state.lastRating === "pending";
  }

  /** 按 actorId 查找参战者状态；不存在时返回 undefined。 */
  turnParticipant(actorId: string): NanoTurnParticipant | undefined {
    return this._turnState?.participants?.find((participant) => participant.actorId === actorId);
  }

  /** 最近一次结算的行动明细；尚未结算时为 undefined。 */
  get lastAction(): NanoTurnActionResult | undefined {
    return this._turnState?.lastAction;
  }

  /** 使用服务端快照完成预测纠偏，并返回新的预测位置。 */
  reconcile(snapshot: NanoSnapshot): NanoPoint {
    const acknowledged = Number(snapshot.acknowledgedSequence ?? 0);
    this._sequence = Math.max(this._sequence, acknowledged);
    const player = snapshot.player ?? { x: 0, y: 0 };
    this._authorityPosition = { x: Number(player.x ?? 0), y: Number(player.y ?? 0) };
    this._predictedPosition = { ...this._authorityPosition };
    const remaining = this._pendingInputs.filter((command) => Number(command.sequence) > acknowledged);
    for (const command of remaining) {
      this._predictedPosition.x += Number(command.moveX ?? 0);
      this._predictedPosition.y += Number(command.moveY ?? 0);
    }
    this._pendingInputs.splice(0, this._pendingInputs.length, ...remaining);
    return this.predictedPosition;
  }

  /** 在两份权威位置之间做远端实体渲染插值。 */
  static interpolatePosition(from: NanoPoint, to: NanoPoint, fraction: number): NanoPoint {
    const t = Math.max(0, Math.min(1, fraction));
    return { x: from.x + (to.x - from.x) * t, y: from.y + (to.y - from.y) * t };
  }

  private send(type: string, payload: Record<string, unknown>): boolean {
    if (!this.socket || this.socket.readyState !== WebSocket.OPEN) {
      return false;
    }
    try {
      this.socket.send(JSON.stringify({ type, payload }));
      return true;
    } catch (error) {
      this.emit("error", error instanceof Error ? error : new Error(String(error)));
      return false;
    }
  }

  private handleOpen(socket: WebSocket): void {
    if (this.socket !== socket) return;
    this.awaitingLoginSnapshot = true;
    this.setState("open");
    this.emit("connected");
    if (this.options.autoLogin) {
      this.send("login", { playerId: this.options.playerId, ...(this.options.loginExtras ?? {}) });
    }
    this.startHeartbeat();
  }

  private handleClose(socket: WebSocket): void {
    if (this.socket !== socket) return;
    this.stopHeartbeat();
    this.socket = undefined;
    if (!this.shouldReconnect) {
      this.setState("disconnected");
      return;
    }
    this.setState("reconnecting");
    this.emit("disconnected");
    this.reconnectTimer = setTimeout(() => this.connect(), this.options.reconnectDelayMs);
  }

  private handleMessage(raw: unknown): void {
    if (typeof raw !== "string") {
      this.emit("error", new Error("Nano SDK expects a JSON text envelope"));
      return;
    }
    let envelope: { type?: string; payload?: Record<string, unknown> };
    try {
      envelope = JSON.parse(raw);
    } catch {
      this.emit("error", new Error("invalid Nano JSON envelope"));
      return;
    }
    const type = String(envelope.type ?? "");
    const payload = envelope.payload ?? {};
    if (type === "snapshot") {
      this.reconcile(payload as NanoSnapshot);
      if (this.awaitingLoginSnapshot) {
        this.awaitingLoginSnapshot = false;
        for (const command of this._pendingInputs) this.send("input", command);
      }
      this.emit("snapshot", payload as NanoSnapshot);
    } else if (type === "turn_state") {
      // 回合状态是权威真相：每次收到都覆盖本地缓存并通知表现层。
      // 回合制不依赖事件流做状态推进，因为服务端事件通道可能丢事件。
      this._turnState = payload as unknown as NanoTurnState;
      this.emit("turnState", this._turnState);
    } else if (type === "heartbeat_ack") {
      const sentAt = Number(payload.clientTime ?? 0);
      // 只确认当前正在等待的心跳，旧心跳迟到时不能清掉新心跳的超时保护。
      if (sentAt > 0 && sentAt === this.heartbeatSentAt) {
        if (this.heartbeatDeadlineTimer) clearTimeout(this.heartbeatDeadlineTimer);
        this.heartbeatDeadlineTimer = undefined;
        this.heartbeatSentAt = 0;
        this.emit("heartbeat", Math.max(0, Date.now() - sentAt));
      }
    }
    this.emit("message", type, payload);
  }

  private startHeartbeat(): void {
    this.stopHeartbeat();
    if (this.options.heartbeatIntervalMs <= 0) return;
    this.heartbeatTimer = setInterval(() => {
      const sentAt = Date.now();
      if (!this.send("heartbeat", { clientTime: sentAt })) return;
      if (this.heartbeatDeadlineTimer) clearTimeout(this.heartbeatDeadlineTimer);
      this.heartbeatSentAt = sentAt;
      if (this.options.heartbeatTimeoutMs > 0) {
        this.heartbeatDeadlineTimer = setTimeout(() => {
          if (this.heartbeatSentAt === sentAt) {
            this.socket?.close(1001, "heartbeat timeout");
          }
        }, this.options.heartbeatTimeoutMs);
      }
    }, this.options.heartbeatIntervalMs);
  }

  private stopHeartbeat(): void {
    if (this.heartbeatTimer) clearInterval(this.heartbeatTimer);
    if (this.heartbeatDeadlineTimer) clearTimeout(this.heartbeatDeadlineTimer);
    this.heartbeatTimer = undefined;
    this.heartbeatDeadlineTimer = undefined;
    this.heartbeatSentAt = 0;
  }

  private nextSequence(): number {
    this._sequence += 1;
    return this._sequence;
  }

  private setState(state: NanoConnectionState): void {
    if (this._state === state) return;
    this._state = state;
    this.emit("stateChanged", state);
  }

  private emit<Event extends EventName>(event: Event, ...args: Parameters<NanoClientEvents[Event]>): void {
    for (const handler of this.listeners.get(event) ?? []) handler(...args);
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer) clearTimeout(this.reconnectTimer);
    this.reconnectTimer = undefined;
  }
}
