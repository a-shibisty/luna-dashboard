package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fullstack"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/jobsapi"
	"luna-dashboard/app/models"
	"luna-dashboard/app/scriptsapi"
)

// Jobs is the "My queue" page, the developer's queue in luna-jobs ("tasks" is
// kept for the projects' kanban, so people see this as a queue of runs): what waits (in the order it
// will run), what runs, and what has ended. A developer sees and touches
// only the jobs of their own group (scriptOwner).
type Jobs struct{ App *fullstack.App }

const jobsPerPage = 50

// JobRow is a job with what the page says of it.
type JobRow struct {
	jobsapi.Job
	Pos     int                 // place among the waiting jobs, from 1
	What    string              // "run", "schedule", "resume", "other"
	Script  string              // the script's name, when it is known
	Project *models.Application // the script's project, when it is the developer's
	Link    string              // the run, or the script
	Later   bool                // waits for its time, not for its turn
}

func (h Jobs) clients() (*jobsapi.Client, *scriptsapi.Client, error) {
	jc, err := fullstack.Make[*jobsapi.Client](h.App)
	if err != nil {
		return nil, nil, err
	}
	sc, err := fullstack.Make[*scriptsapi.Client](h.App)
	return jc, sc, err
}

func (h Jobs) unavailable(c *web.Ctx, err error) error {
	msg := "luna-jobs cannot be reached right now. Try again in a moment."
	if errors.Is(err, jobsapi.ErrNotConfigured) {
		msg = "luna-jobs is not connected to this dashboard (LUNA_JOBS_URL and LUNA_JOBS_TOKEN)."
	}
	h.App.Log.Error("jobs: luna-jobs", "error", err)
	return c.HTML(http.StatusBadGateway, "pages/lists/jobs", page(h.App, c, map[string]any{"Problem": msg, "State": ""}))
}

// Index is /scripts/queue.
func (h Jobs) Index(c *web.Ctx) error {
	uid, err := userID(c)
	if err != nil {
		return err
	}
	jc, sc, err := h.clients()
	if err != nil {
		return err
	}
	if !jc.Configured() {
		return h.unavailable(c, jobsapi.ErrNotConfigured)
	}
	ctx, group := c.Context(), scriptOwner(uid)
	state := c.Query("state")
	switch state {
	case "", jobsapi.Succeeded, jobsapi.Failed, jobsapi.Canceled:
	default:
		state = ""
	}
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	g, err := jc.Group(ctx, group)
	if err != nil && !errors.Is(err, jobsapi.ErrNotFound) {
		return h.unavailable(c, err)
	}
	var list []jobsapi.Job
	older := ""
	if state == "" {
		// The queue: what runs, then what waits, in the order it will run.
		running, err := jc.List(ctx, group, jobsapi.Running, 0, jobsPerPage)
		if err != nil {
			return h.unavailable(c, err)
		}
		pending, err := jc.List(ctx, group, jobsapi.Pending, 0, 200)
		if err != nil {
			return h.unavailable(c, err)
		}
		list = append(running, pending...)
	} else {
		if list, err = jc.List(ctx, group, state, before, jobsPerPage+1); err != nil {
			return h.unavailable(c, err)
		}
		if len(list) > jobsPerPage {
			list = list[:jobsPerPage]
			older = "/scripts/queue?" + url.Values{"state": {state}, "before": {strconv.FormatInt(list[len(list)-1].Seq, 10)}}.Encode()
		}
	}

	// The names: the developer's projects, and the scripts of those the jobs name.
	projects := map[string]*models.Application{}
	if svc, err := fullstack.Make[*apps.Service](h.App); err == nil {
		if mine, err := svc.AppsOf(ctx, uid); err == nil {
			for i := range mine {
				projects[mine[i].PublicID] = &mine[i]
			}
		}
	}
	names := map[string]map[string]string{} // app → script → name
	now := time.Now()
	rows := make([]JobRow, 0, len(list))
	pos := 0
	for _, j := range list {
		w := j.What()
		row := JobRow{Job: j, What: "other"}
		switch {
		case j.Kind != "script":
		case w.Resume > 0:
			row.What = "resume"
		case w.Run != "":
			row.What = "run"
		case w.Script != "":
			row.What = "schedule"
		}
		if j.State == jobsapi.Pending {
			if row.Later = j.RunAt.After(now); !row.Later {
				pos++
				row.Pos = pos
			}
		}
		if p := projects[w.App]; p != nil && w.Script != "" {
			row.Project = p
			if names[w.App] == nil {
				names[w.App] = map[string]string{}
				if sc.Configured() {
					if scripts, err := sc.Scripts(ctx, w.App); err == nil {
						for _, s := range scripts {
							names[w.App][s.ID] = s.Name
						}
					}
				}
			}
			row.Script = names[w.App][w.Script]
			row.Link = scriptURL(p, w.Script)
			if w.Run != "" {
				row.Link += "?run=" + url.QueryEscape(w.Run)
			}
		}
		row.Error = jobError(j.Error)
		rows = append(rows, row)
	}
	noStore(c)
	return c.HTML(http.StatusOK, "pages/lists/jobs", page(h.App, c, map[string]any{
		"Rows": rows, "State": state, "Group": g, "Older": older, "Newest": before == 0, "Did": c.Query("did"),
	}))
}

