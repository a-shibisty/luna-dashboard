package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	apptest "fullstack-testing"
)

// TestPublicPages: the fork has no landing page, guides or files for
// language models, and asks search engines to stay away.
func TestPublicPages(t *testing.T) {
	t.Setenv("GOOGLE_ANALYTICS_ID", "G-TEST12345")
	t.Setenv("LEGAL_OPERATOR", "Ann Lee")
	t.Setenv("LEGAL_EMAIL", "hello@example.com")
	app := newApp(t)
	c := apptest.New(t, app)

	c.Get("/").AssertRedirect("/login")
	for _, path := range []string{"/docs", "/docs/page-data", "/docs/page-data.md", "/ru/", "/ru/docs", "/ua/docs/forms",
		"/sitemap.xml", "/llms.txt", "/llms-full.txt", "/llm.txt"} {
		c.Get(path).AssertNotFound()
	}

	// The terms and the policy, with the operator; the sign-in links them.
	c.Get("/login").AssertOK().AssertHeader("X-Robots-Tag", "noindex, nofollow").AssertSee(`href="/terms"`, `href="/privacy"`)
	c.Get("/terms").AssertOK().AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertSee(`<body class="site">`, "Terms of service", "Ann Lee", "hello@example.com").AssertDontSee(`"/docs`, "llms.txt", "#features")
	c.Get("/privacy").AssertOK().AssertSee("Privacy policy", "luna_consent", "_ga", `id="consent"`, `data-ga="G-TEST12345"`).
		AssertDontSee(`<script async src="https://www.googletagmanager`)
	c.Get("/policy").AssertRedirect("/privacy")

	// Analytics only after the visitor agreed.
	c.WithHeader("Cookie", "luna_consent=granted").Get("/terms").AssertOK().AssertSee(`googletagmanager.com/gtag/js?id=G-TEST12345`)
	c.WithHeader("Cookie", "luna_consent=denied").Get("/terms").AssertOK().AssertSee(`id="consent" role="region"`).AssertDontSee(`<script async src="https://www.googletagmanager`)

	// Crawlers may open the public pages, to see the header there.
	c.Get("/robots.txt").AssertOK().AssertSee("Disallow: /apps").AssertDontSee("Sitemap:", "Disallow: /login", "Disallow: /terms")

	d := developer(t, apptest.New(t, app), "ann@example.com")
	d.Get("/").AssertRedirect("/pages")
	d.Get("/pages").AssertOK().AssertSee(`id="consent"`)
}

// TestTagManager: a GTM container after consent, like GA; never on the
// vault's pages.
func TestTagManager(t *testing.T) {
	t.Setenv("GOOGLE_ANALYTICS_ID", "")
	t.Setenv("GOOGLE_TAG_MANAGER_ID", "GTM-TEST123")
	app := newApp(t)
	c := apptest.New(t, app)
	c.Get("/login").AssertOK().AssertSee(`id="consent"`, `data-gtm="GTM-TEST123"`, "Google Tag Manager").AssertDontSee(`<script async src="https://www.googletagmanager`)
	c.WithHeader("Cookie", "luna_consent=granted").Get("/login").AssertOK().
		AssertSee(`<script async src="https://www.googletagmanager.com/gtm.js?id=GTM-TEST123"></script>`, `'gtm.start'`).
		AssertDontSee(`<script async src="https://www.googletagmanager.com/gtag/js`)

	d := developer(t, apptest.New(t, app), "ann@example.com").WithHeader("Cookie", "luna_consent=granted")
	d.Get("/pages").AssertOK().AssertSee("gtm.js?id=GTM-TEST123")
	d.Get("/vault/unlock").AssertOK().AssertDontSee("googletagmanager", `id="consent"`, "data-consent-open")
	d.Get("/vault/recover").AssertOK().AssertDontSee("googletagmanager")

	t.Setenv("GOOGLE_TAG_MANAGER_ID", "GTM-<script>")
	apptest.New(t, newApp(t)).Get("/login").AssertOK().AssertDontSee(`id="consent"`, "googletagmanager")
}

