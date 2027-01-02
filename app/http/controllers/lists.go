package controllers

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"fullstack"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/authapi"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/formsapi"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/models"
	"luna-dashboard/app/pagesapi"
	"luna-dashboard/app/scriptsapi"
	"luna-dashboard/app/sessions"
	"luna-dashboard/app/users"
)

// Lists are the sidebar's sections: one table each over the project the
// sidebar picked, or over every project of the developer. Each table sorts
// by its headers (?sort=&dir=), searches (?q=, the top bar), filters and
// pages (?page=, 25 rows).
type Lists struct {
	App    *fullstack.App
	Keeper *sessions.Keeper
}

const rowsPerPage = 25

// perProject caps what one project adds to a table (the services page
// their lists; the tables say when a project had more).
const perProject = 200

/* ---------------- what every list shares ---------------- */

// Col is a column header; sortable ones link to their sort.
type Col struct {
	Title    string
	URL      string // "" not sortable
	On, Desc bool
	Class    string
}

// Pager is the table's footer.
type Pager struct {
	From, To, Total  int
	PrevURL, NextURL string
}

// Problem is a project the list could not ask.
type Problem struct {
	Project string
	Message string
}

// Option is an option of a filter.
type Option struct {
	Value, Title string
	Selected     bool
}

// list is one request's view of a section.
type list struct {
	c        *web.Ctx
	l        *locale.Lang
	all      []models.Application // the developer's projects
	scope    []models.Application // the ones the table shows
	project  *models.Application
	q        string
	in       string   // the field the search looks in ("" — every one)
	ins      []Option // the fields it can look in
	sort     string
	desc     bool
	page     int
	mu       sync.Mutex
	problems []Problem
	more     []string // projects with more rows than perProject
	tick     *Bulk    // the list's bulk actions (nil: none)
	// creatable are the projects the signed-in person may add to in this
	// list's section (their own, and shared ones at "edit").
	creatable []models.Application
}

func (h Lists) open(c *web.Ctx, defSort string, defDesc bool) (*list, error) {
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return nil, err
	}
	uid, err := userID(c)
	if err != nil {
		return nil, err
	}
	// The developer's own projects and the ones shared with them that
	// have this list's section (the sidebar's key is the section's).
	shared, err := svc.AppsFor(c.Context(), uid, sectionOf(c.R.URL.Path), apps.View)
	all := make([]models.Application, 0, len(shared))
	var creatable []models.Application // the ones the section can be added to in
	for _, sh := range shared {
		all = append(all, sh.Application)
		if sh.Access.Can(sectionOf(c.R.URL.Path), apps.Edit) {
			creatable = append(creatable, sh.Application)
		}
	}
	if err != nil {
		return nil, err
	}
	ls := &list{c: c, l: locale.Detect(c.R), all: all, creatable: creatable, q: strings.TrimSpace(c.Query("q")), in: c.Query("in"), sort: c.Query("sort"), page: 1}
	ls.project = currentProject(c.R, all)
	if ls.project != nil {
		ls.scope = []models.Application{*ls.project}
	} else {
		ls.scope = all
	}
	if ls.sort == "" {
		ls.sort, ls.desc = defSort, defDesc
	} else {
		ls.desc = c.Query("dir") == "desc"
	}
	if n, err := strconv.Atoi(c.Query("page")); err == nil && n > 1 {
		ls.page = n
	}
	return ls, nil
}

// each runs fn for every project of the table, a few at a time; a failing
// project becomes a Problem and the others still show.
func (ls *list) each(fn func(ctx context.Context, a models.Application) error) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for _, a := range ls.scope {
		wg.Add(1)
		sem <- struct{}{}
		go func(a models.Application) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := fn(ls.c.Context(), a); err != nil {
				ls.mu.Lock()
				ls.problems = append(ls.problems, Problem{a.Name, serviceMessage(ls.l, err)})
				ls.mu.Unlock()
			}
		}(a)
	}
	wg.Wait()
	slices.SortFunc(ls.problems, func(a, b Problem) int { return cmp.Compare(a.Project, b.Project) })
}

func (ls *list) truncated(a models.Application) {
	ls.mu.Lock()
	ls.more = append(ls.more, a.Name)
	ls.mu.Unlock()
}

