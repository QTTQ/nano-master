const API = window.location.origin;
let token = localStorage.getItem('game_token');
let playerId = localStorage.getItem('game_playerId');
let player = null;
let monsters = {};
let drops = {};
let skills = [];
let items = {};
let mapWidth = 35, mapHeight = 20;
let mapTiles = null;
let camera = { x: 0, y: 0 };
let targetMonster = null;
let autoAttack = false;
let keys = {};
let damageNumbers = [];
let moveTimer = 0;
let moveTarget = null; // {x, y} 鼠标点击移动目标
let autoAttackInterval = null;
let cooldowns = {};
let eventSource = null;

const canvas = document.getElementById('game-canvas');
const ctx = canvas.getContext('2d');
const minimapCanvas = document.getElementById('minimap-canvas');
const minimapCtx = minimapCanvas.getContext('2d');
const TILE_SIZE = 32;
const TILE_COLORS = {
  0: '#3a7d44',
  1: '#2b6cb0',
  2: '#2d5a27',
  3: '#666666',
  4: '#555555',
};

// 初始化
async function init() {
  if (!token) {
    const res = await fetch(`${API}/api/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}'
    });
    const data = await res.json();
    token = data.token;
    playerId = data.playerId;
    player = data.player;
    localStorage.setItem('game_token', token);
    localStorage.setItem('game_playerId', playerId);
  }

  // 加载地图
  const mapRes = await fetch(`${API}/api/map`);
  const mapData = await mapRes.json();
  mapWidth = mapData.width;
  mapHeight = mapData.height;
  mapTiles = mapData.tiles;

  // 加载物品/技能
  const itemsRes = await fetch(`${API}/api/items`);
  const itemsData = await itemsRes.json();
  items = {};
  itemsData.items.forEach(i => items[i.id] = i);
  skills = itemsData.skills;

  // 加载状态
  await loadState();

  // 连接 SSE
  connectSSE();

  // 设置UI
  setupUI();
  setupInput();

  // 渲染循环
  resizeCanvas();
  window.addEventListener('resize', resizeCanvas);
  requestAnimationFrame(gameLoop);
}

async function loadState() {
  const res = await fetch(`${API}/api/state`, { headers: { 'Authorization': token } });
  if (res.status === 401) {
    // token 过期（服务器重启等），重新登录
    localStorage.removeItem('game_token');
    localStorage.removeItem('game_playerId');
    token = null;
    return await init();
  }
  const data = await res.json();
  player = data.player;
  data.monsters.forEach(m => monsters[m.id] = m);
  data.drops.forEach(d => drops[d.id] = d);
  updateUI();
}

function connectSSE() {
  if (eventSource) eventSource.close();
  eventSource = new EventSource(`${API}/api/events?token=${token}`);
  eventSource.addEventListener('message', e => {
    try { handleEvent(JSON.parse(e.data)); } catch(e) {}
  });
  const eventTypes = ['entity_move', 'entity_damage', 'entity_death', 'monster_move',
    'monster_spawn', 'drop_appear', 'drop_pickup', 'exp_gain', 'level_up',
    'gold_gain', 'notification', 'equip_change', 'player_death', 'player_enter',
    'mp_update'];
  eventTypes.forEach(type => {
    eventSource.addEventListener(type, e => handleEvent(JSON.parse(e.data)));
  });
  eventSource.addEventListener('error', () => {
    eventSource.close();
    // token 过期导致 SSE 断开，清除后重连
    if (localStorage.getItem('game_token')) {
      localStorage.removeItem('game_token');
      localStorage.removeItem('game_playerId');
      token = null;
      init();
    }
  });
}

function handleEvent(ev) {
  switch(ev.type) {
    case 'entity_move':
      if (ev.data.id === playerId) {
        // 本地玩家位置由乐观更新驱动，忽略 SSE 回传防止橡皮筋
      } else if (monsters[ev.data.id]) {
        monsters[ev.data.id].x = ev.data.x;
        monsters[ev.data.id].y = ev.data.y;
      }
      break;
    case 'entity_damage': {
      spawnDamageNumber(ev.data.targetId, ev.data.damage, ev.data.skillColor);
      if (ev.data.targetId === playerId) {
        player.hp = ev.data.hp;
        updateUI();
      }
      if (monsters[ev.data.targetId]) {
        monsters[ev.data.targetId].hp = ev.data.hp;
      }
      break;
    }
    case 'entity_death':
      if (monsters[ev.data.id]) {
        monsters[ev.data.id].alive = false;
      }
      // 如果当前选中的怪物死亡，自动选择最近的下一个活着的怪物
      if (targetMonster && targetMonster.id === ev.data.id) {
        targetMonster = null;
        autoSelectNextTarget();
      }
      if (ev.data.expGain) {
        addNotification(`+${ev.data.expGain} 经验`);
      }
      break;
    case 'monster_move':
      if (monsters[ev.data.id]) {
        monsters[ev.data.id].x = ev.data.x;
        monsters[ev.data.id].y = ev.data.y;
      }
      break;
    case 'monster_spawn':
      monsters[ev.data.id] = ev.data;
      // 如果当前选中的怪物已重生，更新引用
      if (targetMonster && targetMonster.id === ev.data.id && !targetMonster.alive) {
        targetMonster = ev.data;
        document.getElementById('monster-info').textContent =
          `${monsterDefName(ev.data.kind)} HP: ${ev.data.hp}/${ev.data.maxHP}`;
      }
      // 如果自动攻击开启但无目标，选中这个重生怪物
      if (autoAttack && !targetMonster && player) {
        targetMonster = ev.data;
        document.getElementById('monster-info').textContent =
          `${monsterDefName(ev.data.kind)} HP: ${ev.data.hp}/${ev.data.maxHP}`;
      }
      break;
    case 'drop_appear':
      drops[ev.data.id] = ev.data;
      break;
    case 'drop_pickup':
      delete drops[ev.data.id];
      break;
    case 'exp_gain':
      player.exp = ev.data.total;
      player.expNext = ev.data.expNext;
      updateUI();
      break;
    case 'level_up':
      player.level = ev.data.level;
      player.maxHP = ev.data.maxHP;
      player.hp = ev.data.maxHP;
      player.maxMP = ev.data.maxMP;
      player.mp = ev.data.maxMP;
      player.attack = ev.data.attack;
      player.defense = ev.data.defense;
      updateUI();
      addNotification(`升级！Lv.${ev.data.level}`);
      break;
    case 'gold_gain':
      player.gold = ev.data.total;
      updateUI();
      break;
    case 'notification':
      addNotification(ev.data.text);
      break;
    case 'equip_change':
      player[ev.data.slot] = ev.data.itemId;
      updateUI();
      break;
    case 'player_death':
      player.x = ev.data.x;
      player.y = ev.data.y;
      player.hp = ev.data.hp;
      updateUI();
      break;
    case 'player_enter':
      break;
    case 'mp_update':
      if (ev.data.playerId === playerId) {
        player.mp = ev.data.mp;
        player.maxMP = ev.data.maxMP;
        updateUI();
      }
      break;
  }
}

function spawnDamageNumber(targetId, damage, color) {
  const target = monsters[targetId] || (targetId === playerId ? player : null);
  if (!target) return;
  damageNumbers.push({
    x: target.x, y: target.y - 0.5, damage: damage,
    color: color || '#fff', life: 1.0
  });
}

function addNotification(text) {
  const el = document.createElement('div');
  el.className = 'notification';
  el.textContent = text;
  document.getElementById('notifications').appendChild(el);
  setTimeout(() => el.remove(), 2000);
}

function sendAction(action, data) {
  fetch(`${API}/api/action/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Authorization': token },
    body: JSON.stringify(data)
  });
}

