package tests

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	apptest "fullstack-testing"
)

const mailDashToken = "mail-dashboard-token-123"

// fakeMailAPI is the mail container's API as the dashboard sees it: a
// mailbox for every application that asks, with letters put there by the
// test.
type fakeMailAPI struct {
	mu          sync.Mutex
	boxes       map[string]string           // application → mailbox
	letters     map[string][]map[string]any // mailbox → letters (with "folder", "uid")
	calls       []string
	sent        []map[string]any
	drafts      []map[string]any
	system      []map[string]any // letters of Luna itself
	bulk        []map[string]any
	unseenAsked int
	refuse      string // the error a send gets
}

func newFakeMailAPI(t *testing.T) *fakeMailAPI {
	t.Helper()
	f := &fakeMailAPI{boxes: map[string]string{}, letters: map[string][]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("LUNA_MAIL_URL", srv.URL)
	t.Setenv("LUNA_MAIL_TOKEN", mailDashToken)
	return f
}

func (f *fakeMailAPI) find(box, folder, uid string) map[string]any {
	for _, l := range f.letters[box] {
		if l["folder"] == folder && strconv.Itoa(l["uid"].(int)) == uid {
			return l
		}
	}
	return nil
}

func (f *fakeMailAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	send := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	if r.Header.Get("Authorization") != "Bearer "+mailDashToken {
		send(401, map[string]string{"error": "no"})
		return
	}
	seg := strings.Split(strings.TrimPrefix(r.URL.Path, "/internal/v1/"), "/")
	f.calls = append(f.calls, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/internal/v1")+map[bool]string{true: "?" + r.URL.RawQuery, false: ""}[r.URL.RawQuery != ""])
	var in map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	switch {
	case seg[0] == "apps" && len(seg) == 3 && r.Method == "PUT":
		if f.boxes[seg[1]] == "" {
			f.boxes[seg[1]] = "box" + strings.ReplaceAll(seg[1], "-", "")[:7]
		}
		send(200, map[string]any{"box": f.boxes[seg[1]], "address": f.boxes[seg[1]] + "@mail.test", "app_id": seg[1]})
	case seg[0] == "dns" && len(seg) == 1:
		send(200, map[string]any{"domain": "mail.test", "host": "mail.mail.test", "dkim": true, "records": []map[string]string{
			{"type": "MX", "name": "mail.test", "value": "10 mail.mail.test.", "why": "Mail for the domain comes to this server."},
			{"type": "TXT", "name": "luna._domainkey.mail.test", "value": "v=DKIM1; k=rsa; p=MIIB", "why": "DKIM: the public key the server's letters are signed with."}}})
	case seg[0] == "unseen" && len(seg) == 1:
		total := 0
		for _, app := range in["apps"].([]any) {
			for _, l := range f.letters[f.boxes[app.(string)]] {
				if l["folder"] == "INBOX" && l["seen"] != true {
					total++
				}
			}
		}
		f.unseenAsked++
		send(200, map[string]any{"total": total})
	case seg[0] == "system" && len(seg) == 2 && seg[1] == "send":
		f.system = append(f.system, in)
		send(202, map[string]any{"recipients": 1})
	case seg[0] != "mailboxes" || len(seg) < 2:
		send(404, map[string]string{"error": "no route"})
	case len(seg) == 2 && r.Method == "GET":
		folders := []map[string]any{}
		for _, name := range []string{"INBOX", "Sent", "Drafts", "Archive", "Junk", "Trash"} {
			n, unseen := 0, 0
			for _, l := range f.letters[seg[1]] {
				if l["folder"] == name {
					n++
					if l["seen"] != true {
						unseen++
					}
				}
			}
			folders = append(folders, map[string]any{"name": name, "role": strings.ToLower(name), "messages": n, "unseen": unseen})
		}
		send(200, map[string]any{"box": seg[1], "address": seg[1] + "@mail.test", "folders": folders})
	case len(seg) == 3 && seg[2] == "messages":
		q := r.URL.Query()
		out := []map[string]any{}
		for _, l := range f.letters[seg[1]] {
			if l["folder"] == q.Get("folder") && (q.Get("q") == "" || strings.Contains(l["subject"].(string), q.Get("q"))) {
				row := map[string]any{} // a row says only whether there are files
				for k, v := range l {
					row[k] = v
				}
				files, _ := l["attachments"].([]map[string]any)
				row["attachments"] = len(files) > 0
				out = append(out, row)
			}
		}
		send(200, map[string]any{"folder": q.Get("folder"), "total": len(out), "messages": out})
	case len(seg) == 3 && seg[2] == "send":
		if f.refuse != "" {
			send(422, map[string]string{"error": f.refuse, "code": "invalid"})
			return
		}
		in["box"] = seg[1]
		f.sent = append(f.sent, in)
		send(202, map[string]any{"folder": "Sent", "uid": 1})
	case len(seg) == 3 && seg[2] == "drafts":
		in["box"] = seg[1]
		f.drafts = append(f.drafts, in)
		send(200, map[string]any{"folder": "Drafts", "uid": 7})
	case len(seg) == 5 && seg[2] == "messages" && seg[4] == "bulk":
		in["folder"] = seg[3]
		f.bulk = append(f.bulk, in)
		send(204, nil)
	case len(seg) == 5 && seg[2] == "folders":
		send(204, nil)
	case len(seg) >= 5 && seg[2] == "messages":
		l := f.find(seg[1], seg[3], seg[4])
		switch {
		case l == nil:
			send(404, map[string]string{"error": "No such letter.", "code": "no_letter"})
		case len(seg) == 5 && r.Method == "GET":
			if r.URL.Query().Get("peek") == "" {
				l["seen"] = true
			}
			send(200, l)
		case len(seg) == 5 && r.Method == "DELETE":
			send(204, nil)
		case len(seg) == 6 && seg[5] == "raw":
			_, _ = w.Write([]byte("Subject: raw\r\n\r\nthe letter as it came"))
		case len(seg) == 7 && seg[5] == "attachments":
			data, _ := base64.StdEncoding.DecodeString(l["_files"].([]string)[int(seg[6][0]-'0')])
			_, _ = w.Write(data)
		case len(seg) == 6 && (seg[5] == "flags" || seg[5] == "move"):
			send(204, nil)
		default:
			send(404, map[string]string{"error": "no route"})
		}
	default:
		send(404, map[string]string{"error": "no route"})
	}
}

func (f *fakeMailAPI) last() string { return f.calls[len(f.calls)-1] }

// postLetter posts the form of a letter, with files.
func postLetter(t *testing.T, c *apptest.Client, path string, fields url.Values, files map[string]string) *apptest.Response {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for k, vs := range fields {
		for _, v := range vs {
			_ = mw.WriteField(k, v)
		}
	}
	for name, content := range files {
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	return c.Do("POST", path, &b, mw.FormDataContentType())
}

func TestMessages(t *testing.T) {
	ff := newFakeFiles(t)
	mail := newFakeMailAPI(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	id := createApp(t, c, "Shop")
	base := "/apps/" + id + "/messages"

	// The section: the project's mailbox is made by asking, its address is shown.
	c.Get("/messages?project=").AssertOK().AssertSee("Messages", "Shop", `href="`+base+`"`)
	box := mail.boxes[id]
	if box == "" {
		t.Fatal("the project got no mailbox")
	}
	c.Get("/messages?project=" + id).AssertRedirect(base)
	c.Get(base).AssertOK().AssertSee(box+"@mail.test", "Inbox", "Sent", "Drafts", "Spam", "Trash", "No letters yet.", `href="`+base+`/write"`)

	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG picture"))
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF invoice"))
	mail.letters[box] = []map[string]any{
		{"folder": "INBOX", "uid": 2, "subject": "Order <42>", "from": []map[string]any{{"name": "Ann <b>", "address": "ann@example.com"}}, "to": []map[string]any{{"address": box + "@mail.test"}, {"name": "Bob", "address": "bob@example.org"}},
			"cc": []map[string]any{{"address": "cy@example.org"}}, "date": "2027-01-01T10:00:00Z", "seen": false, "attachments_": true, "snippet": "Hello there", "message_id": "two@example.com", "references": []string{"one@example.com"},
			"text": "", "html": `<p onclick="x()">Hello <img src="cid:pic1"> <img src="https://tracker.example/p.gif"></p><script>alert(1)</script>`,
			"attachments": []map[string]any{{"index": 0, "name": "pic.png", "type": "image/png", "size": 12, "inline": true, "content_id": "pic1"}, {"index": 1, "name": "invoice.pdf", "type": "application/pdf", "size": 12}},
			"_files":      []string{png, pdf}},
		{"folder": "INBOX", "uid": 1, "subject": "Plain one", "from": []map[string]any{{"address": "dan@example.com"}}, "to": []map[string]any{{"address": box + "@mail.test"}}, "date": "2027-01-01T09:00:00Z", "seen": true, "flagged": true,
			"text": "Line one\nLine <two>", "attachments": []map[string]any{}, "message_id": "one@example.com"},
		{"folder": "Trash", "uid": 5, "subject": "Old", "from": []map[string]any{{"address": "x@example.com"}}, "to": []map[string]any{}, "seen": true, "text": "x", "attachments": []map[string]any{}},
		{"folder": "Drafts", "uid": 3, "subject": "Half", "from": []map[string]any{}, "to": []map[string]any{{"address": "zed@example.com"}}, "bcc": []map[string]any{{"address": "boss@example.com"}}, "seen": true, "text": "Dear Zed",
			"attachments": []map[string]any{{"index": 0, "name": "plan.pdf", "type": "application/pdf", "size": 12}}, "_files": []string{pdf}},
	}

	// A folder: who, subject (escaped), unread in bold, the count on the folder.
	body := c.Get(base).AssertOK().AssertSee("Order &lt;42&gt;", "Ann &lt;b&gt;", "Hello there", "Plain one", `href="`+base+`/INBOX/2"`, "<strong>1</strong>").Body.String()
	if strings.Contains(body, "Ann <b>") || strings.Contains(body, "Old") {
		t.Fatal("a name was not escaped, or a letter of another folder is listed")
	}
	c.Get(base+"?folder=Trash").AssertOK().AssertSee("Old", "Empty the folder")
	c.Get(base+"?folder=Drafts").AssertOK().AssertSee("Half", "zed@example.com", `href="`+base+`/write?draft=3"`)
	c.Get(base + "?q=Plain").AssertOK().AssertSee("Plain one").AssertDontSee("Order &lt;42&gt;")
	if !strings.Contains(mail.last(), "q=Plain") {
		t.Fatalf("the search did not reach the mail server: %s", mail.last())
	}
	c.Get("/messages?project=" + id + "&q=Plain").AssertRedirect(base + "?q=Plain")

	// A letter with HTML: the page never holds the sender's markup, only a
	// frame without rights; the attachment is a link; pictures from outside are asked about.
	body = c.Get(base+"/INBOX/2").AssertOK().AssertSee("Order &lt;42&gt;", "ann@example.com", "bob@example.org", "cy@example.org", `src="`+base+`/INBOX/2/html"`, `sandbox="allow-popups allow-popups-to-escape-sandbox"`,
		`href="`+base+`/INBOX/2/files/1"`, "invoice.pdf", "Show pictures", "Reply to all", `write?reply=INBOX%2f2`, `write?forward=INBOX%2f2`).Body.String()
	if strings.Contains(body, "alert(1)") || strings.Contains(body, "tracker.example") || strings.Contains(body, "pic.png") {
		t.Fatal("the sender's HTML is in the dashboard's page (or an inline picture is listed as a file)")
	}
	frame := c.Get(base + "/INBOX/2/html").AssertOK()
	csp := frame.Header().Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "sandbox allow-popups allow-popups-to-escape-sandbox;") || strings.Contains(csp, "allow-scripts") || strings.Contains(csp, "allow-same-origin") ||
		!strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "img-src data:;") || frame.Header().Get("X-Content-Type-Options") != "nosniff" ||
		frame.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("the frame's policy: %q", csp)
	}
	frame.AssertSee(`src="data:image/png;base64,`+png+`"`, "tracker.example")
	if with := c.Get(base + "/INBOX/2/html?pictures=1").AssertOK().Header().Get("Content-Security-Policy"); !strings.Contains(with, "img-src data: https: http:;") {
		t.Fatalf("with pictures: %q", with)
	}
	c.Get(base + "/INBOX/2?pictures=1").AssertOK().AssertSee(`/INBOX/2/html?pictures=1"`).AssertDontSee("Show pictures")
	c.Get(base + "/INBOX/1/html").AssertNotFound()

	// A plain letter is text, escaped.
	c.Get(base+"/INBOX/1").AssertOK().AssertSee("Line one\nLine &lt;two&gt;", "Not important").AssertDontSee("<iframe")

	// Files are downloads.
	file := c.Get(base + "/INBOX/2/files/1").AssertOK()
	if file.Body.String() != "%PDF invoice" || !strings.HasPrefix(file.Header().Get("Content-Disposition"), "attachment;") || !strings.Contains(file.Header().Get("Content-Disposition"), "invoice.pdf") ||
		file.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("the file: %q %v", file.Body.String(), file.Header())
	}
	c.Get(base + "/INBOX/2/files/9").AssertNotFound()
	// An attachment is saved into the project's Files: the Mail folder, private.
	c.Get(base+"/INBOX/2").AssertSee(`action="`+base+`/INBOX/2/files/1/save"`)
	c.Post(base+"/INBOX/2/files/1/save", nil).AssertRedirect(base + "/INBOX/2?did=file-saved")
	dir, saved := ff.byName("Mail"), ff.byName("invoice.pdf")
	if dir == nil || saved == nil || saved["folder_id"] != dir["id"] || saved["visibility"] != "private" {
		t.Fatalf("the saved attachment: folder %v, file %v", dir, saved)
	}
	c.Get(base + "/INBOX/2?did=file-saved").AssertSee("in the Mail folder")
	c.Post(base+"/INBOX/2/files/9/save", nil).AssertNotFound()
	if raw := c.Get(base + "/INBOX/2/raw").AssertOK(); !strings.Contains(raw.Header().Get("Content-Disposition"), "letter-2.eml") || raw.Header().Get("Content-Type") != "message/rfc822" {
		t.Fatalf("raw: %v", raw.Header())
	}
	c.Get(base + "/INBOX/99").AssertNotFound()
	c.Get(base + "/Nope/1").AssertNotFound()

	// What is done with a letter.
	c.Post(base+"/INBOX/1/do", url.Values{"action": {"unread"}}).AssertRedirect(base + "?did=unread")
	c.Post(base+"/INBOX/1/do", url.Values{"action": {"flag"}}).AssertRedirect(base + "/INBOX/1")
	if mail.last() != "POST /mailboxes/"+box+"/messages/INBOX/1/flags" {
		t.Fatalf("flag: %s", mail.last())
	}
	c.Post(base+"/INBOX/1/do", url.Values{"action": {"move"}, "folder": {"Archive"}}).AssertRedirect(base + "?did=moved")
	c.Post(base+"/INBOX/1/do", url.Values{"action": {"move"}, "folder": {"Sent"}}).AssertStatus(422)
	c.Post(base+"/Trash/5/do", url.Values{"action": {"delete"}}).AssertRedirect(base + "?folder=Trash&did=deleted")
	if mail.last() != "DELETE /mailboxes/"+box+"/messages/Trash/5" {
		t.Fatalf("delete: %s", mail.last())
	}
	c.Post(base+"/INBOX/1/do", url.Values{"action": {"explode"}}).AssertStatus(422)
	c.Post(base+"/empty", url.Values{"folder": {"Trash"}}).AssertRedirect(base + "?folder=Trash&did=emptied")
	c.Post(base+"/empty", url.Values{"folder": {"INBOX"}}).AssertStatus(422)

	// Writing: a new letter with a file goes from the project's mailbox, under the project's name.
	c.Get(base+"/write").AssertOK().AssertSee("New letter", box+"@mail.test", `enctype="multipart/form-data"`)
	postLetter(t, c, base+"/send", url.Values{"to": {"Zed <zed@example.com>, amy@example.org"}, "bcc": {"boss@example.com"}, "subject": {"Hello"}, "text": {"Hi!"}, "do": {"send"}}, map[string]string{"note.txt": "a note"}).
		AssertRedirect(base + "?did=sent")
	s := mail.sent[0]
	if s["box"] != box || s["from_name"] != "Shop" || len(s["to"].([]any)) != 2 || s["to"].([]any)[0] != "Zed <zed@example.com>" || s["bcc"].([]any)[0] != "boss@example.com" || s["subject"] != "Hello" || s["text"] != "Hi!" {
		t.Fatalf("sent: %v", s)
	}
	if at := s["attachments"].([]any)[0].(map[string]any); at["name"] != "note.txt" || at["content"] != base64.StdEncoding.EncodeToString([]byte("a note")) {
		t.Fatalf("the file: %v", at)
	}
	c.Get(base + "?did=sent").AssertOK().AssertSee("handed to the mail server")
	// Nobody to send to, no subject: the form comes back with what was typed.
	postLetter(t, c, base+"/send", url.Values{"text": {"Typed already"}, "do": {"send"}}, nil).AssertStatus(422).AssertSee("Say who the letter is for.", "Give the letter a subject.", "Typed already")
	mail.refuse = `"nobody" in to is not an email address.`
	postLetter(t, c, base+"/send", url.Values{"to": {"nobody"}, "subject": {"x"}, "text": {"Typed already"}, "do": {"send"}}, nil).AssertStatus(422).AssertSee("is not an email address.", "Typed already")
	mail.refuse = ""
	if len(mail.sent) != 1 {
		t.Fatalf("sent: %d", len(mail.sent))
	}

	// A reply: to the sender, quoted, in the thread; to all adds the others but not the project itself.
	c.Get(base+"/write?reply=INBOX/1").AssertOK().AssertSee(`value="dan@example.com"`, `value="Re: Plain one"`, "&gt; Line one\n&gt; Line &lt;two&gt;")
	all := c.Get(base+"/write?reply=INBOX/2&all=1").AssertOK().AssertSee(`value="Ann &lt;b&gt; &lt;ann@example.com&gt;"`, `Bob &lt;bob@example.org&gt;, cy@example.org`, "&gt; Hello").Body.String()
	if strings.Contains(all, `value="`+box+`@mail.test`) || strings.Contains(all, "alert(1)") {
		t.Fatal("a reply to all writes to the project itself, or quotes a script")
	}
	postLetter(t, c, base+"/send", url.Values{"to": {"ann@example.com"}, "subject": {"Re: Order"}, "text": {"Thanks"}, "mode": {"reply"}, "folder": {"INBOX"}, "uid": {"2"}, "do": {"send"}}, nil).AssertRedirect(base + "?did=sent")
	s = mail.sent[1]
	if s["in_reply_to"] != "two@example.com" || len(s["references"].([]any)) != 2 || s["answers"].(map[string]any)["uid"] != 2.0 || s["attachments"] != nil {
		t.Fatalf("the reply: %v", s)
	}

	// A forward carries the files that stay ticked.
	c.Get(base+"/write?forward=INBOX/2").AssertOK().AssertSee(`value="Fwd: Order &lt;42&gt;"`, "Forwarded message", `name="keep" value="1" checked`, "invoice.pdf")
	postLetter(t, c, base+"/send", url.Values{"to": {"zed@example.com"}, "subject": {"Fwd: Order"}, "text": {"See below"}, "mode": {"forward"}, "folder": {"INBOX"}, "uid": {"2"}, "keep": {"1"}, "do": {"send"}}, nil).AssertRedirect(base + "?did=sent")
	s = mail.sent[2]
	if at := s["attachments"].([]any); len(at) != 1 || at[0].(map[string]any)["name"] != "invoice.pdf" || at[0].(map[string]any)["content"] != pdf || s["in_reply_to"] != nil {
		t.Fatalf("the forward: %v", s)
	}

	// A draft: opened with what it had, saved in place of itself, then sent.
	c.Get(base+"/write?draft=3").AssertOK().AssertSee(`value="zed@example.com"`, `value="boss@example.com"`, `value="Half"`, "Dear Zed", "plan.pdf")
	postLetter(t, c, base+"/send", url.Values{"to": {"zed@example.com"}, "subject": {"Half"}, "text": {"Dear Zed, more"}, "mode": {"draft"}, "folder": {"Drafts"}, "uid": {"3"}, "keep": {"0"}, "do": {"draft"}}, nil).
		AssertRedirect(base + "?folder=Drafts&did=saved")
	if d := mail.drafts[0]; d["draft"] != 3.0 || d["text"] != "Dear Zed, more" || len(d["attachments"].([]any)) != 1 || len(mail.sent) != 3 {
		t.Fatalf("the draft: %v", d)
	}
	postLetter(t, c, base+"/send", url.Values{"subject": {""}, "text": {"just a thought"}, "do": {"draft"}}, nil).AssertRedirect(base + "?folder=Drafts&did=saved")
	postLetter(t, c, base+"/send", url.Values{"to": {"zed@example.com"}, "subject": {"Half"}, "text": {"Done"}, "mode": {"draft"}, "folder": {"Drafts"}, "uid": {"3"}, "do": {"send"}}, nil).AssertRedirect(base + "?did=sent")
	if s = mail.sent[3]; s["draft"] != 3.0 || s["attachments"] != nil {
		t.Fatalf("the sent draft: %v", s)
	}

	// The ticked letters: one request to the mail server for all of them.
	c.Get(base).AssertOK().AssertSee(`action="`+base+`/bulk"`, `name="uid" value="2"`, `id="tick-all"`, `value="move:Archive"`, "With the ticked:")
	c.Get(base+"?folder=Drafts").AssertOK().AssertDontSee(`value="move:Archive"`, `value="seen"`).AssertSee(`value="delete"`)
	c.Post(base+"/bulk", url.Values{"folder": {"INBOX"}, "uid": {"2", "1", "x", "-4"}, "action": {"seen"}}).AssertRedirect(base + "?did=done")
	c.Post(base+"/bulk", url.Values{"folder": {"INBOX"}, "uid": {"2"}, "action": {"move:Archive"}}).AssertRedirect(base + "?did=moved")
	c.Post(base+"/bulk", url.Values{"folder": {"Trash"}, "uid": {"5"}, "action": {"delete"}}).AssertRedirect(base + "?folder=Trash&did=deleted")
	if len(mail.bulk) != 3 || len(mail.bulk[0]["uids"].([]any)) != 2 || mail.bulk[0]["action"] != "seen" || mail.bulk[1]["action"] != "move" || mail.bulk[1]["to"] != "Archive" || mail.bulk[2]["folder"] != "Trash" {
		t.Fatalf("bulk: %v", mail.bulk)
	}
	c.Post(base+"/bulk", url.Values{"folder": {"INBOX"}, "action": {"seen"}}).AssertRedirect(base + "?did=none")
	c.Get(base + "?did=none").AssertOK().AssertSee("Tick the letters first.")
	for _, bad := range []string{"move:Sent", "move:INBOX", "move:Nope", "explode"} {
		c.Post(base+"/bulk", url.Values{"folder": {"INBOX"}, "uid": {"1"}, "action": {bad}}).AssertStatus(422)
	}
	c.Post(base+"/bulk", url.Values{"folder": {"Nope"}, "uid": {"1"}, "action": {"seen"}}).AssertNotFound()
	if len(mail.bulk) != 3 {
		t.Fatalf("a refused bulk action reached the mail server: %v", mail.bulk[3:])
	}

	// A formatted letter: the HTML the editor made is sent with a text to read; a draft's HTML is on
	// the form only as text (the page's script cleans it before it becomes markup).
	postLetter(t, c, base+"/send", url.Values{"to": {"zed@example.com"}, "subject": {"Formatted"}, "text": {""}, "html": {"<p>Hello <b>Zed</b></p><p>Bye</p>"}, "do": {"send"}}, nil).AssertRedirect(base + "?did=sent")
	if s = mail.sent[len(mail.sent)-1]; s["html"] != "<p>Hello <b>Zed</b></p><p>Bye</p>" || s["text"] != "Hello Zed\nBye" {
		t.Fatalf("the formatted letter: %q / %q", s["html"], s["text"])
	}
	mail.letters[box] = append(mail.letters[box], map[string]any{"folder": "Drafts", "uid": 9, "subject": "Rich", "from": []map[string]any{}, "to": []map[string]any{}, "seen": true, "text": "Hi",
		"html": `<p>Hi <img src=x onerror="alert(1)"></p><script>alert(2)</script>`, "attachments": []map[string]any{}})
	rich := c.Get(base+"/write?draft=9").AssertOK().AssertSee(`<textarea id="rt-source" hidden>&lt;p&gt;Hi &lt;img src=x onerror=&#34;alert(1)&#34;&gt;&lt;/p&gt;&lt;script&gt;alert(2)&lt;/script&gt;</textarea>`, `id="rt-body" contenteditable="true"`).Body.String()
	if strings.Contains(rich, `<img src=x`) || strings.Contains(rich, "<script>alert(2)") {
		t.Fatal("a draft's HTML is in the page as markup")
	}
	c.Get(base+"/write").AssertOK().AssertSee(`<textarea id="rt-source" hidden></textarea>`, "Formatting")

	// Another developer reaches nothing of this project, and the mail server is not even asked.
	d := developer(t, apptest.New(t, app), "bob@example.com")
	n, sentBefore := len(mail.calls), len(mail.sent)
	for _, p := range []string{base, base + "/INBOX/2", base + "/INBOX/2/html", base + "/INBOX/2/files/1", base + "/INBOX/2/raw", base + "/write", base + "/write?reply=INBOX/2"} {
		d.Get(p).AssertNotFound()
	}
	d.Post(base+"/INBOX/2/do", url.Values{"action": {"delete"}}).AssertNotFound()
	d.Post(base+"/empty", url.Values{"folder": {"Trash"}}).AssertNotFound()
	postLetter(t, d, base+"/send", url.Values{"to": {"x@example.com"}, "subject": {"x"}, "do": {"send"}}, nil).AssertNotFound()
	if len(mail.calls) != n || len(mail.sent) != sentBefore {
		t.Fatalf("another developer's requests reached the mail server: %v", mail.calls[n:])
	}
	d.Get("/messages").AssertOK().AssertSee("Create your first project")
	apptest.New(t, app).Get(base).AssertRedirect()
	apptest.New(t, app).Get("/messages").AssertRedirect()

	// The sidebar counts the unread letters of the developer's projects, asking the mail server once in a while.
	mail.letters[box] = append(mail.letters[box], map[string]any{"folder": "INBOX", "uid": 20, "subject": "New", "from": []map[string]any{{"address": "n@example.com"}}, "to": []map[string]any{}, "seen": false, "text": "x", "attachments": []map[string]any{}},
		map[string]any{"folder": "INBOX", "uid": 21, "subject": "Newer", "from": []map[string]any{{"address": "n@example.com"}}, "to": []map[string]any{}, "seen": false, "text": "x", "attachments": []map[string]any{}})
	c.Post(base+"/bulk", url.Values{"folder": {"INBOX"}, "uid": {"1"}, "action": {"flag"}}).AssertRedirect(base + "?did=done") // what the developer does makes the count fresh
	asked := mail.unseenAsked
	c.Get("/apps").AssertOK().AssertSee(`<span class="nav-badge" title="Unread letters: 2">2</span>`)
	c.Get("/files").AssertOK().AssertSee(`class="nav-badge"`)
	if mail.unseenAsked != asked+1 {
		t.Fatalf("the mail server was asked for the count %d times for two pages", mail.unseenAsked-asked)
	}
	c.Get(base + "/INBOX/20").AssertOK() // reading one
	c.Get("/apps").AssertOK().AssertSee(`title="Unread letters: 1">1</span>`)
	d.Get("/apps").AssertOK().AssertDontSee(`class="nav-badge"`)

	// The sidebar and the texts in Russian.
	c.WithHeader("Accept-Language", "ru").Get(base).AssertOK().AssertSee("Сообщения", "Входящие", "Отправленные", "Корзина", "Написать")
}

