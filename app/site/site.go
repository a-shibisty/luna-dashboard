// Package site is the dashboard's public site: the landing page's settings,
// the guides (/docs), the terms and the privacy policy, and what crawlers
// and language models read (robots.txt, sitemap.xml, llms.txt).
package site

import (
	"bufio"
	"io/fs"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Config is the site's settings, from the environment.
type Config struct {
	// URL is the dashboard's public address (APP_URL), without a slash at the end.
	URL string
	// AnalyticsID is a Google Analytics 4 measurement id (G-…), "" for none.
	AnalyticsID string
	// TagManagerID is a Google Tag Manager container id (GTM-…), "" for none.
	TagManagerID string
	// Operator runs the service (the terms and the policy name them), and
	// Email is where people write to.
	Operator, Email string
	// Services are the public addresses of luna-auth, -pages, -files and
	// -forms that the guides show.
	Services map[string]string
	// Updated is the date the terms and the policy carry.
	Updated string
	// A11y is the accessibility widget of the pages (the one every Luna
	// site gets), and Co2 whether the carbon badge is shown at the bottom.
	A11y A11y
	Co2  bool
}

// A11y is the All in One Accessibility widget (Skynet Technologies): on
// unless A11Y_WIDGET is off; the vendor's servers of a region, the colour
// and the corner of its button, and a paid subscription's key.
type A11y struct {
	Enabled                        bool
	Region, Color, Position, Token string
}

var (
	a11yColor    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	a11yToken    = regexp.MustCompile(`^[A-Za-z0-9_-]{0,200}$`)
	a11yPosition = map[string]bool{"top_left": true, "top_center": true, "top_right": true, "middle_left": true, "middle_right": true, "bottom_left": true, "bottom_center": true, "bottom_right": true}
)

// URL is the widget's script, in the vendor's format (the colour with its
// # as it is), the same luna-pages puts on the sites.
func (a A11y) URL() string {
	host := "www"
	if a.Region == "eu" {
		host = "eu"
	}
	return "https://" + host + ".skynettechnologies.com/accessibility/js/all-in-one-accessibility-js-widget-minify.js?colorcode=" + a.Color + "&token=" + a.Token + "&position=" + a.Position
}

func off(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "off", "false", "no":
		return true
	}
	return false
}

var (
	measurementID = regexp.MustCompile(`^G-[A-Z0-9]{4,20}$`)
	containerID   = regexp.MustCompile(`^GTM-[A-Z0-9]{4,12}$`)
)

// FromEnv reads GOOGLE_ANALYTICS_ID, GOOGLE_TAG_MANAGER_ID, LEGAL_OPERATOR, LEGAL_EMAIL,
// A11Y_WIDGET / A11Y_REGION / A11Y_COLOR / A11Y_POSITION / A11Y_TOKEN, CO2_BADGE,
// LEGAL_UPDATED and PUBLIC_{AUTH,PAGES,FILES,FORMS}_URL; appURL is APP_URL.
// A service's address defaults to the dashboard's with its first label
// swapped (dashboard.example.com → auth.example.com), or its local port.
func FromEnv(appURL string) Config {
	c := Config{
		URL:          strings.TrimRight(appURL, "/"),
		AnalyticsID:  strings.TrimSpace(os.Getenv("GOOGLE_ANALYTICS_ID")),
		TagManagerID: strings.TrimSpace(os.Getenv("GOOGLE_TAG_MANAGER_ID")),
		Operator:     strings.TrimSpace(os.Getenv("LEGAL_OPERATOR")),
		Email:        strings.TrimSpace(os.Getenv("LEGAL_EMAIL")),
		Updated:      strings.TrimSpace(os.Getenv("LEGAL_UPDATED")),
		Services:     map[string]string{},
	}
	c.Co2 = !off(os.Getenv("CO2_BADGE"))
	c.A11y = A11y{Enabled: !off(os.Getenv("A11Y_WIDGET")), Region: strings.ToLower(strings.TrimSpace(os.Getenv("A11Y_REGION"))),
		Color: strings.TrimSpace(os.Getenv("A11Y_COLOR")), Position: strings.TrimSpace(os.Getenv("A11Y_POSITION")), Token: strings.TrimSpace(os.Getenv("A11Y_TOKEN"))}
	if c.A11y.Region != "eu" {
		c.A11y.Region = "us"
	}
	if !a11yColor.MatchString(c.A11y.Color) {
		c.A11y.Color = "#1976d2"
	}
	if !a11yPosition[c.A11y.Position] {
		c.A11y.Position = "bottom_right"
	}
	if !a11yToken.MatchString(c.A11y.Token) {
		c.A11y.Token = ""
	}
	if !measurementID.MatchString(c.AnalyticsID) {
		c.AnalyticsID = ""
	}
	if !containerID.MatchString(c.TagManagerID) {
		c.TagManagerID = ""
	}
	if c.Operator == "" {
		c.Operator = "the operator of " + hostOf(c.URL)
	}
	if c.Updated == "" {
		c.Updated = "2026-11-30"
	}
	ports := map[string]int{"auth": 8081, "pages": 8082, "files": 8083, "forms": 8084}
	for name, port := range ports {
		if v := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_"+strings.ToUpper(name)+"_URL")), "/"); v != "" {
			c.Services[name] = v
			continue
		}
		c.Services[name] = serviceURL(c.URL, name, port)
	}
	return c
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return "this site"
}