// --- 输入处理 ---
function setupInput() {
  document.addEventListener('keydown', e => {
    keys[e.key.toLowerCase()] = true;
    if (e.key === ' ') { e.preventDefault(); toggleAutoAttack(); }
    const skillMap = { 'q': 'fireball', 'w': 'ice_lance', 'e': 'meteor', 'r': 'arcane_blast' };
    if (skillMap[e.key.toLowerCase()]) {
      useSkill(skillMap[e.key.toLowerCase()]);
    }
  });
  document.addEventListener('keyup', e => keys[e.key.toLowerCase()] = false);
  canvas.addEventListener('mousedown', e => {
    const worldPos = screenToWorld(e.clientX, e.clientY);
    if (e.button === 0) {
      // 左键：确定目标（选择怪物 / 取消选择）
      const clicked = findMonsterAt(worldPos.x, worldPos.y);
      if (clicked && clicked.alive) {
        targetMonster = clicked;
        document.getElementById('monster-info').textContent =
          `${monsterDefName(clicked.kind)} HP: ${clicked.hp}/${clicked.maxHP}`;
      } else {
        targetMonster = null;
        document.getElementById('monster-info').textContent = '';
      }
    } else if (e.button === 2) {
      // 右键：移动
      e.preventDefault();
      // 检查附近是否有掉落物，优先拾取
      let nearestDrop = null, nearestDropDist = 3;
      for (const id in drops) {
        const d = drops[id];
        const dx = d.x - worldPos.x, dy = d.y - worldPos.y;
        const dist = Math.sqrt(dx*dx + dy*dy);
        if (dist < nearestDropDist) { nearestDropDist = dist; nearestDrop = d; }
      }
      if (nearestDrop) {
        sendAction('pickup', { dropId: nearestDrop.id });
        return;
      }
      // 移动到目标位置
      if (player && canWalk(worldPos.x, worldPos.y)) {
        moveTarget = { x: worldPos.x, y: worldPos.y };
      }
    }
  });
  // 阻止浏览器默认右键菜单
  canvas.addEventListener('contextmenu', e => e.preventDefault());
  document.querySelectorAll('.skill-btn').forEach(btn => {
    btn.addEventListener('click', () => useSkill(btn.dataset.skill));
  });
  document.getElementById('auto-attack-btn').addEventListener('click', toggleAutoAttack);
  document.querySelectorAll('.panel-tab').forEach(tab => {
    tab.addEventListener('click', () => {
      document.querySelectorAll('.panel-tab, .panel-content').forEach(el => el.classList.remove('active'));
      tab.classList.add('active');
      document.getElementById('panel-' + tab.dataset.panel).classList.add('active');
    });
  });
}