func serviceMessage(l *locale.Lang, err error) string {
	switch {
	case errors.Is(err, pagesapi.ErrNotConfigured):
		return l.T("luna-pages is not connected to this dashboard (LUNA_PAGES_URL and LUNA_PAGES_TOKEN).")
	case errors.Is(err, filesapi.ErrNotConfigured):
		return l.T("luna-files is not connected to this dashboard (LUNA_FILES_URL and LUNA_FILES_TOKEN).")
	case errors.Is(err, formsapi.ErrNotConfigured):
		return l.T("luna-forms is not connected to this dashboard (LUNA_FORMS_URL and LUNA_FORMS_TOKEN).")
	case errors.Is(err, scriptsapi.ErrNotConfigured):
		return l.T("luna-scripts is not connected to this dashboard (LUNA_SCRIPTS_URL and LUNA_SCRIPTS_TOKEN).")
	case errors.Is(err, authapi.ErrNotConfigured):
		return l.T("luna-auth is not connected to this dashboard (LUNA_AUTH_URL and LUNA_AUTH_TOKEN).")
	}
	return l.T("The service cannot be reached right now. Try again in a moment.")
}

// url is the list's address with some parameters changed ("" drops one).
func (ls *list) url(set map[string]string) string {
	v := url.Values{}
	for k, vals := range ls.c.R.URL.Query() {
		v[k] = vals
	}
	for k, val := range set {
		if val == "" {
			v.Del(k)
		} else {
			v.Set(k, val)
		}
	}
	if s := v.Encode(); s != "" {
		return ls.c.R.URL.Path + "?" + s
	}
	return ls.c.R.URL.Path
}

// cols makes the headers: key "" is not sortable.
func (ls *list) cols(defs ...[3]string) []Col {
	if ls.tick != nil { // the ticks of the bulk actions, first
		defs = append([][3]string{{"", "", "tick"}}, defs...)
	}
	out := make([]Col, len(defs))
	for i, d := range defs {
		key, title, class := d[0], d[1], d[2]
		col := Col{Title: ls.l.T(title), Class: class}
		if key != "" {
			col.On = ls.sort == key
			col.Desc = col.On && ls.desc
			dir := ""
			if col.On && !ls.desc {
				dir = "desc"
			}
			col.URL = ls.url(map[string]string{"sort": key, "dir": dir, "page": ""})
		}
		out[i] = col
	}
	return out
}

// sortBy sorts rows by the list's column (keys of by); unknown keys fall
// back to def.
func sortBy[T any](ls *list, rows []T, by map[string]func(a, b T) int, def string) {
	f, ok := by[ls.sort]
	if !ok {
		ls.sort = def
		f = by[def]
	}
	slices.SortStableFunc(rows, func(a, b T) int {
		if ls.desc {
			return f(b, a)
		}
		return f(a, b)
	})
}

// paged is the page of rows to show and the footer.
func paged[T any](ls *list, rows []T) ([]T, Pager) {
	total := len(rows)
	last := max(1, (total+rowsPerPage-1)/rowsPerPage)
	if ls.page > last {
		ls.page = last
	}
	from := (ls.page - 1) * rowsPerPage
	to := min(total, from+rowsPerPage)
	p := Pager{From: from + 1, To: to, Total: total}
	if total == 0 {
		p.From = 0
	}
	if ls.page > 1 {
		prev := ""
		if ls.page > 2 {
			prev = strconv.Itoa(ls.page - 1)
		}
		p.PrevURL = ls.url(map[string]string{"page": prev})
	}
	if ls.page < last {
		p.NextURL = ls.url(map[string]string{"page": strconv.Itoa(ls.page + 1)})
	}
	return rows[from:to], p
}

