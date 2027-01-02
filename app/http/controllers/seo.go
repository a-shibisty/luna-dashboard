package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"fullstack"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/locale"
	"luna-dashboard/app/models"
	"luna-dashboard/app/pagesapi"
)

// What search engines and social networks are told, edited in forms here.
// The values are the page editor's own (grapesjs-site-pages): a page's are
// its values "seo.title", "seo.description", "seo.keywords", "seo.noindex"
// and "og.image"; the site's are in its settings. luna-pages makes the
// <head>, robots.txt and the sitemap from them.

// SEOForm is a page's SEO block in its form.
type SEOForm struct {
	Title, Description, Keywords, Image string
	Noindex                             bool
}

func valueText(vals map[string]json.RawMessage, key string) string {
	var s string
	if json.Unmarshal(vals[key], &s) != nil {
		return ""
	}
	return s
}

func valueBool(vals map[string]json.RawMessage, key string) bool {
	var b bool
	return json.Unmarshal(vals[key], &b) == nil && b
}

// seoOf reads a page's values.
func seoOf(vals map[string]json.RawMessage) SEOForm {
	return SEOForm{Title: valueText(vals, "seo.title"), Description: valueText(vals, "seo.description"),
		Keywords: valueText(vals, "seo.keywords"), Image: valueText(vals, "og.image"), Noindex: valueBool(vals, "seo.noindex")}
}

// text sets a key to a text, or deletes it when the text is empty.
func setText(vals map[string]json.RawMessage, key, v string) {
	if v = strings.TrimSpace(v); v == "" {
		vals[key] = null
		return
	}
	vals[key] = marshal(v)
}