func TestNoAnalyticsWithoutID(t *testing.T) {
	t.Setenv("GOOGLE_ANALYTICS_ID", "")
	t.Setenv("GOOGLE_TAG_MANAGER_ID", "")
	apptest.New(t, newApp(t)).Get("/login").AssertOK().AssertDontSee(`id="consent"`, "googletagmanager")
}

// TestLanguagePrefixes: the address says a legal page's language: "/…"
// English whatever the browser or the cookie says, "/ru/…", "/ua/…".
func TestLanguagePrefixes(t *testing.T) {
	app := newApp(t)
	c := apptest.New(t, app)
	ru := c.WithHeader("Accept-Language", "ru").WithHeader("Cookie", "luna_lang=ru")
	ru.Get("/terms").AssertOK().AssertSee(`<html lang="en"`, `href="/privacy"`)

	// The language, its own links, the switch keeps the page.
	c.Get("/ru/terms").AssertOK().AssertSee(`<html lang="ru"`, `href="/ru/privacy"`)
	c.Get("/ua/terms").AssertOK().AssertSee(`<html lang="uk"`, `href="/ua/privacy"`,
		`href="/prefs?lang=ru&amp;back=%2fru%2fterms"`, `href="/prefs?lang=en&amp;back=%2fterms"`)
	c.Get("/ua/privacy").AssertOK().AssertSee(`<html lang="uk"`, "luna_consent")
	c.Get("/ua/policy").AssertRedirect("/ua/privacy")
	c.Get("/de/terms").AssertNotFound()

	// The dashboard's own pages still follow the cookie.
	d := developer(t, apptest.New(t, app), "ann@example.com")
	d.WithHeader("Cookie", "luna_lang=uk").Get("/pages").AssertOK().AssertSee(`<html lang="uk"`)
	d.Get("/prefs?lang=uk&back=/ua/terms").AssertRedirect("/ua/terms")
}

// The Ukrainian legal pages exist for every Russian one, with the
// same sections and placeholders, and /ua/ serves them.
func TestUkrainianContent(t *testing.T) {
	for _, dir := range []string{"legal"} {
		ru, _ := filepath.Glob(filepath.Join("..", "resources", "content", "ru", dir, "*.md"))
		if len(ru) == 0 {
			t.Fatal("no Russian content in", dir)
		}
		for _, p := range ru {
			uk := strings.Replace(p, string(filepath.Separator)+"ru"+string(filepath.Separator), string(filepath.Separator)+"uk"+string(filepath.Separator), 1)
			a, err1 := os.ReadFile(p)
			b, err2 := os.ReadFile(uk)
			if err1 != nil || err2 != nil {
				t.Fatalf("%s: %v %v", uk, err1, err2)
			}
			shape := func(s string) string {
				var out []string
				for _, line := range strings.Split(s, "\n") {
					if strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "```") {
						out = append(out, strings.Fields(line)[0])
					}
				}
				// Code blocks keep their placeholders; prose keeps links and inline code.
				fenced := regexp.MustCompile("(?s)```.*?```")
				for _, block := range fenced.FindAllString(s, -1) {
					out = append(out, regexp.MustCompile(`\{\{[a-z.]+\}\}`).FindAllString(block, -1)...)
				}
				out = append(out, regexp.MustCompile(`\{\{[a-z.]+\}\}|\]\([^)]+\)|`+"`[^`\n]+`").FindAllString(fenced.ReplaceAllString(s, ""), -1)...)
				return strings.Join(out, "\n")
			}
			// A picture has a copy per language (shot-files.ru.webp, shot-files.uk.webp).
			same := func(s string) string {
				return regexp.MustCompile(`(/assets/site/[a-z0-9-]+)\.(?:ru|uk)\.`).ReplaceAllString(s, "$1.xx.")
			}
			if same(shape(string(a))) != same(shape(string(b))) {
				t.Errorf("%s does not match %s (headings, code, links or placeholders)", uk, p)
			}
		}
	}
	app := newApp(t)
	c := apptest.New(t, app)
	c.Get("/ua/privacy").AssertOK().AssertSee("Політика конфіденційності", "Google Tag Manager")
	c.Get("/ua/terms").AssertOK().AssertSee("Умови використання", `href="/ua/privacy"`)
}