// matches is the search: every word somewhere in the fields.
func (ls *list) matches(fields ...string) bool {
	if ls.q == "" {
		return true
	}
	hay := strings.ToLower(strings.Join(fields, " "))
	for _, w := range strings.Fields(strings.ToLower(ls.q)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// searchIn names the fields the list's search can be kept to, as pairs of
// a key and its title ("name", "Name", …): the "Search in" choice of the
// filters. The keys are the ones has is given.
func (ls *list) searchIn(pairs ...string) {
	known := false
	ls.ins = []Option{{Value: "", Title: ls.l.T("Everywhere")}}
	for i := 0; i+1 < len(pairs); i += 2 {
		known = known || pairs[i] == ls.in
		ls.ins = append(ls.ins, Option{Value: pairs[i], Title: ls.l.T(pairs[i+1]), Selected: pairs[i] == ls.in})
	}
	if !known {
		ls.in = ""
	}
	ls.ins[0].Selected = ls.in == ""
}

// has is the search over a row's named fields, given as pairs of a key and
// its value: every word somewhere in them, or in the one field the search
// is kept to.
func (ls *list) has(pairs ...string) bool {
	if ls.q == "" {
		return true
	}
	var fields []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if ls.in == "" || ls.in == pairs[i] {
			fields = append(fields, pairs[i+1])
		}
	}
	return ls.matches(fields...)
}

// projectOptions is the project filter.
func (ls *list) projectOptions() []Option {
	out := []Option{{Value: "", Title: ls.l.T("All projects"), Selected: ls.project == nil}}
	for _, a := range ls.all {
		out = append(out, Option{Value: a.PublicID, Title: a.Name, Selected: ls.project != nil && ls.project.PublicID == a.PublicID})
	}
	return out
}

// options is a filter of fixed values; value "" is "any".
func (ls *list) options(current string, pairs ...string) []Option {
	var out []Option
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, Option{Value: pairs[i], Title: ls.l.T(pairs[i+1]), Selected: current == pairs[i]})
	}
	return out
}

// filtering reports whether a search or a filter hides rows.
func (ls *list) filtering() bool {
	for k, v := range ls.c.R.URL.Query() {
		switch k {
		case "sort", "dir", "page", "project", "saved", "in", "frame", "all", "view":
		default:
			if len(v) > 0 && v[0] != "" {
				return true
			}
		}
	}
	return false
}

// data is what every list template gets.
func (ls *list) data(extra map[string]any) map[string]any {
	d := map[string]any{
		"Q": ls.q, "Problems": ls.problems, "More": ls.more, "Filtered": ls.project,
		"ProjectOptions": ls.projectOptions(), "Sort": ls.sort, "Desc": ls.desc,
		"ResetURL": ls.c.R.URL.Path, "Single": len(ls.all) == 1, "Filtering": ls.filtering(),
		"In": ls.in, "InOptions": ls.ins,
	}
	if ls.tick != nil {
		d["Bulk"] = ls.tick
	}
	d["ListProjects"] = ls.creatable
	for k, v := range extra {
		d[k] = v
	}
	return d
}

func byString(a, b string) int  { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) }
func byTime(a, b time.Time) int { return a.Compare(b) }

/* ---------------- pages ---------------- */

// PageRow is a page of a project's site: a design (a template), with the
// custom fields its data is filled in through and the pages made of them.
type PageRow struct {
	pagesapi.Page
	Project models.Application
	// The custom fields (a template of luna-pages' content): "" — none yet.
	FieldsID   string
	FieldsName string
	FieldCount int
	// Records: the pages filled in through the fields that show this design.
	Records int
	// The tree (one project, nothing filtered): the page above and how
	// deep the row is.
	Parent string
	Depth  int
	// Heads: the first row of its project in the tree of all projects (the
	// project's heading stands above it), and how many pages follow.
	Heads int
}

// Home reports whether the page is the site's home (the page at "/"),
// which is never deleted.
func (r PageRow) Home() bool { return strings.TrimSpace(r.Slug) == "/" }

// Published reports whether the page is live.
func (r PageRow) Published() bool { return r.Status == "published" }