func serviceURL(app, name string, port int) string {
	u, err := url.Parse(app)
	if err != nil || u.Host == "" {
		return "https://" + name + ".example.com"
	}
	host := u.Hostname()
	if host == "localhost" || host == "127.0.0.1" {
		return u.Scheme + "://" + host + ":" + strconv.Itoa(port)
	}
	if first, rest, ok := strings.Cut(host, "."); ok && first == "dashboard" {
		return u.Scheme + "://" + name + "." + rest
	}
	return u.Scheme + "://" + name + "." + host
}

// Doc is a guide or a legal page: Markdown with a header of "key: value"
// lines between "---" lines (title, description).
type Doc struct {
	Slug, Title, Description string
	Lang                     string // the language it is in (English when the asked one has no copy)
	Source                   string // the Markdown, placeholders filled in
	order                    int
}

// Content reads the guides and the legal pages from content/<lang>/docs
// and content/<lang>/legal (resources.Content).
type Content struct {
	FS  fs.FS
	Cfg Config
}

// Docs are the guides in a language (English for the ones without a
// copy), in their files' order (01-…, 02-…).
func (c Content) Docs(lang string) []Doc {
	var out []Doc
	for _, slug := range c.slugs() {
		if d, ok := c.Doc(lang, slug); ok {
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b Doc) int { return a.order - b.order })
	return out
}

// slugs are the English guides' slugs (every guide has an English copy).
func (c Content) slugs() []string {
	entries, _ := fs.ReadDir(c.FS, "content/en/docs")
	var out []string
	for _, e := range entries {
		if _, slug, ok := docFile(e.Name()); ok {
			out = append(out, slug)
		}
	}
	return out
}

// docFile splits "01-getting-started.md" into its order and slug.
func docFile(name string) (int, string, bool) {
	base, ok := strings.CutSuffix(name, ".md")
	if !ok {
		return 0, "", false
	}
	num, slug, ok := strings.Cut(base, "-")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || slug == "" {
		return 0, "", false
	}
	return n, slug, true
}

// Doc is one guide by its slug.
func (c Content) Doc(lang, slug string) (Doc, bool) {
	for _, l := range []string{lang, "en"} {
		entries, _ := fs.ReadDir(c.FS, "content/"+l+"/docs")
		for _, e := range entries {
			if n, s, ok := docFile(e.Name()); ok && s == slug {
				d, ok := c.read(path.Join("content", l, "docs", e.Name()), slug, l)
				d.order = n
				return d, ok
			}
		}
	}
	return Doc{}, false
}

// Legal is the terms ("terms") or the privacy policy ("privacy").
func (c Content) Legal(lang, name string) (Doc, bool) {
	for _, l := range []string{lang, "en"} {
		if d, ok := c.read(path.Join("content", l, "legal", name+".md"), name, l); ok {
			return d, true
		}
	}
	return Doc{}, false
}

func (c Content) read(file, slug, lang string) (Doc, bool) {
	b, err := fs.ReadFile(c.FS, file)
	if err != nil {
		return Doc{}, false
	}
	d := Doc{Slug: slug, Lang: lang}
	body := strings.ReplaceAll(string(b), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(body, "---\n"); ok {
		if head, text, ok := strings.Cut(rest, "\n---\n"); ok {
			sc := bufio.NewScanner(strings.NewReader(head))
			for sc.Scan() {
				k, v, _ := strings.Cut(sc.Text(), ":")
				switch strings.TrimSpace(k) {
				case "title":
					d.Title = c.fill(strings.TrimSpace(v))
				case "description":
					d.Description = c.fill(strings.TrimSpace(v))
				}
			}
			body = text
		}
	}
	d.Source = c.fill(strings.TrimLeft(body, "\n"))
	return d, true
}

// fill puts the settings into {{dashboard}}, {{auth}}, {{pages}},
// {{files}}, {{forms}}, {{operator}}, {{email}} and {{updated}}.
func (c Content) fill(s string) string {
	email := c.Cfg.Email
	if email == "" {
		email = "the address on " + hostOf(c.Cfg.URL)
	}
	pairs := []string{"{{dashboard}}", c.Cfg.URL, "{{operator}}", c.Cfg.Operator, "{{email}}", email, "{{updated}}", c.Cfg.Updated}
	for _, name := range []string{"auth", "pages", "files", "forms"} {
		pairs = append(pairs, "{{"+name+"}}", c.Cfg.Services[name])
	}
	return strings.NewReplacer(pairs...).Replace(s)
}
