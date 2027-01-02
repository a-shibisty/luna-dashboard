package controllers

import (
	"net/http"
	"strings"

	"luna-dashboard/app/apps"
)

// What every address of a project needs: a section and a level in it
// (app/apps/access.go). Apps.current asks this table before it answers
// with a project, so a controller cannot forget the check; an address
// that is not here is the owner's alone, and a test (TestEveryProjectRoute
// SaysWhatItNeeds) fails for a project route without an entry.

// Need is what a request needs of the project it names.
type Need struct {
	Section string
	Level   apps.Level
	// Owner: the owner only (deleting the project).
	Owner bool
	// Any: any access at all (leaving a project).
	Any bool
	// Proxy: the level depends on the method and the path behind the
	// prefix (the page editor's and the file browser's calls).
	Proxy bool
}

func need(section string, level apps.Level) Need { return Need{Section: section, Level: level} }

// Needs is the table: the route's pattern ("GET /apps/{app}/files", or
// the bare path of a route for every method) → what it needs.
var Needs = map[string]Need{
	// The project itself: its name, API keys, the site's settings, members.
	"GET /apps/{app}":                                          need(apps.SecSettings, apps.View),
	"POST /apps/{app}":                                         need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/delete":                                  {Owner: true},
	"GET /apps/{app}/keys/new":                                 need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/keys":                                    need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/keys/{key}/regenerate":                   need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/keys/{key}/revoke":                       need(apps.SecSettings, apps.Manage),
	"GET /apps/{app}/site":                                     need(apps.SecSettings, apps.View),
	"POST /apps/{app}/site":                                    need(apps.SecSettings, apps.Manage),
	"GET /apps/{app}/members":                                  need(apps.SecSettings, apps.View),
	"POST /apps/{app}/members":                                 need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/members/{member}/delete":                 need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/members/invitations/{invitation}/delete": need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/members/invitations/{invitation}/resend": need(apps.SecSettings, apps.Manage),
	"POST /apps/{app}/transfer":                                {Owner: true}, // and the owner in person, not a team's admin (the handler)
	"POST /apps/{app}/leave":                                   {Any: true},

	// Messages. Sending is "publish": a letter leaves in the project's name.
	"GET /apps/{app}/messages":                                need(apps.SecMessages, apps.View),
	"GET /apps/{app}/messages/write":                          need(apps.SecMessages, apps.Edit),
	"POST /apps/{app}/messages/send":                          need(apps.SecMessages, apps.Publish),
	"POST /apps/{app}/messages/empty":                         need(apps.SecMessages, apps.Manage),
	"POST /apps/{app}/messages/bulk":                          need(apps.SecMessages, apps.Manage),
	"GET /apps/{app}/messages/{folder}/{uid}":                 need(apps.SecMessages, apps.View),
	"GET /apps/{app}/messages/{folder}/{uid}/html":            need(apps.SecMessages, apps.View),
	"GET /apps/{app}/messages/{folder}/{uid}/raw":             need(apps.SecMessages, apps.View),
	"GET /apps/{app}/messages/{folder}/{uid}/files/{n}":       need(apps.SecMessages, apps.View),
	"POST /apps/{app}/messages/{folder}/{uid}/files/{n}/save": need(apps.SecMessages, apps.View), // and Files at edit, checked in the handler
	"POST /apps/{app}/messages/{folder}/{uid}/do":             need(apps.SecMessages, apps.Manage),

	// The site's visitors (luna-auth).
	"GET /apps/{app}/users":                           need(apps.SecUsers, apps.View),
	"POST /apps/{app}/users":                          need(apps.SecUsers, apps.Edit),
	"GET /apps/{app}/users/{user}":                    need(apps.SecUsers, apps.View),
	"POST /apps/{app}/users/{user}":                   need(apps.SecUsers, apps.Edit),
	"POST /apps/{app}/users/{user}/delete":            need(apps.SecUsers, apps.Manage),
	"POST /apps/{app}/users/{user}/data":              need(apps.SecUsers, apps.Edit),
	"POST /apps/{app}/users/{user}/data/{key}/delete": need(apps.SecUsers, apps.Manage),

	// Templates: the designs, in the page editor; its calls go through api/.
	"GET /apps/{app}/pages":           need(apps.SecTemplates, apps.View),
	"/apps/{app}/pages/api/{path...}": {Section: apps.SecTemplates, Proxy: true},
	"GET /apps/{app}/pages/preview":   need(apps.SecTemplates, apps.View),
	"POST /apps/{app}/pages/order":    need(apps.SecTemplates, apps.Edit),
	"POST /apps/{app}/pages/new":      need(apps.SecTemplates, apps.Edit),

	// Pages: the data of the pages and their SEO.
	"GET /apps/{app}/pages/entries":                  need(apps.SecPages, apps.View),
	"POST /apps/{app}/pages/entries":                 need(apps.SecPages, apps.Edit),
	"GET /apps/{app}/pages/entries/{entry}":          need(apps.SecPages, apps.View),
	"POST /apps/{app}/pages/entries/{entry}":         need(apps.SecPages, apps.Edit),
	"POST /apps/{app}/pages/entries/{entry}/publish": need(apps.SecPages, apps.Publish),
	"POST /apps/{app}/pages/entries/{entry}/delete":  need(apps.SecPages, apps.Manage),

	// Custom Fields.
	"GET /apps/{app}/fields/new":                need(apps.SecFields, apps.Edit),
	"POST /apps/{app}/fields":                   need(apps.SecFields, apps.Edit),
	"GET /apps/{app}/fields/{template}":         need(apps.SecFields, apps.View),
	"POST /apps/{app}/fields/{template}":        need(apps.SecFields, apps.Edit),
	"POST /apps/{app}/fields/{template}/delete": need(apps.SecFields, apps.Manage),

	// Files.
	"GET /apps/{app}/files":                                   need(apps.SecFiles, apps.View),
	"POST /apps/{app}/files/folders":                          need(apps.SecFiles, apps.Edit),
	"POST /apps/{app}/files/folders/{folder}":                 need(apps.SecFiles, apps.Edit),
	"POST /apps/{app}/files/folders/{folder}/delete":          need(apps.SecFiles, apps.Manage),
	"POST /apps/{app}/files/upload":                           need(apps.SecFiles, apps.Edit),
	"GET /apps/{app}/files/file/{file}":                       need(apps.SecFiles, apps.View),
	"POST /apps/{app}/files/file/{file}":                      need(apps.SecFiles, apps.Edit),
	"POST /apps/{app}/files/file/{file}/delete":               need(apps.SecFiles, apps.Manage),
	"GET /apps/{app}/files/file/{file}/open":                  need(apps.SecFiles, apps.View),
	"POST /apps/{app}/files/file/{file}/replace":              need(apps.SecFiles, apps.Edit),
	"GET /apps/{app}/files/file/{file}/versions/{n}/open":     need(apps.SecFiles, apps.View),
	"POST /apps/{app}/files/file/{file}/versions/{n}/restore": need(apps.SecFiles, apps.Edit),
	"POST /apps/{app}/files/file/{file}/versions/{n}/delete":  need(apps.SecFiles, apps.Manage),
	"/apps/{app}/files/api/{path...}":                         {Section: apps.SecFiles, Proxy: true},

	// Forms and what visitors sent.
	"GET /apps/{app}/form/new":                         need(apps.SecForms, apps.Edit),
	"POST /apps/{app}/form":                            need(apps.SecForms, apps.Edit),
	"GET /apps/{app}/form/{form}":                      need(apps.SecForms, apps.View),
	"POST /apps/{app}/form/{form}":                     need(apps.SecForms, apps.Edit),
	"POST /apps/{app}/form/{form}/delete":              need(apps.SecForms, apps.Manage),
	"GET /apps/{app}/submissions/{form}":               need(apps.SecForms, apps.View),
	"GET /apps/{app}/submissions/{form}/export":        need(apps.SecForms, apps.View),
	"POST /apps/{app}/submissions/{form}/{sub}/delete": need(apps.SecForms, apps.Manage),
	"/apps/{app}/forms/api/{path...}":                  {Section: apps.SecForms, Proxy: true},

	// Scripting.
	"/apps/{app}/scripts-api/{path...}":        {Section: apps.SecScripts, Proxy: true},
	"GET /apps/{app}/scripts/{script}":         need(apps.SecScripts, apps.View),
	"POST /apps/{app}/scripts/{script}":        need(apps.SecScripts, apps.Edit),
	"POST /apps/{app}/scripts/{script}/delete": need(apps.SecScripts, apps.Manage),
	"GET /apps/{app}/scripts/{script}/runs":    need(apps.SecScripts, apps.View),

	// The vault is not shared yet: its owner's alone (no entry would say
	// the same; it is written down so that the test knows it is meant).
	"GET /apps/{app}/vault/{vault}":                                        {Owner: true},
	"POST /apps/{app}/vault/{vault}/rename":                                {Owner: true},
	"POST /apps/{app}/vault/{vault}/delete":                                {Owner: true},
	"GET /apps/{app}/vault/{vault}/audit":                                  {Owner: true},
	"GET /apps/{app}/vault/{vault}/new":                                    {Owner: true},
	"POST /apps/{app}/vault/{vault}/secrets":                               {Owner: true},
	"GET /apps/{app}/vault/{vault}/secrets/{secret}":                       {Owner: true},
	"POST /apps/{app}/vault/{vault}/secrets/{secret}":                      {Owner: true},
	"POST /apps/{app}/vault/{vault}/secrets/{secret}/delete":               {Owner: true},
	"POST /apps/{app}/vault/{vault}/secrets/{secret}/versions/{n}/restore": {Owner: true},
	"POST /apps/{app}/vault/{vault}/secrets/{secret}/reveal":               {Owner: true},
	"POST /apps/{app}/vault/{vault}/secrets/{secret}/services":             {Owner: true},

	// luna-studio signs in as a person and has in a project what that
	// person has in the dashboard: the same sections and levels as the
	// dashboard's own proxies above.
	"/studio/v1/apps/{app}/pages/api/{path...}": {Section: apps.SecTemplates, Proxy: true},
	"/studio/v1/apps/{app}/files/api/{path...}": {Section: apps.SecFiles, Proxy: true},
	"/studio/v1/apps/{app}/forms/api/{path...}": {Section: apps.SecForms, Proxy: true},
}

