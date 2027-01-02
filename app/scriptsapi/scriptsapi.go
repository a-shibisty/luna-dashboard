// Package scriptsapi is the dashboard's client of luna-scripts' internal
// API (/internal/v1): the Scripting section lists, creates and deletes
// scripts through it and forwards the script editor's requests.
// luna-scripts trusts the path's application, so callers check that the
// signed-in developer owns it first.
package scriptsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fullstack"
	"fullstack/env"
)

// Config is how the dashboard reaches luna-scripts.
type Config struct {
	// URL is luna-scripts' internal address, e.g. http://luna-scripts:8080.
	// Empty: the section says that luna-scripts is not connected.
	URL string `env:"LUNA_SCRIPTS_URL"`
	// Token is one of luna-scripts' SCRIPTS_TOKENS (SCRIPTS_DASHBOARD_TOKEN).
	Token string `env:"LUNA_SCRIPTS_TOKEN"`
	// Timeout covers a test run, which answers when the script has ended
	// (luna-scripts' SCRIPTS_TEST_TIMEOUT is 30s).
	Timeout time.Duration `env:"LUNA_SCRIPTS_TIMEOUT" default:"45s"`
}

// MaxBody is the largest editor request forwarded: a script's graph
// (luna-scripts' SCRIPTS_MAX_GRAPH is 1 MiB) with some room.
const MaxBody = 2 << 20

// Errors.
var (
	// ErrNotConfigured: LUNA_SCRIPTS_URL or LUNA_SCRIPTS_TOKEN is not set.
	ErrNotConfigured = errors.New("luna-scripts is not connected (LUNA_SCRIPTS_URL, LUNA_SCRIPTS_TOKEN)")
	ErrNotFound      = errors.New("not found")
	// ErrVersion: the script changed since it was loaded (412).
	ErrVersion = errors.New("changed since it was loaded")
)

// Error is an answer of luna-scripts other than success, 404 and 412.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string][]string // 422
}

func (e *Error) Error() string { return fmt.Sprintf("luna-scripts: %d %s", e.Status, e.Message) }