function useSkill(skillId) {
  const skill = skills.find(s => s.id === skillId);
  if (!skill || !targetMonster) return;
  if (cooldowns[skillId] && cooldowns[skillId] > Date.now()) return;
  cooldowns[skillId] = Date.now() + skill.cooldown * 100;
  sendAction('skill', { skillId, targetId: targetMonster.id });
}

function toggleAutoAttack() {
  autoAttack = !autoAttack;
  document.getElementById('auto-attack-btn').classList.toggle('active', autoAttack);
  sendAction('auto_attack', { autoAttack, targetId: targetMonster ? targetMonster.id : '' });
  if (autoAttack) {
    autoAttackInterval = setInterval(() => {
      // 如果当前无目标或目标已死，自动选择最近的活着的怪物
      if ((!targetMonster || !targetMonster.alive) && player) {
        autoSelectNextTarget();
      }
      if (targetMonster && targetMonster.alive && player) {
        const dx = targetMonster.x - player.x;
        const dy = targetMonster.y - player.y;
        const dist = dx*dx + dy*dy;
        if (dist > 4.0) {
          // 超出攻击范围，自动移动向目标
          moveTarget = { x: targetMonster.x, y: targetMonster.y };
        } else {
          // 在攻击范围内，停止移动并攻击
          moveTarget = null;
          sendAction('attack', { targetId: targetMonster.id });
        }
      }
    }, 500);
  } else {
    clearInterval(autoAttackInterval);
  }
}

function monsterDefName(kind) {
  const names = ['史莱姆', '狼', '树精', '暗影领主'];
  return names[kind] || '未知';
}

function screenToWorld(cx, cy) {
  const rect = canvas.getBoundingClientRect();
  const scaleX = canvas.width / rect.width;
  const scaleY = canvas.height / rect.height;
  return {
    x: (cx - rect.left) * scaleX / TILE_SIZE + camera.x,
    y: (cy - rect.top) * scaleY / TILE_SIZE + camera.y
  };
}

