const stateStore = {
  sessionId: "",
  state: null,
  stream: null,
  refreshTimer: null,
  refreshQueued: null,
  refreshInFlight: null,
  refreshRequestedWhileBusy: false,
  selectedTargetId: "",
  actorScreenPositions: [],
  sceneBounds: null,
};
const sessionStorageKey = "webmmo_session_id";
const windowNamePrefix = "webmmo:";

const canvas = document.getElementById("scene-canvas");
const ctx = canvas.getContext("2d");
const eventList = document.getElementById("event-list");
const inventoryList = document.getElementById("inventory-list");
const mailList = document.getElementById("mail-list");
const economyList = document.getElementById("economy-list");
const skillList = document.getElementById("skill-list");
const actorList = document.getElementById("actor-list");
const diagnosticsBox = document.getElementById("diagnostics");
const broadcastInput = document.getElementById("broadcast-input");
const targetCard = document.getElementById("target-card");
const instancePanel = document.getElementById("instance-panel");
const instanceResetButton = document.getElementById("instance-reset-btn");
const instanceLeaveButton = document.getElementById("instance-leave-btn");
const reviveButton = document.getElementById("revive-btn");
const hint = document.getElementById("hint");

document.querySelectorAll("[data-action]").forEach((button) => {
  button.addEventListener("click", async () => {
    const action = button.dataset.action;
    try {
      if (action === "connect") {
        await connectSession();
        return;
      }
      if (action === "reconnect") {
        await reconnectSession();
        return;
      }
      if (action === "disconnect") {
        await disconnectSession();
        return;
      }
      if (action === "revive") {
        await postAction("/api/action/revive", {}, "已提交复活指令，角色正在回到可操作状态。");
        return;
      }
      if (action === "reward") {
        await postAction("/api/action/mail-reward", {}, "已发放奖励：2 瓶药水、100 金币和 1 封带附件邮件。");
        return;
      }
      if (action === "broadcast") {
        await postAction("/api/action/broadcast", { message: broadcastInput.value }, "已发送世界广播。", { refresh: false });
        return;
      }
      if (action === "instance") {
        await postAction("/api/action/instance", {}, "已创建并进入独立副本场景。");
        return;
      }
      if (action === "instance-reset") {
        await postAction("/api/action/instance/reset", {}, "已重置当前副本，本轮挑战重新开始。");
        return;
      }
      if (action === "instance-leave") {
        await postAction("/api/action/instance/leave", {}, "已离开当前副本并返回野外。");
        return;
      }
      if (action === "attack") {
        const target = currentTarget();
        await postAction("/api/action/attack", { targetId: target?.actorId || "" }, target ? `已对 ${target.actorId} 发起普通攻击。` : "已发起普通攻击。", { refresh: false });
        return;
      }
      if (action === "cast") {
        const target = currentTarget();
        await postAction("/api/action/cast", { targetId: target?.actorId || "" }, target ? `已对 ${target.actorId} 释放火球术。` : "已释放火球术。", { refresh: false });
      }
    } catch (error) {
      setConnectionState(`操作失败: ${error.message}`);
      setHint(`操作失败：${error.message}`);
    }
  });
});

document.querySelectorAll("[data-move]").forEach((button) => {
  button.addEventListener("click", async () => {
    const [dx, dy] = button.dataset.move.split(",").map(Number);
    await movePlayer(dx, dy);
  });
});

canvas.addEventListener("click", (event) => {
  const rect = canvas.getBoundingClientRect();
  const x = event.clientX - rect.left;
  const y = event.clientY - rect.top;
  const picked = pickActorAt(x, y);
  if (!picked || picked.kind !== "monster") {
    return;
  }
  stateStore.selectedTargetId = picked.actorId;
  renderTargetCard();
  renderActorList();
  setHint(`当前目标已切换为 ${picked.actorId}。`);
});

canvas.addEventListener("contextmenu", async (event) => {
  event.preventDefault();
  if (!stateStore.sessionId) {
    return;
  }
  const rect = canvas.getBoundingClientRect();
  const x = event.clientX - rect.left;
  const y = event.clientY - rect.top;
  const tile = pickTileAt(x, y);
  if (!tile) {
    setHint("当前画面还没有可用的地面坐标。");
    return;
  }
  try {
    await postAction("/api/action/move-to", { x: tile.x, y: tile.y }, `已向 (${tile.x}, ${tile.y}) 发起移动。`, { refresh: false });
  } catch (error) {
    setHint(`移动失败：${error.message}`);
  }
});

