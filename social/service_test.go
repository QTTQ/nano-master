package social_test

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/social"
)

type flakySocialRepository struct{ calls int }

func (r *flakySocialRepository) Snapshot() (social.RepositorySnapshot, error) {
	r.calls++
	if r.calls == 1 {
		return social.RepositorySnapshot{}, errors.New("temporary load failure")
	}
	return social.RepositorySnapshot{
		Parties:       []social.Party{{ID: "party-7", LeaderID: "leader", Members: []string{"leader"}}},
		PartyByPlayer: map[string]string{"leader": "party-7"},
	}, nil
}

func (*flakySocialRepository) SaveSnapshot(social.RepositorySnapshot) error { return nil }

func TestServiceRetriesRepositoryLoadAfterFailure(t *testing.T) {
	repo := &flakySocialRepository{}
	svc := social.NewWithRepository(repo)
	if _, ok := svc.Party("party-7"); ok {
		t.Fatal("failed load exposed party")
	}
	if party, ok := svc.Party("party-7"); !ok || party.LeaderID != "leader" {
		t.Fatalf("repository load was not retried: %+v ok=%v", party, ok)
	}
}

type socialStubRepository struct {
	snapshot social.RepositorySnapshot
	saved    social.RepositorySnapshot
}

func (r *socialStubRepository) Snapshot() (social.RepositorySnapshot, error) {
	return r.snapshot, nil
}

func (r *socialStubRepository) SaveSnapshot(snapshot social.RepositorySnapshot) error {
	r.saved = snapshot
	return nil
}

func TestServiceCreatePartyAndManageMembers(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1", "member-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	if len(party.Members) != 2 {
		t.Fatalf("expected 2 party members, got %d", len(party.Members))
	}

	if err := svc.AddMember(party.ID, "member-2"); err != nil {
		t.Fatalf("add member: %v", err)
	}
	if err := svc.RemoveMember(party.ID, "member-1"); err != nil {
		t.Fatalf("remove member: %v", err)
	}

	snapshot, ok := svc.Party(party.ID)
	if !ok {
		t.Fatalf("expected party snapshot")
	}
	if len(snapshot.Members) != 2 {
		t.Fatalf("expected party to keep 2 members after remove/add, got %d", len(snapshot.Members))
	}
}

func TestServiceCanTransferLeadershipKickMemberAndLeaveParty(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1", "member-1", "member-2")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	if err := svc.TransferPartyLeadership(party.ID, "leader-1", "member-1"); err != nil {
		t.Fatalf("transfer party leadership: %v", err)
	}
	updated, ok := svc.Party(party.ID)
	if !ok || updated.LeaderID != "member-1" {
		t.Fatalf("expected new leader member-1, got %+v", updated)
	}

	if err := svc.KickPartyMember(party.ID, "member-1", "member-2"); err != nil {
		t.Fatalf("kick party member: %v", err)
	}
	updated, ok = svc.Party(party.ID)
	if !ok || len(updated.Members) != 2 {
		t.Fatalf("expected party to keep 2 members after kick, got %+v", updated)
	}

	if err := svc.LeaveParty("member-1"); err != nil {
		t.Fatalf("leader leave party: %v", err)
	}
	updated, ok = svc.Party(party.ID)
	if !ok {
		t.Fatalf("expected party to remain after leader leave")
	}
	if updated.LeaderID != "leader-1" || len(updated.Members) != 1 || updated.Members[0] != "leader-1" {
		t.Fatalf("expected remaining member to inherit leadership, got %+v", updated)
	}
}

