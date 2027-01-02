package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	apptest "fullstack-testing"
)

const jobsDashToken = "jobs-dashboard-token-123"

// fakeJobsAPI is luna-jobs as the dashboard sees it. Its jobs belong to
// the group that is asked first (the signed-in developer's).
type fakeJobsAPI struct {
	mu     sync.Mutex
	group  string
	jobs   []map[string]any
	calls  []string
	asked  []string
	refuse bool
}

func newFakeJobsAPI(t *testing.T) *fakeJobsAPI {
	t.Helper()
	f := &fakeJobsAPI{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("LUNA_JOBS_URL", srv.URL)
	t.Setenv("LUNA_JOBS_TOKEN", jobsDashToken)
	return f
}

func (f *fakeJobsAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	send := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
	if r.Header.Get("Authorization") != "Bearer "+jobsDashToken {
		send(401, map[string]string{"error": "no"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/internal/v1/")
	seg := strings.Split(path, "/")
	q := r.URL.Query()
	switch {
	case seg[0] == "groups":
		f.asked = append(f.asked, seg[1])
		if f.group == "" {
			f.group = seg[1]
		}
		send(200, map[string]any{"group": seg[1], "limit": 1, "pending": 3, "running": 1})
	case path == "jobs" && r.Method == "GET":
		f.asked = append(f.asked, q.Get("group"))
		f.calls = append(f.calls, "list "+r.URL.RawQuery)
		out := []map[string]any{}
		for _, j := range f.jobs {
			if q.Get("group") == f.group && (q.Get("state") == "" || j["state"] == q.Get("state")) {
				c := map[string]any{"group": f.group}
				for k, v := range j {
					c[k] = v
				}
				out = append(out, c)
			}
		}
		send(200, map[string]any{"jobs": out})
	case len(seg) == 2 && seg[0] == "jobs" && r.Method == "GET":
		for _, j := range f.jobs {
			if j["id"] == seg[1] {
				c := map[string]any{"group": f.group}
				for k, v := range j {
					c[k] = v
				}
				send(200, c)
				return
			}
		}
		send(404, map[string]string{"error": "not found"})
	case len(seg) == 3 && seg[0] == "jobs" && r.Method == "POST":
		f.calls = append(f.calls, seg[2]+" "+seg[1])
		if f.refuse {
			send(409, map[string]string{"error": "state", "code": "state"})
			return
		}
		send(200, map[string]any{"id": seg[1]})
	default:
		send(404, map[string]string{"error": "no route"})
	}
}

func jobID(n int) string { return "eeeeeeee-0000-4000-8000-00000000000" + string(rune('0'+n)) }

func TestMyQueue(t *testing.T) {
	scripts := newFakeScripts(t)
	jobs := newFakeJobsAPI(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	id := createApp(t, c, "Shop")
	home := c.Post("/scripts", url.Values{"project": {id}, "name": {"Orders"}}).AssertRedirect().Header().Get("Location")
	sid := strings.TrimPrefix(home, "/apps/"+id+"/scripts/")
	c.Get("/scripts").AssertOK().AssertSee(`href="/scripts/queue"`, "My queue")

	run := "dddddddd-0000-4000-8000-000000000009"
	what := func(m map[string]any) map[string]any {
		m["script"], m["app"] = sid, id
		return m
	}
	at := "2027-01-01T10:00:00Z"
	later := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	jobs.jobs = []map[string]any{
		{"id": jobID(1), "seq": 1, "kind": "script", "mode": "queue", "state": "running", "payload": what(map[string]any{"run": run}), "run_at": at, "attempts": 1, "max_attempts": 1, "created_at": at},
		{"id": jobID(2), "seq": 2, "kind": "script", "mode": "stack", "state": "pending", "payload": what(map[string]any{"run": run}), "run_at": at, "attempts": 0, "max_attempts": 1, "created_at": at},
		{"id": jobID(3), "seq": 3, "kind": "script", "mode": "queue", "state": "pending", "payload": what(map[string]any{"trigger": "cron1"}), "run_at": at, "attempts": 0, "max_attempts": 1, "created_at": at},
		{"id": jobID(4), "seq": 4, "kind": "script", "mode": "queue", "state": "pending", "payload": what(map[string]any{"run": run, "resume": 1}), "run_at": later, "attempts": 0, "max_attempts": 1, "created_at": at},
		{"id": jobID(5), "seq": 5, "kind": "script", "mode": "queue", "state": "failed", "payload": what(map[string]any{"run": run}), "error": `the target answered 422: {"code":"run_failed","error":"No orders.","run":"x"}`, "run_at": at, "attempts": 2, "max_attempts": 2, "created_at": at, "finished_at": at},
		{"id": jobID(6), "seq": 6, "kind": "script", "mode": "queue", "state": "pending", "payload": map[string]any{"run": run, "script": "cccccccc-0000-4000-8000-0000000000ff", "app": "99999999-9999-4999-8999-999999999999"}, "run_at": at, "attempts": 0, "max_attempts": 1, "created_at": at},
	}

	// The queue: what runs, then what waits, with the script's name and a link to the run.
	r := c.Get("/scripts/queue").AssertOK().AssertSee("My queue", "Waiting: 3", "Running: 1", "Orders", home+"?run="+run, "Shop", "A run", "By a schedule", "Goes on after a wait", "until ", "urgent",
		`action="/scripts/queue/`+jobID(2)+`/cancel"`)
	body := r.Body.String()
	if strings.Contains(body, jobID(5)) || strings.Contains(body, "No orders.") || strings.Contains(body, "/retry") {
		t.Fatal("a failed job is in the queue")
	}
	if strings.Count(body, "/cancel\"") != 4 || strings.Contains(body, "/apps/99999999") {
		t.Fatalf("cancel buttons: %d; or a link into someone else's project", strings.Count(body, "/cancel\""))
	}
	for _, g := range jobs.asked {
		if !strings.HasPrefix(g, "dev:") || g != jobs.group {
			t.Fatalf("asked luna-jobs for %q", g)
		}
	}
	c.Get("/scripts/queue?state=failed").AssertOK().AssertSee("No orders.", "attempt 2", `action="/scripts/queue/`+jobID(5)+`/retry"`, "Run again")
	c.Get("/scripts/queue?state=nonsense").AssertOK().AssertSee("Waiting: 3")

	// Cancel: a run is canceled in luna-scripts (which takes its job out); a schedule's job in luna-jobs.
	jobs.calls = nil
	c.Post("/scripts/queue/"+jobID(2)+"/cancel", nil).AssertRedirect("/scripts/queue?did=canceled")
	if got := scripts.last(); got.Method != "POST" || got.Path != "/internal/v1/apps/"+id+"/scripts/"+sid+"/runs/"+run+"/cancel" {
		t.Fatalf("luna-scripts got %+v", got)
	}
	if len(jobs.calls) != 0 {
		t.Fatalf("luna-jobs was told too: %v", jobs.calls)
	}
	c.Post("/scripts/queue/"+jobID(3)+"/cancel", nil).AssertRedirect("/scripts/queue?did=canceled")
	if len(jobs.calls) != 1 || jobs.calls[0] != "cancel "+jobID(3) {
		t.Fatalf("luna-jobs: %v", jobs.calls)
	}
	// A job that names a project that is not the developer's: only the job is taken out, nothing of that project is touched.
	before := len(scripts.calls)
	c.Post("/scripts/queue/"+jobID(6)+"/cancel", nil).AssertRedirect("/scripts/queue?did=canceled")
	if len(scripts.calls) != before || jobs.calls[len(jobs.calls)-1] != "cancel "+jobID(6) {
		t.Fatalf("someone else's project was reached: %v", jobs.calls)
	}
	c.Get("/scripts/queue?did=canceled").AssertOK().AssertSee("Canceled.")

	// Run again: a failed job only.
	c.Post("/scripts/queue/"+jobID(5)+"/retry", url.Values{"state": {"failed"}}).AssertRedirect("/scripts/queue?did=retried&state=failed")
	if jobs.calls[len(jobs.calls)-1] != "retry "+jobID(5) {
		t.Fatalf("luna-jobs: %v", jobs.calls)
	}
	n := len(jobs.calls)
	c.Post("/scripts/queue/"+jobID(2)+"/retry", nil).AssertRedirect("/scripts/queue?did=late")
	if len(jobs.calls) != n {
		t.Fatal("a waiting job was put back")
	}
	jobs.refuse = true
	c.Post("/scripts/queue/"+jobID(3)+"/cancel", nil).AssertRedirect("/scripts/queue?did=late")
	c.Get("/scripts/queue?did=late").AssertOK().AssertSee("Too late")
	jobs.refuse = false
	c.Post("/scripts/queue/eeeeeeee-0000-4000-8000-0000000000ff/cancel", nil).AssertNotFound()

	// Someone else sees an empty queue and cannot touch these jobs.
	d := developer(t, apptest.New(t, app), "bob@example.com")
	other := d.Get("/scripts/queue").AssertOK().AssertSee("The queue is empty").Body.String()
	if strings.Contains(other, "Orders") || strings.Contains(other, jobID(2)) {
		t.Fatal("another developer sees the queue")
	}
	n = len(jobs.calls)
	before = len(scripts.calls)
	d.Post("/scripts/queue/"+jobID(2)+"/cancel", nil).AssertNotFound()
	d.Post("/scripts/queue/"+jobID(5)+"/retry", nil).AssertNotFound()
	if len(scripts.calls) != before {
		t.Fatal("another developer's request reached luna-scripts")
	}
	for _, call := range jobs.calls[n:] {
		if !strings.HasPrefix(call, "list") {
			t.Fatalf("another developer's request changed a job: %s", call)
		}
	}
	apptest.New(t, app).Get("/scripts/queue").AssertRedirect()
}

func TestMyQueueWithoutLunaJobs(t *testing.T) {
	t.Setenv("LUNA_JOBS_URL", "")
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	c.Get("/scripts/queue").AssertStatus(http.StatusBadGateway).AssertSee("luna-jobs is not connected")
	c.Post("/scripts/queue/"+jobID(1)+"/cancel", nil).AssertNotFound()
}