function findMonsterAt(wx, wy) {
  let nearest = null, nearestDist = 1.0;
  for (const id in monsters) {
    const m = monsters[id];
    if (!m.alive) continue;
    const dx = m.x - wx, dy = m.y - wy;
    const dist = Math.sqrt(dx*dx + dy*dy);
    if (dist < nearestDist) { nearestDist = dist; nearest = m; }
  }
  return nearest;
}

// 自动选择下一个最近的活着的怪物
function autoSelectNextTarget() {
  let nearest = null, nearestDist = 20;
  for (const id in monsters) {
    const m = monsters[id];
    if (!m.alive || !player) continue;
    const dx = m.x - player.x;
    const dy = m.y - player.y;
    const dist = Math.sqrt(dx*dx + dy*dy);
    if (dist < nearestDist) {
      nearestDist = dist;
      nearest = m;
    }
  }
  if (nearest) {
    targetMonster = nearest;
    document.getElementById('monster-info').textContent =
      `${monsterDefName(nearest.kind)} HP: ${nearest.hp}/${nearest.maxHP}`;
  }
}

function canWalk(x, y) {
  if (x < 0 || x >= mapWidth || y < 0 || y >= mapHeight) return false;
  const t = mapTiles[Math.floor(y)][Math.floor(x)];
  return t !== 1 && t !== 4; // 1=water, 4=wall
}

// --- 移动输入（鼠标点击移动） ---
function processInput() {
  if (!player || !moveTarget) return;

  const dx = moveTarget.x - player.x;
  const dy = moveTarget.y - player.y;
  const dist = Math.sqrt(dx * dx + dy * dy);

  if (dist < 0.15) {
    // 到达目标点
    moveTarget = null;
    return;
  }

  const speed = player.speed * 1.5;
  const stepX = (dx / dist) * speed;
  const stepY = (dy / dist) * speed;
  const nx = player.x + stepX;
  const ny = player.y + stepY;

  if (!canWalk(nx, ny)) {
    // 碰到障碍物，停止移动
    moveTarget = null;
    return;
  }

  // 本地乐观更新
  player.x = nx;
  player.y = ny;
  sendAction('move', { dx: stepX, dy: stepY });
}

// --- 渲染 ---
function resizeCanvas() {
  const area = document.getElementById('game-area');
  canvas.width = area.clientWidth;
  canvas.height = area.clientHeight;
  minimapCanvas.width = 160;
  minimapCanvas.height = 100;
}

function gameLoop(timestamp) {
  processInput();
  render();
  renderMinimap();
  renderDamageNumbers();
  updateCamera();
  requestAnimationFrame(gameLoop);
}

function updateCamera() {
  if (!player) return;
  const targetX = player.x - canvas.width / (2 * TILE_SIZE);
  const targetY = player.y - canvas.height / (2 * TILE_SIZE);
  camera.x += (targetX - camera.x) * 0.1;
  camera.y += (targetY - camera.y) * 0.1;
}

function render() {
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  ctx.save();
  ctx.translate(-camera.x * TILE_SIZE, -camera.y * TILE_SIZE);

  renderTerrain();
  renderDrops();
  renderMonsters();
  renderPlayer();
  renderTargetIndicator();

  ctx.restore();
}

function renderTerrain() {
  const startX = Math.max(0, Math.floor(camera.x));
  const startY = Math.max(0, Math.floor(camera.y));
  const endX = Math.min(mapWidth, Math.ceil(camera.x + canvas.width / TILE_SIZE) + 1);
  const endY = Math.min(mapHeight, Math.ceil(camera.y + canvas.height / TILE_SIZE) + 1);

  for (let y = startY; y < endY; y++) {
    for (let x = startX; x < endX; x++) {
      const tile = mapTiles[y][x];
      ctx.fillStyle = TILE_COLORS[tile] || '#3a7d44';
      ctx.fillRect(x * TILE_SIZE, y * TILE_SIZE, TILE_SIZE, TILE_SIZE);

      if (tile === 2) {
        ctx.fillStyle = '#1a4a1a';
        ctx.beginPath();
        ctx.arc(x * TILE_SIZE + TILE_SIZE/2, y * TILE_SIZE + TILE_SIZE/2, 8, 0, Math.PI * 2);
        ctx.fill();
      } else if (tile === 3) {
        ctx.fillStyle = '#888';
        ctx.fillRect(x * TILE_SIZE + 8, y * TILE_SIZE + 8, 16, 16);
      }
    }
  }
}

