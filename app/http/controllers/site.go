package controllers

import (
	"html/template"
	"net/http"
	"strings"

	"fullstack"
	"fullstack/web"

	"luna-dashboard/app/locale"
	"luna-dashboard/app/site"
	"luna-dashboard/resources"
)

// Site is what the dashboard shows everyone: the terms, the privacy policy
// and robots.txt. The fork has no landing page and no guides.
type Site struct{ App *fullstack.App }

// ConsentCookie keeps the visitor's answer about analytics cookies
// ("granted" or "denied"); written by the banner's script.
const ConsentCookie = "luna_consent"

func (h Site) cfg() site.Config { return site.FromEnv(h.App.Config.URL) }

func (h Site) content() site.Content {
	fsys := resources.Content
	if h.App.IsLocal() && resources.OnDisk() {
		fsys = resources.Disk() // edits show without a restart
	}
	return site.Content{FS: fsys, Cfg: h.cfg()}
}

// In serves a public page in a language: the address says it ("/…" is
// English, "/ru/…" Russian, "/ua/…" Ukrainian), whatever the cookie says.
func In(l *locale.Lang, h web.Handler) web.Handler {
	return func(c *web.Ctx) error {
		c.R = locale.WithLang(c.R, l)
		return h(c)
	}
}

// LangPath is a public site's path in a language (the templates' lp):
// lp .Lang "/terms" → "/ru/terms".
func LangPath(l *locale.Lang, path string) string {
	if l == nil {
		return path
	}
	return l.Path(path)
}

// Alternate is the same page in another language (hreflang).
type Alternate struct{ Lang, Href string }

// sitePage is page() for the public site: its layout, the address search
// engines should use (in the page's language) and the same page in the
// other languages, the description. path is the English path ("/terms");
// Path keeps it for the menus.
func (h Site) sitePage(c *web.Ctx, path, description string, extra map[string]any) map[string]any {
	data := page(h.App, c, extra)
	l := locale.Detect(c.R)
	base := h.cfg().URL
	data["Site"] = true
	data["Canonical"] = base + l.Path(path)
	data["Description"] = description
	data["Path"] = path
	alts := make([]Alternate, 0, len(locale.All))
	back := map[string]string{}
	for _, x := range locale.All {
		alts = append(alts, Alternate{x.Code(), base + x.Path(path)})
		back[x.Code()] = x.Path(path)
	}
	data["Alternates"] = alts
	data["XDefault"] = base + path
	data["LangBack"] = back
	return data
}

// localLinks points a rendered page's own links (/terms, /privacy) at the
// language's copies.
func localLinks(l *locale.Lang, s string) string {
	if l.Prefix() == "" {
		return s
	}
	p := l.Prefix()
	return strings.NewReplacer(
		`href="/terms"`, `href="`+p+`/terms"`, `href="/privacy"`, `href="`+p+`/privacy"`,
	).Replace(s)
}

// Legal is /terms and /privacy.
func (h Site) Legal(name string) web.Handler {
	return func(c *web.Ctx) error {
		l := locale.Detect(c.R)
		d, ok := h.content().Legal(l.Code(), name)
		if !ok {
			return web.Error(http.StatusNotFound, "Not found.")
		}
		return c.HTML(http.StatusOK, "pages/site/legal", h.sitePage(c, "/"+name, d.Description, map[string]any{
			"Doc": d, "Body": template.HTML(localLinks(l, string(site.Markdown(d.Source)))),
		}))
	}
}

// Redirect answers 301 to a fixed path (old or alternative addresses).
func Redirect(to string) web.Handler {
	return func(c *web.Ctx) error { return c.Redirect(http.StatusMovedPermanently, to) }
}

// NoIndex keeps every page out of search engines: this dashboard is a fork,
// and its public pages would mirror the original's. Crawlers must be able to
// read the header, so robots.txt does not close /login, /terms and the like.
func NoIndex(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		next.ServeHTTP(w, r)
	})
}

// The dashboard's own pages, behind the sign-in: nothing for crawlers there.
var privatePaths = []string{"/apps", "/pages", "/templates", "/forms", "/submissions", "/fields", "/scripts", "/messages", "/teams", "/files", "/users", "/settings",
	"/studio/", "/project", "/prefs", "/dashboard", "/logout", "/password", "/editor/", "/assets/editor/"}

// Robots is /robots.txt.
func (h Site) Robots(c *web.Ctx) error {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	for _, p := range privatePaths {
		b.WriteString("Disallow: " + p + "\n")
	}
	c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.W.Header().Set("Cache-Control", "public, max-age=3600")
	c.W.WriteHeader(http.StatusOK)
	_, err := c.W.Write([]byte(b.String()))
	return err
}
