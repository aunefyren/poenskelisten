package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/i18n"
	_ "aunefyren/poenskelisten/i18n/i18ntest" // adds the test language en-GB
	"aunefyren/poenskelisten/models"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// languageContext builds a GET request carrying the language cookie, unless
// cookie is empty.
func languageContext(t *testing.T, target string, cookie string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodGet, target, nil)
	if cookie != "" {
		ctx.Request.AddCookie(&http.Cookie{Name: LanguageCookie, Value: cookie})
	}
	return ctx, w
}

func TestRequestLanguage(t *testing.T) {
	restoreConfig(t)

	cases := []struct {
		name       string
		configured string
		cookie     string
		accept     string
		want       string
	}{
		{"no cookie, no default", "", "", "", "en"},
		{"no cookie, configured default", "en-GB", "", "", "en-GB"},
		{"cookie wins over the default", "en-GB", "en", "", "en"},
		{"cookie in another case", "", "EN-GB", "", "en-GB"},
		{"cookie without a catalog", "en-GB", "de", "", "en-GB"},
		{"cookie that isn't a tag", "en-GB", "../../etc", "", "en-GB"},
		{"Accept-Language wins over the default", "", "", "en-GB,en;q=0.5", "en-GB"},
		{"Accept-Language, English first", "en-GB", "", "en-US,en;q=0.9,en-GB;q=0.1", "en"},
		{"cookie wins over Accept-Language", "", "en", "en-GB", "en"},
		{"Accept-Language without a catalog", "en-GB", "", "de", "en-GB"},
		{"malformed Accept-Language", "en-GB", "", ";;;", "en-GB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config.ConfigFile.PoenskelistenLanguage = c.configured
			ctx, _ := languageContext(t, "/", c.cookie)
			if c.accept != "" {
				ctx.Request.Header.Set("Accept-Language", c.accept)
			}
			if got := RequestLanguage(ctx); got != c.want {
				t.Errorf("RequestLanguage() = %q, want %q", got, c.want)
			}
		})
	}
}

// Signing in brings the browser's language cookie in line with the account,
// as applyUserLanguage in web/js/i18n.js does.
func TestSyncLanguageCookie(t *testing.T) {
	cases := []struct {
		name         string
		account      string
		cookie       string
		source       string
		wantLanguage string // "-" when no cookie is written
		wantSource   string
		wantMaxAge   int
	}{
		{"account language", "en-GB", "", "", "en-GB", "account", languageCookieMaxAge},
		{"account language over a picked one", "en-GB", "en", "", "en-GB", "account", languageCookieMaxAge},
		{"account language in another case", "EN-gb", "", "", "en-GB", "account", languageCookieMaxAge},
		{"no account language, picked cookie kept", "", "en-GB", "", "-", "", 0},
		{"no account language, nothing set", "", "", "", "-", "", 0},
		{"no account language, another account's cookie dropped", "", "en-GB", "account", "", "", -1},
		{"account language without a catalog follows the default", "klingon", "en-GB", "account", "", "", -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, w := languageContext(t, "/", c.cookie)
			if c.source != "" {
				ctx.Request.AddCookie(&http.Cookie{Name: i18n.LanguageSourceCookie, Value: c.source})
			}
			syncLanguageCookie(ctx, models.User{Language: c.account})

			written := map[string]*http.Cookie{}
			for _, cookie := range w.Result().Cookies() {
				written[cookie.Name] = cookie
			}
			language, source := written[LanguageCookie], written[i18n.LanguageSourceCookie]
			if c.wantLanguage == "-" {
				if len(written) != 0 {
					t.Fatalf("cookies written: %v, want none", w.Header().Values("Set-Cookie"))
				}
				return
			}
			if language == nil || source == nil {
				t.Fatalf("cookies written: %v, want both language cookies", w.Header().Values("Set-Cookie"))
			}
			if language.Value != c.wantLanguage || source.Value != c.wantSource {
				t.Errorf("cookies = %q, %q, want %q, %q", language.Value, source.Value, c.wantLanguage, c.wantSource)
			}
			for _, cookie := range []*http.Cookie{language, source} {
				if cookie.MaxAge != c.wantMaxAge || cookie.Path != "/" || cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
					t.Errorf("cookie %s = %+v, want max-age %d, path /, readable by scripts, SameSite=Lax", cookie.Name, cookie, c.wantMaxAge)
				}
			}
		})
	}
}

func TestCookieLanguage(t *testing.T) {
	ctx, _ := languageContext(t, "/", "")
	if got := cookieLanguage(ctx); got != "" {
		t.Errorf("cookieLanguage() without a cookie = %q, want empty", got)
	}

	ctx, _ = languageContext(t, "/", "de")
	if got := cookieLanguage(ctx); got != "" {
		t.Errorf("cookieLanguage() for a language without a catalog = %q, want empty", got)
	}

	ctx, _ = languageContext(t, "/", "EN-GB")
	if got := cookieLanguage(ctx); got != "en-GB" {
		t.Errorf("cookieLanguage() = %q, want en-GB", got)
	}
}

func TestAPIGetLocaleScript(t *testing.T) {
	restoreConfig(t)
	config.ConfigFile.PoenskelistenLanguage = ""

	ctx, w := languageContext(t, "/locales/en-GB.js", "")
	ctx.Params = gin.Params{{Key: "file", Value: "en-GB.js"}}
	APIGetLocaleScript(ctx)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "application/javascript; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", got)
	}
	body := w.Body.String()
	for _, want := range []string{`var I18N_LANGUAGE = "en-GB";`, `var I18N_DEFAULT_LANGUAGE = "en";`, `"Log in":"LOG IN"`} {
		if !strings.Contains(body, want) {
			t.Errorf("script lacks %s; body:\n%s", want, body)
		}
	}

	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	ctx, w = languageContext(t, "/locales/en-GB.js", "")
	ctx.Params = gin.Params{{Key: "file", Value: "en-GB.js"}}
	ctx.Request.Header.Set("If-None-Match", etag)
	APIGetLocaleScript(ctx)
	// Nothing is written after a 304, so gin hasn't passed the status on to
	// the recorder yet; read it from gin's writer.
	if got := ctx.Writer.Status(); got != http.StatusNotModified {
		t.Errorf("status with a matching If-None-Match = %d, want 304", got)
	}
	if w.Body.Len() != 0 {
		t.Errorf("a 304 carried a body: %q", w.Body.String())
	}

	// The default a script reports is the configured one, whatever the
	// script's own language.
	config.ConfigFile.PoenskelistenLanguage = "en-GB"
	ctx, w = languageContext(t, "/locales/en.js", "")
	ctx.Params = gin.Params{{Key: "file", Value: "en.js"}}
	APIGetLocaleScript(ctx)
	body = w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `var I18N_LANGUAGE = "en";`) || !strings.Contains(body, `var I18N_DEFAULT_LANGUAGE = "en-GB";`) {
		t.Errorf("GET /locales/en.js with en-GB configured = %d; body:\n%s", w.Code, body)
	}
}

func TestAPIGetLocaleScriptUnknownFile(t *testing.T) {
	for _, file := range []string{"de.js", "en-GB", "EN-GB.js", "en-GB.json", ".js", "../en.js"} {
		ctx, w := languageContext(t, "/locales/"+file, "")
		ctx.Params = gin.Params{{Key: "file", Value: file}}
		APIGetLocaleScript(ctx)
		if w.Code != http.StatusNotFound {
			t.Errorf("GET /locales/%s = %d, want 404", file, w.Code)
		}
	}
}
