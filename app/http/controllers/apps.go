package controllers

import (
	"context"
	"errors"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/pagesapi"
	"net/http"
	"strings"
	"time"

	"fullstack"
	auth "fullstack-passport"
	"fullstack-validation"
	"fullstack/web"
	"luna-keys"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/models"
)

// Apps serves the developer's applications and their keys.
type Apps struct{ App *fullstack.App }

type appForm struct {
	Name             string `form:"name" validate:"required,max=100"`
	PasswordResetURL string `form:"password_reset_url" validate:"omitempty,url,max=2048"`
}

type keyForm struct {
	Name    string   `form:"name" validate:"max=100"`
	Kind    string   `form:"kind" validate:"required,oneof=server browser"`
	Scopes  []string `form:"scopes"`
	Origins string   `form:"origins" validate:"max=4000"`
	IPs     string   `form:"ips" validate:"max=4000"`
}

func (h Apps) svc() (*apps.Service, error) { return fullstack.Make[*apps.Service](h.App) }

func userID(c *web.Ctx) (int64, error) {
	u, ok := auth.User(c)
	if !ok {
		return 0, web.Error(http.StatusUnauthorized, "Log in first.")
	}
	return apps.UserID(u.ProviderUserID)
}

// current loads the application of the {app} parameter for the logged-in
// developer; someone else's application is a 404.
func (h Apps) current(c *web.Ctx) (*apps.Service, *models.Application, error) {
	svc, err := h.svc()
	if err != nil {
		return nil, nil, err
	}
	uid, err := userID(c)
	if err != nil {
		return nil, nil, err
	}
	// What the address needs of the project (access.go): a section at a
	// level, any access at all, or the owner alone. A project one has no
	// such access to is not there.
	n := NeedOf(c.R, c.Param("path"))
	var a *models.Application
	if n.Owner || n.Any {
		var acc apps.Access
		a, acc, err = svc.AppAny(c.Context(), uid, c.Param("app"))
		if err == nil && n.Owner && !acc.Owner {
			err = apps.ErrNotFound
		}
	} else {
		var acc apps.Access
		a, acc, err = svc.AppFor(c.Context(), uid, c.Param("app"), n.Section, n.Level)
		// A section open for some of its things only: a forwarded call
		// cannot be told apart by thing here, so none passes (the
		// dashboard's own pages, which can tell, are the way). That is Pages'
		// data. Files', Forms' and Scripting's calls name their folder,
		// file, form or script: Files.API, Forms.current and Scripts.current
		// decide them one by one.
		if err == nil && n.Proxy && n.Section == apps.SecPages && acc.Narrowed(n.Section) {
			c.W.Header().Set("X-Luna-Denied", "scope")
			return nil, nil, web.ErrNotFound
		}
		// A forwarded call (the page editor's) refused to someone who is in
		// the project says what it lacked, so that the editor can tell why
		// nothing was saved. Someone outside the project learns nothing.
		if errors.Is(err, apps.ErrNotFound) && n.Proxy {
			if _, _, aerr := svc.AppAny(c.Context(), uid, c.Param("app")); aerr == nil {
				c.W.Header().Set("X-Luna-Denied", n.Level.String())
			}
		}
	}
	if errors.Is(err, apps.ErrNotFound) {
		return nil, nil, web.ErrNotFound
	}
	return svc, a, err
}

func fieldErrors(err error) (validation.Errors, bool) {
	if errs, ok := validation.ErrorsOf(err); ok {
		return errs, true
	}
	var fe *apps.FieldError
	if errors.As(err, &fe) {
		return validation.Errors{fe.Field: {fe.Message}}, true
	}
	return nil, false
}

// Index lists the applications with a form for a new one.
func (h Apps) Index(c *web.Ctx) error { return h.index(c, 200, nil, appForm{}) }

func (h Apps) index(c *web.Ctx, status int, errs validation.Errors, in appForm) error {
	svc, err := h.svc()
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	list, err := svc.AppsOf(c.Context(), uid)
	if err != nil {
		return err
	}
	return c.HTML(status, "pages/apps/index", page(h.App, c, map[string]any{"Apps": list, "Errors": errs, "Form": in}))
}

// Create makes an application and opens it.
func (h Apps) Create(c *web.Ctx) error {
	var in appForm
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := fieldErrors(err); ok {
			return h.index(c, 422, errs, in)
		}
		return err
	}
	svc, err := h.svc()
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	a, err := svc.CreateApp(c.Context(), uid, apps.AppInput{Name: in.Name, PasswordResetURL: in.PasswordResetURL})
	if errs, ok := fieldErrors(err); ok {
		return h.index(c, 422, errs, in)
	}
	if err != nil {
		return err
	}
	h.preset(c, a)
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID)
}