function renderPlayer() {
  if (!player) return;
  const px = player.x * TILE_SIZE;
  const py = player.y * TILE_SIZE;

  ctx.fillStyle = '#4a9eff';
  ctx.beginPath();
  ctx.arc(px, py, 12, 0, Math.PI * 2);
  ctx.fill();
  ctx.strokeStyle = '#fff';
  ctx.lineWidth = 2;
  ctx.stroke();

  ctx.fillStyle = '#fff';
  ctx.beginPath();
  ctx.arc(px + 6, py - 6, 3, 0, Math.PI * 2);
  ctx.fill();

  drawHealthBar(px, py - 20, 24, 4, player.hp, player.maxHP);
  ctx.fillStyle = '#fff';
  ctx.font = '10px sans-serif';
  ctx.textAlign = 'center';
  ctx.fillText(player.name || '玩家', px, py - 26);
}

function renderMonsters() {
  const monsterShapes = { 0: 'circle', 1: 'triangle', 2: 'square', 3: 'circle' };
  const monsterColors = ['#32CD32', '#8B4513', '#006400', '#8B0000'];
  const monsterSizes = [10, 13, 17, 22];

  for (const id in monsters) {
    const m = monsters[id];
    if (!m.alive) continue;
    const mx = m.x * TILE_SIZE;
    const my = m.y * TILE_SIZE;
    const color = monsterColors[m.kind] || '#fff';
    const size = monsterSizes[m.kind] || 10;
    const shape = monsterShapes[m.kind] || 'circle';

    ctx.fillStyle = color;
    ctx.strokeStyle = m === targetMonster ? '#ff0' : '#333';
    ctx.lineWidth = m === targetMonster ? 2 : 1;

    if (shape === 'circle') {
      ctx.beginPath();
      ctx.arc(mx, my, size, 0, Math.PI * 2);
      ctx.fill(); ctx.stroke();
    } else if (shape === 'triangle') {
      ctx.beginPath();
      ctx.moveTo(mx, my - size);
      ctx.lineTo(mx - size, my + size * 0.7);
      ctx.lineTo(mx + size, my + size * 0.7);
      ctx.closePath();
      ctx.fill(); ctx.stroke();
    } else if (shape === 'square') {
      ctx.fillRect(mx - size, my - size, size * 2, size * 2);
      ctx.strokeRect(mx - size, my - size, size * 2, size * 2);
    }

    drawHealthBar(mx, my - size - 8, size * 2, 3, m.hp, m.maxHP);
  }
}

function renderDrops() {
  for (const id in drops) {
    const d = drops[id];
    const dx = d.x * TILE_SIZE;
    const dy = d.y * TILE_SIZE;

    ctx.fillStyle = d.color || '#ffd700';
    ctx.beginPath();
    ctx.arc(dx, dy, 5, 0, Math.PI * 2);
    ctx.fill();
    ctx.strokeStyle = '#fff';
    ctx.lineWidth = 1;
    ctx.stroke();
  }
}

function renderTargetIndicator() {
  if (targetMonster && targetMonster.alive) {
    const mx = targetMonster.x * TILE_SIZE;
    const my = (targetMonster.y - 1) * TILE_SIZE;
    ctx.strokeStyle = '#ff0';
    ctx.lineWidth = 2;
    ctx.setLineDash([4, 4]);
    ctx.beginPath();
    ctx.arc(mx, my, 20, 0, Math.PI * 2);
    ctx.stroke();
    ctx.setLineDash([]);
  }
}

function drawHealthBar(x, y, width, height, hp, maxHp) {
  const ratio = Math.max(0, hp / maxHp);
  ctx.fillStyle = '#333';
  ctx.fillRect(x - width/2, y, width, height);
  ctx.fillStyle = ratio > 0.5 ? '#32CD32' : ratio > 0.25 ? '#FFD700' : '#FF4444';
  ctx.fillRect(x - width/2, y, width * ratio, height);
}

