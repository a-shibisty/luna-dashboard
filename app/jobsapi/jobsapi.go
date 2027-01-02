// Package jobsapi is the dashboard's client of luna-jobs' internal API
// (/internal/v1): the Jobs page shows a developer their own queue. luna-jobs
// knows groups, not developers, so callers ask only for the signed-in
// developer's group and check a job's group before acting on it.
package jobsapi

import (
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

// Config is how the dashboard reaches luna-jobs.
type Config struct {
	// URL is luna-jobs' internal address, e.g. http://luna-jobs:8080. Empty:
	// the page says that luna-jobs is not connected.
	URL string `env:"LUNA_JOBS_URL"`
	// Token is one of luna-jobs' JOBS_TOKENS (JOBS_DASHBOARD_TOKEN).
	Token   string        `env:"LUNA_JOBS_TOKEN"`
	Timeout time.Duration `env:"LUNA_JOBS_TIMEOUT" default:"10s"`
}

// Errors.
var (
	// ErrNotConfigured: LUNA_JOBS_URL or LUNA_JOBS_TOKEN is not set.
	ErrNotConfigured = errors.New("luna-jobs is not connected (LUNA_JOBS_URL, LUNA_JOBS_TOKEN)")
	ErrNotFound      = errors.New("not found")
	// ErrState: the job's state does not allow that (it runs, or has ended).
	ErrState = errors.New("the job's state does not allow that")
)

// States of a job.
const (
	Pending   = "pending"
	Running   = "running"
	Succeeded = "succeeded"
	Failed    = "failed"
	Canceled  = "canceled"
)

// Job is a job of luna-jobs.
type Job struct {
	ID          string          `json:"id"`
	Seq         int64           `json:"seq"`
	Kind        string          `json:"kind"`
	Group       string          `json:"group"`
	Mode        string          `json:"mode"`
	State       string          `json:"state"`
	Payload     json.RawMessage `json:"payload"`
	Error       string          `json:"error"`
	RunAt       time.Time       `json:"run_at"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	Key         string          `json:"idempotency_key"`
	ScheduleID  string          `json:"schedule_id"`
	CreatedAt   time.Time       `json:"created_at"`
	StartedAt   *time.Time      `json:"started_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
}

// What is what a job of luna-scripts says it is for.
type What struct {
	Run     string `json:"run"`
	Script  string `json:"script"`
	App     string `json:"app"`
	Trigger string `json:"trigger"`
	Resume  int    `json:"resume"`
}

// What reads the job's payload (zero when it is not a script's).
func (j Job) What() What {
	var w What
	_ = json.Unmarshal(j.Payload, &w)
	return w
}

// Group is a group's limit and counts.
type Group struct {
	Group   string `json:"group"`
	Limit   int    `json:"limit"`
	Pending int    `json:"pending"`
	Running int    `json:"running"`
}

// Client calls luna-jobs.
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
		return fmt.Errorf("jobsapi: %w", err)
	}
	fullstack.Set(app, New(cfg))
	return nil
}

// Configured reports whether luna-jobs can be called.
func (c *Client) Configured() bool { return c.cfg.URL != "" && c.cfg.Token != "" }

// Group returns a group's limit and counts.
func (c *Client) Group(ctx context.Context, group string) (Group, error) {
	var g Group
	return g, c.do(ctx, http.MethodGet, "/groups/"+url.PathEscape(group), &g)
}

// List returns a group's jobs in a state: the pending ones in the order
// they will run, the others newest first, older than seq before.
func (c *Client) List(ctx context.Context, group, state string, before int64, limit int) ([]Job, error) {
	q := url.Values{"group": {group}, "limit": {strconv.Itoa(limit)}}
	if state != "" {
		q.Set("state", state)
	}
	if before > 0 {
		q.Set("before", strconv.FormatInt(before, 10))
	}
	var out struct {
		Jobs []Job `json:"jobs"`
	}
	return out.Jobs, c.do(ctx, http.MethodGet, "/jobs?"+q.Encode(), &out)
}

// Job returns one job.
func (c *Client) Job(ctx context.Context, id string) (Job, error) {
	var j Job
	return j, c.do(ctx, http.MethodGet, "/jobs/"+url.PathEscape(id), &j)
}

// Cancel takes a waiting job out of the queue.
func (c *Client) Cancel(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/jobs/"+url.PathEscape(id)+"/cancel", nil)
}

// Retry puts a failed job back in the queue.
func (c *Client) Retry(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/jobs/"+url.PathEscape(id)+"/retry", nil)
}

func (c *Client) do(ctx context.Context, method, path string, out any) error {
	if !c.Configured() {
		return ErrNotConfigured
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+"/internal/v1"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode == http.StatusConflict:
		return ErrState
	case res.StatusCode >= 300:
		return fmt.Errorf("luna-jobs: %d %s", res.StatusCode, strings.TrimSpace(string(data[:min(len(data), 200)])))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("luna-jobs: %w", err)
		}
	}
	return nil
}