// treeOf orders rows as a tree, depth first: siblings by position, then
// name. A row whose parent is not among the rows is at the top.
func treeOf(rows []PageRow) []PageRow {
	byID := map[string]bool{}
	for _, r := range rows {
		byID[r.ID] = true
	}
	kids := map[string][]PageRow{}
	for _, r := range rows {
		if !byID[r.Parent] || r.Parent == r.ID {
			r.Parent = ""
		}
		kids[r.Parent] = append(kids[r.Parent], r)
	}
	for k := range kids {
		slices.SortStableFunc(kids[k], func(a, b PageRow) int {
			return cmp.Or(cmp.Compare(a.Position, b.Position), byString(a.Name, b.Name))
		})
	}
	out := make([]PageRow, 0, len(rows))
	seen := map[string]bool{}
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, r := range kids[parent] {
			if seen[r.ID] || depth > 32 {
				continue
			}
			seen[r.ID] = true
			r.Depth = depth
			out = append(out, r)
			walk(r.ID, depth+1)
		}
	}
	walk("", 0)
	for _, r := range rows { // a loop of parents, were there one: still shown
		if !seen[r.ID] {
			r.Parent, r.Depth = "", 0
			out = append(out, r)
		}
	}
	return out
}

// LooseFields are custom fields no page shows (made before they were tied
// to a page, or left by a deleted one).
type LooseFields struct {
	Project models.Application
	ID      string
	Name    string
}

// Pages is /pages: the pages of the sites (their designs, "templates"), of
// one project or of all, as the site's tree. A page's custom fields, the
// pages filled in through them and its SEO open in popups over the list;
// the page editor (luna-studio) is heavy, so it opens only from a row's
// Edit, on that page.
func (h Lists) Pages(c *web.Ctx) error {
	ls, err := h.open(c, "updated", true)
	if err != nil {
		return err
	}
	cl, err := fullstack.Make[*pagesapi.Client](h.App)
	if err != nil {
		return err
	}
	ls.searchIn("name", "Name", "address", "Address", "fields", "Custom Fields", "project", "Project")
	status, data := c.Query("status"), c.Query("data")
	var rows []PageRow
	var loose []LooseFields
	ls.each(func(ctx context.Context, a models.Application) error {
		if !cl.Configured() {
			return pagesapi.ErrNotConfigured
		}
		items, err := cl.Pages(ctx, a.PublicID)
		if err != nil {
			return err
		}
		templates, err := cl.Templates(ctx, a.PublicID)
		if err != nil {
			return err
		}
		entries, err := cl.Entries(ctx, a.PublicID, "")
		if err != nil {
			return err
		}
		byID := map[string]pagesapi.Template{}
		for _, t := range templates {
			byID[t.ID] = t
		}
		// A page's fields: its own entry (the page's id) names the template.
		of := map[string]string{}
		for _, e := range entries {
			of[e.ID] = e.TemplateID
		}
		records := map[string]int{}
		for _, p := range items {
			if p.DataOf != nil {
				records[*p.DataOf]++
			}
		}
		// Pages narrowed to some pages: only they are listed.
		acc, err := accessIn(h.App, c, &a)
		if err != nil {
			return err
		}
		narrowed := acc.Narrowed(apps.SecPages)
		shown := 0
		used := map[string]bool{}
		ls.mu.Lock()
		defer ls.mu.Unlock()
		for _, p := range items {
			if p.DataOf != nil {
				continue // a page filled in through another's fields: its popup
			}
			if !acc.Sees(apps.SecPages, p.ID) {
				continue
			}
			row := PageRow{Page: p, Project: a, Records: records[p.ID], FieldsID: of[p.ID]}
			if row.FieldsID == "" && p.TemplateID != nil {
				row.FieldsID = *p.TemplateID
			}
			if p.ParentID != nil {
				row.Parent = *p.ParentID
			}
			if t, ok := byID[row.FieldsID]; ok {
				row.FieldsName, row.FieldCount = t.Name, len(t.Fields)
				used[t.ID] = true
			} else {
				row.FieldsID = "" // the template is gone
			}
			if status != "" && (p.Status == "published") != (status == "published") {
				continue
			}
			if data == "with" && row.FieldsID == "" || data == "without" && row.FieldsID != "" {
				continue
			}
			if !ls.has("name", p.Name, "address", PagePath(p.Slug), "fields", row.FieldsName, "project", a.Name) {
				continue
			}
			if shown++; shown > perProject {
				ls.truncated(a)
				break
			}
			rows = append(rows, row)
		}
		for _, t := range templates {
			if !used[t.ID] && !narrowed {
				loose = append(loose, LooseFields{a, t.ID, t.Name})
			}
		}
		return nil
	})
	slices.SortFunc(loose, func(a, b LooseFields) int {
		return cmp.Or(byString(a.Project.Name, b.Project.Name), byString(a.Name, b.Name))
	})
	sortBy(ls, rows, map[string]func(a, b PageRow) int{
		"fields": func(a, b PageRow) int {
			return cmp.Or(byString(a.FieldsName, b.FieldsName), cmp.Compare(a.Records, b.Records))
		},
		"name":    func(a, b PageRow) int { return byString(a.Name, b.Name) },
		"slug":    func(a, b PageRow) int { return byString(a.Slug, b.Slug) },
		"status":  func(a, b PageRow) int { return byString(a.Status, b.Status) },
		"project": func(a, b PageRow) int { return byString(a.Project.Name, b.Project.Name) },
		"updated": func(a, b PageRow) int { return byTime(a.UpdatedAt, b.UpdatedAt) },
	}, "updated")
	// Nothing searched, filtered or sorted by a column: the site's tree (the
	// nesting the page editor keeps, which breadcrumbs follow), whole, in
	// its own order; rows can be moved in it.
	// Over all projects: each project's tree, one after another.
	tree := ls.q == "" && status == "" && data == "" && c.Query("sort") == ""
	var shown []PageRow
	var pager Pager
	if tree {
		by := map[string][]PageRow{}
		var order []models.Application
		for _, r := range rows {
			if by[r.Project.PublicID] == nil {
				order = append(order, r.Project)
			}
			by[r.Project.PublicID] = append(by[r.Project.PublicID], r)
		}
		slices.SortStableFunc(order, func(a, b models.Application) int { return byString(a.Name, b.Name) })
		for _, a := range order {
			t := treeOf(by[a.PublicID])
			if ls.project == nil && len(t) > 0 {
				t[0].Heads = len(t)
			}
			shown = append(shown, t...)
		}
		if n := len(shown); n > 0 {
			pager = Pager{From: 1, To: n, Total: n}
		}
		ls.sort = "" // no column orders a tree
	} else {
		shown, pager = paged(ls, rows)
	}
	ls.bulk("templates")
	cols := ls.cols([3]string{"name", "Name", "name"}, [3]string{"slug", "Address", ""}, [3]string{"fields", "Custom Fields", ""},
		[3]string{"status", "Status", ""}, [3]string{"project", "Project", ""}, [3]string{"updated", "Updated", ""}, [3]string{"", "", "actions"})
	return c.HTML(http.StatusOK, "pages/lists/pages", page(h.App, c, ls.data(map[string]any{
		"Rows": shown, "Cols": cols, "Pager": pager, "Loose": loose,
		"Tree": tree, "CanTree": !tree, "Did": c.Query("saved"),
		"StatusOptions": ls.options(status, "", "Any status", "published", "Published", "draft", "Draft"),
		"DataOptions":   ls.options(data, "", "With and without fields", "with", "With custom fields", "without", "Without custom fields"),
	})))
}

