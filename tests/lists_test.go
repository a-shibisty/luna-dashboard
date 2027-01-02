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
		`href="/pages" class="active" aria-current="page"`, `href="/forms"`, `href="/files"`, `href="/users"`, `href="/settings"`,
		"All projects", `href="/project?id=`+shop, `data-dialog="new-project"`, `action="/apps"`,
		`action="/pages" role="search"`, `placeholder="Search pages…"`, `href="/prefs?lang=ru`, `href="/prefs?theme=dark`,
		`<span class="avatar">D</span>`, `action="/logout"`)
	// The search goes where the developer is.
	c.Get("/users").AssertSee(`action="/users" role="search"`, `placeholder="Search users…"`)
	c.Get("/apps/" + shop + "/users").AssertSee(`action="/apps/` + shop + `/users" role="search"`)
	// Templates and Custom Fields are in Pages now: their old addresses lead there.
	c.Get("/pages").AssertDontSee(`href="/templates"`, `href="/fields"`)
	c.Get("/templates?project=" + shop + "&q=x").AssertRedirect("/pages?project=" + shop + "&q=x")
	c.Get("/fields").AssertRedirect("/pages")
	c.Get("/apps/" + shop + "/pages/entries").AssertRedirect("/pages?project=" + shop)
	c.Get("/apps/" + shop + "/fields/new").AssertSee(`href="/pages" class="active"`)
	c.Get("/forms").AssertSee(`href="/forms" class="active"`, `placeholder="Search forms…"`)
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

