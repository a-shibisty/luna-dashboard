// Package mailapi is the dashboard's client of Luna's mail API — the small
// API inside the stack's mail container (mail/api in the Luna repository) —
// for the Messages section: the mailbox of a project, its letters, sending.
// The mail API knows applications, not developers: callers pass only
// applications they have checked to be the signed-in developer's.
package mailapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fullstack"
	"fullstack/env"
)

// Config is how the dashboard reaches the mail API.
type Config struct {
	// URL is the mail API's address inside the stack, e.g. http://mail:8080.
	// Empty: Messages says that mail is not connected.
	URL string `env:"LUNA_MAIL_URL"`
	// Token is one of the mail container's MAIL_API_TOKENS.
	Token   string        `env:"LUNA_MAIL_TOKEN"`
	Timeout time.Duration `env:"LUNA_MAIL_TIMEOUT" default:"60s"`
}

// Errors.
var (
	// ErrNotConfigured: LUNA_MAIL_URL or LUNA_MAIL_TOKEN is not set.
	ErrNotConfigured = errors.New("the mail server is not connected (LUNA_MAIL_URL, LUNA_MAIL_TOKEN)")
	ErrNotFound      = errors.New("not found")
)

// Error is a refusal of the mail API that is for the person to read.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Folders of a mailbox, in the order they are shown.
var Folders = []string{"INBOX", "Sent", "Drafts", "Archive", "Junk", "Trash"}

// IsFolder reports whether a mailbox has such a folder.
func IsFolder(name string) bool {
	for _, f := range Folders {
		if f == name {
			return true
		}
	}
	return false
}

// Folder is a folder with its counts.
type Folder struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Messages int    `json:"messages"`
	Unseen   int    `json:"unseen"`
}

// Mailbox is a project's mailbox.
type Mailbox struct {
	Box     string   `json:"box"`
	Address string   `json:"address"`
	App     string   `json:"app_id"`
	Folders []Folder `json:"folders"`
}

// Person is a name with an address.
type Person struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// String is how a person is written in a field of a letter.
func (p Person) String() string {
	if p.Name == "" || p.Name == p.Address {
		return p.Address
	}
	if p.Address == "" {
		return p.Name
	}
	return p.Name + " <" + p.Address + ">"
}

// Attachment is a file of a letter.
type Attachment struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Size      int64  `json:"size"`
	Inline    bool   `json:"inline"`
	ContentID string `json:"content_id"`
}

// Summary is a row of a folder.
type Summary struct {
	UID         int        `json:"uid"`
	Folder      string     `json:"folder"`
	From        []Person   `json:"from"`
	To          []Person   `json:"to"`
	Subject     string     `json:"subject"`
	Date        *time.Time `json:"date"`
	Size        int64      `json:"size"`
	Snippet     string     `json:"snippet"`
	Seen        bool       `json:"seen"`
	Flagged     bool       `json:"flagged"`
	Answered    bool       `json:"answered"`
	Draft       bool       `json:"draft"`
	Attachments bool       `json:"attachments"`
}

// Page is a page of a folder.
type Page struct {
	Folder     string    `json:"folder"`
	Total      int       `json:"total"`
	Messages   []Summary `json:"messages"`
	NextBefore int       `json:"next_before"`
}

// Letter is a letter read.
type Letter struct {
	UID         int          `json:"uid"`
	Folder      string       `json:"folder"`
	Size        int64        `json:"size"`
	Seen        bool         `json:"seen"`
	Flagged     bool         `json:"flagged"`
	Answered    bool         `json:"answered"`
	From        []Person     `json:"from"`
	To          []Person     `json:"to"`
	Cc          []Person     `json:"cc"`
	Bcc         []Person     `json:"bcc"`
	ReplyTo     []Person     `json:"reply_to"`
	Subject     string       `json:"subject"`
	Date        *time.Time   `json:"date"`
	MessageID   string       `json:"message_id"`
	InReplyTo   string       `json:"in_reply_to"`
	References  []string     `json:"references"`
	Text        string       `json:"text"`
	HTML        string       `json:"html"`
	Attachments []Attachment `json:"attachments"`
}

