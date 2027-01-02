package controllers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"fullstack"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/models"
)

// Teams are the teams one is in: /teams and /teams/{team}. A team is not
// there for someone who is not in it (404); what a member of it may do is
// decided by their role in the team (apps/teams.go), here only asked.
type Teams struct{ App *fullstack.App }

// TeamRoleTitles are the roles of a team for people.
var TeamRoleTitles = map[string]string{apps.TeamOwner: "Owner", apps.TeamAdmin: "Team admin", apps.TeamMember: "Member"}

// open is the service and the signed-in person.
func (h Teams) open(c *web.Ctx) (*apps.Service, int64, error) {
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return nil, 0, err
	}
	uid, err := userID(c)
	return svc, uid, err
}

// team is the team of the address, for someone who is in it.
func (h Teams) team(c *web.Ctx) (*apps.Service, int64, *models.Team, string, error) {
	svc, uid, err := h.open(c)
	if err != nil {
		return nil, 0, nil, "", err
	}
	t, role, err := svc.Team(c.Context(), uid, c.Param("team"))
	if errors.Is(err, apps.ErrNotFound) {
		return nil, 0, nil, "", web.ErrNotFound
	}
	return svc, uid, t, role, err
}

// Index is GET /teams.
func (h Teams) Index(c *web.Ctx) error { return h.index(c, http.StatusOK, nil, "") }

func (h Teams) index(c *web.Ctx, status int, errs validation.Errors, name string) error {
	svc, uid, err := h.open(c)
	if err != nil {
		return err
	}
	rows, err := svc.TeamsOf(c.Context(), uid)
	if err != nil {
		return err
	}
	return c.HTML(status, "pages/teams/index", page(h.App, c, map[string]any{
		"Rows": rows, "RoleTitles": TeamRoleTitles, "Errors": errs, "Name": name, "Did": c.Query("saved"),
	}))
}

// Create is POST /teams.
func (h Teams) Create(c *web.Ctx) error {
	svc, uid, err := h.open(c)
	if err != nil {
		return err
	}
	name := c.R.PostFormValue("name")
	t, err := svc.CreateTeam(c.Context(), uid, name)
	var me *apps.MemberError
	if errors.As(err, &me) {
		return h.index(c, http.StatusUnprocessableEntity, validation.Errors{me.Field: {me.Message}}, name)
	}
	if err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/teams/"+t.PublicID)
}

// Show is GET /teams/{team}.
func (h Teams) Show(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	return h.show(c, http.StatusOK, svc, uid, t, role, nil, nil)
}

func (h Teams) show(c *web.Ctx, status int, svc *apps.Service, uid int64, t *models.Team, role string, errs validation.Errors, form map[string]string, card ...*InviteCard) error {
	members, err := svc.TeamMembers(c.Context(), t)
	if err != nil {
		return err
	}
	projects, err := svc.TeamProjects(c.Context(), t, uid)
	if err != nil {
		return err
	}
	var addable []models.Application
	runs := role == apps.TeamOwner || role == apps.TeamAdmin
	if runs {
		if addable, err = svc.Teamless(c.Context(), uid); err != nil {
			return err
		}
	}
	type row struct {
		apps.TeamMemberRow
		Mine    bool
		CanEdit bool
	}
	rows := make([]row, 0, len(members))
	for _, m := range members {
		rows = append(rows, row{TeamMemberRow: m, Mine: m.UserID == uid,
			CanEdit: m.UserID != uid && (role == apps.TeamOwner || (role == apps.TeamAdmin && m.Role == apps.TeamMember))})
	}
	// The invitations that wait, for who runs the team.
	type invited struct {
		apps.TeamInvitationRow
		CanEdit bool
	}
	var waiting []invited
	if runs {
		list, err := svc.TeamInvitations(c.Context(), t)
		if err != nil {
			return err
		}
		for _, i := range list {
			waiting = append(waiting, invited{i, role == apps.TeamOwner || i.Role == apps.TeamMember})
		}
	}
	var shown *InviteCard
	if len(card) > 0 && card[0] != nil {
		shown = card[0]
		c.W.Header().Set("Cache-Control", "no-store")
		c.W.Header().Set("Referrer-Policy", "no-referrer")
	}
	return c.HTML(status, "pages/teams/show", page(h.App, c, map[string]any{
		"Card": shown, "Invited": waiting,
		"Team": t, "Role": role, "Runs": runs, "Owns": role == apps.TeamOwner, "Rows": rows, "TeamProjects": projects, "Addable": addable,
		"TeamRoles": apps.TeamRoles, "RoleTitles": TeamRoleTitles, "ProjectRoles": apps.Roles, "Errors": errs, "Form": form, "Did": c.Query("saved"),
	}))
}

