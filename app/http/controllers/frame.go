package controllers

import (
	"net/http"
	"regexp"
	"strings"

	"fullstack/web"
)

// A popup of a list (Pages): a page of the dashboard shown in a frame over
// the list, without the dashboard's bars. Only the pages below can be
// framed, only by the dashboard itself (X-Frame-Options: SAMEORIGIN; every
// other page stays DENY), and only when asked with frame=1 (a query value
// or a form field: the frame's own links and forms carry it on).

// framePaths are the pages a popup shows: a template's fields, the pages
// filled in through a page's fields, one of them (or a page's SEO).
// The project's file browser is framed as the picker of a file (pick=…).
var framePaths = regexp.MustCompile(`^/apps/[^/]+/(fields|pages/entries|files)(/|$)`)

// framed reports whether the request is a popup's.
func framed(r *http.Request) bool {
	return framePaths.MatchString(r.URL.Path) && r.FormValue("frame") == "1"
}

// frameURL carries the popup on to the address a handler redirects to.
func frameURL(c *web.Ctx, to string) string {
	if !framed(c.R) {
		return to
	}
	sep := "?"
	if strings.Contains(to, "?") {
		sep = "&"
	}
	return to + sep + "frame=1"
}

// frameDone ends a popup: the list under it closes the popup and loads
// itself again. Outside a popup it is a redirect to the list.
func frameDone(c *web.Ctx, list string) error {
	if !framed(c.R) {
		return c.Redirect(http.StatusSeeOther, list)
	}
	h := c.W.Header()
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Cache-Control", "no-store")
	return c.HTML(http.StatusOK, "pages/apps/pages/done", map[string]any{"List": list})
}