func TestPagesList(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	blog := createApp(t, c, "Blog")
	c.Get("/pages").AssertOK().AssertSee("No pages yet")
	fp.pages = map[string][]map[string]any{
		shop: {{"id": "p1", "name": "Home", "slug": "/", "page_kind": "free", "status": "published", "updated_at": "2026-11-10T10:00:00Z"},
			{"id": "p2", "name": "Hello", "slug": "/hello", "page_kind": "free", "status": "draft", "updated_at": "2026-11-12T10:00:00Z"},
			{"id": "p9", "name": "Grinder", "slug": "/hello/grinder", "data_of": "p2", "status": "draft", "updated_at": "2026-11-13T10:00:00Z"}},
		blog: {{"id": "p3", "name": "Posts", "slug": "posts", "page_kind": "free", "status": "draft", "updated_at": "2026-11-11T10:00:00Z"}},
	}
	r := c.Get("/pages").AssertOK().AssertSee("Home", "Hello", "Posts", "<code>/</code>", "<code>/posts</code>", "3 rows",
		`href="?project=`+blog+`"`, `href="/apps/`+shop+`/pages/preview?id=p1"`, `id="pages-tree"`)
	before(t, r, ">Posts<", ">Hello<") // the trees of the projects by name: Blog, then Shop
	r = c.Get("/pages?sort=updated&dir=desc").AssertOK().AssertSee(`aria-sort="descending"`).AssertDontSee(`id="pages-tree"`)
	before(t, r, ">Hello<", ">Posts<") // newest first
	before(t, r, ">Posts<", ">Home<")
	r = c.Get("/pages?sort=name").AssertOK().AssertSee(`href="/pages?dir=desc&amp;sort=name"`, `aria-sort="ascending"`)
	before(t, r, ">Hello<", ">Home<")
	before(t, r, ">Home<", ">Posts<")
	r = c.Get("/pages?sort=name&dir=desc").AssertOK()
	before(t, r, ">Posts<", ">Hello<")

	c.Get("/pages?q=HOM").AssertSee(">Home<", "1 row").AssertDontSee(">Posts<", ">Hello<")
	c.Get("/pages?q=blog").AssertSee(">Posts<").AssertDontSee(">Home<")
	c.Get("/pages?status=draft").AssertSee(">Hello<", ">Posts<").AssertDontSee(">Home<")
	c.Get("/pages").AssertDontSee(">Grinder<") // filled in through Hello's fields: its popup
	// A picked project lists its designs too: the page editor (luna-studio)
	// is heavy and opens only from a row, on that page.
	c.Get("/pages?project="+blog).AssertOK().AssertSee(">Posts<", `href="/apps/`+blog+`/pages?open=p3"`).AssertDontSee(">Home<")
	// A page without custom fields has a + for them; one with them shows
	// their name, a + for a new page and the list of its pages.
	c.Get("/pages").AssertSee(`data-frame="Custom Fields: Home" href="/apps/` + shop + `/fields/new?page=p1"`).AssertDontSee(`/pages/entries?page=`)
	fp.templates["t1"] = map[string]any{"id": "t1", "name": "Article", "fields": []any{map[string]any{"name": "title", "type": "text"}}, "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	fp.templates["t2"] = map[string]any{"id": "t2", "name": "Loose", "fields": []any{}, "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	fp.entries["p2"] = map[string]any{"id": "p2", "template_id": "t1", "name": "Hello", "slug": "", "status": "draft", "version": 1}
	fp.entries["p9"] = map[string]any{"id": "p9", "template_id": "t1", "name": "Grinder", "slug": "", "status": "draft", "version": 1}
	c.Get("/pages?project="+shop).AssertSee(`href="/apps/`+shop+`/fields/t1"`, `Article<span class="n">1</span>`,
		`href="/apps/`+shop+`/pages/entries?page=p2&amp;add=1"`, `href="/apps/`+shop+`/pages/entries?page=p2"`,
		`href="/apps/`+shop+`/fields/new?page=p1"`, `href="/apps/`+shop+`/pages/entries/p1?only=seo"`,
		"Custom fields no page shows:", `href="/apps/`+shop+`/fields/t2"`, ">Loose<", `data-dialog="new-page"`, `action="/apps/`+shop+`/pages/new"`)
	c.Get("/pages?data=with").AssertSee(">Hello<").AssertDontSee(">Home<", ">Posts<")
	c.Get("/pages?data=without").AssertSee(">Home<", ">Posts<").AssertDontSee(">Hello<")
	// The search can be kept to one field.
	c.Get("/pages?q=article").AssertSee(">Hello<", `name="in"`, `<option value="fields" >Custom Fields</option>`).AssertDontSee(">Home<")
	c.Get("/pages?q=article&in=name").AssertSee("Nothing matches").AssertDontSee(">Hello<")
	c.Get("/pages?q=article&in=fields").AssertSee(">Hello<", `<option value="fields" selected>`)
	c.Get("/pages?q=hello&in=address").AssertSee(">Hello<").AssertDontSee(">Home<")
	c.Get("/pages?q=shop&in=project").AssertSee(">Home<", ">Hello<").AssertDontSee(">Posts<")
	c.Get("/pages?q=hello&in=nonsense").AssertSee(">Hello<") // an unknown field: everywhere

	// A page's popup: the pages filled in through its fields, a flat list.
	pop := "/apps/" + shop + "/pages/entries?page=p2"
	c.Get(pop).AssertOK().AssertSee("Pages of “Hello”", ">Grinder<", "the page itself", `name="page" value="p2"`, `action="/bulk/pages"`,
		`data-confirm="Delete the page “Grinder”?"`, `id="frame-dialog"`).AssertDontSee(`class="framed"`, `data-confirm="Delete the page “Hello”?"`)
	// In the popup (frame=1) the page comes alone and may be framed by the dashboard.
	r = c.Get(pop+"&frame=1").AssertOK().AssertSee(`class="framed"`, ">Grinder<").AssertDontSee(`id="sidebar"`)
	if got := r.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("the popup's X-Frame-Options: %q", got)
	}
	if got := c.Get("/pages?frame=1").AssertOK().AssertSee(`id="sidebar"`).Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("a list's X-Frame-Options: %q", got)
	}
	c.Get("/apps/"+shop+"/pages/entries?page=p1").AssertOK().AssertSee("This page has no custom fields yet.", `href="/apps/`+shop+`/fields/new?page=p1"`)
	c.Get("/apps/" + shop + "/pages/entries?page=p9").AssertNotFound() // a record has no pages of its own
	// A new page of the list: a record of that page, opened to be filled in; in the popup it stays there.
	c.Post("/apps/"+shop+"/pages/entries", url.Values{"page": {"p2"}, "name": {""}}).AssertUnprocessable().AssertSee("Pages of “Hello”")
	c.Post("/apps/"+shop+"/pages/entries", url.Values{"page": {"p1"}, "name": {"X"}}).AssertUnprocessable().AssertSee("This page has no custom fields yet.")
	loc := c.Post("/apps/"+shop+"/pages/entries", url.Values{"page": {"p2"}, "name": {"Mill"}, "frame": {"1"}}).AssertStatus(303).Header().Get("Location")
	if !strings.HasPrefix(loc, "/apps/"+shop+"/pages/entries/") || !strings.HasSuffix(loc, "?frame=1") {
		t.Fatalf("after adding a page in the popup: %q", loc)
	}
	made := fp.pages[shop][len(fp.pages[shop])-1]
	if made["name"] != "Mill" || made["data_of"] != "p2" || made["slug"] != "/hello/mill" {
		t.Fatalf("the new page: %v", made)
	}
	id, _ := made["id"].(string)
	c.Get("/apps/"+shop+"/pages/entries/"+id).AssertOK().AssertSee(`href="/apps/`+shop+`/pages/entries?page=p2"`, "takes the SEO of the page “Hello”", "Delete the page")
	c.Post("/apps/"+shop+"/pages/entries/"+id+"/delete", url.Values{"frame": {"1"}}).AssertRedirect(pop + "&saved=deleted&frame=1")
	// A page's SEO alone, whether it has fields or not.
	c.Get("/apps/"+shop+"/pages/entries/p2?only=seo").AssertOK().AssertSee(`name="only" value="seo"`, `name="seo_title"`, "the default of the pages filled in through its fields", "Such pages now: 1.").
		AssertDontSee(`name="version"`)
	c.Post("/apps/"+shop+"/pages/entries/p2", url.Values{"only": {"seo"}, "seo": {"1"}, "seo_title": {"%s — Shop"}, "frame": {"1"}}).
		AssertRedirect("/apps/" + shop + "/pages/entries/p2?saved=draft&only=seo&frame=1")
	// A new empty page from the list.
	c.Post("/apps/"+shop+"/pages/new", url.Values{"name": {"About us"}}).AssertRedirect("/pages?project=" + shop + "&saved=page")
	if last := fp.pages[shop][len(fp.pages[shop])-1]; last["name"] != "About us" || last["slug"] != "/about-us" || last["data_of"] != nil {
		t.Fatalf("the new page: %v", last)
	}
	c.Post("/apps/"+shop+"/pages/new", url.Values{"name": {""}}).AssertRedirect("/pages?project=" + shop + "&saved=page-failed")
	// The editor is told which page to open, and only an id gets there.
	c.Get("/apps/"+blog+"/pages?open=p3").AssertOK().AssertSee(`"open":"p3"`, `href="/pages?project=`+blog+`"`)
	c.Get("/apps/" + blog + "/pages?open=%22%3E%3Cscript%3E").AssertOK().AssertSee(`"open":""`)

	// Pages of 25 rows.
	var many []map[string]any
	for i := range 30 {
		many = append(many, map[string]any{"id": "m" + string(rune('a'+i)), "name": "Page " + string(rune('a'+i)), "slug": "x", "page_kind": "free", "status": "draft", "updated_at": "2026-11-01T10:00:00Z"})
	}
	fp.pages[blog] = many
	c.Get("/pages?project="+blog+"&sort=name").AssertSee("1–25", "30", `rel="next"`, "Page y").AssertDontSee("Page z", `rel="prev"`)
	c.Get("/pages?project="+blog+"&sort=name&page=2").AssertSee("26–30", "Page z", `rel="prev"`).AssertDontSee(`rel="next"`, ">Page a<")
	c.Get("/pages?project=" + blog + "&sort=name&page=99").AssertOK().AssertSee("26–30")
	// One project, nothing sorted: the tree, whole.
	c.Get("/pages?project="+blog).AssertOK().AssertSee(`id="pages-tree"`, "Page a", "Page z", "30 rows")

	// Without luna-pages the list says so.
	t.Setenv("LUNA_PAGES_URL", "")
	c2 := developer(t, apptest.New(t, newApp(t)), "bob@example.com")
	createApp(t, c2, "Mine")
	c2.Get("/pages").AssertOK().AssertSee(`class="alert"`, "Mine:", "not connected")
}