// Merged is /templates and /fields: both lists are the Pages list now.
func (h Lists) Merged(c *web.Ctx) error {
	q := url.Values{}
	for _, k := range []string{"project", "q"} {
		if v := c.Query(k); v != "" {
			q.Set(k, v)
		}
	}
	to := "/pages"
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	return c.Redirect(http.StatusSeeOther, to)
}

/* ---------------- files ---------------- */

// FileRow is a file of a project's storage.
type FileRow struct {
	filesapi.File
	Project models.Application
}

// Files is /files: the files of every folder.
func (h Lists) Files(c *web.Ctx) error {
	ls, err := h.open(c, "updated", true)
	if err != nil {
		return err
	}
	cl, err := fullstack.Make[*filesapi.Client](h.App)
	if err != nil {
		return err
	}
	kind, vis := c.Query("type"), c.Query("visibility")
	ls.searchIn("name", "Name", "type", "Type", "project", "Project")
	// Nothing searched, filtered or sorted: files lie in their projects'
	// folders. A picked project opens its own folder (the file browser);
	// all projects are shown as folders. ?all=1 is the one list of files.
	if ls.q == "" && kind == "" && vis == "" && c.Query("sort") == "" && c.Query("all") == "" && c.Query("page") == "" && c.Query("saved") == "" {
		if ls.project != nil {
			return c.Redirect(http.StatusSeeOther, "/apps/"+ls.project.PublicID+"/files")
		}
		return h.fileProjects(c, ls, cl)
	}
	// luna-files searches names; another field is looked for here, among
	// the project's latest files.
	byName := ""
	if ls.in == "" || ls.in == "name" {
		byName = ls.q
	}
	var rows []FileRow
	ls.each(func(ctx context.Context, a models.Application) error {
		if !cl.Configured() {
			return filesapi.ErrNotConfigured
		}
		p, err := cl.Files(ctx, a.PublicID, filesapi.Query{All: true, Search: byName, Images: kind == "image", Limit: perProject})
		if err != nil {
			return err
		}
		if p.Total > len(p.Data) {
			ls.truncated(a)
		}
		// Files narrowed to some folders: only what lies in them.
		acc, err := accessIn(h.App, c, &a)
		if err != nil {
			return err
		}
		sc, err := filesScope(ctx, cl, acc, a.PublicID)
		if err != nil {
			return err
		}
		ls.mu.Lock()
		defer ls.mu.Unlock()
		for _, f := range p.Data {
			if !sc.hasFile(f) {
				continue
			}
			if vis != "" && f.Visibility != vis {
				continue
			}
			if kind == "other" && f.IsImage() {
				continue
			}
			if byName == "" && !ls.has("type", f.Mime+" "+FileKind(f.Name, f.Mime), "project", a.Name) {
				continue
			}
			rows = append(rows, FileRow{f, a})
		}
		return nil
	})
	sortBy(ls, rows, map[string]func(a, b FileRow) int{
		"name":    func(a, b FileRow) int { return byString(a.Name, b.Name) },
		"type":    func(a, b FileRow) int { return byString(a.Mime, b.Mime) },
		"size":    func(a, b FileRow) int { return cmp.Compare(a.Size, b.Size) },
		"project": func(a, b FileRow) int { return byString(a.Project.Name, b.Project.Name) },
		"updated": func(a, b FileRow) int { return byTime(a.UpdatedAt, b.UpdatedAt) },
	}, "updated")
	shown, pager := paged(ls, rows)
	ls.bulk("files")
	cols := ls.cols([3]string{"", "", "thumb"}, [3]string{"name", "Name", "name"}, [3]string{"type", "Type", ""}, [3]string{"size", "Size", ""},
		[3]string{"", "Access", ""}, [3]string{"project", "Project", ""}, [3]string{"updated", "Updated", ""}, [3]string{"", "", "actions"})
	return c.HTML(http.StatusOK, "pages/lists/files", page(h.App, c, ls.data(map[string]any{
		"Rows": shown, "Cols": cols, "Pager": pager,
		"TypeOptions":       ls.options(kind, "", "Any type", "image", "Images", "other", "Other files"),
		"VisibilityOptions": ls.options(vis, "", "Any access", "public", "Public", "private", "Private"),
	})))
}

