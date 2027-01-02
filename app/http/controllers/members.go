package controllers

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"fullstack"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/formsapi"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/models"
	"luna-dashboard/app/pagesapi"
	"luna-dashboard/app/scriptsapi"
	"luna-dashboard/app/vaultapi"
)

// Members is who a project is shared with: /apps/{app}/members. Seeing
// the list needs Settings at "view", changing it "manage" (access.go);
// on top of that nobody gives more than they have themselves, or touches
// a member who has more (apps.SetMember).
type Members struct{ App *fullstack.App }

// SectionChoice is a section's level in the form of a member.
type SectionChoice struct {
	Key, Title string
	Level      string // the member's
	FromRole   string // what the role alone gives
	// Narrowed: the section is open for some of its things only (Pages:
	// some pages); Only names them, OnlyIDs is for the form.
	Narrowed bool
	Only     string
	OnlyIDs  string
}

// sectionChoices is a member's or an invitation's levels for the table,
// with what Pages is narrowed to (names: the project's pages by id).
func sectionChoices(acc apps.Access, role apps.Role, names map[string]string) []SectionChoice {
	out := make([]SectionChoice, 0, len(apps.Sections))
	for _, s := range apps.Sections {
		ch := SectionChoice{Key: s, Title: sectionTitles[s], Level: acc.Level(s).String(), FromRole: role.Levels[s].String()}
		if ids, ok := acc.Only(s); ok {
			ch.Narrowed, ch.OnlyIDs = true, strings.Join(ids, ",")
			var shown []string
			for _, id := range ids {
				if n, ok := names[id]; ok {
					shown = append(shown, n)
				}
			}
			ch.Only = strings.Join(shown, ", ")
		}
		out = append(out, ch)
	}
	return out
}

// PagePick is a thing a section can be narrowed to: a page of Pages (with
// its address), a folder of Files (Name is its path).
type PagePick struct{ ID, Name, Path string }

// Narrowable is a section that can be given in part, for the share form.
type Narrowable struct {
	Key    string // the section: the form's narrow_<key>, only_<key>
	Label  string
	Hint   string
	None   string     // what the list says when it is empty
	Picks  []PagePick // what the signed-in person can give
	Listed bool       // the things could be listed (their service answered)
}

