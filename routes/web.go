// Package routes registers the application's routes.
package routes

import (
	"time"

	"fullstack"
	auth "fullstack-passport"
	"fullstack/web"

	"luna-dashboard/app/fontsproxy"
	"luna-dashboard/app/http/controllers"
	"luna-dashboard/app/locale"
	"luna-dashboard/app/sessions"
)

// Web registers the pages: the session cookie identifies the user (a
// refresh token starts the next session, see sessions.Keeper) and forms
// carry the CSRF token.
func Web(app *fullstack.App, au *auth.Auth, keeper *sessions.Keeper) {
	home := controllers.Home{App: app}
	login := controllers.Auth{App: app, Auth: au, Keeper: keeper}
	ap := controllers.Apps{App: app}
	us := controllers.Users{App: app}
	pg := controllers.Pages{App: app}
	cf := controllers.Fields{App: app}
	mb := controllers.Members{App: app}
	ss := controllers.SiteSettings{App: app}
	fl := controllers.Files{App: app}
	fm := controllers.Forms{App: app}
	st := controllers.Studio{App: app}
	ls := controllers.Lists{App: app, Keeper: keeper}
	site := controllers.Site{App: app}
	vt := controllers.Vault{App: app}
	sc := controllers.Scripts{App: app}
	// For crawlers and language models: public, no session.
	app.Router.Get("/robots.txt", site.Robots).Name("robots")
	app.Router.Get("/sitemap.xml", site.Sitemap).Name("sitemap")
	app.Router.Get("/llms.txt", site.LLMs).Name("llms")
	app.Router.Get("/llms-full.txt", site.LLMsFull).Name("llms.full")
	app.Router.Get("/llm.txt", controllers.Redirect("/llms.txt"))
	app.Router.Get("/llm-full.txt", controllers.Redirect("/llms-full.txt"))
	ad := controllers.Admin{App: app}
	// The page editor's bundle: public, cached by hash.
	app.Router.Get("/assets/editor/{file}", controllers.EditorAsset).Name("assets.editor")
	// The script editor's bundle (blueprintsjs): public, cached by hash.
	app.Router.Get("/assets/scripting/{file}", controllers.ScriptingAsset).Name("assets.scripting")
	app.Router.Get("/assets/site/{file}", controllers.SiteAsset).Name("assets.site")
	// The font catalogues for the editor's grapesjs-fonts (their APIs send
	// no CORS headers); public: the plugin fetches without cookies, and
	// the proxy only serves four fixed catalogues from a day's cache.
	fonts := fontsproxy.New()
	app.Router.Get("/editor/fonts/{path...}", func(c *web.Ctx) error { fonts.ServeHTTP(c.W, c.R); return nil }).Name("editor.fonts")
	// luna-studio (an editor on the developer's computer): it exchanges a
	// code for a token here (OAuth 2.0 code + PKCE, see app/studio), then
	// calls /studio/v1 with the token instead of a session: the site
	// editor's and the files' API of the developer's applications.
	app.Router.Post("/studio/token", st.Token, au.Throttle(30, time.Minute)).Name("studio.token")
	app.Router.Post("/studio/revoke", st.Revoke, st.Bearer())
	app.Router.Group("/studio/v1", func(r *web.Router) {
		r.Get("/me", st.Me)
		r.Get("/apps", st.Apps)
		r.Any("/apps/{app}/pages/api/{path...}", pg.API)
		r.Any("/apps/{app}/files/api/{path...}", fl.API)
		r.Any("/apps/{app}/forms/api/{path...}", fm.API)
	}, st.Bearer())
	// Luna Admin (the administrators' desktop app): it signs in like the
	// studio, with its own client and tokens (see app/admin), then calls
	// /admin/v1 with the token: every developer and project. Only accounts
	// with users.is_admin get a token, and each call checks the right again.
	app.Router.Post("/admin/token", ad.Token, au.Throttle(30, time.Minute)).Name("admin.token")
	app.Router.Post("/admin/revoke", ad.Revoke, ad.Bearer())
	app.Router.Group("/admin/v1", func(r *web.Router) {
		r.Get("/me", ad.Me)
		r.Get("/overview", ad.Overview)
		r.Get("/developers", ad.Developers)
		r.Get("/developers/{developer}", ad.Developer)
		r.Post("/developers/{developer}/block", ad.Block)
		r.Post("/developers/{developer}/unblock", ad.Unblock)
		r.Post("/developers/{developer}/admin", ad.SetAdmin)
		r.Post("/developers/{developer}/signout", ad.SignOut)
		r.Post("/developers/{developer}/delete", ad.DeleteDeveloper)
		// "Sign in as": a code for the app's window, and the window's end.
		r.Post("/developers/{developer}/enter", ad.Enter)
		r.Post("/entries/{entry}/end", ad.Leave)
		r.Get("/projects", ad.Projects)
		r.Get("/projects/{app}", ad.Project)
		r.Get("/projects/{app}/usage", ad.Usage)
		r.Post("/projects/{app}/delete", ad.DeleteProject)
		r.Post("/projects/{app}/keys/{key}/revoke", ad.RevokeKey)
		r.Get("/projects/{app}/users", ad.Users)
		r.Get("/projects/{app}/users/{user}", ad.User)
		r.Post("/projects/{app}/users/{user}/delete", ad.DeleteUser)
		r.Get("/audit", ad.Audit)
	}, ad.Bearer())
	app.Router.Post("/admin/enter", ad.Entrance(au), au.Throttle(30, time.Minute)).Name("admin.enter")
	app.Router.Group("/", func(r *web.Router) {
		r.Use(keeper.Renew(), au.Web(), au.CSRF(), ad.Entered(au))
		// The public site: the landing page, the guides, the terms, the
		// privacy policy. The address says the language: "/…" is always
		// English, "/ru/…" Russian, "/ua/…" Ukrainian.
		r.Get("/", controllers.In(locale.EN, home.Index)).Name("home")
		r.Get("/docs", controllers.In(locale.EN, site.Docs)).Name("docs")
		r.Get("/docs/{slug}", controllers.In(locale.EN, site.Doc)).Name("docs.show")
		r.Get("/terms", controllers.In(locale.EN, site.Legal("terms"))).Name("terms")
		r.Get("/privacy", controllers.In(locale.EN, site.Legal("privacy"))).Name("privacy")
		r.Get("/policy", controllers.Redirect("/privacy"))
		for _, l := range locale.All {
			p := l.Prefix()
			if p == "" {
				continue
			}
			r.Get(p, controllers.Redirect(p+"/"))
			r.Get(p+"/", controllers.In(l, home.Index))
			r.Get(p+"/docs", controllers.In(l, site.Docs))
			r.Get(p+"/docs/{slug}", controllers.In(l, site.Doc))
			r.Get(p+"/terms", controllers.In(l, site.Legal("terms")))
			r.Get(p+"/privacy", controllers.In(l, site.Legal("privacy")))
			r.Get(p+"/policy", controllers.Redirect(p+"/privacy"))
		}
		r.Get("/dashboard", home.Dashboard, au.Require()).Name("dashboard")
		r.Get("/prefs", controllers.Prefs).Name("prefs")
		// The sidebar's project (a cookie; "" = all projects).
		r.Get("/project", controllers.SelectProject, au.Require()).Name("project")

		// The sidebar's sections: tables over one project or all of them.
		// Pages: the data of the pages (entries), edited in forms here;
		// Templates: the designs, in the page editor (luna-studio); Forms:
		// what visitors sent through the sites' forms.
		r.Get("/pages", ls.Pages, au.Require()).Name("pages")
		r.Get("/templates", ls.Merged, au.Require()).Name("templates")
		// Custom Fields: the templates of the data (their fields), made here
		// without the page editor.
		r.Get("/fields", ls.Merged, au.Require()).Name("fields")
		// What is done to the ticked rows of a list (and a row's quick delete).
		r.Post("/bulk/{list}", ls.Bulk, au.Require()).Name("bulk")
		r.Get("/forms", ls.Forms, au.Require()).Name("forms")
		r.Get("/submissions", controllers.OldSubmissions, au.Require()).Name("submissions")
		// Scripting (luna-scripts): the scripts of every project; a new
		// one opens in the script editor under /apps.
		r.Get("/scripts", sc.Index, au.Require()).Name("scripts")
		r.Post("/scripts", sc.Create, au.Require())
		// Messages: the mail of the developer's projects (the mail
		// container's API, app/mailapi).
		ms := controllers.Messages{App: app}
		r.Get("/messages", ms.Index, au.Require()).Name("messages")
		r.Get("/messages/dns", ms.DNS, au.Require()).Name("messages.dns")
		r.Get("/apps/{app}/messages", ms.Folder, au.Require())
		r.Get("/apps/{app}/messages/write", ms.Write, au.Require())
		r.Post("/apps/{app}/messages/send", ms.Send, au.Require())
		r.Post("/apps/{app}/messages/empty", ms.Empty, au.Require())
		r.Post("/apps/{app}/messages/bulk", ms.Bulk, au.Require())
		r.Get("/apps/{app}/messages/{folder}/{uid}", ms.Show, au.Require())
		r.Get("/apps/{app}/messages/{folder}/{uid}/html", ms.HTML, au.Require())
		r.Get("/apps/{app}/messages/{folder}/{uid}/raw", ms.File, au.Require())
		r.Get("/apps/{app}/messages/{folder}/{uid}/files/{n}", ms.File, au.Require())
		r.Post("/apps/{app}/messages/{folder}/{uid}/files/{n}/save", ms.SaveFile, au.Require())
		r.Post("/apps/{app}/messages/{folder}/{uid}/do", ms.Do, au.Require())

		// The developer's queue in luna-jobs: what waits, runs and ended.
		jb := controllers.Jobs{App: app}
		r.Get("/scripts/queue", jb.Index, au.Require()).Name("scripts.queue")
		r.Post("/scripts/queue/{job}/cancel", jb.Cancel, au.Require())
		r.Post("/scripts/queue/{job}/retry", jb.Retry, au.Require())
		r.Get("/files", ls.Files, au.Require()).Name("files")
		r.Get("/users", ls.Users, au.Require()).Name("users")
		r.Get("/settings", ls.Settings, au.Require()).Name("settings")

		// The vault (luna-vault): the developer's passphrase and the vaults
		// of their projects. A project's vaults and secrets are under /apps.
		r.Get("/vault", vt.Index, au.Require()).Name("vault")
		r.Post("/vault", vt.CreateVault, au.Require())
		r.Get("/vault/setup", vt.Setup, au.Require()).Name("vault.setup")
		r.Post("/vault/setup", vt.DoSetup, au.Require())
		r.Get("/vault/unlock", vt.ShowUnlock, au.Require()).Name("vault.unlock")
		r.Post("/vault/unlock", vt.Unlock, au.Require(), au.Throttle(10, time.Minute))
		r.Post("/vault/lock", vt.Lock, au.Require())
		r.Get("/vault/passphrase", vt.ShowPassphrase, au.Require()).Name("vault.passphrase")
		r.Post("/vault/passphrase", vt.ChangePassphrase, au.Require(), au.Throttle(10, time.Minute))
		r.Get("/vault/recover", vt.ShowRecover, au.Require()).Name("vault.recover")
		r.Post("/vault/recover", vt.Recover, au.Require(), au.Throttle(5, time.Minute))
		r.Post("/vault/recovery-code", vt.NewRecoveryCode, au.Require())
		r.Get("/vault/activity", vt.Activity, au.Require()).Name("vault.activity")
		r.Post("/settings/profile", ls.UpdateProfile, au.Require())

		// Teams: the ones a person is in.
		tm := controllers.Teams{App: app}
		r.Get("/teams", tm.Index, au.Require()).Name("teams")
		r.Post("/teams", tm.Create, au.Require())
		r.Get("/teams/{team}", tm.Show, au.Require()).Name("teams.show")
		r.Post("/teams/{team}", tm.Rename, au.Require())
		r.Post("/teams/{team}/delete", tm.Delete, au.Require())
		r.Post("/teams/{team}/leave", tm.Leave, au.Require())
		r.Post("/teams/{team}/members", tm.SaveMember, au.Require())
		r.Post("/teams/{team}/members/{member}/delete", tm.RemoveMember, au.Require())
		r.Post("/teams/{team}/invitations/{invitation}/delete", tm.RevokeInvitation, au.Require())
		r.Post("/teams/{team}/invitations/{invitation}/resend", tm.ResendInvitation, au.Require(), au.Throttle(10, time.Minute))
		r.Post("/teams/{team}/projects", tm.AddProject, au.Require())
		r.Post("/teams/{team}/projects/{project}/delete", tm.RemoveProject, au.Require())

		// An invitation's link: anyone may look, joining needs an account.
		iv := controllers.Invites{App: app}
		r.Get("/invite/{token}", iv.Show, au.Throttle(30, time.Minute)).Name("invite")
		r.Post("/invite/{token}", iv.Accept, au.Require(), au.Throttle(10, time.Minute))

		r.Get("/login", login.ShowLogin, au.Guest()).Name("login")
		r.Post("/login", login.Login, au.Guest(), au.Throttle(5, time.Minute))
		r.Get("/register", login.ShowRegister, au.Guest()).Name("register")
		r.Post("/register", login.Register, au.Guest())
		// A new password by a link sent to the account's email.
		r.Get("/password/forgot", login.ShowForgot, au.Guest()).Name("password.forgot")
		r.Post("/password/forgot", login.Forgot, au.Guest(), au.Throttle(5, time.Minute))
		r.Get("/password/reset/{token}", login.ShowReset).Name("password.reset")
		r.Post("/password/reset/{token}", login.Reset, au.Throttle(10, time.Minute))
		r.Post("/logout", login.Logout, au.Require()).Name("logout")

		// Signing luna-studio in (the developer allows it) and the list of
		// signed-in studios.
		r.Get("/studio/authorize", st.Authorize, au.Require()).Name("studio.authorize")
		r.Post("/studio/authorize", st.Authorize, au.Require())
		r.Get("/studio/tokens", st.Tokens, au.Require()).Name("studio.tokens")
		r.Post("/studio/tokens/{token}/revoke", st.RevokeToken, au.Require())

		// Signing Luna Admin in (an administrator allows it).
		r.Get("/admin/authorize", ad.Authorize, au.Require()).Name("admin.authorize")
		r.Post("/admin/authorize", ad.Authorize, au.Require())

		// Applications and their API keys; another developer's are 404s.
		// HTML forms only send GET and POST, so changes are POSTs.
		r.Group("/apps", func(r *web.Router) {
			r.Get("", ap.Index).Name("apps")
			r.Post("", ap.Create)
			r.Get("/{app}", ap.Show).Name("apps.show")
			r.Post("/{app}", ap.Update)
			r.Post("/{app}/delete", ap.Delete)
			r.Get("/{app}/keys/new", ap.NewKey).Name("apps.keys.new")
			r.Post("/{app}/keys", ap.CreateKey)
			r.Post("/{app}/keys/{key}/regenerate", ap.Regenerate)
			r.Post("/{app}/keys/{key}/revoke", ap.Revoke)

			// The application's users and its data about them (luna-auth).
			r.Get("/{app}/users", us.Index).Name("apps.users")
			r.Post("/{app}/users", us.Create)
			r.Get("/{app}/users/{user}", us.Show).Name("apps.users.show")
			r.Post("/{app}/users/{user}", us.Update)
			r.Post("/{app}/users/{user}/delete", us.Delete)
			r.Post("/{app}/users/{user}/data", us.SetData)
			r.Post("/{app}/users/{user}/data/{key}/delete", us.DeleteData)

			// The application's site (luna-pages): the editor, which talks
			// to luna-pages through api/ (session + CSRF header), previews,
			// and quick forms for entries.
			r.Get("/{app}/pages", pg.Editor).Name("apps.pages")
			r.Any("/{app}/pages/api/{path...}", pg.API)
			r.Get("/{app}/pages/preview", pg.Preview).Name("apps.pages.preview")
			r.Post("/{app}/pages/order", pg.Order)
			r.Post("/{app}/pages/new", pg.CreatePage)
			r.Get("/{app}/pages/entries", pg.Entries).Name("apps.pages.entries")
			r.Post("/{app}/pages/entries", pg.CreateEntry)
			r.Get("/{app}/pages/entries/{entry}", pg.Entry).Name("apps.pages.entry")
			r.Post("/{app}/pages/entries/{entry}", pg.SaveEntry)
			r.Post("/{app}/pages/entries/{entry}/publish", pg.PublishEntry)
			r.Post("/{app}/pages/entries/{entry}/delete", pg.DeleteEntry)

			// Who the project is shared with, and what they may do in it.
			r.Get("/{app}/members", mb.Index).Name("apps.members")
			r.Post("/{app}/members", mb.Save)
			r.Post("/{app}/members/{member}/delete", mb.Remove)
			r.Post("/{app}/transfer", mb.Transfer, au.Throttle(10, time.Minute))
			r.Post("/{app}/members/invitations/{invitation}/delete", mb.RevokeInvitation)
			r.Post("/{app}/members/invitations/{invitation}/resend", mb.ResendInvitation, au.Throttle(10, time.Minute))
			r.Post("/{app}/leave", mb.Leave)

			// The site's name, address and SEO defaults (luna-pages' site settings).
			r.Get("/{app}/site", ss.Show).Name("apps.site")
			r.Post("/{app}/site", ss.Save)

			// The templates of the site's data (luna-pages' content API).
			r.Get("/{app}/fields/new", cf.New).Name("apps.fields.new")
			r.Post("/{app}/fields", cf.Create)
			r.Get("/{app}/fields/{template}", cf.Edit).Name("apps.fields.edit")
			r.Post("/{app}/fields/{template}", cf.Save)
			r.Post("/{app}/fields/{template}/delete", cf.Delete)

			// The application's files (luna-files): the browser, and api/
			// for the uploads of its script and the page editor's assets
			// (session + CSRF header).
			r.Get("/{app}/files", fl.Index).Name("apps.files")
			r.Post("/{app}/files/folders", fl.CreateFolder)
			r.Post("/{app}/files/folders/{folder}", fl.UpdateFolder)
			r.Post("/{app}/files/folders/{folder}/delete", fl.DeleteFolder)
			r.Post("/{app}/files/upload", fl.Upload)
			r.Get("/{app}/files/file/{file}", fl.Show).Name("apps.files.show")
			r.Post("/{app}/files/file/{file}", fl.Update)
			r.Post("/{app}/files/file/{file}/delete", fl.Delete)
			r.Get("/{app}/files/file/{file}/open", fl.Open).Name("apps.files.open")
			r.Post("/{app}/files/file/{file}/replace", fl.Replace)
			r.Get("/{app}/files/file/{file}/versions/{n}/open", fl.OpenVersion)
			r.Post("/{app}/files/file/{file}/versions/{n}/restore", fl.RestoreVersion)
			r.Post("/{app}/files/file/{file}/versions/{n}/delete", fl.DeleteVersion)
			r.Any("/{app}/files/api/{path...}", fl.API)
			// The application's forms (luna-forms): what visitors sent, and
			// api/ for the page editor's grapesjs-forms.
			// The form builder ("form", not "forms": forms/api/… is the page editor's).
			r.Get("/{app}/form/new", fm.New).Name("apps.forms.new")
			r.Post("/{app}/form", fm.Create)
			r.Get("/{app}/form/{form}", fm.Edit).Name("apps.forms.edit")
			r.Post("/{app}/form/{form}", fm.Save)
			r.Post("/{app}/form/{form}/delete", fm.Delete)
			r.Get("/{app}/submissions/{form}", fm.Show).Name("apps.forms.show")
			r.Get("/{app}/submissions/{form}/export", fm.Export).Name("apps.forms.export")
			r.Post("/{app}/submissions/{form}/{sub}/delete", fm.DeleteSubmission)
			r.Any("/{app}/forms/api/{path...}", fm.API)

			// The application's scripts (luna-scripts): the script editor,
			// which talks to luna-scripts through scripts-api/ (session + CSRF
			// header), the script's settings and its runs.
			r.Any("/{app}/scripts-api/{path...}", sc.API)
			r.Get("/{app}/scripts/{script}", sc.Editor).Name("apps.scripts")
			r.Post("/{app}/scripts/{script}", sc.Update)
			r.Post("/{app}/scripts/{script}/delete", sc.Delete)
			r.Get("/{app}/scripts/{script}/runs", sc.Runs).Name("apps.scripts.runs")

			// The application's vaults (luna-vault): secrets without values,
			// values one reveal at a time (the page's script, CSRF header).
			r.Get("/{app}/vault/{vault}", vt.Show).Name("apps.vault")
			r.Post("/{app}/vault/{vault}/rename", vt.Rename)
			r.Post("/{app}/vault/{vault}/delete", vt.Delete)
			r.Get("/{app}/vault/{vault}/audit", vt.Audit).Name("apps.vault.audit")
			r.Get("/{app}/vault/{vault}/new", vt.NewSecret).Name("apps.vault.new")
			r.Post("/{app}/vault/{vault}/secrets", vt.CreateSecret)
			r.Get("/{app}/vault/{vault}/secrets/{secret}", vt.Secret).Name("apps.vault.secret")
			r.Post("/{app}/vault/{vault}/secrets/{secret}", vt.UpdateSecret)
			r.Post("/{app}/vault/{vault}/secrets/{secret}/delete", vt.DeleteSecret)
			r.Post("/{app}/vault/{vault}/secrets/{secret}/versions/{n}/restore", vt.Restore)
			r.Post("/{app}/vault/{vault}/secrets/{secret}/reveal", vt.Reveal)
			r.Post("/{app}/vault/{vault}/secrets/{secret}/services", vt.SetServices)
		}, au.Require())
	})
}
