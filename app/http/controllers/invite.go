package controllers

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"fullstack"
	auth "fullstack-passport"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/mailapi"
	"luna-dashboard/app/models"
	"luna-dashboard/app/qr"
)

// Invitations to a project for people without a dashboard account: a
// letter with a link (/invite/{token}) that works a week. The link shows
// what is offered; the membership is made when the person, signed in with
// the invited email, accepts.

// invite makes (or renews) the invitation and sends its letter.
func (h Members) invite(c *web.Ctx, a *models.Application, email, token string) {
	l := locale.Detect(c.R)
	sendInvite(h.App, c, email, token, l.T("An invitation to the project “%s”", a.Name),
		l.T("%s invites you to the project “%s” in Luna. Open this link to see what is offered and to join:", inviterName(h.App, c), a.Name))
}

// inviterName is the signed-in person's name (or email) for a letter.
func inviterName(app *fullstack.App, c *web.Ctx) string {
	if u, err := currentUser(app, c); err == nil {
		if u.Name != "" {
			return u.Name
		}
		return u.Email
	}
	return ""
}

// sendInvite sends the letter of an invitation's link: the subject and
// the line that says who invites where are the caller's.
func sendInvite(app *fullstack.App, c *web.Ctx, email, token, subject, line string) {
	h := struct{ App *fullstack.App }{app}
	l := locale.Detect(c.R)
	link := strings.TrimRight(h.App.Config.URL, "/") + "/invite/" + token
	text := l.T("Hello!") + "\n\n" + line + "\n\n" + link + "\n\n" +
		l.T("The link works for a week and for this email only: you sign in, or register, with it. If you did not expect this, do nothing.") + "\n"
	cl, err := fullstack.Make[*mailapi.Client](h.App)
	if err == nil && cl.Configured() {
		err = cl.System(c.Context(), email, "Luna", subject, text)
	} else if err == nil {
		err = mailapi.ErrNotConfigured
	}
	if h.App.IsLocal() || h.App.IsTesting() {
		// A local stack's letters do not leave the machine.
		h.App.Log.Info("invitation link (local: written here as well as sent)", "email", email, "link", link)
	}
	if err != nil {
		h.App.Log.Error("the invitation letter was not sent", "email", email, "error", err)
	}
}

// InviteCard is an invitation's link as the Members page shows it once,
// right after it is made: the link itself and its QR code, to send in a
// private message. The token is not kept (only its hash), so the card
// cannot be shown again: a new link is made instead.
type InviteCard struct {
	Email  string
	Link   string
	QR     template.HTML // an SVG image
	Letter bool          // a letter went out too
	// The words of the system's sharing and the picture's file name.
	ShareTitle, ShareText, FileName string
}

func (h Members) card(c *web.Ctx, a *models.Application, email, token string, letter bool) *InviteCard {
	l := locale.Detect(c.R)
	return inviteCard(h.App, email, token, letter, l.T("An invitation to the project “%s”", a.Name),
		l.T("Join the project “%s” in Luna (sign in or register with %s):", a.Name, email), "luna-invite-"+a.Name+".png")
}

// inviteCard makes the card of an invitation's link (a project's or a team's).
func inviteCard(app *fullstack.App, email, token string, letter bool, title, text, file string) *InviteCard {
	h := struct{ App *fullstack.App }{app}
	card := &InviteCard{Email: email, Link: strings.TrimRight(h.App.Config.URL, "/") + "/invite/" + token, Letter: letter,
		ShareTitle: title, ShareText: text, FileName: file}
	if code, err := qr.Encode(card.Link); err == nil {
		card.QR = template.HTML(code.SVG(6)) // made here from the link alone: nothing of a person's in it
	} else {
		h.App.Log.Warn("invitations: the QR code", "error", err)
	}
	return card
}

// access is the project, the signed-in person and what they have in it.
func (h Members) access(c *web.Ctx) (*apps.Service, *models.Application, int64, apps.Access, error) {
	svc, a, err := Apps(h).current(c)
	if err != nil {
		return nil, nil, 0, apps.Access{}, err
	}
	uid, err := userID(c)
	if err != nil {
		return nil, nil, 0, apps.Access{}, err
	}
	me, err := giverAccess(h.App, c, svc, uid, a)
	return svc, a, uid, me, err
}

func (h Members) invitationDone(c *web.Ctx, svc *apps.Service, a *models.Application, err error, did string) error {
	var me *apps.MemberError
	switch {
	case errors.As(err, &me):
		return h.show(c, http.StatusUnprocessableEntity, a, svc, validation.Errors{"member": {me.Message}}, nil)
	case errors.Is(err, apps.ErrNotFound):
		return web.ErrNotFound
	case err != nil:
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/members?saved="+did)
}

// RevokeInvitation is POST /apps/{app}/members/invitations/{invitation}/delete.
func (h Members) RevokeInvitation(c *web.Ctx) error {
	svc, a, _, me, err := h.access(c)
	if err != nil {
		return err
	}
	id, _ := strconv.ParseInt(c.Param("invitation"), 10, 64)
	who := ""
	if list, err := svc.Invitations(c.Context(), a); err == nil {
		for _, i := range list {
			if i.ID == id {
				who = i.Email
			}
		}
	}
	err = svc.RevokeInvitation(c.Context(), a, me, id)
	if err == nil {
		uid, _ := userID(c)
		svc.Audit(c.Context(), a, uid, apps.AuditInviteRevoked, who, "")
	}
	return h.invitationDone(c, svc, a, err, "invitation-revoked")
}

// ResendInvitation is POST …/invitations/{invitation}/resend: a new link
// for another week, in a new letter; the old link stops working.
func (h Members) ResendInvitation(c *web.Ctx) error {
	svc, a, uid, me, err := h.access(c)
	if err != nil {
		return err
	}
	id, _ := strconv.ParseInt(c.Param("invitation"), 10, 64)
	token, email, err := svc.RenewInvitation(c.Context(), a, uid, me, id)
	if err != nil {
		return h.invitationDone(c, svc, a, err, "invited")
	}
	// quiet: only the link and its code, to pass on by hand; no letter.
	quiet := c.R.PostFormValue("quiet") != ""
	svc.Audit(c.Context(), a, uid, apps.AuditInviteLink, email, "")
	if !quiet {
		h.invite(c, a, email, token)
	}
	return h.show(c, http.StatusOK, a, svc, nil, nil, h.card(c, a, email, token, !quiet))
}

// Invites is the page of an invitation's link.
type Invites struct{ App *fullstack.App }

func (h Invites) offer(c *web.Ctx) (*apps.Service, *apps.Offer, error) {
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return nil, nil, err
	}
	o, err := svc.Offer(c.Context(), c.Param("token"))
	return svc, o, err
}

