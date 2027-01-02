package controllers

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"fullstack"
	"fullstack-validation"
	"fullstack/web"

	"luna-dashboard/app/apps"
	"luna-dashboard/app/filesapi"
	"luna-dashboard/app/mailapi"
	"luna-dashboard/app/models"
	"luna-dashboard/app/users"
)

// Messages is the Messages section: the mail of the developer's projects.
// Every project has a mailbox of its own on Luna's mail server
// (<name>@the mail domain); what comes to it and what the project's scripts
// and the developer send from it is read, answered and sorted here. A
// developer reaches only the mailboxes of their own projects: the mailbox
// is always looked up from the project of the path, never named by the
// browser.
type Messages struct{ App *fullstack.App }

const (
	messagesPerPage = 50
	// maxMailFiles bounds the files of one letter written here, bytes (the
	// mail API takes 25 MB of JSON, files in base64 included).
	maxMailFiles = 15 << 20
)

// FolderTitle is a folder's name for people.
func FolderTitle(name string) string {
	switch name {
	case "INBOX":
		return "Inbox"
	case "Junk":
		return "Spam"
	}
	return name
}

// Who is who a row of a folder is about: the sender, or in Sent and Drafts
// those the letter is for.
func Who(s mailapi.Summary, outgoing bool) []mailapi.Person {
	if outgoing {
		return s.To
	}
	return s.From
}

func (h Messages) client() (*mailapi.Client, error) {
	return fullstack.Make[*mailapi.Client](h.App)
}

func messagesURL(a *models.Application, folder string) string {
	u := "/apps/" + a.PublicID + "/messages"
	if folder != "" && folder != "INBOX" {
		u += "?folder=" + url.QueryEscape(folder)
	}
	return u
}

func letterURL(a *models.Application, folder string, uid int) string {
	return "/apps/" + a.PublicID + "/messages/" + folder + "/" + strconv.Itoa(uid)
}

// unavailable is the page shown when the mail server cannot be asked.
func (h Messages) unavailable(c *web.Ctx, a *models.Application, err error) error {
	msg := "The mail server cannot be reached right now. Try again in a moment."
	if errors.Is(err, mailapi.ErrNotConfigured) {
		msg = "The mail server is not connected to this dashboard (LUNA_MAIL_URL and LUNA_MAIL_TOKEN)."
	}
	h.App.Log.Error("messages: mail api", "error", err)
	return c.HTML(http.StatusBadGateway, "pages/apps/messages/index", page(h.App, c, map[string]any{"Application": a, "Problem": msg}))
}

// open is the developer's application of {app} (404 for anyone else's), the
// client and the application's mailbox.
func (h Messages) open(c *web.Ctx) (*mailapi.Client, *models.Application, mailapi.Mailbox, error) {
	_, a, err := Apps(h).current(c)
	if err != nil {
		return nil, nil, mailapi.Mailbox{}, err
	}
	cl, err := h.client()
	if err != nil {
		return nil, nil, mailapi.Mailbox{}, err
	}
	box, err := cl.Ensure(c.Context(), a.PublicID)
	if err != nil {
		return nil, a, mailbox(), h.unavailable(c, a, err)
	}
	return cl, a, box, nil
}

func mailbox() mailapi.Mailbox { return mailapi.Mailbox{} }

// handled reports an error that open already answered (the unavailable
// page was written).
func handled(a *models.Application, cl *mailapi.Client) bool { return a != nil && cl == nil }

// letter reads {folder} and {uid} of the path.
func letterParams(c *web.Ctx) (string, int, error) {
	folder := c.Param("folder")
	uid, err := strconv.Atoi(c.Param("uid"))
	if !mailapi.IsFolder(folder) || err != nil || uid < 1 {
		return "", 0, web.ErrNotFound
	}
	return folder, uid, nil
}

// MailboxRow is a project with its mailbox in the section's list.
type MailboxRow struct {
	Project models.Application
	Address string
	Total   int
	Unseen  int
	Problem bool
}

