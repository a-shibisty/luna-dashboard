// Package controllers holds the HTTP handlers.
package controllers

import (
	"errors"
	"luna-dashboard/app/models"
	"net/http"
	"net/url"
	"strings"
	"time"

	"fullstack"
	auth "fullstack-passport"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/recaptcha"
	"luna-dashboard/app/site"
)

// page is the data every page gets: the app name, the developer (User, and
// Me, which a page's own User cannot hide), the CSRF field, the language
// (L.T translates) and the theme. Errors, DataErrors, Message and Notice
// come from the code in English and are translated here.
func page(app *fullstack.App, c *web.Ctx, extra map[string]any) map[string]any {
	l := locale.Detect(c.R)
	data := map[string]any{
		"App": app.Config.Name, "CSRFField": auth.CSRFField(c),
		"L": l, "Lang": l, "Langs": locale.All, "Theme": locale.Theme(c.R),
		"Back": backURL(c.R), "InApps": strings.HasPrefix(c.R.URL.Path, "/apps"),
		"Year": time.Now().Year(), "LangBack": map[string]string{},
	}
	// Google Analytics (GOOGLE_ANALYTICS_ID) and Google Tag Manager
	// (GOOGLE_TAG_MANAGER_ID), loaded only once the visitor accepted the
	// cookie banner (luna_consent). Never on the vault's pages: a tag
	// manager can load any script, and a script there could read revealed
	// secrets.
	// The accessibility widget (a script of its vendor) and the carbon badge
	// (our own script, which asks the Green Web Foundation about the host).
	// Neither loads on the vault's pages or on the page that shows a new
	// API key once: a script from elsewhere could read what is revealed
	// there.
	if cfg := site.FromEnv(app.Config.URL); !secretPath(c.R) {
		if cfg.A11y.Enabled {
			data["A11yURL"] = cfg.A11y.URL()
		}
		if cfg.Co2 {
			data["Co2"] = Co2Src()
		}
	}
	if cfg := site.FromEnv(app.Config.URL); (cfg.AnalyticsID != "" || cfg.TagManagerID != "") && !vaultPath(c.R.URL.Path) && enteredBy(c.Context()) == "" {
		data["Tracking"] = true
		data["Analytics"] = cfg.AnalyticsID
		data["TagManager"] = cfg.TagManagerID
		data["Consent"] = ""
		if ck, err := c.R.Cookie(ConsentCookie); err == nil && (ck.Value == "granted" || ck.Value == "denied") {
			data["Consent"] = ck.Value
		}
	}
	// reCAPTCHA on the public forms (partials/recaptcha.html), when the
	// site has keys.
	if v, err := fullstack.Make[*recaptcha.Verifier](app); err == nil && v.Enabled() {
		data["Recaptcha"] = map[string]string{"Key": v.SiteKey(), "Version": v.Version(), "Lang": l.Code()}
	}
	// A popup of a list: the page alone, and the dashboard may frame it.
	if framed(c.R) {
		data["Framed"] = true
		c.W.Header().Set("X-Frame-Options", "SAMEORIGIN")
	}
	if u, ok := auth.User(c); ok {
		data["User"] = u
		data["Me"] = u
		data["Initials"] = initials(u.Name, u.Email)
		data["EnteredBy"] = enteredBy(c.Context())
		shell(app, c, l, data)
	}
	for k, v := range extra {
		switch v := v.(type) {
		case validation.Errors:
			data[k] = l.Errors(v)
		case string:
			if k == "Message" || k == "Notice" {
				data[k] = l.Msg(v)
			} else {
				data[k] = v
			}
		default:
			data[k] = v
		}
	}
	return data
}

// shell adds the frame's data for a signed-in developer: the projects,
// the current one, the sidebar's sections, the top bar's search.
func shell(app *fullstack.App, c *web.Ctx, l *locale.Lang, data map[string]any) {
	path := c.R.URL.Path
	section := sectionOf(path)
	data["Section"] = section
	if ck, err := c.R.Cookie(SidebarCookie); err == nil && ck.Value == "mini" {
		data["Mini"] = true
	}
	data["Grants"] = Grants{all: true} // until the projects are read
	var open map[string]bool           // the sections to show; nil: all
	if svc, err := fullstack.Make[*apps.Service](app); err == nil {
		if uid, err := userID(c); err == nil {
			// The projects in the picker: the developer's own and the ones
			// shared with them; the sections in the sidebar are the ones open
			// in at least one of them (all of them for someone who owns a
			// project or has none yet: their own are theirs to make).
			if shared, err := svc.AppsFor(c.Context(), uid, "", apps.View); err == nil {
				list := make([]models.Application, 0, len(shared))
				var mail []models.Application
				sharedIDs := map[string]bool{}
				everything := len(shared) == 0
				open = map[string]bool{}
				grants := Grants{by: make(map[string]apps.Access, len(shared))}
				for _, sh := range shared {
					grants.by[sh.PublicID] = sh.Access
					list = append(list, sh.Application)
					if sh.Access.Owner {
						everything = true
					} else {
						sharedIDs[sh.PublicID] = true
					}
					if sh.Access.Can(apps.SecMessages, apps.View) {
						mail = append(mail, sh.Application)
					}
					for _, sec := range apps.Sections {
						if sh.Access.Can(sec, apps.View) {
							open[sec] = true
						}
					}
				}
				if everything {
					open = nil
				}
				data["Grants"] = grants
				data["Projects"] = list
				data["SharedProjects"] = sharedIDs
				if n := MailUnseen(app, c, uid, mail); n > 0 {
					data["MailUnseen"] = n
				}
				if p := currentProject(c.R, list); p != nil {
					data["Project"] = p
				}
			}
		}
	}
	links := make([]SectionLink, 0, len(sections))
	for _, s := range sections {
		if open != nil && !open[s.Key] && s.Key != "settings" { // Settings holds one's own profile too
			continue
		}
		links = append(links, SectionLink{Key: s.Key, Path: s.Path, Title: l.T(s.Title), Icon: s.Icon, Active: s.Key == section})
	}
	data["Sections"] = links
	s, ok := searchOf[section]
	if !ok {
		s = searchOf["pages"]
	}
	s.Placeholder = l.T(s.Placeholder)
	s.Query = c.Query("q")
	s.Keep = map[string]string{}
	// On a project's own pages the search stays in that project.
	if id := appInPath(path); id != "" {
		switch section {
		case "users":
			s.Action = "/apps/" + id + "/users"
		case "pages", "forms", "files":
			s.Keep["project"] = id
		case "messages":
			s.Action = "/apps/" + id + "/messages"
			if f := c.Query("folder"); f != "" {
				s.Keep["folder"] = f
			}
		}
	}
	data["Search"] = s
}