// Show is GET /invite/{token}: what is offered and, for a guest, the way
// in (log in or register, then back here). It changes nothing.
func (h Invites) Show(c *web.Ctx) error { return h.show(c, http.StatusOK, "") }

func (h Invites) show(c *web.Ctx, status int, problem string) error {
	svc, o, err := h.offer(c)
	c.W.Header().Set("Cache-Control", "no-store")
	c.W.Header().Set("Referrer-Policy", "no-referrer")
	if errors.Is(err, apps.ErrNotFound) {
		// Not a project's: a team's, maybe.
		if to, terr := svc.TeamOffer(c.Context(), c.Param("token")); terr == nil {
			return h.showTeam(c, status, problem, to)
		} else if !errors.Is(terr, apps.ErrNotFound) {
			return terr
		}
		return c.HTML(http.StatusNotFound, "pages/invite", page(h.App, c, map[string]any{"Gone": true}))
	}
	if err != nil {
		return err
	}
	self := "/invite/" + url.PathEscape(c.Param("token"))
	data := map[string]any{
		"Offer": o, "Self": self, "Role": o.Invitation.Role, "Problem": problem, "Email": o.Invitation.Email,
		"LoginURL":    "/login?redirect=" + url.QueryEscape(self),
		"RegisterURL": "/register?redirect=" + url.QueryEscape(self) + "&email=" + url.QueryEscape(o.Invitation.Email),
	}
	var rows []SectionChoice
	for _, s := range apps.Sections {
		if l := o.Access.Level(s); l > apps.None {
			rows = append(rows, SectionChoice{Key: s, Title: sectionTitles[s], Level: l.String()})
		}
	}
	data["Offered"], data["LevelTitles"] = rows, LevelTitles
	if _, ok := auth.User(c); ok {
		if u, err := currentUser(h.App, c); err == nil {
			data["Mine"] = strings.EqualFold(strings.TrimSpace(u.Email), o.Invitation.Email)
			data["MyEmail"] = u.Email
		}
	}
	return c.HTML(status, "pages/invite", page(h.App, c, data))
}

// showTeam is the page of a team invitation's link.
func (h Invites) showTeam(c *web.Ctx, status int, problem string, o *apps.TeamOffer) error {
	self := "/invite/" + url.PathEscape(c.Param("token"))
	data := map[string]any{
		"TeamOffer": o, "Self": self, "Problem": problem, "TeamRoleTitles": TeamRoleTitles, "Email": o.Invitation.Email,
		"LoginURL":    "/login?redirect=" + url.QueryEscape(self),
		"RegisterURL": "/register?redirect=" + url.QueryEscape(self) + "&email=" + url.QueryEscape(o.Invitation.Email),
	}
	if _, ok := auth.User(c); ok {
		if u, err := currentUser(h.App, c); err == nil {
			data["Mine"] = strings.EqualFold(strings.TrimSpace(u.Email), o.Invitation.Email)
			data["MyEmail"] = u.Email
		}
	}
	return c.HTML(status, "pages/invite", page(h.App, c, data))
}

// Accept is POST /invite/{token}: the signed-in person joins the project
// (or the team, for a team's invitation).
func (h Invites) Accept(c *web.Ctx) error {
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return err
	}
	u, err := currentUser(h.App, c)
	if err != nil {
		return err
	}
	a, err := svc.Accept(c.Context(), c.Param("token"), u)
	if errors.Is(err, apps.ErrNotFound) {
		t, terr := svc.AcceptTeam(c.Context(), c.Param("token"), u)
		switch {
		case errors.Is(terr, apps.ErrInviteEmail):
			return h.show(c, http.StatusForbidden, "email")
		case errors.Is(terr, apps.ErrNotFound):
			return h.show(c, http.StatusNotFound, "")
		case terr != nil:
			return terr
		}
		return c.Redirect(http.StatusSeeOther, "/teams/"+t.PublicID)
	}
	switch {
	case errors.Is(err, apps.ErrInviteEmail):
		return h.show(c, http.StatusForbidden, "email")
	case errors.Is(err, apps.ErrNotFound):
		return h.show(c, http.StatusNotFound, "")
	case err != nil:
		return err
	}
	svc.Audit(c.Context(), a, u.ID, apps.AuditInviteTaken, "", "")
	return c.Redirect(http.StatusSeeOther, "/project?id="+a.PublicID+"&back="+url.QueryEscape("/pages"))
}