// preset gives a new project what every site starts with: its home, a
// page at "/" (luna-pages never deletes the page at "/"). Best effort: a
// project is made also when luna-pages is away — the page editor makes the
// first page of an empty site itself.
func (h Apps) preset(c *web.Ctx, a *models.Application) {
	cl, err := fullstack.Make[*pagesapi.Client](h.App)
	if err != nil || !cl.Configured() {
		return
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	slug := "/"
	if _, err := cl.PutPage(ctx, a.PublicID, newID(), pagesapi.PageWrite{Name: locale.Detect(c.R).T("Home"), Slug: &slug}); err != nil {
		h.App.Log.Warn("apps: the new project's home page", "app", a.PublicID, "error", err)
	}
}

// Show is an application: its settings and keys.
func (h Apps) Show(c *web.Ctx) error {
	svc, a, err := h.current(c)
	if err != nil {
		return err
	}
	return h.show(c, svc, a, 200, nil, appForm{Name: a.Name, PasswordResetURL: a.PasswordResetURL})
}

func (h Apps) show(c *web.Ctx, svc *apps.Service, a *models.Application, status int, errs validation.Errors, in appForm) error {
	list, err := svc.KeysOf(c.Context(), a)
	if err != nil {
		return err
	}
	return c.HTML(status, "pages/apps/show", page(h.App, c, map[string]any{"Application": a, "Keys": list, "Errors": errs, "Form": in}))
}

// Update saves an application's settings.
func (h Apps) Update(c *web.Ctx) error {
	svc, a, err := h.current(c)
	if err != nil {
		return err
	}
	var in appForm
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := fieldErrors(err); ok {
			return h.show(c, svc, a, 422, errs, in)
		}
		return err
	}
	err = svc.UpdateApp(c.Context(), a, apps.AppInput{Name: in.Name, PasswordResetURL: in.PasswordResetURL})
	if errs, ok := fieldErrors(err); ok {
		return h.show(c, svc, a, 422, errs, in)
	}
	if err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID)
}

// Delete deletes an application and its keys.
func (h Apps) Delete(c *web.Ctx) error {
	svc, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := svc.DeleteApp(c.Context(), a); err != nil {
		return err
	}
	DeleteAppVaults(h.App, c, a.PublicID)
	DeleteAppScripts(h.App, c, a.PublicID)
	return c.Redirect(http.StatusSeeOther, "/apps")
}

// NewKey is the form for a key.
func (h Apps) NewKey(c *web.Ctx) error {
	_, a, err := h.current(c)
	if err != nil {
		return err
	}
	return h.newKey(c, a, 200, nil, keyForm{Kind: string(keys.Server), Scopes: []string{string(keys.AuthLogin)}})
}

func (h Apps) newKey(c *web.Ctx, a *models.Application, status int, errs validation.Errors, in keyForm) error {
	return c.HTML(status, "pages/apps/key_new", page(h.App, c, map[string]any{
		"Application": a, "Errors": errs, "Form": in, "Scopes": scopeOptions(in.Scopes),
	}))
}

// CreateKey makes a key and shows its secret once.
func (h Apps) CreateKey(c *web.Ctx) error {
	svc, a, err := h.current(c)
	if err != nil {
		return err
	}
	var in keyForm
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := fieldErrors(err); ok {
			return h.newKey(c, a, 422, errs, in)
		}
		return err
	}
	k, plain, err := svc.CreateKey(c.Context(), a, apps.KeyInput{Name: in.Name, Kind: keys.Kind(in.Kind),
		Scopes: in.Scopes, Origins: in.Origins, IPs: in.IPs})
	if errs, ok := fieldErrors(err); ok {
		return h.newKey(c, a, 422, errs, in)
	}
	if err != nil {
		return err
	}
	return h.secret(c, a, k, plain)
}

// Regenerate gives a key a new secret and shows it once.
func (h Apps) Regenerate(c *web.Ctx) error {
	svc, a, k, err := h.key(c)
	if err != nil {
		return err
	}
	plain, err := svc.Regenerate(c.Context(), k)
	if errors.Is(err, apps.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	return h.secret(c, a, k, plain)
}

// Revoke stops a key.
func (h Apps) Revoke(c *web.Ctx) error {
	svc, a, k, err := h.key(c)
	if err != nil {
		return err
	}
	if err := svc.Revoke(c.Context(), k); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID)
}

func (h Apps) key(c *web.Ctx) (*apps.Service, *models.Application, *models.APIKey, error) {
	svc, a, err := h.current(c)
	if err != nil {
		return nil, nil, nil, err
	}
	k, err := svc.KeyOf(c.Context(), a, c.Param("key"))
	if errors.Is(err, apps.ErrNotFound) {
		return nil, nil, nil, web.ErrNotFound
	}
	return svc, a, k, err
}

// secret renders the page with a key in plain text. It is never cached and
// never shown again.
func (h Apps) secret(c *web.Ctx, a *models.Application, k *models.APIKey, plain string) error {
	c.W.Header().Set("Cache-Control", "no-store")
	return c.HTML(200, "pages/apps/key_secret", page(h.App, c, map[string]any{"Application": a, "Key": k, "Secret": plain}))
}

type scopeOption struct {
	keys.ScopeInfo
	Checked bool
}

func scopeOptions(checked []string) []scopeOption {
	var out []scopeOption
	for _, info := range keys.Scopes() {
		on := false
		for _, s := range checked {
			if strings.TrimSpace(s) == string(info.Scope) {
				on = true
			}
		}
		out = append(out, scopeOption{info, on})
	}
	return out
}