func TestMessagesWithoutMail(t *testing.T) {
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	id := createApp(t, c, "Shop")
	c.Get("/messages?project=").AssertOK().AssertSee("The mail server is not connected to this dashboard")
	c.Get("/apps/" + id + "/messages").AssertStatus(502).AssertSee("The mail server is not connected to this dashboard")
	c.Post("/apps/"+id+"/messages/send", url.Values{"to": {"x@example.com"}}).AssertStatus(502)
}

// The mail domain's DNS records are shown to this Luna's administrators only.
func TestMessagesDNS(t *testing.T) {
	newFakeMailAPI(t)
	app := newApp(t)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	createApp(t, c, "Shop")
	c.Get("/messages/dns").AssertNotFound()
	c.Get("/messages?project=").AssertOK().AssertDontSee(`href="/messages/dns"`)
	makeAdmin(t, app, "ann@example.com")
	c.Get("/messages?project=").AssertOK().AssertSee(`href="/messages/dns"`)
	c.Get("/messages/dns").AssertOK().AssertSee("DNS of the mail domain", "luna._domainkey.mail.test", "v=DKIM1; k=rsa; p=MIIB", "10 mail.mail.test.", "mail.mail.test")
	c.WithHeader("Accept-Language", "ru").Get("/messages/dns").AssertOK().AssertSee("DNS почтового домена", "DKIM: открытый ключ")
	apptest.New(t, app).Get("/messages/dns").AssertRedirect()
}