// NeedOf is what the request needs of its project. A route that is not
// in the table is the owner's alone.
func NeedOf(r *http.Request, path string) Need {
	n, ok := Needs[strings.TrimSpace(r.Pattern)]
	if !ok {
		return Need{Owner: true}
	}
	if n.Proxy {
		n.Section, n.Level = proxyNeed(n.Section, r.Method, path)
	}
	return n
}

// proxyNeed reads a forwarded call: reading is "view", deleting "manage",
// making live "publish", anything else "edit". The page editor's calls
// for the data (content/…) belong to Pages and Custom Fields, and the
// site's lock to Settings.
func proxyNeed(section, method, path string) (string, apps.Level) {
	p := "/" + strings.Trim(path, "/") + "/"
	read := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
	if section == apps.SecTemplates {
		switch {
		case strings.HasPrefix(p, "/content/templates/"):
			section = apps.SecFields
		case strings.HasPrefix(p, "/content/"):
			section = apps.SecPages
		case strings.HasPrefix(p, "/editor/site/lock/"):
			if read {
				return apps.SecSettings, apps.View
			}
			return apps.SecSettings, apps.Manage
		}
	}
	switch {
	case read:
		return section, apps.View
	case method == http.MethodDelete:
		return section, apps.Manage
	}
	for _, word := range []string{"/publish/", "/unpublish/", "/restore/", "/activate/", "/pause/", "/resume/", "/run/", "/runs/"} {
		if strings.Contains(p, word) {
			return section, apps.Publish
		}
	}
	return section, apps.Edit
}
