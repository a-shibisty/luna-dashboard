package controllers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fullstack"
	auth "fullstack-passport"
	validation "fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/models"
	"luna-dashboard/app/scriptsapi"
)

// Scripts is the Scripting section (luna-scripts): the scripts of the
// developer's projects, the script editor and the runs. A script is a flow
// drawn with blueprintsjs: a trigger, then what happens to the data.
type Scripts struct{ App *fullstack.App }

func (h Scripts) client() (*scriptsapi.Client, error) {
	return fullstack.Make[*scriptsapi.Client](h.App)
}

// current is the developer's application of {app} (404 for anyone else's)
// and the luna-scripts client.
func (h Scripts) current(c *web.Ctx) (*scriptsapi.Client, *models.Application, error) {
	_, a, err := Apps(h).current(c)
	if err != nil {
		return nil, nil, err
	}
	// Scripting narrowed to some scripts: every address here names its
	// script ({script}, or the first part of the editor's forwarded path);
	// the catalogue of nodes, the check of a graph and the names of the
	// Vault's secrets are no script's.
	acc, err := accessIn(h.App, c, a)
	if err != nil {
		return nil, nil, err
	}
	if acc.Narrowed(apps.SecScripts) {
		id := c.Param("script")
		proxy := strings.Contains(c.R.Pattern, "/scripts-api/")
		if proxy {
			seg := strings.Split(c.Param("path"), "/")
			id = seg[0]
			if id == "catalogue" || id == "validate" || id == "secrets" || id == "forms" {
				cl, err := h.client()
				return cl, a, err
			}
		}
		if id == "" || !acc.Sees(apps.SecScripts, id) {
			if proxy {
				c.W.Header().Set("X-Luna-Denied", "scope")
			}
			return nil, nil, web.ErrNotFound
		}
	}
	cl, err := h.client()
	return cl, a, err
}

func scriptURL(a *models.Application, id string) string {
	return "/apps/" + a.PublicID + "/scripts/" + url.PathEscape(id)
}

// scriptOwner is whose scripts a developer's are: the name their runs are
// queued under in luna-jobs (a stack job overtakes only this developer's
// jobs) and counted under in luna-sandbox.
func scriptOwner(uid int64) string { return "dev:" + strconv.FormatInt(uid, 10) }

// unavailable is the page shown when luna-scripts cannot be asked.
func (h Scripts) unavailable(c *web.Ctx, a *models.Application, err error) error {
	msg := "luna-scripts cannot be reached right now. Try again in a moment."
	if errors.Is(err, scriptsapi.ErrNotConfigured) {
		msg = "luna-scripts is not connected to this dashboard (LUNA_SCRIPTS_URL and LUNA_SCRIPTS_TOKEN)."
	}
	h.App.Log.Error("scripts: luna-scripts", "error", err)
	return c.HTML(http.StatusBadGateway, "pages/apps/scripts/unavailable", page(h.App, c, map[string]any{"Application": a, "Message": msg}))
}

// DeleteAppScripts removes the scripts of an application that was deleted.
func DeleteAppScripts(app *fullstack.App, c *web.Ctx, appID string) {
	cl, err := fullstack.Make[*scriptsapi.Client](app)
	if err != nil || !cl.Configured() {
		return
	}
	if err := cl.DeleteApp(c.Context(), appID); err != nil && !errors.Is(err, scriptsapi.ErrNotFound) {
		app.Log.Error("scripts: deleting the scripts of a deleted application", "app", appID, "error", err)
	}
}

/* ---------------- the section: scripts of every project ---------------- */

// ScriptRow is a script in the section's table.
type ScriptRow struct {
	scriptsapi.Script
	Project models.Application
}