window.addEventListener("keydown", async (event) => {
  if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement) {
    return;
  }
  const keyMap = {
    ArrowUp: [0, -1],
    ArrowDown: [0, 1],
    ArrowLeft: [-1, 0],
    ArrowRight: [1, 0],
  };
  const move = keyMap[event.key];
  if (!move) {
    const lower = event.key.toLowerCase();
    try {
      if (lower === "a") {
        event.preventDefault();
        await triggerBasicAttack();
        return;
      }
      if (lower === "q") {
        event.preventDefault();
        await triggerSkillSlot(1);
        return;
      }
      if (lower === "w") {
        event.preventDefault();
        await triggerSkillSlot(2);
        return;
      }
      if (lower === "e") {
        event.preventDefault();
        await triggerSkillSlot(3);
        return;
      }
      if (lower === "r") {
        event.preventDefault();
        await triggerSkillSlot(4);
        return;
      }
    } catch (error) {
      setHint(`输入触发失败：${error.message}`);
    }
    return;
  }
  event.preventDefault();
  await movePlayer(move[0], move[1]);
});

async function boot() {
  const restoredSessionId = restoreStoredSessionId();
  if (restoredSessionId) {
    stateStore.sessionId = restoredSessionId;
    try {
      await reconnectSession();
    } catch (error) {
      clearStoredSessionId();
      stateStore.sessionId = "";
      await connectSession();
    }
  } else {
    await connectSession();
  }
  stateStore.refreshTimer = window.setInterval(() => {
    if (stateStore.sessionId) {
      queueRefresh(0);
    }
  }, 5000);
}

async function connectSession() {
  const response = await fetch("/api/session/connect", { method: "POST" });
  const payload = await parseJSON(response);
  stateStore.sessionId = payload.session.sessionId;
  storeSessionId(payload.session.sessionId);
  applyState(payload.state);
  openStream();
  setConnectionState("已连接");
}

async function reconnectSession() {
  ensureSession();
  const response = await fetch("/api/session/reconnect", {
    method: "POST",
    headers: sessionHeaders(),
  });
  const payload = await parseJSON(response);
  applyState(payload.state);
  storeSessionId(payload.session.sessionId);
  openStream();
  setConnectionState("已重连");
}

async function disconnectSession() {
  ensureSession();
  await fetch("/api/session/disconnect", {
    method: "POST",
    headers: sessionHeaders(),
  });
  closeStream();
  stateStore.sessionId = "";
  stateStore.state = null;
  stateStore.selectedTargetId = "";
  clearStoredSessionId();
  setConnectionState("已断开，可点击重连");
  setHint("连接已断开，点击重连可恢复同一玩家状态。");
}

async function movePlayer(dx, dy) {
  if (!stateStore.sessionId) {
    return;
  }
  await postAction("/api/action/move", { dx, dy }, `角色移动到增量 (${dx}, ${dy})。`, { refresh: false });
}

async function postAction(path, body, successMessage, options = {}) {
  ensureSession();
  const response = await fetch(path, {
    method: "POST",
    headers: {
      ...sessionHeaders(),
      "Content-Type": "application/json",
    },
    body: JSON.stringify(body),
  });
  if (!response.ok) {
    const error = await parseJSON(response);
    throw new Error(error.error || `HTTP ${response.status}`);
  }
  if (successMessage) {
    setHint(successMessage);
  }
  if (options.refresh !== false) {
    queueRefresh(options.delayMs ?? 120);
  }
}

async function refreshState() {
  ensureSession();
  const response = await fetch("/api/state", {
    headers: sessionHeaders(),
  });
  const payload = await parseJSON(response);
  applyState(payload);
}