// Index is /messages: the project chosen in the sidebar opens at once;
// with all projects, their mailboxes are listed.
func (h Messages) Index(c *web.Ctx) error {
	uid, err := userID(c)
	if err != nil {
		return err
	}
	svc, err := fullstack.Make[*apps.Service](h.App)
	if err != nil {
		return err
	}
	shared, err := svc.AppsFor(c.Context(), uid, apps.SecMessages, apps.View)
	if err != nil {
		return err
	}
	mine := make([]models.Application, 0, len(shared))
	for _, sh := range shared {
		mine = append(mine, sh.Application)
	}
	if p := currentProject(c.R, mine); p != nil {
		to := messagesURL(p, "")
		if q := strings.TrimSpace(c.Query("q")); q != "" {
			to += "?q=" + url.QueryEscape(q)
		}
		return c.Redirect(http.StatusSeeOther, to)
	}
	cl, err := h.client()
	if err != nil {
		return err
	}
	data := map[string]any{"Projects": mine, "Admin": h.isAdmin(c)}
	if len(mine) > 0 && !cl.Configured() {
		data["Problem"] = "The mail server is not connected to this dashboard (LUNA_MAIL_URL and LUNA_MAIL_TOKEN)."
	} else {
		rows := make([]MailboxRow, 0, len(mine))
		for _, a := range mine {
			row := MailboxRow{Project: a}
			box, err := cl.Ensure(c.Context(), a.PublicID)
			if err == nil {
				box, err = cl.Mailbox(c.Context(), box.Box)
			}
			if err != nil {
				h.App.Log.Error("messages: mail api", "error", err)
				row.Problem = true
			}
			row.Address = box.Address
			for _, f := range box.Folders {
				if f.Name == "INBOX" {
					row.Total, row.Unseen = f.Messages, f.Unseen
				}
			}
			rows = append(rows, row)
		}
		data["Rows"] = rows
	}
	noStore(c)
	return c.HTML(http.StatusOK, "pages/lists/messages", page(h.App, c, data))
}

// isAdmin reports whether the signed-in account administers this Luna.
func (h Messages) isAdmin(c *web.Ctx) bool {
	uid, err := userID(c)
	if err != nil {
		return false
	}
	svc, err := fullstack.Make[*users.Service](h.App)
	if err != nil {
		return false
	}
	u, err := svc.ByID(c.Context(), uid)
	return err == nil && u.IsAdmin
}

// DNS shows the administrators of this Luna what the mail domain needs in
// DNS for its letters to be taken by other servers: MX, SPF, the DKIM key
// and DMARC. Nothing secret, but it is the deployment's business, not a
// developer's: others get 404.
func (h Messages) DNS(c *web.Ctx) error {
	if !h.isAdmin(c) {
		return web.ErrNotFound
	}
	cl, err := h.client()
	if err != nil {
		return err
	}
	data := map[string]any{}
	d, err := cl.DNS(c.Context())
	if err != nil {
		h.App.Log.Error("messages: mail api", "error", err)
		data["Problem"] = "The mail server cannot be reached right now. Try again in a moment."
		if errors.Is(err, mailapi.ErrNotConfigured) {
			data["Problem"] = "The mail server is not connected to this dashboard (LUNA_MAIL_URL and LUNA_MAIL_TOKEN)."
		}
	}
	data["DNS"] = d
	noStore(c)
	return c.HTML(http.StatusOK, "pages/lists/messages_dns", page(h.App, c, data))
}

// Folder is a folder of a project's mailbox: /apps/{app}/messages.
func (h Messages) Folder(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder := c.Query("folder")
	if !mailapi.IsFolder(folder) {
		folder = "INBOX"
	}
	q := strings.TrimSpace(c.Query("q"))
	if len(q) > 200 {
		q = q[:200]
	}
	before, _ := strconv.Atoi(c.Query("before"))
	ctx := c.Context()
	full, err := cl.Mailbox(ctx, box.Box)
	if err != nil {
		return h.unavailable(c, a, err)
	}
	list, err := cl.List(ctx, box.Box, folder, q, before, messagesPerPage)
	if err != nil {
		return h.unavailable(c, a, err)
	}
	older := ""
	if list.NextBefore > 0 {
		v := url.Values{"before": {strconv.Itoa(list.NextBefore)}}
		if folder != "INBOX" {
			v.Set("folder", folder)
		}
		if q != "" {
			v.Set("q", q)
		}
		older = "/apps/" + a.PublicID + "/messages?" + v.Encode()
	}
	noStore(c)
	return c.HTML(http.StatusOK, "pages/apps/messages/index", page(h.App, c, map[string]any{
		"Application": a, "Box": full, "Folder": folder, "List": list, "Q": q, "Older": older, "Newest": before == 0, "Did": c.Query("did"),
		// Who a row is about: in Sent and Drafts, who the letter is for.
		"Outgoing": folder == "Sent" || folder == "Drafts", "Moves": movesFrom(folder),
	}))
}

