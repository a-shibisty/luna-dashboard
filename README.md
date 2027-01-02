# luna-dashboard

The Luna developer console: developers sign up, register their applications and create API
keys with scopes for them. It is the only service that knows keys; luna-auth and luna-pages ask
it about each key through [luna-keys](../luna-keys).

A [fullstack](https://github.com/shibisty/fullstack.go) application (`gtr new --template
fullstack`) on Postgres: pages in `resources/views`, routes in `routes/`, handlers in
`app/http/controllers`, migrations in `database/migrations`. Developers' sessions are in the
database (`passport_sessions`, passport-session-sql).

State: stage 4 of the migration plan. Developers sign up and log in (sessions in the database),
create applications (`/apps`) and their keys: server keys (`sk_live_…`, any scope, optional
network allow-list) and browser keys (`pk_live_…`, allowed origins, `auth:login` and `pages:read` only). A key's
secret is shown once (`Cache-Control: no-store`); afterwards only its hint. Keys can get a new
secret or be revoked; services notice within their cache time (60 s). The introspection endpoint
answers with the key's application, kind, scopes, origins and networks and records the key's last
use (at most once a minute). Lists are stored as JSONB (`models.StringList`).

| Page | |
|---|---|
| `GET /apps`, `POST /apps` | the developer's applications, a new one |
| `GET /apps/{app}`, `POST /apps/{app}`, `POST /apps/{app}/delete` | keys and settings (name, password reset URL) |
| `GET /apps/{app}/keys/new`, `POST /apps/{app}/keys` | a new key; the secret page |
| `POST /apps/{app}/keys/{key}/regenerate`, `.../revoke` | a new secret; revoke |
| `GET /apps/{app}/users`, `POST /apps/{app}/users` | the application's end users (search, pages), a new one |
| `GET /apps/{app}/users/{user}`, `POST …/{user}`, `POST …/{user}/delete` | a user: account (email, username, verified, new password), delete |
| `POST …/{user}/data`, `POST …/{user}/data/{key}/delete` | the application's data about the user: set a value, delete a key |
| `GET /apps/{app}/pages` | the site editor (luna-pages) |
| `GET /apps/{app}/pages/preview?id=` | a page or an entry as the site shows it |
| `GET /apps/{app}/pages/entries`, `POST …/entries` | quick forms: the templates' entries, a new entry |
| `GET /apps/{app}/pages/entries/{entry}`, `POST …/{entry}`, `…/publish`, `…/delete` | an entry's values: save the draft, save and publish, delete |

The users pages call luna-auth's internal API (`app/authapi`, `LUNA_AUTH_URL` with
`LUNA_AUTH_TOKEN`) after checking that the application is the developer's; without them the
pages say that luna-auth is not connected.

## Staying signed in

A login is a short session (`session_id`, `AUTH_SESSION_TTL`) and a refresh token
(`app/sessions/keeper.go`, passport/refresh in `passport_refresh_tokens`). When the session runs
out, the next request (a page, the editor's autosave) spends the token for a new session and a
new token, so whoever keeps working stays signed in. The token is a browser-session cookie
`luna_refresh` that lasts `DASHBOARD_REFRESH_TTL` from its last use; with *Remember me* it is
`luna_remember`, kept for `DASHBOARD_REMEMBER_TTL` (30 days), so a restarted browser is still
signed in. Tokens rotate: one presented again after its minute of grace (parallel requests) ends
the whole login, as a stolen copy would. Logging out revokes it. The grace is per process: with
several dashboard replicas keep sessions sticky.

## Look and language

The pages follow Material UI's look (an AppBar, Paper cards, contained buttons, outlined fields),
written as plain CSS in `resources/views/layouts/app.html` with the palette in
`partials/theme.html`; the editor's `luna-theme.css` uses the same palette. The theme is light,
dark, or the system's (`prefers-color-scheme`), and the dashboard speaks English, Russian or Ukrainian. The
switches in the bar go through `GET /prefs?lang=&theme=&back=`, which keeps the choice for a year
in the `luna_lang` and `luna_theme` cookies; without them the language comes from the browser's
`Accept-Language` and the theme from the system.

Templates are written in English and translate with `{{.L.T "Text"}}` (`{{.L.H …}}` for text with
markup, `{{.L.N 3 "user"}}` for counts); `app/locale/ru.go` and `app/locale/uk.go` are the Russian and
Ukrainian catalogues, and a test fails when a template's text has no translation in either (or
when the two disagree on keys, placeholders or markup). Validation messages and the services'
errors are translated by pattern (`The {field} field is required.`), field names by their
`field:` keys. The editor gets GrapesJS' locale (Russian from the bundle; GrapesJS has no
Ukrainian, so `app/locale/grapesjs_uk.json` goes in the editor's config), translated block labels
and button tooltips; plugins without a locale stay English.

## The public site

`/` is the landing page (a signed-in developer gets *Open the dashboard* instead of the sign-up),
with its own frame (`partials/site.html`): a header, a footer, the cookie banner.

**Languages in the address**: the public pages without a prefix are always English, whatever the
cookie or the browser says; `/ru/…` is Russian and `/ua/…` Ukrainian (`lang="uk"` in the HTML),
for `/`, `/docs`, `/docs/{slug}`, `/terms` and `/privacy` (`/ru` redirects to `/ru/`). Each page
links its other languages (`hreflang`, with `x-default` on the English one), the canonical
address keeps the prefix, the sitemap lists every language with its alternates, and links inside
the guides stay in the reader's language. The language switch on these pages goes to the same
page in the other language. A new language is a `locale.Lang` with a prefix in `locale.All`, a
catalogue, and `resources/content/<code>/`.

- **Guides** (`/docs`, `/docs/{slug}`, and `/docs/{slug}.md` as Markdown) are Markdown files in
  `resources/content/<lang>/docs/NN-slug.md` with a `title:` / `description:` header; a guide
  without a copy in the language shows the English one. `app/site` renders the Markdown subset they use
  (headings with ids, lists, tables, fenced code, notes, links) and fills `{{dashboard}}`,
  `{{auth}}`, `{{pages}}`, `{{files}}`, `{{forms}}`, `{{operator}}`, `{{email}}`, `{{updated}}`.
- **Terms** (`/terms`) and **privacy policy** (`/privacy`, `/policy` redirects) are
  `resources/content/<lang>/legal/*.md`; `LEGAL_OPERATOR`, `LEGAL_EMAIL` and `LEGAL_UPDATED`
  fill them in.
- **For crawlers and models**: `/robots.txt` (the site allowed, the dashboard's own pages not),
  `/sitemap.xml`, `/llms.txt` (llmstxt.org: what Luna is, the guides as Markdown links) and
  `/llms-full.txt` (every guide in one file); `/llm.txt` and `/llm-full.txt` redirect.
- **Google Analytics**: with `GOOGLE_ANALYTICS_ID` (`G-…`) every page shows a cookie banner; the
  GA4 tag loads only after *Accept* (`luna_consent=granted`, a year). *Decline* keeps it off and
  removes `_ga` cookies; *Cookie settings* in the footer asks again. `GOOGLE_TAG_MANAGER_ID`
  (`GTM-…`) loads a Tag Manager container the same way (the same banner, after *Accept*), with or
  without GA. Neither loads on the vault's pages (`/vault…`, `/apps/{app}/vault…`): a tag there
  could read revealed secrets.

## The sidebar

- **Pages** (`/pages`): the data of the pages, the entries of every template, edited in forms
  here (`/apps/{app}/pages/entries/{entry}`). A new entry is a data record (grapesjs-storage
  1.x): a page of its own (`data_of`) that shows the design of the page that has the template,
  at the address given or the owner's plus the name (`/products/coffee-grinder`). Saving keeps
  the record page's title and address; publishing publishes the page and its data with it;
  deleting deletes the page. A template no page has yet takes no entries.
- **Templates** (`/templates`): the designs. With a project picked it opens the project's page
  editor (luna-studio) right away; with all projects (or `?list=1`) it lists their pages, data
  records left out.
- **Forms** (`/forms`): the sites' forms and what visitors sent (below); `/submissions`, the old
  address, redirects here.
- **Files**, **Users**, **Settings**.

## The site editor

`/apps/{app}/pages` is GrapesJS 0.23 with
[grapesjs-pages](https://github.com/shibisty/grapesjs-pages) (pages, layouts, templates, the
site's styles) and [grapesjs-storage](https://github.com/shibisty/grapesjs-storage) (templates'
fields, entries), plus the stand's plugins (`C:\OSPanel6\home\grapesjs`) but its plugins
manager: grapesjs-preset-webpage, -blocks-basic, -plugin-forms, -navbar, -tabs,
-component-countdown, -custom-code, -tooltip, -typed, -parser-postcss, -style-gradient,
-style-bg, -style-filter, -plugin-export, -tui-image-editor (its TOAST UI files served here,
usage statistics off), and ours: grapesjs-cloud-assets (Dropbox, Google Drive, OneDrive; Box
needs a token server and is left out), -sidebar-tools, -context-menu,
grapesjs-fonts and grapesjs-scripts.

- **Panels** (grapesjs-sidebar-tools 2): every view (Styles, Settings, Layers, Blocks, Pages,
  Content, Scripts, Fonts) is a tab; drag it to the left, right or bottom zone, or split a side
  zone in two. All tabs start on the right (320 px); the layout is kept in the browser.
  Since 2.2 a device toolbar sits over the canvas (devices, a free size, zoom) and a tab bar of
  documents under the top bar: each opened page (grapesjs-pages) and each blueprint
  (grapesjs-scripts) is a tab; the workspace splits into columns, rows or 2 × 2.
- **Context menu** (grapesjs-context-menu): right click in the canvas or the layers; its *Font*
  submenu applies the project's fonts (grapesjs-fonts).

- **Fonts** (grapesjs-fonts; the "Aa" button, the Style Manager's font family, the rich text
  toolbar): free fonts from Google Fonts, Bunny Fonts, Fontsource and Fontshare. Their catalogues
  send no CORS headers, so the browser reads them from the dashboard: `GET /editor/fonts/…`
  (`app/fontsproxy`; public, since the plugin fetches without cookies; only the four catalogue
  routes, a day's cache in memory, a stale copy when an upstream fails). The fonts themselves come
  from the CDNs. A record's fonts are saved with it and published as `@import` in its CSS, which
  luna-pages keeps for these font hosts.
- **Scripts** (grapesjs-scripts): page behaviour as blueprints, node graphs compiled to plain
  JavaScript, and CDN libraries. They are saved with the record; publishing adds the compiled
  script (always inline: luna-pages has no files) and the libraries' tags after the HTML
  (grapesjs-pages' `remote.markup`). Only sites with `custom_code` keep them; otherwise the publish
  answers with a warning, shown in the editor's bar.

On the published site: components that work with a script (tabs, the navbar's menu button, the
countdown, typed text) run only on sites that allow custom code, luna-pages' `custom_code`
setting (grapesjs-pages publishes their script after the page's HTML; other sites get it
removed and show the components still). Form fields (`input`, `select`, `textarea`) are not
published at all: luna-pages drops them, a site has nowhere to send a form yet. Luna's own theme (`resources/editor/luna-theme.css`: light and dark after MUI, fixed sizes) replaces GrapesJS' dark one. No Node and no CDN for the editor itself (fonts and script libraries come from their CDNs): the files are vendored in
[`resources/editor`](resources/editor/README.md) with their versions and hashes, embedded into
the binary and served at `/assets/editor/<file>?v=<hash>` (immutable). Font Awesome, which
GrapesJS would fetch from cdnjs, is among them.

The plugins talk to `/apps/{app}/pages/api/…` on the dashboard: the developer's session cookie,
the CSRF token in `X-CSRF-Token`. The dashboard checks that the application is the developer's,
then forwards the request to luna-pages' internal API (`app/pagesapi`, `LUNA_PAGES_URL` with
`LUNA_PAGES_TOKEN`): the path, the query, the body (4 MiB at most), `If-Match` /
`If-None-Match`, and back the status, the body and `ETag`. Only `editor/…`, `content/…` and
`GET render`, `site`, `pages[/{id}]` pass; no key ever reaches the browser.

- **Preview** (the bar's button, or an entry's link) renders the published design, an entry
  with its draft values, under `Content-Security-Policy: sandbox allow-scripts …`: scripts of a
  site that allows custom code run in an opaque origin, away from the dashboard's cookies.
- **Fields** of a template are marked in its design (an element's settings) or written as
  placeholders, `{{price}}` in a text or an address; `{{entry.slug}}` and friends show the entry's
  own (see grapesjs-storage's README). The rich text toolbar's **{…}** inserts them.
- **Entry forms** edit an entry's values without the canvas: one input per field by type
  (text, rich text as HTML, number, date, select, yes/no, image and link as URL + text, a list
  as items with a remove box and an empty row for a new one). Saving sends `If-Match`; a newer
  version (the editor saved meanwhile) answers 409 with the form kept.

- **Export / import** (grapesjs-pages 2.5, the sidebar's ⤓ and ⤒): the site's designs as a
  ZIP (pages, layouts, templates with their fields, the site's styles and settings; each record's
  GrapesJS project plus the HTML and CSS a publish would send, and a preview page; no entries and
  no field values), and such a ZIP back in: records that exist are updated (by id; a page also
  by its address, a layout or template by its name), or everything comes in as copies.
- **One setup, from npm.** GrapesJS, every plugin, Luna's theme and `luna-editor.js`
  (`LunaEditor.mount(…)`: the plugins' settings, the uploads to luna-files, the bar's texts)
  come from the npm package [luna-studio](https://www.npmjs.com/package/luna-studio)
  (`C:\OSPanel6\home\grapesjs\luna-studio`). To update the editor:

  ```sh
  go run . editor:update --dry-run   # what would change (latest luna-studio)
  go run . editor:update             # or: editor:update 0.1.2
  go test ./tests -run Editor
  ```

  then build and deploy as usual. The command (`app/editorbundle`) downloads the package,
  checks the tarball against the registry's sha512 and every file against its manifest, and
  replaces `resources/editor` (files that are gone are removed). The page loads the scripts in
  the manifest's order (`load`, written by luna-studio), then `luna-editor.js`: a plugin
  luna-studio adds needs no change here. `NPM_REGISTRY` or `--registry` for another registry.
  The page passes the API's address, the CSRF header, the luna-files limits and the texts in
  the dashboard's language (`editorWords`, `editorLabels`, `editorTitles`).

## Luna Studio

[luna-studio](../../grapesjs/luna-studio) is the same editor on a developer's computer
(`npx luna-studio ./site`, a Vite server at `localhost`): a site kept as a folder (the archive's
layout), or, once signed in here, an application's site directly. Signing in is OAuth 2.0's
authorization code with PKCE (`app/studio`), one client (`luna-studio`):

- `GET /studio/authorize?response_type=code&client_id=luna-studio&redirect_uri&state&code_challenge&code_challenge_method=S256&name`
  — signed-in developers only (others log in first and come back); a page asks them to allow
  the studio, and its form answers with a redirect to the studio carrying a code (or
  `error=access_denied`). Redirects only to the developer's machine
  (`http://localhost|127.0.0.1|[::1]:<port>/…`) or the desktop app's scheme (`luna-studio:`);
  anything else is refused on the page, without a redirect.
- `POST /studio/token` (JSON or a form; 30 a minute per address) — the code (one use, a minute,
  `DASHBOARD_STUDIO_CODE_TTL`), its `code_verifier` and the same `redirect_uri` give a token
  `lst_…` (`{access_token, token_type, expires_in, developer}`); OAuth's error bodies otherwise.
  Codes live in the process: keep one dashboard replica (as now) or sticky sessions.
- `Authorization: Bearer lst_…` then opens `GET /studio/v1/me`, `GET /studio/v1/apps` and
  `/studio/v1/apps/{app}/pages/api/…`, `/studio/v1/apps/{app}/files/api/…`, `/studio/v1/apps/{app}/forms/api/…` — the editor's API and
  the files API above, the same handlers and allow-lists, the developer taken from the token (no
  cookies, so no CSRF token). The studio has what the person has: `/studio/v1/apps` lists their own
  projects and the ones shared with them (directly or through a team) that are open in Templates,
  Pages, Custom Fields, Files or Forms — `{id, name, owner, access: {templates: "view|edit|publish|manage", …}}` —
  and a call is checked as the dashboard's own proxy checks it (reading view, saving edit,
  publishing publish, deleting manage); a refused call is a 404 with `X-Luna-Denied: <level>`.
  A member whose Pages is narrowed to some pages has `only: {pages: [ids]}` in the list, and the
  data calls (`…/pages/api/content/…`) are refused whole for them (`X-Luna-Denied: scope`): the
  dashboard's own Pages screens, which can tell one page's data from another's, are the way.
  Files narrowed to some folders (`only: {files: [ids]}`): the files calls pass only when they name
  a folder or a file inside them — `GET files?folder_id=…` (no `all`), `files/{id}…`, and
  `POST uploads` whose JSON names `folder_id` or `replace_id`; a multipart `POST files`, a list
  without a folder and `GET folders` are refused.
  Forms narrowed to some forms (`only` is not sent for them; ask `forms/{id}`): the forms calls
  pass for `info` and for `forms/{id}…` of a form inside; the list of forms and a new id are refused.
  Scripting narrowed to some scripts: the script editor's calls (`…/scripts-api/{script}/…`) pass
  for a script inside, and for the catalogue and the check of a graph, which are no script's. `POST /studio/revoke` signs the calling studio out.
- Tokens are kept as SHA-256 in `studio_tokens` and live `DASHBOARD_STUDIO_TTL` (30 days) after
  their last use. *Studios* (`/studio/tokens`) lists the developer's signed-in studios, where
  they are signed out.

## Files

`/apps/{app}/files` is the application's drive in luna-files (`app/filesapi`, `LUNA_FILES_URL` with
`LUNA_FILES_TOKEN`): folders with breadcrumbs, search in a folder or everywhere, the storage
used, uploads (several files, dropped or chosen), a file's page with its preview, details and
link (the public URL, or a signed one that expires for private files), rename, move, public or
private, delete; a folder is renamed, moved, or deleted with everything in it.

Uploads up to `LUNA_FILES_MAX_UPLOAD` (10 MiB) go through the dashboard as multipart, streamed
to luna-files; larger ones the page's script sends straight to the storage (a presigned `PUT`
from `POST …/uploads`, then `…/complete`), so the bucket needs CORS for the dashboard's origin.
Without JavaScript the form posts to the dashboard, up to the same limit. A name that is taken
gets a free one (`logo (2).png`).

The page editor's asset manager lists the application's public images and uploads new ones
there (public), the same way. Both talk to `/apps/{app}/files/api/…`: the session cookie, the
CSRF token in `X-CSRF-Token`; only listing, reading, uploading and completing pass.

## Scripting

**Scripting** in the sidebar is luna-scripts' front (`app/scriptsapi`, `LUNA_SCRIPTS_URL` with
`LUNA_SCRIPTS_TOKEN`, luna-scripts' `SCRIPTS_DASHBOARD_TOKEN`). `/scripts` lists the scripts of
every project (what starts them, status, the last run) and makes a new one; the dashboard names its
owner — `dev:<the developer's id>`, the group its runs are queued under in luna-jobs — and no
request of the browser can change it.

**A forgotten password** (`/password/forgot`, `/password/reset/{token}`, `app/users/reset.go`,
table `password_resets`). The form takes an email and always answers the same, whether there is
such an account or not. For an account it makes a link that works once and for one hour (only the
SHA-256 of its token is stored), three an hour for an account at most, and sends it from Luna's own
mailbox through the mail API (`LUNA_MAIL_URL`; `POST /internal/v1/system/send` of `mail/api`), in
the language of the page. With `APP_ENV=local` the link is also written to the log (a local stack's
mail does not leave the machine): `docker compose logs luna-dashboard | findstr "password reset link"`.
Setting the new password ends the account's other links and **signs the account out everywhere**
(its sessions and refresh tokens are deleted). The vault's passphrase is not the login password and
is not touched.

**reCAPTCHA** (`app/recaptcha`, `partials/recaptcha.html`) guards the three public forms — log in,
register, forgot password — once `RECAPTCHA_SITE_KEY` and `RECAPTCHA_SECRET_KEY` are set (one
without the other stops the start). `RECAPTCHA_VERSION` is the kind of the keys: `v3` (default;
Google scores the submission, under `RECAPTCHA_MIN_SCORE` = 0.5 or with another form's action it
is refused) or `v2` (the checkbox). When Google cannot be asked the form is refused, not let
through. The pages load Google's script only on these forms.

**The accessibility widget and the carbon badge** are on the dashboard's own pages as on the sites
it makes. The widget is the vendor's script (`A11Y_WIDGET`, `A11Y_REGION`, `A11Y_COLOR`,
`A11Y_POSITION`, `A11Y_TOKEN`; `app/site`, partial `a11y`), the region a setting, never looked up by
the visitor's address. The badge (`CO2_BADGE`; partial `co2`, `/assets/site/co2.js` =
`resources/site/co2.js`, grapesjs-co2's standalone runtime — update it together with luna-pages'
`app/render/runtime/co2.js`) is at the bottom: under the sidebar, in the public site's footer, under
the guest forms. **Neither loads where a script from elsewhere could read a secret**: the vault's
pages, the page that shows a new API key, the link of a new password (`secretPath`). The page and
script editors are full-screen tools of their own and have neither.

**Messages** (`/messages`, `/apps/{app}/messages`, `app/mailapi`, `LUNA_MAIL_URL` with
`LUNA_MAIL_TOKEN`) is the mail of the developer's projects, kept by the stack's mail container and
reached through its API (`mail/api` in the Luna repository; the dashboard stores nothing). Every
project has a mailbox of its own, `<10 characters>@<the mail domain>`, made the first time the
section (or a script's "Send email") asks for it. The section lists the projects with their
addresses and unread counts; a project's page has the folders (Inbox, Sent, Drafts, Archive, Spam,
Trash), search (the top bar), a letter with its files, reply / reply to all / forward, a form for a
new letter with files (15 MB together) and drafts, marks, moving, deleting (to Trash, from Trash
for good) and emptying Trash and Spam. Letters are written as text and go out under the project's
name from the project's address. A developer reaches only the mailboxes of their own projects: the
mailbox is looked up from the project of the path, never named by the browser. The sidebar shows
the unread letters of the developer's projects (asked of the mail server at most once in 20 seconds
for a developer, and again right after they read, move or delete something). Letters ticked in a
folder are marked, moved or deleted together (`POST …/messages/bulk`, one request to the mail
server). A letter can be written with formatting: a small editor (bold, italic, underline, lists,
quote, link) whose markup is sent as the letter's HTML with its text beside it. **A letter's HTML
never becomes markup of a dashboard page as it is**: a draft's goes to the write form as text and
into the editor only through the page's `clean()` — parsed apart from the page, a short list of
tags kept, every attribute dropped but a link's http(s) / mailto address; pasted markup goes the
same way. **A letter's HTML is
the sender's**: it is never put into a dashboard page — it is served as its own document
(`…/{folder}/{uid}/html`) under `Content-Security-Policy: sandbox` without scripts, forms or the
dashboard's origin, with nothing loaded from the network, shown in a sandboxed frame (the only
dashboard URL that may be framed, and only by the dashboard). Pictures from the internet are loaded
only when the reader asks (they tell the sender the letter was opened); pictures that came inside
the letter are shown. Attachments are always downloads.

**My queue** (`/scripts/queue`, `app/jobsapi`, `LUNA_JOBS_URL` with `LUNA_JOBS_TOKEN`, luna-jobs'
`JOBS_DASHBOARD_TOKEN`) is that group in luna-jobs: what runs and what waits, in the order it will
run (a job that waits for its time, not its turn, says until when), and on other tabs what failed,
succeeded or was canceled. A developer sees and touches only their own group: a job of another
group is a 404. "Cancel" on a job of a run cancels the run in luna-scripts (which takes the job out
and marks the run); a job that has no run yet — a schedule's — is canceled in luna-jobs. "Run
again" puts a failed job back; luna-scripts runs its run again, from its Wait if it had waited. The
runs page of a script has "Run now" (the published version, before the developer's other jobs) and
"Cancel" for queued and waiting runs.

`/apps/{app}/scripts/{script}` is the script editor, a whole-window page: blueprintsjs with the flow
plugin, built from luna-scripts' node catalogue (`resources/scripting/luna-scripting.js`, one file
with a sha256 manifest, served at `/assets/scripting/…`; its source is `luna-scripts/editor`). Save
(the draft, with the version it changes), Test run (the draft runs at once and every step shows what
it got and gave), Activate / Pause, and a dialog for the name, time limit and attempts. With
`?run={id}` the same page shows a run read-only: the steps coloured by how they ended.
`/apps/{app}/scripts/{script}/runs` lists the runs.

The editor calls `/apps/{app}/scripts-api/…` (session + CSRF header), which forwards only what an
editor needs (`scriptsapi.Target`): the catalogue, validation, the open script, activate / pause,
test and queued runs, runs and versions. Creating and deleting a script are forms of the dashboard.
Deleting a project deletes its scripts.

## Vault

**Vault** in the sidebar is luna-vault's front (`app/vaultapi`, `LUNA_VAULT_URL` with
`LUNA_VAULT_TOKEN`, luna-vault's `VAULT_DASHBOARD_TOKEN`). A developer first sets a vault
passphrase (`/vault/setup`: at least 12 characters, not their login password) and gets a recovery
code, shown once. Unlocking (`/vault/unlock`, 10 tries a minute) keeps luna-vault's unlock token in
the `luna_vault_unlock` cookie (HttpOnly, Secure, SameSite=Strict, as long as the unlock: 15
minutes); logging out or *Lock now* ends it. Pages that need it send to the unlock form and come
back.

Vaults belong to a project: `/apps/{app}/vault/{vault}` lists secrets (names, kinds, addresses,
tags: never values), adds them from a kind's fields, renames and deletes (the name typed).
A secret's page shows secret fields as dots: *Show* and *Copy* ask
`POST …/secrets/{secret}/reveal` (JSON, `X-CSRF-Token`) for one field each time, which luna-vault
logs; shown values hide after 30 seconds or when the tab is hidden. The edit form never holds
stored secret values: an empty secret field keeps its value. Versions can be restored. `…/audit`
and `/vault/activity` are the logs. Pages with secrets are `Cache-Control: no-store`. Deleting a
project deletes its vaults.

## Forms and submissions

The page editor's forms (grapesjs-forms) live in luna-forms (`app/formsapi`, `LUNA_FORMS_URL`
with `LUNA_FORMS_TOKEN`). The editor's REST store talks to `/apps/{app}/forms/api/…` (luna-forms'
admin API: forms with `ETag`/`If-Match`, submissions; the session cookie and `X-CSRF-Token`, or a
studio's token under `/studio/v1/apps/{app}/forms/api/…`), and is told the address published
sites post to (`submitUrl`, from luna-forms' `info`). luna-pages points every published form there.

**Forms** in the sidebar lists the forms of one project or all of them, with how many
submissions each has and the newest. A form's page (`/apps/{app}/submissions/{form}`) is a table
with a column per field, newest first, 50 a page; files visitors sent are private files in
luna-files ("Form uploads/<form>") and link to their page. A submission is deleted with its
files; `…/export` is every submission as CSV (UTF-8 with a BOM; cells starting with `=`, `+`, `-`,
`@` get a `'` so spreadsheets do not run them).

## Internal API

The other services call `POST /internal/v1/keys/introspect` (with a service token) and
`GET /healthz`. nginx never routes `/internal/`.

- **OpenAPI 3.1**: [`docs/openapi.yaml`](docs/openapi.yaml), served at `GET /internal/openapi.yaml`;
  Swagger UI at `/internal/docs` with `API_DOCS=true`. A test keeps the document and the routes
  in step.
- **Postman**: [`docs/postman/luna-dashboard-internal.postman_collection.json`](docs/postman/luna-dashboard-internal.postman_collection.json)
  with [`docs/postman/luna-dashboard-local.postman_environment.json`](docs/postman/luna-dashboard-local.postman_environment.json):
  set `serviceToken` (one of `LUNA_SERVICE_TOKENS`) and `apiKey` (a key created here); the
  collection sends the key's SHA-256, as luna-keys does.

The developer console's pages are HTML forms, not an API.

## Run

From the workspace root (`luna/`): `gtr install`. Then here:

```bash
cp .env.example .env     # DATABASE_DSN, LUNA_SERVICE_TOKENS
gtr dev                  # http://localhost:8080, restarts on changes
go run . migrate         # in production; DB_MIGRATE=true does it at start locally
```

| Variable | |
|---|---|
| `DATABASE_DSN` | Postgres, e.g. `postgres://dashboard_user:…@postgres:5432/dashboard_db` |
| `LUNA_SERVICE_TOKENS` | tokens of the services allowed to introspect keys, comma-separated |
| `LUNA_AUTH_URL`, `LUNA_AUTH_TOKEN` | luna-auth's internal address and its `LUNA_DASHBOARD_TOKEN`, for the users pages |
| `LUNA_PAGES_URL`, `LUNA_PAGES_TOKEN` | luna-pages' internal address and its `LUNA_DASHBOARD_TOKEN`, for the site editor |
| `LUNA_FILES_URL`, `LUNA_FILES_TOKEN` | luna-files' internal address and its `LUNA_DASHBOARD_TOKEN`, for the files and the editor's images |
| `LUNA_FORMS_URL`, `LUNA_FORMS_TOKEN` | luna-forms' internal address and its `LUNA_DASHBOARD_TOKEN`, for the editor's forms and the submissions |
| `LUNA_VAULT_URL`, `LUNA_VAULT_TOKEN` | luna-vault's internal address and its `VAULT_DASHBOARD_TOKEN`, for the Vault section |
| `LUNA_FILES_MAX_UPLOAD` | bytes sent through the dashboard (luna-files' `FILES_MAX_UPLOAD`, 10 MiB); larger go straight to the storage |
| `HTTP_TRUSTED_PROXIES` | nginx's network, so login throttling sees the client |
| `AUTH_SESSION_TTL` | a session's lifetime (`30m`; renewed by the refresh token) |
| `DASHBOARD_REFRESH_TTL` | how long a developer may be away and stay signed in (`2h`) |
| `DASHBOARD_REMEMBER_TTL` | the same with *Remember me*, across browser restarts (`720h`) |

## Seeding

```bash
go run . db:seed --only Platform     # the owner's account and Luna's own applications
go run . db:seed                     # the same, plus demo@example.com / password (local, testing)
```

`database/seeders/platform.go` lists the developer account Luna's own projects belong to
(`Owner`) and their applications with server keys (`Projects`, now *GTR Registry* for the gtr
registry backend). The seed creates what is missing and keeps what exists, so it runs again
safely; add a project to the list and seed again. Applications are matched by name.
The variables below are read from the environment or from `.env` (loaded before the seed runs).

| Variable | |
|---|---|
| `LUNA_OWNER_PASSWORD` | the owner's password when the account is created (never changed later); without it a random one is printed once |
| `LUNA_SEED_GTR_REGISTRY_KEY` | the registry backend's key (`sk_live_…`): stored as given, older keys of that name revoked. Without it an existing key is kept, or a new one is printed once — put that one into the variable and the backend's secret, and later seeds find it in place |

Giving the keys through the environment (a Kubernetes secret shared with the service) keeps
them out of the logs; a printed key is shown once and only its hash is stored.

## Tests

```bash
TEST_DATABASE_DSN=postgres://…/dashboard_test gtr run test   # each test rolls back its transaction
```

Without `TEST_DATABASE_DSN` the HTTP tests are skipped.

## License

MIT