function openStream() {
  closeStream();
  stateStore.stream = new EventSource(`/api/session/events?sessionId=${encodeURIComponent(stateStore.sessionId)}`);
  stateStore.stream.onmessage = (event) => {
    try {
      const data = JSON.parse(event.data);
      applyIncomingEvent(data);
    } catch (error) {
      appendEventLine(`事件解析失败: ${error.message}`);
    }
  };
  stateStore.stream.onerror = () => {
    setConnectionState("事件流已断开");
  };
}

function closeStream() {
  if (stateStore.stream) {
    stateStore.stream.close();
    stateStore.stream = null;
  }
}

function applyState(nextState) {
  stateStore.state = nextState;
  ensureSelectedTarget();
  renderMeta();
  renderScene();
  renderInventory();
  renderMailbox();
  renderEconomy();
  renderSkills();
  renderInstancePanel();
  renderTargetCard();
  renderActorList();
  renderDiagnostics();
  renderEventHistory();
}

function renderMeta() {
  const state = stateStore.state;
  document.getElementById("session-id").textContent = state?.session?.sessionId || "未连接";
  document.getElementById("player-id").textContent = state?.player?.playerId || "-";
  document.getElementById("scene-id").textContent = state?.player?.sceneId || "-";
  const self = currentPlayerActor();
  document.getElementById("player-hp").textContent = self ? `HP ${self.health}/${self.maxHP}${self.alive ? "" : " / 已死亡"}` : "-";
  refreshActionAvailability();
}

function renderScene() {
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  const state = stateStore.state;
  const actors = state?.scene?.actors || [];
  stateStore.actorScreenPositions = [];
  stateStore.sceneBounds = null;

  const gradient = ctx.createLinearGradient(0, 0, 0, canvas.height);
  gradient.addColorStop(0, "#26443c");
  gradient.addColorStop(1, "#172922");
  ctx.fillStyle = gradient;
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  drawGrid();
  if (!actors.length) {
    ctx.fillStyle = "#f2e7d0";
    ctx.font = '20px "Avenir Next"';
    ctx.fillText("等待场景数据...", 24, 42);
    return;
  }

  const bounds = computeBounds(actors);
  stateStore.sceneBounds = bounds;
  for (const actor of actors) {
    const pos = projectActor(actor, bounds);
    const isPlayer = actor.kind === "player";
    const isSelf = actor.actorId === state.player.playerId;
    const isSelected = actor.actorId === stateStore.selectedTargetId;
    stateStore.actorScreenPositions.push({
      actorId: actor.actorId,
      kind: actor.kind,
      x: pos.x,
      y: pos.y,
      radius: isSelf ? 18 : 15,
    });
    if (isSelected) {
      ctx.beginPath();
      ctx.strokeStyle = "#ffd173";
      ctx.lineWidth = 4;
      ctx.arc(pos.x, pos.y, isSelf ? 24 : 21, 0, Math.PI * 2);
      ctx.stroke();
    }
    ctx.beginPath();
    ctx.fillStyle = isSelf ? "#ffd173" : isPlayer ? "#8cd3be" : "#ef8a62";
    ctx.arc(pos.x, pos.y, isSelf ? 18 : 15, 0, Math.PI * 2);
    ctx.fill();

    ctx.fillStyle = "#10211d";
    ctx.font = '12px "Avenir Next"';
    ctx.textAlign = "center";
    ctx.fillText(actor.actorId, pos.x, pos.y - 22);
    ctx.fillText(`HP ${actor.health}/${actor.maxHP}`, pos.x, pos.y + 32);
  }
}

function drawGrid() {
  ctx.strokeStyle = "rgba(255,255,255,0.08)";
  ctx.lineWidth = 1;
  for (let x = 0; x <= canvas.width; x += 48) {
    ctx.beginPath();
    ctx.moveTo(x, 0);
    ctx.lineTo(x, canvas.height);
    ctx.stroke();
  }
  for (let y = 0; y <= canvas.height; y += 48) {
    ctx.beginPath();
    ctx.moveTo(0, y);
    ctx.lineTo(canvas.width, y);
    ctx.stroke();
  }
}

function computeBounds(actors) {
  const xs = actors.map((actor) => actor.x);
  const ys = actors.map((actor) => actor.y);
  const minX = Math.min(...xs) - 2;
  const maxX = Math.max(...xs) + 2;
  const minY = Math.min(...ys) - 2;
  const maxY = Math.max(...ys) + 2;
  return { minX, maxX, minY, maxY };
}

