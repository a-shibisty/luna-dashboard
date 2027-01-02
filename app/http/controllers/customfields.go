package controllers

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"fullstack"
	validation "fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/models"
	"luna-dashboard/app/pagesapi"
)

// Fields is Custom Fields: the templates of the data (grapesjs-storage's
// groups of fields, kept by luna-pages), made and changed in a form here
// instead of the page editor's Storage panel. A template's fields are the
// form a page's data is filled in through (Pages); the design that shows
// the values is still made in the page editor.
type Fields struct{ App *fullstack.App }

// FieldKind is a kind of field the form offers.
type FieldKind struct {
	Type, Title, Group string
}

// fieldKinds are grapesjs-storage 1.x's field types, in the form's order.
var fieldKinds = []FieldKind{
	{"text", "Text", "Text"}, {"textarea", "Text area", "Text"}, {"wysiwyg", "Formatted text", "Text"},
	{"number", "Number", "Text"}, {"range", "Range", "Text"}, {"email", "Email", "Text"}, {"url", "URL", "Text"},
	{"image", "Image", "Media"}, {"gallery", "Gallery", "Media"}, {"file", "File", "Media"}, {"link", "Link", "Media"},
	{"select", "Select", "Choice"}, {"radio", "Radio buttons", "Choice"}, {"checkbox", "Checkboxes", "Choice"},
	{"button_group", "Button group", "Choice"}, {"true_false", "Yes / no", "Choice"},
	{"date", "Date", "Date and colour"}, {"datetime", "Date and time", "Date and colour"}, {"time", "Time", "Date and colour"},
	{"color", "Colour", "Date and colour"},
	{"group", "Group", "Structure"}, {"repeater", "Repeater", "Structure"},
	{"tab", "Tab", "Form layout"}, {"accordion", "Accordion", "Form layout"}, {"message", "Message", "Form layout"},
}

// KindGroup is a group of the type select.
type KindGroup struct {
	Title string
	Kinds []FieldKind
}

// KindGroups puts the kinds into their groups, in order (the view's "groups").
func KindGroups(kinds []FieldKind) []KindGroup {
	var out []KindGroup
	for _, k := range kinds {
		if n := len(out); n == 0 || out[n-1].Title != k.Group {
			out = append(out, KindGroup{Title: k.Group})
		}
		out[len(out)-1].Kinds = append(out[len(out)-1].Kinds, k)
	}
	return out
}

var fieldKindSet = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range fieldKinds {
		m[k.Type] = true
	}
	return m
}()

// choiceKinds offer choices; nestedKinds hold fields of their own.
var (
	choiceKinds = map[string]bool{"select": true, "radio": true, "checkbox": true, "button_group": true}
	nestedKinds = map[string]bool{"group": true, "repeater": true}
)

const (
	maxFormFields = 100 // per level
	maxFieldDepth = 3
	maxChoices    = 200
)

var fieldNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// FormField is a field as the form shows and sends it.
type FormField struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Label        string      `json:"label"`
	Type         string      `json:"type"`
	Required     bool        `json:"required"`
	Translatable bool        `json:"translatable"`
	Choices      string      `json:"choices"` // one per line: value : label
	Fields       []FormField `json:"fields"`
}

// Choice reports whether the field's type offers choices.
func (f FormField) Choice() bool { return choiceKinds[f.Type] }

// Nested reports whether the field's type holds fields.
func (f FormField) Nested() bool { return nestedKinds[f.Type] }

