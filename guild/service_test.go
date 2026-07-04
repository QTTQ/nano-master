package guild_test

import (
	"testing"

	"github.com/QTTQ/nano-masterai/guild"
)

func TestServiceCreateGuildAndManageMembers(t *testing.T) {
	svc := guild.New()

	created, err := svc.Create("Knights", "leader-1", "member-1")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}
	if len(created.Members) != 2 {
		t.Fatalf("expected 2 guild members, got %d", len(created.Members))
	}
	if created.Members[0].Role != guild.RoleLeader {
		t.Fatalf("expected leader role, got %s", created.Members[0].Role)
	}

	if err := svc.AddMember(created.ID, "member-2"); err != nil {
		t.Fatalf("add guild member: %v", err)
	}
	if err := svc.SetRole(created.ID, "member-2", guild.RoleOfficer); err != nil {
		t.Fatalf("set officer role: %v", err)
	}
	if err := svc.RemoveMember(created.ID, "member-1"); err != nil {
		t.Fatalf("remove guild member: %v", err)
	}

	snapshot, ok := svc.Guild(created.ID)
	if !ok {
		t.Fatalf("expected guild snapshot")
	}
	if len(snapshot.Members) != 2 {
		t.Fatalf("expected 2 members after add/remove, got %d", len(snapshot.Members))
	}
	foundOfficer := false
	for _, member := range snapshot.Members {
		if member.PlayerID == "member-2" && member.Role == guild.RoleOfficer {
			foundOfficer = true
		}
	}
	if !foundOfficer {
		t.Fatalf("expected member-2 to be promoted to officer")
	}
}

func TestServiceApplicationFlowCanApprovePendingApplicant(t *testing.T) {
	svc := guild.New()

	created, err := svc.Create("Knights", "leader-1", "officer-1")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}
	if err := svc.SetRole(created.ID, "officer-1", guild.RoleOfficer); err != nil {
		t.Fatalf("promote officer: %v", err)
	}

	application, err := svc.Apply(created.ID, "applicant-1")
	if err != nil {
		t.Fatalf("apply to guild: %v", err)
	}
	if application.Status != guild.ApplicationStatusPending {
		t.Fatalf("expected pending application status, got %+v", application)
	}

	pending := svc.PendingApplications(created.ID)
	if len(pending) != 1 || pending[0].ID != application.ID {
		t.Fatalf("expected one pending application, got %+v", pending)
	}

	updated, err := svc.ApproveApplication(application.ID, "officer-1")
	if err != nil {
		t.Fatalf("approve application: %v", err)
	}
	if len(updated.Members) != 3 {
		t.Fatalf("expected approved applicant to join guild, got %+v", updated)
	}
	if pending := svc.PendingApplications(created.ID); len(pending) != 0 {
		t.Fatalf("expected approved application to clear pending list, got %+v", pending)
	}
}

func TestServiceApplicationFlowRequiresGuildPermission(t *testing.T) {
	svc := guild.New()

	created, err := svc.Create("Knights", "leader-1", "member-1")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}
	application, err := svc.Apply(created.ID, "applicant-1")
	if err != nil {
		t.Fatalf("apply to guild: %v", err)
	}

	if _, err := svc.ApproveApplication(application.ID, "member-1"); err != guild.ErrGuildPermissionDenied {
		t.Fatalf("expected member approval to fail with ErrGuildPermissionDenied, got %v", err)
	}
	if err := svc.RejectApplication(application.ID, "leader-1"); err != nil {
		t.Fatalf("reject application: %v", err)
	}
	if _, err := svc.ApproveApplication(application.ID, "leader-1"); err != guild.ErrGuildApplicationNotPending {
		t.Fatalf("expected rejected application not to be approved again, got %v", err)
	}
}

func TestServiceRoleChangeRequiresLeaderPermission(t *testing.T) {
	svc := guild.New()

	created, err := svc.Create("Knights", "leader-1", "officer-1", "member-1")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}
	if err := svc.SetRole(created.ID, "officer-1", guild.RoleOfficer); err != nil {
		t.Fatalf("promote officer: %v", err)
	}

	if err := svc.SetRoleByActor(created.ID, "officer-1", "member-1", guild.RoleOfficer); err != guild.ErrGuildPermissionDenied {
		t.Fatalf("expected non-leader role change to fail, got %v", err)
	}
	if err := svc.SetRoleByActor(created.ID, "leader-1", "member-1", guild.RoleOfficer); err != nil {
		t.Fatalf("leader role change: %v", err)
	}

	snapshot, ok := svc.Guild(created.ID)
	if !ok {
		t.Fatalf("expected guild snapshot")
	}
	foundOfficer := false
	for _, member := range snapshot.Members {
		if member.PlayerID == "member-1" && member.Role == guild.RoleOfficer {
			foundOfficer = true
		}
	}
	if !foundOfficer {
		t.Fatalf("expected leader-authorized role change to persist, got %+v", snapshot)
	}
}

func TestServiceListMembersCanFilterByRole(t *testing.T) {
	svc := guild.New()

	created, err := svc.Create("Knights", "leader-1", "officer-1", "member-1")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}
	if err := svc.SetRole(created.ID, "officer-1", guild.RoleOfficer); err != nil {
		t.Fatalf("set officer role: %v", err)
	}

	members := svc.ListMembers(created.ID, guild.MemberQuery{Role: guild.RoleOfficer})
	if len(members) != 1 || members[0].PlayerID != "officer-1" {
		t.Fatalf("expected officer-only member view, got %+v", members)
	}
}

func TestServiceLogsGuildLifecycleChanges(t *testing.T) {
	svc := guild.New()

	created, err := svc.Create("Knights", "leader-1")
	if err != nil {
		t.Fatalf("create guild: %v", err)
	}
	if err := svc.AddMember(created.ID, "member-1"); err != nil {
		t.Fatalf("add guild member: %v", err)
	}
	if err := svc.SetRoleByActor(created.ID, "leader-1", "member-1", guild.RoleOfficer); err != nil {
		t.Fatalf("set role by actor: %v", err)
	}
	if err := svc.RemoveMember(created.ID, "member-1"); err != nil {
		t.Fatalf("remove guild member: %v", err)
	}

	logs := svc.Logs(created.ID, 10)
	if len(logs) < 4 {
		t.Fatalf("expected guild lifecycle logs, got %+v", logs)
	}
	if logs[0].Action != guild.LogActionMemberRemoved {
		t.Fatalf("expected latest log to be member removed, got %+v", logs[0])
	}
	foundRoleChanged := false
	for _, entry := range logs {
		if entry.Action == guild.LogActionRoleChanged && entry.TargetPlayerID == "member-1" {
			foundRoleChanged = true
		}
	}
	if !foundRoleChanged {
		t.Fatalf("expected role change log entry, got %+v", logs)
	}
}
