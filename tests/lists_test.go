package tests

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	apptest "fullstack-testing"
)

// before reports whether a comes before b in the page.
func before(t *testing.T, r *apptest.Response, a, b string) {
	t.Helper()
	body := r.Text()
	i, j := strings.Index(body, a), strings.Index(body, b)
	if i < 0 || j < 0 || i > j {
		t.Fatalf("%q (at %d) should come before %q (at %d)", a, i, b, j)
	}
}

func TestShell(t *testing.T) {
	newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")

	// The frame: the sidebar's sections, the project picker, the top bar.
	c.Get("/pages").AssertOK().AssertSee(
		`href="/pages" class="active" aria-current="page"`, `href="/templates"`, `href="/forms"`, `href="/files"`, `href="/users"`, `href="/settings"`,
		"All projects", `href="/project?id=`+shop, `data-dialog="new-project"`, `action="/apps"`,
		`action="/pages" role="search"`, `placeholder="Search entries…"`, `href="/prefs?lang=ru`, `href="/prefs?theme=dark`,
		`<span class="avatar">D</span>`, `action="/logout"`)
	// The search goes where the developer is.
	c.Get("/users").AssertSee(`action="/users" role="search"`, `placeholder="Search users…"`)
	c.Get("/apps/" + shop + "/users").AssertSee(`action="/apps/` + shop + `/users" role="search"`)
	c.Get("/apps/"+shop+"/pages/entries").AssertSee(`action="/apps/`+shop+`/pages/entries" role="search"`, `href="/pages" class="active"`)
	c.Get("/forms").AssertSee(`href="/forms" class="active"`, `placeholder="Search forms…"`)
	c.Get("/templates").AssertSee(`href="/templates" class="active"`, `placeholder="Search pages…"`)
	// A project's own pages pick it in the sidebar.
	c.Get("/apps/"+shop).AssertSee(`<span class="dot">S</span>`, `href="/settings" class="active"`)

	// The sidebar's choice is a cookie; it goes back to a local page only.
	c.Get("/project?id=" + shop + "&back=" + url.QueryEscape("/pages?page=3&status=draft")).AssertRedirect("/pages?status=draft")
	if c.Cookie("luna_project") != shop {
		t.Fatalf("cookie %q", c.Cookie("luna_project"))
	}
	c.Get("/pages").AssertSee(`<span class="dot">S</span>`, `aria-checked="true" href="/project?id=`+shop)
	c.Get("/project?id=&back=https://evil.example/").AssertRedirect("/pages")
	if c.Cookie("luna_project") != "" {
		t.Fatalf("cookie %q", c.Cookie("luna_project"))
	}
	// Another project's page follows the choice to the section's list.
	c.Get("/project?id=&back=/apps/" + shop + "/users").AssertRedirect("/users")

	// Guests get the bar without the sidebar.
	apptest.New(t, app).Get("/login").AssertOK().AssertSee(`class="guestbar"`).AssertDontSee(`id="sidebar"`)
	apptest.New(t, app).Get("/pages").AssertRedirect("/login?redirect=%2Fpages")
	apptest.New(t, app).Get("/project?id=x").AssertRedirect()
}