// formFields reads stored fields for the form.
func formFields(raw []json.RawMessage) []FormField {
	out := []FormField{}
	for _, r := range raw {
		var f struct {
			ID           string            `json:"id"`
			Name         string            `json:"name"`
			Label        string            `json:"label"`
			Type         string            `json:"type"`
			Required     bool              `json:"required"`
			Translatable bool              `json:"translatable"`
			Choices      json.RawMessage   `json:"choices"`
			Options      []string          `json:"options"`
			Fields       []json.RawMessage `json:"fields"`
		}
		if json.Unmarshal(r, &f) != nil {
			continue
		}
		ff := FormField{ID: f.ID, Name: f.Name, Label: f.Label, Type: f.Type, Required: f.Required, Translatable: f.Translatable}
		var lines []string
		var choices []pagesapi.Choice
		var plain []string
		switch {
		case json.Unmarshal(f.Choices, &choices) == nil && len(choices) > 0:
			for _, c := range choices {
				if c.Label == "" || c.Label == c.Value {
					lines = append(lines, c.Value)
				} else {
					lines = append(lines, c.Value+" : "+c.Label)
				}
			}
		case json.Unmarshal(f.Choices, &plain) == nil && len(plain) > 0:
			lines = plain
		default:
			lines = f.Options
		}
		ff.Choices = strings.Join(lines, "\n")
		if len(f.Fields) > 0 {
			ff.Fields = formFields(f.Fields)
		}
		out = append(out, ff)
	}
	return out
}

// storedFields turns what the form sent into luna-pages' fields. A field
// that was there keeps everything the form does not edit (what the page
// editor set: placeholders, widths, conditions…); old is the stored level.
func storedFields(in []FormField, old []json.RawMessage, depth int, path string) ([]json.RawMessage, validation.Errors) {
	if len(in) > maxFormFields {
		return nil, validation.Errors{"fields": {path, "Too many fields."}}
	}
	was := map[string]map[string]json.RawMessage{}
	for _, r := range old {
		var m map[string]json.RawMessage
		var id struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(r, &m) == nil && json.Unmarshal(r, &id) == nil && id.ID != "" {
			was[id.ID] = m
		}
	}
	seen := map[string]bool{}
	out := []json.RawMessage{}
	// The field's title, then what is wrong with it (the view translates the second).
	title := ""
	fail := func(msg string) ([]json.RawMessage, validation.Errors) {
		return nil, validation.Errors{"fields": {title, msg}}
	}
	for _, f := range in {
		f.Name, f.Label, f.Type = strings.TrimSpace(f.Name), strings.TrimSpace(f.Label), strings.TrimSpace(f.Type)
		title = cmp.Or(f.Label, f.Name, "?")
		if path != "" {
			title = path + " → " + title
		}
		switch {
		case !fieldKindSet[f.Type]:
			return fail("Pick the field's type.")
		case !fieldNameRe.MatchString(f.Name):
			return fail("The name is a lower-case Latin letter, then letters, digits or _ (up to 64).")
		case seen[f.Name]:
			return fail("Two fields have this name.")
		case utf8.RuneCountInString(f.Label) > 200:
			return fail("The label is too long.")
		}
		seen[f.Name] = true
		m := was[f.ID]
		if m == nil || !fieldIDRe.MatchString(f.ID) {
			m = map[string]json.RawMessage{}
			f.ID = newFieldID()
		}
		put := func(k string, v any) { b, _ := json.Marshal(v); m[k] = b }
		put("id", f.ID)
		put("name", f.Name)
		put("type", f.Type)
		put("label", f.Label)
		put("required", f.Required)
		put("translatable", f.Translatable)
		delete(m, "options") // the old model's; choices say it now
		if choiceKinds[f.Type] {
			choices := []pagesapi.Choice{}
			values := map[string]bool{}
			for _, line := range strings.Split(strings.ReplaceAll(f.Choices, "\r\n", "\n"), "\n") {
				value, label, _ := strings.Cut(line, " : ")
				value, label = strings.TrimSpace(value), strings.TrimSpace(label)
				if value == "" || values[value] {
					continue
				}
				values[value] = true
				choices = append(choices, pagesapi.Choice{Value: value, Label: cmp.Or(label, value)})
			}
			if len(choices) == 0 {
				return fail("Give at least one choice.")
			}
			if len(choices) > maxChoices {
				return fail("Too many choices.")
			}
			put("choices", choices)
		} else {
			delete(m, "choices")
		}
		if nestedKinds[f.Type] {
			if depth >= maxFieldDepth {
				return fail("Groups cannot go deeper.")
			}
			var oldSub []json.RawMessage
			_ = json.Unmarshal(m["fields"], &oldSub)
			sub, errs := storedFields(f.Fields, oldSub, depth+1, title)
			if errs != nil {
				return nil, errs
			}
			put("fields", sub)
		} else {
			delete(m, "fields")
		}
		b, err := json.Marshal(m)
		if err != nil {
			return fail("Cannot be saved.")
		}
		out = append(out, b)
	}
	return out, nil
}

var fieldIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func newFieldID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "f_" + hex.EncodeToString(b[:])
}

/* ---------------- the list ---------------- */

// templateUse finds, for every template, the page that shows it and how
// many records it has: an entry with a page's id is that page's data.
func templateUse(pages []pagesapi.Page, entries []pagesapi.Entry) (owner map[string]*pagesapi.Page, records map[string]int) {
	byID := map[string]*pagesapi.Page{}
	for i := range pages {
		byID[pages[i].ID] = &pages[i]
	}
	owner, records = map[string]*pagesapi.Page{}, map[string]int{}
	for _, e := range entries {
		if p := byID[e.ID]; p != nil && p.DataOf == nil {
			if owner[e.TemplateID] == nil {
				owner[e.TemplateID] = p
			}
			continue
		}
		records[e.TemplateID]++
	}
	return owner, records
}

/* ---------------- one template ---------------- */

func (h Fields) current(c *web.Ctx) (*pagesapi.Client, *models.Application, error) {
	return Pages(h).current(c)
}

// fieldsForm is what the form posts: the fields as JSON (the form's rows
// are built and ordered in the browser).
type fieldsForm struct {
	Name   string `form:"name" validate:"required,max=200"`
	Fields string `form:"fields" validate:"max=400000"`
	Page   string `form:"page" validate:"max=64"`
}

// PageChoice is a page a template can be shown by.
type PageChoice struct {
	pagesapi.Page
	Taken bool // it shows another template's data already
}

func (h Fields) show(c *web.Ctx, status int, a *models.Application, cl *pagesapi.Client, t *pagesapi.RawTemplate,
	name string, fields []FormField, pageID string, errs validation.Errors) error {
	pages, err := cl.Pages(c.Context(), a.PublicID)
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	entries, err := cl.Entries(c.Context(), a.PublicID, "")
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	has := map[string]string{}
	for _, e := range entries {
		has[e.ID] = e.TemplateID
	}
	var choices []PageChoice
	owner, records := "", 0
	for _, p := range pages {
		if p.DataOf != nil {
			continue
		}
		of := has[p.ID]
		if t != nil && of == t.ID && owner == "" {
			owner = p.ID
		}
		choices = append(choices, PageChoice{Page: p, Taken: of != "" && (t == nil || of != t.ID)})
	}
	if t != nil {
		_, n := templateUse(pages, entries)
		records = n[t.ID]
	}
	if pageID == "" {
		pageID = owner
	}
	if fields == nil {
		fields = []FormField{}
	}
	js, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return c.HTML(status, "pages/apps/fields/edit", page(h.App, c, map[string]any{
		"Application": a, "Template": t, "Name": name, "FieldsJSON": template.JS(js), "Kinds": fieldKinds,
		"Pages": choices, "PageID": pageID, "Owner": owner, "Records": records, "Errors": errs, "Did": c.Query("saved"),
	}))
}

// New is GET /apps/{app}/fields/new.
func (h Fields) New(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	// ?page=<id>: the fields are made for that page (the + of its row).
	return h.show(c, http.StatusOK, a, cl, nil, "", nil, c.Query("page"), nil)
}

// Edit is GET /apps/{app}/fields/{template}.
func (h Fields) Edit(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	t, err := cl.RawTemplate(c.Context(), a.PublicID, c.Param("template"))
	if errors.Is(err, pagesapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return Pages(h).unavailable(c, a, err)
	}
	return h.show(c, http.StatusOK, a, cl, &t, t.Name, formFields(t.Fields), "", nil)
}

// Create is POST /apps/{app}/fields.
func (h Fields) Create(c *web.Ctx) error { return h.save(c, "") }