// imageAddress: an http(s) URL or a path of the site.
func imageAddress(v string) bool {
	if v == "" || (strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//")) {
		return true
	}
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// seoFromForm reads the block ("seo_title"…): the form to show again and
// the values to save (a JSON null deletes a key).
func seoFromForm(form url.Values, errs validation.Errors) (SEOForm, map[string]json.RawMessage, validation.Errors) {
	f := SEOForm{Title: strings.TrimSpace(form.Get("seo_title")), Description: strings.TrimSpace(form.Get("seo_description")),
		Keywords: strings.TrimSpace(form.Get("seo_keywords")), Image: strings.TrimSpace(form.Get("seo_image")), Noindex: form.Get("seo_noindex") != ""}
	if utf8.RuneCountInString(f.Title) > 200 {
		errs = add(errs, "seo_title", "At most 200 characters.")
	}
	if utf8.RuneCountInString(f.Description) > 500 {
		errs = add(errs, "seo_description", "At most 500 characters.")
	}
	if utf8.RuneCountInString(f.Keywords) > 500 {
		errs = add(errs, "seo_keywords", "At most 500 characters.")
	}
	if len(f.Image) > 2000 || !imageAddress(f.Image) {
		errs = add(errs, "seo_image", "An address: https://… or a path of the site (/images/cover.jpg).")
	}
	vals := map[string]json.RawMessage{}
	setText(vals, "seo.title", f.Title)
	setText(vals, "seo.description", f.Description)
	setText(vals, "seo.keywords", f.Keywords)
	setText(vals, "og.image", f.Image)
	vals["seo.noindex"] = null
	if f.Noindex {
		vals["seo.noindex"] = marshal(true)
	}
	return f, vals, errs
}

/* ---------------- the site ---------------- */

// SiteSettings is /apps/{app}/site: the site's name and address, the
// defaults of its pages' tags, the title's pattern, and whether search
// engines may index it.
type SiteSettings struct{ App *fullstack.App }

// SiteForm is the form.
type SiteForm struct {
	Name, URL, TitleTemplate, Description, Keywords, Image, Twitter, Robots string
	Version                                                                 int64
	// The lock: a login and a password in front of the whole site.
	Locked    bool
	LockLogin string
	WasLocked bool // a password is set already (an empty one keeps it)
}

func (h SiteSettings) show(c *web.Ctx, status int, a *models.Application, f SiteForm, custom bool, errs validation.Errors) error {
	return c.HTML(status, "pages/apps/site", page(h.App, c, map[string]any{
		"Application": a, "Form": f, "Custom": custom, "Errors": errs, "Did": c.Query("saved"),
		"Example": strings.Replace(cmpOr(f.TitleTemplate, "%s"), "%s", locale.Detect(c.R).T("About us"), 1),
	}))
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func siteForm(s pagesapi.Site) SiteForm {
	v := s.Settings
	return SiteForm{Name: cmpOr(valueText(v, "site.name"), s.Name), URL: valueText(v, "site.url"),
		TitleTemplate: valueText(v, "seo.title_template"), Description: valueText(v, "seo.description"),
		Keywords: valueText(v, "seo.keywords"), Image: valueText(v, "og.image"), Twitter: valueText(v, "twitter.site"),
		Robots: cmpOr(valueText(v, "robots.mode"), "open"), Version: s.Version}
}

// Show is GET /apps/{app}/site.
func (h SiteSettings) Show(c *web.Ctx) error {
	cl, a, err := Pages(h).current(c)
	if err != nil {
		return err
	}
	s, err := cl.Site(c.Context(), a.PublicID)
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	lock, err := cl.Lock(c.Context(), a.PublicID)
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	f := siteForm(s)
	f.Locked, f.LockLogin, f.WasLocked = lock.Locked, lock.Login, lock.Locked
	return h.show(c, http.StatusOK, a, f, f.Robots == "custom", nil)
}

// Save is POST /apps/{app}/site.
func (h SiteSettings) Save(c *web.Ctx) error {
	cl, a, err := Pages(h).current(c)
	if err != nil {
		return err
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	s, err := cl.Site(c.Context(), a.PublicID)
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	lock, err := cl.Lock(c.Context(), a.PublicID)
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	was := siteForm(s)
	form := c.R.PostForm
	get := func(k string) string { return strings.TrimSpace(form.Get(k)) }
	f := SiteForm{Name: get("name"), URL: strings.TrimRight(get("url"), "/"), TitleTemplate: get("title_template"),
		Description: get("description"), Keywords: get("keywords"), Image: get("image"), Twitter: get("twitter"), Robots: get("robots")}
	f.Locked, f.LockLogin, f.WasLocked = form.Get("locked") != "", get("lock_login"), lock.Locked
	password := form.Get("lock_password")
	var errs validation.Errors
	if f.Locked {
		if f.LockLogin == "" || strings.Contains(f.LockLogin, ":") || utf8.RuneCountInString(f.LockLogin) > 100 {
			errs = add(errs, "lock_login", "A login: up to 100 characters, without a colon.")
		}
		if n := utf8.RuneCountInString(password); (n == 0 && !lock.Locked) || (n > 0 && n < 8) || len(password) > 200 {
			errs = add(errs, "lock_password", "A password of 8 to 200 characters.")
		}
	}
	long := func(key, v string, n int) {
		if utf8.RuneCountInString(v) > n {
			errs = add(errs, key, "Too long.")
		}
	}
	long("name", f.Name, 200)
	long("title_template", f.TitleTemplate, 200)
	long("description", f.Description, 500)
	long("keywords", f.Keywords, 500)
	long("twitter", f.Twitter, 50)
	if f.URL != "" {
		if u, err := url.Parse(f.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(f.URL) > 500 {
			errs = add(errs, "url", "The site's address: https://example.com")
		}
	}
	if f.TitleTemplate != "" && strings.Count(f.TitleTemplate, "%s") != 1 {
		errs = add(errs, "title_template", "Put %s once where the page's own title goes: %s — My site")
	}
	if len(f.Image) > 2000 || !imageAddress(f.Image) {
		errs = add(errs, "image", "An address: https://… or a path of the site (/images/cover.jpg).")
	}
	// "custom" (a robots.txt written by hand in the page editor) can be kept, not made here.
	if f.Robots != "open" && f.Robots != "closed" && !(f.Robots == "custom" && was.Robots == "custom") {
		errs = add(errs, "robots", "Pick one.")
	}
	version := s.Version
	f.Version = version
	if len(errs) > 0 {
		return h.show(c, http.StatusUnprocessableEntity, a, f, was.Robots == "custom", errs)
	}
	// The lock first: it is checked by luna-pages too, and a site that
	// should be closed must not stay open because something else failed.
	switch {
	case f.Locked && (!lock.Locked || password != "" || f.LockLogin != lock.Login):
		if _, err := cl.PutLock(c.Context(), a.PublicID, f.LockLogin, password); err != nil {
			if e, ok := pagesErrors(err); ok {
				out := validation.Errors{"lock_password": e["password"]}
				if v, ok := e["login"]; ok {
					out = validation.Errors{"lock_login": v}
				}
				return h.show(c, http.StatusUnprocessableEntity, a, f, was.Robots == "custom", out)
			}
			return Pages(h).unavailable(c, a, err)
		}
	case !f.Locked && lock.Locked:
		if err := cl.DeleteLock(c.Context(), a.PublicID); err != nil {
			return Pages(h).unavailable(c, a, err)
		}
	}
	set := func(key, v string) {
		if v == "" {
			delete(s.Settings, key)
			return
		}
		s.Settings[key] = marshal(v)
	}
	set("site.name", f.Name)
	set("site.url", f.URL)
	set("seo.title_template", f.TitleTemplate)
	set("seo.description", f.Description)
	set("seo.keywords", f.Keywords)
	set("og.image", f.Image)
	set("twitter.site", f.Twitter)
	if f.Robots == "open" {
		delete(s.Settings, "robots.mode")
	} else {
		s.Settings["robots.mode"] = marshal(f.Robots)
	}
	if _, err := cl.PutSite(c.Context(), a.PublicID, s); err != nil {
		if errors.Is(err, pagesapi.ErrVersion) {
			return h.show(c, http.StatusConflict, a, f, was.Robots == "custom", validation.Errors{"name": {"Someone changed the site's settings meanwhile. Reload the page and try again."}})
		}
		if e, ok := pagesErrors(err); ok {
			return h.show(c, http.StatusUnprocessableEntity, a, f, was.Robots == "custom", e)
		}
		return Pages(h).unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/site?saved=saved")
}