// movesFrom lists the folders a letter of a folder can be moved to.
func movesFrom(folder string) []string {
	moves := []string{}
	for _, f := range mailapi.Folders {
		if f != folder && f != "Drafts" && f != "Sent" {
			moves = append(moves, f)
		}
	}
	return moves
}

// The sidebar's count of unread letters is asked of the mail server once in
// a while for a developer, not on every page.
const unseenFor = 20 * time.Second

type unseenEntry struct {
	n     int
	until time.Time
}

var unseenCache sync.Map // user id → unseenEntry

// MailUnseen is the number of unread letters in the Inboxes of the
// developer's projects (0 when the mail server is away: a badge is not worth
// a slow page).
func MailUnseen(app *fullstack.App, c *web.Ctx, uid int64, mine []models.Application) int {
	if len(mine) == 0 {
		return 0
	}
	if e, ok := unseenCache.Load(uid); ok && time.Now().Before(e.(unseenEntry).until) {
		return e.(unseenEntry).n
	}
	cl, err := fullstack.Make[*mailapi.Client](app)
	if err != nil || !cl.Configured() {
		return 0
	}
	ids := make([]string, len(mine))
	for i, a := range mine {
		ids[i] = a.PublicID
	}
	ctx, cancel := context.WithTimeout(c.Context(), 1500*time.Millisecond)
	defer cancel()
	n, err := cl.Unseen(ctx, ids)
	if err != nil {
		n = 0
	}
	unseenCache.Store(uid, unseenEntry{n: n, until: time.Now().Add(unseenFor)})
	return n
}

// forgetUnseen makes the next page count again (a letter was read, moved or
// deleted by this developer just now).
func forgetUnseen(c *web.Ctx) {
	if uid, err := userID(c); err == nil {
		unseenCache.Delete(uid)
	}
}

var remotePictures = regexp.MustCompile(`(?i)(<img\b[^>]*\bsrc\s*=\s*["']?\s*https?:|url\(\s*["']?\s*https?:|\bbackground\s*=\s*["']?\s*https?:)`)