func TestServiceRejectsUnauthorizedPartyManagement(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1", "member-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	if err := svc.TransferPartyLeadership(party.ID, "member-1", "leader-1"); err != social.ErrPartyLeaderRequired {
		t.Fatalf("expected non-leader transfer to fail with ErrPartyLeaderRequired, got %v", err)
	}
	if err := svc.KickPartyMember(party.ID, "member-1", "leader-1"); err != social.ErrPartyLeaderRequired {
		t.Fatalf("expected non-leader kick to fail with ErrPartyLeaderRequired, got %v", err)
	}
	if err := svc.KickPartyMember(party.ID, "leader-1", "leader-1"); err != social.ErrPartyLeaderCannotBeKicked {
		t.Fatalf("expected leader kick to fail with ErrPartyLeaderCannotBeKicked, got %v", err)
	}
	if err := svc.TransferPartyLeadership(party.ID, "leader-1", "missing-member"); err != social.ErrPartyMemberNotFound {
		t.Fatalf("expected missing new leader to fail with ErrPartyMemberNotFound, got %v", err)
	}
}

func TestServiceInviteFlowCanAcceptAndClearPendingInvite(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	invite, err := svc.InviteToParty(party.ID, "leader-1", "member-1")
	if err != nil {
		t.Fatalf("invite to party: %v", err)
	}
	if invite.Status != social.PartyInviteStatusPending {
		t.Fatalf("expected pending invite status, got %+v", invite)
	}

	pending := svc.PendingInvites("member-1")
	if len(pending) != 1 || pending[0].ID != invite.ID {
		t.Fatalf("expected one pending invite for member-1, got %+v", pending)
	}

	updated, err := svc.AcceptPartyInvite(invite.ID, "member-1")
	if err != nil {
		t.Fatalf("accept party invite: %v", err)
	}
	if len(updated.Members) != 2 || updated.Members[1] != "member-1" {
		t.Fatalf("expected accepted invite to add member into party, got %+v", updated)
	}
	if pending := svc.PendingInvites("member-1"); len(pending) != 0 {
		t.Fatalf("expected accepted invite to be cleared from pending list, got %+v", pending)
	}
}

func TestServiceInviteFlowRejectsUnauthorizedOrDuplicateAcceptance(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	invite, err := svc.InviteToParty(party.ID, "leader-1", "member-1")
	if err != nil {
		t.Fatalf("invite to party: %v", err)
	}

	if _, err := svc.AcceptPartyInvite(invite.ID, "other-player"); err != social.ErrPartyInviteTargetMismatch {
		t.Fatalf("expected wrong player to fail accepting invite, got %v", err)
	}
	if err := svc.RejectPartyInvite(invite.ID, "member-1"); err != nil {
		t.Fatalf("reject party invite: %v", err)
	}
	if _, err := svc.AcceptPartyInvite(invite.ID, "member-1"); err != social.ErrPartyInviteNotPending {
		t.Fatalf("expected rejected invite not to be accepted again, got %v", err)
	}
}

func TestServiceInviteFlowExpiresOldPendingInvite(t *testing.T) {
	repo := &socialStubRepository{
		snapshot: social.RepositorySnapshot{
			Parties: []social.Party{
				{ID: "party-1", LeaderID: "leader-1", Members: []string{"leader-1"}},
			},
			PartyByPlayer: map[string]string{
				"leader-1": "party-1",
			},
			PartyInvites: []social.PartyInvite{
				{
					ID:             "party-invite-1",
					PartyID:        "party-1",
					LeaderID:       "leader-1",
					TargetPlayerID: "member-1",
					Status:         social.PartyInviteStatusPending,
					CreatedAt:      time.Now().Add(-2 * time.Hour),
					UpdatedAt:      time.Now().Add(-2 * time.Hour),
					ExpiresAt:      time.Now().Add(-time.Minute),
				},
			},
		},
	}
	svc := social.NewWithRepository(repo)

	if pending := svc.PendingInvites("member-1"); len(pending) != 0 {
		t.Fatalf("expected expired invite to be cleaned from pending list, got %+v", pending)
	}

	invite, ok := svc.PartyInvite("party-invite-1")
	if !ok {
		t.Fatalf("expected invite snapshot after expiry cleanup")
	}
	if invite.Status != social.PartyInviteStatusExpired {
		t.Fatalf("expected invite status expired after cleanup, got %+v", invite)
	}
	if _, err := svc.AcceptPartyInvite("party-invite-1", "member-1"); err != social.ErrPartyInviteExpired {
		t.Fatalf("expected expired invite acceptance to fail with ErrPartyInviteExpired, got %v", err)
	}
}

