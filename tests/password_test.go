package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	database "fullstack-orm"
	apptest "fullstack-testing"

	"luna-dashboard/app/models"
)

var resetLink = regexp.MustCompile(`/password/reset/[A-Za-z0-9_-]+`)

// A developer who forgot the password gets a link by email, sets a new
// password with it once, and is signed out everywhere else.
func TestPasswordReset(t *testing.T) {
	mail := newFakeMailAPI(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com") // stays signed in on "another device"
	c := apptest.New(t, app)
	c.Get("/login").AssertOK().AssertSee(`href="/password/forgot"`, "Forgot your password?")
	c.Get("/password/forgot").AssertOK().AssertSee("Send the link")

	same := "If there is an account with this email"
	// Nobody's email: the same answer, nothing sent.
	c.Post("/password/forgot", url.Values{"email": {"nobody@example.com"}}).AssertOK().AssertSee(same)
	c.Post("/password/forgot", url.Values{"email": {"not an email"}}).AssertStatus(422)
	if len(mail.system) != 0 {
		t.Fatalf("letters for nobody: %v", mail.system)
	}
	// The account's email, in any case: a letter from Luna with the link.
	c.Post("/password/forgot", url.Values{"email": {"Ann@Example.com"}}).AssertOK().AssertSee(same)
	if len(mail.system) != 1 {
		t.Fatalf("letters: %d", len(mail.system))
	}
	l := mail.system[0]
	link := resetLink.FindString(l["text"].(string))
	if l["to"].([]any)[0] != "ann@example.com" || l["from_name"] != "Luna" || l["subject"] != "A new password for Luna" || link == "" ||
		!strings.Contains(l["text"].(string), app.Config.URL+link) {
		t.Fatalf("the letter: %v", l)
	}
	// Only the hash of the link is kept.
	repo, err := database.Repo[models.PasswordReset](app)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.Query().Get(context.Background())
	if err != nil || len(rows) != 1 || strings.Contains(link, rows[0].Hash) || len(rows[0].Hash) != 64 || rows[0].UsedAt != nil {
		t.Fatalf("kept: %+v %v", rows, err)
	}

	// The link opens the form; the page is not cached and tells no other site its address.
	page := c.Get(link).AssertOK().AssertSee("A new password", `action="`+link+`"`, "Set the password")
	if page.Header().Get("Referrer-Policy") != "no-referrer" || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("the form's headers: %v", page.Header())
	}
	c.Get("/password/reset/"+strings.Repeat("x", 43)).AssertStatus(410).AssertSee("This link no longer works", `href="/password/forgot"`)
	c.Post(link, url.Values{"password": {"short"}, "password_confirmation": {"short"}}).AssertStatus(422)
	c.Post(link, url.Values{"password": {"a-new-password"}, "password_confirmation": {"another"}}).AssertStatus(422)
	ann.Get("/apps").AssertOK() // still signed in: nothing changed yet

	c.Post(link, url.Values{"password": {"a-new-password"}, "password_confirmation": {"a-new-password"}}).AssertRedirect("/login?reset=1")
	c.Get("/login?reset=1").AssertOK().AssertSee("The new password is set.")
	// The link worked once.
	c.Get(link).AssertStatus(410)
	c.Post(link, url.Values{"password": {"third-password"}, "password_confirmation": {"third-password"}}).AssertStatus(410)
	// The other device is signed out; the old password is gone, the new one works.
	ann.Get("/apps").AssertRedirect()
	c.Post("/login", url.Values{"email": {"ann@example.com"}, "password": {"secret-password"}}).AssertStatus(422)
	c.Post("/login", url.Values{"email": {"ann@example.com"}, "password": {"a-new-password"}}).AssertRedirect("/dashboard")
	c.Post("/logout", nil)

	// An account gets three links an hour; a fourth asking sends nothing and says the same.
	g := apptest.New(t, app)
	g.Get("/password/forgot")
	for i := 0; i < 4; i++ {
		g.Post("/password/forgot", url.Values{"email": {"ann@example.com"}}).AssertOK().AssertSee(same)
	}
	if len(mail.system) != 3 { // one earlier, two now
		t.Fatalf("letters after asking often: %d", len(mail.system))
	}
	// A new password ends the other links of the account; an old link stops working by itself.
	second, third := resetLink.FindString(mail.system[1]["text"].(string)), resetLink.FindString(mail.system[2]["text"].(string))
	g.Post(second, url.Values{"password": {"fourth-password"}, "password_confirmation": {"fourth-password"}}).AssertRedirect("/login?reset=1")
	g.Get(third).AssertStatus(410)

	bob := developer(t, apptest.New(t, app), "bob@example.com")
	bob.Post("/logout", nil)
	g.Post("/password/forgot", url.Values{"email": {"bob@example.com"}}).AssertOK()
	old := resetLink.FindString(mail.system[len(mail.system)-1]["text"].(string))
	if _, err := repo.Where("hash", "!=", "").WhereNull("used_at").Update(context.Background(), map[string]any{"expires_at": time.Now().Add(-time.Minute).UTC()}); err != nil {
		t.Fatal(err)
	}
	g.Get(old).AssertStatus(410)
	g.Post(old, url.Values{"password": {"fifth-password"}, "password_confirmation": {"fifth-password"}}).AssertStatus(410)
	g.Post("/login", url.Values{"email": {"bob@example.com"}, "password": {"secret-password"}}).AssertRedirect("/dashboard")

	// In Russian.
	apptest.New(t, app).WithHeader("Accept-Language", "ru").Get("/password/forgot").AssertOK().AssertSee("Забыли пароль?", "Отправить ссылку")
}

