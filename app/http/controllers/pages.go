package controllers

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"fullstack"
	auth "fullstack-passport"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/formsapi"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/models"
	"luna-dashboard/app/pagesapi"
)

// Pages serves an application's site, kept by luna-pages: the page editor
// (GrapesJS with grapesjs-pages and grapesjs-storage, talking to luna-pages
// through the dashboard), previews, and quick forms for entries.
type Pages struct{ App *fullstack.App }

func (h Pages) client() (*pagesapi.Client, error) { return fullstack.Make[*pagesapi.Client](h.App) }

// current is the developer's application of {app} (404 for anyone else's)
// and the luna-pages client.
func (h Pages) current(c *web.Ctx) (*pagesapi.Client, *models.Application, error) {
	_, a, err := Apps(h).current(c)
	if err != nil {
		return nil, nil, err
	}
	cl, err := h.client()
	return cl, a, err
}

func pagesURL(a *models.Application) string { return "/apps/" + a.PublicID + "/pages" }

func entryURL(a *models.Application, id string) string {
	return pagesURL(a) + "/entries/" + url.PathEscape(id)
}

// unavailable is the page shown when luna-pages cannot be asked.
func (h Pages) unavailable(c *web.Ctx, a *models.Application, err error) error {
	msg := "luna-pages cannot be reached right now. Try again in a moment."
	if errors.Is(err, pagesapi.ErrNotConfigured) {
		msg = "luna-pages is not connected to this dashboard (LUNA_PAGES_URL and LUNA_PAGES_TOKEN)."
	}
	h.App.Log.Error("pages: luna-pages", "error", err)
	return c.HTML(http.StatusBadGateway, "pages/apps/pages/unavailable", page(h.App, c, map[string]any{"Application": a, "Message": msg}))
}

/* ---------------- the editor ---------------- */

// blockLabels are the plugins' block labels and categories as they name
// them; the editor shows them through the dashboard's catalogue.
var blockLabels = []string{
	"Basic", "Forms", "forms", "Extra", "Storage",
	"Link Block", "Quote", "Text section", "1 Column", "2 Columns", "3 Columns", "2 Columns 3/7",
	"Text", "Link", "Image", "Video", "Map",
	"Form", "Input", "Textarea", "Select", "Button", "Checkbox", "Radio",
	"Navbar", "Tabs", "Countdown", "Custom Code", "Tooltip", "Typed", "My files",
}

// buttonTitles are tooltips for the panel buttons, by command id.
var buttonTitles = map[string]string{
	"set-device-desktop": "Desktop", "set-device-tablet": "Tablet", "set-device-mobile": "Mobile",
	"sw-visibility": "Show element borders", "preview": "Preview the design", "fullscreen": "Full screen",
	"export-template": "View code", "undo": "Undo", "redo": "Redo", "gjs-open-import-webpage": "Import HTML",
	"canvas-clear": "Clear the canvas", "gca-open-picker-btn": "Insert from cloud",
	"open-sm": "Styles", "open-tm": "Settings of the element", "open-layers": "Layers", "open-blocks": "Blocks",
	"pages-manager": "Pages", "content-storage": "Content",
}

func editorLabels(l *locale.Lang) map[string]string {
	out := map[string]string{}
	for _, s := range blockLabels {
		if t := l.T(s); t != s {
			out[s] = t
		}
	}
	return out
}

// editorWords are the texts luna-editor.js shows itself (the status bar,
// uploads, the preview), in the dashboard's language.
func editorWords(l *locale.Lang) map[string]string {
	return map[string]string{
		"uploadFailed":      l.T("Upload failed:"),
		"imagesOnly":        l.T("Only images can be used here."),
		"saving":            l.T("Saving…"),
		"offline":           l.T("Offline: changes wait in this browser and go out when luna-pages is back."),
		"error":             l.T("Saving failed; retrying. See the console."),
		"conflict":          l.T("Changed elsewhere: resolve the conflict in the panel."),
		"saved":             l.T("All changes saved"),
		"noCustomCode":      l.T("Scripts and stylesheet links were left out: the site does not allow custom code (custom_code in the site's settings)."),
		"fieldNoElement":    l.T("The field %s has no element in the template.", "{name}"),
		"publishedWarnings": l.T("Published with warnings:"),
		"published":         l.T("Published"),
		"openFirst":         l.T("Open a page or an entry first."),
		"noPreview":         l.T("Layouts, templates and the site have no preview: open a page."),
		"exportZip":         l.T("Export ZIP"),
		"desktop":           l.T("Desktop"),
		"tablet":            l.T("Tablet"),
		"mobile":            l.T("Mobile"),
	}
}

func editorTitles(l *locale.Lang) map[string]string {
	out := make(map[string]string, len(buttonTitles))
	for id, s := range buttonTitles {
		out[id] = l.T(s)
	}
	return out
}