// jobError is a job's failure for people: luna-jobs keeps what the target
// answered ("the target answered 422: {json}"); the script's own message
// is inside.
func jobError(msg string) string {
	if i := strings.Index(msg, "{"); i >= 0 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(msg[i:]), &e) == nil && e.Error != "" {
			return e.Error
		}
	}
	return msg
}

// mine loads a job of the signed-in developer; someone else's is a 404.
func (h Jobs) mine(c *web.Ctx) (*jobsapi.Client, *scriptsapi.Client, jobsapi.Job, int64, error) {
	uid, err := userID(c)
	if err != nil {
		return nil, nil, jobsapi.Job{}, 0, err
	}
	jc, sc, err := h.clients()
	if err != nil {
		return nil, nil, jobsapi.Job{}, 0, err
	}
	j, err := jc.Job(c.Context(), c.Param("job"))
	if errors.Is(err, jobsapi.ErrNotFound) || errors.Is(err, jobsapi.ErrNotConfigured) || (err == nil && j.Group != scriptOwner(uid)) {
		return nil, nil, jobsapi.Job{}, 0, web.ErrNotFound
	}
	return jc, sc, j, uid, err
}

func jobsBack(c *web.Ctx, did string) error {
	q := url.Values{"did": {did}}
	if s := c.R.FormValue("state"); s == jobsapi.Failed || s == jobsapi.Canceled || s == jobsapi.Succeeded {
		q.Set("state", s)
	}
	return c.Redirect(http.StatusSeeOther, "/scripts/queue?"+q.Encode())
}

// Cancel takes a waiting job out. A script's run is canceled in
// luna-scripts, which takes its job out itself and marks the run; a job
// that has no run yet (a schedule's) is canceled in luna-jobs.
func (h Jobs) Cancel(c *web.Ctx) error {
	jc, sc, j, uid, err := h.mine(c)
	if err != nil {
		return err
	}
	ctx, w := c.Context(), j.What()
	if w.Run != "" && w.Script != "" && w.App != "" && sc.Configured() {
		svc, err := fullstack.Make[*apps.Service](h.App)
		if err != nil {
			return err
		}
		if _, err := svc.AppOf(ctx, uid, w.App); err == nil {
			err := sc.CancelRun(ctx, w.App, w.Script, w.Run)
			var se *scriptsapi.Error
			switch {
			case err == nil:
				return jobsBack(c, "canceled")
			case errors.As(err, &se) && se.Status == http.StatusConflict:
				return jobsBack(c, "late")
			case !errors.Is(err, scriptsapi.ErrNotFound):
				return err
			}
			// The run is gone; its job goes the plain way.
		}
	}
	switch err := jc.Cancel(ctx, j.ID); {
	case errors.Is(err, jobsapi.ErrState):
		return jobsBack(c, "late")
	case err != nil:
		return err
	}
	return jobsBack(c, "canceled")
}

// Retry puts a failed job back in the queue: luna-scripts runs its run
// again (from where it waited, if it had).
func (h Jobs) Retry(c *web.Ctx) error {
	jc, _, j, _, err := h.mine(c)
	if err != nil {
		return err
	}
	if j.State != jobsapi.Failed {
		return jobsBack(c, "late")
	}
	switch err := jc.Retry(c.Context(), j.ID); {
	case errors.Is(err, jobsapi.ErrState):
		return jobsBack(c, "late")
	case err != nil:
		return err
	}
	return jobsBack(c, "retried")
}
