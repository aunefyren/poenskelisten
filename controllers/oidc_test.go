package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDeriveNames(t *testing.T) {
	cases := []struct {
		given, family, name, email string
		wantFirst, wantLast        string
	}{
		{"Ada", "Lovelace", "ignored", "ada@example.com", "Ada", "Lovelace"},
		{"", "", "Grace Hopper", "grace@example.com", "Grace", "Hopper"},
		{"", "", "Cher", "cher@example.com", "Cher", ""},
		{"", "", "", "alan@example.com", "alan", ""},
		{"", "", "", "", "User", ""},
		{"  ", "  ", "  Ada  Lovelace ", "x@y.com", "Ada", "Lovelace"},
		{"", "", "Mary Jane Watson", "mj@example.com", "Mary", "Jane Watson"},
		// Characters a local registration rejects are dropped, and tag-like
		// spans are removed whole.
		{"<b>Ada</b>", "Love\"lace`", "", "ada@example.com", "Ada", "Lovelace"},
		{"", "", "<img src=x>", "x@example.com", "x", ""},
		{"", "", "Ada <i>Byron</i> Lovelace", "ada@example.com", "Ada", "Byron Lovelace"},
		{"Ada", "Lovelace <3", "", "ada@example.com", "Ada", "Lovelace 3"},
		{"<>", "\"", "Grace Hopper", "grace@example.com", "Grace", "Hopper"},
		{"<", ">", "`", "alan@example.com", "alan", ""},
		{"", "", "", "a<l>an@example.com", "a an", ""},
		{"", "", "", "<alan>@example.com", "User", ""},
		{"", "", "<>", "<>@example.com", "User", ""},
		// A family name alone doesn't leave the first name empty.
		{"", "Hopper", "Grace Hopper", "grace@example.com", "Grace", "Hopper"},
		{"", "Hopper", "", "grace@example.com", "grace", "Hopper"},
		{"<img src=x>", "Hopper", "", "grace@example.com", "grace", "Hopper"},
		{"", "Hopper", "", "", "User", "Hopper"},
	}

	for _, c := range cases {
		gotFirst, gotLast := deriveNames(c.given, c.family, c.name, c.email)
		if gotFirst != c.wantFirst || gotLast != c.wantLast {
			t.Errorf("deriveNames(%q,%q,%q,%q) = (%q,%q), want (%q,%q)",
				c.given, c.family, c.name, c.email, gotFirst, gotLast, c.wantFirst, c.wantLast)
		}
	}
}

func TestProviderNames(t *testing.T) {
	cases := []struct {
		given, family, name string
		wantFirst, wantLast string
		wantOK              bool
	}{
		{"Ada", "Lovelace", "ignored", "Ada", "Lovelace", true},
		{"", "", "Grace Hopper", "Grace", "Hopper", true},
		{"", "Hopper", "Grace", "Grace", "", true},
		{"<b>Ada</b>", "", "", "Ada", "", true},
		// No first name from the claims: never a fallback.
		{"", "", "", "", "", false},
		{"", "Hopper", "", "", "Hopper", false},
		{"<img src=x>", "", "<>", "", "", false},
	}

	for _, c := range cases {
		gotFirst, gotLast, gotOK := providerNames(c.given, c.family, c.name)
		if gotFirst != c.wantFirst || gotLast != c.wantLast || gotOK != c.wantOK {
			t.Errorf("providerNames(%q,%q,%q) = (%q,%q,%v), want (%q,%q,%v)",
				c.given, c.family, c.name, gotFirst, gotLast, gotOK, c.wantFirst, c.wantLast, c.wantOK)
		}
	}
}

