package users

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	database "fullstack-orm"
	"orm"
	sqlstore "passport-session-sql"
	"passport/passwordhash"

	"luna-dashboard/app/models"
)

// A link to set a new password lives for ResetTTL and works once; an
// account gets ResetLimit of them in ResetWindow (so that nobody fills a
// developer's mailbox by asking for them).
const (
	ResetTTL    = time.Hour
	ResetLimit  = 3
	ResetWindow = time.Hour
)

// ErrResetInvalid: the link is unknown, used or too old.
var ErrResetInvalid = errors.New("the link is no longer valid")

func resetHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// RequestReset makes a link's token for the account with the email. It
// returns "" with no error when there is nothing to send: no such account,
// or it has asked too often — the caller tells the asker the same thing
// either way, so that the form does not say whose emails are registered.
func (s *Service) RequestReset(ctx context.Context, email, ip string) (string, *models.User, error) {
	u, err := s.ByEmail(ctx, email)
	if errors.Is(err, orm.ErrNotFound) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	repo, err := database.Repo[models.PasswordReset](s.app)
	if err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	// Old links are of no use to anyone.
	if _, err := repo.Where("expires_at", "<", now.Add(-24*time.Hour)).Delete(ctx); err != nil {
		return "", nil, err
	}
	recent, err := repo.Where("user_id", "=", u.ID).Where("created_at", ">", now.Add(-ResetWindow)).Count(ctx)
	if err != nil {
		return "", nil, err
	}
	if recent >= ResetLimit {
		return "", u, nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	if err := repo.Create(ctx, &models.PasswordReset{UserID: u.ID, Hash: resetHash(token), IP: ip, ExpiresAt: now.Add(ResetTTL)}); err != nil {
		return "", nil, err
	}
	return token, u, nil
}

// reset finds the link of a token that still works.
func (s *Service) reset(ctx context.Context, token string) (*orm.Repository[models.PasswordReset], *models.PasswordReset, error) {
	repo, err := database.Repo[models.PasswordReset](s.app)
	if err != nil {
		return nil, nil, err
	}
	if token = strings.TrimSpace(token); len(token) < 20 || len(token) > 100 {
		return nil, nil, ErrResetInvalid
	}
	pr, err := repo.Where("hash", "=", resetHash(token)).First(ctx)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, nil, ErrResetInvalid
	}
	if err != nil {
		return nil, nil, err
	}
	if pr.UsedAt != nil || !time.Now().Before(pr.ExpiresAt) {
		return nil, nil, ErrResetInvalid
	}
	return repo, pr, nil
}

// ResetValid reports whether a link's token still works (ErrResetInvalid).
func (s *Service) ResetValid(ctx context.Context, token string) error {
	_, _, err := s.reset(ctx, token)
	return err
}

// ResetPassword sets a new password by a link's token. The link and the
// account's other links stop working, and so does every sign-in the
// account had: whoever knew the old password is out.
func (s *Service) ResetPassword(ctx context.Context, token, password string) (*models.User, error) {
	repo, pr, err := s.reset(ctx, token)
	if err != nil {
		return nil, err
	}
	users, err := s.repo()
	if err != nil {
		return nil, err
	}
	u, err := users.Find(ctx, pr.UserID)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, ErrResetInvalid
	}
	if err != nil {
		return nil, err
	}
	hash, err := passwordhash.Hash(password)
	if err != nil {
		return nil, err
	}
	// The link is spent first: of two requests with one link only one
	// changes the password.
	now := time.Now().UTC()
	n, err := repo.Where("id", "=", pr.ID).WhereNull("used_at").Update(ctx, map[string]any{"used_at": now})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrResetInvalid
	}
	u.Password = hash
	if err := users.Update(ctx, u); err != nil {
		return nil, err
	}
	if _, err := repo.Where("user_id", "=", u.ID).WhereNull("used_at").Delete(ctx); err != nil {
		return nil, err
	}
	return u, s.SignOutEverywhere(ctx, u.ID)
}

// SignOutEverywhere ends every session and refresh token of an account.
func (s *Service) SignOutEverywhere(ctx context.Context, id int64) error {
	exec, err := database.Exec(s.app)
	if err != nil {
		return err
	}
	// The stores keep the identity as JSON; the id in it is a quoted string.
	mine := `%"provider_user_id":"` + strconv.FormatInt(id, 10) + `"%`
	for _, table := range []string{sqlstore.DefaultSessionsTable, sqlstore.DefaultRefreshTable} {
		if _, err := exec.Delete(ctx, orm.NewQuery(table).Where("identity", "LIKE", mine)); err != nil {
			return err
		}
	}
	return nil
}