// Show is a letter.
func (h Messages) Show(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder, uid, err := letterParams(c)
	if err != nil {
		return err
	}
	l, err := cl.Letter(c.Context(), box.Box, folder, uid, false)
	if errors.Is(err, mailapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	if !l.Seen || c.Query("did") == "" {
		forgetUnseen(c) // opening a letter reads it
	}
	var files []mailapi.Attachment
	for _, f := range l.Attachments {
		if !f.Inline || l.HTML == "" {
			files = append(files, f)
		}
	}
	moves := movesFrom(folder)
	noStore(c)
	return c.HTML(http.StatusOK, "pages/apps/messages/show", page(h.App, c, map[string]any{
		"Application": a, "Box": box, "Folder": folder, "Letter": l, "Files": files, "Moves": moves,
		"Remote": l.HTML != "" && remotePictures.MatchString(l.HTML), "Pictures": c.Query("pictures") == "1", "Did": c.Query("did"), "FilesOn": filesOn(h.App),
	}))
}

var cidRef = regexp.MustCompile(`(?i)(["'(])cid:([^"')\s>]+)`)

// HTML is a letter's HTML as its own document for the frame of Show. It is
// the sender's markup, so it is served where it can do nothing: a sandbox
// without scripts, forms or the dashboard's origin, with nothing loaded
// from the network (pictures from outside only when the reader asks — they
// tell the sender the letter was opened). Pictures that came inside the
// letter are put into the document itself.
func (h Messages) HTML(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder, uid, err := letterParams(c)
	if err != nil {
		return err
	}
	l, err := cl.Letter(c.Context(), box.Box, folder, uid, true)
	if errors.Is(err, mailapi.ErrNotFound) || (err == nil && l.HTML == "") {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	byID := map[string]mailapi.Attachment{}
	for _, f := range l.Attachments {
		if f.ContentID != "" && strings.HasPrefix(f.Type, "image/") && f.Type != "image/svg+xml" {
			byID[f.ContentID] = f
		}
	}
	budget := int64(8 << 20)
	doc := cidRef.ReplaceAllStringFunc(l.HTML, func(m string) string {
		sub := cidRef.FindStringSubmatch(m)
		f, ok := byID[html.UnescapeString(sub[2])]
		if !ok || f.Size > budget {
			return m
		}
		data, err := cl.Raw(c.Context(), box.Box, folder, uid, f.Index)
		if err != nil {
			return m
		}
		budget -= f.Size
		return sub[1] + "data:" + f.Type + ";base64," + base64.StdEncoding.EncodeToString(data)
	})
	img := "data:"
	if c.Query("pictures") == "1" {
		img = "data: https: http:"
	}
	hd := c.W.Header()
	hd.Set("Content-Security-Policy", "sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src "+img+"; form-action 'none'; frame-ancestors 'self'")
	// The dashboard's pages may not be framed at all; this document is
	// framed by the letter's own page and by nothing else.
	hd.Set("X-Frame-Options", "SAMEORIGIN")
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("Cache-Control", "no-store")
	c.W.WriteHeader(http.StatusOK)
	_, err = io.WriteString(c.W, `<!doctype html><html><head><meta charset="utf-8"><meta name="referrer" content="no-referrer"><base target="_blank">`+
		`<style>html{background:#fff;color:#111}body{font:14px/1.5 system-ui,sans-serif;margin:12px;overflow-wrap:anywhere}img{max-width:100%;height:auto}</style></head><body>`+doc+`</body></html>`)
	return err
}

// File is an attachment (/files/{n}) or the letter itself (/raw), always
// as a download.
// SaveFile is POST …/{folder}/{uid}/files/{n}/save: an attachment of a
// letter is put into the project's Files, in the Mail folder (private:
// what came by mail is not for everyone). It needs the project's Files at
// "edit" besides the mailbox.
func (h Messages) SaveFile(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder, uid, err := letterParams(c)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil || n < 0 {
		return web.ErrNotFound
	}
	back := func(did string) error {
		return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/messages/"+url.PathEscape(folder)+"/"+strconv.Itoa(uid)+"?did="+did)
	}
	svc, err := Apps{App: h.App}.svc()
	if err != nil {
		return err
	}
	me, err := userID(c)
	if err != nil {
		return err
	}
	_, filesAcc, err := svc.AppFor(c.Context(), me, a.PublicID, apps.SecFiles, apps.Edit)
	if err != nil {
		return web.ErrNotFound
	}
	fl, err := fullstack.Make[*filesapi.Client](h.App)
	if err != nil {
		return err
	}
	if !fl.Configured() {
		return back("file-off")
	}
	l, err := cl.Letter(c.Context(), box.Box, folder, uid, true)
	if errors.Is(err, mailapi.ErrNotFound) || (err == nil && n >= len(l.Attachments)) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	data, err := cl.Raw(c.Context(), box.Box, folder, uid, n)
	if errors.Is(err, mailapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	if int64(len(data)) > fl.MaxUpload() {
		return back("file-big")
	}
	// Files narrowed to some folders: attachments are saved only by
	// someone who has the Mail folder, and the folder is not made for them.
	if sc, err := filesScope(c.Context(), fl, filesAcc, a.PublicID); err != nil {
		return back("file-failed")
	} else if sc != nil {
		top, err := fl.Folders(c.Context(), a.PublicID, "")
		if err != nil {
			return back("file-failed")
		}
		has := false
		for _, f := range top {
			has = has || (f.Name == MailFolder && sc.has(f.ID))
		}
		if !has {
			return web.ErrNotFound
		}
	}
	dir, err := originFolder(c.Context(), fl, a.PublicID, MailFolder, "private")
	if err != nil {
		h.App.Log.Warn("messages: the Mail folder", "app", a.PublicID, "error", err)
		return back("file-failed")
	}
	name := strings.TrimSpace(l.Attachments[n].Name)
	if name == "" {
		name = "attachment-" + strconv.Itoa(n+1)
	}
	// The type is found by luna-files from the bytes, not taken from the letter.
	if _, err := fl.Upload(c.Context(), a.PublicID, filesapi.Upload{Folder: dir, Name: name, Visibility: "private", Rename: true}, bytes.NewReader(data)); err != nil {
		h.App.Log.Warn("messages: saving an attachment", "app", a.PublicID, "error", err)
		return back("file-failed")
	}
	return back("file-saved")
}

func (h Messages) File(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder, uid, err := letterParams(c)
	if err != nil {
		return err
	}
	n, name, ctype := -1, "letter-"+strconv.Itoa(uid)+".eml", "message/rfc822"
	if c.Param("n") != "" {
		if n, err = strconv.Atoi(c.Param("n")); err != nil || n < 0 {
			return web.ErrNotFound
		}
		l, err := cl.Letter(c.Context(), box.Box, folder, uid, true)
		if errors.Is(err, mailapi.ErrNotFound) || (err == nil && n >= len(l.Attachments)) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		name, ctype = l.Attachments[n].Name, "application/octet-stream"
	}
	data, err := cl.Raw(c.Context(), box.Box, folder, uid, n)
	if errors.Is(err, mailapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	hd := c.W.Header()
	hd.Set("Content-Type", ctype)
	hd.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	hd.Set("Cache-Control", "no-store")
	c.W.WriteHeader(http.StatusOK)
	_, err = c.W.Write(data)
	return err
}

// Do changes a letter: read / unread, flag / unflag, move, delete.
func (h Messages) Do(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder, uid, err := letterParams(c)
	if err != nil {
		return err
	}
	ctx, yes, no := c.Context(), true, false
	back, did := letterURL(a, folder, uid), ""
	switch c.R.PostFormValue("action") {
	case "unread":
		err, back, did = cl.Flags(ctx, box.Box, folder, uid, &no, nil), messagesURL(a, folder), "unread"
	case "flag":
		err = cl.Flags(ctx, box.Box, folder, uid, nil, &yes)
	case "unflag":
		err = cl.Flags(ctx, box.Box, folder, uid, nil, &no)
	case "move":
		to := c.R.PostFormValue("folder")
		if !mailapi.IsFolder(to) || to == folder || to == "Drafts" || to == "Sent" {
			return web.Error(http.StatusUnprocessableEntity, "Choose another folder.")
		}
		err, back, did = cl.Move(ctx, box.Box, folder, uid, to), messagesURL(a, folder), "moved"
	case "delete":
		err, back, did = cl.Delete(ctx, box.Box, folder, uid), messagesURL(a, folder), "deleted"
	default:
		return web.Error(http.StatusUnprocessableEntity, "Unknown action.")
	}
	if errors.Is(err, mailapi.ErrNotFound) {
		return web.ErrNotFound
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	forgetUnseen(c)
	if did != "" {
		sep := "?"
		if strings.Contains(back, "?") {
			sep = "&"
		}
		back += sep + "did=" + did
	}
	return c.Redirect(http.StatusSeeOther, back)
}

// Bulk does one thing to the letters ticked in a folder's list.
func (h Messages) Bulk(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	if err := c.R.ParseForm(); err != nil {
		return web.Error(http.StatusBadRequest, "The form cannot be read.")
	}
	folder := c.R.PostFormValue("folder")
	if !mailapi.IsFolder(folder) {
		return web.ErrNotFound
	}
	var uids []int
	for _, v := range c.R.PostForm["uid"] {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && len(uids) < 500 {
			uids = append(uids, n)
		}
	}
	back := messagesURL(a, folder)
	sep := "?"
	if strings.Contains(back, "?") {
		sep = "&"
	}
	if len(uids) == 0 {
		return c.Redirect(http.StatusSeeOther, back+sep+"did=none")
	}
	action, to, did := c.R.PostFormValue("action"), "", "done"
	switch action {
	case "seen", "unseen", "flag", "unflag":
	case "delete":
		did = "deleted"
	default: // move:<folder>
		var ok bool
		if to, ok = strings.CutPrefix(action, "move:"); !ok || !mailapi.IsFolder(to) || to == folder || to == "Drafts" || to == "Sent" {
			return web.Error(http.StatusUnprocessableEntity, "Choose what to do with the letters.")
		}
		action, did = "move", "moved"
	}
	if err := cl.Bulk(c.Context(), box.Box, folder, uids, action, to); err != nil {
		return h.unavailable(c, a, err)
	}
	forgetUnseen(c)
	return c.Redirect(http.StatusSeeOther, back+sep+"did="+did)
}

// Empty empties Trash or Spam.
func (h Messages) Empty(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	folder := c.R.PostFormValue("folder")
	if folder != "Trash" && folder != "Junk" {
		return web.Error(http.StatusUnprocessableEntity, "Only Trash and Spam are emptied.")
	}
	if err := cl.Empty(c.Context(), box.Box, folder); err != nil {
		return h.unavailable(c, a, err)
	}
	return c.Redirect(http.StatusSeeOther, messagesURL(a, folder)+"&did=emptied")
}

// letterForm is the form of a letter being written.
type letterForm struct {
	To, Cc, Bcc, Subject, Text string
	// HTML is the letter as the formatting editor made it (empty: a plain
	// text letter). It is the developer's own markup, sent as it is; the
	// page never puts it into itself as markup (see write.html).
	HTML string
	// Source is the letter this one answers, forwards or was a draft of
	// ("reply", "forward", "draft"), with where it is.
	Mode   string
	Folder string
	UID    int
	// Keep lists the source's files offered to go with the letter.
	Keep []keptFile
}

type keptFile struct {
	mailapi.Attachment
	Checked bool
}

func persons(list []mailapi.Person) string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		if p.Address != "" {
			out = append(out, p.String())
		}
	}
	return strings.Join(out, ", ")
}

var tagRe = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>|<[^>]*>`)

// plain is a letter's text; of an HTML-only letter, its words.
func plain(l mailapi.Letter) string {
	if strings.TrimSpace(l.Text) != "" || l.HTML == "" {
		return l.Text
	}
	s := regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/h[1-6]|/li)\b[^>]*>`).ReplaceAllString(l.HTML, "\n")
	s = html.UnescapeString(tagRe.ReplaceAllString(s, ""))
	return strings.TrimSpace(regexp.MustCompile(`\n{3,}`).ReplaceAllString(s, "\n\n"))
}

func withPrefix(prefix, subject string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(subject)), strings.ToLower(prefix)) {
		return subject
	}
	return prefix + " " + subject
}