// ProjectFolder is a project as the folder of its files.
type ProjectFolder struct {
	Project models.Application
	filesapi.Usage
	Known bool // luna-files answered
}

// fileProjects shows the projects as folders: each holds its own files.
func (h Lists) fileProjects(c *web.Ctx, ls *list, cl *filesapi.Client) error {
	rows := make([]ProjectFolder, len(ls.scope))
	index := map[string]int{}
	for i, a := range ls.scope {
		rows[i].Project = a
		index[a.PublicID] = i
	}
	ls.each(func(ctx context.Context, a models.Application) error {
		if !cl.Configured() {
			return filesapi.ErrNotConfigured
		}
		u, err := cl.Usage(ctx, a.PublicID)
		if err != nil {
			return err
		}
		ls.mu.Lock()
		defer ls.mu.Unlock()
		rows[index[a.PublicID]].Usage, rows[index[a.PublicID]].Known = u, true
		return nil
	})
	slices.SortStableFunc(rows, func(a, b ProjectFolder) int { return byString(a.Project.Name, b.Project.Name) })
	view := filesView(c)
	return c.HTML(http.StatusOK, "pages/lists/files_projects", page(h.App, c, ls.data(map[string]any{
		"Rows": rows, "View": view, "Pager": Pager{Total: len(rows)},
	})))
}