// Without a mail server the form still answers (a local stack writes the link to its log).
func TestPasswordResetWithoutMail(t *testing.T) {
	app := newApp(t)
	developer(t, apptest.New(t, app), "ann@example.com").Post("/logout", nil)
	c := apptest.New(t, app)
	c.Get("/password/forgot")
	c.Post("/password/forgot", url.Values{"email": {"ann@example.com"}}).AssertOK().AssertSee("If there is an account with this email")
}

// fakeRecaptcha is Google's check: an answer "person" passes, with the
// score and action it is told to give.
type fakeRecaptcha struct {
	mu     sync.Mutex
	score  float64
	action string
	calls  []url.Values
	down   bool
}

func newFakeRecaptcha(t *testing.T, version string) *fakeRecaptcha {
	t.Helper()
	f := &fakeRecaptcha{score: 0.9}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = r.ParseForm()
		f.calls = append(f.calls, r.PostForm)
		if f.down {
			w.WriteHeader(500)
			return
		}
		out := map[string]any{"success": r.PostForm.Get("response") == "person" && r.PostForm.Get("secret") == "the-secret-key"}
		if out["success"] == false {
			out["error-codes"] = []string{"invalid-input-response"}
		} else if version == "v3" {
			out["score"], out["action"] = f.score, f.action
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RECAPTCHA_SITE_KEY", "the-site-key")
	t.Setenv("RECAPTCHA_SECRET_KEY", "the-secret-key")
	t.Setenv("RECAPTCHA_VERSION", version)
	t.Setenv("RECAPTCHA_VERIFY_URL", srv.URL)
	return f
}

func TestRecaptchaV3(t *testing.T) {
	rc := newFakeRecaptcha(t, "v3")
	mail := newFakeMailAPI(t)
	app := newApp(t)
	c := apptest.New(t, app)
	failed, person := "did not pass", url.Values{"g-recaptcha-response": {"person"}}
	with := func(v url.Values, more url.Values) url.Values {
		out := url.Values{}
		for k, vs := range v {
			out[k] = vs
		}
		for k, vs := range more {
			out[k] = vs
		}
		return out
	}
	reg := url.Values{"name": {"Ann"}, "email": {"ann@example.com"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}}

	// The three public forms carry the check; the pages behind the login do not.
	for path, action := range map[string]string{"/login": "login", "/register": "register", "/password/forgot": "forgot"} {
		c.Get(path).AssertOK().AssertSee(`https://www.google.com/recaptcha/api.js?render=the-site-key`, `name="g-recaptcha-response"`, `action = "`+action+`"`, "protected by reCAPTCHA")
	}
	// No answer, a wrong answer: the form comes back, nothing happens.
	c.Post("/register", reg).AssertStatus(422).AssertSee(failed, `value="ann@example.com"`)
	c.Post("/register", with(reg, url.Values{"g-recaptcha-response": {"a program"}})).AssertStatus(422).AssertSee(failed)
	// An answer made for another form, or a low score.
	rc.action = "login"
	c.Post("/register", with(reg, person)).AssertStatus(422).AssertSee(failed)
	rc.action, rc.score = "register", 0.2
	c.Post("/register", with(reg, person)).AssertStatus(422).AssertSee(failed)
	rc.score = 0.9
	c.Post("/register", with(reg, person)).AssertRedirect("/dashboard")
	if last := rc.calls[len(rc.calls)-1]; last.Get("secret") != "the-secret-key" || last.Get("response") != "person" {
		t.Fatalf("asked Google: %v", last)
	}
	c.Get("/apps").AssertOK().AssertDontSee("recaptcha")
	c.Post("/logout", nil)

	creds := url.Values{"email": {"ann@example.com"}, "password": {"secret-password"}}
	rc.action = "login"
	c.Post("/login", creds).AssertStatus(422).AssertSee(failed)
	// Google cannot be asked: nobody is let in, and the page says why.
	rc.down = true
	c.Post("/login", with(creds, person)).AssertStatus(422).AssertSee("could not be done right now")
	rc.down = false
	c.Post("/login", with(creds, person)).AssertRedirect("/dashboard")
	c.Post("/logout", nil)

	rc.action = "forgot"
	c.Post("/password/forgot", url.Values{"email": {"ann@example.com"}}).AssertStatus(422).AssertSee(failed)
	if len(mail.system) != 0 {
		t.Fatal("a letter was sent without the check")
	}
	c.Post("/password/forgot", with(url.Values{"email": {"ann@example.com"}}, person)).AssertOK()
	if len(mail.system) != 1 {
		t.Fatalf("letters: %d", len(mail.system))
	}
	// The form of the new password needs no check: the link is the proof.
	link := resetLink.FindString(mail.system[0]["text"].(string))
	c.Get(link).AssertOK().AssertDontSee("recaptcha/api.js")
	c.WithHeader("Accept-Language", "ru").Post("/login", creds).AssertStatus(422).AssertSee("Проверка, что вы не робот, не пройдена")
}

func TestRecaptchaV2(t *testing.T) {
	newFakeRecaptcha(t, "v2")
	app := newApp(t)
	c := apptest.New(t, app)
	c.WithHeader("Accept-Language", "ru").Get("/login").AssertOK().AssertSee(`class="g-recaptcha" data-sitekey="the-site-key"`, `recaptcha/api.js?hl=ru`).AssertDontSee("render=")
	reg := url.Values{"name": {"Ann"}, "email": {"ann@example.com"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}}
	c.Post("/register", reg).AssertStatus(422).AssertSee("did not pass")
	reg.Set("g-recaptcha-response", "person")
	c.Post("/register", reg).AssertRedirect("/dashboard")
}