// done answers a change of the team: the form again with what is wrong,
// or back to the team.
func (h Teams) done(c *web.Ctx, svc *apps.Service, uid int64, t *models.Team, role string, err error, did string, form map[string]string) error {
	var me *apps.MemberError
	switch {
	case errors.As(err, &me):
		return h.show(c, http.StatusUnprocessableEntity, svc, uid, t, role, validation.Errors{me.Field: {me.Message}}, form)
	case errors.Is(err, apps.ErrNotFound):
		return web.ErrNotFound
	case err != nil:
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/teams/"+t.PublicID+"?saved="+did)
}

// Rename is POST /teams/{team}.
func (h Teams) Rename(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	return h.done(c, svc, uid, t, role, svc.RenameTeam(c.Context(), t, role, c.R.PostFormValue("name")), "saved", nil)
}

// Delete is POST /teams/{team}/delete.
func (h Teams) Delete(c *web.Ctx) error {
	svc, _, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	if err := svc.DeleteTeam(c.Context(), t, role); errors.Is(err, apps.ErrNotFound) {
		return web.ErrNotFound
	} else if err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/teams?saved=deleted")
}

// SaveMember is POST /teams/{team}/members: adds an account or changes a member.
func (h Teams) SaveMember(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	f := c.R.PostForm
	err = svc.SetTeamMember(c.Context(), t, role, f.Get("email"), f.Get("role"), f.Get("project_role"))
	// No account with this email: an invitation by letter instead.
	var noAccount *apps.MemberError
	if errors.As(err, &noAccount) && noAccount.NoAccount {
		var token string
		if token, err = svc.InviteToTeam(c.Context(), t, uid, role, f.Get("email"), f.Get("role"), f.Get("project_role")); err == nil {
			email := strings.ToLower(strings.TrimSpace(f.Get("email")))
			h.letter(c, t, email, token)
			return h.show(c, http.StatusOK, svc, uid, t, role, nil, nil, h.card(c, t, email, token, true))
		}
	}
	return h.done(c, svc, uid, t, role, err, "saved", map[string]string{"email": f.Get("email"), "role": f.Get("role"), "project_role": f.Get("project_role")})
}

// letter sends a team invitation's letter.
func (h Teams) letter(c *web.Ctx, t *models.Team, email, token string) {
	l := locale.Detect(c.R)
	sendInvite(h.App, c, email, token, l.T("An invitation to the team “%s”", t.Name),
		l.T("%s invites you to the team “%s” in Luna. Open this link to see what is offered and to join:", inviterName(h.App, c), t.Name))
}

func (h Teams) card(c *web.Ctx, t *models.Team, email, token string, letter bool) *InviteCard {
	l := locale.Detect(c.R)
	return inviteCard(h.App, email, token, letter, l.T("An invitation to the team “%s”", t.Name),
		l.T("Join the team “%s” in Luna (sign in or register with %s):", t.Name, email), "luna-invite-"+t.Name+".png")
}

// RevokeInvitation is POST /teams/{team}/invitations/{invitation}/delete.
func (h Teams) RevokeInvitation(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	id, _ := strconv.ParseInt(c.Param("invitation"), 10, 64)
	return h.done(c, svc, uid, t, role, svc.RevokeTeamInvitation(c.Context(), t, role, id), "invitation-revoked", nil)
}

// ResendInvitation is POST /teams/{team}/invitations/{invitation}/resend:
// a new link for a week, by letter, or (quiet) only shown with its QR code.
func (h Teams) ResendInvitation(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	id, _ := strconv.ParseInt(c.Param("invitation"), 10, 64)
	token, email, err := svc.RenewTeamInvitation(c.Context(), t, uid, role, id)
	if err != nil {
		return h.done(c, svc, uid, t, role, err, "saved", nil)
	}
	quiet := c.R.PostFormValue("quiet") != ""
	if !quiet {
		h.letter(c, t, email, token)
	}
	return h.show(c, http.StatusOK, svc, uid, t, role, nil, nil, h.card(c, t, email, token, !quiet))
}

// RemoveMember is POST /teams/{team}/members/{member}/delete.
func (h Teams) RemoveMember(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	id, _ := strconv.ParseInt(c.Param("member"), 10, 64)
	return h.done(c, svc, uid, t, role, svc.RemoveTeamMember(c.Context(), t, uid, role, id), "removed", nil)
}

// Leave is POST /teams/{team}/leave.
func (h Teams) Leave(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	members, err := svc.TeamMembers(c.Context(), t)
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.UserID != uid {
			continue
		}
		err := svc.RemoveTeamMember(c.Context(), t, uid, role, m.ID)
		var me *apps.MemberError
		if errors.As(err, &me) {
			return h.show(c, http.StatusUnprocessableEntity, svc, uid, t, role, validation.Errors{"member": {me.Message}}, nil)
		}
		if err != nil {
			return err
		}
	}
	return c.Redirect(http.StatusSeeOther, "/teams?saved=left")
}

// AddProject is POST /teams/{team}/projects: one's own project goes into the team.
func (h Teams) AddProject(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	return h.done(c, svc, uid, t, role, svc.AddTeamProject(c.Context(), t, uid, role, c.R.PostFormValue("project")), "project-added", nil)
}

// RemoveProject is POST /teams/{team}/projects/{project}/delete.
func (h Teams) RemoveProject(c *web.Ctx) error {
	svc, uid, t, role, err := h.team(c)
	if err != nil {
		return err
	}
	return h.done(c, svc, uid, t, role, svc.RemoveTeamProject(c.Context(), t, uid, role, c.Param("project")), "project-removed", nil)
}
