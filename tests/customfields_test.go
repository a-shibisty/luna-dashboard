package tests

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	apptest "fullstack-testing"
)

// Custom Fields: a template of the data is made, changed and deleted in a
// form, and what the page editor put on a field stays.
func TestCustomFields(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	fp.pages = map[string][]map[string]any{shop: {
		{"id": "p1", "name": "Goods", "slug": "/goods", "page_kind": "free", "status": "draft", "updated_at": "2026-11-10T10:00:00Z"},
		{"id": "p2", "name": "Taken", "slug": "/taken", "page_kind": "free", "status": "draft", "updated_at": "2026-11-10T10:00:00Z"},
	}}
	fp.entries["p2"] = map[string]any{"id": "p2", "template_id": "other", "name": "Taken", "slug": "", "status": "draft", "version": 1}

	// Custom fields are made from a page's row in Pages (its +), for that page.
	c.Get("/pages").AssertOK().AssertSee("Custom Fields", `href="/apps/`+shop+`/fields/new?page=p1"`)
	c.Get("/apps/" + shop + "/fields/new?page=p1").AssertOK().AssertSee(`<option value="p1" selected`)
	c.Get("/apps/"+shop+"/fields/new").AssertOK().AssertSee("New template", `<option value="p1"`, "has its own data", `<option value="textarea">`, `<optgroup label="Structure">`)

	post := func(path string, form url.Values) *apptest.Response {
		c.Get("/apps/" + shop + "/fields/new") // the CSRF cookie
		return c.Post(path, form)
	}
	fields := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	type f = map[string]any

	// What is wrong is said with the field's title, and nothing is saved.
	post("/apps/"+shop+"/fields", url.Values{"name": {"Product"}, "fields": {fields([]f{{"label": "Price", "name": "Price!", "type": "number"}})}}).
		AssertStatus(422).AssertSee("<strong>Price:</strong>", "lower-case Latin letter", `"name":"Price!"`)
	post("/apps/"+shop+"/fields", url.Values{"name": {"Product"}, "fields": {fields([]f{{"name": "a", "type": "text"}, {"name": "a", "type": "text"}})}}).
		AssertStatus(422).AssertSee("Two fields have this name.")
	post("/apps/"+shop+"/fields", url.Values{"name": {"Product"}, "fields": {fields([]f{{"name": "kind", "type": "select"}})}}).
		AssertStatus(422).AssertSee("Give at least one choice.")
	post("/apps/"+shop+"/fields", url.Values{"name": {"Product"}, "fields": {fields([]f{{"name": "x", "type": "script"}})}}).AssertStatus(422)
	post("/apps/"+shop+"/fields", url.Values{"name": {"Product"}, "page": {"p2"}, "fields": {"[]"}}).AssertStatus(422).AssertSee("another template")
	if len(fp.templates) != 0 {
		t.Fatalf("a refused form saved something: %v", fp.templates)
	}

	r := post("/apps/"+shop+"/fields", url.Values{"name": {"Product"}, "page": {"p1"}, "fields": {fields([]f{
		{"label": "Title", "name": "title", "type": "text", "required": true},
		{"label": "Colour", "name": "colour", "type": "select", "choices": "red : Red\nblue\n\nred : Again"},
		{"label": "Specs", "name": "specs", "type": "repeater", "fields": []f{{"label": "Key", "name": "key", "type": "text"}}},
	})}})
	loc := r.AssertStatus(303).Result().Header.Get("Location")
	if !strings.HasPrefix(loc, "/apps/"+shop+"/fields/") || !strings.HasSuffix(loc, "?saved=saved") {
		t.Fatalf("redirect: %s", loc)
	}
	id := strings.TrimSuffix(strings.TrimPrefix(loc, "/apps/"+shop+"/fields/"), "?saved=saved")
	tpl := fp.templates[id]
	raw, _ := json.Marshal(tpl["fields"])
	var got []struct {
		ID, Name, Type, Label string
		Required              bool
		Choices               []struct{ Value, Label string }
		Fields                []struct{ ID, Name string }
	}
	if err := json.Unmarshal(raw, &got); err != nil || len(got) != 3 || tpl["name"] != "Product" {
		t.Fatalf("saved: %s %v", raw, err)
	}
	if got[0].ID == "" || !got[0].Required || len(got[1].Choices) != 2 || got[1].Choices[0].Label != "Red" || got[1].Choices[1].Label != "blue" ||
		len(got[2].Fields) != 1 || got[2].Fields[0].Name != "key" || got[2].Fields[0].ID == "" {
		t.Fatalf("saved fields: %s", raw)
	}
	// The page shows the template now: its own entry names it.
	if e := fp.entries["p1"]; e == nil || e["template_id"] != id {
		t.Fatalf("the page was not tied to the template: %v", fp.entries["p1"])
	}

	// The page editor's own property stays; a removed field goes; ids stay.
	list := tpl["fields"].([]any)
	list[0].(map[string]any)["placeholder"] = "kept"
	c.Get(loc).AssertOK().AssertSee("Saved.", `"name":"title"`, `"choices":"red : Red\nblue"`, "disabled")
	post("/apps/"+shop+"/fields/"+id, url.Values{"name": {"Product"}, "page": {"p1"}, "fields": {fields([]f{
		{"id": got[1].ID, "label": "Colour", "name": "colour", "type": "text"},
		{"id": got[0].ID, "label": "Name", "name": "title", "type": "text"},
		{"id": "made-up", "label": "New", "name": "fresh", "type": "true_false"},
	})}}).AssertStatus(303)
	raw, _ = json.Marshal(fp.templates[id]["fields"])
	var after []map[string]any
	_ = json.Unmarshal(raw, &after)
	if len(after) != 3 || after[0]["id"] != got[1].ID || after[0]["choices"] != nil || after[1]["placeholder"] != "kept" ||
		after[1]["label"] != "Name" || after[2]["id"] == "made-up" || after[2]["id"] == "" {
		t.Fatalf("after the edit: %s", raw)
	}

	c.Get("/pages?project="+shop).AssertOK().AssertSee("Product", "Goods", `href="/apps/`+shop+`/fields/`+id+`"`)
	c.Get("/apps/" + shop + "/fields/" + id).AssertOK().AssertSee(`data-confirm="Delete the template “Product”?`)
	// In the popup the delete ends it: the list under it loads again.
	post("/apps/"+shop+"/fields/"+id+"/delete", url.Values{"frame": {"1"}}).AssertOK().AssertSee("luna:done", "fields-deleted")
	fp.templates[id] = map[string]any{"id": id, "name": "Product", "fields": []any{}, "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	post("/apps/"+shop+"/fields/"+id+"/delete", url.Values{}).AssertRedirect("/pages?project=" + shop + "&saved=fields-deleted")
	if len(fp.templates) != 0 {
		t.Fatal("the template was not deleted")
	}
	c.Get("/apps/" + shop + "/fields/" + id).AssertStatus(404)

	// Someone else's project is not there.
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	bob.Get("/apps/" + shop + "/fields/new").AssertStatus(404)
}

// The SEO values of a page are in the form of its data: of a record and of
// a page with a design of its own alike, and they go live with "publish".
func TestPageSEO(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	tpl, owner := "7c1f15c0-0000-4000-8000-000000000001", "0e3c3a52-0000-4000-8000-0000000000aa"
	fp.templates[tpl] = map[string]any{"id": tpl, "name": "Home data", "version": 1, "updated_at": "2026-11-11T10:00:00Z",
		"fields": []map[string]any{{"name": "title", "type": "text"}}}
	fp.pages = map[string][]map[string]any{shop: {{"id": owner, "name": "Page 1", "slug": "/", "page_kind": "free", "status": "published",
		"layout_id": "keep-me", "updated_at": "2026-11-11T10:00:00Z", "values": map[string]any{"seo.title": "Welcome", "seo.noindex": true}}}}
	fp.entries[owner] = map[string]any{"id": owner, "template_id": tpl, "name": "Page 1", "slug": "", "status": "published", "version": 1, "values": map[string]json.RawMessage{}}
	form := "/apps/" + shop + "/pages/entries/" + owner

	c.Get(form).AssertOK().AssertSee("Search engines and social networks", `name="seo_title" value="Welcome"`, `name="seo_noindex" value="1" checked`)
	c.Post(form, url.Values{"version": {"1"}, "name": {"Page 1"}, "seo": {"1"}, "seo_title": {"Welcome"}, "seo_image": {"javascript:alert(1)"}}).
		AssertUnprocessable().AssertSee("An address: https://")
	page := fp.pages[shop][0]
	// A draft: the values are saved, not live; the page itself is not rewritten.
	c.Post(form, url.Values{"version": {"1"}, "name": {"Page 1"}, "seo": {"1"}, "seo_title": {"Hello"}, "seo_description": {"About us"},
		"seo_image": {"/img/a.png"}}).AssertRedirect(form + "?saved=draft")
	vals := page["values"].(map[string]any)
	if vals["seo.title"] != "Hello" || vals["seo.description"] != "About us" || vals["og.image"] != "/img/a.png" || vals["seo.noindex"] != nil ||
		page["values_live"] != nil || page["layout_id"] != "keep-me" || page["name"] != "Page 1" {
		t.Fatalf("after the draft: %v", page)
	}
	c.Post(form+"/publish", url.Values{"version": {"2"}, "name": {"Page 1"}, "seo": {"1"}, "seo_title": {"Hello"}}).AssertRedirect(form + "?saved=published")
	if page["values_live"] != true || vals["seo.description"] != nil {
		t.Fatalf("after publishing: %v", page)
	}
	c.Get(form+"?saved=published").AssertOK().AssertSee("Saved and published.", `name="seo_title" value="Hello"`)
}

// A page without data is in Pages too, with its SEO only.
func TestPlainPageSEO(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	about := "0e3c3a52-0000-4000-8000-0000000000bb"
	fp.pages = map[string][]map[string]any{shop: {
		{"id": about, "name": "About", "slug": "/about", "page_kind": "free", "status": "published", "layout_id": "keep-me", "updated_at": "2026-11-11T10:00:00Z"},
		{"id": "0e3c3a52-0000-4000-8000-0000000000cc", "name": "Record", "slug": "/about/x", "data_of": about, "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
	}}
	form := "/apps/" + shop + "/pages/entries/" + about
	c.Get("/pages").AssertOK().AssertSee(">About<", `href="`+form+`?only=seo"`).AssertDontSee(">Record<")
	c.Get("/pages?status=draft").AssertOK().AssertDontSee(">About<")
	c.Get(form).AssertOK().AssertSee("What search engines and social networks are told", `name="seo_title"`, `?open=`+about).AssertDontSee(`name="version"`, "Delete the entry")
	c.Post(form, url.Values{"seo": {"1"}, "seo_title": {strings.Repeat("x", 201)}}).AssertUnprocessable()
	c.Post(form+"/publish", url.Values{"seo": {"1"}, "seo_title": {"About the shop"}, "seo_noindex": {"1"}}).AssertRedirect(form + "?saved=published")
	page := fp.pages[shop][0]
	vals, _ := page["values"].(map[string]any)
	if vals["seo.title"] != "About the shop" || vals["seo.noindex"] != true || page["values_live"] != true || page["layout_id"] != "keep-me" || page["name"] != "About" {
		t.Fatalf("after saving: %v", page)
	}
	c.Post(form+"/delete", url.Values{}).AssertStatus(403)
	if len(fp.pages[shop]) != 2 {
		t.Fatal("a page without data was deleted from Pages")
	}
}
