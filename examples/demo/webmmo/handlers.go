package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	nano "github.com/QTTQ/nano-master"
	"github.com/QTTQ/nano-master/instances"
)

const sessionHeader = "X-Demo-Session"
const sessionCookieName = "webmmo_session"

type connectResponse struct {
	Session browserSessionView `json:"session"`
	State   demoState          `json:"state"`
}

func (d *demoServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/session/connect", d.handleConnect)
	mux.HandleFunc("/api/session/reconnect", d.handleReconnect)
	mux.HandleFunc("/api/session/disconnect", d.handleDisconnect)
	mux.HandleFunc("/api/session/events", d.handleEvents)
	mux.HandleFunc("/api/state", d.handleState)
	mux.HandleFunc("/api/action/move", d.handleMove)
	mux.HandleFunc("/api/action/move-to", d.handleMoveTo)
	mux.HandleFunc("/api/action/attack", d.handleAttack)
	mux.HandleFunc("/api/action/cast", d.handleCast)
	mux.HandleFunc("/api/action/revive", d.handleRevive)
	mux.HandleFunc("/api/action/broadcast", d.handleBroadcast)
	mux.HandleFunc("/api/action/mail-reward", d.handleMailReward)
	mux.HandleFunc("/api/action/claim-mail", d.handleClaimMail)
	mux.HandleFunc("/api/action/claim-achievement", d.handleClaimAchievement)
	mux.HandleFunc("/api/action/instance", d.handleInstance)
	mux.HandleFunc("/api/action/instance/reset", d.handleInstanceReset)
	mux.HandleFunc("/api/action/instance/leave", d.handleInstanceLeave)
	mux.Handle("/", demoStaticHandler())
	return mux
}

func (d *demoServer) handleConnect(w http.ResponseWriter, r *http.Request) {
	if sessionID := d.explicitSessionIDFromRequest(r); sessionID != "" {
		session, state, err := d.resumeDemoSession(sessionID)
		if err == nil {
			d.writeSessionCookie(w, session.SessionID)
			writeJSON(w, http.StatusOK, connectResponse{
				Session: session,
				State:   state,
			})
			return
		}
	}
	session, state, err := d.connectDemoPlayer()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	d.writeSessionCookie(w, session.SessionID)
	writeJSON(w, http.StatusOK, connectResponse{
		Session: session,
		State:   state,
	})
}

func (d *demoServer) handleReconnect(w http.ResponseWriter, r *http.Request) {
	sessionID := d.sessionIDFromRequest(r)
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, errors.New("missing session id"))
		return
	}
	session, state, err := d.reconnectDemoPlayer(sessionID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	d.writeSessionCookie(w, session.SessionID)
	writeJSON(w, http.StatusOK, connectResponse{
		Session: session,
		State:   state,
	})
}