// Editor is the page editor: a whole-window page outside the dashboard's
// layout.
func (h Pages) Editor(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if !cl.Configured() {
		return h.unavailable(c, a, pagesapi.ErrNotConfigured)
	}
	files, err := EditorBundle()
	if err != nil {
		return err
	}
	// The load order comes with the bundle (luna-studio's manifest).
	load, err := EditorLoadOrder()
	if err != nil {
		return err
	}
	urls := func(names []string) []string {
		out := make([]string, len(names))
		for i, n := range names {
			out[i] = files[n].URL()
		}
		return out
	}
	l := locale.Detect(c.R)
	// The asset manager lists and uploads the application's images in
	// luna-files, when it is connected.
	var assets any
	if fc, err := fullstack.Make[*filesapi.Client](h.App); err == nil && fc.Configured() {
		assets = map[string]any{"api": filesURL(a) + "/api", "max": fc.MaxUpload(), "browser": filesURL(a)}
	}
	// grapesjs-forms keeps the forms in luna-forms (its REST store through
	// api/) and points them at where the published site posts, when
	// luna-forms is connected; otherwise the editor keeps them in the page.
	var forms any
	if fm, err := fullstack.Make[*formsapi.Client](h.App); err == nil && fm.Configured() {
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		info, err := fm.Info(ctx, a.PublicID)
		cancel()
		if err != nil {
			h.App.Log.Error("forms: info", "error", err)
		} else {
			forms = map[string]any{"api": formsURL(a) + "/api", "submitUrl": info.SubmitURL, "runtime": info.RuntimeURL, "files": info.Files, "submissions": "/forms?project=" + a.PublicID}
		}
	}
	// What the person may do with the designs here: the bar says so when
	// it is less than everything, and a refused call says why (the rule
	// is the proxy's, access.go; this only explains).
	level, notice := apps.Manage, ""
	if svc, err := fullstack.Make[*apps.Service](h.App); err == nil {
		if uid, err := userID(c); err == nil {
			if acc, err := svc.AccessOf(c.Context(), uid, a); err == nil {
				level = acc.Level(apps.SecTemplates)
			}
		}
	}
	switch level {
	case apps.View:
		notice = l.T("View only: what you change here is not saved.")
	case apps.Edit:
		notice = l.T("You can change the designs; publishing and deleting are not in your role.")
	case apps.Publish:
		notice = l.T("Deleting is not in your role.")
	}
	cfg, err := json.Marshal(map[string]any{
		"level": level.String(),
		// What the status line says when a call is refused for the level it needed.
		"denied": map[string]string{
			"scope":   l.T("Your role reaches the data of some pages only: edit it in the dashboard's Pages, not here."),
			"edit":    l.T("Not saved: your role only lets you look here."),
			"publish": l.T("Not done: publishing is not in your role."),
			"manage":  l.T("Not done: deleting is not in your role."),
		},
		"files": assets,
		"forms": forms,
		"app":   a.PublicID,
		"lang":  l.Code(),
		// GrapesJS' own messages for a language its bundle lacks (Ukrainian).
		"grapesLocale": l.EditorMessages(),
		"fonts":        "/editor/fonts",
		// The plugins' block labels and categories, and titles for the
		// panel buttons, in the dashboard's language (GrapesJS' own
		// locale covers the rest; plugins without one stay English).
		"labels": editorLabels(l),
		"titles": editorTitles(l),
		"words":  editorWords(l),
		"name":   a.Name,
		"api":    pagesURL(a) + "/api",
		"pages":  pagesURL(a),
		"back":   "/apps/" + a.PublicID,
		// The page to open first (Templates' Edit): an id, nothing else.
		"open":     openID(c.Query("open")),
		"csrf":     auth.CSRFToken(c),
		"grapesjs": files["grapes.min.js"].Version,
		// GrapesJS loads Font Awesome from a CDN unless told where it is.
		"icons": files["font-awesome.min.css"].URL(),
		// grapesjs-darkreader's preview loads Dark Reader from the bundle, not jsDelivr.
		"darkreader": files["darkreader.js"].URL(),
		// grapesjs-storage's HTML fields: Jodit from the bundle.
		"jodit": map[string]string{"js": files["jodit.fat.min.js"].URL(), "css": files["jodit.fat.min.css"].URL()},
		"tui":   map[string][]string{"script": urls(load.TUIScripts), "style": urls(load.TUIStyles)},
		// grapesjs-cloud-assets' sign-in popups come back here.
		"callbacks": map[string]string{
			"dropbox":   "/assets/editor/dropbox-callback.html",
			"microsoft": "/assets/editor/microsoft-callback.html",
		},
	})
	if err != nil {
		return err
	}
	c.W.Header().Set("Cache-Control", "no-store")
	return c.HTML(http.StatusOK, "pages/apps/pages/editor", page(h.App, c, map[string]any{
		"Application": a,
		"Notice":      notice,
		"ViewOnly":    level < apps.Edit,
		"Scripts":     urls(load.Scripts),
		"Styles":      urls(load.Styles),
		// JSON in a <script type="application/json">: html/template keeps it
		// JSON-escaped (no "</script>" can close the element).
		"Config": template.JS(cfg),
		// The footer: the editor's luna-studio release.
		"Studio": EditorStudio(),
	}))
}