function projectActor(actor, bounds) {
  const width = Math.max(1, bounds.maxX - bounds.minX);
  const height = Math.max(1, bounds.maxY - bounds.minY);
  const x = ((actor.x - bounds.minX) / width) * (canvas.width - 80) + 40;
  const y = ((actor.y - bounds.minY) / height) * (canvas.height - 80) + 40;
  return { x, y };
}

function renderInventory() {
  const items = stateStore.state?.inventory || [];
  inventoryList.innerHTML = "";
  if (!items.length) {
    inventoryList.innerHTML = "<li>背包为空</li>";
    return;
  }
  for (const item of items) {
    const li = document.createElement("li");
    li.textContent = `${item.itemId} x${item.quantity}`;
    inventoryList.appendChild(li);
  }
}

function renderMailbox() {
  const mails = stateStore.state?.mailbox || [];
  mailList.innerHTML = "";
  if (!mails.length) {
    mailList.innerHTML = "<li>暂无邮件</li>";
    return;
  }
  for (const mail of mails.slice(0, 4)) {
    const li = document.createElement("li");
    const meta = document.createElement("div");
    meta.className = "mail-meta";

    const title = document.createElement("strong");
    title.textContent = mail.subject;
    meta.appendChild(title);

    const badge = document.createElement("span");
    badge.className = "pill";
    badge.textContent = mail.claimedAt && !mail.claimedAt.startsWith("0001-01-01") ? "已领取" : "待领取";
    meta.appendChild(badge);
    li.appendChild(meta);

    const body = document.createElement("div");
    const attachments = (mail.attachments || []).map((item) => `${item.itemId} x${item.quantity}`).join("，");
    body.textContent = attachments ? `${mail.body} 附件：${attachments}` : mail.body;
    li.appendChild(body);

    if (mail.attachments?.length && (!mail.claimedAt || mail.claimedAt.startsWith("0001-01-01"))) {
      const actions = document.createElement("div");
      actions.className = "mail-actions";
      const button = document.createElement("button");
      button.className = "mini-btn";
      button.textContent = "领取附件";
      button.addEventListener("click", async () => {
        try {
          await postAction("/api/action/claim-mail", { mailId: mail.id }, `已领取邮件 ${mail.subject} 的附件。`);
        } catch (error) {
          setHint(`领取失败：${error.message}`);
        }
      });
      actions.appendChild(button);
      li.appendChild(actions);
    }
    mailList.appendChild(li);
  }
}

function renderEconomy() {
  const economy = stateStore.state?.economy || {};
  economyList.innerHTML = "";
  const entries = Object.entries(economy);
  if (!entries.length) {
    economyList.innerHTML = "<li>暂无货币</li>";
    return;
  }
  for (const [currency, amount] of entries) {
    const li = document.createElement("li");
    li.textContent = `${currency}: ${amount}`;
    economyList.appendChild(li);
  }
}

function renderSkills() {
  const skills = stateStore.state?.skills?.hotbar || {};
  skillList.innerHTML = "";
  const entries = Object.entries(skills);
  if (!entries.length) {
    skillList.innerHTML = "<li>暂无技能</li>";
    return;
  }
  for (const [slot, skillID] of entries) {
    const li = document.createElement("li");
    li.textContent = `槽位 ${slot}: ${skillID}`;
    skillList.appendChild(li);
  }
}

function renderInstancePanel() {
  const instance = stateStore.state?.instance;
  if (!instance) {
    instancePanel.innerHTML = "<strong>当前玩法：野外热身</strong><span>先熟悉移动、选怪和火球术，再进入副本挑战。</span>";
    instanceResetButton.disabled = true;
    instanceLeaveButton.disabled = true;
    instanceLeaveButton.textContent = "离开副本";
    return;
  }

  const reward = (instance.rewardPreview || []).length ? `奖励预览：${instance.rewardPreview.join("，")}` : "奖励预览：等待结算";
  instancePanel.innerHTML = `<strong>${instance.objective}</strong><span>波次 ${instance.currentWave}/${instance.totalWaves} / 状态 ${describeInstanceStatus(instance.status)} / Boss ${instance.bossId || "未出现"}</span><span>${reward}</span>`;
  instanceResetButton.disabled = !instance.canReset;
  instanceLeaveButton.disabled = !instance.canLeave;
  instanceLeaveButton.textContent = instance.status === "active" ? "放弃副本" : "领取奖励并离开";
}

