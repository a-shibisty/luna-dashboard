package controllers

import (
	"html/template"
	"net/http"
	"strings"
	"unicode"

	"fullstack/web"

	"luna-dashboard/app/models"
)

// The dashboard's frame (layouts/app.html): a top bar (logo, the sidebar's
// collapse arrow, a search over the section the developer is in, the
// language, the theme, the profile menu) and a sidebar (the project picker
// with "All projects", a + for a new project, the sections).

// ProjectCookie keeps the project the sidebar has picked ("" = all).
const ProjectCookie = "luna_project"

// SidebarCookie is "mini" while the sidebar is collapsed to its icons.
const SidebarCookie = "luna_sidebar"

// Sections of the sidebar, in order.
var sections = []struct{ Key, Path, Title, Icon string }{
	{"pages", "/pages", "Pages", "description"},
	{"forms", "/forms", "Forms", "inbox"},
	{"scripts", "/scripts", "Scripting", "account_tree"},
	{"messages", "/messages", "Messages", "mail"},
	{"files", "/files", "Files", "folder"},
	{"users", "/users", "Users", "people"},
	{"vault", "/vault", "Vault", "lock"},
	{"settings", "/settings", "Settings", "settings"},
}

// SectionLink is a sidebar item.
type SectionLink struct {
	Key, Path, Title, Icon string
	Active                 bool
}

// sectionOf is the sidebar section a path belongs to.
func sectionOf(p string) string {
	switch {
	case p == "/pages" || strings.HasPrefix(p, "/pages/"):
		return "pages"
	case p == "/forms" || strings.HasPrefix(p, "/forms/") || p == "/submissions":
		return "forms"
	case p == "/scripts" || strings.HasPrefix(p, "/scripts/"):
		return "scripts"
	case p == "/messages" || strings.HasPrefix(p, "/messages/"):
		return "messages"
	case p == "/files" || strings.HasPrefix(p, "/files/"):
		return "files"
	case p == "/users" || strings.HasPrefix(p, "/users/"):
		return "users"
	case p == "/vault" || strings.HasPrefix(p, "/vault/"):
		return "vault"
	case p == "/settings" || strings.HasPrefix(p, "/settings/") || strings.HasPrefix(p, "/studio/") || p == "/apps" || p == "/teams" || strings.HasPrefix(p, "/teams/"):
		return "settings"
	}
	if rest, ok := strings.CutPrefix(p, "/apps/"); ok {
		parts := strings.Split(rest, "/")
		switch {
		case len(parts) >= 3 && parts[1] == "pages" && parts[2] == "entries":
			return "pages" // the data of the pages
		case len(parts) >= 2 && parts[1] == "fields":
			return "pages" // a page's custom fields
		case len(parts) >= 2 && parts[1] == "site":
			return "settings"
		case len(parts) >= 2 && parts[1] == "pages":
			return "pages" // the page editor (luna-studio)
		case len(parts) >= 2 && (parts[1] == "forms" || parts[1] == "form" || parts[1] == "submissions"):
			return "forms"
		case len(parts) >= 2 && parts[1] == "scripts":
			return "scripts"
		case len(parts) >= 2 && parts[1] == "messages":
			return "messages"
		case len(parts) >= 2 && parts[1] == "files":
			return "files"
		case len(parts) >= 2 && parts[1] == "users":
			return "users"
		case len(parts) >= 2 && parts[1] == "vault":
			return "vault"
		}
		return "settings" // an application's settings and keys
	}
	return ""
}