// API forwards one request of the editor to luna-pages' internal API for
// the application: the editor contract (grapesjs-pages), the content API
// (grapesjs-storage) and the read API. The developer's session and CSRF
// token are checked here; luna-pages gets the service token.
func (h Pages) API(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	path := c.Param("path")
	if !pagesapi.Allowed(c.R.Method, path) {
		return web.ErrNotFound
	}
	if err := cl.Forward(c.W, c.R, a.PublicID, path); err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			return web.Error(http.StatusRequestEntityTooLarge, "The request body is too large.")
		case c.Written():
			h.App.Log.Error("pages: forwarding", "error", err)
			return nil
		case errors.Is(err, pagesapi.ErrNotConfigured):
			return web.Error(http.StatusBadGateway, "luna-pages is not connected to this dashboard.")
		default:
			h.App.Log.Error("pages: forwarding", "error", err)
			return web.Error(http.StatusBadGateway, "luna-pages cannot be reached right now.")
		}
	}
	return nil
}

// Preview shows a page or an entry as the site would: the published design,
// an entry's draft values. It runs under a sandbox CSP, so a page's own
// scripts (sites that allow custom code) run in an opaque origin, away from
// the dashboard's cookies.
func (h Pages) Preview(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(c.Query("id"))
	if id == "" {
		return web.ErrNotFound
	}
	r, err := cl.Render(c.Context(), a.PublicID, id, true)
	if errors.Is(err, pagesapi.ErrNotFound) {
		return c.HTML(http.StatusNotFound, "pages/apps/pages/unpublished", page(h.App, c, map[string]any{"Application": a}))
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	hd := c.W.Header()
	hd.Set("Content-Security-Policy", "sandbox allow-scripts allow-popups allow-forms")
	hd.Set("Cache-Control", "no-store")
	return c.HTML(http.StatusOK, "pages/apps/pages/preview", map[string]any{
		"Title": r.Title,
		// luna-pages sanitized both when they were published.
		"HTML": template.HTML(r.HTML),
		"CSS":  template.CSS(r.CSS),
	})
}

/* ---------------- quick forms for entries ---------------- */

type newEntryForm struct {
	// Page is the page whose fields the new one is filled in through (and
	// whose design it shows); Template is the older way to name it.
	Page     string `form:"page" validate:"max=64"`
	Template string `form:"template" validate:"max=64"`
	Name     string `form:"name" validate:"required,max=200"`
	Slug     string `form:"slug" validate:"max=255"`
}

// RecordRow is a page filled in through a page's fields.
type RecordRow struct {
	pagesapi.Entry
	// Own: the entry of the page itself (its own data): not deleted here.
	Own bool
}

// fieldsOf finds the custom fields of a page: the template its own entry
// (the page's id) names. ok is false when the page has none.
func fieldsOf(ctx context.Context, cl *pagesapi.Client, app string, p pagesapi.Page) (pagesapi.Template, bool, error) {
	id := ""
	if e, err := cl.Entry(ctx, app, p.ID); err == nil {
		id = e.TemplateID
	} else if !errors.Is(err, pagesapi.ErrNotFound) {
		return pagesapi.Template{}, false, err
	}
	if id == "" && p.TemplateID != nil {
		id = *p.TemplateID
	}
	if id == "" {
		return pagesapi.Template{}, false, nil
	}
	t, err := cl.Template(ctx, app, id)
	if errors.Is(err, pagesapi.ErrNotFound) {
		return t, false, nil
	}
	return t, err == nil, err
}

// Entries is GET /apps/{app}/pages/entries?page=<id>: the pages filled in
// through one page's custom fields — a flat list (they all show that
// page's design), with adding, editing and deleting. It is the popup of
// the Pages list; without a page it is the list itself.
func (h Pages) Entries(c *web.Ctx) error { return h.entries(c, http.StatusOK, nil, newEntryForm{}) }

func (h Pages) entries(c *web.Ctx, status int, errs validation.Errors, in newEntryForm) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	id := cmp.Or(in.Page, c.Query("page"))
	if id == "" {
		return c.Redirect(http.StatusSeeOther, "/pages?project="+a.PublicID)
	}
	owner, err := cl.Page(c.Context(), a.PublicID, id)
	if errors.Is(err, pagesapi.ErrNotFound) || (err == nil && owner.DataOf != nil) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	if err := h.reach(c, cl, a, owner.ID); err != nil {
		return err
	}
	t, has, err := fieldsOf(c.Context(), cl, a.PublicID, owner)
	if err != nil {
		return h.unavailable(c, a, err)
	}
	var rows []RecordRow
	if has {
		pages, err := cl.Pages(c.Context(), a.PublicID)
		if err != nil {
			return h.unavailable(c, a, err)
		}
		byID := map[string]pagesapi.Page{}
		for _, p := range pages {
			byID[p.ID] = p
		}
		all, err := cl.Entries(c.Context(), a.PublicID, t.ID)
		if err != nil {
			return h.unavailable(c, a, err)
		}
		for _, e := range all {
			p, isPage := byID[e.ID]
			switch {
			case e.ID == owner.ID:
			case isPage && p.DataOf != nil && *p.DataOf == owner.ID:
			default:
				continue // another page's, or an entry without a page
			}
			if isPage {
				e.Slug, e.Status = p.Slug, p.Status
			}
			rows = append(rows, RecordRow{Entry: e, Own: e.ID == owner.ID})
		}
	}
	// The newest first, the page's own data on top.
	slices.SortStableFunc(rows, func(x, y RecordRow) int {
		return cmp.Or(cmp.Compare(boolInt(y.Own), boolInt(x.Own)), y.UpdatedAt.Compare(x.UpdatedAt))
	})
	l := locale.Detect(c.R)
	return c.HTML(status, "pages/apps/pages/entries", page(h.App, c, map[string]any{
		"Application": a, "Page": owner, "Fields": t, "HasFields": has, "Rows": rows,
		"Errors": errs, "Form": in, "Adding": c.Query("add") != "" || errs != nil, "URL": pagesURL(a),
		"Did": c.Query("saved"), "Bulk": newBulk(c, l, "pages"),
	}))
}