function renderDiagnostics() {
  const diag = stateStore.state?.diagnostics;
  diagnosticsBox.innerHTML = "";
  if (!diag) {
    diagnosticsBox.textContent = "暂无诊断数据";
    return;
  }
  const currentScene = findCurrentSceneDiag(diag, stateStore.state?.player?.sceneId);
  const blocks = [
    `在线玩家: ${diag.onlinePlayerCount}`,
    `连接数: ${diag.connectionCount}`,
    currentScene
      ? `当前场景: 指令积压 ${currentScene.pendingCommandCount} / 丢弃实时事件 ${currentScene.droppedRealtimeEventCount ?? 0}`
      : "当前场景: 未命中",
  ];
  for (const line of blocks) {
    const div = document.createElement("div");
    div.className = "diag-chip";
    div.textContent = line;
    diagnosticsBox.appendChild(div);
  }
}

function renderTargetCard() {
  const target = currentTarget();
  if (!target) {
    targetCard.innerHTML = "<strong>当前目标：未选中</strong><span>点击画布里的怪物，或在下方列表中指定攻击目标。</span>";
    return;
  }
  targetCard.innerHTML = `<strong>当前目标：${target.actorId}</strong><span>${target.kind === "monster" ? "怪物" : "玩家"}，HP ${target.health}/${target.maxHP}${target.alive ? "" : "，已死亡"}</span>`;
}

function renderActorList() {
  const actors = (stateStore.state?.scene?.actors || []).filter((actor) => actor.actorId !== stateStore.state?.player?.playerId);
  actorList.innerHTML = "";
  if (!actors.length) {
    actorList.innerHTML = "<li>当前场景没有其他单位</li>";
    return;
  }
  for (const actor of actors) {
    const li = document.createElement("li");
    const meta = document.createElement("div");
    meta.className = "actor-meta";

    const title = document.createElement("strong");
    title.textContent = actor.actorId;
    meta.appendChild(title);

    const badge = document.createElement("span");
    badge.className = `pill${actor.actorId === stateStore.selectedTargetId ? " selected" : ""}`;
    badge.textContent = actor.kind === "monster" ? "怪物" : "玩家";
    meta.appendChild(badge);
    li.appendChild(meta);

    const summary = document.createElement("div");
    summary.textContent = `坐标 (${actor.x}, ${actor.y}) / HP ${actor.health}/${actor.maxHP}${actor.alive ? "" : " / 已死亡"}`;
    li.appendChild(summary);

    if (actor.kind === "monster" && actor.alive) {
      const button = document.createElement("button");
      button.className = "mini-btn";
      button.textContent = actor.actorId === stateStore.selectedTargetId ? "已选为目标" : "设为目标";
      button.addEventListener("click", () => {
        stateStore.selectedTargetId = actor.actorId;
        renderTargetCard();
        renderActorList();
        setHint(`当前目标已切换为 ${actor.actorId}。`);
      });
      li.appendChild(button);
    }
    actorList.appendChild(li);
  }
}

function findCurrentSceneDiag(diag, sceneId) {
  for (const zone of diag.zones || []) {
    for (const scene of zone.scenes || []) {
      if (scene.sceneId === sceneId) {
        return scene;
      }
    }
  }
  return null;
}

function renderEventHistory() {
  const events = stateStore.state?.events || [];
  eventList.innerHTML = "";
  for (const event of events.slice(-12).reverse()) {
    appendEventLine(describeEventLine(event), true);
  }
}