// TriggerKinds are the kinds of the script's enabled triggers, once each:
// webhook, event, schedule, manual.
func (r ScriptRow) TriggerKinds() []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range r.Triggers {
		k := strings.TrimPrefix(t.Type, "trigger.")
		if !t.Disabled && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// TriggerTitle is a trigger kind for people.
func TriggerTitle(kind string) string {
	switch strings.TrimPrefix(kind, "trigger.") {
	case "webhook":
		return "Webhook"
	case "event":
		return "Luna event"
	case "schedule":
		return "Schedule"
	case "manual":
		return "Manually"
	case "script":
		return "Called by another script"
	case "error":
		return "A run failed"
	case "mail":
		return "A letter came"
	}
	return kind
}

// scopeTitles say what a scope of luna-scripts' Luna nodes means.
var scopeTitles = map[string]string{
	"auth:users.read":  "Users: reads them",
	"auth:users.write": "Users: creates, changes and deletes them",
	"auth:data.read":   "What is kept for users: reads it",
	"auth:data.write":  "What is kept for users: changes it",
	"forms:read":       "Forms and what was sent through them: reads them",
	"forms:write":      "What was sent through forms: deletes it",
	"pages:read":       "Content entries and published pages: reads them",
	"pages:write":      "Content entries: creates, changes, publishes and deletes them",
	"files:read":       "Files: finds them and gives links to them",
}

// RunStatusTitle is a run's status for people.
func RunStatusTitle(status string) string {
	switch status {
	case "queued":
		return "Queued"
	case "running":
		return "Running"
	case "waiting":
		return "Waiting"
	case "succeeded":
		return "Succeeded"
	case "failed":
		return "Failed"
	case "canceled":
		return "Canceled"
	case "timed_out":
		return "Timed out"
	}
	return status
}

// RunStatusClass is the chip's class of a run's status.
func RunStatusClass(status string) string {
	switch status {
	case "succeeded":
		return "ok"
	case "failed", "timed_out":
		return "bad"
	case "queued", "running", "waiting":
		return "warn"
	}
	return ""
}

// Index is /scripts.
func (h Scripts) Index(c *web.Ctx) error { return h.index(c, http.StatusOK, nil, map[string]string{}) }

func (h Scripts) index(c *web.Ctx, status int, errs validation.Errors, form map[string]string) error {
	ls, err := Lists{App: h.App}.open(c, "name", false)
	if err != nil {
		return err
	}
	ls.searchIn("name", "Name", "description", "Description", "project", "Project")
	cl, err := h.client()
	if err != nil {
		return err
	}
	state := c.Query("status")
	var rows []ScriptRow
	ls.each(func(ctx context.Context, a models.Application) error {
		if !cl.Configured() {
			return scriptsapi.ErrNotConfigured
		}
		list, err := cl.Scripts(ctx, a.PublicID)
		if err != nil {
			return err
		}
		// Scripting narrowed to some scripts: only they are listed.
		acc, err := accessIn(h.App, c, &a)
		if err != nil {
			return err
		}
		ls.mu.Lock()
		defer ls.mu.Unlock()
		for _, s := range list {
			if !acc.Sees(apps.SecScripts, s.ID) {
				continue
			}
			if (state != "" && s.Status != state) || !ls.has("name", s.Name, "description", s.Description, "project", a.Name) {
				continue
			}
			rows = append(rows, ScriptRow{s, a})
		}
		return nil
	})
	last := func(r ScriptRow) time.Time {
		if r.LastRun == nil {
			return time.Time{}
		}
		return r.LastRun.CreatedAt
	}
	sortBy(ls, rows, map[string]func(a, b ScriptRow) int{
		"name":    func(a, b ScriptRow) int { return byString(a.Name, b.Name) },
		"status":  func(a, b ScriptRow) int { return cmp.Compare(a.Status, b.Status) },
		"last":    func(a, b ScriptRow) int { return byTime(last(a), last(b)) },
		"project": func(a, b ScriptRow) int { return byString(a.Project.Name, b.Project.Name) },
		"updated": func(a, b ScriptRow) int { return byTime(a.UpdatedAt, b.UpdatedAt) },
	}, "name")
	shown, pager := paged(ls, rows)
	ls.bulk("scripts")
	cols := ls.cols([3]string{"name", "Name", "name"}, [3]string{"", "Starts by", ""}, [3]string{"status", "Status", ""},
		[3]string{"last", "Last run", ""}, [3]string{"project", "Project", ""}, [3]string{"updated", "Updated", ""}, [3]string{"", "", "actions"})
	return c.HTML(status, "pages/lists/scripts", page(h.App, c, ls.data(map[string]any{
		"Rows": shown, "Cols": cols, "Pager": pager, "Errors": errs, "Form": form, "OpenNew": errs != nil,
		"StatusOptions": ls.options(state, "", "Any status", "active", "Active", "paused", "Paused", "draft", "Draft"),
	})))
}

// scriptErrors turns luna-scripts' refusal of a form into its errors.
func scriptErrors(err error) (validation.Errors, bool) {
	var se *scriptsapi.Error
	switch {
	case errors.Is(err, scriptsapi.ErrVersion):
		return validation.Errors{"name": {"The script was changed in another window. Reload the page and repeat your change."}}, true
	case !errors.As(err, &se):
		return nil, false
	case len(se.Fields) > 0:
		out := validation.Errors{}
		for k, v := range se.Fields {
			switch k {
			case "timeout_ms":
				k = "timeout"
			case "max_attempts":
				k = "attempts"
			}
			out[k] = v
		}
		return out, true
	case se.Code == "limit":
		return validation.Errors{"name": {"The project has as many scripts as it may have."}}, true
	}
	return nil, false
}

// Create adds an empty script to a project and opens its editor.
func (h Scripts) Create(c *web.Ctx) error {
	cl, err := h.client()
	if err != nil {
		return err
	}
	form := map[string]string{"project": c.R.PostFormValue("project"), "name": strings.TrimSpace(c.R.PostFormValue("name"))}
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	a, acc, err := svc.AppFor(c.Context(), uid, form["project"], apps.SecScripts, apps.Edit)
	// Someone with some scripts only makes no new one: it would be outside
	// what they were given.
	if err == nil && acc.Narrowed(apps.SecScripts) {
		err = apps.ErrNotFound
	}
	if errors.Is(err, apps.ErrNotFound) {
		return h.index(c, http.StatusUnprocessableEntity, validation.Errors{"project": {"Choose a project."}}, form)
	}
	if err != nil {
		return err
	}
	if form["name"] == "" {
		return h.index(c, http.StatusUnprocessableEntity, validation.Errors{"name": {"The name is required."}}, form)
	}
	s, err := cl.Create(c.Context(), a.PublicID, scriptOwner(uid), form["name"])
	if errs, ok := scriptErrors(err); ok {
		return h.index(c, http.StatusUnprocessableEntity, errs, form)
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, scriptURL(a, s.ID))
}

/* ---------------- the editor ---------------- */

// scriptWords are the words of the editor's script (luna-scripting.js and
// the page's own), in the dashboard's language. Keys with a prefix are not
// texts: "run:<status>", "step:<status>".
func scriptWords(l *locale.Lang) map[string]string {
	out := map[string]string{}
	for _, s := range []string{
		"Not chosen", "Not available to scripts (%s)", "Not in the project (%s)", "Loading…", "Saving…", "Saved", "Running…", "Queued", "Paused", "Active: version %s", "Items in", "Items out", "Log",
		"Items out: %s (the first %s are kept)", "Problems of the draft",
		"The script was changed in another window. Reload the page to see it; your changes here are not saved.",
		"Draft", "Active", "Paused", "unsaved changes", "not published", "The data is not JSON.",
		"Run of version %s", "Test run of the draft", "The draft may have changed since this run.",
		"Nothing starts this script by itself yet. Add a trigger — a webhook, a Luna event or a schedule — and activate the script.",
		"Address", "Copy", "Copied", "New address", "Give this webhook a new address? The old one stops working at once.",
		"Method", "any", "answers at once", "answers from the script", "calls must be signed", "Time zone", "only for %s", "every form",
		"off while the script is paused", "A form was submitted", "A user signed up", "A user logged in", "A file was added", "A page was published", "A run failed", "A letter came", "only letters to +%s", "every letter",
		"Version %s", "runs now", "Make it run", "Take as the draft",
		"Nothing is published yet: activate the script and its first version appears here.",
		"The triggers will start version %s from now on. The draft stays as it is.",
		"Replace the draft with version %s? What is in the draft now is lost unless it was published.",
	} {
		out[s] = l.T(s)
	}
	for k, v := range scopeTitles {
		out["scope:"+k] = l.T(v)
	}
	for _, s := range []string{"queued", "running", "waiting", "succeeded", "failed", "canceled", "timed_out"} {
		out["run:"+s] = l.T(RunStatusTitle(s))
	}
	for k, v := range map[string]string{"succeeded": "Done", "failed": "Failed", "skipped": "Skipped: no items came", "disabled": "Disabled", "continued": "Failed, the run went on", "none": "Did not run", "waiting": "Waits: the run goes on later"} {
		out["step:"+k] = l.T(v)
	}
	for k, v := range map[string]string{
		"no-trigger": "The script has no trigger: nothing starts it.", "cycle": "The step is on a loop: data must flow one way.",
		"unknown-node": "The interpreter does not know this step.", "unknown-pin": "A wire goes to a pin the step does not have.",
		"dangling-link": "A wire leads to a step that is not there.", "bad-expression": "An expression cannot be read.",
		"required-setting": "A required setting is empty.", "too-many-nodes": "The script has too many steps.",
		"luna-not-connected": "The service this step works with is not connected to scripts on this Luna: the step will fail.",
	} {
		out["diag:"+k] = l.T(v)
	}
	for _, k := range []string{"webhook", "event", "schedule", "manual", "script", "error"} {
		out["trigger:trigger."+k] = l.T(TriggerTitle(k))
	}
	return out
}

// Editor is the script editor: a whole-window page outside the dashboard's
// layout. With ?run= it shows that run instead, read-only.
func (h Scripts) Editor(c *web.Ctx) error {
	return h.editor(c, http.StatusOK, nil, nil)
}

func (h Scripts) editor(c *web.Ctx, status int, errs validation.Errors, form map[string]string) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if !cl.Configured() {
		return h.unavailable(c, a, scriptsapi.ErrNotConfigured)
	}
	s, err := cl.Script(c.Context(), a.PublicID, c.Param("script"))
	if errors.Is(err, scriptsapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	files, err := ScriptingBundle()
	if err != nil {
		return err
	}
	l := locale.Detect(c.R)
	run := c.Query("run")
	theme := locale.Theme(c.R)
	if theme == "system" {
		theme = "auto"
	}
	home := scriptURL(a, s.ID)
	cfg, err := json.Marshal(map[string]any{
		"api":    "/apps/" + a.PublicID + "/scripts-api",
		"script": s.ID,
		"run":    run,
		"lang":   l.Code(),
		"theme":  theme,
		"csrf":   auth.CSRFToken(c),
		"words":  scriptWords(l),
		"home":   home,
		"back":   "/scripts?project=" + a.PublicID,
	})
	if err != nil {
		return err
	}
	if form == nil {
		form = map[string]string{"name": s.Name, "description": s.Description, "timeout": strconv.Itoa(s.TimeoutMS / 1000), "attempts": strconv.Itoa(s.MaxAttempts)}
	}
	c.W.Header().Set("Cache-Control", "no-store")
	return c.HTML(status, "pages/apps/scripts/editor", page(h.App, c, map[string]any{
		"Application": a, "Script": s, "Run": run, "Home": home,
		"Bundle": files["luna-scripting.js"].URL(),
		// JSON in a <script type="application/json">: html/template keeps it
		// JSON-escaped (no "</script>" can close the element).
		"Config": template.JS(cfg),
		"Errors": errs, "Form": form, "OpenSettings": errs != nil,
	}))
}

// Update saves the script's settings (the dialog of the editor's page):
// name, description, time limit, attempts. The graph is the editor's.
func (h Scripts) Update(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	form := map[string]string{
		"name": strings.TrimSpace(c.R.PostFormValue("name")), "description": strings.TrimSpace(c.R.PostFormValue("description")),
		"timeout": strings.TrimSpace(c.R.PostFormValue("timeout")), "attempts": strings.TrimSpace(c.R.PostFormValue("attempts")),
	}
	errs := validation.Errors{}
	timeout, err := strconv.Atoi(form["timeout"])
	if err != nil || timeout < 1 || timeout > 24*3600 {
		errs["timeout"] = []string{"The time limit is a number of seconds."}
	}
	attempts, err := strconv.Atoi(form["attempts"])
	if err != nil {
		errs["attempts"] = []string{"The attempts must be 1 to 10."}
	}
	version, _ := strconv.Atoi(c.R.PostFormValue("version"))
	if len(errs) > 0 {
		return h.editor(c, http.StatusUnprocessableEntity, errs, form)
	}
	_, err = cl.Update(c.Context(), a.PublicID, c.Param("script"), scriptsapi.Settings{Name: form["name"], Description: form["description"], TimeoutMS: timeout * 1000, MaxAttempts: attempts}, version)
	if errs, ok := scriptErrors(err); ok {
		return h.editor(c, http.StatusUnprocessableEntity, errs, form)
	}
	if errors.Is(err, scriptsapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, scriptURL(a, c.Param("script")))
}

// Delete removes the script with its versions and runs.
func (h Scripts) Delete(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	err = cl.Delete(c.Context(), a.PublicID, c.Param("script"))
	if errors.Is(err, scriptsapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, "/scripts?project="+a.PublicID)
}

/* ---------------- the runs ---------------- */

const runsPerPage = 50

// Runs is the list of a script's runs, newest first.
func (h Scripts) Runs(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	if !cl.Configured() {
		return h.unavailable(c, a, scriptsapi.ErrNotConfigured)
	}
	ctx := c.Context()
	s, err := cl.Script(ctx, a.PublicID, c.Param("script"))
	if errors.Is(err, scriptsapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	state, kind := c.Query("status"), c.Query("kind")
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	runs, err := cl.Runs(ctx, a.PublicID, s.ID, state, kind, before, runsPerPage+1)
	if err != nil {
		return h.unavailable(c, a, err)
	}
	home := scriptURL(a, s.ID)
	older := ""
	if len(runs) > runsPerPage {
		runs = runs[:runsPerPage]
		q := url.Values{"before": {strconv.FormatInt(runs[len(runs)-1].Seq, 10)}}
		if state != "" {
			q.Set("status", state)
		}
		if kind != "" {
			q.Set("kind", kind)
		}
		older = home + "/runs?" + q.Encode()
	}
	l := locale.Detect(c.R)
	opt := func(cur string, pairs ...string) []Option {
		var out []Option
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, Option{Value: pairs[i], Title: l.T(pairs[i+1]), Selected: pairs[i] == cur})
		}
		return out
	}
	noStore(c)
	return c.HTML(http.StatusOK, "pages/apps/scripts/runs", page(h.App, c, map[string]any{
		"Application": a, "Script": s, "Runs": runs, "Home": home, "Older": older, "Newest": before == 0,
		"API": "/apps/" + a.PublicID + "/scripts-api/" + s.ID, "CSRF": auth.CSRFToken(c),
		"Filtering":     state != "" || kind != "",
		"StatusOptions": opt(state, "", "Any status", "succeeded", "Succeeded", "failed", "Failed", "timed_out", "Timed out", "queued", "Queued", "running", "Running", "waiting", "Waiting", "canceled", "Canceled"),
		"KindOptions":   opt(kind, "", "Runs and tests", "job", "Runs", "test", "Test runs", "sub", "Called by scripts"),
	}))
}