// backURL is where /prefs returns to: this page, or for a form that was
// posted, the page the form was on.
func backURL(r *http.Request) string {
	if r.Method == http.MethodGet {
		return r.URL.RequestURI()
	}
	if ref, err := url.Parse(r.Referer()); err == nil && ref.Host == r.Host && localPath(ref.RequestURI()) {
		return ref.RequestURI()
	}
	return "/"
}

// localPath reports whether p is a path on this site ("/apps"), not
// another one ("//evil.example", "/\\evil.example", "https://…").
func localPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "/\\") && !strings.ContainsAny(p, "\r\n")
}

// Prefs keeps the dashboard's language (?lang=en|ru|uk) and theme
// (?theme=light|dark|system) in cookies for a year and goes back to the
// page (?back=, a local path).
func Prefs(c *web.Ctx) error {
	set := func(name, value string) {
		http.SetCookie(c.W, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: int(locale.CookieAge.Seconds()),
			HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	}
	if v := c.Query("lang"); locale.Supported(v) {
		set(locale.LangCookie, v)
	}
	if v := c.Query("theme"); locale.ValidTheme(v) {
		set(locale.ThemeCookie, v)
	}
	back := c.Query("back")
	if !localPath(back) {
		back = "/"
	}
	return c.Redirect(http.StatusSeeOther, back)
}

// Home serves / and /dashboard.
type Home struct{ App *fullstack.App }

// Index is / : the fork has no landing page, so developers go to their
// pages and everyone else to the sign-in.
func (h Home) Index(c *web.Ctx) error {
	if _, ok := auth.User(c); ok {
		return h.Dashboard(c)
	}
	return c.Redirect(0, "/login")
}

// Dashboard is where logged-in developers land: the pages of their sites.
func (h Home) Dashboard(c *web.Ctx) error { return c.Redirect(0, "/pages") }

// Errors answers a browser's page request that failed with an error page
// in the dashboard's look and language; JSON clients (the editor's API
// calls) and the rest get web.DefaultErrorHandler.
func Errors(app *fullstack.App) web.ErrorHandler {
	return func(c *web.Ctx, err error) {
		if c.Written() || c.WantsJSON() || !strings.Contains(c.R.Header.Get("Accept"), "text/html") {
			web.DefaultErrorHandler(c, err)
			return
		}
		status := web.StatusOf(err)
		msg := http.StatusText(status)
		var he *web.HTTPError
		if errors.As(err, &he) && he.Message != "" && status < 500 {
			msg = he.Message
		}
		if status >= 500 {
			app.Log.Error("request failed", "status", status, "path", c.R.URL.Path, "error", err)
		}
		if c.HTML(status, "pages/error", page(app, c, map[string]any{"Status": status, "Message": msg})) != nil {
			web.DefaultErrorHandler(c, err)
		}
	}
}

// secretPath reports whether the page shows something no outside script
// may see: the vault, a new API key (the answer to creating one), the link
// that sets a new password.
func secretPath(r *http.Request) bool {
	p := r.URL.Path
	if vaultPath(p) || strings.HasPrefix(p, "/password/reset/") {
		return true
	}
	// A team invitation's link with its QR code.
	if strings.HasPrefix(p, "/teams/") && r.Method == http.MethodPost {
		return true
	}
	if rest, ok := strings.CutPrefix(p, "/apps/"); ok && r.Method == http.MethodPost {
		_, tail, _ := strings.Cut(rest, "/")
		// A new key, and an invitation's link with its QR code.
		return tail == "keys" || strings.HasPrefix(tail, "keys/") || tail == "members" || strings.HasPrefix(tail, "members/")
	}
	return false
}

// vaultPath reports whether path is one of the vault's pages (/vault…,
// /apps/{app}/vault…), where no third-party script loads.
func vaultPath(path string) bool {
	if path == "/vault" || strings.HasPrefix(path, "/vault/") {
		return true
	}
	parts := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 4)
	return len(parts) >= 3 && parts[0] == "apps" && parts[2] == "vault"
}
