package controllers

import (
	"cmp"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/formsapi"
	"luna-dashboard/app/models"
)

// The form builder: a form of the site (luna-forms' schema, the one the
// page editor's grapesjs-forms writes) made and changed in the dashboard,
// so that a form does not need the page editor. Putting it on a page is
// still the page editor's: its Forms block offers the forms there are.

// formKinds are grapesjs-forms' field types, in the builder's order.
var formKinds = []FieldKind{
	{"text", "Text", "Text"}, {"textarea", "Text area", "Text"}, {"email", "Email", "Text"}, {"tel", "Phone", "Text"},
	{"url", "URL", "Text"}, {"number", "Number", "Text"}, {"password", "Password", "Text"},
	{"select", "Select", "Choice"}, {"radio", "Radio buttons", "Choice"}, {"checkboxes", "Checkboxes", "Choice"}, {"checkbox", "One checkbox", "Choice"},
	{"date", "Date", "Date and colour"}, {"time", "Time", "Date and colour"}, {"datetime", "Date and time", "Date and colour"},
	{"range", "Range", "Date and colour"}, {"color", "Colour", "Date and colour"},
	{"file", "File", "Other"}, {"hidden", "Hidden value", "Other"},
	{"heading", "Heading", "Text of the form"}, {"paragraph", "Paragraph", "Text of the form"},
}

var (
	formKindSet = func() map[string]bool {
		m := map[string]bool{}
		for _, k := range formKinds {
			m[k.Type] = true
		}
		return m
	}()
	formChoiceKinds  = map[string]bool{"select": true, "radio": true, "checkboxes": true}
	formContentKinds = map[string]bool{"heading": true, "paragraph": true}
	formWidths       = map[string]bool{"": true, "full": true, "1/2": true, "1/3": true, "2/3": true, "1/4": true, "3/4": true}
	formNameRe       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

// BuiltField is a form's field as the builder shows and sends it.
type BuiltField struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Name        string `json:"name"`
	Required    bool   `json:"required"`
	Width       string `json:"width"`
	Placeholder string `json:"placeholder"`
	Help        string `json:"help"`
	Options     string `json:"options"` // one per line: value : label
	Text        string `json:"text"`    // a heading's or a paragraph's
}

func textOf(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// builtFields reads a form's fields for the builder.
func builtFields(raw []any) []BuiltField {
	out := []BuiltField{}
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		f := BuiltField{ID: textOf(m, "id"), Type: textOf(m, "type"), Label: textOf(m, "label"), Name: textOf(m, "name"),
			Required: m["required"] == true, Width: textOf(m, "width"), Placeholder: textOf(m, "placeholder"), Help: textOf(m, "help"), Text: textOf(m, "text")}
		var lines []string
		opts, _ := m["options"].([]any)
		for _, o := range opts {
			om, _ := o.(map[string]any)
			value, label := textOf(om, "value"), textOf(om, "label")
			if label == "" || label == value {
				lines = append(lines, value)
			} else {
				lines = append(lines, value+" : "+label)
			}
		}
		f.Options = strings.Join(lines, "\n")
		out = append(out, f)
	}
	return out
}

