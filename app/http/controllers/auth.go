package controllers

import (
	"errors"
	"net/http"
	"strings"

	"fullstack"
	auth "fullstack-passport"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/mailapi"
	"luna-dashboard/app/recaptcha"
	"luna-dashboard/app/sessions"
	"luna-dashboard/app/users"
)

// Auth serves login, registration and logout.
type Auth struct {
	App    *fullstack.App
	Auth   *auth.Auth
	Keeper *sessions.Keeper
}

type loginForm struct {
	Email    string `form:"email" validate:"required,email"`
	Password string `form:"password" validate:"required"`
	Remember bool   `form:"remember"`
}

type registerForm struct {
	Name     string `form:"name" validate:"required,max=100"`
	Email    string `form:"email" validate:"required,email,max=254"`
	Password string `form:"password" validate:"required,min=8,max=200"`
	Confirm  string `form:"password_confirmation" validate:"same=Password"`
}

// ShowLogin is the login form.
func (h Auth) ShowLogin(c *web.Ctx) error {
	return c.HTML(200, "pages/login", page(h.App, c, map[string]any{"Redirect": c.Query("redirect"), "Reset": c.Query("reset") == "1"}))
}

// Login checks the credentials and starts the session.
func (h Auth) Login(c *web.Ctx) error {
	var in loginForm
	fail := func(errs validation.Errors) error {
		return c.HTML(422, "pages/login", page(h.App, c, map[string]any{"Errors": errs, "Email": in.Email, "Remember": in.Remember, "Redirect": c.Query("redirect")}))
	}
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := validation.ErrorsOf(err); ok {
			return fail(errs)
		}
		return err
	}
	if errs, err := h.human(c, "login"); err != nil || errs != nil {
		if err != nil {
			return err
		}
		return fail(errs)
	}
	id, err := h.Auth.Credential(c.Context(), "local", map[string]string{"email": in.Email, "password": in.Password})
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return fail(validation.Errors{"email": {"These credentials do not match our records."}})
	}
	if err != nil {
		return err
	}
	us, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return err
	}
	if uid, err := apps.UserID(id.ProviderUserID); err == nil {
		// An account an administrator blocked does not get in.
		if err := us.SignedIn(c.Context(), uid); errors.Is(err, users.ErrBlocked) {
			return fail(validation.Errors{"email": {"This account is blocked. Write to the support."}})
		} else if err != nil {
			return err
		}
	}
	if err := h.Keeper.Login(c, id, in.Remember); err != nil {
		return err
	}
	return c.Redirect(0, h.Auth.Intended(c, "/dashboard"))
}

// ShowRegister is the registration form.
func (h Auth) ShowRegister(c *web.Ctx) error {
	return c.HTML(200, "pages/register", page(h.App, c, map[string]any{"Redirect": c.Query("redirect"), "Email": c.Query("email")}))
}

// Register creates the user and logs them in.
func (h Auth) Register(c *web.Ctx) error {
	var in registerForm
	fail := func(errs validation.Errors) error {
		return c.HTML(422, "pages/register", page(h.App, c, map[string]any{"Errors": errs, "Name": in.Name, "Email": in.Email, "Redirect": c.Query("redirect")}))
	}
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := validation.ErrorsOf(err); ok {
			return fail(errs)
		}
		return err
	}
	if errs, err := h.human(c, "register"); err != nil || errs != nil {
		if err != nil {
			return err
		}
		return fail(errs)
	}
	svc, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return err
	}
	u, err := svc.Register(c.Context(), in.Name, in.Email, in.Password)
	if errors.Is(err, users.ErrEmailTaken) {
		return fail(validation.Errors{"email": {"The email has already been taken."}})
	}
	if err != nil {
		return err
	}
	if err := svc.SignedIn(c.Context(), u.ID); err != nil {
		return err
	}
	if err := h.Keeper.Login(c, users.Identity(u), false); err != nil {
		return err
	}
	// Back to where the registration was asked from (an invitation's link).
	return c.Redirect(0, h.Auth.Intended(c, "/dashboard"))
}

// Logout ends the session.
func (h Auth) Logout(c *web.Ctx) error {
	LockVault(h.App, c)
	if err := h.Keeper.Logout(c); err != nil {
		return err
	}
	return c.Redirect(0, "/")
}

// human checks the form's reCAPTCHA answer, when the site has keys. It
// returns the form's error for an answer that is not a person's.
func (h Auth) human(c *web.Ctx, action string) (validation.Errors, error) {
	v, err := fullstack.Make[*recaptcha.Verifier](h.App)
	if err != nil {
		return nil, err
	}
	switch err := v.Verify(c.Context(), c.R.PostFormValue("g-recaptcha-response"), action, clientIP(c.R)); {
	case err == nil:
		return nil, nil
	case errors.Is(err, recaptcha.ErrFailed):
		return validation.Errors{"recaptcha": {"The check that you are not a robot did not pass. Try again."}}, nil
	default:
		// Not let in: a form that lets everyone in when the check cannot
		// be done is no check.
		h.App.Log.Error("recaptcha", "error", err)
		return validation.Errors{"recaptcha": {"The check that you are not a robot could not be done right now. Try again in a moment."}}, nil
	}
}