func TestFilesList(t *testing.T) {
	ff := newFakeFiles(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	shop := createApp(t, c, "Shop")
	c.Get("/files?all=1").AssertOK().AssertSee("No files yet")
	ff.files["f1"] = map[string]any{"id": "f1", "folder_id": "dir", "name": "deep.png", "mime": "image/png", "size": int64(2048), "visibility": "public",
		"status": "ready", "url": "https://cdn.test/f1", "version": 1, "updated_at": "2026-11-11T10:00:00Z"}
	ff.files["f2"] = map[string]any{"id": "f2", "folder_id": nil, "name": "notes.txt", "mime": "text/plain", "size": int64(10), "visibility": "private",
		"status": "ready", "version": 1, "updated_at": "2026-11-12T10:00:00Z"}
	// Nothing searched: the projects as folders; a picked one opens its own.
	c.Get("/files").AssertOK().AssertSee(`href="/apps/`+shop+`/files"`, ">Shop<", `href="/files?all=1"`, `href="/files?view=grid"`).AssertDontSee("deep.png")
	c.Get("/files?view=grid").AssertOK().AssertSee(`class="tile"`, "2 files")
	c.Get("/files?project=" + shop).AssertRedirect("/apps/" + shop + "/files")
	c.Get("/files?project=" + shop + "&q=deep").AssertOK().AssertSee("deep.png")
	c.Get("/files?all=1").AssertOK().AssertSee("deep.png", "notes.txt", "2 KB", `src="https://cdn.test/f1"`, `href="/apps/`+shop+`/files/file/f1"`, `name="all" value="1"`)
	if q := ff.last().Query; !strings.Contains(q, "all=1") {
		t.Fatalf("query %q", q)
	}
	c.Get("/files?type=image").AssertSee("deep.png").AssertDontSee("notes.txt")
	c.Get("/files?type=other").AssertSee("notes.txt").AssertDontSee("deep.png")
	c.Get("/files?visibility=private").AssertSee("notes.txt").AssertDontSee("deep.png")
	r := c.Get("/files?sort=size").AssertOK()
	before(t, r, "notes.txt", "deep.png")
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