// Trigger is a trigger node of a script's draft.
type Trigger struct {
	Node     string `json:"node"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Disabled bool   `json:"disabled"`
}

// RunBrief is a script's newest run.
type RunBrief struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// Script is a script as the lists show it (no graph).
type Script struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Owner         string    `json:"owner"`
	Version       int       `json:"version"`
	Status        string    `json:"status"` // draft, active, paused
	ActiveVersion *int      `json:"active_version"`
	Changed       bool      `json:"changed"`
	TimeoutMS     int       `json:"timeout_ms"`
	MaxAttempts   int       `json:"max_attempts"`
	Triggers      []Trigger `json:"triggers"`
	LastRun       *RunBrief `json:"last_run"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Run is a run of a script as the list shows it (no steps).
type Run struct {
	ID          string     `json:"id"`
	Seq         int64      `json:"seq"`
	Kind        string     `json:"kind"` // job, test, sub
	Version     *int       `json:"version"`
	TriggerNode string     `json:"trigger_node"`
	TriggerType string     `json:"trigger_type"`
	Mode        string     `json:"mode"`
	Status      string     `json:"status"`
	Attempt     int        `json:"attempt"`
	Error       string     `json:"error"`
	MS          int64      `json:"ms"`
	CreatedAt   time.Time  `json:"created_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	// ResumeAt: when a waiting run goes on.
	ResumeAt *time.Time `json:"resume_at"`
}

// Settings are the fields of a script the dashboard's form changes.
type Settings struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	TimeoutMS   int    `json:"timeout_ms"`
	MaxAttempts int    `json:"max_attempts"`
}

// Client calls luna-scripts.
type Client struct {
	cfg  Config
	http *http.Client
}

// New makes a client.
func New(cfg Config) *Client {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Provider puts a *Client into the container.
type Provider struct{}

// Register implements fullstack.Provider.
func (Provider) Register(app *fullstack.App) error {
	var cfg Config
	if err := env.Decode(&cfg); err != nil {
		return fmt.Errorf("scriptsapi: %w", err)
	}
	fullstack.Set(app, New(cfg))
	return nil
}

// Configured reports whether luna-scripts can be called.
func (c *Client) Configured() bool { return c.cfg.URL != "" && c.cfg.Token != "" }

func base(app string) string {
	return "/internal/v1/apps/" + url.PathEscape(app) + "/scripts"
}

/* ---------------- the editor's requests ---------------- */

// Target is where an editor request goes in luna-scripts' internal API, or
// "" when the editor may not make it. The editor reads the catalogue,
// checks graphs, reads and saves the one script it has open, activates and
// pauses it, starts test and queued runs, reads runs, versions and the
// triggers of the active version, gives a webhook a new address, and
// reads the names of the Vault's secrets scripts may use and of the
// project's forms.
// Creating and deleting scripts are the dashboard's own forms (they set
// the owner), so those are not here.
func Target(method, app, path string) string {
	seg := strings.Split(path, "/")
	for _, s := range seg {
		if s == "" || s == "." || s == ".." {
			return ""
		}
	}
	get, post := method == http.MethodGet, method == http.MethodPost
	switch {
	case len(seg) == 1 && seg[0] == "catalogue" && get:
		return "/internal/v1/catalogue"
	case len(seg) == 1 && seg[0] == "validate" && post:
		return "/internal/v1/validate"
	case len(seg) == 1 && seg[0] == "secrets" && get:
		// The names of the Vault's secrets scripts of the application may
		// use (no values), for the editor's list.
		return "/internal/v1/apps/" + url.PathEscape(app) + "/secrets"
	case len(seg) == 1 && seg[0] == "forms" && get:
		// The project's forms (ids and names), for the nodes that take one.
		return "/internal/v1/apps/" + url.PathEscape(app) + "/forms"
	case seg[0] == "catalogue" || seg[0] == "validate" || seg[0] == "secrets" || seg[0] == "forms":
		return ""
	}
	ok := false
	switch len(seg) {
	case 1: // {script}
		ok = get || method == http.MethodPut
	case 2: // {script}/activate|pause|test|runs|versions
		switch seg[1] {
		case "activate", "pause", "test":
			ok = post
		case "runs":
			ok = get || post
		case "versions", "triggers":
			ok = get
		}
	case 3: // {script}/runs/{run}, {script}/versions/{n}
		ok = get && (seg[1] == "runs" || seg[1] == "versions")
	case 4: // {script}/runs/{run}/cancel, {script}/triggers/{trigger}/token
		ok = post && ((seg[1] == "runs" && seg[3] == "cancel") || (seg[1] == "triggers" && seg[3] == "token"))
	}
	if !ok {
		return ""
	}
	return base(app) + "/" + path
}

var (
	forwardIn  = []string{"Accept", "Content-Type", "If-Match"}
	forwardOut = []string{"Content-Type", "ETag", "Cache-Control"}
)

// Forward sends one editor request to target (from Target) and copies the
// answer back. A save never changes whose script it is: "owner" is taken
// out of the body. The developer's cookies and CSRF token stay here.
func (c *Client) Forward(w http.ResponseWriter, r *http.Request, target string) error {
	if !c.Configured() {
		return ErrNotConfigured
	}
	target = c.cfg.URL + target
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
		if err != nil {
			return err
		}
		if r.Method == http.MethodPut && len(bytes.TrimSpace(b)) > 0 {
			var m map[string]json.RawMessage
			if err := json.Unmarshal(b, &m); err != nil {
				return &Error{Status: http.StatusBadRequest, Message: "invalid JSON"}
			}
			delete(m, "owner")
			if b, err = json.Marshal(m); err != nil {
				return err
			}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err != nil {
		return err
	}
	for _, h := range forwardIn {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	for _, h := range forwardOut {
		if v := res.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(res.StatusCode)
	_, err = io.Copy(w, res.Body)
	return err
}

/* ---------------- the dashboard's own calls ---------------- */

// Scripts lists an application's scripts.
func (c *Client) Scripts(ctx context.Context, app string) ([]Script, error) {
	var out struct {
		Scripts []Script `json:"scripts"`
	}
	_, err := c.do(ctx, http.MethodGet, base(app), nil, 0, &out)
	return out.Scripts, err
}

// Script is one script (without its graph here).
func (c *Client) Script(ctx context.Context, app, id string) (Script, error) {
	var s Script
	_, err := c.do(ctx, http.MethodGet, base(app)+"/"+url.PathEscape(id), nil, 0, &s)
	return s, err
}

// Create adds an empty script owned by owner.
func (c *Client) Create(ctx context.Context, app, owner, name string) (Script, error) {
	var s Script
	_, err := c.do(ctx, http.MethodPost, base(app), map[string]any{"name": name, "owner": owner}, 0, &s)
	return s, err
}

// Update changes a script's settings; version is the one the form showed.
func (c *Client) Update(ctx context.Context, app, id string, in Settings, version int) (Script, error) {
	var s Script
	_, err := c.do(ctx, http.MethodPut, base(app)+"/"+url.PathEscape(id), in, version, &s)
	return s, err
}

// Delete removes a script with its versions and runs.
func (c *Client) Delete(ctx context.Context, app, id string) error {
	_, err := c.do(ctx, http.MethodDelete, base(app)+"/"+url.PathEscape(id), nil, 0, nil)
	return err
}

// DeleteApp removes every script of a deleted application.
func (c *Client) DeleteApp(ctx context.Context, app string) error {
	_, err := c.do(ctx, http.MethodDelete, "/internal/v1/apps/"+url.PathEscape(app), nil, 0, nil)
	return err
}

// Runs lists a script's runs, newest first; before is a run's seq (0: from
// the newest), status and kind filter when not empty.
func (c *Client) Runs(ctx context.Context, app, id, status, kind string, before int64, limit int) ([]Run, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if status != "" {
		q.Set("status", status)
	}
	if kind != "" {
		q.Set("kind", kind)
	}
	if before > 0 {
		q.Set("before", strconv.FormatInt(before, 10))
	}
	var out struct {
		Runs []Run `json:"runs"`
	}
	_, err := c.do(ctx, http.MethodGet, base(app)+"/"+url.PathEscape(id)+"/runs?"+q.Encode(), nil, 0, &out)
	return out.Runs, err
}

// CancelRun cancels a run that is queued or waits; an *Error with status
// 409 when it has started or ended.
func (c *Client) CancelRun(ctx context.Context, app, script, run string) error {
	_, err := c.do(ctx, http.MethodPost, base(app)+"/"+url.PathEscape(script)+"/runs/"+url.PathEscape(run)+"/cancel", nil, 0, nil)
	return err
}

func (c *Client) do(ctx context.Context, method, path string, in any, version int, out any) (int, error) {
	if !c.Configured() {
		return 0, ErrNotConfigured
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if version > 0 {
		req.Header.Set("If-Match", `"`+strconv.Itoa(version)+`"`)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return res.StatusCode, err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return res.StatusCode, ErrNotFound
	case res.StatusCode == http.StatusPreconditionFailed:
		return res.StatusCode, ErrVersion
	case res.StatusCode >= 300:
		var e struct {
			Error  string              `json:"error"`
			Code   string              `json:"code"`
			Errors map[string][]string `json:"errors"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = http.StatusText(res.StatusCode)
		}
		return res.StatusCode, &Error{Status: res.StatusCode, Code: e.Code, Message: e.Error, Fields: e.Errors}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return res.StatusCode, fmt.Errorf("luna-scripts: %w", err)
		}
	}
	return res.StatusCode, nil
}
