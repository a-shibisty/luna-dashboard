package tests

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	apptest "fullstack-testing"
)

// The form builder: a form is made, changed and deleted in the dashboard,
// and what the page editor put on a field stays.
func TestFormBuilder(t *testing.T) {
	ff := newFakeForms(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	base := "/apps/" + shop + "/form"
	fields := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	type f = map[string]any

	c.Get("/forms?project="+shop).AssertOK().AssertSee(`href="`+base+`/new"`, "No forms yet. Make one here")
	c.Get(base+"/new").AssertOK().AssertSee("New form", `"name":"email"`, `<option value="checkboxes">`)

	c.Post(base, url.Values{"name": {"Callback"}, "fields": {fields([]f{{"type": "tel", "label": "Phone", "name": "1phone"}})}}).
		AssertUnprocessable().AssertSee("<strong>Phone:</strong>", "Latin letter")
	c.Post(base, url.Values{"name": {"Callback"}, "fields": {fields([]f{{"type": "heading", "text": "Only a heading"}})}}).
		AssertUnprocessable().AssertSee("at least one field")
	c.Post(base, url.Values{"name": {"Callback"}, "redirect": {"javascript:alert(1)"}, "fields": {fields([]f{{"type": "tel", "label": "Phone", "name": "phone"}})}}).
		AssertUnprocessable().AssertSee("An address: https://")
	c.Post(base, url.Values{"name": {"Callback"}, "fields": {fields([]f{{"type": "select", "label": "When", "name": "when"}})}}).
		AssertUnprocessable().AssertSee("Give at least one choice.")
	if len(ff.forms) != 0 {
		t.Fatalf("a refused form was saved: %v", ff.forms)
	}

	r := c.Post(base, url.Values{"name": {"Callback"}, "submit_label": {"Call me"}, "redirect": {"/thanks"}, "fields": {fields([]f{
		{"type": "tel", "label": "Phone", "name": "phone", "required": true, "width": "1/2", "placeholder": "+380"},
		{"type": "select", "label": "When", "name": "when", "options": "am : Morning\npm"},
		{"type": "paragraph", "text": "We call back within an hour."},
	})}}).AssertStatus(303)
	loc := r.Result().Header.Get("Location")
	id := strings.TrimSuffix(strings.TrimPrefix(loc, base+"/"), "?saved=saved")
	form := ff.forms[id]
	if form == nil || form["name"] != "Callback" {
		t.Fatalf("not saved: %s %v", loc, ff.forms)
	}
	raw, _ := json.Marshal(form)
	for _, want := range []string{`"submitLabel":"Call me"`, `"redirect":"/thanks"`, `"width":"1/2"`, `"placeholder":"+380"`, `"required":true`,
		`{"label":"Morning","value":"am"}`, `{"label":"pm","value":"pm"}`, `"text":"We call back within an hour."`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("the saved form lacks %s:\n%s", want, raw)
		}
	}
	list := form["fields"].([]any)
	phone := list[0].(map[string]any)
	phone["maxLength"], phone["attrs"] = 20.0, map[string]any{"data-x": "1"}
	phoneID := phone["id"].(string)

	c.Get(loc).AssertOK().AssertSee("Saved.", `"options":"am : Morning\npm"`, `value="Call me"`)
	c.Post(base+"/"+id, url.Values{"name": {"Callback"}, "fields": {fields([]f{
		{"id": phoneID, "type": "tel", "label": "Your phone", "name": "phone"},
		{"id": "made-up", "type": "checkbox", "label": "Agree", "name": "agree", "required": true},
	})}}).AssertStatus(303)
	raw, _ = json.Marshal(ff.forms[id])
	var after struct {
		Fields []map[string]any
	}
	_ = json.Unmarshal(raw, &after)
	if len(after.Fields) != 2 || after.Fields[0]["id"] != phoneID || after.Fields[0]["maxLength"] != 20.0 || after.Fields[0]["label"] != "Your phone" ||
		after.Fields[0]["attrs"] == nil || after.Fields[1]["id"] == "made-up" {
		t.Fatalf("after the edit: %s", raw)
	}

	c.Get("/forms?project="+shop).AssertOK().AssertSee(">Callback<", `href="`+base+`/`+id+`"`, `data-confirm="Delete the form “Callback”?"`)
	c.Post(base+"/"+id+"/delete", url.Values{}).AssertRedirect("/forms?project=" + shop + "&saved=deleted")
	if len(ff.forms) != 0 {
		t.Fatal("the form was not deleted")
	}
	c.Get(base + "/" + id).AssertStatus(404)
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	bob.Get(base + "/new").AssertStatus(404)
}
