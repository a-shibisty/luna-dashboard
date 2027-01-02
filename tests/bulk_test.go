package tests

import (
	"net/url"
	"testing"

	apptest "fullstack-testing"
)

// The ticked rows of a list: one request does the action to each, in the
// developer's own projects only.
func TestBulkActions(t *testing.T) {
	ff := newFakeForms(t)
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	blog := createApp(t, c, "Blog")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	theirs := createApp(t, bob, "Theirs")

	form := func(id, name string) map[string]any {
		return map[string]any{"id": id, "name": name, "version": 1.0, "fields": []any{}, "created_at": "2026-11-20T10:00:00Z", "updated_at": "2026-11-20T10:00:00Z"}
	}
	ff.forms["f1"], ff.forms["f2"], ff.forms["f3"] = form("f1", "One"), form("f2", "Two"), form("f3", "Three")

	// The list has a tick in every row, the bar and a quick delete.
	c.Get("/forms").AssertOK().AssertSee(`id="pick-all"`, `action="/bulk/forms"`, `id="list-bulk"`, `form="list-bulk"`, `value="`+shop+`|f1"`,
		`<option value="delete">Delete</option>`, `data-confirm="Delete the form “One”?"`)
	c.Get("/forms") // the CSRF cookie
	c.Post("/bulk/forms", url.Values{"action": {"delete"}, "item": {shop + "|f1", blog + "|f2", theirs + "|f3", "junk"}, "back": {"/forms?project=" + shop}}).
		AssertRedirect("/forms?project=" + shop + "&saved=bulk-2-2")
	if len(ff.forms) != 1 || ff.forms["f3"] == nil {
		t.Fatalf("after the bulk delete: %v", ff.forms)
	}
	c.Get("/forms?project="+shop+"&saved=bulk-2-2").AssertOK().AssertSee("Done: 2.", "Not done: 2", `name="back" value="/forms?project=`+shop+`"`)
	// Nothing ticked, a wrong action, a wrong list, an address elsewhere.
	c.Post("/bulk/forms", url.Values{"action": {"delete"}}).AssertRedirect("/forms?saved=bulk-0-0")
	c.Get("/forms?saved=bulk-0-0").AssertSee("Tick the rows first.")
	c.Post("/bulk/forms", url.Values{"action": {"publish"}, "item": {shop + "|f3"}}).AssertBadRequest()
	c.Post("/bulk/nope", url.Values{"action": {"delete"}}).AssertNotFound()
	c.Post("/bulk/forms", url.Values{"action": {"delete"}, "back": {"//evil.example/x"}}).AssertRedirect("/forms?saved=bulk-0-0")

	// Pages: a record is deleted, a page with its own design is not; publish.
	owner, rec, plain := "0e3c3a52-0000-4000-8000-0000000000a1", "0e3c3a52-0000-4000-8000-0000000000a2", "0e3c3a52-0000-4000-8000-0000000000a3"
	fp.pages = map[string][]map[string]any{shop: {
		{"id": owner, "name": "Goods", "slug": "/goods", "page_kind": "free", "status": "published", "updated_at": "2026-11-11T10:00:00Z"},
		{"id": rec, "name": "Grinder", "slug": "/goods/grinder", "data_of": owner, "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
		{"id": plain, "name": "About", "slug": "/about", "page_kind": "free", "status": "published", "updated_at": "2026-11-11T10:00:00Z"},
	}}
	fp.entries[rec] = map[string]any{"id": rec, "template_id": "t", "name": "Grinder", "slug": "", "status": "draft", "version": 1}
	// The list is of the designs; the records are in their page's popup.
	c.Get("/pages").AssertOK().AssertSee(`action="/bulk/templates"`, `value="`+shop+`|`+plain+`"`, "with its design and the pages filled in through its fields?").
		AssertDontSee(">Grinder<")
	c.Post("/bulk/pages", url.Values{"action": {"publish"}, "item": {shop + "|" + rec, shop + "|" + plain}}).AssertRedirect("/pages?saved=bulk-2-0")
	if fp.pages[shop][1]["status"] != "published" || fp.pages[shop][2]["values_live"] != true {
		t.Fatalf("after publishing: %v", fp.pages[shop])
	}
	c.Post("/bulk/pages", url.Values{"action": {"delete"}, "item": {shop + "|" + rec, shop + "|" + plain, shop + "|" + owner}}).AssertRedirect("/pages?saved=bulk-1-2")
	if len(fp.pages[shop]) != 2 {
		t.Fatalf("after deleting: %v", fp.pages[shop])
	}
	// Templates: a design goes (with its records, in luna-pages).
	c.Post("/bulk/templates", url.Values{"action": {"delete"}, "item": {shop + "|" + plain}, "back": {"/templates"}}).AssertRedirect("/templates?saved=bulk-1-0")
	if len(fp.pages[shop]) != 1 {
		t.Fatalf("after deleting a design: %v", fp.pages[shop])
	}
	// Someone else's list is not reachable through an item.
	bob.Get("/forms")
	bob.Post("/bulk/templates", url.Values{"action": {"delete"}, "item": {shop + "|" + owner}}).AssertRedirect("/templates?saved=bulk-0-1")
	if len(fp.pages[shop]) != 1 {
		t.Fatal("another developer deleted a page")
	}
}

// Pages of one project are shown as the site's tree, and a page is moved
// in it: dropped under a parent in an order, or stepped among its siblings.
func TestPagesTree(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	page := func(id, name, parent string, pos int) map[string]any {
		p := map[string]any{"id": id, "name": name, "slug": "/" + name, "page_kind": "free", "status": "draft", "position": pos, "updated_at": "2026-11-11T10:00:00Z"}
		if parent != "" {
			p["parent_id"] = parent
		}
		return p
	}
	fp.pages = map[string][]map[string]any{shop: {page("a", "About", "", 1), page("t", "Team", "a", 0), page("j", "Jobs", "a", 1), page("c", "Contacts", "", 0),
		{"id": "r", "name": "Ann", "slug": "/Team/ann", "data_of": "t", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"}}}
	fp.entries["r"] = map[string]any{"id": "r", "template_id": "x", "name": "Ann", "slug": "", "status": "draft", "version": 1}

	// The tree, whole, in its order: of one project, and of all (each project's in turn).
	c.Get("/pages").AssertOK().AssertSee(`id="pages-tree"`, `data-id="t" data-app="`+shop+`" data-parent="a" data-depth="1"`, `name="all" value="1"`,
		`class="group"`, `href="?project=`+shop+`"`, "4 pages")
	r := c.Get("/pages?project="+shop).AssertOK().AssertSee(`id="pages-tree"`, `data-id="t" data-app="`+shop+`" data-parent="a" data-depth="1"`,
		`style="--depth: 1"`, `action="/apps/`+shop+`/pages/order"`, "The site's tree.").AssertDontSee(">Ann<", `class="group"`) // a record: its page's popup
	before(t, r, ">Contacts<", ">About<")
	before(t, r, ">About<", ">Team<")
	before(t, r, ">Team<", ">Jobs<")
	// Sorted or searched: a table again, with a way back.
	c.Get("/pages?project=" + shop + "&sort=name").AssertOK().AssertSee("Show as the site").AssertDontSee(`id="pages-tree"`)

	order := "/apps/" + shop + "/pages/order"
	at := func(id string) (any, any) {
		for _, p := range fp.pages[shop] {
			if p["id"] == id {
				return p["parent_id"], p["position"]
			}
		}
		return "?", "?"
	}
	// A drop: Contacts goes inside About, first.
	c.Post(order, url.Values{"id": {"c"}, "parent": {"a"}, "ids": {"c,t,j"}}).AssertRedirect("/pages?project=" + shop + "&saved=order")
	if p, n := at("c"); p != "a" || n != 0 {
		t.Fatalf("Contacts after the drop: %v %v", p, n)
	}
	if _, n := at("j"); n != 2 {
		t.Fatalf("Jobs after the drop: %v", n)
	}
	// A step: Jobs up among About's pages; the first cannot go higher.
	c.Post(order, url.Values{"id": {"j"}, "dir": {"up"}}).AssertRedirect("/pages?project=" + shop + "&saved=order")
	if _, n := at("j"); n != 1 {
		t.Fatalf("Jobs after a step up: %v", n)
	}
	c.Post(order, url.Values{"id": {"c"}, "dir": {"up"}}).AssertRedirect("/pages?project=" + shop + "&saved=order-same")
	// Moved in the list of all projects: back to it.
	c.Post(order, url.Values{"id": {"j"}, "dir": {"down"}, "all": {"1"}}).AssertRedirect("/pages?saved=order")
	c.Post(order, url.Values{"id": {"j"}, "dir": {"up"}}).AssertRedirect("/pages?project=" + shop + "&saved=order")
	// To the top.
	c.Post(order, url.Values{"id": {"j"}, "parent": {""}, "ids": {"a,j"}}).AssertRedirect("/pages?project=" + shop + "&saved=order")
	if p, _ := at("j"); p != nil {
		t.Fatalf("Jobs at the top: %v", p)
	}
	// Refused: an unknown page, a list without the page, what luna-pages refuses.
	for _, form := range []url.Values{{"id": {"nope"}, "parent": {""}, "ids": {"nope"}}, {"id": {"j"}, "parent": {""}, "ids": {"a"}},
		{"id": {"j"}, "parent": {"nope"}, "ids": {"j"}}, {"id": {"j"}, "parent": {""}, "ids": {"j,nope"}}} {
		c.Post(order, form).AssertRedirect("/pages?project=" + shop + "&saved=order-failed")
	}
	c.Get("/pages?project=" + shop + "&saved=order-failed").AssertSee("could not be moved there")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	bob.Get("/pages")
	bob.Post(order, url.Values{"id": {"j"}, "dir": {"up"}}).AssertNotFound()
}

// Every new project starts with its home: a page at "/", which the lists
// do not offer to delete.
func TestNewProjectHasItsHome(t *testing.T) {
	fp := newFakePages(t)
	fp.pages = map[string][]map[string]any{}
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	if len(fp.pages[shop]) != 1 || fp.pages[shop][0]["slug"] != "/" || fp.pages[shop][0]["name"] != "Home" {
		t.Fatalf("the new project's pages: %v", fp.pages[shop])
	}
	c.Get("/pages?project="+shop).AssertOK().AssertSee(">Home<", "The home page (/) is never deleted.").AssertDontSee(`data-confirm="Delete the page “Home”`)
}
