package mail_test

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/inventory"
	"github.com/QTTQ/nano-master/mail"
)

type flakyMailRepository struct{ calls int }

func (r *flakyMailRepository) Inbox(string) ([]mail.Message, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary load failure")
	}
	return []mail.Message{{ID: "mail-1", Subject: "restored"}}, nil
}

func (*flakyMailRepository) SaveInbox(string, []mail.Message) error { return nil }

func TestServiceRetriesInboxLoadAfterFailure(t *testing.T) {
	repo := &flakyMailRepository{}
	svc := mail.NewWithRepository(nil, nil, repo)
	if inbox := svc.Inbox("hero-retry"); len(inbox) != 0 {
		t.Fatalf("failed load exposed inbox: %+v", inbox)
	}
	if inbox := svc.Inbox("hero-retry"); len(inbox) != 1 || inbox[0].ID != "mail-1" {
		t.Fatalf("repository load was not retried: %+v", inbox)
	}
}

type mailStubRepository struct {
	inboxes        map[string][]mail.Message
	saved          map[string][]mail.Message
	templates      []mail.Template
	savedTemplates []mail.Template
}

func (r *mailStubRepository) Inbox(playerID string) ([]mail.Message, error) {
	inbox := r.inboxes[playerID]
	out := make([]mail.Message, 0, len(inbox))
	out = append(out, inbox...)
	return out, nil
}

func (r *mailStubRepository) SaveInbox(playerID string, inbox []mail.Message) error {
	if r.saved == nil {
		r.saved = map[string][]mail.Message{}
	}
	out := make([]mail.Message, 0, len(inbox))
	out = append(out, inbox...)
	r.saved[playerID] = out
	return nil
}

func (r *mailStubRepository) LoadTemplates() ([]mail.Template, error) {
	out := make([]mail.Template, 0, len(r.templates))
	out = append(out, r.templates...)
	return out, nil
}

func (r *mailStubRepository) SaveTemplates(templates []mail.Template) error {
	out := make([]mail.Template, 0, len(templates))
	out = append(out, templates...)
	r.savedTemplates = out
	return nil
}

func TestServiceSendReadAndClaimAttachments(t *testing.T) {
	inv := inventory.New()
	svc := mail.New(inv, nil)

	msg, err := svc.SendToPlayer("hero-1", mail.Message{
		Subject: "welcome",
		Body:    "starter pack",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 88},
		},
	})
	if err != nil {
		t.Fatalf("send mail: %v", err)
	}

	if err := svc.MarkRead("hero-1", msg.ID); err != nil {
		t.Fatalf("mark read: %v", err)
	}

	claimed, err := svc.ClaimAttachments("hero-1", msg.ID)
	if err != nil {
		t.Fatalf("claim attachments: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ItemID != "gold" || claimed[0].Quantity != 88 {
		t.Fatalf("unexpected claimed attachments: %+v", claimed)
	}
	if got := inv.Count("hero-1", "gold"); got != 88 {
		t.Fatalf("expected 88 gold in inventory, got %d", got)
	}

	inbox := svc.Inbox("hero-1")
	if len(inbox) != 1 {
		t.Fatalf("expected one inbox mail, got %d", len(inbox))
	}
	if inbox[0].ClaimedAt.IsZero() {
		t.Fatalf("expected claimed mail to record claimed time")
	}
}

func TestServiceCanLoadAndPersistInboxThroughRepository(t *testing.T) {
	repo := &mailStubRepository{
		inboxes: map[string][]mail.Message{
			"hero-repo": {
				{
					ID:      "mail-repo-1",
					Subject: "repo",
					Body:    "persisted",
					SentAt:  time.Unix(1, 0),
				},
			},
		},
	}
	svc := mail.NewWithRepository(nil, nil, repo)

	inbox := svc.Inbox("hero-repo")
	if len(inbox) != 1 || inbox[0].ID != "mail-repo-1" {
		t.Fatalf("expected repository inbox to load, got %+v", inbox)
	}

	if err := svc.MarkRead("hero-repo", "mail-repo-1"); err != nil {
		t.Fatalf("mark read via repository-backed service: %v", err)
	}

	savedInbox := repo.saved["hero-repo"]
	if len(savedInbox) != 1 || savedInbox[0].ReadAt.IsZero() {
		t.Fatalf("expected repository save with read timestamp, got %+v", savedInbox)
	}
}

