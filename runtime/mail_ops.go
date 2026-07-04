package runtime

import "github.com/QTTQ/nano-masterai/mail"

// SendMail 向指定玩家直接投递一封邮件。
func (r *Runtime) SendMail(playerID string, message mail.Message) (mail.Message, error) {
	return r.mail.SendToPlayer(playerID, message)
}

// SendTemplateMail 向指定玩家投递一封模板邮件。
func (r *Runtime) SendTemplateMail(playerID string, template mail.Template, data mail.TemplateData) (mail.Message, error) {
	return r.mail.SendTemplateToPlayer(playerID, template, data)
}

// SendTemplateMailByID 按模板 ID 向指定玩家投递一封模板邮件。
func (r *Runtime) SendTemplateMailByID(playerID, templateID string, data mail.TemplateData) (mail.Message, error) {
	return r.mail.SendTemplateByID(playerID, templateID, data)
}

// SendBatchMail 向多个玩家批量投递同一封邮件。
func (r *Runtime) SendBatchMail(playerIDs []string, message mail.Message) ([]mail.Message, error) {
	return r.mail.SendBatchToPlayers(playerIDs, message)
}