function renderDamageNumbers() {
  ctx.save();
  ctx.translate(-camera.x * TILE_SIZE, -camera.y * TILE_SIZE);

  damageNumbers = damageNumbers.filter(n => n.life > 0);
  for (const n of damageNumbers) {
    const alpha = n.life;
    ctx.globalAlpha = alpha;
    ctx.fillStyle = n.color;
    ctx.font = 'bold 14px sans-serif';
    ctx.textAlign = 'center';
    const offsetY = (1 - n.life) * 20;
    ctx.fillText(`-${n.damage}`, n.x * TILE_SIZE, n.y * TILE_SIZE - offsetY);
    n.life -= 0.02;
  }
  ctx.restore();
}

function renderMinimap() {
  minimapCtx.fillStyle = '#111';
  minimapCtx.fillRect(0, 0, 160, 100);

  const scaleX = 160 / mapWidth;
  const scaleY = 100 / mapHeight;

  for (let y = 0; y < mapHeight; y++) {
    for (let x = 0; x < mapWidth; x++) {
      const tile = mapTiles[y][x];
      minimapCtx.fillStyle = tile === 0 ? '#2a5a2a' : tile === 1 ? '#1a3a6a' :
                              tile === 2 ? '#1a3a1a' : tile === 3 ? '#555' : '#444';
      minimapCtx.fillRect(x * scaleX, y * scaleY, Math.ceil(scaleX), Math.ceil(scaleY));
    }
  }

  for (const id in monsters) {
    if (!monsters[id].alive) continue;
    minimapCtx.fillStyle = '#ff4444';
    minimapCtx.fillRect(monsters[id].x * scaleX - 1, monsters[id].y * scaleY - 1, 3, 3);
  }

  for (const id in drops) {
    minimapCtx.fillStyle = '#ffd700';
    minimapCtx.fillRect(drops[id].x * scaleX - 1, drops[id].y * scaleY - 1, 2, 2);
  }

  if (player) {
    minimapCtx.fillStyle = '#4a9eff';
    minimapCtx.beginPath();
    minimapCtx.arc(player.x * scaleX, player.y * scaleY, 3, 0, Math.PI * 2);
    minimapCtx.fill();
  }
}

function setupUI() {
  // 装备槽点击卸下
  document.querySelectorAll('.slot-item').forEach(el => {
    el.addEventListener('click', () => {
      const slot = el.id.replace('slot-', '');
      if (player[slot]) {
        sendAction('unequip', { slot });
      }
    });
  });
}

function updateUI() {
  if (!player) return;
  document.getElementById('player-name').textContent = player.name || '玩家';
  document.getElementById('player-level').textContent = `Lv.${player.level}`;
  document.getElementById('hp-bar').style.width = `${(player.hp / player.maxHP) * 100}%`;
  document.getElementById('hp-text').textContent = `${player.hp}/${player.maxHP}`;
  document.getElementById('mp-bar').style.width = `${(player.mp / player.maxMP) * 100}%`;
  document.getElementById('mp-text').textContent = `${player.mp}/${player.maxMP}`;
  document.getElementById('exp-bar').style.width = `${(player.exp / player.expNext) * 100}%`;
  document.getElementById('exp-text').textContent = `${player.exp}/${player.expNext}`;
  document.getElementById('gold-text').textContent = player.gold;
  document.getElementById('stat-atk').textContent = player.attack;
  document.getElementById('stat-def').textContent = player.defense;
  document.getElementById('slot-weapon').textContent = player.weapon ? (items[player.weapon] ? items[player.weapon].name : player.weapon) : '空';
  document.getElementById('slot-armor').textContent = player.armor ? (items[player.armor] ? items[player.armor].name : player.armor) : '空';
  document.getElementById('slot-accessory').textContent = player.accessory ? (items[player.accessory] ? items[player.accessory].name : player.accessory) : '空';
  document.getElementById('player-stats').textContent =
    `攻击: ${player.attack} | 防御: ${player.defense} | 速度: ${player.speed}`;
  document.getElementById('stat-spd').textContent = player.speed;
}

// 启动
init();