func TestServiceApplicationFlowRequiresLeaderConfirmation(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1", "member-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	application, err := svc.ApplyToParty(party.ID, "applicant-1")
	if err != nil {
		t.Fatalf("apply to party: %v", err)
	}
	if application.Status != social.PartyApplicationStatusPending {
		t.Fatalf("expected pending application status, got %+v", application)
	}

	pending := svc.PendingApplications(party.ID)
	if len(pending) != 1 || pending[0].ID != application.ID {
		t.Fatalf("expected one pending application, got %+v", pending)
	}

	if _, err := svc.AcceptPartyApplication(application.ID, "member-1"); err != social.ErrPartyLeaderRequired {
		t.Fatalf("expected non-leader acceptance to fail, got %v", err)
	}
	updated, err := svc.AcceptPartyApplication(application.ID, "leader-1")
	if err != nil {
		t.Fatalf("accept application: %v", err)
	}
	if len(updated.Members) != 3 || updated.Members[2] != "applicant-1" {
		t.Fatalf("expected accepted application to add applicant into party, got %+v", updated)
	}
	if pending := svc.PendingApplications(party.ID); len(pending) != 0 {
		t.Fatalf("expected accepted application to clear pending list, got %+v", pending)
	}
}

func TestServiceApplicationFlowCanRejectPendingApplication(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	application, err := svc.ApplyToParty(party.ID, "applicant-1")
	if err != nil {
		t.Fatalf("apply to party: %v", err)
	}

	if err := svc.RejectPartyApplication(application.ID, "leader-1"); err != nil {
		t.Fatalf("reject application: %v", err)
	}
	if pending := svc.PendingApplications(party.ID); len(pending) != 0 {
		t.Fatalf("expected rejected application to be removed from pending list, got %+v", pending)
	}
	if _, err := svc.AcceptPartyApplication(application.ID, "leader-1"); err != social.ErrPartyApplicationNotPending {
		t.Fatalf("expected rejected application not to be accepted again, got %v", err)
	}
}

func TestServiceApplicationFlowRateLimitsRapidRetry(t *testing.T) {
	svc := social.New()

	party, err := svc.CreateParty("leader-1")
	if err != nil {
		t.Fatalf("create party: %v", err)
	}
	if _, err := svc.ApplyToParty(party.ID, "applicant-1"); err != nil {
		t.Fatalf("first apply to party: %v", err)
	}
	if _, err := svc.ApplyToParty(party.ID, "applicant-1"); err != social.ErrPartyApplicationRateLimited {
		t.Fatalf("expected rapid retry to fail with ErrPartyApplicationRateLimited, got %v", err)
	}
	if pending := svc.PendingApplications(party.ID); len(pending) != 1 {
		t.Fatalf("expected one pending application after rate limit, got %+v", pending)
	}
}

func TestServiceApplicationFlowAllowsRetryAfterThrottleWindow(t *testing.T) {
	repo := &socialStubRepository{
		snapshot: social.RepositorySnapshot{
			Parties: []social.Party{
				{ID: "party-1", LeaderID: "leader-1", Members: []string{"leader-1"}},
			},
			PartyByPlayer: map[string]string{
				"leader-1": "party-1",
			},
			PartyApplications: []social.PartyApplication{
				{
					ID:          "party-application-1",
					PartyID:     "party-1",
					ApplicantID: "applicant-1",
					Status:      social.PartyApplicationStatusRejected,
					CreatedAt:   time.Now().Add(-2 * time.Hour),
					UpdatedAt:   time.Now().Add(-2 * time.Hour),
				},
			},
		},
	}
	svc := social.NewWithRepository(repo)

	application, err := svc.ApplyToParty("party-1", "applicant-1")
	if err != nil {
		t.Fatalf("apply after throttle window: %v", err)
	}
	if application.Status != social.PartyApplicationStatusPending {
		t.Fatalf("expected retried application to return pending status, got %+v", application)
	}
}