// folderPicks lists the project's folders by their paths; ok is false
// when luna-files cannot be asked.
func (h Members) folderPicks(c *web.Ctx, a *models.Application) (list []PagePick, ok bool) {
	cl, err := fullstack.Make[*filesapi.Client](h.App)
	if err != nil || !cl.Configured() {
		return nil, false
	}
	all, err := cl.AllFolders(c.Context(), a.PublicID)
	if err != nil {
		return nil, false
	}
	byID := map[string]filesapi.Folder{}
	for _, f := range all {
		byID[f.ID] = f
	}
	for _, f := range all {
		name, at := f.Name, f
		for i := 0; at.ParentID != nil && i < 32; i++ {
			up, ok := byID[*at.ParentID]
			if !ok {
				break
			}
			name, at = up.Name+" / "+name, up
		}
		list = append(list, PagePick{ID: f.ID, Name: name})
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list, true
}

// formPicks lists the project's forms; ok is false when luna-forms cannot
// be asked.
func (h Members) formPicks(c *web.Ctx, a *models.Application) (list []PagePick, ok bool) {
	cl, err := fullstack.Make[*formsapi.Client](h.App)
	if err != nil || !cl.Configured() {
		return nil, false
	}
	forms, err := cl.Forms(c.Context(), a.PublicID)
	if err != nil {
		return nil, false
	}
	for _, f := range forms {
		list = append(list, PagePick{ID: f.ID, Name: f.Name, Path: f.ID})
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list, true
}

// scriptPicks lists the project's scripts; ok is false when luna-scripts
// cannot be asked.
func (h Members) scriptPicks(c *web.Ctx, a *models.Application) (list []PagePick, ok bool) {
	cl, err := fullstack.Make[*scriptsapi.Client](h.App)
	if err != nil || !cl.Configured() {
		return nil, false
	}
	scripts, err := cl.Scripts(c.Context(), a.PublicID)
	if err != nil {
		return nil, false
	}
	for _, s := range scripts {
		list = append(list, PagePick{ID: s.ID, Name: s.Name})
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list, true
}

// narrowables is what the share form offers to give in part: the pages
// of Pages, the forms of Forms, the scripts of Scripting and the folders
// of Files. Someone who has a part themselves
// offers that part only. names are all the things' names by id.
func (h Members) narrowables(c *web.Ctx, a *models.Application, me apps.Access) (list []Narrowable, names map[string]string) {
	names = map[string]string{}
	add := func(n Narrowable, picks []PagePick) {
		for _, p := range picks {
			names[p.ID] = p.Name
			if me.Sees(n.Key, p.ID) {
				n.Picks = append(n.Picks, p)
			}
		}
		list = append(list, n)
	}
	pages, ok := h.designPages(c, a)
	add(Narrowable{Key: apps.SecPages, Label: "Pages: only the pages ticked here", None: "No pages yet.", Listed: ok,
		Hint: "their data, the pages filled in through them and their SEO; the other pages are not shown to this person"}, pages)
	forms, ok := h.formPicks(c, a)
	add(Narrowable{Key: apps.SecForms, Label: "Forms: only the forms ticked here", None: "No forms yet.", Listed: ok,
		Hint: "the form and what visitors sent through it; the other forms are not shown to this person, and new forms are not theirs to make"}, forms)
	scripts, ok := h.scriptPicks(c, a)
	add(Narrowable{Key: apps.SecScripts, Label: "Scripting: only the scripts ticked here", None: "No scripts yet.", Listed: ok,
		Hint: "the script and its runs; the other scripts are not shown to this person, and new scripts are not theirs to make"}, scripts)
	folders, ok := h.folderPicks(c, a)
	add(Narrowable{Key: apps.SecFiles, Label: "Files: only the folders ticked here", None: "No folders yet.", Listed: ok,
		Hint: "with everything in them; the other folders and the files at the top are not shown to this person"}, folders)
	return list, names
}

// designPages lists the project's pages with a design of their own (not
// the records filled in through them); ok is false when luna-pages cannot
// be asked.
func (h Members) designPages(c *web.Ctx, a *models.Application) (list []PagePick, ok bool) {
	cl, err := fullstack.Make[*pagesapi.Client](h.App)
	if err != nil || !cl.Configured() {
		return nil, false
	}
	pages, err := cl.Pages(c.Context(), a.PublicID)
	if err != nil {
		return nil, false
	}
	for _, p := range pages {
		if p.DataOf == nil {
			list = append(list, PagePick{p.ID, p.Name, PagePath(p.Slug)})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list, true
}

var sectionTitles = map[string]string{
	apps.SecPages: "Pages", apps.SecTemplates: "Templates", apps.SecFields: "Custom Fields", apps.SecForms: "Forms",
	apps.SecScripts: "Scripting", apps.SecMessages: "Messages", apps.SecFiles: "Files", apps.SecUsers: "Users",
	apps.SecVault: "Vault", apps.SecSettings: "Settings",
}

// LevelTitles are the levels' names for people.
var LevelTitles = map[string]string{"none": "No access", "view": "View", "edit": "Edit", "publish": "Edit and publish", "manage": "Manage"}

func (h Members) show(c *web.Ctx, status int, a *models.Application, svc *apps.Service, errs validation.Errors, form map[string]string, card ...*InviteCard) error {
	uid, err := userID(c)
	if err != nil {
		return err
	}
	me, err := giverAccess(h.App, c, svc, uid, a)
	if err != nil {
		return err
	}
	list, err := svc.Members(c.Context(), a)
	if err != nil {
		return err
	}
	type row struct {
		apps.MemberRow
		Sections []SectionChoice
		Mine     bool // the signed-in person's own membership
		CanEdit  bool
	}
	narrow, names := h.narrowables(c, a, me)
	rows := make([]row, 0, len(list))
	for _, m := range list {
		role, _ := apps.RoleOf(m.Role)
		r := row{MemberRow: m, Mine: m.UserID == uid, CanEdit: me.Can(apps.SecSettings, apps.Manage) && me.Covers(m.Access)}
		r.Sections = sectionChoices(m.Access, role, names)
		rows = append(rows, r)
	}
	// The invitations that wait for an answer.
	type invited struct {
		apps.InvitationRow
		Sections []SectionChoice
		CanEdit  bool
	}
	var waiting []invited
	if list, err := svc.Invitations(c.Context(), a); err != nil {
		return err
	} else {
		for _, i := range list {
			role, _ := apps.RoleOf(i.Role)
			r := invited{InvitationRow: i, CanEdit: me.Can(apps.SecSettings, apps.Manage) && me.Covers(i.Access)}
			r.Sections = sectionChoices(i.Access, role, names)
			waiting = append(waiting, r)
		}
	}
	owner := svc.OwnerName(c.Context(), a)
	history, err := svc.AuditOf(c.Context(), a, 50)
	if err != nil {
		return err
	}
	l := locale.Detect(c.R)
	type past struct {
		models.AuditRecord
		Text string
	}
	var told []past
	for _, r := range history {
		told = append(told, past{r, AuditText(l, r)})
	}
	var shown *InviteCard
	if len(card) > 0 && card[0] != nil {
		// The link lets someone in: the page that shows it is not kept and
		// tells no other site where it came from.
		shown = card[0]
		c.W.Header().Set("Cache-Control", "no-store")
		c.W.Header().Set("Referrer-Policy", "no-referrer")
	}
	return c.HTML(status, "pages/apps/members", page(h.App, c, map[string]any{
		"Card":        shown,
		"Narrowable":  narrow,
		"History":     told,
		"Application": a, "Rows": rows, "Invited": waiting, "Roles": apps.Roles, "SectionKeys": apps.Sections, "SectionTitles": sectionTitles,
		"Levels": apps.Levels(), "LevelTitles": LevelTitles, "CanManage": me.Can(apps.SecSettings, apps.Manage),
		"IsMember": !me.Owner, "IsOwner": a.UserID == uid, "Owner": owner, "Errors": errs, "Form": form, "Did": c.Query("saved"),
	}))
}

// Index is GET /apps/{app}/members.
func (h Members) Index(c *web.Ctx) error {
	svc, a, err := Apps(h).current(c)
	if err != nil {
		return err
	}
	return h.show(c, http.StatusOK, a, svc, nil, nil)
}

// Save is POST /apps/{app}/members: shares the project with an account,
// or changes what a member has (the same form: the email says who).
func (h Members) Save(c *web.Ctx) error {
	svc, a, err := Apps(h).current(c)
	if err != nil {
		return err
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form could not be read.")
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	me, err := giverAccess(h.App, c, svc, uid, a)
	if err != nil {
		return err
	}
	form := c.R.PostForm
	grants := map[string]apps.Level{}
	for _, s := range apps.Sections {
		if l, ok := apps.ParseLevel(form.Get("level_" + s)); ok { // "" leaves the role's
			grants[s] = l
		}
	}
	// A section for some of its things only (Pages: pages, Files: folders):
	// the ticked ones, which must be real things of the project; nobody
	// gives what they do not reach (SetMember). When a list could not be
	// shown (its service away), a member keeps what they were narrowed to.
	only := map[string][]string{}
	again := func(field, msg string) error {
		return h.show(c, http.StatusUnprocessableEntity, a, svc, validation.Errors{field: {msg}},
			map[string]string{"email": form.Get("email"), "role": form.Get("role")})
	}
	var current *apps.Access
	for _, s := range apps.NarrowSections {
		switch {
		case form.Get("only_listed_"+s) == "":
			if current == nil {
				current = &apps.Access{}
				if list, err := svc.Members(c.Context(), a); err == nil {
					for _, m := range list {
						if strings.EqualFold(m.Email, strings.TrimSpace(form.Get("email"))) {
							acc := m.Access
							current = &acc
						}
					}
				}
			}
			if ids, ok := current.Only(s); ok {
				only[s] = ids
			}
		case form.Get("narrow_"+s) != "":
			var picks []PagePick
			var ok bool
			switch s {
			case apps.SecFiles:
				picks, ok = h.folderPicks(c, a)
			case apps.SecForms:
				picks, ok = h.formPicks(c, a)
			case apps.SecScripts:
				picks, ok = h.scriptPicks(c, a)
			default:
				picks, ok = h.designPages(c, a)
			}
			if !ok {
				return again("only_"+s, "The list cannot be read now. Try again later.")
			}
			real := map[string]bool{}
			for _, p := range picks {
				real[p.ID] = true
			}
			var ids []string
			for _, id := range form["only_"+s] {
				if real[id] {
					ids = append(ids, id)
				}
			}
			if len(ids) == 0 {
				return again("only_"+s, "Tick at least one, or give the section whole.")
			}
			only[s] = ids
		}
	}
	err = svc.SetMember(c.Context(), a, uid, me, form.Get("email"), form.Get("role"), grants, only)
	var me2 *apps.MemberError
	saved := "saved"
	// No account with this email: an invitation by letter instead.
	if errors.As(err, &me2) && me2.NoAccount {
		var token string
		if token, err = svc.Invite(c.Context(), a, uid, me, form.Get("email"), form.Get("role"), grants, only); err == nil {
			email := strings.ToLower(strings.TrimSpace(form.Get("email")))
			h.invite(c, a, email, token)
			svc.Audit(c.Context(), a, uid, apps.AuditInvited, email, form.Get("role"))
			// The link and its QR code are shown this once, to be passed
			// on in a private message as well.
			return h.show(c, http.StatusOK, a, svc, nil, nil, h.card(c, a, email, token, true))
		}
	}
	if errors.As(err, &me2) {
		return h.show(c, http.StatusUnprocessableEntity, a, svc, validation.Errors{me2.Field: {me2.Message}},
			map[string]string{"email": form.Get("email"), "role": form.Get("role")})
	}
	if err != nil {
		return err
	}
	svc.Audit(c.Context(), a, uid, apps.AuditMemberSet, strings.ToLower(strings.TrimSpace(form.Get("email"))), form.Get("role"))
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/members?saved="+saved)
}

// Remove is POST /apps/{app}/members/{member}/delete.
func (h Members) Remove(c *web.Ctx) error {
	svc, a, err := Apps(h).current(c)
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	me, err := giverAccess(h.App, c, svc, uid, a)
	if err != nil {
		return err
	}
	id, _ := strconv.ParseInt(c.Param("member"), 10, 64)
	who := h.emailOf(c, svc, a, id)
	err = svc.RemoveMember(c.Context(), a, uid, me, id)
	if err == nil {
		svc.Audit(c.Context(), a, uid, apps.AuditMemberRemoved, who, "")
	}
	var me2 *apps.MemberError
	switch {
	case errors.As(err, &me2):
		return h.show(c, http.StatusUnprocessableEntity, a, svc, validation.Errors{"member": {me2.Message}}, nil)
	case errors.Is(err, apps.ErrNotFound):
		return web.ErrNotFound
	case err != nil:
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/members?saved=removed")
}

// Leave is POST /apps/{app}/leave: a member gives their own access up.
func (h Members) Leave(c *web.Ctx) error {
	svc, a, err := Apps(h).current(c)
	if err != nil {
		return err
	}
	uid, err := userID(c)
	if err != nil {
		return err
	}
	list, err := svc.Members(c.Context(), a)
	if err != nil {
		return err
	}
	for _, m := range list {
		if m.UserID == uid {
			if err := svc.RemoveMember(c.Context(), a, uid, apps.Access{}, m.ID); err != nil {
				return err
			}
			svc.Audit(c.Context(), a, uid, apps.AuditMemberLeft, "", "")
		}
	}
	return c.Redirect(http.StatusSeeOther, "/apps")
}

// RoleTitle is a role's name for people (the view's "roleTitle").
func RoleTitle(key string) string {
	if r, ok := apps.RoleOf(key); ok {
		return r.Title
	}
	return key
}

// RoleLevel is the name of the level a role gives in a section (the
// view's "roleLevel").
func RoleLevel(roles []apps.Role, key, section string) string {
	for _, r := range roles {
		if r.Key == key {
			return r.Levels[section].String()
		}
	}
	return "none"
}

// Transfer is POST /apps/{app}/transfer: the owner hands the project over
// to one of its members and stays in it as an Admin. The project's vaults
// are the owner's own in luna-vault (their secrets are sealed with the
// owner's key and cannot be handed over), so a project that has any is
// not handed over until they are deleted.
func (h Members) Transfer(c *web.Ctx) error {
	svc, a, uid, _, err := h.access(c)
	if err != nil {
		return err
	}
	if a.UserID != uid {
		return web.ErrNotFound
	}
	fail := func(field, msg string) error {
		return h.show(c, http.StatusUnprocessableEntity, a, svc, validation.Errors{field: {msg}}, nil)
	}
	if vc, err := fullstack.Make[*vaultapi.Client](h.App); err == nil && vc.Configured() {
		act, err := vaultActor(c)
		if err != nil {
			return err
		}
		st, err := vc.Status(c.Context(), act)
		if err != nil {
			return fail("transfer", "luna-vault did not answer, so it is not known whether the project has vaults. Try again in a moment.")
		}
		if st.SetUp {
			list, err := vc.Vaults(c.Context(), act, a.PublicID)
			if err != nil {
				return fail("transfer", "Unlock your vault first: the project is checked for vaults before it is handed over.")
			}
			if len(list) > 0 {
				return fail("transfer", "The project has vaults. Their secrets are sealed with your key and cannot be handed over: move what is needed and delete the vaults first.")
			}
		}
	}
	id, _ := strconv.ParseInt(c.R.PostFormValue("member"), 10, 64)
	err = svc.Transfer(c.Context(), a, uid, id, c.R.PostFormValue("confirm"))
	var me *apps.MemberError
	switch {
	case errors.As(err, &me):
		return fail("transfer", me.Message)
	case errors.Is(err, apps.ErrNotFound):
		return web.ErrNotFound
	case err != nil:
		return err
	}
	h.App.Log.Info("a project was handed over", "app", a.PublicID, "from", uid, "to", a.UserID)
	svc.Audit(c.Context(), a, uid, apps.AuditHandedOver, svc.OwnerName(c.Context(), a), "")
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/members?saved=handed")
}

// AuditTitles say what a record of a project's history means; %s is the
// record's subject (an email, a team's name), then its detail (a role).
var AuditTitles = map[string]string{
	apps.AuditMemberSet:     "gave %s the role “%s”",
	apps.AuditMemberRemoved: "removed %s from the project",
	apps.AuditMemberLeft:    "left the project",
	apps.AuditInvited:       "invited %s as “%s”",
	apps.AuditInviteLink:    "made a new invitation link for %s",
	apps.AuditInviteRevoked: "took the invitation of %s back",
	apps.AuditInviteTaken:   "joined by an invitation",
	apps.AuditHandedOver:    "handed the project over to %s",
	apps.AuditTeamAdded:     "put the project into the team “%s”",
	apps.AuditTeamRemoved:   "took the project out of the team “%s”",
}

// AuditText is a record of a project's history in words.
func AuditText(l *locale.Lang, r models.AuditRecord) string {
	t, ok := AuditTitles[r.Action]
	if !ok {
		return r.Action
	}
	detail := r.Detail
	if role, ok := apps.RoleOf(detail); ok {
		detail = l.T(role.Title)
	}
	switch strings.Count(t, "%s") {
	case 2:
		return l.T(t, r.Subject, detail)
	case 1:
		return l.T(t, r.Subject)
	}
	return l.T(t)
}

// emailOf is a member's email, for the history ("" when not found).
func (h Members) emailOf(c *web.Ctx, svc *apps.Service, a *models.Application, memberID int64) string {
	list, err := svc.Members(c.Context(), a)
	if err != nil {
		return ""
	}
	for _, m := range list {
		if m.ID == memberID {
			return m.Email
		}
	}
	return ""
}
