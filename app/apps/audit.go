package apps

import (
	"context"

	database "fullstack-orm"

	"luna-dashboard/app/models"
)

// What the history of a project's people records.
const (
	AuditMemberSet     = "member.set"          // subject: email, detail: role
	AuditMemberRemoved = "member.removed"      // subject: email
	AuditMemberLeft    = "member.left"         //
	AuditInvited       = "invitation.sent"     // subject: email, detail: role
	AuditInviteLink    = "invitation.link"     // subject: email (a new link, by letter or by hand)
	AuditInviteRevoked = "invitation.revoked"  // subject: email
	AuditInviteTaken   = "invitation.accepted" //
	AuditHandedOver    = "project.handed"      // subject: the new owner's email
	AuditTeamAdded     = "team.added"          // subject: the team's name
	AuditTeamRemoved   = "team.removed"        // subject: the team's name
)

// Audit writes a record of the project's history. It never fails what
// was done: a record that cannot be written is logged.
func (s *Service) Audit(ctx context.Context, a *models.Application, by int64, action, subject, detail string) {
	repo, err := database.Repo[models.AuditRecord](s.app)
	if err != nil {
		s.app.Log.Error("the project's history", "error", err)
		return
	}
	rec := &models.AuditRecord{ApplicationID: a.ID, Action: action, Subject: cut(subject, 254), Detail: cut(detail, 100)}
	if by > 0 {
		rec.UserID = &by
		if users, err := database.Repo[models.User](s.app); err == nil {
			if u, err := users.Find(ctx, by); err == nil {
				rec.Actor = u.Email
			}
		}
	}
	if err := repo.Create(ctx, rec); err != nil {
		s.app.Log.Error("the project's history", "app", a.PublicID, "action", action, "error", err)
	}
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// AuditOf lists the latest records of the project's history, newest first.
func (s *Service) AuditOf(ctx context.Context, a *models.Application, limit int) ([]models.AuditRecord, error) {
	repo, err := database.Repo[models.AuditRecord](s.app)
	if err != nil {
		return nil, err
	}
	return repo.Where("application_id", "=", a.ID).OrderByDesc("id").Limit(limit).Get(ctx)
}