func TestServiceSetAndReadRelations(t *testing.T) {
	svc := social.New()

	svc.SetRelation("hero-1", "hero-2", social.RelationFriendly)
	svc.SetRelation("hero-1", "boss-1", social.RelationHostile)

	if got := svc.Relation("hero-1", "hero-2"); got != social.RelationFriendly {
		t.Fatalf("expected friendly relation, got %s", got)
	}
	if got := svc.Relation("hero-1", "boss-1"); got != social.RelationHostile {
		t.Fatalf("expected hostile relation, got %s", got)
	}
}

func TestServiceFriendRequestFlowCanAcceptAndBuildMutualFriendlyRelation(t *testing.T) {
	svc := social.New()

	request, err := svc.RequestFriend("hero-1", "hero-2")
	if err != nil {
		t.Fatalf("request friend: %v", err)
	}
	if request.Status != social.FriendRequestStatusPending {
		t.Fatalf("expected pending friend request status, got %+v", request)
	}

	pending := svc.PendingFriendRequests("hero-2")
	if len(pending) != 1 || pending[0].ID != request.ID {
		t.Fatalf("expected one pending friend request for hero-2, got %+v", pending)
	}

	if err := svc.AcceptFriendRequest(request.ID, "hero-2"); err != nil {
		t.Fatalf("accept friend request: %v", err)
	}
	if pending := svc.PendingFriendRequests("hero-2"); len(pending) != 0 {
		t.Fatalf("expected accepted friend request to leave no pending requests, got %+v", pending)
	}
	if got := svc.Relation("hero-1", "hero-2"); got != social.RelationFriendly {
		t.Fatalf("expected hero-1 -> hero-2 relation to become friendly, got %s", got)
	}
	if got := svc.Relation("hero-2", "hero-1"); got != social.RelationFriendly {
		t.Fatalf("expected hero-2 -> hero-1 relation to become friendly, got %s", got)
	}

	friends := svc.Friends("hero-1")
	if len(friends) != 1 || friends[0] != "hero-2" {
		t.Fatalf("expected hero-1 to have hero-2 as friend, got %+v", friends)
	}
}

func TestServiceBlacklistBlocksFriendRequestUntilUnblocked(t *testing.T) {
	svc := social.New()

	if err := svc.BlockPlayer("hero-2", "hero-1"); err != nil {
		t.Fatalf("block player: %v", err)
	}
	if !svc.IsBlocked("hero-2", "hero-1") {
		t.Fatalf("expected blacklist state after block")
	}
	blocked := svc.Blacklist("hero-2")
	if len(blocked) != 1 || blocked[0] != "hero-1" {
		t.Fatalf("expected hero-2 blacklist to contain hero-1, got %+v", blocked)
	}
	if _, err := svc.RequestFriend("hero-1", "hero-2"); err != social.ErrFriendRequestBlocked {
		t.Fatalf("expected blocked friend request to fail with ErrFriendRequestBlocked, got %v", err)
	}

	if err := svc.UnblockPlayer("hero-2", "hero-1"); err != nil {
		t.Fatalf("unblock player: %v", err)
	}
	if svc.IsBlocked("hero-2", "hero-1") {
		t.Fatalf("expected blacklist state cleared after unblock")
	}
	if _, err := svc.RequestFriend("hero-1", "hero-2"); err != nil {
		t.Fatalf("expected friend request after unblock to succeed, got %v", err)
	}
}

