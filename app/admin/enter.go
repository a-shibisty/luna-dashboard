package admin

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"orm"
	"passport"

	"luna-dashboard/app/models"
)

// Entering a developer's account ("Sign in as" in Luna Admin): the
// administrator sees the dashboard as the developer does, in a window of
// the app.
//
//  1. the app asks POST /admin/v1/developers/{id}/enter for a code (one
//     use, CodeTTL); this is written to the audit log;
//  2. its window posts the code to /admin/enter and gets a session cookie
//     of the developer's account. There is no refresh token: the session
//     ends after EnterTTL, whatever is done in it;
//  3. the app ends the session when the window is closed
//     (POST /admin/v1/entries/{entry}/end).
//
// The session's identity names the admin token it was started with, so
// every request checks (Entered) that the token still works and its
// account is still an administrator: signing Luna Admin out, blocking the
// administrator or taking the right away ends it at once. What such a
// session may not do is decided by the guard in controllers.

// entryProvider starts the provider of an entered session's identity:
// luna-admin:<the admin token's public id>:<the entry's id>.
const entryProvider = ClientID + ":"

type entryGrant struct {
	userID   int64
	provider string
	at       time.Time
}

// Entry is what the app gets to open the window with.
type Entry struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	ExpiresIn int       `json:"expires_in"` // of the session, in seconds
	Developer Developer `json:"developer"`
}

// EnterTTL is how long an entered session lives.
func (s *Service) EnterTTL() time.Duration { return s.cfg.EnterTTL }

// Enter makes a one-use code for a session in the developer's account.
// Another administrator's account can be entered too: the session cannot
// sign Luna Admin in, so it gives no second administrator token, and the
// audit log names the one who entered.
func (s *Service) Enter(ctx context.Context, by Actor, t *models.AdminToken, id int64) (Entry, error) {
	d, err := s.Developer(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if d.ID == by.User.ID {
		return Entry{}, &Refused{"This is your own account: open the dashboard in the browser."}
	}
	e := Entry{ID: newUUID(), Code: random(32), ExpiresIn: int(s.cfg.EnterTTL.Seconds()), Developer: d}
	var detail map[string]any
	if d.IsAdmin {
		detail = map[string]any{"administrator": true}
	}
	if err := s.log(ctx, by, "developer.enter", "developer", strconv.FormatInt(d.ID, 10), d.Email, detail); err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, g := range s.entries {
		if now.Sub(g.at) > s.cfg.CodeTTL {
			delete(s.entries, k)
		}
	}
	s.entries[hashOf(e.Code)] = entryGrant{userID: d.ID, provider: entryProvider + t.PublicID + ":" + e.ID, at: now}
	return e, nil
}

// Redeem turns a code into the identity to start the session with;
// ErrInvalidGrant when it is unknown, used or expired.
func (s *Service) Redeem(ctx context.Context, code string) (*passport.Identity, error) {
	s.mu.Lock()
	g, ok := s.entries[hashOf(code)]
	delete(s.entries, hashOf(code))
	s.mu.Unlock()
	if !ok || s.now().Sub(g.at) > s.cfg.CodeTTL {
		return nil, ErrInvalidGrant
	}
	id := &passport.Identity{Provider: g.provider, ProviderUserID: strconv.FormatInt(g.userID, 10)}
	_, u, err := s.Entered(ctx, id)
	if errors.Is(err, ErrNotAdmin) {
		return nil, ErrInvalidGrant
	}
	if err != nil {
		return nil, err
	}
	id.Email, id.Name = u.Email, u.Name
	return id, nil
}

// IsEntry reports whether the session was started from Luna Admin.
func IsEntry(id *passport.Identity) bool {
	return id != nil && strings.HasPrefix(id.Provider, entryProvider)
}

// Entered returns the administrator behind an entered session and the
// account it is in; ErrNotAdmin when the session may not go on.
func (s *Service) Entered(ctx context.Context, id *passport.Identity) (admin, developer *models.User, err error) {
	token, _, ok := strings.Cut(strings.TrimPrefix(id.Provider, entryProvider), ":")
	if !IsEntry(id) || !ok || !validUUID(token) {
		return nil, nil, ErrNotAdmin
	}
	repo, err := s.tokens()
	if err != nil {
		return nil, nil, err
	}
	t, err := repo.Where("public_id", "=", token).First(ctx)
	if errors.Is(err, orm.ErrNotFound) || err == nil && !t.Active(s.now().UTC()) {
		return nil, nil, ErrNotAdmin
	}
	if err != nil {
		return nil, nil, err
	}
	if admin, err = s.Administrator(ctx, t.UserID); err != nil {
		return nil, nil, err
	}
	users, err := s.users()
	if err != nil {
		return nil, nil, err
	}
	uid, _ := strconv.ParseInt(id.ProviderUserID, 10, 64)
	developer, err = users.Find(ctx, uid)
	if errors.Is(err, orm.ErrNotFound) {
		return nil, nil, ErrNotAdmin // deleted meanwhile
	}
	return admin, developer, err
}

// Leave ends an entered session of the calling app.
func (s *Service) Leave(ctx context.Context, t *models.AdminToken, entry string) error {
	db, err := s.sql()
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM passport_sessions WHERE identity::jsonb->>'provider' = $1", entryProvider+t.PublicID+":"+entry)
	return err
}