// File is a file to send with a letter.
type File struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"` // base64
}

// Ref names a letter.
type Ref struct {
	Folder string `json:"folder"`
	UID    int    `json:"uid"`
}

// Outgoing is a letter to send or to keep as a draft.
type Outgoing struct {
	FromName   string   `json:"from_name,omitempty"`
	To         []string `json:"to"`
	Cc         []string `json:"cc,omitempty"`
	Bcc        []string `json:"bcc,omitempty"`
	Subject    string   `json:"subject"`
	Text       string   `json:"text"`
	HTML       string   `json:"html,omitempty"`
	InReplyTo  string   `json:"in_reply_to,omitempty"`
	References []string `json:"references,omitempty"`
	Files      []File   `json:"attachments,omitempty"`
	Answers    *Ref     `json:"answers,omitempty"`
	Draft      int      `json:"draft,omitempty"`
}

// Client calls the mail API.
type Client struct {
	cfg  Config
	http *http.Client
}

// New makes a client.
func New(cfg Config) *Client {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Provider puts a *Client into the container.
type Provider struct{}

// Register implements fullstack.Provider.
func (Provider) Register(app *fullstack.App) error {
	var cfg Config
	if err := env.Decode(&cfg); err != nil {
		return fmt.Errorf("mailapi: %w", err)
	}
	fullstack.Set(app, New(cfg))
	return nil
}

// Configured reports whether the mail API can be called.
func (c *Client) Configured() bool { return c.cfg.URL != "" && c.cfg.Token != "" }

// Ensure returns the mailbox of an application, which the mail server makes
// the first time it is asked.
func (c *Client) Ensure(ctx context.Context, app string) (Mailbox, error) {
	var m Mailbox
	_, err := c.do(ctx, http.MethodPut, "/apps/"+url.PathEscape(app)+"/mailbox", nil, &m)
	return m, err
}

// Mailbox returns a mailbox with its folders' counts.
func (c *Client) Mailbox(ctx context.Context, box string) (Mailbox, error) {
	var m Mailbox
	_, err := c.do(ctx, http.MethodGet, "/mailboxes/"+url.PathEscape(box), nil, &m)
	return m, err
}

// List returns a page of a folder, newest first.
func (c *Client) List(ctx context.Context, box, folder, q string, before, limit int) (Page, error) {
	v := url.Values{"folder": {folder}, "limit": {strconv.Itoa(limit)}}
	if q != "" {
		v.Set("q", q)
	}
	if before > 0 {
		v.Set("before", strconv.Itoa(before))
	}
	var p Page
	_, err := c.do(ctx, http.MethodGet, "/mailboxes/"+url.PathEscape(box)+"/messages?"+v.Encode(), nil, &p)
	return p, err
}

func letterPath(box, folder string, uid int) string {
	return "/mailboxes/" + url.PathEscape(box) + "/messages/" + url.PathEscape(folder) + "/" + strconv.Itoa(uid)
}

// Letter reads a letter; peek leaves it unread.
func (c *Client) Letter(ctx context.Context, box, folder string, uid int, peek bool) (Letter, error) {
	p := letterPath(box, folder, uid)
	if peek {
		p += "?peek=1"
	}
	var l Letter
	_, err := c.do(ctx, http.MethodGet, p, nil, &l)
	return l, err
}

// Raw returns the bytes of a letter's attachment n, or of the letter itself
// (n < 0).
func (c *Client) Raw(ctx context.Context, box, folder string, uid, n int) ([]byte, error) {
	p := letterPath(box, folder, uid) + "/raw"
	if n >= 0 {
		p = letterPath(box, folder, uid) + "/attachments/" + strconv.Itoa(n)
	}
	return c.do(ctx, http.MethodGet, p, nil, nil)
}

// Flags changes a letter's marks (nil: leave as it is).
func (c *Client) Flags(ctx context.Context, box, folder string, uid int, seen, flagged *bool) error {
	in := map[string]bool{}
	if seen != nil {
		in["seen"] = *seen
	}
	if flagged != nil {
		in["flagged"] = *flagged
	}
	_, err := c.do(ctx, http.MethodPost, letterPath(box, folder, uid)+"/flags", in, nil)
	return err
}

// Move moves a letter to another folder.
func (c *Client) Move(ctx context.Context, box, folder string, uid int, to string) error {
	_, err := c.do(ctx, http.MethodPost, letterPath(box, folder, uid)+"/move", map[string]string{"folder": to}, nil)
	return err
}

// Delete puts a letter into Trash; one that is there goes for good.
func (c *Client) Delete(ctx context.Context, box, folder string, uid int) error {
	_, err := c.do(ctx, http.MethodDelete, letterPath(box, folder, uid), nil, nil)
	return err
}

// Bulk does one thing to several letters of a folder: seen, unseen, flag,
// unflag, move (to the folder "to") or delete.
func (c *Client) Bulk(ctx context.Context, box, folder string, uids []int, action, to string) error {
	_, err := c.do(ctx, http.MethodPost, "/mailboxes/"+url.PathEscape(box)+"/messages/"+url.PathEscape(folder)+"/bulk", map[string]any{"uids": uids, "action": action, "to": to}, nil)
	return err
}

// Unseen counts the unread letters in the Inboxes of the applications.
func (c *Client) Unseen(ctx context.Context, apps []string) (int, error) {
	var out struct {
		Total int `json:"total"`
	}
	_, err := c.do(ctx, http.MethodPost, "/unseen", map[string]any{"apps": apps}, &out)
	return out.Total, err
}

// Empty empties Trash or Junk.
func (c *Client) Empty(ctx context.Context, box, folder string) error {
	_, err := c.do(ctx, http.MethodPost, "/mailboxes/"+url.PathEscape(box)+"/folders/"+url.PathEscape(folder)+"/empty", nil, nil)
	return err
}

// Send sends a letter from the mailbox.
func (c *Client) Send(ctx context.Context, box string, o Outgoing) error {
	_, err := c.do(ctx, http.MethodPost, "/mailboxes/"+url.PathEscape(box)+"/send", o, nil)
	return err
}

// System sends a letter of Luna itself (a link to set a new password)
// from the mail server's own mailbox.
func (c *Client) System(ctx context.Context, to, fromName, subject, text string) error {
	_, err := c.do(ctx, http.MethodPost, "/system/send", Outgoing{FromName: fromName, To: []string{to}, Subject: subject, Text: text}, nil)
	return err
}

// DNSRecord is a record the mail domain needs in DNS.
type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
	Why   string `json:"why"`
}