func TestServiceFriendProfilesCanSetRemarkGroupAndRemoveFriend(t *testing.T) {
	svc := social.New()

	request, err := svc.RequestFriend("hero-1", "hero-2")
	if err != nil {
		t.Fatalf("request friend: %v", err)
	}
	if err := svc.AcceptFriendRequest(request.ID, "hero-2"); err != nil {
		t.Fatalf("accept friend request: %v", err)
	}

	if err := svc.SetFriendProfile("hero-1", "hero-2", "固定队奶妈", "PVE"); err != nil {
		t.Fatalf("set friend profile: %v", err)
	}
	profiles := svc.FriendProfiles("hero-1")
	if len(profiles) != 1 {
		t.Fatalf("expected one friend profile, got %+v", profiles)
	}
	if profiles[0].PlayerID != "hero-2" || profiles[0].Remark != "固定队奶妈" || profiles[0].Group != "PVE" {
		t.Fatalf("expected remark/group on friend profile, got %+v", profiles[0])
	}

	if err := svc.RemoveFriend("hero-1", "hero-2"); err != nil {
		t.Fatalf("remove friend: %v", err)
	}
	if got := svc.Relation("hero-1", "hero-2"); got != social.RelationNeutral {
		t.Fatalf("expected relation to reset after remove friend, got %s", got)
	}
	if got := svc.Relation("hero-2", "hero-1"); got != social.RelationNeutral {
		t.Fatalf("expected reverse relation to reset after remove friend, got %s", got)
	}
	if friends := svc.Friends("hero-1"); len(friends) != 0 {
		t.Fatalf("expected no friends after removal, got %+v", friends)
	}
}

func TestServiceFriendViewsCanExposeOnlineState(t *testing.T) {
	svc := social.New()

	request, err := svc.RequestFriend("hero-1", "hero-2")
	if err != nil {
		t.Fatalf("request friend: %v", err)
	}
	if err := svc.AcceptFriendRequest(request.ID, "hero-2"); err != nil {
		t.Fatalf("accept friend request: %v", err)
	}
	if err := svc.SetFriendProfile("hero-1", "hero-2", "固定队奶妈", "PVE"); err != nil {
		t.Fatalf("set friend profile: %v", err)
	}

	svc.SetPlayerOnline("hero-2")
	if !svc.IsPlayerOnline("hero-2") {
		t.Fatalf("expected hero-2 to be online")
	}

	views := svc.FriendViews("hero-1")
	if len(views) != 1 {
		t.Fatalf("expected one friend view, got %+v", views)
	}
	if views[0].PlayerID != "hero-2" || !views[0].Online || views[0].Remark != "固定队奶妈" || views[0].Group != "PVE" {
		t.Fatalf("expected friend view to include profile and online state, got %+v", views[0])
	}

	svc.SetPlayerOffline("hero-2")
	if svc.IsPlayerOnline("hero-2") {
		t.Fatalf("expected hero-2 to be offline")
	}
	views = svc.FriendViews("hero-1")
	if len(views) != 1 || views[0].Online {
		t.Fatalf("expected offline friend view after logout, got %+v", views)
	}
}

func TestServiceSetFriendProfileRequiresExistingFriend(t *testing.T) {
	svc := social.New()

	if err := svc.SetFriendProfile("hero-1", "hero-2", "备注", "默认"); err != social.ErrFriendNotFound {
		t.Fatalf("expected missing friend to fail with ErrFriendNotFound, got %v", err)
	}
}

func TestServiceCanLoadAndPersistSnapshotThroughRepository(t *testing.T) {
	repo := &socialStubRepository{
		snapshot: social.RepositorySnapshot{
			Relations: map[string]map[string]social.RelationKind{
				"hero-repo": {
					"friend-repo": social.RelationFriendly,
				},
			},
		},
	}
	svc := social.NewWithRepository(repo)

	if got := svc.Relation("hero-repo", "friend-repo"); got != social.RelationFriendly {
		t.Fatalf("expected repository relation to load as friendly, got %s", got)
	}

	svc.SetRelation("hero-repo", "boss-repo", social.RelationHostile)
	if got := repo.saved.Relations["hero-repo"]["boss-repo"]; got != social.RelationHostile {
		t.Fatalf("expected repository save with hostile relation, got %s", got)
	}
}