/* ---------------- the editor's API ---------------- */

// API forwards one request of the script editor to luna-scripts' internal
// API for the application. The developer's session and CSRF token are
// checked here; luna-scripts gets the service token.
func (h Scripts) API(c *web.Ctx) error {
	cl, a, err := h.current(c)
	if err != nil {
		return err
	}
	target := scriptsapi.Target(c.R.Method, a.PublicID, c.Param("path"))
	if target == "" {
		return web.ErrNotFound
	}
	if err := cl.Forward(c.W, c.R, target); err != nil {
		var tooBig *http.MaxBytesError
		var bad *scriptsapi.Error
		switch {
		case errors.As(err, &tooBig):
			return web.Error(http.StatusRequestEntityTooLarge, "The request body is too large.")
		case errors.As(err, &bad):
			return web.Error(bad.Status, bad.Message)
		case c.Written():
			h.App.Log.Error("scripts: forwarding", "error", err)
			return nil
		case errors.Is(err, scriptsapi.ErrNotConfigured):
			return web.Error(http.StatusBadGateway, "luna-scripts is not connected to this dashboard.")
		default:
			h.App.Log.Error("scripts: forwarding", "error", err)
			return web.Error(http.StatusBadGateway, "luna-scripts cannot be reached right now.")
		}
	}
	return nil
}