function describeEventLine(event) {
  if (event.type === "mail_received") {
    return `收到邮件：${event.payload.subject}`;
  }
  if (event.type === "broadcast") {
    return describeBroadcastLine(event.route, event.payload || {});
  }
  if (event.type !== "state_sync") {
    const route = event.route ? ` / ${event.route}` : "";
    return `${event.type}${route}`;
  }

  const payload = event.payload || {};
  const sceneEvent = payload.event || {};
  switch (payload.eventType) {
    case "actor_moved":
      return `${sceneEvent.actorId} 移动到 (${sceneEvent.x}, ${sceneEvent.y})`;
    case "actor_entered":
      return `${sceneEvent.actorId} 进入场景`;
    case "actor_left":
      return `${sceneEvent.actorId} 离开场景`;
    case "actor_attacked": {
      const skillPart = sceneEvent.skillId ? ` 用 ${sceneEvent.skillId}` : "";
      return `${sceneEvent.attackerId}${skillPart} 命中 ${sceneEvent.targetId}，造成 ${sceneEvent.damage} 伤害，剩余 ${sceneEvent.remainingHealth}`;
    }
    case "actor_died":
      return `${sceneEvent.actorId} 已死亡`;
    case "actor_revived":
      return `${sceneEvent.actorId} 已复活`;
    default:
      return `${payload.eventType || event.type}`;
  }
}

function describeBroadcastLine(route, payload) {
  switch (route) {
    case "system.notice":
      return `世界广播：${payload.message || "收到一条系统公告"}`;
    case "instance.reset":
      return `副本已重置，重新回到第 ${payload.currentWave || 1}/${payload.totalWaves || 1} 波。`;
    case "instance.result": {
      const reward = formatRewardSummary(payload.reward);
      if (payload.status === "victory") {
        return reward ? `副本胜利，已结算 ${reward}。` : "副本胜利，奖励已发放。";
      }
      if (payload.status === "defeat") {
        return `副本失败${payload.reason ? `：${payload.reason}` : ""}。`;
      }
      return `副本结果：${describeInstanceStatus(payload.status || "-")}。`;
    }
    case "instance.closed": {
      const reason = payload.closeResult?.reason || payload.closeResult?.closeReason || "";
      const returnSceneId = payload.closeResult?.returnSceneId || "-";
      if (reason === "aborted") {
        return `副本已中止，已返回 ${returnSceneId}。`;
      }
      if (reason === "failed") {
        return `副本已按失败结果关闭，已返回 ${returnSceneId}。`;
      }
      if (reason === "completed") {
        return `副本已完成并关闭，已返回 ${returnSceneId}。`;
      }
      return `副本已关闭，返回场景 ${returnSceneId}。`;
    }
    default:
      return route ? `广播事件：${route}` : "收到一条广播";
  }
}

function formatRewardSummary(reward) {
  if (!reward) {
    return "";
  }
  const parts = [];
  for (const currency of reward.currencies || []) {
    if (!currency?.currencyId || !currency?.amount) {
      continue;
    }
    parts.push(`${currency.currencyId} x${currency.amount}`);
  }
  for (const item of reward.items || []) {
    if (!item?.itemId || !item?.quantity) {
      continue;
    }
    parts.push(`${item.itemId} x${item.quantity}`);
  }
  return parts.join("，");
}

function describeInstanceStatus(status) {
  switch (status) {
    case "active":
      return "进行中";
    case "victory":
      return "胜利";
    case "defeat":
      return "失败";
    case "closing":
      return "关闭中";
    case "closed":
      return "已关闭";
    default:
      return status || "-";
  }
}

function appendEventLine(line, prepend = false) {
  const li = document.createElement("li");
  li.textContent = line;
  if (prepend || eventList.childNodes.length === 0) {
    eventList.appendChild(li);
  } else {
    eventList.insertBefore(li, eventList.firstChild);
  }
  while (eventList.childNodes.length > 16) {
    eventList.removeChild(eventList.lastChild);
  }
}

function sessionHeaders() {
  return { [ "X-Demo-Session" ]: stateStore.sessionId };
}

function storeSessionId(sessionId) {
  if (!sessionId) {
    return;
  }
  storeWindowNameSessionId(sessionId);
  try {
    window.sessionStorage.setItem(sessionStorageKey, sessionId);
  } catch (_) {}
}

function restoreStoredSessionId() {
  const windowNameSessionId = restoreWindowNameSessionId();
  if (windowNameSessionId) {
    return windowNameSessionId;
  }
  try {
    return window.sessionStorage.getItem(sessionStorageKey) || "";
  } catch (_) {
    return "";
  }
}