func TestOIDCResolveErrorMessage(t *testing.T) {
	// Sentinel errors map to specific messages; anything else is generic.
	if msg := oidcResolveErrorMessage(database.ErrOIDCEmailNotVerified); msg == "Single sign-on failed." {
		t.Error("expected a specific message for ErrOIDCEmailNotVerified")
	}
	if msg := oidcResolveErrorMessage(database.ErrOIDCUserNotFound); msg == "Single sign-on failed." {
		t.Error("expected a specific message for ErrOIDCUserNotFound")
	}
	if msg := oidcResolveErrorMessage(database.ErrOIDCNoEmail); msg == "Single sign-on failed." {
		t.Error("expected a specific message for ErrOIDCNoEmail")
	}
	if msg := oidcResolveErrorMessage(database.ErrOIDCAccountNotConfirmed); msg == "Single sign-on failed." {
		t.Error("expected a specific message for ErrOIDCAccountNotConfirmed")
	}
	if msg := oidcResolveErrorMessage(errors.New("boom")); msg != "Single sign-on failed." {
		t.Errorf("unknown error mapped to %q, want generic message", msg)
	}
}

// TestOIDCCallbackClearsFlowCookiesBeforeRedirect covers a bug where the
// one-time state/nonce cookies were cleared via `defer` after ctx.Redirect
// had already run - too late, since gin finalizes response headers at
// redirect time, so the Set-Cookie header clearing them never reached the
// client. redirectLoginError must clear them beforehand instead.
func TestOIDCCallbackClearsFlowCookiesBeforeRedirect(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	config.ConfigFile.OIDCEnabled = false
	t.Cleanup(func() { config.ConfigFile.OIDCEnabled = false })

	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("GET", "/oidc/callback?state=abc&code=xyz", nil)
	ctx.Request.AddCookie(&http.Cookie{Name: oidcStateCookie, Value: "abc"})
	ctx.Request.AddCookie(&http.Cookie{Name: oidcNonceCookie, Value: "def"})

	OIDCCallback(ctx)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusFound)
	}

	cleared := map[string]bool{}
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			cleared[c.Name] = true
		}
	}
	if !cleared[oidcStateCookie] || !cleared[oidcNonceCookie] {
		t.Errorf("expected both flow cookies cleared in the redirect response, got: %v", w.Result().Cookies())
	}
}

func TestCookieSecure(t *testing.T) {
	restoreConfig(t)
	config.ConfigFile.PoenskelistenExternalURL = "https://wish.example.com"
	config.ConfigFile.PoenskelistenAdditionalURLs = "http://192.168.1.10:8080"

	cases := []struct {
		name, host, forwardedProto string
		tls                        bool
		want                       bool
	}{
		{name: "external https host", host: "wish.example.com", want: true},
		{name: "external host wins over a mislabelled proxy", host: "wish.example.com", forwardedProto: "http", want: true},
		{name: "plain-http LAN origin", host: "192.168.1.10:8080", want: false},
		{name: "TLS always secure", host: "192.168.1.10:8080", tls: true, want: true},
		{name: "unknown host behind an https proxy", host: "poenskelisten:8080", forwardedProto: "https, http", want: true},
		{name: "unknown host behind an http proxy", host: "poenskelisten:8080", forwardedProto: "http", want: false},
		{name: "unknown host falls back to the external URL", host: "poenskelisten:8080", want: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			target := "/"
			if c.tls {
				// httptest fills in Request.TLS for an https target.
				target = "https://" + c.host + "/"
			}
			ctx.Request = httptest.NewRequest("GET", target, nil)
			ctx.Request.Host = c.host
			if c.forwardedProto != "" {
				ctx.Request.Header.Set("X-Forwarded-Proto", c.forwardedProto)
			}
			if got := cookieSecure(ctx); got != c.want {
				t.Errorf("cookieSecure() = %v, want %v", got, c.want)
			}
		})
	}

	t.Run("http external URL is not secure", func(t *testing.T) {
		config.ConfigFile.PoenskelistenExternalURL = "http://wish.lan"
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest("GET", "/", nil)
		ctx.Request.Host = "somewhere-else"
		if cookieSecure(ctx) {
			t.Error("cookieSecure() = true with an http external URL")
		}
	})
}