/* ---------------- users ---------------- */

// UserRow is an end user of a project.
type UserRow struct {
	authapi.User
	Project models.Application
}

// Users is /users: the end users of every project.
func (h Lists) Users(c *web.Ctx) error {
	ls, err := h.open(c, "created", true)
	if err != nil {
		return err
	}
	cl, err := fullstack.Make[*authapi.Client](h.App)
	if err != nil {
		return err
	}
	verified := c.Query("verified")
	ls.searchIn("email", "Email", "username", "Username", "project", "Project")
	// luna-auth searches emails and usernames; a project's name is looked
	// for here.
	byUser := ls.q
	if ls.in == "project" {
		byUser = ""
	}
	var rows []UserRow
	ls.each(func(ctx context.Context, a models.Application) error {
		if !cl.Configured() {
			return authapi.ErrNotConfigured
		}
		p, err := cl.Users(ctx, a.PublicID, byUser, 1, 100) // luna-auth's largest page
		if err != nil {
			return err
		}
		if p.Total > len(p.Data) {
			ls.truncated(a)
		}
		ls.mu.Lock()
		defer ls.mu.Unlock()
		for _, u := range p.Data {
			if verified != "" && u.EmailVerified != (verified == "yes") {
				continue
			}
			if ls.in != "" && !ls.has("email", u.Email, "username", u.Name(), "project", a.Name) {
				continue
			}
			rows = append(rows, UserRow{u, a})
		}
		return nil
	})
	sortBy(ls, rows, map[string]func(a, b UserRow) int{
		"email":    func(a, b UserRow) int { return byString(a.Email, b.Email) },
		"username": func(a, b UserRow) int { return byString(a.Name(), b.Name()) },
		"verified": func(a, b UserRow) int { return cmp.Compare(boolInt(a.EmailVerified), boolInt(b.EmailVerified)) },
		"project":  func(a, b UserRow) int { return byString(a.Project.Name, b.Project.Name) },
		"created":  func(a, b UserRow) int { return byTime(a.CreatedAt, b.CreatedAt) },
	}, "created")
	shown, pager := paged(ls, rows)
	ls.bulk("users")
	cols := ls.cols([3]string{"email", "Email", "name"}, [3]string{"username", "Username", ""}, [3]string{"verified", "Email confirmed", ""},
		[3]string{"project", "Project", ""}, [3]string{"created", "Registered", ""}, [3]string{"", "", "actions"})
	return c.HTML(http.StatusOK, "pages/lists/users", page(h.App, c, ls.data(map[string]any{
		"Rows": shown, "Cols": cols, "Pager": pager,
		"VerifiedOptions": ls.options(verified, "", "Confirmed or not", "yes", "Confirmed", "no", "Not confirmed"),
	})))
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

/* ---------------- settings ---------------- */

// ProjectRow is a project with its keys.
type ProjectRow struct {
	models.Application
	Keys int
}

// KeyRow is an API key of a project.
type KeyRow struct {
	models.APIKey
	Project models.Application
}

// Settings is /settings: the profile, the projects and their API keys.
func (h Lists) Settings(c *web.Ctx) error {
	return h.settings(c, http.StatusOK, nil, nil)
}

func (h Lists) settings(c *web.Ctx, status int, errs validation.Errors, form *profileForm) error {
	ls, err := h.open(c, "project", false)
	if err != nil {
		return err
	}
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return err
	}
	var projects []ProjectRow
	var rows []KeyRow
	for _, a := range ls.all {
		ks, err := svc.KeysOf(c.Context(), &a)
		if err != nil {
			return err
		}
		active := 0
		for _, k := range ks {
			if !k.Active() {
				continue
			}
			active++
			if ls.project != nil && ls.project.PublicID != a.PublicID {
				continue
			}
			if !ls.matches(k.Name, k.Hint, string(k.Kind), strings.Join(k.Scopes, " "), a.Name) {
				continue
			}
			rows = append(rows, KeyRow{k, a})
		}
		if ls.matches(a.Name, a.PublicID) || ls.q == "" {
			projects = append(projects, ProjectRow{a, active})
		}
	}
	sortBy(ls, rows, map[string]func(a, b KeyRow) int{
		"name": func(a, b KeyRow) int { return byString(a.Name, b.Name) },
		"kind": func(a, b KeyRow) int { return byString(a.Kind, b.Kind) },
		"project": func(a, b KeyRow) int {
			return cmp.Or(byString(a.Project.Name, b.Project.Name), byString(a.Name, b.Name))
		},
		"used": func(a, b KeyRow) int {
			var x, y time.Time
			if a.LastUsedAt != nil {
				x = *a.LastUsedAt
			}
			if b.LastUsedAt != nil {
				y = *b.LastUsedAt
			}
			return byTime(x, y)
		},
		"created": func(a, b KeyRow) int { return byTime(a.CreatedAt, b.CreatedAt) },
	}, "project")
	cols := ls.cols([3]string{"name", "Key", "name"}, [3]string{"project", "Project", ""}, [3]string{"kind", "Kind", ""}, [3]string{"", "Scopes", ""},
		[3]string{"used", "Last used", ""}, [3]string{"created", "Created", ""}, [3]string{"", "", "actions"})
	u, _ := currentUser(h.App, c)
	if form == nil {
		form = &profileForm{}
		if u != nil {
			form.Name, form.Email = u.Name, u.Email
		}
	}
	// The key dialog's project: the sidebar's, else the first.
	keyProject := ""
	if ls.project != nil {
		keyProject = ls.project.PublicID
	}
	return c.HTML(status, "pages/lists/settings", page(h.App, c, ls.data(map[string]any{
		"Keys": rows, "Cols": cols, "ProjectRows": projects, "Profile": form, "Errors": errs,
		"Scopes": scopeOptions([]string{"auth:login"}), "KeyProject": keyProject,
		"Notice": map[bool]string{true: "Profile saved."}[c.Query("saved") == "profile"],
	})))
}

