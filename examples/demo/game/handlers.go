package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ServerEvent 服务端事件
type ServerEvent struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

// ServeHTTP 实现 http.Handler 接口
func (srv *GameServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/")
	parts := strings.Split(path, "/")

	switch parts[0] {
	case "login":
		srv.handleLogin(w, r)
	case "state":
		srv.handleState(w, r)
	case "action":
		if len(parts) >= 2 {
			srv.handleAction(w, r, parts[1])
		} else {
			http.Error(w, "missing action", 400)
		}
	case "events":
		srv.handleEvents(w, r)
	case "map":
		srv.handleMap(w, r)
	case "items":
		srv.handleItems(w, r)
	default:
		staticHandler().ServeHTTP(w, r)
	}
}

func (srv *GameServer) getPlayer(r *http.Request) *PlayerData {
	token := r.Header.Get("Authorization")
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	if token == "" {
		return nil
	}
	playerID, ok := srv.sess.GetPlayerID(token)
	if !ok {
		return nil
	}
	return srv.players[playerID]
}

func (srv *GameServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST required", 405)
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if req.Name == "" {
		req.Name = fmt.Sprintf("玩家%d", srv.nextID)
	}

	srv.mu.Lock()
	id := fmt.Sprintf("p_%d", srv.nextID)
	srv.nextID++
	srv.mu.Unlock()

	p := srv.createPlayer(id, req.Name)

	token := srv.sess.CreateSession(id)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"token": token, "playerId": id,
		"player": p,
	})
}

func (srv *GameServer) handleState(w http.ResponseWriter, r *http.Request) {
	p := srv.getPlayer(r)
	if p == nil {
		http.Error(w, "unauthorized", 401)
		return
	}

	monsters := make([]*MonsterState, 0, len(srv.monsters))
	for _, m := range srv.monsters {
		monsters = append(monsters, m)
	}

	drops := make([]*DropOnMap, 0, len(srv.drops))
	for _, d := range srv.drops {
		drops = append(drops, &DropOnMap{
			ID: d.ID, ItemID: d.ItemID, X: d.X, Y: d.Y,
		})
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"player":   p,
		"monsters": monsters,
		"drops":    drops,
		"tick":     srv.scene.TickCount(),
	})
}

func (srv *GameServer) handleAction(w http.ResponseWriter, r *http.Request, action string) {
	if r.Method != "POST" {
		http.Error(w, "POST required", 405)
		return
	}
	p := srv.getPlayer(r)
	if p == nil {
		http.Error(w, "unauthorized", 401)
		return
	}

	var req struct {
		DX         float64 `json:"dx"`
		DY         float64 `json:"dy"`
		TargetID   string  `json:"targetId"`
		SkillID    string  `json:"skillId"`
		ItemID     string  `json:"itemId"`
		Slot       string  `json:"slot"`
		DropID     string  `json:"dropId"`
		AutoAttack bool    `json:"autoAttack"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	srv.sess.Touch(r.Header.Get("Authorization"))

	switch action {
	case "move":
		srv.handleMove(p, req.DX, req.DY)
	case "attack":
		p.TargetID = req.TargetID
		if req.TargetID != "" {
			srv.handleAttack(p, req.TargetID)
		}
	case "skill":
		srv.handleSkill(p, req.SkillID, req.TargetID)
	case "pickup":
		srv.handlePickup(p, req.DropID)
	case "equip":
		srv.handleEquip(p, req.ItemID)
	case "unequip":
		srv.handleUnequip(p, req.Slot)
	case "auto_attack":
		p.AutoAttack = req.AutoAttack
		p.TargetID = req.TargetID
		json.NewEncoder(w).Encode(map[string]bool{"autoAttack": p.AutoAttack})
		return
	}

	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (srv *GameServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	p := srv.getPlayer(r)
	if p == nil {
		http.Error(w, "unauthorized", 401)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", 500)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := srv.subscribeEvents(p.ID)
	defer srv.unsubscribeEvents(p.ID)

	ctx := r.Context()
	for {
		select {
		case ev := <-ch:
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data)
			flusher.Flush()
		case <-ctx.Done():
			return
		}
	}
}

func (srv *GameServer) handleMap(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]interface{}{
		"width":  len(mapData[0]),
		"height": len(mapData),
		"tiles":  mapData,
		"spawns": monsterSpawns,
	})
}

func (srv *GameServer) handleItems(w http.ResponseWriter, r *http.Request) {
	items := make([]*ItemDef, 0, len(itemDefs))
	for _, item := range itemDefs {
		items = append(items, item)
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items":  items,
		"skills": skills,
	})
}

// findSkill 按 ID 查找技能定义
func findSkill(id string) *SkillDef {
	for _, s := range skills {
		if s.ID == id {
			return s
		}
	}
	return nil
}