func (d *demoServer) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	if err := d.runtime.DisconnectPlayer(session.PlayerID); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	d.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, errors.New("streaming is not supported"))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	for _, payload := range session.events() {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
			return
		}
		flusher.Flush()
	}

	stream, unsubscribe := session.subscribe()
	defer unsubscribe()

	for {
		select {
		case <-r.Context().Done():
			return
		case payload, ok := <-stream:
			if !ok {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (d *demoServer) handleState(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	state, err := d.buildState(session.SessionID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (d *demoServer) handleMove(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		DX int `json:"dx"`
		DY int `json:"dy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := d.runtime.MovePlayer(session.PlayerID, req.DX, req.DY); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := d.applyDemoActionProgress(session.PlayerID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleMoveTo(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := d.runtime.MovePlayerTo(session.PlayerID, req.X, req.Y); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	time.Sleep(40 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleAttack(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	targetID := d.combatTargetFromRequest(r, session.PlayerID)
	target := d.sceneActor(session.PlayerID, targetID)
	if target == nil {
		writeError(w, http.StatusBadRequest, errors.New("no monster target found"))
		return
	}
	if err := d.runtime.AttackActor(session.PlayerID, target.ID(), 15); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := d.applyDemoActionProgress(session.PlayerID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleCast(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	targetID, skillID := d.combatTargetAndSkillFromRequest(r, session.PlayerID)
	target := d.sceneActor(session.PlayerID, targetID)
	if target == nil {
		writeError(w, http.StatusBadRequest, errors.New("no monster target found"))
		return
	}
	if skillID == "" {
		skillID = "fireball"
	}
	if err := d.runtime.CastSkill(session.PlayerID, target.ID(), skillID, 21); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := d.applyDemoActionProgress(session.PlayerID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleRevive(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	actor := d.sceneActor(session.PlayerID, session.PlayerID)
	if actor == nil {
		writeError(w, http.StatusBadRequest, errors.New("player actor not found"))
		return
	}
	if actor.Alive() {
		writeError(w, http.StatusBadRequest, errors.New("player is already alive"))
		return
	}
	if _, progress, inInstance := d.instanceForPlayer(session.PlayerID); inInstance {
		if progress.Status == instances.StatusActive {
			writeError(w, http.StatusBadRequest, errors.New("cannot revive during active instance, use reset instead"))
			return
		}
		writeError(w, http.StatusBadRequest, errors.New("revive is unavailable inside instance, leave or reset the room"))
		return
	}
	if err := d.runtime.RevivePlayer(session.PlayerID); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleBroadcast(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		Message string `json:"message"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		message = "演示公告：服务器世界广播已触发。"
	}
	if _, err := d.runtime.Broadcast().World("system.notice", map[string]string{
		"message": message,
		"player":  session.PlayerID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	time.Sleep(30 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleMailReward(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	if err := d.grantDemoReward(session.PlayerID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleClaimMail(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		MailID string `json:"mailId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	mailID := strings.TrimSpace(req.MailID)
	if mailID == "" {
		for _, msg := range d.runtime.Mail().List(session.PlayerID, nano.MailInboxQuery{UnclaimedOnly: true}) {
			if len(msg.Attachments) == 0 {
				continue
			}
			mailID = msg.ID
			break
		}
	}
	if mailID == "" {
		writeError(w, http.StatusBadRequest, errors.New("no claimable mail found"))
		return
	}
	if _, err := d.runtime.Mail().ClaimAttachments(session.PlayerID, mailID); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleClaimAchievement(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	var req struct {
		AchievementID string `json:"achievementId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	achievementID := strings.TrimSpace(req.AchievementID)
	if achievementID == "" {
		for _, entry := range d.runtime.Achievements().Snapshot(session.PlayerID) {
			if entry.CompletedAt.IsZero() || !entry.ClaimedAt.IsZero() {
				continue
			}
			achievementID = entry.AchievementID
			break
		}
	}
	if achievementID == "" {
		writeError(w, http.StatusBadRequest, errors.New("no claimable achievement found"))
		return
	}
	if err := d.claimDemoAchievementReward(session.PlayerID, achievementID); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleInstance(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	if _, _, exists := d.instanceForPlayer(session.PlayerID); exists {
		writeError(w, http.StatusBadRequest, errors.New("player is already in instance"))
		return
	}
	instance, err := d.runtime.CreateInstance(demoZoneID, demoInstanceSceneID, []string{session.PlayerID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := d.runtime.StartInstanceEncounter(instance.ID, instances.Config{
		TotalWaves:    2,
		BossID:        demoInstanceBossID,
		CombatContext: "demo-instance",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleInstanceReset(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	instance, _, exists := d.instanceForPlayer(session.PlayerID)
	if !exists {
		writeError(w, http.StatusBadRequest, errors.New("player is not in instance"))
		return
	}
	if _, err := d.runtime.ResetInstanceEncounter(instance.ID); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if actor := d.sceneActor(session.PlayerID, session.PlayerID); actor != nil && !actor.Alive() {
		actor.Revive()
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) handleInstanceLeave(w http.ResponseWriter, r *http.Request) {
	session, ok := d.requireSession(w, r)
	if !ok {
		return
	}
	instance, progress, exists := d.instanceForPlayer(session.PlayerID)
	if !exists {
		writeError(w, http.StatusBadRequest, errors.New("player is not in instance"))
		return
	}
	var err error
	if progress.Status == instances.StatusActive {
		_, err = d.runtime.AbortInstanceRoom(instance.ID, demoZoneID, demoSceneID, "player_leave")
	} else {
		_, err = d.runtime.CloseInstanceRoom(instance.ID, demoZoneID, demoSceneID)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	time.Sleep(80 * time.Millisecond)
	w.WriteHeader(http.StatusNoContent)
}

func (d *demoServer) requireSession(w http.ResponseWriter, r *http.Request) (*browserSession, bool) {
	sessionID := d.sessionIDFromRequest(r)
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, errors.New("missing session id"))
		return nil, false
	}
	session, err := d.sessions.session(sessionID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return nil, false
	}
	return session, true
}

func (d *demoServer) sessionIDFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if sessionID := d.explicitSessionIDFromRequest(r); sessionID != "" {
		return sessionID
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie != nil {
		if sessionID := strings.TrimSpace(cookie.Value); sessionID != "" {
			return sessionID
		}
	}
	return ""
}

func (d *demoServer) explicitSessionIDFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if sessionID := strings.TrimSpace(r.Header.Get(sessionHeader)); sessionID != "" {
		return sessionID
	}
	if sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId")); sessionID != "" {
		return sessionID
	}
	return ""
}

func (d *demoServer) combatTargetFromRequest(r *http.Request, playerID string) string {
	targetID, _ := d.combatTargetAndSkillFromRequest(r, playerID)
	return targetID
}

func (d *demoServer) combatTargetAndSkillFromRequest(r *http.Request, playerID string) (string, string) {
	var req struct {
		TargetID string `json:"targetId"`
		SkillID  string `json:"skillId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	skillID := strings.TrimSpace(req.SkillID)
	if targetID := strings.TrimSpace(req.TargetID); targetID != "" {
		return targetID, skillID
	}
	target := d.nearestMonster(playerID)
	if target == nil {
		return "", skillID
	}
	return target.ID(), skillID
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{
		"error": err.Error(),
	})
}

func (d *demoServer) writeSessionCookie(w http.ResponseWriter, sessionID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (d *demoServer) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}