// appInPath is the application id of /apps/{app}/…, or "".
func appInPath(p string) string {
	rest, ok := strings.CutPrefix(p, "/apps/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	return id
}

// currentProject is the project the page is about: the one in the path
// (/apps/{app}/…), else ?project=, else the sidebar's choice (cookie);
// nil for all projects. Only the developer's own projects count.
func currentProject(r *http.Request, list []models.Application) *models.Application {
	find := func(id string) *models.Application {
		for i := range list {
			if list[i].PublicID == id {
				return &list[i]
			}
		}
		return nil
	}
	if id := appInPath(r.URL.Path); id != "" {
		return find(id)
	}
	if r.URL.Query().Has("project") {
		return find(r.URL.Query().Get("project"))
	}
	if c, err := r.Cookie(ProjectCookie); err == nil {
		return find(c.Value)
	}
	return nil
}

// SelectProject keeps the sidebar's project (?id=, "" for all) and goes
// back (?back=, a local path; a list's ?project= is dropped so the choice
// shows).
func SelectProject(c *web.Ctx) error {
	id := c.Query("id")
	if len(id) > 64 || strings.ContainsAny(id, ";,\r\n ") {
		id = ""
	}
	age := 365 * 24 * 3600
	if id == "" {
		age = -1
	}
	http.SetCookie(c.W, &http.Cookie{Name: ProjectCookie, Value: id, Path: "/", MaxAge: age, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	back := c.Query("back")
	if !localPath(back) {
		back = "/pages"
	}
	// A project's own page (/apps/{other}/users) follows the choice: its list.
	if other := appInPath(strings.SplitN(back, "?", 2)[0]); other != "" && other != id {
		if s := sectionOf(strings.SplitN(back, "?", 2)[0]); s != "" && s != "settings" {
			back = "/" + s
		} else {
			back = "/settings"
		}
	}
	if path, q, ok := strings.Cut(back, "?"); ok {
		vals := strings.Split(q, "&")
		kept := vals[:0]
		for _, v := range vals {
			if !strings.HasPrefix(v, "project=") && !strings.HasPrefix(v, "page=") {
				kept = append(kept, v)
			}
		}
		back = path
		if len(kept) > 0 {
			back += "?" + strings.Join(kept, "&")
		}
	}
	return c.Redirect(http.StatusSeeOther, back)
}

// Search is the top bar's search: where it goes and what it says.
type Search struct {
	Action      string
	Placeholder string
	Query       string
	Keep        map[string]string // the list's filters, kept as hidden fields
}

var searchOf = map[string]Search{
	"pages":    {Action: "/pages", Placeholder: "Search pages"},
	"forms":    {Action: "/forms", Placeholder: "Search forms"},
	"scripts":  {Action: "/scripts", Placeholder: "Search scripts"},
	"messages": {Action: "/messages", Placeholder: "Search letters"},
	"files":    {Action: "/files", Placeholder: "Search files"},
	"users":    {Action: "/users", Placeholder: "Search users"},
	"vault":    {Action: "/vault", Placeholder: "Search vaults"},
	"settings": {Action: "/settings", Placeholder: "Search keys and projects"},
}

// initials of a name for the avatar ("Ann Lee" → "AL").
func initials(name, email string) string {
	src := strings.TrimSpace(name)
	if src == "" {
		src = email
	}
	var out []rune
	for _, w := range strings.FieldsFunc(src, func(r rune) bool { return unicode.IsSpace(r) || r == '.' || r == '@' || r == '-' || r == '_' }) {
		r := []rune(w)
		if len(r) > 0 && unicode.IsLetter(r[0]) {
			out = append(out, unicode.ToUpper(r[0]))
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// Icons are Material Icons (Apache License 2.0), filled, 24×24.
var icons = map[string]string{
	"lock":                 "M18 8h-1V6c0-2.76-2.24-5-5-5S7 3.24 7 6v2H6c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V10c0-1.1-.9-2-2-2zm-6 9c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2zm3.1-9H8.9V6c0-1.71 1.39-3.1 3.1-3.1 1.71 0 3.1 1.39 3.1 3.1v2z",
	"lock_open":            "M12 17c1.1 0 2-.9 2-2s-.9-2-2-2-2 .9-2 2 .9 2 2 2zm6-9h-1V6c0-2.76-2.24-5-5-5S7 3.24 7 6h1.9c0-1.71 1.39-3.1 3.1-3.1 1.71 0 3.1 1.39 3.1 3.1v2H6c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V10c0-1.1-.9-2-2-2zm0 12H6V10h12v10z",
	"history":              "M13 3a9 9 0 0 0-9 9H1l3.89 3.89.07.14L9 12H6c0-3.87 3.13-7 7-7s7 3.13 7 7-3.13 7-7 7c-1.93 0-3.68-.79-4.94-2.06l-1.42 1.42A8.954 8.954 0 0 0 13 21a9 9 0 0 0 0-18zm-1 5v5l4.28 2.54.72-1.21-3.5-2.08V8H12z",
	"qr_code":              "M3 11h8V3H3v8zm2-6h4v4H5V5zM3 21h8v-8H3v8zm2-6h4v4H5v-4zM13 3v8h8V3h-8zm6 6h-4V5h4v4zM19 19h2v2h-2zM13 13h2v2h-2zM15 15h2v2h-2zM13 17h2v2h-2zM15 19h2v2h-2zM17 17h2v2h-2zM17 13h2v2h-2zM19 15h2v2h-2z",
	"more_vert":            "M12 8c1.1 0 2-.9 2-2s-.9-2-2-2-2 .9-2 2 .9 2 2 2zm0 2c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm0 6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2z",
	"content_copy":         "M16 1H4c-1.1 0-2 .9-2 2v14h2V3h12V1zm3 4H8c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h11c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 16H8V7h11v14z",
	"menu_open":            "M15.41 7.41 14 6l-6 6 6 6 1.41-1.41L10.83 12z",
	"chevron_right":        "M10 6 8.59 7.41 13.17 12l-4.58 4.59L10 18l6-6z",
	"search":               "M15.5 14h-.79l-.28-.27A6.47 6.47 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19l-4.99-5zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14z",
	"web":                  "M20 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V6c0-1.1-.9-2-2-2zm-5 14H4v-4h11v4zm0-5H4V9h11v4zm5 5h-4V9h4v9z",
	"assignment":           "M19 3h-4.18C14.4 1.84 13.3 1 12 1s-2.4.84-2.82 2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm-7 0c.55 0 1 .45 1 1s-.45 1-1 1-1-.45-1-1 .45-1 1-1zm2 14H7v-2h7v2zm3-4H7v-2h10v2zm0-4H7V7h10v2z",
	"folder":               "M10 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2h-8l-2-2z",
	"people":               "M16 11c1.66 0 2.99-1.34 2.99-3S17.66 5 16 5s-3 1.34-3 3 1.34 3 3 3zm-8 0c1.66 0 2.99-1.34 2.99-3S9.66 5 8 5 5 6.34 5 8s1.34 3 3 3zm0 2c-2.33 0-7 1.17-7 3.5V19h14v-2.5c0-2.33-4.67-3.5-7-3.5zm8 0c-.29 0-.62.02-.97.05 1.16.84 1.97 1.97 1.97 3.45V19h6v-2.5c0-2.33-4.67-3.5-7-3.5z",
	"settings":             "M19.14 12.94c.04-.3.06-.61.06-.94 0-.32-.02-.64-.07-.94l2.03-1.58a.49.49 0 0 0 .12-.61l-1.92-3.32a.49.49 0 0 0-.59-.22l-2.39.96c-.5-.38-1.03-.7-1.62-.94l-.36-2.54a.48.48 0 0 0-.48-.41h-3.84c-.24 0-.43.17-.47.41l-.36 2.54c-.59.24-1.13.57-1.62.94l-2.39-.96a.49.49 0 0 0-.59.22L2.74 8.87c-.12.21-.08.47.12.61l2.03 1.58c-.05.3-.09.63-.09.94s.02.64.07.94l-2.03 1.58a.49.49 0 0 0-.12.61l1.92 3.32c.12.22.37.29.59.22l2.39-.96c.5.38 1.03.7 1.62.94l.36 2.54c.05.24.24.41.48.41h3.84c.24 0 .44-.17.47-.41l.36-2.54c.59-.24 1.13-.56 1.62-.94l2.39.96c.22.08.47 0 .59-.22l1.92-3.32c.12-.22.07-.47-.12-.61l-2.01-1.58zM12 15.6c-1.98 0-3.6-1.62-3.6-3.6s1.62-3.6 3.6-3.6 3.6 1.62 3.6 3.6-1.62 3.6-3.6 3.6z",
	"add":                  "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6v2z",
	"expand_more":          "M16.59 8.59 12 13.17 7.41 8.59 6 10l6 6 6-6z",
	"logout":               "M17 7l-1.41 1.41L18.17 11H8v2h10.17l-2.58 2.58L17 17l5-5zM4 5h8V3H4c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h8v-2H4V5z",
	"person":               "M12 12c2.21 0 4-1.79 4-4s-1.79-4-4-4-4 1.79-4 4 1.79 4 4 4zm0 2c-2.67 0-8 1.34-8 4v2h16v-2c0-2.66-5.33-4-8-4z",
	"translate":            "m12.87 15.07-2.54-2.51.03-.03A17.52 17.52 0 0 0 14.07 6H17V4h-7V2H8v2H1v1.99h11.17C11.5 7.92 10.44 9.75 9 11.35 8.07 10.32 7.3 9.19 6.69 8h-2c.73 1.63 1.73 3.17 2.98 4.56l-5.09 5.02L4 19l5-5 3.11 3.11.76-2.04zM18.5 10h-2L12 22h2l1.12-3h4.75L21 22h2l-4.5-12zm-2.62 7 1.62-4.33L19.12 17h-3.24z",
	"devices":              "M4 6h18V4H4c-1.1 0-2 .9-2 2v11H0v3h14v-3H4V6zm19 2h-6c-.55 0-1 .45-1 1v10c0 .55.45 1 1 1h6c.55 0 1-.45 1-1V9c0-.55-.45-1-1-1zm-1 9h-4v-7h4v7z",
	"workspaces":           "M6 13c-2.2 0-4 1.8-4 4s1.8 4 4 4 4-1.8 4-4-1.8-4-4-4zm6-10C9.8 3 8 4.8 8 7s1.8 4 4 4 4-1.8 4-4-1.8-4-4-4zm6 10c-2.2 0-4 1.8-4 4s1.8 4 4 4 4-1.8 4-4-1.8-4-4-4z",
	"arrow_upward":         "M4 12l1.41 1.41L11 7.83V20h2V7.83l5.58 5.59L20 12l-8-8-8 8z",
	"open_in_new":          "M19 19H5V5h7V3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14c1.1 0 2-.9 2-2v-7h-2v7zM14 3v2h3.59l-9.83 9.83 1.41 1.41L19 6.41V10h2V3h-7z",
	"edit":                 "M3 17.25V21h3.75L17.81 9.94l-3.75-3.75L3 17.25zM20.71 7.04a1 1 0 0 0 0-1.41l-2.34-2.34a1 1 0 0 0-1.41 0l-1.83 1.83 3.75 3.75 1.83-1.83z",
	"key":                  "M12.65 10A5.99 5.99 0 0 0 7 6c-3.31 0-6 2.69-6 6s2.69 6 6 6a5.99 5.99 0 0 0 5.65-4H17v4h4v-4h2v-4H12.65zM7 14c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2z",
	"close":                "M19 6.41 17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z",
	"check":                "M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z",
	"moon":                 "M12 3a9 9 0 1 0 9 9c0-.46-.04-.92-.1-1.36a5.39 5.39 0 0 1-4.4 2.26 5.4 5.4 0 0 1-3.14-9.8c-.44-.06-.9-.1-1.36-.1z",
	"storage":              "M2 20h20v-4H2v4zm2-3h2v2H4v-2zM2 4v4h20V4H2zm4 3H4V5h2v2zm-4 7h20v-4H2v4zm2-3h2v2H4v-2z",
	"tune":                 "M3 17v2h6v-2H3zM3 5v2h10V5H3zm10 16v-2h8v-2h-8v-2h-2v6h2zM7 9v2H3v2h4v2h2V9H7zm14 4v-2H11v2h10zm-6-4h2V7h4V5h-4V3h-2v6z",
	"arrow_downward":       "M20 12l-1.41-1.41L13 16.17V4h-2v12.17l-5.58-5.59L4 12l8 8 8-8z",
	"drag_indicator":       "M11 18c0 1.1-.9 2-2 2s-2-.9-2-2 .9-2 2-2 2 .9 2 2zm-2-8c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm0-6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm6 4c1.1 0 2-.9 2-2s-.9-2-2-2-2 .9-2 2 .9 2 2 2zm0 2c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm0 6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2z",
	"home":                 "M10 20v-6h4v6h5v-8h3L12 3 2 12h3v8z",
	"public":               "M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm-1 17.93c-3.95-.49-7-3.85-7-7.93 0-.62.08-1.21.21-1.79L9 15v1c0 1.1.9 2 2 2v1.93zm6.9-2.54c-.26-.81-1-1.39-1.9-1.39h-1v-3c0-.55-.45-1-1-1H8v-2h2c.55 0 1-.45 1-1V7h2c1.1 0 2-.9 2-2v-.41c2.93 1.19 5 4.06 5 7.41 0 2.08-.8 3.97-2.1 5.39z",
	"movie":                "M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4h-4z",
	"audiotrack":           "M12 3v9.28c-.47-.17-.97-.28-1.5-.28C8.01 12 6 14.01 6 16.5S8.01 21 10.5 21c2.31 0 4.2-1.75 4.45-4H15V6h4V3h-7z",
	"picture_as_pdf":       "M20 2H8c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm-8.5 7.5c0 .83-.67 1.5-1.5 1.5H9v2H7.5V7H10c.83 0 1.5.67 1.5 1.5v1zm5 2c0 .83-.67 1.5-1.5 1.5h-2.5V7H15c.83 0 1.5.67 1.5 1.5v3zm4-3H19v1h1.5V11H19v2h-1.5V7h3v1.5zM9 9.5h1v-1H9v1zM4 6H2v14c0 1.1.9 2 2 2h14v-2H4V6zm10 5.5h1v-3h-1v3z",
	"table_chart":          "M10 10.02h5V21h-5zM17 21h3c1.1 0 2-.9 2-2v-9h-5v11zm3-18H5c-1.1 0-2 .9-2 2v3h19V5c0-1.1-.9-2-2-2zM3 19c0 1.1.9 2 2 2h3V10H3v9z",
	"slideshow":            "M10 8v8l5-4-5-4zm9-5H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16H5V5h14v14z",
	"inventory_2":          "M20 2H4c-1 0-2 .9-2 2v3.01c0 .72.43 1.34 1 1.69V20c0 1.1 1.1 2 2 2h14c.9 0 2-.9 2-2V8.7c.57-.35 1-.97 1-1.69V4c0-1.1-1-2-2-2zm-5 12H9v-2h6v2zm5-7H4V4h16v3z",
	"code":                 "M9.4 16.6L4.8 12l4.6-4.6L8 6l-6 6 6 6 1.4-1.4zm5.2 0l4.6-4.6-4.6-4.6L16 6l6 6-6 6-1.4-1.4z",
	"article":              "M19 3H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm-5 14H7v-2h7v2zm3-4H7v-2h10v2zm0-4H7V7h10v2z",
	"font_download":        "M9.93 13.5h4.14L12 7.98zM20 2H4c-1.1 0-2 .9-2 2v16c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm-4.05 16.5l-1.14-3H9.17l-1.12 3H5.96l5.11-13h1.86l5.11 13h-2.09z",
	"insert_drive_file":    "M6 2c-1.1 0-1.99.9-1.99 2L4 20c0 1.1.89 2 1.99 2H18c1.1 0 2-.9 2-2V8l-6-6H6zm7 7V3.5L18.5 9H13z",
	"view_list":            "M3 14h4v-4H3v4zm0 5h4v-4H3v4zM3 9h4V5H3v4zm5 5h13v-4H8v4zm0 5h13v-4H8v4zM8 5v4h13V5H8z",
	"grid_view":            "M3 3v8h8V3H3zm6 6H5V5h4v4zm-6 4v8h8v-8H3zm6 6H5v-4h4v4zm4-16v8h8V3h-8zm6 6h-4V5h4v4zm-6 4v8h8v-8h-8zm6 6h-4v-4h4v4z",
	"chevron_down":         "M7.41 8.59L12 13.17l4.59-4.58L18 10l-6 6-6-6 1.41-1.41z",
	"filter_list":          "M10 18h4v-2h-4v2zM3 6v2h18V6H3zm3 7h12v-2H6v2z",
	"visibility":           "M12 4.5C7 4.5 2.73 7.61 1 12c1.73 4.39 6 7.5 11 7.5s9.27-3.11 11-7.5c-1.73-4.39-6-7.5-11-7.5zM12 17c-2.76 0-5-2.24-5-5s2.24-5 5-5 5 2.24 5 5-2.24 5-5 5zm0-8c-1.66 0-3 1.34-3 3s1.34 3 3 3 3-1.34 3-3-1.34-3-3-3z",
	"upload":               "M5 20h14v-2H5v2zm0-10h4v6h6v-6h4l-7-7-7 7z",
	"download":             "M19 9h-4V3H9v6H5l7 7 7-7zM5 18v2h14v-2H5z",
	"inbox":                "M19 3H4.99C3.88 3 3.01 3.89 3.01 5L3 19c0 1.1.88 2 1.99 2H19c1.1 0 2-.9 2-2V5c0-1.11-.9-2-2-2zm0 12h-4c0 1.66-1.35 3-3 3s-3-1.34-3-3H4.99V5H19v10z",
	"delete":               "M6 19c0 1.1.9 2 2 2h8c1.1 0 2-.9 2-2V7H6v12zM19 4h-3.5l-1-1h-5l-1 1H5v2h14V4z",
	"description":          "M14 2H6c-1.1 0-1.99.9-1.99 2L4 20c0 1.1.89 2 1.99 2H18c1.1 0 2-.9 2-2V8l-6-6zm2 16H8v-2h8v2zm0-4H8v-2h8v2zm-3-5V3.5L18.5 9H13z",
	"account_tree":         "M22 11V3h-7v3H9V3H2v8h7V8h2v10h4v3h7v-8h-7v3h-2V8h2v3z",
	"play_arrow":           "M8 5v14l11-7z",
	"schedule":             "M11.99 2C6.47 2 2 6.48 2 12s4.47 10 9.99 10C17.52 22 22 17.52 22 12S17.52 2 11.99 2zM12 20c-4.42 0-8-3.58-8-8s3.58-8 8-8 8 3.58 8 8-3.58 8-8 8zm.5-13H11v6l5.25 3.15.75-1.23-4.5-2.67z",
	"format_list_numbered": "M2 17h2v.5H3v1h1v.5H2v1h3v-4H2v1zm1-9h1V4H2v1h1v3zm-1 3h1.8L2 13.1v.9h3v-1H3.2L5 10.9V10H2v1zm5-6v2h14V5H7zm0 14h14v-2H7v2zm0-6h14v-2H7v2z",
	"image":                "M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z",
	"mail":                 "M20 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V6c0-1.1-.9-2-2-2zm0 4-8 5-8-5V6l8 5 8-5v2z",
	"attach_file":          "M16.5 6v11.5c0 2.21-1.79 4-4 4s-4-1.79-4-4V5a2.5 2.5 0 0 1 5 0v10.5c0 .55-.45 1-1 1s-1-.45-1-1V6H10v9.5a2.5 2.5 0 0 0 5 0V5c0-2.21-1.79-4-4-4S7 2.79 7 5v12.5c0 3.04 2.46 5.5 5.5 5.5s5.5-2.46 5.5-5.5V6h-1.5z",
	"star":                 "M12 17.27 18.18 21l-1.64-7.03L22 9.24l-7.19-.61L12 2 9.19 8.63 2 9.24l5.46 4.73L5.82 21z",
}

// Icon is an inline SVG icon, aria-hidden (the text next to it says it).
func Icon(name string) template.HTML {
	d, ok := icons[name]
	if !ok {
		return ""
	}
	return template.HTML(`<svg class="i" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="` + d + `"/></svg>`)
}

// Initial is a name's first letter, upper case (for a project's badge).
func Initial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return string(unicode.ToUpper(r))
	}
	return "?"
}

// PagePath is a slug as an address: with its leading slash.
func PagePath(slug string) string {
	if strings.HasPrefix(slug, "/") {
		return slug
	}
	return "/" + slug
}
