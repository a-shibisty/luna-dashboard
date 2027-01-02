// Package recaptcha checks Google reCAPTCHA on the dashboard's public forms
// (log in, register, forgot password): a person, not a program that tries
// passwords or fills developers' mailboxes. Off until both keys are set.
//
// Two kinds of keys exist and a pair works with one kind only:
//   - v3 (the default): nothing to click; Google gives every submission a
//     score from 0 (a program) to 1 (a person), and a score under
//     RECAPTCHA_MIN_SCORE is refused;
//   - v2: the "I'm not a robot" checkbox.
package recaptcha

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"fullstack"
	"fullstack/env"
)

// Config is the site's reCAPTCHA keys (google.com/recaptcha/admin).
type Config struct {
	SiteKey   string `env:"RECAPTCHA_SITE_KEY"`
	SecretKey string `env:"RECAPTCHA_SECRET_KEY"`
	// Version is the kind of the keys: "v3" or "v2".
	Version string `env:"RECAPTCHA_VERSION" default:"v3"`
	// MinScore is the lowest score of v3 that is let in.
	MinScore float64 `env:"RECAPTCHA_MIN_SCORE" default:"0.5"`
	// VerifyURL is Google's check (another address only in tests).
	VerifyURL string        `env:"RECAPTCHA_VERIFY_URL" default:"https://www.google.com/recaptcha/api/siteverify"`
	Timeout   time.Duration `env:"RECAPTCHA_TIMEOUT" default:"5s"`
}

// Errors.
var (
	// ErrFailed: the check says this is not a person (or there was none).
	ErrFailed = errors.New("recaptcha: the check failed")
	// ErrUnavailable: Google could not be asked.
	ErrUnavailable = errors.New("recaptcha: the check could not be done")
)

// Verifier checks the answers of the forms.
type Verifier struct {
	cfg  Config
	http *http.Client
}

// New makes a verifier.
func New(cfg Config) *Verifier {
	if cfg.Version = strings.ToLower(strings.TrimSpace(cfg.Version)); cfg.Version != "v2" {
		cfg.Version = "v3"
	}
	return &Verifier{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Provider puts a *Verifier into the container.
type Provider struct{}

// Register implements fullstack.Provider.
func (Provider) Register(app *fullstack.App) error {
	var cfg Config
	if err := env.Decode(&cfg); err != nil {
		return fmt.Errorf("recaptcha: %w", err)
	}
	if (cfg.SiteKey == "") != (cfg.SecretKey == "") {
		return errors.New("recaptcha: set both RECAPTCHA_SITE_KEY and RECAPTCHA_SECRET_KEY, or neither")
	}
	fullstack.Set(app, New(cfg))
	return nil
}

// Enabled reports whether the forms are checked.
func (v *Verifier) Enabled() bool { return v.cfg.SiteKey != "" && v.cfg.SecretKey != "" }

// SiteKey is the public key the pages show the check with.
func (v *Verifier) SiteKey() string { return v.cfg.SiteKey }

// Version is "v3" or "v2".
func (v *Verifier) Version() string { return v.cfg.Version }

// Verify checks a form's answer (its g-recaptcha-response field). action is
// the form's name, which a v3 answer must carry: an answer made for one
// form is not taken for another.
func (v *Verifier) Verify(ctx context.Context, answer, action, ip string) error {
	if !v.Enabled() {
		return nil
	}
	if answer = strings.TrimSpace(answer); answer == "" || len(answer) > 4096 {
		return ErrFailed
	}
	form := url.Values{"secret": {v.cfg.SecretKey}, "response": {answer}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.cfg.VerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := v.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer res.Body.Close()
	var out struct {
		Success bool     `json:"success"`
		Score   float64  `json:"score"`
		Action  string   `json:"action"`
		Codes   []string `json:"error-codes"`
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK || json.Unmarshal(data, &out) != nil {
		return fmt.Errorf("%w: status %d", ErrUnavailable, res.StatusCode)
	}
	if !out.Success {
		// A wrong secret is the site's mistake, not the visitor's.
		for _, c := range out.Codes {
			if c == "invalid-input-secret" || c == "missing-input-secret" {
				return fmt.Errorf("%w: %s", ErrUnavailable, c)
			}
		}
		return ErrFailed
	}
	if v.cfg.Version == "v3" && (out.Action != action || out.Score < v.cfg.MinScore) {
		return ErrFailed
	}
	return nil
}