type forgotForm struct {
	Email string `form:"email" validate:"required,email,max=254"`
}

type resetForm struct {
	Password string `form:"password" validate:"required,min=8,max=200"`
	Confirm  string `form:"password_confirmation" validate:"same=Password"`
}

// ShowForgot is the form that asks for a link to set a new password.
func (h Auth) ShowForgot(c *web.Ctx) error {
	return c.HTML(200, "pages/forgot", page(h.App, c, map[string]any{"Email": c.Query("email")}))
}

// Forgot sends the link to the account's email. The answer is the same
// whether there is such an account or not: the form does not tell whose
// emails are registered.
func (h Auth) Forgot(c *web.Ctx) error {
	var in forgotForm
	fail := func(errs validation.Errors) error {
		return c.HTML(422, "pages/forgot", page(h.App, c, map[string]any{"Errors": errs, "Email": in.Email}))
	}
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := validation.ErrorsOf(err); ok {
			return fail(errs)
		}
		return err
	}
	if errs, err := h.human(c, "forgot"); err != nil || errs != nil {
		if err != nil {
			return err
		}
		return fail(errs)
	}
	svc, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return err
	}
	token, u, err := svc.RequestReset(c.Context(), in.Email, clientIP(c.R))
	if err != nil {
		return err
	}
	if token != "" {
		h.sendReset(c, u.Email, u.Name, strings.TrimRight(h.App.Config.URL, "/")+"/password/reset/"+token)
	}
	return c.HTML(200, "pages/forgot", page(h.App, c, map[string]any{"Sent": true, "Email": in.Email}))
}

// sendReset writes the letter with the link, in the language of the page
// it was asked on, through Luna's mail server. Where there is none, a
// local stack writes the link to the log (as luna-auth does); elsewhere the
// failure is logged without the link, which is a key to the account.
func (h Auth) sendReset(c *web.Ctx, email, name, link string) {
	l := locale.Detect(c.R)
	text := l.T("Hello!") + "\n\n" +
		l.T("Someone, we hope you, asked to set a new password for your Luna account. Open this link to choose one:") + "\n\n" + link + "\n\n" +
		l.T("The link works once and for one hour. If it was not you, do nothing: the password stays as it is.") + "\n"
	local := h.App.IsLocal() || h.App.IsTesting()
	cl, err := fullstack.Make[*mailapi.Client](h.App)
	if err == nil && cl.Configured() {
		err = cl.System(c.Context(), email, "Luna", l.T("A new password for Luna"), text)
	} else if err == nil {
		err = mailapi.ErrNotConfigured
	}
	if local {
		// A local stack's letters do not leave the machine.
		h.App.Log.Info("password reset link (local: written here as well as sent)", "email", email, "link", link)
	}
	if err != nil {
		h.App.Log.Error("the password reset letter was not sent", "email", email, "error", err)
	}
}

// ShowReset is the form of a new password, opened by the letter's link.
func (h Auth) ShowReset(c *web.Ctx) error { return h.showReset(c, http.StatusOK, nil) }

func (h Auth) showReset(c *web.Ctx, status int, errs validation.Errors) error {
	svc, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return err
	}
	// The address holds the key: it goes to no other site and into no cache.
	c.W.Header().Set("Referrer-Policy", "no-referrer")
	noStore(c)
	data := map[string]any{"Token": c.Param("token"), "Errors": errs}
	if err := svc.ResetValid(c.Context(), c.Param("token")); errors.Is(err, users.ErrResetInvalid) {
		data["Invalid"] = true
		status = http.StatusGone
	} else if err != nil {
		return err
	}
	return c.HTML(status, "pages/reset", page(h.App, c, data))
}

// Reset sets the new password and sends the developer to log in with it.
func (h Auth) Reset(c *web.Ctx) error {
	var in resetForm
	if err := validation.Bind(c, &in); err != nil {
		if errs, ok := validation.ErrorsOf(err); ok {
			return h.showReset(c, http.StatusUnprocessableEntity, errs)
		}
		return err
	}
	svc, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return err
	}
	u, err := svc.ResetPassword(c.Context(), c.Param("token"), in.Password)
	if errors.Is(err, users.ErrResetInvalid) {
		return h.showReset(c, http.StatusGone, nil)
	}
	if err != nil {
		return err
	}
	h.App.Log.Info("password reset", "user", u.ID)
	return c.Redirect(http.StatusSeeOther, "/login?reset=1")
}