// Write is the form of a new letter: empty, an answer (?reply=Folder/uid,
// &all=1 for everyone), a forward (?forward=) or a draft (?draft=uid).
func (h Messages) Write(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	f := letterForm{To: c.Query("to")}
	src := func(v string) (string, int, bool) {
		folder, id, _ := strings.Cut(v, "/")
		uid, err := strconv.Atoi(id)
		return folder, uid, mailapi.IsFolder(folder) && err == nil && uid > 0
	}
	load := func(folder string, uid int) (mailapi.Letter, error) {
		l, err := cl.Letter(c.Context(), box.Box, folder, uid, true)
		if errors.Is(err, mailapi.ErrNotFound) {
			return l, web.ErrNotFound
		}
		return l, err
	}
	when := func(l mailapi.Letter) string {
		if l.Date == nil {
			return ""
		}
		return l.Date.Local().Format("2006-01-02 15:04")
	}
	switch {
	case c.Query("reply") != "":
		folder, uid, ok := src(c.Query("reply"))
		if !ok {
			return web.ErrNotFound
		}
		l, err := load(folder, uid)
		if err != nil {
			return err
		}
		f.Mode, f.Folder, f.UID = "reply", folder, uid
		to := l.ReplyTo
		if len(to) == 0 {
			to = l.From
		}
		if folder == "Sent" { // answering one's own letter goes on to the same people
			to = l.To
		}
		f.To = persons(to)
		if c.Query("all") == "1" {
			var cc []mailapi.Person
			for _, p := range append(append([]mailapi.Person{}, l.To...), l.Cc...) {
				if !strings.EqualFold(p.Address, box.Address) && !strings.Contains(strings.ToLower(f.To), strings.ToLower(p.Address)) {
					cc = append(cc, p)
				}
			}
			f.Cc = persons(cc)
		}
		f.Subject = withPrefix("Re:", l.Subject)
		f.Text = "\n\n" + when(l) + ", " + persons(l.From) + ":\n> " + strings.ReplaceAll(strings.TrimRight(plain(l), "\n"), "\n", "\n> ") + "\n"
	case c.Query("forward") != "":
		folder, uid, ok := src(c.Query("forward"))
		if !ok {
			return web.ErrNotFound
		}
		l, err := load(folder, uid)
		if err != nil {
			return err
		}
		f.Mode, f.Folder, f.UID = "forward", folder, uid
		f.Subject = withPrefix("Fwd:", l.Subject)
		f.Text = "\n\n---------- Forwarded message ----------\nFrom: " + persons(l.From) + "\nDate: " + when(l) + "\nSubject: " + l.Subject + "\nTo: " + persons(l.To) + "\n\n" + plain(l) + "\n"
		for _, at := range l.Attachments {
			f.Keep = append(f.Keep, keptFile{at, true})
		}
	case c.Query("draft") != "":
		uid, err := strconv.Atoi(c.Query("draft"))
		if err != nil || uid < 1 {
			return web.ErrNotFound
		}
		l, err := load("Drafts", uid)
		if err != nil {
			return err
		}
		f = letterForm{Mode: "draft", Folder: "Drafts", UID: uid, To: persons(l.To), Cc: persons(l.Cc), Bcc: persons(l.Bcc), Subject: l.Subject, Text: l.Text, HTML: l.HTML}
		for _, at := range l.Attachments {
			f.Keep = append(f.Keep, keptFile{at, true})
		}
	}
	return h.write(c, http.StatusOK, a, box, f, nil, "")
}

