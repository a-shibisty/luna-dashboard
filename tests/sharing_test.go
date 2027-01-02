package tests

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"

	apptest "fullstack-testing"

	"luna-dashboard/app/http/controllers"
)

// Every address that names a project says what it needs of it, and the
// table names no address that is not there.
func TestEveryProjectRouteSaysWhatItNeeds(t *testing.T) {
	app := newApp(t)
	routes := map[string]bool{}
	for _, r := range app.Router.Routes() {
		if !strings.Contains(r.Path, "{app}") || strings.HasPrefix(r.Path, "/admin/") { // Luna Admin has its own guard
			continue
		}
		key := strings.TrimSpace(r.Method + " " + r.Path)
		routes[key] = true
		if _, ok := controllers.Needs[key]; !ok {
			t.Errorf("the route %q is not in controllers.Needs: say which section and level it needs", key)
		}
	}
	for key := range controllers.Needs {
		if !routes[key] {
			t.Errorf("controllers.Needs names %q, which is not a route", key)
		}
	}
}

// A project shared with someone opens to them what their role says, and
// nothing else.
func TestSharing(t *testing.T) {
	fp := newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	eve := developer(t, apptest.New(t, app), "eve@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	tpl, owner, rec := "7c1f15c0-0000-4000-8000-000000000001", "0e3c3a52-0000-4000-8000-0000000000aa", "0e3c3a52-0000-4000-8000-0000000000ab"
	fp.templates[tpl] = map[string]any{"id": tpl, "name": "Product", "version": 1, "updated_at": "2026-11-11T10:00:00Z", "fields": []map[string]any{{"name": "title", "type": "text"}}}
	fp.pages = map[string][]map[string]any{shop: {
		{"id": owner, "name": "Goods", "slug": "/goods", "page_kind": "free", "status": "published", "updated_at": "2026-11-11T10:00:00Z"},
		{"id": rec, "name": "Grinder", "slug": "/goods/grinder", "data_of": owner, "status": "draft", "updated_at": "2026-11-11T10:00:00Z"},
	}}
	fp.entries[owner] = map[string]any{"id": owner, "template_id": tpl, "name": "Goods", "slug": "", "status": "published", "version": 1, "values": map[string]json.RawMessage{}}
	fp.entries[rec] = map[string]any{"id": rec, "template_id": tpl, "name": "Grinder", "slug": "", "status": "draft", "version": 1, "values": map[string]json.RawMessage{}}

	// Before sharing: someone else's project is not there.
	bob.Get(base + "/pages/entries/" + rec).AssertNotFound()
	bob.Get("/pages").AssertOK().AssertDontSee(">Goods<")

	// The owner shares it: a role, and Files by itself over the role.
	ann.Get(base+"/members").AssertOK().AssertSee("Share the project", "Content editor", "ann@example.com")
	ann.Post(base+"/members", url.Values{"email": {"not an email"}, "role": {"editor"}}).AssertUnprocessable().AssertSee("does not look like an email")
	ann.Post(base+"/members", url.Values{"email": {"ann@example.com"}, "role": {"editor"}}).AssertUnprocessable().AssertSee("the project&#39;s owner")
	ann.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"king"}}).AssertUnprocessable()
	ann.Post(base+"/members", url.Values{"email": {"Bob@Example.com"}, "role": {"editor"}, "level_files": {"manage"}}).AssertRedirect(base + "/members?saved=saved")
	ann.Get(base+"/members").AssertSee("bob@example.com", "Content editor")

	// Bob: the project is in his lists and picker, marked as shared; the
	// sidebar has the sections he has.
	r := bob.Get("/pages").AssertOK().AssertSee(">Goods<", "Shared with you")
	bob.Get(base+"/pages/entries?page="+owner).AssertOK().AssertSee(">Grinder<", "the page itself")
	// He is offered only what his role has: no new page, no moving, no
	// deleting of designs; the fields are there to read; a page is added.
	r.AssertSee(`href="`+base+`/fields/`+tpl+`"`, `href="`+base+`/pages/entries?page=`+owner+`&amp;add=1"`, `href="`+base+`/pages?open=`+owner+`"`).
		AssertDontSee(`data-dialog="new-page"`, `action="`+base+`/pages/order"`, `action="/bulk/templates" data-confirm`)
	ann.Get("/pages").AssertSee(`data-dialog="new-page"`, `action="`+base+`/pages/order"`, `action="/bulk/templates" data-confirm`)
	bob.Get(base+"/pages/entries?page="+owner).AssertSee(`id="add-record"`).AssertDontSee(`action="/bulk/pages" data-confirm`, `id="list-bulk"`)
	bob.Get(base+"/pages/entries/"+rec).AssertSee("Save draft").AssertDontSee("Save and publish", "Delete the page")
	ann.Get(base+"/pages/entries/"+rec).AssertSee("Save draft", "Save and publish", "Delete the page")
	bob.Get(base + "/fields/" + tpl).AssertSee("You can look, not change").AssertDontSee("Delete the template")
	for _, gone := range []string{`href="/scripts"`, `href="/messages"`, `href="/vault"`, `href="/users"`} {
		if strings.Contains(r.Body.String(), gone) {
			t.Errorf("the sidebar of a content editor has %s", gone)
		}
	}
	r.AssertSee(`href="/pages"`, `href="/files"`).AssertDontSee(`href="/templates"`, `href="/fields"`)
	bob.Get("/scripts").AssertOK().AssertDontSee(`<option value="` + shop + `"`)

	// Pages at "edit": open and save, not publish, not delete.
	form := base + "/pages/entries/" + rec
	bob.Get(form).AssertOK().AssertSee("Grinder")
	bob.Post(form, url.Values{"version": {"1"}, "name": {"Grinder 2"}, "v.title": {"Burr"}}).AssertRedirect(form + "?saved=draft")
	bob.Post(form+"/publish", url.Values{"version": {"2"}, "name": {"Grinder 2"}}).AssertNotFound()
	bob.Post(form+"/delete", url.Values{}).AssertNotFound()
	bob.Post("/bulk/pages", url.Values{"action": {"delete"}, "item": {shop + "|" + rec}}).AssertRedirect("/pages?saved=bulk-0-1")
	bob.Post("/bulk/pages", url.Values{"action": {"publish"}, "item": {shop + "|" + rec}}).AssertRedirect("/pages?saved=bulk-0-1")
	if len(fp.pages[shop]) != 2 || fp.pages[shop][1]["status"] != "draft" {
		t.Fatalf("a content editor published or deleted: %v", fp.pages[shop])
	}
	// Templates at "view": the editor opens, reads pass, writes do not.
	bob.Get(base + "/pages").AssertOK()
	bob.GetJSON(base + "/pages/api/editor/pages").AssertOK()
	// A refused call tells a member what it lacked (the editor's status line); the page has a note.
	bob.PutJSON(base+"/pages/api/editor/pages/"+owner, map[string]any{"name": "Hacked"}).AssertNotFound().AssertHeader("X-Luna-Denied", "edit")
	bob.Get(base+"/pages").AssertOK().AssertSee(`id="luna-role-note"`, "View only: what you change here is not saved.")
	ann.Get(base + "/pages").AssertOK().AssertDontSee(`id="luna-role-note"`)
	bob.Delete(base + "/pages/api/editor/pages/" + owner).AssertNotFound()
	bob.Post(base+"/pages/order", url.Values{"id": {rec}, "dir": {"up"}}).AssertNotFound()
	// The data through the editor's API follows Pages ("edit"): saving an
	// entry passes, deleting it does not; the fields (Custom Fields, "view") are read only.
	bob.PutJSON(base+"/pages/api/content/entries/"+rec, map[string]any{"name": "Grinder 3", "values": map[string]any{}}).AssertOK()
	bob.Delete(base + "/pages/api/content/entries/" + rec).AssertNotFound()
	bob.PutJSON(base+"/pages/api/content/templates/"+tpl, map[string]any{"name": "X", "fields": []any{}}).AssertNotFound()
	bob.Get(base + "/fields/" + tpl).AssertOK()
	bob.Post(base+"/fields/"+tpl, url.Values{"name": {"X"}, "fields": {"[]"}}).AssertNotFound()
	// What his role does not have at all.
	for _, path := range []string{base, base + "/site", base + "/members", base + "/messages", base + "/users", base + "/keys/new"} {
		bob.Get(path).AssertNotFound()
	}
	bob.Post(base+"/members", url.Values{"email": {"eve@example.com"}, "role": {"viewer"}}).AssertNotFound()
	bob.Post(base+"/delete", url.Values{}).AssertNotFound()
	bob.Post(base+"/site", url.Values{"name": {"Hacked"}}).AssertNotFound()
	// Someone the project is not shared with sees none of it.
	eve.Get(form).AssertNotFound()
	eve.GetJSON(base + "/pages/api/editor/pages").AssertNotFound()
	if h := eve.PutJSON(base+"/pages/api/editor/pages/"+owner, map[string]any{"name": "X"}).AssertNotFound().Header().Get("X-Luna-Denied"); h != "" {
		t.Fatalf("an outsider is told what a project needs: %q", h)
	}
	eve.Post("/bulk/pages", url.Values{"action": {"delete"}, "item": {shop + "|" + rec}}).AssertRedirect("/pages?saved=bulk-0-1")
	eve.Post(base+"/leave", url.Values{}).AssertNotFound()

	// An admin member manages members, but gives no more than they have and
	// does not touch the owner; a lesser manager cannot touch the admin.
	ann.Post(base+"/members", url.Values{"email": {"eve@example.com"}, "role": {"admin"}}).AssertRedirect(base + "/members?saved=saved")
	eve.Get(base+"/members").AssertOK().AssertSee("bob@example.com", "Leave the project")
	eve.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"publisher"}}).AssertRedirect(base + "/members?saved=saved")
	bob.Post(form+"/publish", url.Values{"version": {"3"}, "name": {"Grinder 3"}}).AssertRedirect(form + "?saved=published")
	eve.Post(base+"/delete", url.Values{}).AssertNotFound() // the owner's alone
	eve.Get(base + "/vault/x").AssertNotFound()             // the vault is not shared
	ann.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"viewer"}, "level_settings": {"manage"}}).AssertRedirect(base + "/members?saved=saved")
	bob.Get(base + "/members").AssertOK()
	bob.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"admin"}}).AssertUnprocessable().AssertSee("more than you have yourself")
	bob.Post(base+"/members", url.Values{"email": {"eve@example.com"}, "role": {"viewer"}}).AssertUnprocessable().AssertSee("has more than you")
	bob.Post(form, url.Values{"version": {"3"}, "name": {"Nope"}}).AssertNotFound() // a viewer does not save

	// Leaving, and being removed.
	bob.Post(base+"/leave", url.Values{}).AssertRedirect("/apps")
	bob.Get(form).AssertNotFound()
	bob.Get("/pages").AssertOK().AssertDontSee(">Grinder")
	// He is not among the members any more; the history remembers.
	ann.Get(base+"/members").AssertOK().AssertDontSee(`data-member="bob@example.com"`, `<span class="muted">bob@example.com</span>`).AssertSee("History", "left the project")
}