// CreateEntry makes an entry of a template and opens its form.
func (h Pages) CreateEntry(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	var in newEntryForm
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := validation.ErrorsOf(err); ok {
			return h.entries(c, http.StatusUnprocessableEntity, errs, in)
		}
		return err
	}
	// An entry is a data record (grapesjs-storage 1.x): a page of its own
	// that shows the design of the page whose fields it is filled in through.
	var t pagesapi.Template
	var owner *pagesapi.Page
	if in.Page != "" {
		p, err := cl.Page(c.Context(), a.PublicID, in.Page)
		if errors.Is(err, pagesapi.ErrNotFound) || (err == nil && p.DataOf != nil) {
			return web.ErrNotFound
		}
		if err != nil {
			return h.unavailable(c, a, err)
		}
		var has bool
		if t, has, err = fieldsOf(c.Context(), cl, a.PublicID, p); err != nil {
			return h.unavailable(c, a, err)
		} else if !has {
			return h.entries(c, http.StatusUnprocessableEntity, validation.Errors{"name": {"This page has no custom fields yet: add them first."}}, in)
		}
		owner = &p
	} else {
		var err error
		if t, err = cl.Template(c.Context(), a.PublicID, in.Template); errors.Is(err, pagesapi.ErrNotFound) || in.Template == "" {
			return web.Error(http.StatusUnprocessableEntity, "No such template.")
		} else if err != nil {
			return h.unavailable(c, a, err)
		}
		if owner, err = templatePage(c.Context(), cl, a.PublicID, t.ID); err != nil {
			return h.unavailable(c, a, err)
		}
		if owner == nil {
			return web.Error(http.StatusUnprocessableEntity, "No page shows this template yet.")
		}
		in.Page = owner.ID
	}
	if err := h.reach(c, cl, a, owner.ID); err != nil {
		return err
	}
	values := map[string]json.RawMessage{}
	for _, f := range t.Fields {
		if len(f.Default) > 0 {
			values[f.Name] = f.Default
		}
	}
	name := strings.TrimSpace(in.Name)
	slug := recordSlug(owner.Slug, strings.TrimSpace(in.Slug), name)
	id := newID()
	if _, err := cl.PutPage(c.Context(), a.PublicID, id, pagesapi.PageWrite{Name: name, Slug: &slug, DataOf: &owner.ID}); err != nil {
		if errs, ok := pagesErrors(err); ok {
			return h.entries(c, http.StatusUnprocessableEntity, errs, in)
		}
		return h.unavailable(c, a, err)
	}
	e, err := cl.PutEntry(c.Context(), a.PublicID, id, pagesapi.EntryWrite{TemplateID: t.ID, Name: name, Slug: &slug, Values: values}, 0)
	if err != nil {
		_ = cl.DeletePage(c.Context(), a.PublicID, id) // no page without its data
		if errs, ok := pagesErrors(err); ok {
			return h.entries(c, http.StatusUnprocessableEntity, errs, in)
		}
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, frameURL(c, entryURL(a, e.ID)))
}

type newPageForm struct {
	Name string `form:"name" validate:"required,max=200"`
	Slug string `form:"slug" validate:"max=255"`
}

// CreatePage is POST /apps/{app}/pages/new: an empty page (a design to be
// drawn in the page editor), added from the Pages list.
func (h Pages) CreatePage(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	var in newPageForm
	back := "/pages?project=" + a.PublicID
	if err := validation.Bind(c, &in); err != nil {
		if _, ok := validation.ErrorsOf(err); ok {
			return c.Redirect(http.StatusSeeOther, back+"&saved=page-failed")
		}
		return err
	}
	name := strings.TrimSpace(in.Name)
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = slugify(name)
	}
	if !strings.HasPrefix(slug, "/") {
		slug = "/" + slug
	}
	if _, err := cl.PutPage(c.Context(), a.PublicID, newID(), pagesapi.PageWrite{Name: name, Slug: &slug}); err != nil {
		if _, ok := pagesErrors(err); ok {
			return c.Redirect(http.StatusSeeOther, back+"&saved=page-failed")
		}
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, back+"&saved=page")
}

