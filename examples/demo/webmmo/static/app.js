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
  sceneProjection: null,
  moveTarget: null,
  realtimeRenderQueued: false,
  lastCombatHintAt: 0,
  lastCombatHintKey: "",
};
const sessionStorageKey = "webmmo_session_id";
const windowNamePrefix = "webmmo:";

const canvas = document.getElementById("scene-canvas");
const ctx = canvas.getContext("2d");
const eventList = document.getElementById("event-list");
const statsList = document.getElementById("stats-list");
const inventoryList = document.getElementById("inventory-list");
const mailList = document.getElementById("mail-list");
const economyList = document.getElementById("economy-list");
const skillList = document.getElementById("skill-list");
const buffList = document.getElementById("buff-list");
const questList = document.getElementById("quest-list");
const achievementList = document.getElementById("achievement-list");
const actorList = document.getElementById("actor-list");
const diagnosticsBox = document.getElementById("diagnostics");
const broadcastInput = document.getElementById("broadcast-input");
const targetCard = document.getElementById("target-card");
const combatPanel = document.getElementById("combat-panel");
const instancePanel = document.getElementById("instance-panel");
const instanceResetButton = document.getElementById("instance-reset-btn");
const instanceLeaveButton = document.getElementById("instance-leave-btn");
const reviveButton = document.getElementById("revive-btn");
const hint = document.getElementById("hint");
const hotbarButtons = Array.from(document.querySelectorAll("[data-skill-slot]"));