function clearStoredSessionId() {
  clearWindowNameSessionId();
  try {
    window.sessionStorage.removeItem(sessionStorageKey);
  } catch (_) {}
}

// `window.name` 在同标签页刷新后仍然保留，但不会像 cookie 那样跨标签共享。
// 这里把它作为前端会话恢复的首选兜底，避免某些浏览器环境禁用 sessionStorage 后把新标签误恢复成旧角色。
function storeWindowNameSessionId(sessionId) {
  try {
    window.name = `${windowNamePrefix}${sessionId}`;
  } catch (_) {}
}

function restoreWindowNameSessionId() {
  try {
    if (window.name && window.name.startsWith(windowNamePrefix)) {
      return window.name.slice(windowNamePrefix.length);
    }
  } catch (_) {}
  return "";
}

function clearWindowNameSessionId() {
  try {
    if (window.name && window.name.startsWith(windowNamePrefix)) {
      window.name = "";
    }
  } catch (_) {}
}

function currentTarget() {
  const actors = stateStore.state?.scene?.actors || [];
  return actors.find((actor) => actor.actorId === stateStore.selectedTargetId) || null;
}

async function triggerBasicAttack() {
  const target = currentTarget();
  await postAction("/api/action/attack", { targetId: target?.actorId || "" }, target ? `已对 ${target.actorId} 发起普通攻击。` : "已发起普通攻击。", { refresh: false });
}

async function triggerSkillSlot(slot) {
  const skillID = stateStore.state?.skills?.hotbar?.[String(slot)] || "";
  if (!skillID) {
    setHint(`槽位 ${slot} 当前没有已装备技能。`);
    return;
  }
  const target = currentTarget();
  await postAction("/api/action/cast", { targetId: target?.actorId || "", skillId: skillID }, target ? `已对 ${target.actorId} 释放 ${skillID}。` : `已释放 ${skillID}。`, { refresh: false });
}

function currentPlayerActor() {
  const playerId = stateStore.state?.player?.playerId;
  if (!playerId) {
    return null;
  }
  const actors = stateStore.state?.scene?.actors || [];
  return actors.find((actor) => actor.actorId === playerId) || null;
}

function refreshActionAvailability() {
  const self = currentPlayerActor();
  const instance = stateStore.state?.instance || null;
  const inActiveInstance = instance?.status === "active";
  reviveButton.disabled = !self || self.alive || Boolean(instance);
  instanceResetButton.disabled = !instance?.canReset;
  instanceLeaveButton.disabled = !instance?.canLeave;
  if (inActiveInstance && self && !self.alive) {
    setHint("你已在副本中倒下，请点击“重置副本”重新开始本轮挑战。");
  }
}

function ensureSelectedTarget() {
  const actors = stateStore.state?.scene?.actors || [];
  const current = actors.find((actor) => actor.actorId === stateStore.selectedTargetId && actor.alive);
  if (current) {
    return;
  }
  const nextMonster = actors.find((actor) => actor.kind === "monster" && actor.alive);
  stateStore.selectedTargetId = nextMonster ? nextMonster.actorId : "";
}

function pickActorAt(x, y) {
  for (const actor of stateStore.actorScreenPositions) {
    const dx = actor.x - x;
    const dy = actor.y - y;
    if (dx * dx + dy * dy <= (actor.radius + 8) * (actor.radius + 8)) {
      return actor;
    }
  }
  return null;
}

function pickTileAt(x, y) {
  const bounds = stateStore.sceneBounds;
  if (!bounds) {
    return null;
  }
  const width = Math.max(1, bounds.maxX - bounds.minX);
  const height = Math.max(1, bounds.maxY - bounds.minY);
  const clampedX = Math.max(40, Math.min(canvas.width - 40, x));
  const clampedY = Math.max(40, Math.min(canvas.height - 40, y));
  return {
    x: Math.round(((clampedX - 40) / (canvas.width - 80)) * width + bounds.minX),
    y: Math.round(((clampedY - 40) / (canvas.height - 80)) * height + bounds.minY),
  };
}

