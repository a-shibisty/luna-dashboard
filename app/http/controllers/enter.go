package controllers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	auth "fullstack-passport"
	"fullstack/web"
	"passport/httpauth"

	"luna-dashboard/app/admin"
)

// Enter gives Luna Admin a code to open the developer's dashboard with
// (see admin.Service.Enter).
func (h Admin) Enter(c *web.Ctx) error {
	svc, call, err := h.call(c)
	if err != nil {
		return err
	}
	id, err := developerID(c)
	if err != nil {
		return err
	}
	e, err := svc.Enter(c.Context(), call.actor, call.token, id)
	if err != nil {
		return adminError(err)
	}
	return c.JSON(http.StatusOK, e)
}

// Leave ends the session of a closed window.
func (h Admin) Leave(c *web.Ctx) error {
	svc, call, err := h.call(c)
	if err != nil {
		return err
	}
	if err := svc.Leave(c.Context(), call.token, c.Param("entry")); err != nil {
		return err
	}
	return c.NoContent()
}

// Entrance takes the code from the app's window (a form POST, so that it
// is in no address and no log) and starts the session. No CSRF token: the
// one-use code is what the request has to know.
func (h Admin) Entrance(au *auth.Auth) func(*web.Ctx) error {
	return func(c *web.Ctx) error {
		c.R.Body = http.MaxBytesReader(c.W, c.R.Body, 4<<10)
		if err := c.R.ParseForm(); err != nil {
			return web.Error(http.StatusBadRequest, "Bad form.")
		}
		svc, err := h.svc()
		if err != nil {
			return err
		}
		id, err := svc.Redeem(c.Context(), c.R.PostForm.Get("code"))
		if errors.Is(err, admin.ErrInvalidGrant) {
			return web.Error(http.StatusForbidden, "This sign-in has expired. Open the account from Luna Admin again.")
		}
		if err != nil {
			return err
		}
		session, err := au.StartSession(c.Context(), id, svc.EnterTTL())
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		httpauth.SetSessionCookie(c.W, session, int(svc.EnterTTL()/time.Second))
		return c.Redirect(http.StatusSeeOther, "/pages")
	}
}

type enteredKey struct{}

// enteredBy is the email of the administrator who is in the developer's
// account in this request ("" for the developer).
func enteredBy(ctx context.Context) string {
	s, _ := ctx.Value(enteredKey{}).(string)
	return s
}

// Entered goes after auth.Web: a session started from Luna Admin goes on
// only while its administrator may have it, and without what would outlive
// it, or is the developer's own: keys, sign-ins, the profile and the
// password, the vault. Deleting a project is done in Luna Admin, where it
// is confirmed and logged.
func (h Admin) Entered(au *auth.Auth) web.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := httpauth.FromContext(r.Context())
			if !ok || !admin.IsEntry(id) {
				next.ServeHTTP(w, r)
				return
			}
			svc, err := h.svc()
			if err != nil {
				web.Fail(w, r, err)
				return
			}
			by, dev, err := svc.Entered(r.Context(), id)
			if errors.Is(err, admin.ErrNotAdmin) {
				if ck, cerr := r.Cookie(httpauth.CookieName); cerr == nil {
					_ = au.EndSession(r.Context(), ck.Value)
				}
				httpauth.ClearSessionCookie(w)
				if r.Method == http.MethodGet {
					http.Redirect(w, r, au.Config.LoginPath, http.StatusFound)
					return
				}
				web.Fail(w, r, web.Error(http.StatusUnauthorized, "Unauthenticated."))
				return
			}
			if err != nil {
				web.Fail(w, r, err)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), enteredKey{}, by.Email))
			if closedToEntry(r.Method, r.URL.Path) {
				web.Fail(w, r, web.Error(http.StatusForbidden, "Not available to an administrator signed in as the developer."))
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				h.App.Log.Info("admin: a change in a developer's account", "admin", by.Email, "developer", dev.Email, "method", r.Method, "path", r.URL.Path)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// closedToEntry are the pages and the changes an entered session has not.
func closedToEntry(method, path string) bool {
	if vaultPath(path) || strings.HasPrefix(path, "/studio/") || strings.HasPrefix(path, "/admin/") {
		return true
	}
	if path == "/settings/profile" && method != http.MethodGet {
		return true
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 3 || parts[0] != "apps" {
		return false
	}
	switch parts[2] {
	case "delete":
		return true
	case "keys": // making a key; revoking one is allowed
		return len(parts) != 5 || parts[4] != "revoke"
	}
	return false
}