document.querySelectorAll("[data-action]").forEach((button) => {
  button.addEventListener("click", async () => {
    const action = button.dataset.action;
    try {
      if (action === "connect") {
        await connectSession();
        return;
      }
      if (action === "reconnect") {
        await connectSession({ statusText: "已重连" });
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
      if (action === "claim-achievement") {
        await postAction("/api/action/claim-achievement", {}, "已领取一个已完成成就，并发放成就奖励。");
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
        await triggerBasicAttack();
        return;
      }
      if (action === "cast") {
        await triggerSkillSlot(1);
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

hotbarButtons.forEach((button) => {
  button.addEventListener("click", async () => {
    try {
      await triggerSkillSlot(Number(button.dataset.skillSlot));
    } catch (error) {
      setHint(`技能释放失败：${error.message}`);
    }
  });
});

canvas.addEventListener("click", (event) => {
  const point = canvasPointFromEvent(event);
  const x = point.x;
  const y = point.y;
  const picked = pickActorAt(x, y, "monster");
  if (!picked) {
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
  const point = canvasPointFromEvent(event);
  const x = point.x;
  const y = point.y;
  const tile = pickTileAt(x, y);
  if (!tile) {
    setHint("请在地图格子内右键，边缘留白区域不会映射成可移动目标。");
    return;
  }
  if (!ensureAlivePlayerAction("移动")) {
    return;
  }
  try {
    stateStore.moveTarget = tile;
    await postAction("/api/action/move-to", { x: tile.x, y: tile.y }, `已向 (${tile.x}, ${tile.y}) 发起移动。`, { refresh: false });
  } catch (error) {
    stateStore.moveTarget = null;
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
    await connectSession({ statusText: "已恢复连接" });
  } else {
    await connectSession();
  }
  stateStore.refreshTimer = window.setInterval(() => {
    if (stateStore.sessionId) {
      queueRefresh(0);
    }
  }, 5000);
}

async function connectSession(options = {}) {
  const headers = stateStore.sessionId ? sessionHeaders() : {};
  const response = await fetch("/api/session/connect", { method: "POST", headers });
  const payload = await parseJSON(response);
  stateStore.sessionId = payload.session.sessionId;
  storeSessionId(payload.session.sessionId);
  applyState(payload.state);
  openStream();
  setConnectionState(options.statusText || "已连接");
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
  stateStore.moveTarget = null;
  clearStoredSessionId();
  setConnectionState("已断开，可点击重连");
  setHint("连接已断开，点击重连可恢复同一玩家状态。");
}

async function movePlayer(dx, dy) {
  if (!stateStore.sessionId) {
    return;
  }
  if (!ensureAlivePlayerAction("移动")) {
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
  stateStore.stream.onopen = () => {
    setConnectionState("已连接");
  };
  stateStore.stream.onmessage = (event) => {
    try {
      const data = JSON.parse(event.data);
      applyIncomingEvent(data);
    } catch (error) {
      appendEventLine(`事件解析失败: ${error.message}`);
    }
  };
  stateStore.stream.onerror = () => {
    if (!stateStore.stream) {
      return;
    }
    if (stateStore.stream.readyState === EventSource.CLOSED) {
      setConnectionState("事件流已断开");
      return;
    }
    if (stateStore.stream.readyState === EventSource.CONNECTING) {
      setConnectionState("事件流重连中");
    }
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
  stateStore.realtimeRenderQueued = false;
  ensureSelectedTarget();
  syncMoveTarget();
  renderMeta();
  renderScene();
  renderStats();
  renderInventory();
  renderMailbox();
  renderEconomy();
  renderSkills();
  renderBuffs();
  renderQuests();
  renderAchievements();
  renderCombatPanel();
  renderHotbar();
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
  const map = state?.map || null;
  stateStore.actorScreenPositions = [];
  stateStore.sceneProjection = null;

  const gradient = ctx.createLinearGradient(0, 0, 0, canvas.height);
  gradient.addColorStop(0, "#26443c");
  gradient.addColorStop(1, "#172922");
  ctx.fillStyle = gradient;
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  const projection = buildSceneProjection(map);
  stateStore.sceneProjection = projection;
  drawGrid(map, projection);
  drawMoveTargetMarker(projection);
  if (!actors.length) {
    ctx.fillStyle = "#f2e7d0";
    ctx.font = '20px "Avenir Next"';
    ctx.fillText("等待场景数据...", 24, 42);
    return;
  }

  for (const actor of actors) {
    const pos = projectActor(actor, projection);
    const isPlayer = actor.kind === "player";
    const isSelf = actor.actorId === state.player.playerId;
    const isSelected = actor.actorId === stateStore.selectedTargetId;
    stateStore.actorScreenPositions.push({
      actorId: actor.actorId,
      kind: actor.kind,
      x: pos.x,
      y: pos.y,
      radius: isSelf ? 18 : 15,
      hitboxes: [],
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
    if (!actor.alive) {
      ctx.globalAlpha = 0.45;
    }
    ctx.arc(pos.x, pos.y, isSelf ? 18 : 15, 0, Math.PI * 2);
    ctx.fill();
    ctx.globalAlpha = 1;

    const nameBox = drawActorLabel(pos.x, pos.y - 28, actor.actorId, isSelf ? "#fff4cf" : "#ffffff");
    const hpText = actor.alive ? `HP ${actor.health}/${actor.maxHP}` : "已死亡";
    const hpBox = drawActorLabel(pos.x, pos.y + 34, hpText, actor.alive ? "#f8fbf9" : "#ffd6d0", 12);
    stateStore.actorScreenPositions[stateStore.actorScreenPositions.length - 1].hitboxes.push(nameBox, hpBox);
    if (!actor.alive) {
      drawDeadMarker(pos.x, pos.y, isSelf ? 20 : 17);
    }
  }
}

function drawActorLabel(x, y, text, color, fontSize = 14) {
  ctx.save();
  ctx.font = `700 ${fontSize}px "Avenir Next"`;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";
  const metrics = ctx.measureText(text);
  const width = Math.ceil(metrics.width) + 16;
  const height = fontSize + 10;
  const left = Math.round(x - width / 2);
  const top = Math.round(y - height / 2);

  ctx.fillStyle = "rgba(8, 16, 15, 0.82)";
  ctx.fillRect(left, top, width, height);
  ctx.strokeStyle = "rgba(255, 244, 217, 0.22)";
  ctx.lineWidth = 1;
  ctx.strokeRect(left, top, width, height);

  ctx.fillStyle = color;
  ctx.fillText(text, x, y + 0.5);
  ctx.restore();
  return { left, top, width, height };
}

function drawDeadMarker(x, y, radius) {
  ctx.save();
  ctx.strokeStyle = "rgba(255, 214, 208, 0.9)";
  ctx.lineWidth = 3;
  ctx.beginPath();
  ctx.moveTo(x - radius, y - radius);
  ctx.lineTo(x + radius, y + radius);
  ctx.moveTo(x + radius, y - radius);
  ctx.lineTo(x - radius, y + radius);
  ctx.stroke();
  ctx.restore();
}

function buildSceneProjection(map) {
  if (!map?.width || !map?.height) {
    return null;
  }
  const paddingX = 48;
  const paddingY = 36;
  const usableWidth = canvas.width - paddingX * 2;
  const usableHeight = canvas.height - paddingY * 2;
  const cellSize = Math.floor(Math.min(usableWidth / map.width, usableHeight / map.height));
  const gridWidth = cellSize * map.width;
  const gridHeight = cellSize * map.height;
  return {
    originX: Math.floor((canvas.width - gridWidth) / 2),
    originY: Math.floor((canvas.height - gridHeight) / 2),
    cellSize,
    width: map.width,
    height: map.height,
  };
}

function drawGrid(map, projection) {
  if (!map || !projection) {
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
    return;
  }

  ctx.fillStyle = "rgba(17, 31, 28, 0.55)";
  ctx.fillRect(projection.originX, projection.originY, projection.width * projection.cellSize, projection.height * projection.cellSize);

  for (const cell of map.blocked || []) {
    const tile = projectTile(cell, projection);
    ctx.fillStyle = "rgba(239, 138, 98, 0.42)";
    ctx.fillRect(tile.left + 1, tile.top + 1, projection.cellSize - 2, projection.cellSize - 2);
    ctx.strokeStyle = "rgba(255, 219, 185, 0.35)";
    ctx.lineWidth = 1;
    ctx.strokeRect(tile.left + 2, tile.top + 2, projection.cellSize - 4, projection.cellSize - 4);
  }

  ctx.strokeStyle = "rgba(255,255,255,0.12)";
  ctx.lineWidth = 1;
  for (let x = 0; x <= projection.width; x += 1) {
    const px = projection.originX + x * projection.cellSize;
    ctx.beginPath();
    ctx.moveTo(px, projection.originY);
    ctx.lineTo(px, projection.originY + projection.height * projection.cellSize);
    ctx.stroke();
  }
  for (let y = 0; y <= projection.height; y += 1) {
    const py = projection.originY + y * projection.cellSize;
    ctx.beginPath();
    ctx.moveTo(projection.originX, py);
    ctx.lineTo(projection.originX + projection.width * projection.cellSize, py);
    ctx.stroke();
  }
}

function drawMoveTargetMarker(projection) {
  if (!projection || !stateStore.moveTarget) {
    return;
  }
  const tile = projectTile(stateStore.moveTarget, projection);
  ctx.save();
  ctx.strokeStyle = "#8ce0ff";
  ctx.lineWidth = 3;
  ctx.strokeRect(tile.left + 4, tile.top + 4, projection.cellSize - 8, projection.cellSize - 8);
  ctx.restore();
}

function projectTile(coord, projection) {
  return {
    left: projection.originX + coord.x * projection.cellSize,
    top: projection.originY + coord.y * projection.cellSize,
  };
}

function projectActor(actor, projection) {
  if (!projection) {
    return { x: 40, y: 40 };
  }
  return {
    x: projection.originX + actor.x * projection.cellSize + projection.cellSize / 2,
    y: projection.originY + actor.y * projection.cellSize + projection.cellSize / 2,
  };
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

function renderStats() {
  const stats = stateStore.state?.stats || {};
  statsList.innerHTML = "";
  const entries = Object.entries(stats).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) {
    statsList.innerHTML = "<li>暂无属性数据</li>";
    return;
  }
  for (const [statID, value] of entries) {
    const li = document.createElement("li");
    li.textContent = `${statID}: ${value.current}/${value.base}`;
    statsList.appendChild(li);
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
  const entries = Object.entries(skills).sort((a, b) => Number(a[0]) - Number(b[0]));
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

function renderBuffs() {
  const buffs = stateStore.state?.buffs || {};
  buffList.innerHTML = "";
  const entries = Object.entries(buffs).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) {
    buffList.innerHTML = "<li>暂无 Buff</li>";
    return;
  }
  for (const [, buff] of entries) {
    const li = document.createElement("li");
    const parts = [`${buff.buffId} x${buff.stacks || 1}`];
    if (buff.periodicHeal) {
      parts.push(`持续回血 ${buff.periodicHeal}`);
    }
    if (buff.modifiers && Object.keys(buff.modifiers).length) {
      parts.push(`修正 ${Object.entries(buff.modifiers).map(([key, value]) => `${key}+${value}`).join("，")}`);
    }
    if (buff.expiresAt && !buff.expiresAt.startsWith("0001-01-01")) {
      parts.push(`到期 ${formatRelativeTime(buff.expiresAt)}`);
    }
    li.textContent = parts.join(" / ");
    buffList.appendChild(li);
  }
}

function renderQuests() {
  const quests = stateStore.state?.quests || {};
  questList.innerHTML = "";
  const entries = Object.entries(quests).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) {
    questList.innerHTML = "<li>暂无任务</li>";
    return;
  }
  for (const [, quest] of entries) {
    const li = document.createElement("li");
    li.textContent = `${quest.questId}: ${describeQuestStatus(quest.status)} ${quest.progress}/${quest.target}`;
    questList.appendChild(li);
  }
}

function renderAchievements() {
  const achievements = stateStore.state?.achievements || {};
  achievementList.innerHTML = "";
  const entries = Object.entries(achievements).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) {
    achievementList.innerHTML = "<li>暂无成就</li>";
    return;
  }
  for (const [, achievement] of entries) {
    const li = document.createElement("li");
    const title = document.createElement("div");
    title.className = "mail-meta";

    const strong = document.createElement("strong");
    strong.textContent = achievement.achievementId;
    title.appendChild(strong);

    const badge = document.createElement("span");
    badge.className = "pill";
    badge.textContent = achievement.claimedAt && !achievement.claimedAt.startsWith("0001-01-01")
      ? "已领取"
      : achievement.completedAt && !achievement.completedAt.startsWith("0001-01-01")
        ? "可领取"
        : "进行中";
    title.appendChild(badge);
    li.appendChild(title);

    const body = document.createElement("div");
    body.textContent = `进度 ${achievement.progress}/${achievement.target}`;
    li.appendChild(body);

    if (achievement.completedAt && achievement.completedAt !== "0001-01-01T00:00:00Z" && (!achievement.claimedAt || achievement.claimedAt.startsWith("0001-01-01"))) {
      const actions = document.createElement("div");
      actions.className = "achievement-actions";
      const button = document.createElement("button");
      button.className = "mini-btn";
      button.textContent = "领取奖励";
      button.addEventListener("click", async () => {
        try {
          await postAction("/api/action/claim-achievement", { achievementId: achievement.achievementId }, `已领取成就 ${achievement.achievementId} 的奖励。`);
        } catch (error) {
          setHint(`成就领取失败：${error.message}`);
        }
      });
      actions.appendChild(button);
      li.appendChild(actions);
    }
    achievementList.appendChild(li);
  }
}

function renderCombatPanel() {
  const combat = stateStore.state?.combat || {};
  const stage = combat.stage || "idle";
  const lines = [];
  if (combat.casting?.skillId) {
    lines.push(`正在释放 ${combat.casting.skillId}`);
  }
  const activeControls = combat.controls || [];
  if (activeControls.length) {
    lines.push(`控制效果：${activeControls.map((entry) => entry.control).join("，")}`);
  }
  const cooldowns = describeCooldowns(combat.skillCooldownReadyAt || {});
  if (cooldowns) {
    lines.push(`冷却中：${cooldowns}`);
  }
  if (!lines.length) {
    lines.push("当前没有读条、控制或冷却提示。");
  }
  combatPanel.innerHTML = `<strong>战斗阶段：${describeCombatStage(stage)}</strong><span>${lines.join(" / ")}</span>`;
}

function renderHotbar() {
  const hotbar = stateStore.state?.skills?.hotbar || {};
  const combat = stateStore.state?.combat || {};
  const self = currentPlayerActor();
  const keyLabels = { 1: "Q", 2: "W", 3: "E", 4: "R" };

  for (const button of hotbarButtons) {
    const slot = Number(button.dataset.skillSlot);
    const skillID = hotbar[String(slot)] || hotbar[slot] || "";
    const readyAt = combat.skillCooldownReadyAt?.[skillID];
    const cooldownText = readyAt ? formatRelativeTime(readyAt) : "就绪";
    button.disabled = !skillID || !self || !self.alive;
    button.innerHTML = skillID
      ? `${keyLabels[slot]}<br>${skillID}<small>${cooldownText}</small>`
      : `${keyLabels[slot]}<br>空槽<small>未装配</small>`;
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

function describeQuestStatus(status) {
  switch (status) {
    case "accepted":
      return "进行中";
    case "completed":
      return "已完成";
    default:
      return status || "-";
  }
}

function describeCombatStage(stage) {
  switch (stage) {
    case "casting":
      return "读条中";
    case "channeling":
      return "引导中";
    case "controlled":
      return "受控";
    case "dead":
      return "死亡";
    case "idle":
      return "空闲";
    default:
      return stage || "空闲";
  }
}

function describeCooldowns(cooldowns) {
  const now = Date.now();
  const parts = [];
  for (const [skillID, readyAt] of Object.entries(cooldowns)) {
    const readyMs = new Date(readyAt).getTime() - now;
    if (Number.isNaN(readyMs) || readyMs <= 0) {
      continue;
    }
    parts.push(`${skillID} ${Math.max(0.1, readyMs / 1000).toFixed(1)}s`);
  }
  return parts.join("，");
}

function formatRelativeTime(isoString) {
  const remain = Math.ceil((new Date(isoString).getTime() - Date.now()) / 1000);
  if (!Number.isFinite(remain)) {
    return "-";
  }
  if (remain <= 0) {
    return "即将结束";
  }
  return `${remain}s`;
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
  if (!ensureAlivePlayerAction("攻击")) {
    return;
  }
  const target = currentTarget();
  await postAction("/api/action/attack", { targetId: target?.actorId || "" }, target ? `已对 ${target.actorId} 发起普通攻击。` : "已发起普通攻击。", { refresh: false });
  queueRefresh(0);
}

async function triggerSkillSlot(slot) {
  if (!ensureAlivePlayerAction("施法")) {
    return;
  }
  const skillID = stateStore.state?.skills?.hotbar?.[String(slot)] || "";
  if (!skillID) {
    setHint(`槽位 ${slot} 当前没有已装备技能。`);
    return;
  }
  const target = currentTarget();
  await postAction("/api/action/cast", { targetId: target?.actorId || "", skillId: skillID }, target ? `已对 ${target.actorId} 释放 ${skillID}。` : `已释放 ${skillID}。`, { refresh: false });
  queueRefresh(0);
  queueRefresh(650);
}

function currentPlayerActor() {
  const playerId = stateStore.state?.player?.playerId;
  if (!playerId) {
    return null;
  }
  const actors = stateStore.state?.scene?.actors || [];
  return actors.find((actor) => actor.actorId === playerId) || null;
}

function ensureAlivePlayerAction(actionName) {
  const self = currentPlayerActor();
  if (self && self.alive) {
    return true;
  }
  stateStore.moveTarget = null;
  const instance = stateStore.state?.instance;
  if (instance?.status === "active") {
    setHint(`角色已倒下，当前不能${actionName}。请先重置副本。`);
    return false;
  }
  setHint(`角色已死亡，当前不能${actionName}。请先原地复活。`);
  return false;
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

function syncMoveTarget() {
  const map = stateStore.state?.map;
  const self = currentPlayerActor();
  if (!map || !self || !stateStore.moveTarget) {
    return;
  }
  if (
    stateStore.moveTarget.x < 0 ||
    stateStore.moveTarget.y < 0 ||
    stateStore.moveTarget.x >= map.width ||
    stateStore.moveTarget.y >= map.height
  ) {
    stateStore.moveTarget = null;
    return;
  }
  if (self.x === stateStore.moveTarget.x && self.y === stateStore.moveTarget.y) {
    stateStore.moveTarget = null;
  }
}

function pickActorAt(x, y, kindFilter = "") {
  for (const actor of stateStore.actorScreenPositions) {
    if (kindFilter && actor.kind !== kindFilter) {
      continue;
    }
    const dx = actor.x - x;
    const dy = actor.y - y;
    if (dx * dx + dy * dy <= (actor.radius + 8) * (actor.radius + 8)) {
      return actor;
    }
    for (const box of actor.hitboxes || []) {
      if (x >= box.left && x <= box.left + box.width && y >= box.top && y <= box.top + box.height) {
        return actor;
      }
    }
  }
  return null;
}

// 画布绘制使用的是内部像素坐标，点击事件拿到的是 CSS 坐标。
// 这里统一做一次换算，避免响应式缩放后“看起来点中了，实际命中判定偏掉”。
function canvasPointFromEvent(event) {
  const rect = canvas.getBoundingClientRect();
  const scaleX = canvas.width / rect.width;
  const scaleY = canvas.height / rect.height;
  return {
    x: (event.clientX - rect.left) * scaleX,
    y: (event.clientY - rect.top) * scaleY,
  };
}

function pickTileAt(x, y) {
  const projection = stateStore.sceneProjection;
  if (!projection) {
    return null;
  }
  const localX = x - projection.originX;
  const localY = y - projection.originY;
  if (
    localX < 0 ||
    localY < 0 ||
    localX >= projection.width * projection.cellSize ||
    localY >= projection.height * projection.cellSize
  ) {
    return null;
  }
  return {
    x: Math.max(0, Math.min(projection.width - 1, Math.floor(localX / projection.cellSize))),
    y: Math.max(0, Math.min(projection.height - 1, Math.floor(localY / projection.cellSize))),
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
  scheduleRealtimeRender();
}

// 高频状态同步会在一小段时间内连续推多条移动/攻击事件。
// 这里把前端重绘收敛到浏览器下一帧，避免同一帧内多次 clear + redraw 造成可见闪烁。
function scheduleRealtimeRender() {
  if (stateStore.realtimeRenderQueued) {
    return;
  }
  stateStore.realtimeRenderQueued = true;
  window.requestAnimationFrame(() => {
    stateStore.realtimeRenderQueued = false;
    if (!stateStore.state) {
      return;
    }
    syncMoveTarget();
    renderMeta();
    renderScene();
    renderInstancePanel();
    renderTargetCard();
    renderActorList();
    renderEventHistory();
  });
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
      maybeSetCombatHint(event);
      break;
    }
    case "actor_died": {
      const actor = actors.find((entry) => entry.actorId === event.actorId);
      if (actor) {
        actor.alive = false;
        actor.health = 0;
      }
      if (event.actorId === stateStore.state?.player?.playerId) {
        stateStore.moveTarget = null;
        setHint("你已倒下，当前已进入稳定死亡态。野外请原地复活，副本内请重置副本。");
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

function maybeSetCombatHint(event) {
  const selfId = stateStore.state?.player?.playerId || "";
  const isSelfTarget = event.targetId === selfId;
  const now = Date.now();
  const key = `${event.attackerId}:${event.targetId}:${event.remainingHealth}`;
  if (isSelfTarget && event.remainingHealth <= 0) {
    setHint(`${event.attackerId} 命中 ${event.targetId}，造成 ${event.damage} 伤害，生命归零。`);
    stateStore.lastCombatHintAt = now;
    stateStore.lastCombatHintKey = key;
    return;
  }
  if (!isSelfTarget) {
    return;
  }
  if (stateStore.lastCombatHintKey === key) {
    return;
  }
  if (now - stateStore.lastCombatHintAt < 700) {
    return;
  }
  setHint(`${event.attackerId} 命中 ${event.targetId}，造成 ${event.damage} 伤害，剩余 ${event.remainingHealth}。`);
  stateStore.lastCombatHintAt = now;
  stateStore.lastCombatHintKey = key;
}

boot().catch((error) => {
  setConnectionState(`初始化失败: ${error.message}`);
  setHint(`初始化失败：${error.message}`);
});