func TestServiceCanDeleteClaimedOrEmptyMail(t *testing.T) {
	svc := mail.New(inventory.New(), nil)

	withAttachment, err := svc.SendToPlayer("hero-delete", mail.Message{
		Subject: "attachment",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 5},
		},
	})
	if err != nil {
		t.Fatalf("send attachment mail: %v", err)
	}
	if err := svc.Delete("hero-delete", withAttachment.ID); err != mail.ErrMailHasUnclaimedAttachments {
		t.Fatalf("expected delete with unclaimed attachments to fail, got %v", err)
	}
	if _, err := svc.ClaimAttachments("hero-delete", withAttachment.ID); err != nil {
		t.Fatalf("claim attachments before delete: %v", err)
	}
	if err := svc.Delete("hero-delete", withAttachment.ID); err != nil {
		t.Fatalf("delete claimed attachment mail: %v", err)
	}

	emptyMail, err := svc.SendToPlayer("hero-delete", mail.Message{Subject: "empty"})
	if err != nil {
		t.Fatalf("send empty mail: %v", err)
	}
	if err := svc.Delete("hero-delete", emptyMail.ID); err != nil {
		t.Fatalf("delete empty mail: %v", err)
	}
	if inbox := svc.Inbox("hero-delete"); len(inbox) != 0 {
		t.Fatalf("expected inbox to be empty after deletes, got %+v", inbox)
	}
}

func TestServiceCanExpireInboxAndKeepActiveMail(t *testing.T) {
	svc := mail.New(nil, nil)
	expired, err := svc.SendToPlayer("hero-expire", mail.Message{
		Subject:   "expired",
		ExpiresAt: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatalf("send expired mail: %v", err)
	}
	if _, err := svc.SendToPlayer("hero-expire", mail.Message{
		Subject:   "active",
		ExpiresAt: time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatalf("send active mail: %v", err)
	}

	expiredMails, err := svc.ExpireInbox("hero-expire", time.Now())
	if err != nil {
		t.Fatalf("expire inbox: %v", err)
	}
	if len(expiredMails) != 1 || expiredMails[0].ID != expired.ID {
		t.Fatalf("expected only expired mail to be removed, got %+v", expiredMails)
	}
	inbox := svc.Inbox("hero-expire")
	if len(inbox) != 1 || inbox[0].Subject != "active" {
		t.Fatalf("expected active mail to remain, got %+v", inbox)
	}
}

func TestServiceMarkAllReadMarksUnreadMailOnly(t *testing.T) {
	svc := mail.New(nil, nil)

	first, err := svc.SendToPlayer("hero-batch", mail.Message{Subject: "first"})
	if err != nil {
		t.Fatalf("send first mail: %v", err)
	}
	second, err := svc.SendToPlayer("hero-batch", mail.Message{Subject: "second"})
	if err != nil {
		t.Fatalf("send second mail: %v", err)
	}
	if err := svc.MarkRead("hero-batch", first.ID); err != nil {
		t.Fatalf("mark first read: %v", err)
	}

	updated, err := svc.MarkAllRead("hero-batch")
	if err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	if updated != 1 {
		t.Fatalf("expected only one unread mail to be updated, got %d", updated)
	}
	inbox := svc.Inbox("hero-batch")
	if len(inbox) != 2 || inbox[0].ReadAt.IsZero() || inbox[1].ReadAt.IsZero() {
		t.Fatalf("expected all mails to be marked read, got %+v", inbox)
	}
	if inbox[1].ID != second.ID {
		t.Fatalf("expected second mail to remain in inbox order, got %+v", inbox)
	}
}

func TestServiceCanSendTemplateMailToPlayer(t *testing.T) {
	svc := mail.New(nil, nil)

	msg, err := svc.SendTemplateToPlayer("hero-template", mail.Template{
		ID:              "welcome",
		SubjectTemplate: "welcome {{name}}",
		BodyTemplate:    "you received {{count}} coins",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 10},
		},
		ExpiresAfter: time.Hour,
	}, mail.TemplateData{
		"name":  "Alice",
		"count": "10",
	})
	if err != nil {
		t.Fatalf("send template mail: %v", err)
	}
	if msg.TemplateID != "welcome" {
		t.Fatalf("expected template id to be preserved, got %+v", msg)
	}
	if msg.Subject != "welcome Alice" || msg.Body != "you received 10 coins" {
		t.Fatalf("expected rendered template fields, got %+v", msg)
	}
	if msg.ExpiresAt.IsZero() || !msg.ExpiresAt.After(msg.SentAt) {
		t.Fatalf("expected template mail to set expires at after sent at, got %+v", msg)
	}
}

func TestServiceCanLoadPersistAndSendStoredTemplateThroughRepository(t *testing.T) {
	repo := &mailStubRepository{
		templates: []mail.Template{
			{
				ID:              "welcome",
				SubjectTemplate: "hello {{name}}",
				BodyTemplate:    "gift {{count}}",
				Attachments: []inventory.ItemStack{
					{ItemID: "gold", Quantity: 10},
				},
			},
		},
	}
	svc := mail.NewWithRepository(nil, nil, repo)

	template, ok := svc.GetTemplate("welcome")
	if !ok || template.SubjectTemplate != "hello {{name}}" {
		t.Fatalf("expected stored template to load from repository, got %+v", template)
	}

	msg, err := svc.SendTemplateByID("hero-template-repo", "welcome", mail.TemplateData{
		"name":  "Alice",
		"count": "10",
	})
	if err != nil {
		t.Fatalf("send stored template mail: %v", err)
	}
	if msg.TemplateID != "welcome" || msg.Subject != "hello Alice" || msg.Body != "gift 10" {
		t.Fatalf("expected stored template mail to render fields, got %+v", msg)
	}

	if err := svc.SetTemplate(mail.Template{
		ID:              "compensation",
		SubjectTemplate: "comp {{name}}",
		BodyTemplate:    "items {{count}}",
	}); err != nil {
		t.Fatalf("set stored template: %v", err)
	}
	if len(repo.savedTemplates) != 2 {
		t.Fatalf("expected repository template catalog save, got %+v", repo.savedTemplates)
	}

	deleted := svc.DeleteTemplate("welcome")
	if !deleted {
		t.Fatalf("expected template delete to succeed")
	}
	if _, ok := svc.GetTemplate("welcome"); ok {
		t.Fatalf("expected deleted template to disappear")
	}
}

