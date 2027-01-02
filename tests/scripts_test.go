package tests

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	apptest "fullstack-testing"

	"luna-dashboard/app/http/controllers"
	"luna-dashboard/app/scriptsapi"
)

const scriptsToken = "scripts-token-for-tests"

// fakeScripts is luna-scripts' internal API, enough for the dashboard:
// scripts in memory, by application.
type fakeScripts struct {
	mu      sync.Mutex
	scripts map[string]map[string]any // id → script (with "app")
	calls   []fakeCall
	purged  []string
	n       int
}

func newFakeScripts(t *testing.T) *fakeScripts {
	t.Helper()
	f := &fakeScripts{scripts: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("LUNA_SCRIPTS_URL", srv.URL)
	t.Setenv("LUNA_SCRIPTS_TOKEN", scriptsToken)
	return f
}

func (f *fakeScripts) last() fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func (f *fakeScripts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	f.calls = append(f.calls, fakeCall{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("If-Match"), r.Header.Get("Cookie"), r.Header.Get("X-CSRF-Token"), string(raw)})
	w.Header().Set("Content-Type", "application/json")
	send := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
	if r.Header.Get("Authorization") != "Bearer "+scriptsToken {
		send(401, map[string]string{"error": "no"})
		return
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	path := strings.TrimPrefix(r.URL.Path, "/internal/v1/")
	if path == "catalogue" {
		send(200, map[string]any{"graph": "flow", "nodes": []any{}})
		return
	}
	seg := strings.Split(path, "/") // apps/{app}[/scripts[/{id}[/…]]]
	if len(seg) < 2 || seg[0] != "apps" {
		send(404, map[string]string{"error": "Not found.", "code": "not_found"})
		return
	}
	app := seg[1]
	if len(seg) == 3 && seg[2] == "forms" && r.Method == "GET" {
		send(200, map[string]any{"forms": []any{map[string]any{"id": "contact", "name": "Contact us"}}})
		return
	}
	if len(seg) == 3 && seg[2] == "secrets" && r.Method == "GET" {
		send(200, map[string]any{"secrets": []any{map[string]any{"id": "sec-1", "vault": "Keys", "name": "Shop API", "kind": "api_key", "host": "api.shop.test", "fields": []any{}}}})
		return
	}
	if len(seg) == 2 && r.Method == "DELETE" {
		f.purged = append(f.purged, app)
		for id, s := range f.scripts {
			if s["app"] == app {
				delete(f.scripts, id)
			}
		}
		send(200, map[string]any{"scripts": 0})
		return
	}
	if len(seg) == 3 {
		switch r.Method {
		case "GET":
			list := []map[string]any{}
			for _, s := range f.scripts {
				if s["app"] == app {
					list = append(list, s)
				}
			}
			send(200, map[string]any{"scripts": list})
		case "POST":
			name, _ := body["name"].(string)
			if name == "Taken" {
				send(422, map[string]any{"error": "The given data was invalid.", "code": "invalid", "errors": map[string][]string{"name": {"The application already has a script with this name."}}})
				return
			}
			f.n++
			id := "cccccccc-0000-4000-8000-" + strings.Repeat("0", 12-len(itoa(f.n))) + itoa(f.n)
			s := map[string]any{"id": id, "app": app, "name": name, "owner": body["owner"], "description": "", "version": 1, "status": "draft", "timeout_ms": 60000, "max_attempts": 1,
				"triggers": []any{map[string]any{"node": "hook", "type": "trigger.webhook"}}, "created_at": "2027-01-01T10:00:00Z", "updated_at": "2027-01-01T10:00:00Z"}
			f.scripts[id] = s
			send(201, s)
		}
		return
	}
	s := f.scripts[seg[3]]
	if s == nil || s["app"] != app {
		send(404, map[string]string{"error": "Not found.", "code": "not_found"})
		return
	}
	switch {
	case len(seg) == 4 && r.Method == "GET":
		send(200, s)
	case len(seg) == 4 && r.Method == "PUT":
		if r.Header.Get("If-Match") != `"`+itoa(s["version"].(int))+`"` {
			send(412, map[string]any{"error": "changed", "code": "version", "version": s["version"]})
			return
		}
		for k, v := range body {
			s[k] = v
		}
		s["version"] = s["version"].(int) + 1
		send(200, s)
	case len(seg) == 4 && r.Method == "DELETE":
		delete(f.scripts, seg[3])
		w.WriteHeader(204)
	case len(seg) == 5 && seg[4] == "runs" && r.Method == "GET":
		send(200, map[string]any{"runs": []map[string]any{
			{"id": "dddddddd-0000-4000-8000-000000000002", "seq": 2, "kind": "job", "version": 3, "trigger_type": "trigger.webhook", "mode": "stack", "status": "failed", "attempt": 2, "error": "No orders.", "ms": 12, "created_at": "2027-01-01T11:00:00Z", "finished_at": "2027-01-01T11:00:01Z"},
			{"id": "dddddddd-0000-4000-8000-000000000003", "seq": 3, "kind": "sub", "version": 3, "trigger_type": "trigger.script", "mode": "queue", "status": "waiting", "attempt": 1, "ms": 2, "created_at": "2027-01-01T11:30:00Z", "resume_at": "2027-01-03T11:30:00Z"},
			{"id": "dddddddd-0000-4000-8000-000000000001", "seq": 1, "kind": "test", "version": nil, "trigger_type": "trigger.manual", "mode": "queue", "status": "succeeded", "attempt": 1, "ms": 5, "created_at": "2027-01-01T10:30:00Z", "finished_at": "2027-01-01T10:30:00Z"},
		}})
	default:
		send(200, map[string]any{"ok": true, "path": path})
	}
}

func TestScriptingBundle(t *testing.T) {
	files, err := controllers.ScriptingBundle()
	if err != nil {
		t.Fatal(err) // the file and manifest.json disagree: see resources/scripting/README.md
	}
	f := files["luna-scripting.js"]
	if f == nil || !strings.Contains(f.Source, "@blueprintsjs/core") || !strings.Contains(f.Source, "flow") {
		t.Fatalf("the bundle's manifest: %+v", f)
	}
	c := apptest.New(t, newApp(t))
	if !strings.HasPrefix(f.URL(), "/assets/scripting/luna-scripting.js?v=") {
		t.Fatal(f.URL())
	}
	r := c.Get(f.URL()).AssertOK().AssertHeader("Cache-Control", "public, max-age=31536000, immutable").AssertHeader("Content-Type", "text/javascript; charset=utf-8")
	sum := sha256.Sum256([]byte(r.Text()))
	if hex.EncodeToString(sum[:]) != f.SHA256 {
		t.Fatal("served bytes differ from the manifest")
	}
	if !strings.Contains(r.Text(), "LunaScripting") {
		t.Fatal("not the script editor")
	}
	c.Get("/assets/scripting/manifest.json").AssertNotFound()
	c.Get("/assets/scripting/grapes.min.js").AssertNotFound() // the other bundle's
	c.Get("/assets/editor/luna-scripting.js").AssertNotFound()
}

func TestScriptingTargets(t *testing.T) {
	app := "11111111-1111-4111-8111-111111111111"
	base := "/internal/v1/apps/" + app + "/scripts/"
	for _, c := range []struct{ method, path, want string }{
		{"GET", "catalogue", "/internal/v1/catalogue"},
		{"POST", "validate", "/internal/v1/validate"},
		{"GET", "secrets", "/internal/v1/apps/" + app + "/secrets"},
		{"GET", "forms", "/internal/v1/apps/" + app + "/forms"},
		{"GET", "s1", base + "s1"},
		{"PUT", "s1", base + "s1"},
		{"POST", "s1/activate", base + "s1/activate"},
		{"POST", "s1/pause", base + "s1/pause"},
		{"POST", "s1/test", base + "s1/test"},
		{"POST", "s1/runs", base + "s1/runs"},
		{"GET", "s1/runs", base + "s1/runs"},
		{"GET", "s1/runs/r1", base + "s1/runs/r1"},
		{"POST", "s1/runs/r1/cancel", base + "s1/runs/r1/cancel"},
		{"GET", "s1/versions", base + "s1/versions"},
		{"GET", "s1/versions/2", base + "s1/versions/2"},
		{"GET", "s1/triggers", base + "s1/triggers"},
		{"POST", "s1/triggers/t1/token", base + "s1/triggers/t1/token"},
		// creating and deleting are the dashboard's forms; nothing else is open
		{"POST", "forms", ""}, {"GET", "forms/contact", ""}, {"GET", "forms/contact/runs", ""},
		{"POST", "secrets", ""}, {"GET", "secrets/x", ""}, {"PUT", "secrets", ""}, {"POST", "secrets/resolve", ""}, {"GET", "secrets/x/runs", ""},
		{"POST", "s1", ""}, {"DELETE", "s1", ""}, {"POST", "catalogue", ""}, {"GET", "validate", ""}, {"PUT", "catalogue", ""},
		{"GET", "s1/activate", ""}, {"POST", "s1/triggers", ""}, {"GET", "s1/triggers/t1/token", ""}, {"POST", "s1/triggers/t1", ""}, {"POST", "s1/versions", ""}, {"DELETE", "s1/runs/r1", ""}, {"POST", "s1/runs/r1/other", ""},
		{"GET", "", ""}, {"GET", "../jobs/execute", ""}, {"POST", "s1//test", ""}, {"GET", "s1/runs/r1/cancel/x", ""}, {"POST", "jobs/execute", ""},
	} {
		if got := scriptsapi.Target(c.method, app, c.path); got != c.want {
			t.Errorf("%s %q → %q, want %q", c.method, c.path, got, c.want)
		}
	}
}

func TestScripting(t *testing.T) {
	fake := newFakeScripts(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	c.Get("/scripts").AssertOK().AssertSee("Scripting", "Create your first project")
	id := createApp(t, c, "Shop")

	c.Get("/scripts").AssertOK().AssertSee("No scripts yet", "New script", `action="/scripts"`)
	// a new script belongs to the developer: the owner is theirs, not the form's
	c.Post("/scripts", url.Values{"project": {id}, "name": {""}}).AssertUnprocessable().AssertSee("The name is required.")
	c.Post("/scripts", url.Values{"project": {"00000000-0000-4000-8000-000000000000"}, "name": {"x"}}).AssertUnprocessable().AssertSee("Choose a project.")
	c.Post("/scripts", url.Values{"project": {id}, "name": {"Taken"}}).AssertUnprocessable().AssertSee("already has a script with this name", "data-open")
	r := c.Post("/scripts", url.Values{"project": {id}, "name": {"Orders"}, "owner": {"dev:999"}}).AssertRedirect()
	home := r.Header().Get("Location")
	sid := strings.TrimPrefix(home, "/apps/"+id+"/scripts/")
	if len(sid) != 36 {
		t.Fatalf("redirect to %q", home)
	}
	created := fake.last()
	var sent map[string]any
	_ = json.Unmarshal([]byte(created.Body), &sent)
	owner, _ := sent["owner"].(string)
	if created.Method != "POST" || !strings.HasPrefix(owner, "dev:") || owner == "dev:999" || sent["name"] != "Orders" || created.Cookie != "" {
		t.Fatalf("create: %+v", created)
	}

	c.Get("/scripts").AssertOK().AssertSee("Orders", home, "Webhook", "Draft", "Shop")
	c.Get("/scripts?q=nothing").AssertOK().AssertDontSee(home)
	c.Get("/scripts?status=active").AssertOK().AssertDontSee(home)

	// the editor's page
	api := "/apps/" + id + "/scripts-api"
	r = c.Get(home).AssertOK().AssertHeader("Cache-Control", "no-store").
		AssertSee("/assets/scripting/luna-scripting.js?v=", `"api":"`+api+`"`, `"script":"`+sid+`"`, "LunaScripting.mount(", `"words":{`, "Test run", "Activate", "What starts it", `"run:succeeded"`, `action="`+home+`/delete"`)
	csrf := c.Cookie("csrf_token")
	if csrf == "" || !strings.Contains(r.Text(), `"csrf":"`+csrf+`"`) {
		t.Fatal("the editor page does not carry the CSRF token")
	}
	c.Get(home+"?run=dddddddd-0000-4000-8000-000000000001").AssertOK().AssertSee(`"run":"dddddddd-0000-4000-8000-000000000001"`, "Edit the script").AssertDontSee(`id="ls-save"`)
	c.Get("/apps/" + id + "/scripts/cccccccc-0000-4000-8000-999999999999").AssertNotFound()

	// the editor's calls: the service token goes on, the cookies and the CSRF token do not
	ed := c.WithHeader("X-CSRF-Token", csrf)
	ed.GetJSON(api+"/catalogue").AssertOK().AssertJSONPath("graph", "flow")
	if got := fake.last(); got.Path != "/internal/v1/catalogue" || got.Cookie != "" || got.CSRF != "" {
		t.Fatalf("catalogue: %+v", got)
	}
	// the project's forms, for the nodes that take one
	ed.GetJSON(api+"/forms").AssertOK().AssertJSONPath("forms.0.name", "Contact us")
	if got := fake.last(); got.Path != "/internal/v1/apps/"+id+"/forms" {
		t.Fatalf("forms: %+v", got)
	}
	// the names of the Vault's secrets scripts may use, for the editor's list
	ed.GetJSON(api+"/secrets").AssertOK().AssertJSONPath("secrets.0.name", "Shop API")
	if got := fake.last(); got.Path != "/internal/v1/apps/"+id+"/secrets" || got.Cookie != "" {
		t.Fatalf("secrets: %+v", got)
	}
	ed.WithHeader("If-Match", `"1"`).PutJSON(api+"/"+sid, map[string]any{"graph": map[string]any{"type": "flow"}, "owner": "dev:999"}).AssertOK().AssertJSONPath("version", float64(2))
	got := fake.last()
	if got.Method != "PUT" || got.Path != "/internal/v1/apps/"+id+"/scripts/"+sid || got.IfMatch != `"1"` || strings.Contains(got.Body, "owner") || !strings.Contains(got.Body, `"graph"`) {
		t.Fatalf("save: %+v", got)
	}
	ed.WithHeader("If-Match", `"1"`).PutJSON(api+"/"+sid, map[string]any{"graph": map[string]any{}}).AssertStatus(412).AssertJSONPath("code", "version")
	ed.PostJSON(api+"/"+sid+"/test", map[string]any{"data": map[string]any{"a": 1}}).AssertOK().AssertJSONPath("path", "apps/"+id+"/scripts/"+sid+"/test")
	ed.PostJSON(api+"/"+sid+"/activate", nil).AssertOK()
	ed.Delete(api + "/" + sid).AssertNotFound() // not through the editor
	ed.PostJSON(api+"/", map[string]any{"name": "x"}).AssertNotFound()
	c.WithoutCSRF().PutJSON(api+"/"+sid, map[string]any{}).AssertForbidden()

	// the settings form
	c.Post(home, url.Values{"name": {"Orders 2"}, "description": {"d"}, "timeout": {"x"}, "attempts": {"2"}, "version": {"2"}}).AssertUnprocessable().AssertSee("number of seconds", "data-open")
	c.Post(home, url.Values{"name": {"Orders 2"}, "description": {"d"}, "timeout": {"90"}, "attempts": {"2"}, "version": {"1"}}).AssertUnprocessable().AssertSee("changed in another window")
	c.Post(home, url.Values{"name": {"Orders 2"}, "description": {"d"}, "timeout": {"90"}, "attempts": {"2"}, "version": {"2"}}).AssertRedirect(home)
	got = fake.last()
	if got.IfMatch != `"2"` || !strings.Contains(got.Body, `"timeout_ms":90000`) || !strings.Contains(got.Body, `"max_attempts":2`) || strings.Contains(got.Body, "graph") || strings.Contains(got.Body, "owner") {
		t.Fatalf("settings: %+v", got)
	}
	c.Get(home).AssertOK().AssertSee("Orders 2", `name="timeout" type="number" min="1" value="90"`)

	// the runs
	c.Get(home+"/runs").AssertOK().AssertSee("Runs", "Orders 2", home+"?run=dddddddd-0000-4000-8000-000000000002", "No orders.", "Failed", "attempt 2", "Version 3", "urgent", "Succeeded", "Test", "Manually",
		`data-cancel="dddddddd-0000-4000-8000-000000000003"`, "Waiting", "until 2027-01-03", "called", "Called by another script", "scripts-api/")
	if n := strings.Count(c.Get(home+"/runs").Body.String(), "data-cancel=\""); n != 1 {
		t.Fatalf("Cancel is offered for %d runs, want only the waiting one", n)
	}
	c.Get(home + "/runs?status=failed&kind=job&before=7").AssertOK()
	if got := fake.last(); !strings.Contains(got.Query, "status=failed") || !strings.Contains(got.Query, "kind=job") || !strings.Contains(got.Query, "before=7") || !strings.Contains(got.Query, "limit=51") {
		t.Fatalf("runs query: %s", got.Query)
	}

	// another developer sees none of it
	other := developer(t, apptest.New(t, app), "bob@example.com")
	other.Get(home).AssertNotFound()
	other.Get(home + "/runs").AssertNotFound()
	other.WithHeader("X-CSRF-Token", other.Cookie("csrf_token")).GetJSON(api + "/" + sid).AssertNotFound()
	other.Post(home+"/delete", nil).AssertNotFound()
	other.Post("/scripts", url.Values{"project": {id}, "name": {"Mine"}}).AssertUnprocessable()

	// Russian
	c.Get("/prefs?lang=ru&back=/scripts").AssertRedirect("/scripts")
	c.Get("/scripts").AssertOK().AssertSee("Скриптинг", "Новый скрипт", "Вебхук", "Черновик")
	c.Get(home).AssertOK().AssertSee("Тестовый запуск", "Активировать", `"run:succeeded":"Успешно"`)
	c.Get("/prefs?lang=en&back=/scripts").AssertRedirect("/scripts")

	// deleting
	c.Post(home+"/delete", nil).AssertRedirect("/scripts?project=" + id)
	c.Get(home).AssertNotFound()
	c.Post(home+"/delete", nil).AssertNotFound()

	// deleting the project removes its scripts
	c.Post("/apps/"+id+"/delete", nil).AssertRedirect()
	if len(fake.purged) != 1 || fake.purged[0] != id {
		t.Fatalf("purged: %v", fake.purged)
	}
}

func TestScriptingWithoutLunaScripts(t *testing.T) {
	t.Setenv("LUNA_SCRIPTS_URL", "")
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	id := createApp(t, c, "Shop")
	c.Get("/scripts").AssertOK().AssertSee("luna-scripts is not connected")
	c.Get("/apps/" + id + "/scripts/cccccccc-0000-4000-8000-000000000001").AssertStatus(http.StatusBadGateway).AssertSee("luna-scripts is not connected")
	c.WithHeader("X-CSRF-Token", c.Cookie("csrf_token")).GetJSON("/apps/" + id + "/scripts-api/catalogue").AssertStatus(http.StatusBadGateway)
}
