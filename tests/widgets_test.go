package tests

import (
	"net/url"
	"strings"
	"testing"

	apptest "fullstack-testing"
)

// The accessibility widget and the carbon badge are on the dashboard's
// pages, but not where a script from elsewhere could read a secret.
func TestAccessibilityWidgetAndCarbonBadge(t *testing.T) {
	app := newApp(t)
	const widget = `<script id="aioa-adawidget" src="https://www.skynettechnologies.com/accessibility/js/all-in-one-accessibility-js-widget-minify.js?colorcode=#1976d2&amp;token=&amp;position=bottom_right" defer></script>`
	guest := apptest.New(t, app)
	for _, p := range []string{"/terms", "/login", "/register", "/password/forgot"} {
		guest.Get(p).AssertOK().AssertSee(widget, `data-gjs-co2`, `data-co2-text="{co2} g of CO₂e per view"`, `<script src="/assets/site/co2.js?v=`)
	}
	guest.WithHeader("Accept-Language", "ru").Get("/login").AssertOK().AssertSee(`data-co2-text="{co2} г CO₂e за просмотр"`)
	c := developer(t, apptest.New(t, app), "ann@example.com")
	id := createApp(t, c, "Shop")
	body := c.Get("/apps").AssertOK().AssertSee(widget, `data-gjs-co2`).Body.String()
	if strings.Count(body, "data-gjs-co2") != 1 || strings.Count(body, "aioa-adawidget") != 1 {
		t.Fatal("the badge or the widget is on the page twice")
	}
	// Not on the vault's pages, not with a new API key, not with the link of a new password.
	c.Get("/vault").AssertDontSee("aioa-adawidget", "data-gjs-co2", "/assets/site/co2.js")
	c.Get("/password/reset/"+strings.Repeat("x", 43)).AssertStatus(410).AssertDontSee("aioa-adawidget", "/assets/site/co2.js")
	c.Get("/apps/" + id + "/keys/new").AssertOK().AssertSee("aioa-adawidget")
	secret := c.Post("/apps/"+id+"/keys", url.Values{"name": {"k"}, "kind": {"server"}, "scopes": {"auth:login"}})
	if secret.Code != 200 || !strings.Contains(secret.Body.String(), "sk_") {
		t.Fatalf("the key page: %d", secret.Code)
	}
	secret.AssertDontSee("aioa-adawidget", "/assets/site/co2.js")

	// The badge's script is ours, cached for good by its hash.
	src := body[strings.Index(body, "/assets/site/co2.js"):]
	src = src[:strings.Index(src, `"`)]
	js := c.Get(src).AssertOK()
	if !strings.Contains(js.Header().Get("Content-Type"), "javascript") || !strings.Contains(js.Header().Get("Cache-Control"), "immutable") || !strings.Contains(js.Body.String(), "gjsCo2") {
		t.Fatalf("co2.js: %v", js.Header())
	}
	c.Get("/assets/site/other.js").AssertNotFound()
}

func TestAccessibilityWidgetSettings(t *testing.T) {
	t.Setenv("A11Y_REGION", "eu")
	t.Setenv("A11Y_COLOR", "#420083")
	t.Setenv("A11Y_POSITION", "bottom_left")
	t.Setenv("A11Y_TOKEN", `"><script>x`)
	t.Setenv("CO2_BADGE", "off")
	app := newApp(t)
	apptest.New(t, app).Get("/login").AssertOK().
		AssertSee(`src="https://eu.skynettechnologies.com/accessibility/js/all-in-one-accessibility-js-widget-minify.js?colorcode=#420083&amp;token=&amp;position=bottom_left"`).
		AssertDontSee("data-gjs-co2", "/assets/site/co2.js")
}

func TestAccessibilityWidgetOff(t *testing.T) {
	t.Setenv("A11Y_WIDGET", "off")
	app := newApp(t)
	apptest.New(t, app).Get("/login").AssertOK().AssertDontSee("aioa-adawidget").AssertSee("data-gjs-co2")
}