func TestServiceCanBatchSendMailToMultiplePlayers(t *testing.T) {
	svc := mail.New(nil, nil)

	sent, err := svc.SendBatchToPlayers([]string{"hero-a", "hero-b", "hero-a"}, mail.Message{
		Subject: "batch",
		Body:    "notice",
	})
	if err != nil {
		t.Fatalf("send batch mail: %v", err)
	}
	if len(sent) != 2 {
		t.Fatalf("expected duplicate players to be deduplicated, got %+v", sent)
	}
	if sent[0].ID == sent[1].ID {
		t.Fatalf("expected each batch mail to get its own message id, got %+v", sent)
	}

	inboxA := svc.Inbox("hero-a")
	inboxB := svc.Inbox("hero-b")
	if len(inboxA) != 1 || inboxA[0].Subject != "batch" {
		t.Fatalf("expected hero-a inbox to receive batch mail, got %+v", inboxA)
	}
	if len(inboxB) != 1 || inboxB[0].Subject != "batch" {
		t.Fatalf("expected hero-b inbox to receive batch mail, got %+v", inboxB)
	}
}

func TestServiceListCanFilterUnreadAndClaimableMail(t *testing.T) {
	inv := inventory.New()
	svc := mail.New(inv, nil)

	first, err := svc.SendToPlayer("hero-query", mail.Message{
		Subject: "first",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("send first mail: %v", err)
	}
	second, err := svc.SendToPlayer("hero-query", mail.Message{Subject: "second"})
	if err != nil {
		t.Fatalf("send second mail: %v", err)
	}
	third, err := svc.SendToPlayer("hero-query", mail.Message{
		Subject: "third",
		Attachments: []inventory.ItemStack{
			{ItemID: "gem", Quantity: 2},
		},
	})
	if err != nil {
		t.Fatalf("send third mail: %v", err)
	}
	if err := svc.MarkRead("hero-query", second.ID); err != nil {
		t.Fatalf("mark second read: %v", err)
	}
	if _, err := svc.ClaimAttachments("hero-query", third.ID); err != nil {
		t.Fatalf("claim third attachments: %v", err)
	}

	filtered := svc.List("hero-query", mail.InboxQuery{
		UnreadOnly:         true,
		HasAttachmentsOnly: true,
		UnclaimedOnly:      true,
	})
	if len(filtered) != 1 || filtered[0].ID != first.ID {
		t.Fatalf("expected only first mail to match query, got %+v", filtered)
	}
}

func TestServiceClaimAllAttachmentsAggregatesAcrossInbox(t *testing.T) {
	inv := inventory.New()
	svc := mail.New(inv, nil)

	if _, err := svc.SendToPlayer("hero-claim-all", mail.Message{
		Subject: "one",
		Attachments: []inventory.ItemStack{
			{ItemID: "gold", Quantity: 5},
		},
	}); err != nil {
		t.Fatalf("send first mail: %v", err)
	}
	if _, err := svc.SendToPlayer("hero-claim-all", mail.Message{
		Subject: "two",
		Attachments: []inventory.ItemStack{
			{ItemID: "gem", Quantity: 2},
		},
	}); err != nil {
		t.Fatalf("send second mail: %v", err)
	}
	if _, err := svc.SendToPlayer("hero-claim-all", mail.Message{Subject: "empty"}); err != nil {
		t.Fatalf("send empty mail: %v", err)
	}

	result, err := svc.ClaimAllAttachments("hero-claim-all")
	if err != nil {
		t.Fatalf("claim all attachments: %v", err)
	}
	if len(result.MailIDs) != 2 {
		t.Fatalf("expected two claimed mail ids, got %+v", result)
	}
	if got := inv.Count("hero-claim-all", "gold"); got != 5 {
		t.Fatalf("expected gold granted by claim all, got %d", got)
	}
	if got := inv.Count("hero-claim-all", "gem"); got != 2 {
		t.Fatalf("expected gem granted by claim all, got %d", got)
	}
	inbox := svc.Inbox("hero-claim-all")
	if inbox[0].ClaimedAt.IsZero() || inbox[1].ClaimedAt.IsZero() {
		t.Fatalf("expected mails with attachments to be marked claimed, got %+v", inbox)
	}
}
