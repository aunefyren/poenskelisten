package middlewares

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/i18n"
	_ "aunefyren/poenskelisten/i18n/i18ntest" // adds the test language en-GB
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// A page of another site, or of another origin of the same site, can't use
// a visitor's browser to sign in, complete MFA or give consent. Clients that
// aren't browsers send neither header and aren't concerned.
func TestSameOrigin(t *testing.T) {
	original := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = original })
	config.ConfigFile.PoenskelistenExternalURL = "https://wishlist.example.com"
	config.ConfigFile.PoenskelistenAdditionalURLs = "http://192.168.1.10:8080"

	cases := []struct {
		name, origin, fetchSite string
		allowed                 bool
	}{
		{"not a browser", "", "", true},
		{"external URL", "https://wishlist.example.com", "", true},
		{"external URL with its default port", "https://wishlist.example.com:443", "", true},
		{"additional URL", "http://192.168.1.10:8080", "", true},
		{"another site", "https://evil.example", "", false},
		{"another origin of the same site", "https://other.example.com", "", false},
		{"plain HTTP of the external URL", "http://wishlist.example.com", "", false},
		{"opaque origin", "null", "", false},
		{"same origin without Origin", "", "same-origin", true},
		{"typed address", "", "none", true},
		{"same site without Origin", "", "same-site", false},
		{"cross site without Origin", "", "cross-site", false},
	}
	// The API answers a refusal in JSON; the consent form's page shows it as
	// plain text.
	guards := []struct {
		name        string
		handler     gin.HandlerFunc
		contentType string
	}{
		{"SameOrigin", SameOrigin(), "application/json"},
		{"SameOriginForm", SameOriginForm(), "text/plain"},
	}
	for _, m := range guards {
		for _, c := range cases {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/api/open/tokens/register", nil)
			if c.origin != "" {
				ctx.Request.Header.Set("Origin", c.origin)
			}
			if c.fetchSite != "" {
				ctx.Request.Header.Set("Sec-Fetch-Site", c.fetchSite)
			}
			m.handler(ctx)
			if allowed := !ctx.IsAborted(); allowed != c.allowed {
				t.Errorf("%s, %s: allowed = %v (status %d), want %v", m.name, c.name, allowed, w.Code, c.allowed)
			}
			if c.allowed {
				continue
			}
			if w.Code != http.StatusForbidden || !strings.HasPrefix(w.Header().Get("Content-Type"), m.contentType) || !strings.Contains(w.Body.String(), crossOriginMessage) {
				t.Errorf("%s, %s: refusal = %d %q %q, want 403 %s with the message", m.name, c.name, w.Code, w.Header().Get("Content-Type"), w.Body.String(), m.contentType)
			}
		}
	}
}

// The consent page's refusal is the page the browser shows, so it is in the
// language the browser's cookie names, or else the one it asks for.
func TestSameOriginFormAnswersInTheCookieLanguage(t *testing.T) {
	original := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = original })
	config.ConfigFile.PoenskelistenExternalURL = "https://wishlist.example.com"

	for _, c := range []struct{ cookie, accept, want string }{
		{"", "", crossOriginMessage},
		{"en-GB", "", strings.ToUpper(crossOriginMessage)},
		{"xx", "", crossOriginMessage},
		{"", "en-GB", strings.ToUpper(crossOriginMessage)},
		{"en", "en-GB", crossOriginMessage},
	} {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/oauth/consent", nil)
		ctx.Request.Header.Set("Origin", "https://evil.example")
		if c.cookie != "" {
			ctx.Request.AddCookie(&http.Cookie{Name: i18n.LanguageCookie, Value: c.cookie})
		}
		if c.accept != "" {
			ctx.Request.Header.Set("Accept-Language", c.accept)
		}
		SameOriginForm()(ctx)
		if w.Code != http.StatusForbidden || w.Body.String() != c.want {
			t.Errorf("cookie %q, Accept-Language %q: refusal = %d %q, want 403 %q", c.cookie, c.accept, w.Code, w.Body.String(), c.want)
		}
	}
}

// The external URL is configured by hand; the browser writes the origin its
// own way.
func TestSameOriginAcceptsTheExternalURLAsTyped(t *testing.T) {
	original := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = original })

	for _, external := range []string{"https://Wishlist.Example.com:443/", "https://wishlist.example.com/app"} {
		config.ConfigFile.PoenskelistenExternalURL = external
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/open/tokens/register", nil)
		ctx.Request.Header.Set("Origin", "https://wishlist.example.com")
		SameOrigin()(ctx)
		if ctx.IsAborted() {
			t.Errorf("external URL %q: its own page refused with %d", external, w.Code)
		}
	}
}
