package runtime

import (
	"errors"

	"github.com/QTTQ/nano-masterai/player"
	"github.com/QTTQ/nano-masterai/social"
)

const (
	// PartyUpdateRoute 表示统一队伍变更广播路由。
	PartyUpdateRoute = "party.updated"
	// PartyUpdateActionCreated 表示队伍刚创建完成。
	PartyUpdateActionCreated = "created"
	// PartyUpdateActionMemberJoined 表示有新成员加入队伍。
	PartyUpdateActionMemberJoined = "member_joined"
	// PartyUpdateActionLeaderTransferred 表示队长身份已经转移。
	PartyUpdateActionLeaderTransferred = "leader_transferred"
	// PartyUpdateActionMemberKicked 表示某个成员被移出队伍。
	PartyUpdateActionMemberKicked = "member_kicked"
	// PartyUpdateActionMemberLeft 表示某个成员主动离队。
	PartyUpdateActionMemberLeft = "member_left"
)

// PartyUpdatePayload 表示一次统一队伍变更广播载荷。
// 它把动作类型、当前队伍快照以及本次动作的发起者/目标收敛到一起，方便客户端和调试层复用同一模型。
type PartyUpdatePayload struct {
	Action         string       `json:"action"`
	Party          social.Party `json:"party"`
	ActorPlayerID  string       `json:"actorPlayerId,omitempty"`
	TargetPlayerID string       `json:"targetPlayerId,omitempty"`
}

// CreateParty 创建一个基础队伍，并向在线成员广播统一队伍更新。
func (r *Runtime) CreateParty(leaderID string, memberIDs ...string) (social.Party, error) {
	party, err := r.social.CreateParty(leaderID, memberIDs...)
	if err != nil {
		return social.Party{}, err
	}
	_, err = r.broadcastPartyUpdate(party.Members, PartyUpdatePayload{
		Action:        PartyUpdateActionCreated,
		Party:         party,
		ActorPlayerID: leaderID,
	})
	if err != nil {
		return social.Party{}, err
	}
	return party, nil
}

// AddPartyMember 把一个成员加入现有队伍，并向在线成员广播统一队伍更新。
func (r *Runtime) AddPartyMember(partyID, playerID string) error {
	if err := r.social.AddMember(partyID, playerID); err != nil {
		return err
	}
	party, ok := r.social.Party(partyID)
	if !ok {
		return social.ErrPartyNotFound
	}
	_, err := r.broadcastPartyUpdate(party.Members, PartyUpdatePayload{
		Action:         PartyUpdateActionMemberJoined,
		Party:          party,
		TargetPlayerID: playerID,
	})
	return err
}

// TransferPartyLeadership 转移队伍队长身份，并向在线成员广播统一队伍更新。
func (r *Runtime) TransferPartyLeadership(partyID, leaderID, newLeaderID string) error {
	if err := r.social.TransferPartyLeadership(partyID, leaderID, newLeaderID); err != nil {
		return err
	}
	party, ok := r.social.Party(partyID)
	if !ok {
		return social.ErrPartyNotFound
	}
	_, err := r.broadcastPartyUpdate(party.Members, PartyUpdatePayload{
		Action:         PartyUpdateActionLeaderTransferred,
		Party:          party,
		ActorPlayerID:  leaderID,
		TargetPlayerID: newLeaderID,
	})
	return err
}

// KickPartyMember 把一个成员移出队伍，并向剩余成员和被踢成员广播统一队伍更新。
func (r *Runtime) KickPartyMember(partyID, leaderID, playerID string) error {
	partyBefore, ok := r.social.Party(partyID)
	if !ok {
		return social.ErrPartyNotFound
	}
	if err := r.social.KickPartyMember(partyID, leaderID, playerID); err != nil {
		return err
	}
	partyAfter, ok := r.social.Party(partyID)
	if !ok {
		return social.ErrPartyNotFound
	}
	recipients := append([]string(nil), partyAfter.Members...)
	recipients = append(recipients, playerID)
	_, err := r.broadcastPartyUpdate(recipients, PartyUpdatePayload{
		Action:         PartyUpdateActionMemberKicked,
		Party:          partyAfter,
		ActorPlayerID:  leaderID,
		TargetPlayerID: playerID,
	})
	if err != nil {
		return err
	}
	_ = partyBefore
	return nil
}