var inviteLink = regexp.MustCompile(`/invite/[A-Za-z0-9_-]+`)

// Someone without an account is invited by a letter: the link shows what
// is offered, and the membership is made when they sign in with that
// email and accept.
func TestInvitations(t *testing.T) {
	mail := newFakeMailAPI(t)
	newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	eve := developer(t, apptest.New(t, app), "eve@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop

	ann.Get(base + "/members")
	made := ann.Post(base+"/members", url.Values{"email": {"New@Example.com"}, "role": {"editor"}, "level_files": {"manage"}}).AssertOK().
		AssertSee(`id="invite-card"`, "The invitation for new@example.com", "A letter with this link is sent.", `<svg xmlns="http://www.w3.org/2000/svg"`, `id="invite-png"`).
		AssertHeader("Cache-Control", "no-store").AssertHeader("Referrer-Policy", "no-referrer")
	if len(mail.system) != 1 || mail.system[0]["to"].([]any)[0] != "new@example.com" || !strings.Contains(mail.system[0]["subject"].(string), "Shop") {
		t.Fatalf("the letter: %v", mail.system)
	}
	link := inviteLink.FindString(mail.system[0]["text"].(string))
	if link == "" {
		t.Fatalf("no link in %v", mail.system[0]["text"])
	}
	// The page shows the same link once, with its QR code, to pass on in a private message.
	if !strings.Contains(made.Body.String(), `value="http://localhost`+link+`"`) && !strings.Contains(made.Body.String(), link+`"`) {
		t.Fatalf("the card has another link than the letter's %s", link)
	}
	ann.Get(base+"/members?saved=invited").AssertOK().AssertSee("Invited, not joined yet", "new@example.com", "Content editor", "an invitation is sent by letter").
		AssertDontSee(strings.TrimPrefix(link, "/invite/")) // the link is the letter's alone

	// The link: what is offered, and the way in for a guest. It changes nothing.
	guest := apptest.New(t, app)
	guest.Get(link).AssertOK().AssertSee("An invitation to the project “Shop”", "new@example.com", "Content editor", "Files",
		`href="/login?redirect=`+url.QueryEscape(link)+`"`, `href="/register?redirect=`+url.QueryEscape(link)+`&amp;email=new%40example.com"`).
		AssertHeader("Cache-Control", "no-store").AssertDontSee("Join the project")
	guest.Post(link, nil).AssertStatus(401) // joining needs an account
	guest.Get("/invite/" + strings.Repeat("x", 43)).AssertNotFound().AssertSee("no longer works")
	// Another account cannot take it, even with the link.
	eve.Get(link).AssertOK().AssertSee("you are signed in as eve@example.com").AssertDontSee("Join the project")
	eve.Post(link, nil).AssertForbidden()
	eve.Get("/pages").AssertDontSee(">Shop<")

	// Registering from the link with the invited email comes back to it; joining makes the member.
	guest.Get("/register?redirect=" + url.QueryEscape(link) + "&email=new%40example.com").AssertOK().AssertSee(`value="new@example.com"`)
	guest.Post("/register?redirect="+url.QueryEscape(link), url.Values{"name": {"New"}, "email": {"new@example.com"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}}).
		AssertRedirect(link)
	guest.Get(link).AssertOK().AssertSee("Join the project")
	guest.Post(link, nil).AssertRedirect("/project?id=" + shop + "&back=%2Fpages")
	guest.Get("/pages").AssertOK().AssertSee("Shared with you")
	guest.Get(base + "/pages").AssertOK()
	guest.Get(base + "/members").AssertNotFound() // a content editor has no Settings
	ann.Get(base + "/members").AssertSee("new@example.com").AssertDontSee("Invited, not joined yet")
	// Used up.
	guest.Get(link).AssertNotFound()

	// Taking back, sending again (a new link; the old one dies), and no more than one has.
	ann.Post(base+"/members", url.Values{"email": {"later@example.com"}, "role": {"viewer"}}).AssertOK().AssertSee(`id="invite-card"`)
	first := inviteLink.FindString(mail.system[1]["text"].(string))
	ann.Post(base+"/members", url.Values{"email": {"later@example.com"}, "role": {"designer"}}).AssertOK().AssertSee(`id="invite-card"`)
	second := inviteLink.FindString(mail.system[2]["text"].(string))
	apptest.New(t, app).Get(first).AssertNotFound()
	apptest.New(t, app).Get(second).AssertOK().AssertSee("Designer")
	body := ann.Get(base + "/members").AssertOK().AssertSee("later@example.com").Body.String()
	id := regexp.MustCompile(`/members/invitations/(\d+)/resend`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal("no resend form")
	}
	ann.Post(base+"/members/invitations/"+id[1]+"/resend", nil).AssertOK().AssertSee(`id="invite-card"`, "A letter with this link is sent.")
	third := inviteLink.FindString(mail.system[3]["text"].(string))
	apptest.New(t, app).Get(second).AssertNotFound()
	apptest.New(t, app).Get(third).AssertOK()
	// A new link with its QR code alone: no letter goes out, the link is on the page only.
	quiet := ann.Post(base+"/members/invitations/"+id[1]+"/resend", url.Values{"quiet": {"1"}}).AssertOK().AssertSee(`id="invite-card"`, "No letter is sent", "<svg ")
	if len(mail.system) != 4 {
		t.Fatalf("a letter went out for a quiet link: %d", len(mail.system))
	}
	apptest.New(t, app).Get(third).AssertNotFound()
	third = inviteLink.FindString(quiet.Body.String())
	apptest.New(t, app).Get(third).AssertOK().AssertSee("later@example.com")
	guest.Post(base+"/members/invitations/"+id[1]+"/delete", nil).AssertNotFound() // not his to manage
	ann.Post(base+"/members/invitations/"+id[1]+"/delete", nil).AssertRedirect(base + "/members?saved=invitation-revoked")
	apptest.New(t, app).Get(third).AssertNotFound()
	ann.Post(base+"/members/invitations/999999/delete", nil).AssertNotFound()
}

// A team: its owners and admins have in its projects what a project's
// owner has, a plain member the role the team gives; a project is put
// into a team by its own owner.
func TestTeams(t *testing.T) {
	fp := newFakePages(t)
	fp.pages = map[string][]map[string]any{}
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	cat := developer(t, apptest.New(t, app), "cat@example.com")
	eve := developer(t, apptest.New(t, app), "eve@example.com")
	shop := createApp(t, ann, "Shop")
	bobs := createApp(t, bob, "Bobs")

	ann.Get("/settings").AssertOK().AssertSee(`href="/teams"`)
	ann.Get("/teams").AssertOK().AssertSee("You are in no team yet", `data-dialog="new-team"`)
	ann.Post("/teams", url.Values{"name": {"  "}}).AssertUnprocessable()
	loc := ann.Post("/teams", url.Values{"name": {"Studio"}}).AssertStatus(303).Header().Get("Location")
	team := strings.TrimPrefix(loc, "/teams/")
	if len(team) != 36 {
		t.Fatalf("the new team: %q", loc)
	}
	tp := "/teams/" + team
	ann.Get("/teams").AssertSee(">Studio<", "Owner")
	ann.Get(tp).AssertOK().AssertSee("Studio", "ann@example.com", "Put a project of yours into the team", `<option value="`+shop+`">Shop</option>`, "Delete the team")
	// Not there for someone who is not in it.
	bob.Get(tp).AssertNotFound()
	bob.Post(tp+"/members", url.Values{"email": {"bob@example.com"}, "role": {"owner"}}).AssertNotFound()

	// People: an admin and a member with a role in the team's projects.
	ann.Post(tp+"/members", url.Values{"email": {"not an email"}, "role": {"member"}, "project_role": {"editor"}}).AssertUnprocessable()
	ann.Post(tp+"/members", url.Values{"email": {"bob@example.com"}, "role": {"king"}}).AssertUnprocessable()
	ann.Post(tp+"/members", url.Values{"email": {"Bob@example.com"}, "role": {"admin"}}).AssertRedirect(tp + "?saved=saved")
	ann.Post(tp+"/members", url.Values{"email": {"cat@example.com"}, "role": {"member"}, "project_role": {"editor"}}).AssertRedirect(tp + "?saved=saved")
	ann.Get(tp).AssertSee("bob@example.com", "Team admin", "cat@example.com", "Content editor")

	// The team has no projects yet: nothing is shared.
	bob.Get("/apps/" + shop).AssertNotFound()
	cat.Get("/pages").AssertOK().AssertDontSee(">Shop<")
	// Only the project's owner puts it into a team, and only into one they run.
	bob.Post(tp+"/projects", url.Values{"project": {shop}}).AssertNotFound()
	cat.Post(tp+"/projects", url.Values{"project": {shop}}).AssertNotFound()
	ann.Post(tp+"/projects", url.Values{"project": {shop}}).AssertRedirect(tp + "?saved=project-added")
	ann.Get(tp+"?saved=project-added").AssertSee(">Shop<", "The project is in the team now.")
	// The admin has what the owner has; the member their role; an outsider nothing.
	bob.Get("/apps/" + shop).AssertOK()
	bob.Get("/apps/" + shop + "/members").AssertOK()
	bob.Get("/pages").AssertOK().AssertSee(">Shop<")
	cat.Get("/pages").AssertOK().AssertSee("Shop")
	cat.Get("/apps/" + shop + "/pages").AssertOK()
	cat.Get("/apps/" + shop).AssertNotFound() // a content editor has no Settings
	cat.Post("/apps/"+shop+"/pages/new", url.Values{"name": {"X"}}).AssertNotFound()
	eve.Get("/apps/" + shop + "/pages").AssertNotFound()
	// A membership of the project itself that gives more stands.
	ann.Get("/apps/" + shop + "/members")
	ann.Post("/apps/"+shop+"/members", url.Values{"email": {"cat@example.com"}, "role": {"designer"}}).AssertRedirect("/apps/" + shop + "/members?saved=saved")
	cat.Post("/apps/"+shop+"/pages/new", url.Values{"name": {"X"}}).AssertRedirect()

	// What an admin may and may not: plain members yes, owners and admins no.
	bob.Post(tp+"/members", url.Values{"email": {"eve@example.com"}, "role": {"member"}, "project_role": {"viewer"}}).AssertRedirect(tp + "?saved=saved")
	bob.Post(tp+"/members", url.Values{"email": {"eve@example.com"}, "role": {"admin"}}).AssertUnprocessable().AssertSee("Only an owner of the team makes owners and admins")
	bob.Post(tp+"/members", url.Values{"email": {"ann@example.com"}, "role": {"member"}, "project_role": {"viewer"}}).AssertUnprocessable()
	bob.Post(tp+"/delete", nil).AssertNotFound()
	cat.Post(tp+"/members", url.Values{"email": {"eve@example.com"}, "role": {"member"}, "project_role": {"admin"}}).AssertNotFound()
	cat.Post(tp, url.Values{"name": {"Hacked"}}).AssertNotFound()
	cat.Get(tp).AssertOK().AssertDontSee("Put a project of yours into the team", "Delete the team", `id="team-member-form"`)
	// The last owner stays; bob's own project goes in and he takes it out again.
	ann.Post(tp+"/leave", nil).AssertUnprocessable().AssertSee("keeps at least one owner")
	ann.Post(tp+"/members", url.Values{"email": {"ann@example.com"}, "role": {"member"}, "project_role": {"viewer"}}).AssertUnprocessable()
	bob.Post(tp+"/projects", url.Values{"project": {bobs}}).AssertRedirect(tp + "?saved=project-added")
	ann.Get("/apps/" + bobs).AssertOK()
	cat.Post(tp+"/projects/"+bobs+"/delete", nil).AssertNotFound()
	bob.Post(tp+"/projects/"+bobs+"/delete", nil).AssertRedirect(tp + "?saved=project-removed")
	ann.Get("/apps/" + bobs).AssertNotFound()

	// Leaving and removing take the team's word away.
	eve.Get("/apps/" + shop + "/pages").AssertOK()
	eve.Post(tp+"/leave", nil).AssertRedirect("/teams?saved=left")
	eve.Get("/apps/" + shop + "/pages").AssertNotFound()
	ann.Post(tp, url.Values{"name": {"Studio 2"}}).AssertRedirect(tp + "?saved=saved")
	// Deleting the team leaves the project its owner's.
	ann.Post(tp+"/delete", nil).AssertRedirect("/teams?saved=deleted")
	ann.Get("/apps/" + shop).AssertOK()
	bob.Get("/apps/" + shop).AssertNotFound()
	cat.Get("/apps/" + shop + "/pages").AssertOK() // her own membership of the project stays
	ann.Get(tp).AssertNotFound()
}

// Someone without an account is invited to a team by a letter, as to a
// project: the link shows what is offered, the membership is made when
// they sign in with that email and accept; an admin invites members only,
// and an invitation dies with its sender's right to give it.
func TestTeamInvitations(t *testing.T) {
	mail := newFakeMailAPI(t)
	newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	eve := developer(t, apptest.New(t, app), "eve@example.com")
	shop := createApp(t, ann, "Shop")

	ann.Get("/teams")
	ann.Post("/teams", url.Values{"name": {"Studio"}})
	tp := regexp.MustCompile(`/teams/[0-9a-f-]{36}`).FindString(ann.Get("/teams").AssertOK().Body.String())
	if tp == "" {
		t.Fatal("no team")
	}
	ann.Post(tp+"/projects", url.Values{"project": {shop}}).AssertRedirect(tp + "?saved=project-added")
	ann.Post(tp+"/members", url.Values{"email": {"bob@example.com"}, "role": {"admin"}}).AssertRedirect(tp + "?saved=saved")

	made := ann.Post(tp+"/members", url.Values{"email": {"New@Example.com"}, "role": {"member"}, "project_role": {"editor"}}).AssertOK().
		AssertSee(`id="invite-card"`, "The invitation for new@example.com", "A letter with this link is sent.", "<svg ", `data-name="luna-invite-Studio.png"`).
		AssertHeader("Cache-Control", "no-store").AssertHeader("Referrer-Policy", "no-referrer")
	if len(mail.system) != 1 || mail.system[0]["to"].([]any)[0] != "new@example.com" || !strings.Contains(mail.system[0]["subject"].(string), "Studio") {
		t.Fatalf("the letter: %v", mail.system)
	}
	link := inviteLink.FindString(mail.system[0]["text"].(string))
	if link == "" || !strings.Contains(made.Body.String(), link+`"`) {
		t.Fatalf("the card has another link than the letter's %q", link)
	}
	ann.Get(tp).AssertOK().AssertSee("Invited, not joined yet", "new@example.com", "Content editor").AssertDontSee(strings.TrimPrefix(link, "/invite/"))

	// The link: what is offered; it changes nothing, and another account cannot take it.
	guest := apptest.New(t, app)
	guest.Get(link).AssertOK().AssertSee("An invitation to the team “Studio”", "new@example.com", "Content editor",
		`href="/register?redirect=`+url.QueryEscape(link)+`&amp;email=new%40example.com"`).AssertHeader("Cache-Control", "no-store").AssertDontSee("Join the team")
	guest.Post(link, nil).AssertStatus(401)
	eve.Get(link).AssertOK().AssertSee("you are signed in as eve@example.com").AssertDontSee("Join the team")
	eve.Post(link, nil).AssertForbidden()
	eve.Get(tp).AssertNotFound()

	// Registering from the link and joining: the team's projects open with the role.
	guest.Get("/register?redirect=" + url.QueryEscape(link))
	guest.Post("/register?redirect="+url.QueryEscape(link), url.Values{"name": {"New"}, "email": {"new@example.com"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}}).
		AssertRedirect(link)
	guest.Get(link).AssertOK().AssertSee("Join the team")
	guest.Post(link, nil).AssertRedirect(tp)
	guest.Get(tp).AssertOK().AssertSee("Studio")
	guest.Get("/apps/" + shop + "/pages").AssertOK()
	guest.Get("/apps/" + shop + "/members").AssertNotFound()
	ann.Get(tp).AssertSee("new@example.com").AssertDontSee("Invited, not joined yet")
	guest.Get(link).AssertNotFound() // used up

	// An admin invites members only, and does not touch an owner's invitation.
	bob.Get(tp)
	bob.Post(tp+"/members", url.Values{"email": {"boss@example.com"}, "role": {"admin"}}).AssertUnprocessable()
	ann.Post(tp+"/members", url.Values{"email": {"boss@example.com"}, "role": {"admin"}}).AssertOK().AssertSee(`id="invite-card"`)
	boss := inviteLink.FindString(mail.system[1]["text"].(string))
	apptest.New(t, app).Get(boss).AssertOK().AssertSee("Team admin", "everything, as an owner")
	body := ann.Get(tp).Body.String()
	id := regexp.MustCompile(`/invitations/(\d+)/resend`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal("no resend form")
	}
	bob.Post(tp+"/invitations/"+id[1]+"/delete", nil).AssertUnprocessable()
	bob.Post(tp+"/invitations/"+id[1]+"/resend", nil).AssertUnprocessable()
	guest.Post(tp+"/invitations/"+id[1]+"/delete", nil).AssertNotFound() // a plain member manages nothing
	apptest.New(t, app).Get(boss).AssertOK()

	// A new link (the old one dies): by letter, and quietly with the QR code only.
	ann.Post(tp+"/invitations/"+id[1]+"/resend", nil).AssertOK().AssertSee(`id="invite-card"`, "A letter with this link is sent.")
	second := inviteLink.FindString(mail.system[2]["text"].(string))
	apptest.New(t, app).Get(boss).AssertNotFound()
	quiet := ann.Post(tp+"/invitations/"+id[1]+"/resend", url.Values{"quiet": {"1"}}).AssertOK().AssertSee(`id="invite-card"`, "No letter is sent")
	if len(mail.system) != 3 {
		t.Fatalf("a letter went out for a quiet link: %d", len(mail.system))
	}
	apptest.New(t, app).Get(second).AssertNotFound()
	third := inviteLink.FindString(quiet.Body.String())
	apptest.New(t, app).Get(third).AssertOK().AssertSee("boss@example.com")
	ann.Post(tp+"/invitations/"+id[1]+"/delete", nil).AssertRedirect(tp + "?saved=invitation-revoked")
	apptest.New(t, app).Get(third).AssertNotFound()
	ann.Post(tp+"/invitations/999999/delete", nil).AssertNotFound()

	// An invitation dies when its sender can no longer give it.
	bob.Post(tp+"/members", url.Values{"email": {"late@example.com"}, "role": {"member"}, "project_role": {"viewer"}}).AssertOK().AssertSee(`id="invite-card"`)
	late := inviteLink.FindString(mail.system[3]["text"].(string))
	apptest.New(t, app).Get(late).AssertOK().AssertSee("Viewer")
	bob.Post(tp+"/leave", nil).AssertRedirect("/teams?saved=left")
	apptest.New(t, app).Get(late).AssertNotFound()
}

// The owner hands the project over to one of its members and stays in it
// as an Admin; nobody else can, and not to a stranger.
func TestHandingOver(t *testing.T) {
	fp := newFakePages(t)
	fp.pages = map[string][]map[string]any{}
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	eve := developer(t, apptest.New(t, app), "eve@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	ann.Get(base+"/members").AssertOK().AssertSee("Hand the project over", "share it with the person first")
	ann.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"admin"}}).AssertRedirect(base + "/members?saved=saved")
	ann.Post(base+"/members", url.Values{"email": {"eve@example.com"}, "role": {"viewer"}}).AssertRedirect(base + "/members?saved=saved")
	body := ann.Get(base + "/members").AssertOK().AssertSee(`action="` + base + `/transfer"`).Body.String()
	m := regexp.MustCompile(`<option value="(\d+)">Dev — bob@example.com</option>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("bob is not offered as the new owner")
	}
	// An admin member is not the owner: no form, no handing over.
	bob.Get(base + "/members").AssertOK().AssertDontSee("Hand the project over")
	bob.Post(base+"/transfer", url.Values{"member": {m[1]}, "confirm": {"Shop"}}).AssertNotFound()
	// The name must be typed; the new owner must be a member.
	ann.Post(base+"/transfer", url.Values{"member": {m[1]}, "confirm": {"shop"}}).AssertUnprocessable().AssertSee("Type the project&#39;s name exactly")
	ann.Post(base+"/transfer", url.Values{"member": {"999999"}, "confirm": {"Shop"}}).AssertUnprocessable().AssertSee("Pick one of the project&#39;s members")
	ann.Post(base+"/transfer", url.Values{"member": {m[1]}, "confirm": {"Shop"}}).AssertRedirect(base + "/members?saved=handed")
	// Bob owns it now; Ann is an Admin member: she manages, but does not delete or hand over.
	bob.Get(base+"/members").AssertOK().AssertSee("Hand the project over", "ann@example.com", "Admin")
	ann.Get(base + "/members?saved=handed").AssertOK().AssertSee("The project is handed over").AssertDontSee(`action="` + base + `/transfer"`)
	ann.Get(base).AssertOK()
	ann.Post(base+"/delete", url.Values{}).AssertNotFound()
	ann.Post(base+"/transfer", url.Values{"member": {m[1]}, "confirm": {"Shop"}}).AssertNotFound()
	eve.Get(base + "/pages").AssertOK() // the other members keep what they had
	// The history says who did what.
	bob.Get(base+"/members").AssertOK().AssertSee("History", "gave bob@example.com the role “Admin”", "gave eve@example.com the role “Viewer”", "handed the project over to Dev (bob@example.com)")
	bob.Post(base+"/members/"+regexp.MustCompile(`/members/(\d+)/delete`).FindStringSubmatch(bob.Get(base + "/members").Body.String())[1]+"/delete", nil).AssertRedirect(base + "/members?saved=removed")
	bob.Get(base + "/members").AssertSee("from the project")
	eve.Get(base + "/members").AssertNotFound() // a viewer has no Settings: no history either
	bob.Post(base+"/delete", url.Values{}).AssertRedirect()
	ann.Get(base).AssertNotFound()
}

// A project with vaults is not handed over: their secrets are sealed with
// the owner's key.
func TestHandingOverWithVaults(t *testing.T) {
	fv := newFakeVault(t)
	fp := newFakePages(t)
	fp.pages = map[string][]map[string]any{}
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	developer(t, apptest.New(t, app), "bob@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	ann.Get(base + "/members")
	ann.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"admin"}}).AssertRedirect(base + "/members?saved=saved")
	m := regexp.MustCompile(`<option value="(\d+)">Dev — bob@example.com</option>`).FindStringSubmatch(ann.Get(base + "/members").Body.String())
	if m == nil {
		t.Fatal("bob is not offered")
	}
	ann.Post("/vault/setup", url.Values{"passphrase": {"correct horse battery"}, "passphrase_confirmation": {"correct horse battery"}}).AssertOK()
	ann.Post("/vault", url.Values{"project": {shop}, "name": {"Logins"}, "kind": {"sealed"}}).AssertStatus(303)
	ann.Post(base+"/transfer", url.Values{"member": {m[1]}, "confirm": {"Shop"}}).AssertUnprocessable().AssertSee("The project has vaults")
	for id := range fv.vaults {
		delete(fv.vaults, id)
	}
	ann.Post(base+"/transfer", url.Values{"member": {m[1]}, "confirm": {"Shop"}}).AssertRedirect(base + "/members?saved=handed")
}

// Pages narrowed to some pages: a member reaches the data, the records
// and the SEO of those pages only — in the list, the popup, a record's
// form, the bulk endpoint and the forwarded calls alike — and gives
// nobody more than that part.
func TestPagesNarrowedToSomePages(t *testing.T) {
	mail := newFakeMailAPI(t)
	fp := newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	cat := developer(t, apptest.New(t, app), "cat@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	tplA, tplB := "7c1f15c0-0000-4000-8000-000000000001", "7c1f15c0-0000-4000-8000-000000000002"
	blog, post := "0e3c3a52-0000-4000-8000-0000000000a1", "0e3c3a52-0000-4000-8000-0000000000a2"
	goods, grinder := "0e3c3a52-0000-4000-8000-0000000000b1", "0e3c3a52-0000-4000-8000-0000000000b2"
	about, loose := "0e3c3a52-0000-4000-8000-0000000000c1", "0e3c3a52-0000-4000-8000-0000000000d1"
	at := "2026-11-11T10:00:00Z"
	fp.templates[tplA] = map[string]any{"id": tplA, "name": "Article", "version": 1, "updated_at": at, "fields": []map[string]any{{"name": "title", "type": "text"}}}
	fp.templates[tplB] = map[string]any{"id": tplB, "name": "Product", "version": 1, "updated_at": at, "fields": []map[string]any{{"name": "title", "type": "text"}}}
	fp.pages = map[string][]map[string]any{shop: {
		{"id": blog, "name": "Blog", "slug": "/blog", "page_kind": "free", "status": "published", "updated_at": at},
		{"id": post, "name": "First post", "slug": "/blog/first", "data_of": blog, "status": "draft", "updated_at": at},
		{"id": goods, "name": "Goods", "slug": "/goods", "page_kind": "free", "status": "published", "updated_at": at},
		{"id": grinder, "name": "Grinder", "slug": "/goods/grinder", "data_of": goods, "status": "draft", "updated_at": at},
		{"id": about, "name": "About us", "slug": "/about", "page_kind": "free", "status": "published", "updated_at": at},
	}}
	entry := func(id, tpl, name string) {
		fp.entries[id] = map[string]any{"id": id, "template_id": tpl, "name": name, "slug": "", "status": "draft", "version": 1, "values": map[string]json.RawMessage{}}
	}
	entry(blog, tplA, "Blog")
	entry(post, tplA, "First post")
	entry(goods, tplB, "Goods")
	entry(grinder, tplB, "Grinder")
	entry(loose, tplB, "No page's entry")

	// The form offers the project's pages; a narrowing needs at least one real page.
	ann.Get(base+"/members").AssertOK().AssertSee(`name="narrow_pages"`, `name="only_pages" value="`+blog+`"`, `name="only_pages" value="`+about+`"`).
		AssertDontSee(`name="only_pages" value="` + post + `"`) // a record is not a page to pick
	share := func(who *apptest.Client, email, role string, only ...string) *apptest.Response {
		t.Helper()
		v := url.Values{"email": {email}, "role": {role}, "only_listed_pages": {"1"}}
		if len(only) > 0 {
			v["narrow_pages"], v["only_pages"] = []string{"1"}, only
		}
		who.Get(base + "/members")
		return who.Post(base+"/members", v)
	}
	ann.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"publisher"}, "only_listed_pages": {"1"}, "narrow_pages": {"1"}}).
		AssertUnprocessable().AssertSee("Tick at least one")
	share(ann, "bob@example.com", "publisher", post, "0e3c3a52-0000-4000-8000-0000000000ff").AssertUnprocessable() // a record and an unknown id are no pages
	share(ann, "bob@example.com", "publisher", blog).AssertRedirect(base + "/members?saved=saved")
	ann.Get(base+"/members").AssertSee(`class="lvl-part"`, "Only: Blog", `data-narrow-pages="`+blog+`"`)

	// The list: his pages only.
	bob.Get("/pages").AssertOK().AssertSee(">Blog<").AssertDontSee(">Goods<", ">About us<")
	bob.Get("/pages?q=Goods").AssertOK().AssertDontSee(">Goods<")
	// The popup of a page's records, a record, a page's own data and SEO.
	bob.Get(base + "/pages/entries?page=" + blog).AssertOK().AssertSee(">First post<")
	bob.Get(base + "/pages/entries?page=" + goods).AssertNotFound()
	bob.Get(base + "/pages/entries?page=" + about).AssertNotFound()
	bob.Get(base + "/pages/entries/" + post).AssertOK().AssertSee("First post")
	bob.Get(base + "/pages/entries/" + blog + "?only=seo").AssertOK()
	for _, id := range []string{grinder, goods, loose} {
		bob.Get(base + "/pages/entries/" + id).AssertNotFound()
		bob.Post(base+"/pages/entries/"+id, url.Values{"version": {"1"}, "name": {"Hacked"}}).AssertNotFound()
		bob.Post(base+"/pages/entries/"+id+"/publish", url.Values{"version": {"1"}, "name": {"Hacked"}}).AssertNotFound()
		bob.Post(base+"/pages/entries/"+id+"/delete", nil).AssertNotFound()
	}
	bob.Get(base + "/pages/entries/" + goods + "?only=seo").AssertNotFound()
	bob.Get(base + "/pages/entries/" + about + "?only=seo").AssertNotFound()
	bob.Post(base+"/pages/entries/"+about+"?only=seo", url.Values{"seo.title": {"Hacked"}}).AssertNotFound()
	// A new record: through his page only; a record is not moved to another page's fields.
	bob.Post(base+"/pages/entries", url.Values{"page": {goods}, "name": {"Mine"}}).AssertNotFound()
	bob.Post(base+"/pages/entries", url.Values{"template": {tplB}, "name": {"Mine"}}).AssertNotFound()
	bob.Post(base+"/pages/entries/"+post, url.Values{"version": {"1"}, "name": {"First post"}, "template": {tplB}}).AssertUnprocessable()
	if fp.entries[post]["template_id"] != tplA {
		t.Fatalf("the record was moved: %v", fp.entries[post])
	}
	if fp.entries[grinder]["name"] != "Grinder" || fp.entries[goods]["name"] != "Goods" || fp.entries[loose]["name"] != "No page's entry" {
		t.Fatalf("something outside was changed: %v", fp.entries)
	}
	bob.Post(base+"/pages/entries/"+post, url.Values{"version": {"1"}, "name": {"First post 2"}, "v.title": {"Hi"}}).AssertRedirect(base + "/pages/entries/" + post + "?saved=draft")

	// The bulk endpoint: his rows are done, the others are not.
	n := len(fp.pages[shop])
	bob.Post("/bulk/pages", url.Values{"action": {"publish"}, "item": {shop + "|" + grinder, shop + "|" + goods, shop + "|" + loose, shop + "|" + about}}).
		AssertRedirect("/pages?saved=bulk-0-4")
	bob.Post("/bulk/pages", url.Values{"action": {"publish"}, "item": {shop + "|" + post, shop + "|" + grinder}}).AssertRedirect("/pages?saved=bulk-1-1")
	if len(fp.pages[shop]) != n || fp.pages[shop][3]["status"] != "draft" {
		t.Fatalf("a row outside was published or deleted: %v", fp.pages[shop])
	}

	// The forwarded calls for the data cannot tell pages apart: none passes, and nothing is asked of luna-pages.
	calls := fp.count()
	bob.GetJSON(base+"/pages/api/content/entries").AssertNotFound().AssertHeader("X-Luna-Denied", "scope")
	bob.GetJSON(base + "/pages/api/content/entries/" + post).AssertNotFound()
	bob.PutJSON(base+"/pages/api/content/entries/"+grinder, map[string]any{"name": "Hacked", "values": map[string]any{}}).AssertNotFound()
	studio := apptest.New(t, app).WithToken(signInStudioAs(t, app, bob))
	studio.GetJSON("/studio/v1/apps/" + shop + "/pages/api/content/entries").AssertNotFound()
	if fp.count() != calls {
		t.Fatal("luna-pages was asked for the data by a narrowed member")
	}
	studio.GetJSON("/studio/v1/apps").AssertOK().AssertJSONPath("items.0.access.pages", "publish").AssertJSONPath("items.0.only.pages.0", blog)
	bob.GetJSON(base + "/pages/api/editor/pages").AssertOK() // the designs are another section (view)

	// Nobody gives more than their part: an admin of Settings with a part of Pages.
	ann.Get(base + "/members")
	ann.Post(base+"/members", url.Values{"email": {"bob@example.com"}, "role": {"publisher"}, "level_settings": {"manage"}, "only_listed_pages": {"1"}, "narrow_pages": {"1"}, "only_pages": {blog}}).
		AssertRedirect(base + "/members?saved=saved")
	bob.Get(base + "/members").AssertOK().AssertSee(`name="only_pages" value="` + blog + `"`).AssertDontSee(`name="only_pages" value="` + goods + `"`)
	share(bob, "cat@example.com", "editor").AssertUnprocessable().AssertSee("cannot give more than you have") // Pages whole
	share(bob, "cat@example.com", "editor", goods).AssertUnprocessable()                                      // another part: not a page he is offered
	share(bob, "cat@example.com", "editor", blog).AssertRedirect(base + "/members?saved=saved")               // his part
	cat.Get(base + "/pages/entries/" + post).AssertOK()
	cat.Get(base + "/pages/entries/" + grinder).AssertNotFound()
	// …nor widens an invitation, nor himself.
	share(bob, "new@example.com", "editor").AssertUnprocessable()
	share(bob, "bob@example.com", "publisher").AssertUnprocessable()

	// A form without the list (luna-pages away) keeps the narrowing of a member who is changed.
	ann.Post(base+"/members", url.Values{"email": {"cat@example.com"}, "role": {"publisher"}}).AssertRedirect(base + "/members?saved=saved")
	cat.Get(base + "/pages/entries/" + grinder).AssertNotFound()
	cat.Get(base + "/pages/entries/" + post).AssertOK().AssertSee("Save and publish")
	// Given whole again by the owner.
	share(ann, "cat@example.com", "publisher").AssertRedirect(base + "/members?saved=saved")
	cat.Get(base + "/pages/entries/" + grinder).AssertOK()
	cat.Get("/pages").AssertSee(">Goods<", ">About us<")

	// An invitation carries the narrowing.
	share(ann, "new@example.com", "editor", blog).AssertOK().AssertSee(`id="invite-card"`)
	ann.Get(base+"/members").AssertSee("Invited, not joined yet", "Only: Blog")
	link := inviteLink.FindString(mail.system[len(mail.system)-1]["text"].(string))
	guest := apptest.New(t, app)
	guest.Get("/register?redirect=" + url.QueryEscape(link))
	guest.Post("/register?redirect="+url.QueryEscape(link), url.Values{"name": {"New"}, "email": {"new@example.com"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}}).
		AssertRedirect(link)
	guest.Get(link)
	guest.Post(link, nil).AssertStatus(303)
	guest.Get(base + "/pages/entries/" + post).AssertOK()
	guest.Get(base + "/pages/entries/" + grinder).AssertNotFound()
	guest.Get("/pages").AssertSee(">Blog<").AssertDontSee(">Goods<")
}

// Files narrowed to some folders: a member reaches those folders with
// everything below — in the browser, a file's page, the list over
// projects, the bulk endpoint and the uploader's forwarded calls alike —
// and nothing above or beside them.
func TestFilesNarrowedToSomeFolders(t *testing.T) {
	mail := newFakeMailAPI(t)
	fs := newFakeFiles(t)
	newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	cat := developer(t, apptest.New(t, app), "cat@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	files := base + "/files"
	now := "2026-11-11T10:00:00Z"
	folder := func(name string, parent any) string {
		id := fs.id()
		fs.folders[id] = map[string]any{"id": id, "parent_id": parent, "name": name, "created_at": now, "updated_at": now}
		return id
	}
	file := func(name string, in any) string {
		id := fs.id()
		fs.files[id] = map[string]any{"id": id, "folder_id": in, "name": name, "mime": "text/plain", "size": int64(3), "visibility": "private", "status": "ready",
			"created_at": now, "updated_at": now, "version": 1, "content_at": now}
		fs.bytes[id] = []byte("abc")
		return id
	}
	docs, secret := folder("Docs", nil), folder("Secret", nil)
	sub := folder("Drafts", docs)
	inDocs, inSub, inSecret, atTop := file("guide.txt", docs), file("draft.txt", sub), file("payroll.txt", secret), file("top.txt", nil)

	// The form offers the folders by their paths.
	ann.Get(base+"/members").AssertOK().AssertSee(`name="narrow_files"`, `name="only_files" value="`+docs+`"`, "Docs / Drafts")
	share := func(who *apptest.Client, email, role string, more url.Values) *apptest.Response {
		t.Helper()
		v := url.Values{"email": {email}, "role": {role}, "only_listed_pages": {"1"}, "only_listed_files": {"1"}}
		for k, x := range more {
			v[k] = x
		}
		who.Get(base + "/members")
		return who.Post(base+"/members", v)
	}
	only := func(ids ...string) url.Values {
		return url.Values{"narrow_files": {"1"}, "only_files": ids, "level_files": {"manage"}}
	}
	share(ann, "bob@example.com", "editor", url.Values{"narrow_files": {"1"}}).AssertUnprocessable().AssertSee("Tick at least one")
	share(ann, "bob@example.com", "editor", only(inDocs)).AssertUnprocessable() // a file is no folder
	share(ann, "bob@example.com", "editor", only(docs)).AssertRedirect(base + "/members?saved=saved")
	ann.Get(base+"/members").AssertSee("Only: Docs", `data-narrow-files="`+docs+`"`)

	// The browser: his folder is his top level; what is above or beside is not there.
	bob.Get(files).AssertOK().AssertSee("Docs").AssertDontSee("Secret", "top.txt", "payroll.txt")
	bob.Get(files+"?folder="+docs).AssertOK().AssertSee("guide.txt", "Drafts")
	bob.Get(files + "?folder=" + sub).AssertOK().AssertSee("draft.txt")
	bob.Get(files + "?folder=" + secret).AssertNotFound()
	bob.Get(files+"?q=txt").AssertOK().AssertSee("guide.txt", "draft.txt").AssertDontSee("payroll.txt", "top.txt")
	bob.Get(files + "?view=table").AssertOK().AssertSee("Docs").AssertDontSee("Secret")
	// The list over the projects.
	bob.Get("/files?all=1").AssertOK().AssertSee("guide.txt", "draft.txt").AssertDontSee("payroll.txt", "top.txt")
	bob.Get("/files?q=payroll").AssertOK().AssertDontSee("payroll.txt")

	// A file: inside — everything his level has; outside — nothing.
	bob.Get(files + "/file/" + inDocs).AssertOK().AssertSee("guide.txt").AssertDontSee("Secret")
	bob.Get(files + "/file/" + inSub).AssertOK()
	for _, id := range []string{inSecret, atTop} {
		bob.Get(files + "/file/" + id).AssertNotFound()
		bob.Get(files + "/file/" + id + "/open").AssertNotFound()
		bob.Post(files+"/file/"+id, url.Values{"name": {"hacked.txt"}}).AssertNotFound()
		bob.Post(files+"/file/"+id+"/delete", nil).AssertNotFound()
		bob.Get(files + "/file/" + id + "/versions/1/open").AssertNotFound()
		bob.Post(files+"/file/"+id+"/versions/1/restore", nil).AssertNotFound()
		bob.Post(files+"/file/"+id+"/versions/1/delete", nil).AssertNotFound()
		body, ct := multipartBody(nil, map[string][]byte{"x.txt": []byte("x")})
		bob.Do("POST", files+"/file/"+id+"/replace", body, ct).AssertNotFound()
	}
	// Nothing is moved out of his folders, nor into another's.
	bob.Post(files+"/file/"+inDocs, url.Values{"move_to": {"root"}}).AssertNotFound()
	bob.Post(files+"/file/"+inDocs, url.Values{"move_to": {secret}}).AssertNotFound()
	bob.Post(files+"/file/"+inDocs, url.Values{"move_to": {sub}}).AssertStatus(303)
	if fs.files[inDocs]["folder_id"] != sub || fs.files[inSecret]["name"] != "payroll.txt" || fs.files[atTop]["name"] != "top.txt" {
		t.Fatalf("files: %v", fs.files)
	}

	// Folders: made, renamed, moved and deleted inside only.
	bob.Post(files+"/folders", url.Values{"name": {"Mine"}}).AssertNotFound() // at the top
	bob.Post(files+"/folders", url.Values{"name": {"Mine"}, "folder_id": {secret}}).AssertNotFound()
	bob.Post(files+"/folders", url.Values{"name": {"Mine"}, "folder_id": {docs}}).AssertStatus(303)
	bob.Post(files+"/folders/"+secret, url.Values{"name": {"Hacked"}}).AssertNotFound()
	bob.Post(files+"/folders/"+secret+"/delete", url.Values{"recursive": {"1"}}).AssertNotFound()
	bob.Post(files+"/folders/"+sub, url.Values{"move_to": {"root"}}).AssertNotFound()
	bob.Post(files+"/folders/"+sub, url.Values{"move_to": {secret}}).AssertNotFound()
	bob.Post(files+"/folders/"+sub, url.Values{"name": {"Drafts 2"}}).AssertStatus(303)
	if fs.folders[secret]["name"] != "Secret" || fs.folders[sub]["parent_id"] != docs || fs.folders[sub]["name"] != "Drafts 2" {
		t.Fatalf("folders: %v", fs.folders)
	}
	// Uploads by the form: into his folders only.
	body, ct := multipartBody(map[string]string{"folder_id": secret}, map[string][]byte{"in.txt": []byte("x")})
	bob.Do("POST", files+"/upload", body, ct).AssertNotFound()
	body, ct = multipartBody(nil, map[string][]byte{"in.txt": []byte("x")})
	bob.Do("POST", files+"/upload", body, ct).AssertNotFound()
	body, ct = multipartBody(map[string]string{"folder_id": docs}, map[string][]byte{"in.txt": []byte("x")})
	bob.Do("POST", files+"/upload", body, ct).AssertStatus(303)
	if fs.byName("in.txt")["folder_id"] != docs {
		t.Fatalf("uploaded to %v", fs.byName("in.txt"))
	}

	// The uploader's forwarded calls: only what names a folder or file of his.
	api := files + "/api"
	writes := func() int { // what reached luna-files to make or change something
		n := 0
		for _, c := range fs.calls {
			if c.Method != "GET" {
				n++
			}
		}
		return n
	}
	n := writes()
	denied := func(r *apptest.Response) {
		t.Helper()
		r.AssertNotFound().AssertHeader("X-Luna-Denied", "scope")
	}
	denied(bob.GetJSON(api + "/files"))
	denied(bob.GetJSON(api + "/files?all=1"))
	denied(bob.GetJSON(api + "/files?q=txt"))
	denied(bob.GetJSON(api + "/files?folder_id=" + secret))
	denied(bob.GetJSON(api + "/files?folder_id=" + docs + "&all=1"))
	denied(bob.GetJSON(api + "/folders"))
	denied(bob.PostJSON(api+"/uploads", map[string]any{"name": "big.mov", "size": 5000}))
	denied(bob.PostJSON(api+"/uploads", map[string]any{"name": "big.mov", "size": 5000, "folder_id": nil}))
	denied(bob.PostJSON(api+"/uploads", map[string]any{"name": "big.mov", "size": 5000, "folder_id": secret}))
	body, ct = multipartBody(map[string]string{"folder_id": docs}, map[string][]byte{"api.txt": []byte("x")})
	denied(bob.Do("POST", api+"/files", body, ct)) // a form's folder is inside its body
	before := len(fs.files)
	denied(bob.PostJSON(api+"/uploads", map[string]any{"name": "new.txt", "size": 5000, "replace_id": inSecret}))
	denied(bob.GetJSON(api + "/files/" + inSecret))
	denied(bob.GetJSON(api + "/files/" + inSecret + "/url"))
	denied(bob.PostJSON(api+"/files/"+atTop+"/complete", map[string]any{}))
	if len(fs.files) != before || writes() != n || fs.byName("api.txt") != nil {
		t.Fatalf("a refused call reached luna-files: %d writes, were %d", writes(), n)
	}
	bob.GetJSON(api + "/files?folder_id=" + docs).AssertOK()
	bob.GetJSON(api + "/files/" + inSub).AssertOK()
	bob.GetJSON(api + "/usage").AssertOK()
	bob.PostJSON(api+"/uploads", map[string]any{"name": "big.mov", "size": 5000, "folder_id": sub}).AssertCreated()
	if got := fs.last(); got.Method != "POST" || !strings.HasSuffix(got.Path, "/uploads") || !strings.Contains(got.Body, `"folder_id":"`+sub+`"`) {
		t.Fatalf("the reserved upload: %+v", got)
	}
	bob.PostJSON(api+"/uploads", map[string]any{"name": "new.txt", "size": 5000, "replace_id": inSub}).AssertCreated()
	// The studio follows the same rule.
	studio := apptest.New(t, app).WithToken(signInStudioAs(t, app, bob))
	studio.GetJSON("/studio/v1/apps/" + shop + "/files/api/files").AssertNotFound()
	studio.GetJSON("/studio/v1/apps/" + shop + "/files/api/files?folder_id=" + docs).AssertOK()

	// The bulk endpoint.
	bob.Post("/bulk/files", url.Values{"action": {"delete"}, "item": {shop + "|" + inSecret, shop + "|" + atTop}}).AssertRedirect("/files?saved=bulk-0-2")
	bob.Post("/bulk/files", url.Values{"action": {"delete"}, "item": {shop + "|" + inSub, shop + "|" + inSecret}}).AssertRedirect("/files?saved=bulk-1-1")
	if fs.files[inSecret] == nil || fs.files[atTop] == nil || fs.files[inSub] != nil {
		t.Fatal("the bulk delete took the wrong files")
	}

	// Nobody gives more than their part.
	share(ann, "bob@example.com", "editor", url.Values{"narrow_files": {"1"}, "only_files": {docs}, "level_files": {"manage"}, "level_settings": {"manage"}}).
		AssertRedirect(base + "/members?saved=saved")
	bob.Get(base + "/members").AssertSee(`name="only_files" value="` + docs + `"`).AssertDontSee(`name="only_files" value="` + secret + `"`)
	share(bob, "cat@example.com", "editor", nil).AssertUnprocessable()          // Files whole
	share(bob, "cat@example.com", "editor", only(secret)).AssertUnprocessable() // another part
	share(bob, "cat@example.com", "editor", url.Values{"narrow_files": {"1"}, "only_files": {docs}}).AssertRedirect(base + "/members?saved=saved")
	cat.Get(files + "/file/" + inDocs).AssertOK()
	cat.Get(files + "/file/" + inSecret).AssertNotFound()
	// A folder within his folder can be given by itself: it is offered, and is the other's top level.
	bob.Get(base+"/members").AssertSee(`name="only_files" value="`+sub+`"`, "Docs / Drafts 2")
	share(bob, "cat@example.com", "editor", url.Values{"narrow_files": {"1"}, "only_files": {sub}}).AssertRedirect(base + "/members?saved=saved")
	cat.Get(files).AssertOK().AssertSee("Drafts 2").AssertDontSee(">Docs<", "Secret")
	cat.Get(files + "?folder=" + sub).AssertOK().AssertSee("guide.txt")
	cat.Get(files + "?folder=" + docs).AssertNotFound()
	cat.Get(files + "/file/" + inDocs).AssertOK()                                   // moved into Drafts above
	cat.Get(files + "/file/" + fs.byName("in.txt")["id"].(string)).AssertNotFound() // in Docs itself
	bob.Get(base + "/members").AssertSee("Only: Docs / Drafts 2")                   // and he can still change what he gave
	// An invitation that offers a folder within the sender's folder is alive while the sender has it…
	share(bob, "new@example.com", "editor", url.Values{"narrow_files": {"1"}, "only_files": {sub}}).AssertOK().AssertSee(`id="invite-card"`)
	link := inviteLink.FindString(mail.system[len(mail.system)-1]["text"].(string))
	apptest.New(t, app).Get(link).AssertOK().AssertSee("new@example.com")
	// …and dies when the sender's folders no longer hold it.
	share(ann, "bob@example.com", "editor", url.Values{"narrow_files": {"1"}, "only_files": {secret}, "level_files": {"manage"}, "level_settings": {"manage"}}).
		AssertRedirect(base + "/members?saved=saved")
	apptest.New(t, app).Get(link).AssertNotFound()
	share(bob, "cat@example.com", "editor", url.Values{"narrow_files": {"1"}, "only_files": {sub}}).AssertUnprocessable() // no longer his to give or change

	// The owner sees everything, as before.
	ann.Get(files).AssertOK().AssertSee("Docs", "Secret", "top.txt")
}

// Forms narrowed to some forms: a member reaches those forms and what was
// sent through them — the list, the builder, the submissions, the export,
// the bulk endpoint and the forwarded calls alike — and makes no new form.
func TestFormsNarrowedToSomeForms(t *testing.T) {
	fm := newFakeForms(t)
	newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	cat := developer(t, apptest.New(t, app), "cat@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	form := func(id, name string) {
		fm.forms[id] = map[string]any{"id": id, "name": name, "version": 1.0, "fields": []any{map[string]any{"id": "a", "type": "email", "name": "email", "label": "Email"}}}
		fm.subs[id] = []map[string]any{{"id": "s-" + id, "form_id": id, "created_at": "2026-11-20T12:00:00Z", "data": map[string]any{"email": id + "@x.test"}, "meta": map[string]any{}}}
	}
	form("contact", "Contact us")
	form("jobs", "Job applications")
	fields := `[{"type":"email","label":"Email","name":"email"}]`

	ann.Get(base+"/members").AssertOK().AssertSee(`name="narrow_forms"`, `name="only_forms" value="contact"`, `name="only_forms" value="jobs"`)
	share := func(who *apptest.Client, email string, more url.Values) *apptest.Response {
		t.Helper()
		v := url.Values{"email": {email}, "role": {"designer"}, "only_listed_pages": {"1"}, "only_listed_files": {"1"}, "only_listed_forms": {"1"}}
		for k, x := range more {
			v[k] = x
		}
		who.Get(base + "/members")
		return who.Post(base+"/members", v)
	}
	only := func(ids ...string) url.Values { return url.Values{"narrow_forms": {"1"}, "only_forms": ids} }
	share(ann, "bob@example.com", only("nope")).AssertUnprocessable().AssertSee("Tick at least one")
	share(ann, "bob@example.com", only("contact")).AssertRedirect(base + "/members?saved=saved")
	ann.Get(base+"/members").AssertSee("Only: Contact us", `data-narrow-forms="contact"`)

	// The list, the builder, the submissions and their export: his form only.
	bob.Get("/forms").AssertOK().AssertSee("Contact us").AssertDontSee("Job applications")
	bob.Get("/forms?q=Job").AssertOK().AssertDontSee("Job applications")
	bob.Get(base + "/form/contact").AssertOK().AssertSee("Contact us")
	bob.Get(base + "/submissions/contact").AssertOK().AssertSee("contact@x.test")
	bob.Get(base + "/submissions/contact/export").AssertOK()
	bob.Get(base + "/form/jobs").AssertNotFound()
	bob.Get(base + "/submissions/jobs").AssertNotFound()
	bob.Get(base + "/submissions/jobs/export").AssertNotFound()
	bob.Post(base+"/form/jobs", url.Values{"name": {"Hacked"}, "fields": {fields}}).AssertNotFound()
	bob.Post(base+"/form/jobs/delete", nil).AssertNotFound()
	bob.Post(base+"/submissions/jobs/s-jobs/delete", nil).AssertNotFound()
	// A new form is not his to make.
	bob.Get(base + "/form/new").AssertNotFound()
	bob.Post(base+"/form", url.Values{"name": {"Mine"}, "fields": {fields}}).AssertNotFound()
	if len(fm.forms) != 2 || fm.forms["jobs"]["name"] != "Job applications" || len(fm.subs["jobs"]) != 1 {
		t.Fatalf("something outside was changed: %v %v", fm.forms, fm.subs)
	}
	bob.Post(base+"/form/contact", url.Values{"name": {"Contact"}, "fields": {fields}}).AssertStatus(303)
	bob.Post(base+"/submissions/contact/s-contact/delete", nil).AssertStatus(303)

	// The forwarded calls (the page editor's forms, the studio): by the form they name.
	api := base + "/forms/api"
	calls := len(fm.calls)
	denied := func(r *apptest.Response) {
		t.Helper()
		r.AssertNotFound().AssertHeader("X-Luna-Denied", "scope")
	}
	denied(bob.GetJSON(api + "/forms"))
	denied(bob.GetJSON(api + "/forms/jobs"))
	denied(bob.GetJSON(api + "/forms/jobs/submissions"))
	denied(bob.PutJSON(api+"/forms/jobs", map[string]any{"name": "Hacked"}))
	denied(bob.PutJSON(api+"/forms/brand-new", map[string]any{"name": "Mine"}))
	denied(bob.Delete(api + "/forms/jobs"))
	denied(bob.Delete(api + "/forms/jobs/submissions/s-jobs"))
	studio := apptest.New(t, app).WithToken(signInStudioAs(t, app, bob))
	denied(studio.GetJSON("/studio/v1/apps/" + shop + "/forms/api/forms"))
	denied(studio.PutJSON("/studio/v1/apps/"+shop+"/forms/api/forms/jobs", map[string]any{"name": "Hacked"}))
	if len(fm.calls) != calls {
		t.Fatalf("luna-forms was asked for refused calls: %v", fm.calls[calls:])
	}
	bob.GetJSON(api + "/forms/contact").AssertOK()
	bob.GetJSON(api + "/info").AssertOK()
	studio.GetJSON("/studio/v1/apps/" + shop + "/forms/api/forms/contact").AssertOK()
	studio.GetJSON("/studio/v1/apps").AssertOK().AssertJSONPath("items.0.access.forms", "manage")

	// The bulk endpoint.
	bob.Post("/bulk/forms", url.Values{"action": {"delete"}, "item": {shop + "|jobs"}}).AssertRedirect("/forms?saved=bulk-0-1")
	if fm.forms["jobs"] == nil {
		t.Fatal("a form outside was deleted in bulk")
	}

	// Nobody gives more than their part.
	share(ann, "bob@example.com", url.Values{"narrow_forms": {"1"}, "only_forms": {"contact"}, "level_settings": {"manage"}}).AssertRedirect(base + "/members?saved=saved")
	bob.Get(base + "/members").AssertSee(`name="only_forms" value="contact"`).AssertDontSee(`name="only_forms" value="jobs"`)
	share(bob, "cat@example.com", nil).AssertUnprocessable()
	share(bob, "cat@example.com", only("jobs")).AssertUnprocessable()
	share(bob, "cat@example.com", only("contact")).AssertRedirect(base + "/members?saved=saved")
	cat.Get(base + "/submissions/jobs").AssertNotFound()
	cat.Get(base + "/form/contact").AssertOK()
	// The owner as before.
	ann.Get("/forms").AssertSee("Contact", "Job applications")
	ann.Get(base + "/form/new").AssertOK()
}

// Scripting narrowed to some scripts: a member reaches those scripts and
// their runs — the list, the editor, its settings, the runs, the bulk
// endpoint and the editor's forwarded calls alike — and makes no new one.
func TestScriptingNarrowedToSomeScripts(t *testing.T) {
	fs := newFakeScripts(t)
	newFakePages(t)
	app := newApp(t)
	ann := developer(t, apptest.New(t, app), "ann@example.com")
	bob := developer(t, apptest.New(t, app), "bob@example.com")
	cat := developer(t, apptest.New(t, app), "cat@example.com")
	shop := createApp(t, ann, "Shop")
	base := "/apps/" + shop
	make := func(name string) string {
		loc := ann.Post("/scripts", url.Values{"project": {shop}, "name": {name}}).AssertRedirect().Header().Get("Location")
		return loc[strings.LastIndex(loc, "/")+1:]
	}
	ann.Get("/scripts")
	orders, payroll := make("Orders"), make("Payroll")

	ann.Get(base+"/members").AssertOK().AssertSee(`name="narrow_scripts"`, `name="only_scripts" value="`+orders+`"`, `name="only_scripts" value="`+payroll+`"`)
	share := func(who *apptest.Client, email string, more url.Values) *apptest.Response {
		t.Helper()
		v := url.Values{"email": {email}, "role": {"developer"}, "only_listed_pages": {"1"}, "only_listed_files": {"1"}, "only_listed_forms": {"1"}, "only_listed_scripts": {"1"}}
		for k, x := range more {
			v[k] = x
		}
		who.Get(base + "/members")
		return who.Post(base+"/members", v)
	}
	only := func(ids ...string) url.Values { return url.Values{"narrow_scripts": {"1"}, "only_scripts": ids} }
	share(ann, "bob@example.com", only("cccccccc-0000-4000-8000-000000000099")).AssertUnprocessable().AssertSee("Tick at least one")
	share(ann, "bob@example.com", only(orders)).AssertRedirect(base + "/members?saved=saved")
	ann.Get(base+"/members").AssertSee("Only: Orders", `data-narrow-scripts="`+orders+`"`)

	// The list, the editor, the runs: his script only.
	bob.Get("/scripts").AssertOK().AssertSee("Orders").AssertDontSee("Payroll")
	bob.Get("/scripts?q=Pay").AssertOK().AssertDontSee("Payroll")
	bob.Get(base + "/scripts/" + orders).AssertOK()
	bob.Get(base + "/scripts/" + orders + "/runs").AssertOK()
	bob.Get(base + "/scripts/" + payroll).AssertNotFound()
	bob.Get(base + "/scripts/" + payroll + "/runs").AssertNotFound()
	bob.Post(base+"/scripts/"+payroll, url.Values{"name": {"Hacked"}, "version": {"1"}}).AssertNotFound()
	bob.Post(base+"/scripts/"+payroll+"/delete", nil).AssertNotFound()
	// A new script is not his to make.
	bob.Post("/scripts", url.Values{"project": {shop}, "name": {"Mine"}}).AssertUnprocessable().AssertSee("Choose a project.")
	if len(fs.scripts) != 2 || fs.scripts[payroll]["name"] != "Payroll" {
		t.Fatalf("something outside was changed: %v", fs.scripts)
	}

	// The editor's forwarded calls: by the script they name.
	api := base + "/scripts-api"
	calls := len(fs.calls)
	denied := func(r *apptest.Response) {
		t.Helper()
		r.AssertNotFound().AssertHeader("X-Luna-Denied", "scope")
	}
	denied(bob.GetJSON(api + "/" + payroll))
	denied(bob.PutJSON(api+"/"+payroll, map[string]any{"name": "Hacked"}))
	denied(bob.PostJSON(api+"/"+payroll+"/activate", map[string]any{}))
	denied(bob.PostJSON(api+"/"+payroll+"/test", map[string]any{}))
	denied(bob.PostJSON(api+"/"+payroll+"/runs", map[string]any{}))
	denied(bob.GetJSON(api + "/" + payroll + "/runs"))
	denied(bob.GetJSON(api + "/" + payroll + "/versions/1"))
	denied(bob.PostJSON(api+"/"+payroll+"/triggers/hook/token", map[string]any{}))
	if len(fs.calls) != calls {
		t.Fatalf("luna-scripts was asked for refused calls: %v", fs.calls[calls:])
	}
	bob.GetJSON(api + "/" + orders).AssertOK()
	bob.GetJSON(api + "/" + orders + "/runs").AssertOK()
	bob.PostJSON(api+"/"+orders+"/test", map[string]any{}).AssertOK()
	bob.GetJSON(api + "/catalogue").AssertOK()
	bob.GetJSON(api + "/secrets").AssertOK().AssertJSONPath("secrets.0.name", "Shop API")
	bob.GetJSON(api + "/forms").AssertOK().AssertJSONPath("forms.0.id", "contact")

	// The bulk endpoint.
	bob.Post("/bulk/scripts", url.Values{"action": {"delete"}, "item": {shop + "|" + payroll}}).AssertRedirect("/scripts?saved=bulk-0-1")
	if fs.scripts[payroll] == nil {
		t.Fatal("a script outside was deleted in bulk")
	}

	// Nobody gives more than their part.
	share(ann, "bob@example.com", url.Values{"narrow_scripts": {"1"}, "only_scripts": {orders}, "level_settings": {"manage"}}).AssertRedirect(base + "/members?saved=saved")
	bob.Get(base + "/members").AssertSee(`name="only_scripts" value="` + orders + `"`).AssertDontSee(`name="only_scripts" value="` + payroll + `"`)
	share(bob, "cat@example.com", url.Values{"level_settings": {"none"}}).AssertUnprocessable()
	share(bob, "cat@example.com", url.Values{"level_settings": {"none"}, "narrow_scripts": {"1"}, "only_scripts": {payroll}}).AssertUnprocessable()
	share(bob, "cat@example.com", url.Values{"level_settings": {"none"}, "narrow_scripts": {"1"}, "only_scripts": {orders}}).AssertRedirect(base + "/members?saved=saved")
	cat.Get(base + "/scripts/" + payroll).AssertNotFound()
	cat.Get(base + "/scripts/" + orders).AssertOK()
	// The owner as before.
	ann.Get("/scripts").AssertSee("Orders", "Payroll")
	ann.Post("/scripts", url.Values{"project": {shop}, "name": {"Third"}}).AssertRedirect()
}
