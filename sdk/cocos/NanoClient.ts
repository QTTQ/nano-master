/**
 * NanoClient 是 Cocos Creator 3.x 可直接复制使用的 Nano WebSocket SDK。
 * 它只处理连接、心跳、命令序号、预测纠偏和快照事件，不依赖 Cocos 场景节点。
 */

export type NanoConnectionState = "disconnected" | "connecting" | "open" | "reconnecting";

export interface NanoPoint {
  x: number;
  y: number;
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
}

type EventName = keyof NanoClientEvents;
type EventHandler = (...args: any[]) => void;

/** NanoClient 提供 Cocos Creator 客户端的最小网络和同步能力。 */
export class NanoClient {
  private readonly options: Required<NanoClientOptions>;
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

  /** 创建一个尚未连接的客户端。 */
  constructor(options: NanoClientOptions) {
    this.options = {
      reconnectDelayMs: 1000,
      heartbeatIntervalMs: 5000,
      heartbeatTimeoutMs: 15000,
      ...options,
    };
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
    this.send("login", { playerId: this.options.playerId });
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