// formFieldsOut turns the builder's rows into luna-forms' fields, on top
// of what each field had (the page editor's limits, patterns, attributes).
func formFieldsOut(in []BuiltField, old []any) ([]any, validation.Errors) {
	if len(in) > 100 {
		return nil, validation.Errors{"fields": {"", "Too many fields."}}
	}
	was := map[string]map[string]any{}
	for _, x := range old {
		if m, ok := x.(map[string]any); ok && textOf(m, "id") != "" {
			was[textOf(m, "id")] = m
		}
	}
	seen := map[string]bool{}
	out := []any{}
	for _, f := range in {
		f.Label, f.Name, f.Text = strings.TrimSpace(f.Label), strings.TrimSpace(f.Name), strings.TrimSpace(f.Text)
		title := cmp.Or(f.Label, f.Text, f.Name, "?")
		fail := func(msg string) ([]any, validation.Errors) {
			return nil, validation.Errors{"fields": {title, msg}}
		}
		content := formContentKinds[f.Type]
		switch {
		case !formKindSet[f.Type]:
			return fail("Pick the field's type.")
		case !formWidths[f.Width]:
			return fail("Pick the field's width.")
		case utf8.RuneCountInString(f.Label) > 200 || utf8.RuneCountInString(f.Placeholder) > 200 || utf8.RuneCountInString(f.Help) > 500 || utf8.RuneCountInString(f.Text) > 2000:
			return fail("The text is too long.")
		case content && f.Text == "":
			return fail("Write the text.")
		case !content && !formNameRe.MatchString(f.Name):
			return fail("The name is a Latin letter, then letters, digits or _ (up to 64).")
		case !content && seen[f.Name]:
			return fail("Two fields have this name.")
		}
		m := was[f.ID]
		if m == nil || !fieldIDRe.MatchString(f.ID) {
			m = map[string]any{}
			f.ID = newFieldID()
		}
		m["id"], m["type"] = f.ID, f.Type
		if content {
			m["text"] = f.Text
			for _, k := range []string{"name", "label", "required", "placeholder", "help", "options", "width"} {
				delete(m, k)
			}
			out = append(out, m)
			continue
		}
		seen[f.Name] = true
		delete(m, "text")
		m["name"], m["label"], m["required"] = f.Name, f.Label, f.Required
		m["placeholder"], m["help"], m["width"] = strings.TrimSpace(f.Placeholder), strings.TrimSpace(f.Help), f.Width
		if formChoiceKinds[f.Type] {
			opts := []any{}
			values := map[string]bool{}
			for _, line := range strings.Split(strings.ReplaceAll(f.Options, "\r\n", "\n"), "\n") {
				value, label, _ := strings.Cut(line, " : ")
				value, label = strings.TrimSpace(value), strings.TrimSpace(label)
				if value == "" || values[value] {
					continue
				}
				values[value] = true
				opts = append(opts, map[string]any{"value": value, "label": cmp.Or(label, value)})
			}
			if len(opts) == 0 {
				return fail("Give at least one choice.")
			}
			if len(opts) > maxChoices {
				return fail("Too many choices.")
			}
			m["options"] = opts
		} else {
			delete(m, "options")
		}
		out = append(out, m)
	}
	return out, nil
}

// FormSettings are the settings the builder edits.
type FormSettings struct {
	SubmitLabel, SuccessMessage, ErrorMessage, Redirect string
}

type builderForm struct {
	Name           string `form:"name" validate:"required,max=200"`
	Fields         string `form:"fields" validate:"max=400000"`
	SubmitLabel    string `form:"submit_label" validate:"max=100"`
	SuccessMessage string `form:"success_message" validate:"max=500"`
	ErrorMessage   string `form:"error_message" validate:"max=500"`
	Redirect       string `form:"redirect" validate:"max=500"`
}

var redirectRe = regexp.MustCompile(`(?i)^(https?://[^\s]+|/[^\s]*)$`)

func (h Forms) builder(c *web.Ctx, status int, a *models.Application, id, name string, fields []BuiltField, st FormSettings, submissions int, errs validation.Errors) error {
	if fields == nil {
		fields = []BuiltField{}
	}
	js, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return c.HTML(status, "pages/apps/forms/edit", page(h.App, c, map[string]any{
		"Application": a, "FormID": id, "Name": name, "FieldsJSON": template.JS(js), "Kinds": formKinds,
		"Settings": st, "Submissions": submissions, "Errors": errs, "Did": c.Query("saved"),
	}))
}

// New is GET /apps/{app}/form/new.
func (h Forms) New(c *web.Ctx) error {
	_, a, err := h.current(c)
	if err != nil {
		return err
	}
	return h.builder(c, http.StatusOK, a, "", "", []BuiltField{
		{Type: "text", Label: "Name", Name: "name", Required: true},
		{Type: "email", Label: "Email", Name: "email", Required: true},
		{Type: "textarea", Label: "Message", Name: "message"},
	}, FormSettings{}, 0, nil)
}

