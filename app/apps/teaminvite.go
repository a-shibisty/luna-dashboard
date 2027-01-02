package apps

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"
	"time"

	database "fullstack-orm"
	"orm"

	"luna-dashboard/app/models"
)

// Invitations to a team work as a project's do (invite.go): a link for a
// week whose token is kept as its hash, for one email, and nothing is
// given before the person accepts. A team's invitation is dead once its
// sender could no longer give what it offers.

func (s *Service) teamInvitesRepo() (*orm.Repository[models.TeamInvitation], error) {
	return database.Repo[models.TeamInvitation](s.app)
}

// teamMayGive reports whether someone with byRole gives the role.
func teamMayGive(byRole, role string) bool {
	return byRole == TeamOwner || (byRole == TeamAdmin && role == TeamMember)
}

func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// InviteToTeam offers a membership of the team to an email without an
// account and returns the token of the letter's link. The same email
// again replaces the invitation.
func (s *Service) InviteToTeam(ctx context.Context, t *models.Team, by int64, byRole, email, role, projectRole string) (string, error) {
	if byRole != TeamOwner && byRole != TeamAdmin {
		return "", ErrNotFound
	}
	if role != TeamOwner && role != TeamAdmin && role != TeamMember {
		return "", &MemberError{Field: "role", Message: "Pick a role."}
	}
	if role != TeamMember {
		projectRole = "admin"
	} else if _, ok := RoleOf(projectRole); !ok {
		return "", &MemberError{Field: "project_role", Message: "Pick a role."}
	}
	if !teamMayGive(byRole, role) {
		return "", &MemberError{Field: "role", Message: "Only an owner of the team makes owners and admins."}
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 {
		return "", &MemberError{Field: "email", Message: "This does not look like an email."}
	}
	repo, err := s.teamInvitesRepo()
	if err != nil {
		return "", err
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	expires := time.Now().UTC().Add(InviteTTL)
	cur, err := repo.Where("team_id", "=", t.ID).Where("email", "=", email).First(ctx)
	switch {
	case err == nil:
		cur.Role, cur.ProjectRole, cur.Hash, cur.ExpiresAt, cur.InvitedBy = role, projectRole, inviteHash(token), expires, by
		return token, repo.Update(ctx, cur)
	case !errors.Is(err, orm.ErrNotFound):
		return "", err
	}
	n, err := repo.Where("team_id", "=", t.ID).Count(ctx)
	if err != nil {
		return "", err
	}
	if n >= MaxInvitations {
		return "", &MemberError{Field: "email", Message: "Too many invitations wait for an answer: take some back first."}
	}
	return token, repo.Create(ctx, &models.TeamInvitation{TeamID: t.ID, Email: email, Role: role, ProjectRole: projectRole, Hash: inviteHash(token), ExpiresAt: expires, InvitedBy: by})
}

// TeamInvitationRow is an invitation to a team that waits.
type TeamInvitationRow struct {
	models.TeamInvitation
	Expired bool
}

// TeamInvitations lists the team's invitations, the newest first.
func (s *Service) TeamInvitations(ctx context.Context, t *models.Team) ([]TeamInvitationRow, error) {
	repo, err := s.teamInvitesRepo()
	if err != nil {
		return nil, err
	}
	list, err := repo.Where("team_id", "=", t.ID).OrderByDesc("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]TeamInvitationRow, 0, len(list))
	for _, i := range list {
		out = append(out, TeamInvitationRow{TeamInvitation: i, Expired: !i.ExpiresAt.After(now)})
	}
	return out, nil
}

func (s *Service) teamInvitation(ctx context.Context, t *models.Team, byRole string, id int64) (*models.TeamInvitation, error) {
	repo, err := s.teamInvitesRepo()
	if err != nil {
		return nil, err
	}
	i, err := repo.Where("team_id", "=", t.ID).Where("id", "=", id).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if byRole != TeamOwner && byRole != TeamAdmin {
		return nil, ErrNotFound
	}
	if !teamMayGive(byRole, i.Role) {
		return nil, &MemberError{Field: "member", Message: "Only an owner of the team changes its owners and admins."}
	}
	return i, nil
}

// RevokeTeamInvitation takes an invitation to the team back.
func (s *Service) RevokeTeamInvitation(ctx context.Context, t *models.Team, byRole string, id int64) error {
	i, err := s.teamInvitation(ctx, t, byRole, id)
	if err != nil {
		return err
	}
	repo, err := s.teamInvitesRepo()
	if err != nil {
		return err
	}
	return repo.Delete(ctx, i.ID)
}

// RenewTeamInvitation gives the invitation a new link for another week.
func (s *Service) RenewTeamInvitation(ctx context.Context, t *models.Team, by int64, byRole string, id int64) (token, email string, err error) {
	i, err := s.teamInvitation(ctx, t, byRole, id)
	if err != nil {
		return "", "", err
	}
	repo, err := s.teamInvitesRepo()
	if err != nil {
		return "", "", err
	}
	if token, err = newToken(); err != nil {
		return "", "", err
	}
	i.Hash, i.ExpiresAt, i.InvitedBy = inviteHash(token), time.Now().UTC().Add(InviteTTL), by
	return token, i.Email, repo.Update(ctx, i)
}

// TeamOffer is what a team invitation's link leads to.
type TeamOffer struct {
	Invitation *models.TeamInvitation
	Team       *models.Team
	Inviter    string
}

// TeamOffer finds the team invitation of a link's token; ErrNotFound for
// no such link, one past its week, or one whose sender is no longer in
// the team with the right to give what it offers.
func (s *Service) TeamOffer(ctx context.Context, token string) (*TeamOffer, error) {
	repo, err := s.teamInvitesRepo()
	if err != nil {
		return nil, err
	}
	i, err := repo.Where("hash", "=", inviteHash(token)).First(ctx)
	if errors.Is(err, orm.ErrNotFound) || (err == nil && !i.ExpiresAt.After(time.Now())) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	teams, err := s.teamsRepo()
	if err != nil {
		return nil, err
	}
	t, err := teams.Find(ctx, i.TeamID)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sender, err := s.teamMember(ctx, i.InvitedBy, t.ID)
	if err != nil {
		return nil, err
	}
	if sender == nil || !teamMayGive(sender.Role, i.Role) {
		return nil, ErrNotFound
	}
	o := &TeamOffer{Invitation: i, Team: t}
	if users, err := database.Repo[models.User](s.app); err == nil {
		if u, err := users.Find(ctx, i.InvitedBy); err == nil {
			o.Inviter = u.Name
			if o.Inviter == "" {
				o.Inviter = u.Email
			}
		}
	}
	return o, nil
}

// AcceptTeam makes the signed-in account, whose email is the invited one,
// a member of the team; the invitation is used up. Someone in the team
// already keeps a higher role.
func (s *Service) AcceptTeam(ctx context.Context, token string, u *models.User) (*models.Team, error) {
	o, err := s.TeamOffer(ctx, token)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(u.Email), o.Invitation.Email) {
		return nil, ErrInviteEmail
	}
	tm, err := s.teamMembersRepo()
	if err != nil {
		return nil, err
	}
	invites, err := s.teamInvitesRepo()
	if err != nil {
		return nil, err
	}
	cur, err := s.teamMember(ctx, u.ID, o.Team.ID)
	if err != nil {
		return nil, err
	}
	rank := map[string]int{TeamOwner: 2, TeamAdmin: 1, TeamMember: 0}
	switch {
	case cur == nil:
		if err := tm.Create(ctx, &models.TeamMember{TeamID: o.Team.ID, UserID: u.ID, Role: o.Invitation.Role, ProjectRole: o.Invitation.ProjectRole}); err != nil {
			return nil, err
		}
	case rank[o.Invitation.Role] > rank[cur.Role]:
		cur.Role, cur.ProjectRole = o.Invitation.Role, o.Invitation.ProjectRole
		if err := tm.Update(ctx, cur); err != nil {
			return nil, err
		}
	}
	return o.Team, invites.Delete(ctx, o.Invitation.ID)
}