func (h Messages) write(c *web.Ctx, status int, a *models.Application, box mailapi.Mailbox, f letterForm, errs validation.Errors, message string) error {
	noStore(c)
	return c.HTML(status, "pages/apps/messages/write", page(h.App, c, map[string]any{
		"Application": a, "Box": box, "Form": f, "Errors": errs, "Message": message, "MaxFiles": sizeText(maxMailFiles, nil),
	}))
}

func splitAddresses(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Send sends the letter of the form, or keeps it as a draft (do=draft).
func (h Messages) Send(c *web.Ctx) error {
	cl, a, box, err := h.open(c)
	if err != nil {
		if handled(a, cl) {
			return nil
		}
		return err
	}
	c.R.Body = http.MaxBytesReader(c.W, c.R.Body, maxMailFiles+(2<<20))
	if err := c.R.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return h.write(c, http.StatusRequestEntityTooLarge, a, box, letterForm{}, nil, "The letter with its files is too large.")
	}
	v := c.R.PostFormValue
	f := letterForm{To: v("to"), Cc: v("cc"), Bcc: v("bcc"), Subject: strings.TrimSpace(v("subject")), Text: v("text"), HTML: v("html"), Mode: v("mode"), Folder: v("folder")}
	f.UID, _ = strconv.Atoi(v("uid"))
	if f.Mode != "" && (!mailapi.IsFolder(f.Folder) || f.UID < 1 || (f.Mode != "reply" && f.Mode != "forward" && f.Mode != "draft")) {
		f.Mode, f.Folder, f.UID = "", "", 0
	}
	ctx, draft := c.Context(), v("do") == "draft"
	out := mailapi.Outgoing{FromName: a.Name, To: splitAddresses(f.To), Cc: splitAddresses(f.Cc), Bcc: splitAddresses(f.Bcc), Subject: f.Subject, Text: f.Text}
	if strings.TrimSpace(f.HTML) != "" {
		if len(f.HTML) > 2<<20 {
			return h.write(c, http.StatusRequestEntityTooLarge, a, box, f, nil, "The letter with its files is too large.")
		}
		out.HTML = f.HTML
		if strings.TrimSpace(out.Text) == "" { // a letter always has a text to read
			out.Text = plain(mailapi.Letter{HTML: f.HTML})
		}
	}

	// The source: what the letter answers, and the files it keeps.
	var source mailapi.Letter
	if f.Mode != "" {
		if source, err = cl.Letter(ctx, box.Box, f.Folder, f.UID, true); errors.Is(err, mailapi.ErrNotFound) {
			if f.Mode != "draft" { // a draft that is gone is simply a new letter
				return web.ErrNotFound
			}
			f.Mode, err = "", nil
		}
		if err != nil {
			return h.unavailable(c, a, err)
		}
	}
	keep := map[int]bool{}
	for _, n := range c.R.PostForm["keep"] {
		if i, err := strconv.Atoi(n); err == nil {
			keep[i] = true
		}
	}
	if f.Mode != "" {
		for _, at := range source.Attachments {
			f.Keep = append(f.Keep, keptFile{at, keep[at.Index]})
		}
	}
	fail := func(status int, errs validation.Errors, msg string) error {
		return h.write(c, status, a, box, f, errs, msg)
	}
	errs := validation.Errors{}
	if !draft && len(out.To)+len(out.Cc)+len(out.Bcc) == 0 {
		errs["to"] = []string{"Say who the letter is for."}
	}
	if !draft && out.Subject == "" {
		errs["subject"] = []string{"Give the letter a subject."}
	}
	if len(errs) > 0 {
		return fail(http.StatusUnprocessableEntity, errs, "")
	}
	total := int64(0)
	for _, kf := range f.Keep {
		if !kf.Checked {
			continue
		}
		if total += kf.Size; total > maxMailFiles {
			break
		}
		data, err := cl.Raw(ctx, box.Box, f.Folder, f.UID, kf.Index)
		if err != nil {
			return h.unavailable(c, a, err)
		}
		out.Files = append(out.Files, mailapi.File{Name: kf.Name, Type: kf.Type, Content: base64.StdEncoding.EncodeToString(data)})
	}
	if c.R.MultipartForm != nil {
		for _, p := range c.R.MultipartForm.File["file"] {
			if total += p.Size; total > maxMailFiles {
				break
			}
			fh, err := p.Open()
			if err != nil {
				return err
			}
			data, err := io.ReadAll(fh)
			fh.Close()
			if err != nil {
				return err
			}
			out.Files = append(out.Files, mailapi.File{Name: p.Filename, Type: p.Header.Get("Content-Type"), Content: base64.StdEncoding.EncodeToString(data)})
		}
	}
	if total > maxMailFiles {
		return fail(http.StatusRequestEntityTooLarge, nil, fmt.Sprintf("The files of one letter may be %s together at most.", sizeText(maxMailFiles, nil)))
	}
	switch f.Mode {
	case "reply":
		out.InReplyTo = source.MessageID
		out.References = append(append([]string{}, source.References...), source.MessageID)
		out.Answers = &mailapi.Ref{Folder: f.Folder, UID: f.UID}
	case "draft":
		out.Draft = f.UID
	}
	if draft {
		_, err = cl.SaveDraft(ctx, box.Box, out)
	} else {
		err = cl.Send(ctx, box.Box, out)
	}
	var me *mailapi.Error
	if errors.As(err, &me) {
		return fail(http.StatusUnprocessableEntity, nil, me.Message)
	}
	if err != nil {
		return h.unavailable(c, a, err)
	}
	if draft {
		return c.Redirect(http.StatusSeeOther, messagesURL(a, "Drafts")+"&did=saved")
	}
	return c.Redirect(http.StatusSeeOther, "/apps/"+a.PublicID+"/messages?did=sent")
}

// filesOn reports whether luna-files is connected to this dashboard.
func filesOn(app *fullstack.App) bool {
	fl, err := fullstack.Make[*filesapi.Client](app)
	return err == nil && fl.Configured()
}