// Save is POST /apps/{app}/fields/{template}.
func (h Fields) Save(c *web.Ctx) error { return h.save(c, c.Param("template")) }

func (h Fields) save(c *web.Ctx, id string) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	var cur *pagesapi.RawTemplate
	if id != "" {
		t, err := cl.RawTemplate(c.Context(), a.PublicID, id)
		if errors.Is(err, pagesapi.ErrNotFound) {
			return web.ErrNotFound
		}
		if err != nil {
			return Pages(h).unavailable(c, a, err)
		}
		cur = &t
	}
	var in fieldsForm
	var sent []FormField
	errs := validation.Errors{}
	if err := validation.Bind(c, &in); err != nil {
		e, ok := validation.ErrorsOf(err)
		if !ok {
			return err
		}
		errs = e
	}
	if in.Fields != "" && json.Unmarshal([]byte(in.Fields), &sent) != nil {
		errs["fields"] = []string{"", "The fields did not arrive whole. Try again."}
	}
	name := strings.TrimSpace(in.Name)
	again := func(e validation.Errors) error {
		return h.show(c, http.StatusUnprocessableEntity, a, cl, cur, in.Name, sent, in.Page, e)
	}
	if len(errs) > 0 {
		return again(errs)
	}
	var old []json.RawMessage
	if cur != nil {
		old = cur.Fields
	}
	fields, ferrs := storedFields(sent, old, 1, "")
	if ferrs != nil {
		return again(ferrs)
	}
	// The page that shows the data, checked before anything is written.
	var show *pagesapi.Page
	if in.Page != "" {
		pages, err := cl.Pages(c.Context(), a.PublicID)
		if err != nil {
			return Pages(h).unavailable(c, a, err)
		}
		entries, err := cl.Entries(c.Context(), a.PublicID, "")
		if err != nil {
			return Pages(h).unavailable(c, a, err)
		}
		has := map[string]string{}
		for _, e := range entries {
			has[e.ID] = e.TemplateID
		}
		for i := range pages {
			if pages[i].ID == in.Page && pages[i].DataOf == nil {
				show = &pages[i]
			}
		}
		switch {
		case show == nil:
			return again(validation.Errors{"page": {"No such page."}})
		case has[show.ID] != "" && has[show.ID] != id:
			return again(validation.Errors{"page": {"This page shows another template's data already."}})
		case has[show.ID] == id && id != "":
			show = nil // it shows this template already
		}
	}
	if id == "" {
		id = newID()
	}
	if _, err := cl.PutTemplate(c.Context(), a.PublicID, id, name, fields); err != nil {
		if e, ok := pagesErrors(err); ok {
			return again(e)
		}
		return Pages(h).unavailable(c, a, err)
	}
	if show != nil {
		// A page's own entry (the page's id) is what ties its design to a template.
		if _, err := cl.PutEntry(c.Context(), a.PublicID, show.ID, pagesapi.EntryWrite{TemplateID: id, Name: show.Name, Values: map[string]json.RawMessage{}}, 0); err != nil {
			if e, ok := pagesErrors(err); ok {
				return again(validation.Errors{"page": e["name"]})
			}
			return Pages(h).unavailable(c, a, err)
		}
	}
	if cur == nil && framed(c.R) {
		return frameDone(c, "/pages?project="+a.PublicID) // made for a row: the list shows them
	}
	return c.Redirect(http.StatusSeeOther, frameURL(c, "/apps/"+a.PublicID+"/fields/"+id+"?saved=saved"))
}

// Delete is POST /apps/{app}/fields/{template}/delete: the template goes,
// the pages filled in through it stay (luna-pages keeps their values).
func (h Fields) Delete(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := cl.DeleteTemplate(c.Context(), a.PublicID, c.Param("template")); err != nil && !errors.Is(err, pagesapi.ErrNotFound) {
		return Pages(h).unavailable(c, a, err)
	}
	return frameDone(c, "/pages?project="+a.PublicID+"&saved=fields-deleted")
}