// DNS is what the mail server says its domain needs in DNS.
type DNS struct {
	Domain  string      `json:"domain"`
	Host    string      `json:"host"`
	DKIM    bool        `json:"dkim"`
	Records []DNSRecord `json:"records"`
}

// DNS returns the records the owner of the mail domain publishes.
func (c *Client) DNS(ctx context.Context) (DNS, error) {
	var d DNS
	_, err := c.do(ctx, http.MethodGet, "/dns", nil, &d)
	return d, err
}

// SaveDraft keeps an unfinished letter and returns its UID in Drafts.
func (c *Client) SaveDraft(ctx context.Context, box string, o Outgoing) (int, error) {
	var out struct {
		UID int `json:"uid"`
	}
	_, err := c.do(ctx, http.MethodPost, "/mailboxes/"+url.PathEscape(box)+"/drafts", o, &out)
	return out.UID, err
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) ([]byte, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.URL+"/internal/v1"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case res.StatusCode == http.StatusUnprocessableEntity, res.StatusCode == http.StatusRequestEntityTooLarge, res.StatusCode == http.StatusBadGateway:
		e := &Error{Status: res.StatusCode}
		var m struct{ Error, Code string }
		if json.Unmarshal(data, &m) == nil && m.Error != "" {
			e.Code, e.Message = m.Code, m.Error
			return nil, e
		}
		fallthrough
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("mail api: %d %s", res.StatusCode, strings.TrimSpace(string(data[:min(len(data), 200)])))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("mail api: %w", err)
		}
	}
	return data, nil
}