/* ---------------- the profile ---------------- */

type profileForm struct {
	Name     string `form:"name" validate:"required,max=100"`
	Email    string `form:"email" validate:"required,email,max=254"`
	Current  string `form:"current_password" validate:"max=200"`
	Password string `form:"password" validate:"omitempty,min=8,max=200"`
	Confirm  string `form:"password_confirmation" validate:"same=Password"`
}

// currentUser is the signed-in developer's row.
func currentUser(app *fullstack.App, c *web.Ctx) (*models.User, error) {
	id, err := userID(c)
	if err != nil {
		return nil, err
	}
	svc, err := fullstack.Make[*users.Service](app)
	if err != nil {
		return nil, err
	}
	return svc.ByID(c.Context(), id)
}

// UpdateProfile is POST /settings/profile: the name, the email and, with
// the current password, a new one. The session starts again with the new
// name and email (the login stays remembered if it was).
func (h Lists) UpdateProfile(c *web.Ctx) error {
	var in profileForm
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := validation.ErrorsOf(err); ok {
			return h.settings(c, http.StatusUnprocessableEntity, errs, &in)
		}
		return err
	}
	if in.Password != "" && in.Current == "" {
		return h.settings(c, http.StatusUnprocessableEntity, validation.Errors{"current_password": {"Enter your current password to set a new one."}}, &in)
	}
	id, err := userID(c)
	if err != nil {
		return err
	}
	svc, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return err
	}
	u, err := svc.UpdateProfile(c.Context(), id, users.Profile{Name: in.Name, Email: in.Email, Current: in.Current, Password: in.Password})
	switch {
	case errors.Is(err, users.ErrEmailTaken):
		return h.settings(c, http.StatusUnprocessableEntity, validation.Errors{"email": {"The email has already been taken."}}, &in)
	case errors.Is(err, users.ErrWrongPassword):
		return h.settings(c, http.StatusUnprocessableEntity, validation.Errors{"current_password": {"The current password is wrong."}}, &in)
	case err != nil:
		return err
	}
	_, remember := c.R.Cookie(sessions.RememberCookie)
	if err := h.Keeper.Login(c, users.Identity(u), remember == nil); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/settings?saved=profile")
}