// LeaveParty 让一个玩家主动离队，并向剩余成员和离队成员广播统一队伍更新。
func (r *Runtime) LeaveParty(playerID string) error {
	partyBefore, ok := r.social.PartyOfPlayer(playerID)
	if !ok {
		return social.ErrPartyNotFound
	}
	if err := r.social.LeaveParty(playerID); err != nil {
		return err
	}
	partyAfter, ok := r.social.Party(partyBefore.ID)
	if !ok {
		partyAfter = social.Party{ID: partyBefore.ID}
	}
	recipients := append([]string(nil), partyAfter.Members...)
	recipients = append(recipients, playerID)
	_, err := r.broadcastPartyUpdate(recipients, PartyUpdatePayload{
		Action:         PartyUpdateActionMemberLeft,
		Party:          partyAfter,
		ActorPlayerID:  playerID,
		TargetPlayerID: playerID,
	})
	return err
}

// InviteToParty 由队长向目标玩家发起一条待确认的组队邀请。
func (r *Runtime) InviteToParty(partyID, leaderID, targetPlayerID string) (social.PartyInvite, error) {
	return r.social.InviteToParty(partyID, leaderID, targetPlayerID)
}

// AcceptPartyInvite 由目标玩家接受一条组队邀请，并向当前队伍成员广播成员加入。
func (r *Runtime) AcceptPartyInvite(inviteID, playerID string) (social.Party, error) {
	party, err := r.social.AcceptPartyInvite(inviteID, playerID)
	if err != nil {
		return social.Party{}, err
	}
	_, err = r.broadcastPartyUpdate(party.Members, PartyUpdatePayload{
		Action:         PartyUpdateActionMemberJoined,
		Party:          party,
		TargetPlayerID: playerID,
	})
	if err != nil {
		return social.Party{}, err
	}
	return party, nil
}

// RejectPartyInvite 由目标玩家拒绝一条组队邀请。
func (r *Runtime) RejectPartyInvite(inviteID, playerID string) error {
	return r.social.RejectPartyInvite(inviteID, playerID)
}

// ApplyToParty 让玩家向指定队伍提交一条待确认的入队申请。
func (r *Runtime) ApplyToParty(partyID, playerID string) (social.PartyApplication, error) {
	return r.social.ApplyToParty(partyID, playerID)
}

// AcceptPartyApplication 由队长接受一条入队申请，并向当前队伍成员广播成员加入。
func (r *Runtime) AcceptPartyApplication(applicationID, leaderID string) (social.Party, error) {
	application, ok := r.social.PartyApplication(applicationID)
	if !ok {
		return social.Party{}, social.ErrPartyApplicationNotFound
	}
	party, err := r.social.AcceptPartyApplication(applicationID, leaderID)
	if err != nil {
		return social.Party{}, err
	}
	_, err = r.broadcastPartyUpdate(party.Members, PartyUpdatePayload{
		Action:         PartyUpdateActionMemberJoined,
		Party:          party,
		ActorPlayerID:  leaderID,
		TargetPlayerID: application.ApplicantID,
	})
	if err != nil {
		return social.Party{}, err
	}
	return party, nil
}

// RejectPartyApplication 由队长拒绝一条入队申请。
func (r *Runtime) RejectPartyApplication(applicationID, leaderID string) error {
	return r.social.RejectPartyApplication(applicationID, leaderID)
}

func (r *Runtime) broadcastPartyUpdate(playerIDs []string, payload PartyUpdatePayload) (int, error) {
	if r == nil || r.broadcast == nil {
		return 0, errors.New("broadcast service is not available")
	}
	recipients := make([]*player.Context, 0, len(playerIDs))
	seen := make(map[string]struct{}, len(playerIDs))
	for _, playerID := range playerIDs {
		if playerID == "" {
			continue
		}
		if _, ok := seen[playerID]; ok {
			continue
		}
		seen[playerID] = struct{}{}
		if ctx := r.gateway.Player(playerID); ctx != nil {
			recipients = append(recipients, ctx)
		}
	}
	if len(recipients) == 0 {
		return 0, nil
	}
	return r.sendToPlayers(recipients, "broadcast", PartyUpdateRoute, payload)
}