// Entry is an entry's form.
func (h Pages) Entry(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := h.reach(c, cl, a, c.Param("entry")); err != nil {
		return err
	}
	if p, ok, err := h.plain(c, cl, a); err != nil {
		return err
	} else if ok {
		vals, err := cl.PageValues(c.Context(), a.PublicID, p.ID)
		if err != nil {
			return h.unavailable(c, a, err)
		}
		return h.plainForm(c, a, http.StatusOK, p, seoOf(vals), nil)
	}
	e, t, err := h.load(c, cl, a)
	if err != nil {
		return err
	}
	// The entry of a page (a record, or a page with data of its own): the
	// page's SEO values are edited with it.
	var seo *SEOForm
	if _, err := cl.Page(c.Context(), a.PublicID, e.ID); err == nil {
		vals, err := cl.PageValues(c.Context(), a.PublicID, e.ID)
		if err != nil {
			return h.unavailable(c, a, err)
		}
		f := seoOf(vals)
		seo = &f
	}
	return h.entry(c, a, http.StatusOK, t, e, e.Values, nil, "", seo)
}

func (h Pages) load(c *web.Ctx, cl *pagesapi.Client, a *models.Application) (pagesapi.Entry, pagesapi.Template, error) {
	e, err := cl.Entry(c.Context(), a.PublicID, c.Param("entry"))
	if errors.Is(err, pagesapi.ErrNotFound) {
		return e, pagesapi.Template{}, web.ErrNotFound
	}
	if err != nil {
		return e, pagesapi.Template{}, h.unavailable(c, a, err)
	}
	t, err := cl.Template(c.Context(), a.PublicID, e.TemplateID)
	if err != nil && !errors.Is(err, pagesapi.ErrNotFound) {
		return e, t, h.unavailable(c, a, err)
	}
	return e, t, nil
}

func (h Pages) entry(c *web.Ctx, a *models.Application, status int, t pagesapi.Template, e pagesapi.Entry,
	values map[string]json.RawMessage, errs validation.Errors, notice string, seo *SEOForm) error {
	// The list the entry is in: the pages of the page whose design it
	// shows, or of the page itself (its own data).
	owner := h.ownerOf(c, a, e.ID)
	listURL, listName := "", ""
	if owner != nil {
		listURL, listName = pagesURL(a)+"/entries?page="+owner.ID, owner.Name
	} else if cl, err := h.client(); err == nil {
		if p, err := cl.Page(c.Context(), a.PublicID, e.ID); err == nil {
			listURL, listName = pagesURL(a)+"/entries?page="+p.ID, p.Name
		}
	}
	return c.HTML(status, "pages/apps/pages/entry", page(h.App, c, map[string]any{
		"Application": a,
		"Template":    t,
		"Entry":       e,
		"Inputs":      fieldInputs(t.Fields, values, errs, "v."),
		"Errors":      errs,
		"Notice":      notice,
		"SEO":         seo,
		"Choices":     h.recordTemplates(c, a, e),
		"Did":         c.Query("saved"),
		"URL":         entryURL(a, e.ID),
		"PagesURL":    pagesURL(a),
		"Owner":       owner,
		"ListURL":     listURL,
		"ListName":    listName,
	}))
}

// ownerOf is the page whose design a record shows (nil for a page's own
// data): the record's list is that page's, and so is its default SEO.
func (h Pages) ownerOf(c *web.Ctx, a *models.Application, id string) *pagesapi.Page {
	cl, err := h.client()
	if err != nil {
		return nil
	}
	p, err := cl.Page(c.Context(), a.PublicID, id)
	if err != nil || p.DataOf == nil {
		return nil
	}
	o, err := cl.Page(c.Context(), a.PublicID, *p.DataOf)
	if err != nil {
		return nil
	}
	return &o
}

// RecordTemplate is a template a record can be moved to: one that a page
// shows (the record takes that page's design).
type RecordTemplate struct {
	ID, Name string
	Owner    string // the page that shows it
}