func TestTemplatesList(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	blog := createApp(t, c, "Blog")
	c.Get("/templates").AssertOK().AssertSee("No pages yet")
	fp.pages = map[string][]map[string]any{
		shop: {{"id": "p1", "name": "Home", "slug": "/", "page_kind": "free", "status": "published", "updated_at": "2026-11-10T10:00:00Z"},
			{"id": "p2", "name": "Hello", "slug": "/hello", "page_kind": "free", "status": "draft", "updated_at": "2026-11-12T10:00:00Z"},
			{"id": "p9", "name": "Grinder", "slug": "/hello/grinder", "data_of": "p2", "status": "draft", "updated_at": "2026-11-13T10:00:00Z"}},
		blog: {{"id": "p3", "name": "Posts", "slug": "posts", "page_kind": "free", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"}},
	}
	r := c.Get("/templates").AssertOK().AssertSee("Home", "Hello", "Posts", "<code>/</code>", "<code>/posts</code>", "3 rows",
		`href="?project=`+blog+`"`, `href="/apps/`+shop+`/pages/preview?id=p1"`, `aria-sort="descending"`)
	before(t, r, ">Hello<", ">Posts<") // newest first
	before(t, r, ">Posts<", ">Home<")
	r = c.Get("/templates?sort=name").AssertOK().AssertSee(`href="/templates?dir=desc&amp;sort=name"`, `aria-sort="ascending"`)
	before(t, r, ">Hello<", ">Home<")
	before(t, r, ">Home<", ">Posts<")
	r = c.Get("/templates?sort=name&dir=desc").AssertOK()
	before(t, r, ">Posts<", ">Hello<")

	c.Get("/templates?q=HOM").AssertSee(">Home<", "1 row").AssertDontSee(">Posts<", ">Hello<")
	c.Get("/templates?q=blog").AssertSee(">Posts<").AssertDontSee(">Home<")
	c.Get("/templates?status=draft").AssertSee(">Hello<", ">Posts<").AssertDontSee(">Home<")
	c.Get("/templates").AssertDontSee(">Grinder<") // a data record: Pages
	// A picked project opens its page editor (luna-studio); ?list=1 is its list.
	c.Get("/templates?project=" + blog).AssertRedirect("/apps/" + blog + "/pages")
	c.Get("/templates?project="+blog+"&list=1").AssertSee(">Posts<", `href="/apps/`+blog+`/pages"`).AssertDontSee(">Home<")

	// Pages of 25 rows.
	var many []map[string]any
	for i := range 30 {
		many = append(many, map[string]any{"id": "m" + string(rune('a'+i)), "name": "Page " + string(rune('a'+i)), "slug": "x", "page_kind": "free", "status": "draft", "updated_at": "2026-11-01T10:00:00Z"})
	}
	fp.pages[blog] = many
	c.Get("/templates?list=1&project="+blog+"&sort=name").AssertSee("1–25", "30", `rel="next"`, "Page y").AssertDontSee("Page z", `rel="prev"`)
	c.Get("/templates?list=1&project="+blog+"&sort=name&page=2").AssertSee("26–30", "Page z", `rel="prev"`).AssertDontSee(`rel="next"`, ">Page a<")
	c.Get("/templates?list=1&project=" + blog + "&page=99").AssertOK().AssertSee("26–30")

	// Without luna-pages the list says so.
	t.Setenv("LUNA_PAGES_URL", "")
	c2 := developer(t, apptest.New(t, newApp(t)), "bob@example.com")
	createApp(t, c2, "Mine")
	c2.Get("/templates").AssertOK().AssertSee(`class="alert"`, "Mine:", "not connected")
}

func TestPagesList(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	c.Get("/pages").AssertOK().AssertSee("No templates yet").AssertDontSee(`data-dialog="new-entry"`)
	fp.templates["t1"] = map[string]any{"id": "t1", "name": "Article", "fields": []any{}, "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	fp.entries["e1"] = map[string]any{"id": "e1", "template_id": "t1", "name": "Hello", "slug": "/hello", "status": "draft", "version": 1}
	fp.entries["e2"] = map[string]any{"id": "e2", "template_id": "t1", "name": "News", "slug": "/news", "status": "published", "version": 1}
	c.Get("/pages").AssertOK().AssertSee(">Hello<", ">News<", "Article", `href="/apps/`+shop+`/pages/entries/e1"`,
		`data-dialog="new-entry"`, `action="/apps/`+shop+`/pages/entries"`, `<option value="t1" data-action="/apps/`+shop+`/pages/entries">Shop — Article</option>`)
	c.Get("/pages?status=published").AssertSee(">News<").AssertDontSee(">Hello<")
	c.Get("/pages?template=Article&q=hel").AssertSee(">Hello<").AssertDontSee(">News<")
	c.Get("/pages?template=Other").AssertSee("Nothing matches").AssertDontSee(">Hello<")
}

func TestFilesList(t *testing.T) {
	ff := newFakeFiles(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	c.Get("/files").AssertOK().AssertSee("No files yet")
	ff.files["f1"] = map[string]any{"id": "f1", "folder_id": "dir", "name": "deep.png", "mime": "image/png", "size": 2048, "visibility": "public",
		"status": "ready", "url": "https://cdn.test/f1", "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	ff.files["f2"] = map[string]any{"id": "f2", "folder_id": nil, "name": "notes.txt", "mime": "text/plain", "size": 10, "visibility": "private",
		"status": "ready", "version": 1, "updated_at": "2026-11-12T10:00:00Z"}
	c.Get("/files").AssertOK().AssertSee("deep.png", "notes.txt", "2 KB", `src="https://cdn.test/f1"`, `href="/apps/`+shop+`/files/file/f1"`)
	if q := ff.last().Query; !strings.Contains(q, "all=1") {
		t.Fatalf("query %q", q)
	}
	c.Get("/files?type=image").AssertSee("deep.png").AssertDontSee("notes.txt")
	c.Get("/files?type=other").AssertSee("notes.txt").AssertDontSee("deep.png")
	c.Get("/files?visibility=private").AssertSee("notes.txt").AssertDontSee("deep.png")
	r := c.Get("/files?sort=size").AssertOK()
	before(t, r, "notes.txt", "deep.png")
}

// A row's delete button removes it and comes back to the list as it was.
func TestDeleteFromTheLists(t *testing.T) {
	fp, ff, fm := newFakePages(t), newFakeFiles(t), newFakeForms(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	other := developer(t, apptest.New(t, app), "bob@example.com")
	shop := createApp(t, c, "Shop")
	back := func(list string) url.Values { return url.Values{"back": {list}} }

	// Pages: a data record, and the page that holds the design.
	fp.templates["t1"] = map[string]any{"id": "t1", "name": "Article", "fields": []any{}, "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	fp.entries["own"] = map[string]any{"id": "own", "template_id": "t1", "name": "Blog", "slug": "/blog", "status": "draft", "version": 1}
	fp.entries["rec"] = map[string]any{"id": "rec", "template_id": "t1", "name": "Hello", "slug": "/blog/hello", "status": "draft", "version": 1}
	fp.pages = map[string][]map[string]any{shop: {
		{"id": "own", "name": "Blog", "slug": "/blog", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
		{"id": "rec", "name": "Hello", "slug": "/blog/hello", "data_of": "own", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
	}}
	rec := "/apps/" + shop + "/pages/entries/rec/delete"
	c.Get("/pages?q=hel").AssertOK().AssertSee(`action="`+rec+`"`, "Delete the page Hello with its data?", `name="back" value="/pages?q=hel"`).
		AssertDontSee("Deleted.", "It holds")
	c.Get("/pages?q=blog").AssertSee("Delete the page Blog? It holds", "the design and every entry")
	c.WithoutCSRF().Post(rec, back("/pages")).AssertForbidden()
	other.Post(rec, back("/pages")).AssertNotFound()
	if fp.entries["rec"] == nil {
		t.Fatal("deleted without the right to")
	}
	c.Post(rec, back("/pages?q=hel&page=2")).AssertRedirect("/pages?done=deleted&page=2&q=hel")
	if fp.entries["rec"] != nil || fp.entries["own"] == nil {
		t.Fatalf("left: %v", fp.entries)
	}
	// The notice is said once: the list's links do not repeat it.
	c.Get("/pages?done=deleted").AssertOK().AssertSee("Deleted.", `href="/pages?sort=name"`)

	// Files.
	for _, id := range []string{"f1", "f2"} {
		ff.files[id] = map[string]any{"id": id, "folder_id": nil, "name": id + ".txt", "mime": "text/plain", "size": 10, "visibility": "private",
			"status": "ready", "version": 1, "updated_at": "2026-11-12T10:00:00Z"}
	}
	file := "/apps/" + shop + "/files/file/"
	c.Get("/files").AssertOK().AssertSee(`action="`+file+`f1/delete"`, "Delete f1.txt?")
	other.Post(file+"f1/delete", back("/files")).AssertNotFound()
	c.Post(file+"f1/delete", back("/files?type=other")).AssertRedirect("/files?done=deleted&type=other")
	// Only the list's own address is gone back to.
	c.Post(file+"f2/delete", back("https://evil.example/files")).AssertRedirect("/apps/" + shop + "/files?done=deleted")
	if len(ff.files) != 0 {
		t.Fatalf("left: %v", ff.files)
	}

	// Forms: with what was sent through them.
	fm.forms["contact"] = map[string]any{"id": "contact", "name": "Contact us", "version": 1.0, "fields": []any{}}
	fm.subs["contact"] = []map[string]any{{"id": "s1", "form_id": "contact", "created_at": "2026-11-19T12:00:00Z", "data": map[string]any{}, "meta": map[string]any{}}}
	form := "/apps/" + shop + "/submissions/contact/delete"
	c.Get("/forms").AssertOK().AssertSee(`action="`+form+`"`, "Delete the form Contact us", "submissions: 1")
	c.WithoutCSRF().Post(form, back("/forms")).AssertForbidden()
	other.Post(form, back("/forms")).AssertNotFound()
	if fm.forms["contact"] == nil {
		t.Fatal("deleted without the right to")
	}
	c.Post(form, back("/forms")).AssertRedirect("/forms?done=deleted")
	if fm.forms["contact"] != nil {
		t.Fatal("the form stayed")
	}
	if last := fm.last(); last.Method != http.MethodDelete || last.Path != "/internal/v1/apps/"+shop+"/forms/contact" {
		t.Fatalf("asked %+v", last)
	}
	c.Get("/forms?done=deleted").AssertOK().AssertSee("Deleted.", "No forms yet")
}

// The ticked rows of a list are deleted together.
func TestDeleteTicked(t *testing.T) {
	fp, ff, fm := newFakePages(t), newFakeFiles(t), newFakeForms(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	other := developer(t, apptest.New(t, app), "bob@example.com")
	shop, blog, theirs := createApp(t, c, "Shop"), createApp(t, c, "Blog"), createApp(t, other, "Theirs")
	tick := func(back string, items ...string) url.Values { return url.Values{"back": {back}, "item": items} }

	// Pages; a row ticked twice counts once, one that is gone already is no
	// failure.
	fp.templates["t1"] = map[string]any{"id": "t1", "name": "Article", "fields": []any{}, "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	fp.entries["own"] = map[string]any{"id": "own", "template_id": "t1", "name": "Main", "slug": "/main", "status": "draft", "version": 1}
	fp.entries["rec"] = map[string]any{"id": "rec", "template_id": "t1", "name": "Hello", "slug": "/main/hello", "status": "draft", "version": 1}
	fp.pages = map[string][]map[string]any{shop: {
		{"id": "own", "name": "Main", "slug": "/main", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
		{"id": "rec", "name": "Hello", "slug": "/main/hello", "data_of": "own", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
	}}
	c.Get("/pages?project="+shop).AssertOK().AssertSee(`action="/pages/delete"`, "data-check-all", `name="item" value="`+shop+`/rec"`, `data-design="Main"`).
		AssertDontSee(`data-design="Hello"`)
	c.WithoutCSRF().Post("/pages/delete", tick("/pages", shop+"/rec")).AssertForbidden()
	other.Post("/pages/delete", tick("/pages", shop+"/rec")).AssertNotFound()
	if len(fp.entries) != 2 {
		t.Fatal("deleted without the right to")
	}
	c.Post("/pages/delete", tick("/pages?q=main", shop+"/own", shop+"/rec", shop+"/rec", shop+"/gone")).
		AssertRedirect("/pages?count=3&done=deleted&q=main")
	if len(fp.entries) != 0 {
		t.Fatalf("left: %v", fp.entries)
	}

	// Files.
	for _, id := range []string{"f1", "f2", "f3"} {
		ff.files[id] = map[string]any{"id": id, "folder_id": nil, "name": id + ".txt", "mime": "text/plain", "size": 10, "visibility": "private",
			"status": "ready", "version": 1, "updated_at": "2026-11-12T10:00:00Z"}
	}
	c.Get("/files").AssertOK().AssertSee(`action="/files/delete"`, `value="`+shop+`/f1"`)
	// A row of someone else's project: nothing of the group is deleted.
	c.Post("/files/delete", tick("/files", shop+"/f1", theirs+"/f2")).AssertNotFound()
	c.Post("/files/delete", tick("/files", "f1")).AssertNotFound()
	many := make([]string, 26)
	for i := range many {
		many[i] = shop + "/x" + string(rune('a'+i))
	}
	c.Post("/files/delete", tick("/files", many...)).AssertStatus(http.StatusBadRequest)
	if len(ff.files) != 3 {
		t.Fatalf("left: %v", ff.files)
	}
	c.Post("/files/delete", tick("https://evil.example/files", shop+"/f1", shop+"/f2")).AssertRedirect("/files?count=2&done=deleted")
	if len(ff.files) != 1 || ff.files["f3"] == nil {
		t.Fatalf("left: %v", ff.files)
	}
	c.Post("/files/delete", tick("/files")).AssertRedirect("/files")

	// Forms, of two projects; the one that cannot be deleted is named and
	// stays ticked, the others go.
	for _, id := range []string{"contact", "news", "order"} {
		fm.forms[id] = map[string]any{"id": id, "name": "Form " + id, "version": 1.0, "fields": []any{}}
	}
	fm.subs["contact"] = []map[string]any{{"id": "s1", "form_id": "contact", "created_at": "2026-11-19T12:00:00Z", "data": map[string]any{}, "meta": map[string]any{}}}
	fm.stuck = "news"
	c.Get("/forms").AssertOK().AssertSee(`action="/forms/delete"`, `data-sent="1"`)
	r := c.Post("/forms/delete", tick("/forms?project="+shop, shop+"/contact", shop+"/news", blog+"/order")).AssertRedirect()
	loc := r.Header().Get("Location")
	want := "/forms?" + url.Values{"count": {"2"}, "done": {"deleted"}, "failed": {shop + "/news"}, "project": {shop}}.Encode()
	if loc != want {
		t.Fatalf("redirect to %q, want %q", loc, want)
	}
	if len(fm.forms) != 1 || fm.forms["news"] == nil {
		t.Fatalf("left: %v", fm.forms)
	}
	c.Get(loc).AssertOK().AssertSee("Deleted: 2.", "Could not delete: Form news.", " checked ", `href="/forms?project=`+shop+`&amp;sort=name"`)
	c.Get("/forms").AssertDontSee("Could not delete", " checked ")
}

func TestUsersList(t *testing.T) {
	newFakeAuth(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	blog := createApp(t, c, "Blog")
	c.Get("/users").AssertOK().AssertSee("No users yet", `data-dialog="new-user"`, `data-action="/apps/`+blog+`/users"`)
	c.Post("/apps/"+shop+"/users", url.Values{"email": {"bob@example.com"}, "password": {"secret-password"}, "email_verified": {"1"}}).AssertRedirect()
	c.Post("/apps/"+blog+"/users", url.Values{"email": {"eve@example.com"}, "username": {"eve"}, "password": {"secret-password"}}).AssertRedirect()
	c.Get("/users").AssertOK().AssertSee("bob@example.com", "eve@example.com", "Confirmed", "Not confirmed", "2 rows")
	c.Get("/users?verified=yes").AssertSee("bob@example.com").AssertDontSee("eve@example.com")
	c.Get("/users?q=eve").AssertSee("eve@example.com").AssertDontSee("bob@example.com")
	c.Get("/users?project="+shop).AssertSee("bob@example.com", `action="/apps/`+shop+`/users"`).AssertDontSee("eve@example.com")
	r := c.Get("/users?sort=email").AssertOK()
	before(t, r, "bob@example.com", "eve@example.com")
}

func TestSettings(t *testing.T) {
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	blog := createApp(t, c, "Blog")
	createKey(t, c, shop, url.Values{"name": {"srv-key"}, "kind": {"server"}, "scopes": {"auth:login"}})
	createKey(t, c, blog, url.Values{"name": {"web-key"}, "kind": {"browser"}, "scopes": {"pages:read"}, "origins": {"https://blog.example"}})

	c.Get("/settings").AssertOK().AssertSee(`value="Dev"`, `value="ann@example.com"`, ">Shop<", ">Blog<", shop, "srv-key", "web-key", "pages:read",
		`action="/apps/`+shop+`/keys/`, `/revoke"`, `data-dialog="new-key"`, `data-action="/apps/`+blog+`/keys"`)
	c.Get("/settings?project=" + blog).AssertSee("web-key").AssertDontSee("srv-key")
	c.Get("/settings?q=srv").AssertSee("srv-key").AssertDontSee("web-key")

	// The profile.
	form := func(kv ...string) url.Values {
		v := url.Values{"name": {"Ann Lee"}, "email": {"ann.lee@example.com"}}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	c.Post("/settings/profile", form("email", "nope")).AssertUnprocessable()
	c.Post("/settings/profile", form("password", "new-password-1", "password_confirmation", "new-password-1")).
		AssertUnprocessable().AssertSee("Enter your current password")
	c.Post("/settings/profile", form("current_password", "wrong", "password", "new-password-1", "password_confirmation", "new-password-1")).
		AssertUnprocessable().AssertSee("The current password is wrong.")
	c.Post("/settings/profile", form("password", "new-password-1", "password_confirmation", "other")).AssertUnprocessable()
	other := developer(t, apptest.New(t, app), "taken@example.com")
	_ = other
	c.Post("/settings/profile", form("email", "taken@example.com")).AssertUnprocessable().AssertSee("already been taken")
	c.Post("/settings/profile", form("current_password", "secret-password", "password", "new-password-1", "password_confirmation", "new-password-1")).
		AssertRedirect("/settings?saved=profile")
	c.Get("/settings?saved=profile").AssertOK().AssertSee("Profile saved.", `value="Ann Lee"`, `<span class="avatar">AL</span>`, "ann.lee@example.com")
	// Still signed in, and the new password works.
	c.Get("/pages").AssertOK()
	fresh := apptest.New(t, app)
	fresh.Get("/login")
	fresh.Post("/login", url.Values{"email": {"ann.lee@example.com"}, "password": {"new-password-1"}}).AssertRedirect("/dashboard")
	old := apptest.New(t, app)
	old.Get("/login")
	old.Post("/login", url.Values{"email": {"ann.lee@example.com"}, "password": {"secret-password"}}).AssertStatus(http.StatusUnprocessableEntity)
}