function queueRefresh(delayMs) {
  if (stateStore.refreshInFlight) {
    stateStore.refreshRequestedWhileBusy = true;
    return;
  }
  if (stateStore.refreshQueued) {
    window.clearTimeout(stateStore.refreshQueued);
  }
  stateStore.refreshQueued = window.setTimeout(() => {
    stateStore.refreshQueued = null;
    stateStore.refreshInFlight = refreshState()
      .catch((error) => setConnectionState(`刷新失败: ${error.message}`))
      .finally(() => {
        stateStore.refreshInFlight = null;
        if (stateStore.refreshRequestedWhileBusy) {
          stateStore.refreshRequestedWhileBusy = false;
          queueRefresh(0);
        }
      });
  }, delayMs);
}

function applyIncomingEvent(event) {
  if (!stateStore.state) {
    return;
  }
  const events = stateStore.state.events || [];
  events.push(event);
  stateStore.state.events = events.slice(-20);

  if (event.type === "mail_received") {
    stateStore.state.mailbox = [event.payload, ...(stateStore.state.mailbox || [])];
    renderMailbox();
    setHint(`收到新邮件：${event.payload.subject}`);
    renderEventHistory();
    return;
  }
  if (event.type === "broadcast") {
    renderEventHistory();
    setHint(describeEventLine(event));
    if (event.route === "instance.reset" || event.route === "instance.result" || event.route === "instance.closed") {
      queueRefresh(0);
    }
    return;
  }
  if (event.type !== "state_sync") {
    renderEventHistory();
    return;
  }

  const payload = event.payload || {};
  if (payload.kind === "snapshot" && payload.snapshot) {
    stateStore.state.scene = payload.snapshot;
    applyState(stateStore.state);
    return;
  }
  if (payload.kind !== "event") {
    return;
  }
  applySceneEvent(payload.eventType, payload.event || {});
  renderMeta();
  renderScene();
  renderInstancePanel();
  renderTargetCard();
  renderActorList();
  renderEventHistory();
}

function applySceneEvent(eventType, event) {
  const actors = stateStore.state?.scene?.actors || [];
  switch (eventType) {
    case "actor_entered":
      if (!actors.find((actor) => actor.actorId === event.actorId)) {
        actors.push({
          actorId: event.actorId,
          kind: event.kind,
          x: event.x,
          y: event.y,
          health: event.maxHP || 100,
          maxHP: event.maxHP || 100,
          alive: true,
        });
      }
      break;
    case "actor_left":
      stateStore.state.scene.actors = actors.filter((actor) => actor.actorId !== event.actorId);
      break;
    case "actor_moved": {
      const actor = actors.find((entry) => entry.actorId === event.actorId);
      if (actor) {
        actor.x = event.x;
        actor.y = event.y;
      }
      break;
    }
    case "actor_attacked": {
      const target = actors.find((entry) => entry.actorId === event.targetId);
      if (target) {
        target.health = event.remainingHealth;
        target.alive = event.remainingHealth > 0;
      }
      setHint(describeEventLine({ type: "state_sync", payload: { eventType, event } }));
      break;
    }
    case "actor_died": {
      const actor = actors.find((entry) => entry.actorId === event.actorId);
      if (actor) {
        actor.alive = false;
        actor.health = 0;
      }
      queueRefresh(0);
      break;
    }
    case "actor_revived": {
      const actor = actors.find((entry) => entry.actorId === event.actorId);
      if (actor) {
        actor.alive = true;
        actor.health = actor.maxHP;
        actor.x = event.x;
        actor.y = event.y;
      }
      break;
    }
    default:
      break;
  }
}

function ensureSession() {
  if (!stateStore.sessionId) {
    throw new Error("当前没有可用会话");
  }
}

async function parseJSON(response) {
  const payload = await response.json();
  if (!response.ok) {
    throw new Error(payload.error || `HTTP ${response.status}`);
  }
  return payload;
}

function setConnectionState(text) {
  document.getElementById("connection-state").textContent = text;
}

function setHint(text) {
  hint.textContent = text;
}

boot().catch((error) => {
  setConnectionState(`初始化失败: ${error.message}`);
  setHint(`初始化失败：${error.message}`);
});