// recordTemplates lists the templates the record could use instead (nil
// for an entry that is not a page, or when there is nothing to pick).
func (h Pages) recordTemplates(c *web.Ctx, a *models.Application, e pagesapi.Entry) []RecordTemplate {
	cl, err := h.client()
	if err != nil {
		return nil
	}
	pages, err := cl.Pages(c.Context(), a.PublicID)
	if err != nil {
		return nil
	}
	record := false
	for _, p := range pages {
		if p.ID == e.ID && p.DataOf != nil {
			record = true
		}
	}
	if !record {
		return nil
	}
	entries, err := cl.Entries(c.Context(), a.PublicID, "")
	if err != nil {
		return nil
	}
	templates, err := cl.Templates(c.Context(), a.PublicID)
	if err != nil {
		return nil
	}
	owner, _ := templateUse(pages, entries)
	acc, err := accessIn(h.App, c, a)
	if err != nil {
		return nil
	}
	var out []RecordTemplate
	for _, t := range templates {
		if p := owner[t.ID]; p != nil && acc.Sees(apps.SecPages, p.ID) {
			out = append(out, RecordTemplate{ID: t.ID, Name: t.Name, Owner: p.ID})
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// SaveEntry saves the form as the entry's draft.
func (h Pages) SaveEntry(c *web.Ctx) error { return h.saveEntry(c, false) }

// PublishEntry saves the form and publishes the entry.
func (h Pages) PublishEntry(c *web.Ctx) error { return h.saveEntry(c, true) }

// plain finds the page of {entry} when it has no data (no entry of its
// own): only its SEO values are edited here.
func (h Pages) plain(c *web.Ctx, cl *pagesapi.Client, a *models.Application) (pagesapi.Page, bool, error) {
	id := c.Param("entry")
	// only=seo: the page's SEO alone, whether it has data or not (the
	// default SEO of a design, in the Pages list).
	if c.R.FormValue("only") == "seo" {
		p, err := cl.Page(c.Context(), a.PublicID, id)
		if errors.Is(err, pagesapi.ErrNotFound) {
			return p, false, web.ErrNotFound
		}
		if err != nil {
			return p, false, h.unavailable(c, a, err)
		}
		return p, true, nil
	}
	if _, err := cl.Entry(c.Context(), a.PublicID, id); !errors.Is(err, pagesapi.ErrNotFound) {
		if err != nil {
			return pagesapi.Page{}, false, h.unavailable(c, a, err)
		}
		return pagesapi.Page{}, false, nil
	}
	p, err := cl.Page(c.Context(), a.PublicID, id)
	if errors.Is(err, pagesapi.ErrNotFound) || (err == nil && p.DataOf != nil) {
		return p, false, nil
	}
	if err != nil {
		return p, false, h.unavailable(c, a, err)
	}
	return p, true, nil
}

func (h Pages) plainForm(c *web.Ctx, a *models.Application, status int, p pagesapi.Page, seo SEOForm, errs validation.Errors) error {
	return c.HTML(status, "pages/apps/pages/seo", page(h.App, c, map[string]any{
		"Application": a, "Page": p, "SEO": seo, "Errors": errs, "Did": c.Query("saved"),
		"URL": entryURL(a, p.ID), "PagesURL": pagesURL(a), "Only": c.R.FormValue("only") == "seo",
		"Records": h.recordsOf(c, a, p),
	}))
}

// recordsOf counts the pages that show p's design (its SEO is their default).
func (h Pages) recordsOf(c *web.Ctx, a *models.Application, p pagesapi.Page) int {
	cl, err := h.client()
	if err != nil || p.DataOf != nil {
		return 0
	}
	pages, err := cl.Pages(c.Context(), a.PublicID)
	if err != nil {
		return 0
	}
	n := 0
	for _, x := range pages {
		if x.DataOf != nil && *x.DataOf == p.ID {
			n++
		}
	}
	return n
}

// savePlain saves the SEO values of a page without data.
func (h Pages) savePlain(c *web.Ctx, cl *pagesapi.Client, a *models.Application, p pagesapi.Page, publish bool) error {
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	f, vals, errs := seoFromForm(c.R.PostForm, nil)
	if len(errs) > 0 {
		return h.plainForm(c, a, http.StatusUnprocessableEntity, p, f, errs)
	}
	err := cl.SetValues(c.Context(), a.PublicID, p.ID, vals)
	if err == nil && publish {
		err = cl.PublishValues(c.Context(), a.PublicID, p.ID)
	}
	if err != nil {
		if e, ok := pagesErrors(err); ok {
			return h.plainForm(c, a, http.StatusUnprocessableEntity, p, f, e)
		}
		return h.unavailable(c, a, err)
	}
	to := entryURL(a, p.ID) + "?saved=" + map[bool]string{false: "draft", true: "published"}[publish]
	if c.R.FormValue("only") == "seo" {
		to += "&only=seo"
	}
	return c.Redirect(http.StatusSeeOther, frameURL(c, to))
}

func (h Pages) saveEntry(c *web.Ctx, publish bool) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := h.reach(c, cl, a, c.Param("entry")); err != nil {
		return err
	}
	if p, ok, err := h.plain(c, cl, a); err != nil {
		return err
	} else if ok {
		return h.savePlain(c, cl, a, p, publish)
	}
	e, t, err := h.load(c, cl, a)
	if err != nil {
		return err
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	form := c.R.PostForm
	values, errs := formValues(t.Fields, form, "v.")
	name := strings.TrimSpace(form.Get("name"))
	slug := strings.TrimSpace(form.Get("slug"))
	if name == "" {
		errs = add(errs, "name", "Give the entry a name.")
	}
	// The page's SEO block, when the form has one (a record).
	var seo *SEOForm
	var seoValues map[string]json.RawMessage
	if form.Get("seo") != "" {
		var f SEOForm
		f, seoValues, errs = seoFromForm(form, errs)
		seo = &f
	}
	version, _ := strconv.ParseInt(form.Get("version"), 10, 64)
	shown := e
	shown.Name, shown.Slug = name, slug
	if len(errs) > 0 {
		return h.entry(c, a, http.StatusUnprocessableEntity, t, shown, values, errs, "", seo)
	}
	// Another template: the record takes its fields and its page's design.
	// The values of fields the two share (by name) stay; the rest is kept
	// by luna-pages and comes back with the old template.
	write := pagesapi.EntryWrite{Name: name, Slug: &slug, Values: values}
	var moveTo *string
	if to := form.Get("template"); to != "" && to != e.TemplateID {
		for _, rt := range h.recordTemplates(c, a, e) {
			if rt.ID == to {
				write.TemplateID, moveTo = to, &rt.Owner
			}
		}
		if moveTo == nil {
			return h.entry(c, a, http.StatusUnprocessableEntity, t, shown, values, validation.Errors{"template": {"No such template."}}, "", seo)
		}
	}
	saved, err := cl.PutEntry(c.Context(), a.PublicID, e.ID, write, version)
	// A data record's page carries the title and the address; publishing it
	// publishes the data with it. An entry without a page (before
	// grapesjs-storage 1.x) is published by itself.
	if err == nil {
		var rec pagesapi.Page
		rec, err = cl.Page(c.Context(), a.PublicID, e.ID)
		// The page's SEO values: written by themselves, so that the page's
		// layout, address and version are not touched.
		if err == nil && seoValues != nil {
			err = cl.SetValues(c.Context(), a.PublicID, e.ID, seoValues)
		}
		switch {
		case err != nil && !errors.Is(err, pagesapi.ErrNotFound):
		case errors.Is(err, pagesapi.ErrNotFound) || rec.DataOf == nil:
			// An entry without a page, or the data of a page with its own
			// design: the design is published in the page editor; here the
			// data goes live, and the page's values with it.
			err = nil
			if publish {
				_, err = cl.PublishEntry(c.Context(), a.PublicID, e.ID, saved.Version)
				if err == nil && seoValues != nil {
					err = cl.PublishValues(c.Context(), a.PublicID, e.ID)
				}
			}
		default:
			dataOf := rec.DataOf
			if moveTo != nil {
				dataOf = moveTo
			}
			if rec.Name != name || rec.Slug != slug || moveTo != nil {
				_, err = cl.PutPage(c.Context(), a.PublicID, e.ID, pagesapi.PageWrite{Name: name, Slug: &slug, DataOf: dataOf})
			}
			if err == nil && publish {
				err = cl.PublishPage(c.Context(), a.PublicID, e.ID)
			}
		}
	}
	switch {
	case errors.Is(err, pagesapi.ErrVersion):
		return h.entry(c, a, http.StatusConflict, t, shown, values, nil,
			"Someone changed this entry since you opened it (in the editor or another tab). Reload the page to see their version; your changes below are not saved.", seo)
	case err != nil:
		if errs, ok := pagesErrors(err); ok {
			if saved.ID != "" { // saved, but not published
				shown.Version, shown.Status = saved.Version, saved.Status
			}
			return h.entry(c, a, http.StatusUnprocessableEntity, t, shown, values, errs, "", seo)
		}
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, frameURL(c, entryURL(a, e.ID)+"?saved="+map[bool]string{false: "draft", true: "published"}[publish]))
}

// DeleteEntry deletes an entry.
func (h Pages) DeleteEntry(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := h.reach(c, cl, a, c.Param("entry")); err != nil {
		return err
	}
	if _, ok, err := h.plain(c, cl, a); err != nil {
		return err
	} else if ok {
		return web.Error(http.StatusForbidden, "A page without data is deleted in the page editor.")
	}
	e, _, err := h.load(c, cl, a)
	if err != nil {
		return err
	}
	// A data record's page goes, and its data with it.
	rec, err := cl.Page(c.Context(), a.PublicID, e.ID)
	switch {
	case err == nil && rec.DataOf != nil:
		err = cl.DeletePage(c.Context(), a.PublicID, e.ID)
	case err == nil || errors.Is(err, pagesapi.ErrNotFound):
		err = cl.DeleteEntry(c.Context(), a.PublicID, e.ID, e.Version)
	}
	if err != nil && !errors.Is(err, pagesapi.ErrNotFound) {
		return h.unavailable(c, a, err)
	}
	if rec.DataOf != nil {
		return c.Redirect(http.StatusSeeOther, frameURL(c, pagesURL(a)+"/entries?page="+*rec.DataOf+"&saved=deleted"))
	}
	return frameDone(c, "/pages?project="+a.PublicID)
}

// pagesErrors turns luna-pages' 422 into form errors: "field.price" is the
// field "price", "field.specs.0.name" the list item's field.
func pagesErrors(err error) (validation.Errors, bool) {
	var e *pagesapi.Error
	if !errors.As(err, &e) || e.Status != http.StatusUnprocessableEntity {
		return nil, false
	}
	out := validation.Errors{}
	for k, msgs := range e.Fields {
		out[strings.TrimPrefix(k, "field.")] = msgs
	}
	if len(out) == 0 {
		out["name"] = []string{e.Message}
	}
	return out, true
}

func add(errs validation.Errors, key, msg string) validation.Errors {
	if errs == nil {
		errs = validation.Errors{}
	}
	errs[key] = append(errs[key], msg)
	return errs
}

// templatePage is the page that has the template (its own data is of it):
// the design its data records show. nil: no page has it.
func templatePage(ctx context.Context, cl *pagesapi.Client, app, template string) (*pagesapi.Page, error) {
	pages, err := cl.Pages(ctx, app)
	if err != nil {
		return nil, err
	}
	entries, err := cl.Entries(ctx, app, template)
	if err != nil {
		return nil, err
	}
	of := map[string]bool{}
	for _, e := range entries {
		if e.TemplateID == template {
			of[e.ID] = true
		}
	}
	for i := range pages {
		if pages[i].DataOf == nil && of[pages[i].ID] {
			return &pages[i], nil
		}
	}
	return nil, nil
}

// recordSlug is a new data record's address: the one given (under the
// page's own when it is not a path), else the page's and the name's.
func recordSlug(owner, given, name string) string {
	base := strings.TrimRight(owner, "/")
	if given != "" {
		if strings.HasPrefix(given, "/") {
			return given
		}
		return base + "/" + given
	}
	return base + "/" + slugify(name)
}

// slugify is a name as an address segment: lower-case letters and digits
// joined by dashes (other letters are kept: luna-pages says what it takes).
func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	if b.Len() == 0 {
		return "item"
	}
	return b.String()
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// openID is the page the editor opens first, when the address names one
// (an id as luna-pages and the editor make them).
func openID(v string) string {
	if !openIDRe.MatchString(v) {
		return ""
	}
	return v
}

var openIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

/* ---------------- the site's tree ---------------- */

// Order is POST /apps/{app}/pages/order: a page is moved in the site's
// tree. Either a drop — "id" goes under "parent" ("" is the top), and
// "ids" are that parent's pages in their new order — or a step: "id" and
// "dir" (up, down) among its siblings.
func (h Pages) Order(c *web.Ctx) error { return h.order(c) }

// pageParent is the page a page sits under in the tree.
func pageParent(p pagesapi.Page) string {
	if p.ParentID != nil {
		return *p.ParentID
	}
	return ""
}

func (h Pages) order(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	form := c.R.PostForm
	pages, err := cl.Pages(c.Context(), a.PublicID)
	if err != nil {
		return h.unavailable(c, a, err)
	}
	byID := map[string]pagesapi.Page{}
	for _, p := range pages {
		byID[p.ID] = p
	}
	back := func(result string) error {
		// Back to the list the page was moved in: one project's or all.
		to := "/pages?project=" + a.PublicID
		if c.R.PostForm.Get("all") != "" {
			to = "/pages?"
		}
		return c.Redirect(http.StatusSeeOther, strings.TrimSuffix(to, "?")+map[bool]string{true: "?", false: "&"}[strings.HasSuffix(to, "?")]+"saved="+result)
	}
	id := form.Get("id")
	if _, ok := byID[id]; !ok {
		return back("order-failed")
	}
	parent := form.Get("parent")
	var ids []string
	if dir := form.Get("dir"); dir != "" {
		// A step among the siblings, in the order the tree shows them.
		parent = pageParent(byID[id])
		if _, ok := byID[parent]; !ok {
			parent = ""
		}
		var sibs []pagesapi.Page
		for _, p := range pages {
			if p.DataOf != nil {
				continue // filled in through a page's fields: not in the tree
			}
			up := pageParent(p)
			if _, ok := byID[up]; !ok {
				up = ""
			}
			if up == parent {
				sibs = append(sibs, p)
			}
		}
		slices.SortStableFunc(sibs, func(x, y pagesapi.Page) int {
			return cmp.Or(cmp.Compare(x.Position, y.Position), byString(x.Name, y.Name))
		})
		at := slices.IndexFunc(sibs, func(p pagesapi.Page) bool { return p.ID == id })
		to := at + map[string]int{"up": -1, "down": 1}[dir]
		if at < 0 || to < 0 || to >= len(sibs) || to == at {
			return back("order-same")
		}
		sibs[at], sibs[to] = sibs[to], sibs[at]
		for _, p := range sibs {
			ids = append(ids, p.ID)
		}
	} else {
		for _, x := range strings.Split(form.Get("ids"), ",") {
			if x = strings.TrimSpace(x); x != "" {
				ids = append(ids, x)
			}
		}
		if !slices.Contains(ids, id) || len(ids) > 500 {
			return back("order-failed")
		}
	}
	var up *string
	if parent != "" {
		if _, ok := byID[parent]; !ok {
			return back("order-failed")
		}
		up = &parent
	}
	items := make([]pagesapi.PageOrder, 0, len(ids))
	for i, x := range ids {
		if _, ok := byID[x]; !ok {
			return back("order-failed")
		}
		items = append(items, pagesapi.PageOrder{ID: x, ParentID: up, Position: i})
	}
	if err := cl.OrderPages(c.Context(), a.PublicID, items); err != nil {
		if _, ok := pagesErrors(err); ok || errors.Is(err, pagesapi.ErrNotFound) {
			return back("order-failed") // under itself, or gone meanwhile
		}
		return h.unavailable(c, a, err)
	}
	return back("order")
}