func formSettingsOf(raw map[string]any) FormSettings {
	m, _ := raw["settings"].(map[string]any)
	return FormSettings{SubmitLabel: textOf(m, "submitLabel"), SuccessMessage: textOf(m, "successMessage"),
		ErrorMessage: textOf(m, "errorMessage"), Redirect: textOf(m, "redirect")}
}

// Edit is GET /apps/{app}/form/{form}.
func (h Forms) Edit(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	raw, err := cl.RawForm(c.Context(), a.PublicID, c.Param("form"))
	if errors.Is(err, formsapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	fields, _ := raw["fields"].([]any)
	n := 0
	if p, err := cl.Submissions(c.Context(), a.PublicID, c.Param("form"), 1, 0); err == nil {
		n = p.Total
	}
	return h.builder(c, http.StatusOK, a, c.Param("form"), textOf(raw, "name"), builtFields(fields), formSettingsOf(raw), n, nil)
}

// Create is POST /apps/{app}/form.
func (h Forms) Create(c *web.Ctx) error { return h.saveForm(c, "") }

// Save is POST /apps/{app}/form/{form}.
func (h Forms) Save(c *web.Ctx) error { return h.saveForm(c, c.Param("form")) }

func (h Forms) saveForm(c *web.Ctx, id string) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	raw := map[string]any{}
	if id != "" {
		raw, err = cl.RawForm(c.Context(), a.PublicID, id)
		if errors.Is(err, formsapi.ErrNotFound) {
			return web.ErrNotFound
		}
		if err != nil {
			return h.unavailable(c, a, err)
		}
	}
	var in builderForm
	var sent []BuiltField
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
	st := FormSettings{SubmitLabel: strings.TrimSpace(in.SubmitLabel), SuccessMessage: strings.TrimSpace(in.SuccessMessage),
		ErrorMessage: strings.TrimSpace(in.ErrorMessage), Redirect: strings.TrimSpace(in.Redirect)}
	if st.Redirect != "" && !redirectRe.MatchString(st.Redirect) {
		errs["redirect"] = []string{"An address: https://… or a path of the site (/thanks)."}
	}
	again := func(e validation.Errors) error {
		return h.builder(c, http.StatusUnprocessableEntity, a, id, in.Name, sent, st, 0, e)
	}
	if len(errs) > 0 {
		return again(errs)
	}
	old, _ := raw["fields"].([]any)
	fields, ferrs := formFieldsOut(sent, old)
	if ferrs != nil {
		return again(ferrs)
	}
	inputs := 0
	for _, f := range sent {
		if !formContentKinds[f.Type] {
			inputs++
		}
	}
	if inputs == 0 {
		return again(validation.Errors{"fields": {"", "A form needs at least one field to fill in."}})
	}
	settings, _ := raw["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
	}
	settings["submitLabel"], settings["successMessage"] = st.SubmitLabel, st.SuccessMessage
	settings["errorMessage"], settings["redirect"] = st.ErrorMessage, st.Redirect
	def := map[string]any{"name": strings.TrimSpace(in.Name), "fields": fields, "settings": settings}
	if attrs, ok := raw["attrs"]; ok {
		def["attrs"] = attrs
	}
	if id == "" {
		id = newID()
	}
	if err := cl.PutForm(c.Context(), a.PublicID, id, def); err != nil {
		var fe *formsapi.Error
		if errors.As(err, &fe) && (fe.Status == http.StatusUnprocessableEntity || fe.Status == http.StatusBadRequest) {
			return again(validation.Errors{"fields": {"", fe.Message}})
		}
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/form/"+id+"?saved=saved")
}

// Delete is POST /apps/{app}/form/{form}/delete: the form goes with what
// visitors sent through it.
func (h Forms) Delete(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if err := cl.DeleteForm(c.Context(), a.PublicID, c.Param("form")); err != nil && !errors.Is(err, formsapi.ErrNotFound) {
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, "/forms?project="+a.PublicID+"&saved=deleted")
}
