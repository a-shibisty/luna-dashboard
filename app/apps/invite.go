package apps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"

	database "fullstack-orm"
	"orm"

	"luna-dashboard/app/models"
)

// InviteTTL is how long an invitation's link works.
const InviteTTL = 7 * 24 * time.Hour

// MaxInvitations is how many invitations a project may have waiting.
const MaxInvitations = 50

// ErrInviteEmail: the invitation is for another email than the account's.
var ErrInviteEmail = errors.New("the invitation is for another email")

func inviteHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Service) invitesRepo() (*orm.Repository[models.Invitation], error) {
	return database.Repo[models.Invitation](s.app)
}

// Invite offers a membership to an email without an account and returns
// the token of the letter's link (kept as its hash only). A second
// invitation to the same email replaces the first: its old link stops
// working. Nobody offers more than they have.
func (s *Service) Invite(ctx context.Context, a *models.Application, by int64, byAccess Access, email, roleKey string, grants map[string]Level, only map[string][]string) (string, error) {
	role, ok := RoleOf(roleKey)
	if !ok {
		return "", &MemberError{Field: "role", Message: "Pick a role."}
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 {
		return "", &MemberError{Field: "email", Message: "This does not look like an email."}
	}
	enc := EncodeGrantsOnly(role, grants, only)
	if !byAccess.Covers(MemberAccess(role.Key, enc)) {
		return "", &MemberError{Field: "role", Message: "You cannot give more than you have yourself."}
	}
	repo, err := s.invitesRepo()
	if err != nil {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := time.Now().UTC().Add(InviteTTL)
	cur, err := repo.Where("application_id", "=", a.ID).Where("email", "=", email).First(ctx)
	switch {
	case err == nil:
		cur.Role, cur.Grants, cur.Hash, cur.ExpiresAt, cur.InvitedBy = role.Key, enc, inviteHash(token), expires, by
		return token, repo.Update(ctx, cur)
	case !errors.Is(err, orm.ErrNotFound):
		return "", err
	}
	n, err := repo.Where("application_id", "=", a.ID).Count(ctx)
	if err != nil {
		return "", err
	}
	if n >= MaxInvitations {
		return "", &MemberError{Field: "email", Message: "Too many invitations wait for an answer: take some back first."}
	}
	return token, repo.Create(ctx, &models.Invitation{ApplicationID: a.ID, Email: email, Role: role.Key, Grants: enc, Hash: inviteHash(token), ExpiresAt: expires, InvitedBy: by})
}

// InvitationRow is an invitation that waits, as the Members page shows it.
type InvitationRow struct {
	models.Invitation
	Access  Access
	Expired bool
}

// Invitations lists the project's invitations, the newest first.
func (s *Service) Invitations(ctx context.Context, a *models.Application) ([]InvitationRow, error) {
	repo, err := s.invitesRepo()
	if err != nil {
		return nil, err
	}
	list, err := repo.Where("application_id", "=", a.ID).OrderByDesc("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]InvitationRow, 0, len(list))
	for _, i := range list {
		out = append(out, InvitationRow{Invitation: i, Access: MemberAccess(i.Role, i.Grants), Expired: !i.ExpiresAt.After(now)})
	}
	return out, nil
}

// invitation finds one of the project's invitations that by may touch:
// one that offers no more than by has.
func (s *Service) invitation(ctx context.Context, a *models.Application, byAccess Access, id int64) (*models.Invitation, error) {
	repo, err := s.invitesRepo()
	if err != nil {
		return nil, err
	}
	i, err := repo.Where("application_id", "=", a.ID).Where("id", "=", id).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !byAccess.Covers(MemberAccess(i.Role, i.Grants)) {
		return nil, &MemberError{Field: "member", Message: "This invitation offers more than you have: only someone with as much can change it."}
	}
	return i, nil
}

// RevokeInvitation takes an invitation back: its link stops working.
func (s *Service) RevokeInvitation(ctx context.Context, a *models.Application, byAccess Access, id int64) error {
	i, err := s.invitation(ctx, a, byAccess, id)
	if err != nil {
		return err
	}
	repo, err := s.invitesRepo()
	if err != nil {
		return err
	}
	return repo.Delete(ctx, i.ID)
}

// RenewInvitation gives an invitation a new link for another week (the
// old one stops working) and returns its token and email.
func (s *Service) RenewInvitation(ctx context.Context, a *models.Application, by int64, byAccess Access, id int64) (token, email string, err error) {
	i, err := s.invitation(ctx, a, byAccess, id)
	if err != nil {
		return "", "", err
	}
	return s.renew(ctx, i, by)
}

func (s *Service) renew(ctx context.Context, i *models.Invitation, by int64) (string, string, error) {
	repo, err := s.invitesRepo()
	if err != nil {
		return "", "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	i.Hash, i.ExpiresAt, i.InvitedBy = inviteHash(token), time.Now().UTC().Add(InviteTTL), by
	return token, i.Email, repo.Update(ctx, i)
}

// Offer is what a link's token leads to: the invitation and its project.
type Offer struct {
	Invitation  *models.Invitation
	Application *models.Application
	Access      Access
	Inviter     string // the name (or email) of who invited
}

// Offer finds the invitation of a link's token. ErrNotFound: no such
// link, it is past its week, or who sent it no longer has what it offers
// (an invitation gives nothing its sender could not give now).
func (s *Service) Offer(ctx context.Context, token string) (*Offer, error) {
	repo, err := s.invitesRepo()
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
	appsRepo, err := database.Repo[models.Application](s.app)
	if err != nil {
		return nil, err
	}
	a, err := appsRepo.Find(ctx, i.ApplicationID)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o := &Offer{Invitation: i, Application: a, Access: MemberAccess(i.Role, i.Grants)}
	sender, err := s.GiverAccess(ctx, i.InvitedBy, a)
	if err != nil {
		return nil, err
	}
	if !sender.Can(SecSettings, Manage) || !sender.Covers(o.Access) {
		return nil, ErrNotFound
	}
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

// Accept turns the invitation of a link into a membership of the signed-in
// account, whose email must be the invited one (the link alone is not
// enough: a forwarded letter does not let someone else in). The
// invitation is used up. Someone who is a member already keeps what they
// have if it is more.
func (s *Service) Accept(ctx context.Context, token string, u *models.User) (*models.Application, error) {
	o, err := s.Offer(ctx, token)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(u.Email), o.Invitation.Email) {
		return nil, ErrInviteEmail
	}
	invites, err := s.invitesRepo()
	if err != nil {
		return nil, err
	}
	if u.ID != o.Application.UserID { // the owner needs no membership
		repo, err := s.membersRepo()
		if err != nil {
			return nil, err
		}
		cur, err := repo.Where("application_id", "=", o.Application.ID).Where("user_id", "=", u.ID).First(ctx)
		switch {
		case errors.Is(err, orm.ErrNotFound):
			by := o.Invitation.InvitedBy
			if err := repo.Create(ctx, &models.Member{ApplicationID: o.Application.ID, UserID: u.ID, Role: o.Invitation.Role, Grants: o.Invitation.Grants, InvitedBy: &by}); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		case !MemberAccess(cur.Role, cur.Grants).Covers(o.Access):
			cur.Role, cur.Grants = o.Invitation.Role, o.Invitation.Grants
			if err := repo.Update(ctx, cur); err != nil {
				return nil, err
			}
		}
	}
	return o.Application, invites.Delete(ctx, o.Invitation.ID)
}
