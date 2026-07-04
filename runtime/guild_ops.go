package runtime

import "github.com/QTTQ/nano-masterai/guild"

// CreateGuild 创建一个基础公会。
func (r *Runtime) CreateGuild(name, leaderID string, memberIDs ...string) (guild.Guild, error) {
	return r.guild.Create(name, leaderID, memberIDs...)
}

// AddGuildMember 把一个成员直接加入公会。
func (r *Runtime) AddGuildMember(guildID, playerID string) error {
	return r.guild.AddMember(guildID, playerID)
}

// ApplyToGuild 让玩家提交一条待审批的入会申请。
func (r *Runtime) ApplyToGuild(guildID, playerID string) (guild.Application, error) {
	return r.guild.Apply(guildID, playerID)
}

// ApproveGuildApplication 审批通过一条公会入会申请。
func (r *Runtime) ApproveGuildApplication(applicationID, actorID string) (guild.Guild, error) {
	return r.guild.ApproveApplication(applicationID, actorID)
}

// RejectGuildApplication 拒绝一条公会入会申请。
func (r *Runtime) RejectGuildApplication(applicationID, actorID string) error {
	return r.guild.RejectApplication(applicationID, actorID)
}

// SetGuildRoleByActor 按操作者身份调整指定成员的公会职位。
func (r *Runtime) SetGuildRoleByActor(guildID, actorID, playerID string, role guild.Role) error {
	return r.guild.SetRoleByActor(guildID, actorID, playerID, role)
}
