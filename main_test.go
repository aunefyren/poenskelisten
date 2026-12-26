package main

import (
	"aunefyren/poenskelisten/auth"
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/controllers"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	_ "aunefyren/poenskelisten/i18n/i18ntest" // adds the test language en-GB
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	textTemplate "text/template"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrusTest "github.com/sirupsen/logrus/hooks/test"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

// TestMain drops models.BcryptCost to bcrypt's minimum, as in the controllers
// package: a login with an unknown e-mail still checks a password, and the
// rate limit tests send dozens of them.
func TestMain(m *testing.M) {
	models.BcryptCost = bcrypt.MinCost
	os.Exit(m.Run())
}

func init() {
	gin.SetMode(gin.TestMode)
	if logger.Log == nil {
		logger.Log = logrus.New()
	}
}

// withArgs swaps in a fresh flag.CommandLine and os.Args for one parseFlags
// call: parseFlags registers its flags on the global set, so calling it twice
// against the same set would panic on redefinition, and `go test` has already
// consumed os.Args for its own -test.* flags.
func withArgs(t *testing.T, args ...string) {
	t.Helper()
	origArgs, origCommandLine := os.Args, flag.CommandLine
	t.Cleanup(func() {
		os.Args, flag.CommandLine = origArgs, origCommandLine
	})
	os.Args = append([]string{"poenskelisten"}, args...)
	flag.CommandLine = flag.NewFlagSet("poenskelisten", flag.ContinueOnError)
}

func TestParseFlagsNoFlagsKeepsConfig(t *testing.T) {
	withArgs(t)
	logLevel := logger.Log.GetLevel()
	t.Cleanup(func() { logger.Log.SetLevel(logLevel) })

	in := models.ConfigStruct{
		PoenskelistenPort: 9000,
		PoenskelistenName: "Wishes",
		DBType:            "postgres",
		DBSSL:             true,
		SMTPEnabled:       true,
		MFAEnforced:       true,
	}

	out, actions, flagsProvided, err := parseFlags(in)
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if flagsProvided {
		t.Error("flagsProvided = true with no flags on the command line")
	}
	if actions != (startupActions{}) {
		t.Errorf("actions = %+v with no flags on the command line", actions)
	}
	if out != in {
		t.Errorf("config changed with no flags provided:\n got %+v\nwant %+v", out, in)
	}
}

func TestParseFlagsRecoveryActions(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		want        startupActions
		wantErr     bool
		wantPersist bool
	}{
		{
			name: "both flags, cleaned",
			args: []string{"-resetpassword", "  'Admin@Example.com' ", "-resetmfa", "\tadmin@example.com\n"},
			want: startupActions{resetPasswordEmail: "Admin@Example.com", resetMFAEmail: "admin@example.com"},
		},
		{
			name: "empty value means not requested",
			args: []string{"-resetpassword", "", "-resetmfa", "   "},
		},
		{
			name: "action flags alone don't persist config",
			args: []string{"-generateinvite", "true", "-resetmfa", "a@b.c"},
			want: startupActions{generateInvite: true, resetMFAEmail: "a@b.c"},
		},
		{
			name:        "config flag alongside still persists",
			args:        []string{"-resetmfa", "a@b.c", "-port", "9000"},
			want:        startupActions{resetMFAEmail: "a@b.c"},
			wantPersist: true,
		},
		{
			name:    "embedded newline rejected",
			args:    []string{"-resetpassword", "a@b.c\nfake log line"},
			wantErr: true,
		},
		{
			name:    "not an address rejected",
			args:    []string{"-resetmfa", "admin"},
			wantErr: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withArgs(t, c.args...)

			_, actions, flagsProvided, err := parseFlags(models.ConfigStruct{})
			if c.wantErr {
				if err == nil {
					t.Errorf("expected an error, got actions %+v", actions)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseFlags returned error: %v", err)
			}
			if actions != c.want {
				t.Errorf("actions = %+v, want %+v", actions, c.want)
			}
			if flagsProvided != c.wantPersist {
				t.Errorf("flagsProvided = %v, want %v", flagsProvided, c.wantPersist)
			}
		})
	}
}

func TestParseFlagsZeroPortFallsBackTo8080(t *testing.T) {
	withArgs(t)

	out, _, _, err := parseFlags(models.ConfigStruct{})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.PoenskelistenPort != 8080 {
		t.Errorf("PoenskelistenPort = %d, want 8080", out.PoenskelistenPort)
	}
}

func TestParseFlagsOverridesEveryField(t *testing.T) {
	withArgs(t,
		"-port", "9001",
		"-externalurl", "https://wish.example.com",
		"-additionalurls", "http://192.168.1.10:8080/, HTTP://Wish.LAN",
		"-trustedproxies", " 172.18.0.5/16, 10.0.0.1 ",
		"-timezone", "Europe/Oslo",
		"-environment", "test",
		"-testemail", "test@example.com",
		"-name", "Wishes",
		"-description", "A wishlist app",
		"-language", "EN-GB",
		"-loglevel", "debug",
		"-dbport", "5432",
		"-dbtype", "postgres",
		"-dbusername", "dbuser",
		"-dbpassword", "dbpass",
		"-dbname", "wishes",
		"-dbip", "10.0.0.2",
		"-dbssl", "TRUE",
		"-dblocation", "/data/db.sqlite",
		"-disablesmtp", "false",
		"-smtphost", "smtp.example.com",
		"-smtpport", "587",
		"-smtpusername", "smtpuser",
		"-smtppassword", "smtppass",
		"-smtpfrom", "noreply@example.com",
		"-mfaenforced", "true",
		"-mfarecoverycodes", "true",
		"-accesstokenminutes", "30",
		"-refreshtokendays", "14",
		"-maximagepixels", "12000000",
		"-ratelimitlogin", "30/15m",
		"-ratelimitmfa", "5/10m",
		"-ratelimitreset", "3/1h",
		"-ratelimitauthorize", "off",
		"-ratelimittoken", "200/1m",
		"-ratelimitregister", "5/1h",
		"-ratelimitaccount", "4/30m",
		"-oidcenabled", "true",
		"-oidcprovidername", "Authentik",
		"-oidcissuerurl", "https://idp.example.com",
		"-oidcclientid", "client",
		"-oidcclientsecret", "secret",
		"-oidcredirecturl", "https://wish.example.com/api/open/oidc/callback",
		"-oidcautocreateusers", "true",
		"-disablelocallogin", "true",
		"-mcpenabled", "true",
		"-generateinvite", "true",
	)
	logLevel := logger.Log.GetLevel()
	t.Cleanup(func() { logger.Log.SetLevel(logLevel) })

	out, actions, flagsProvided, err := parseFlags(models.ConfigStruct{})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if !flagsProvided {
		t.Error("flagsProvided = false with flags on the command line")
	}
	if !actions.generateInvite {
		t.Error("generateInvite = false with -generateinvite true")
	}

	want := models.ConfigStruct{
		PoenskelistenPort:           9001,
		PoenskelistenExternalURL:    "https://wish.example.com",
		PoenskelistenAdditionalURLs: "http://192.168.1.10:8080,http://wish.lan",
		PoenskelistenTrustedProxies: "172.18.0.0/16,10.0.0.1",
		Timezone:                    "Europe/Oslo",
		PoenskelistenEnvironment:    "test",
		PoenskelistenTestEmail:      "test@example.com",
		PoenskelistenName:           "Wishes",
		PoenskelistenDescription:    "A wishlist app",
		PoenskelistenLanguage:       "en-GB",
		PoenskelistenLogLevel:       "debug",
		DBPort:                      5432,
		DBType:                      "postgres",
		DBUsername:                  "dbuser",
		DBPassword:                  "dbpass",
		DBName:                      "wishes",
		DBIP:                        "10.0.0.2",
		DBSSL:                       true,
		DBLocation:                  "/data/db.sqlite",
		SMTPEnabled:                 true,
		SMTPHost:                    "smtp.example.com",
		SMTPPort:                    587,
		SMTPUsername:                "smtpuser",
		SMTPPassword:                "smtppass",
		SMTPFrom:                    "noreply@example.com",
		MFAEnforced:                 true,
		MFARecoveryCodesEnabled:     true,
		AccessTokenMinutes:          30,
		RefreshTokenDays:            14,
		MaxImagePixels:              12000000,
		RateLimitLogin:              "30/15m",
		RateLimitMFA:                "5/10m",
		RateLimitReset:              "3/1h",
		RateLimitAuthorize:          "off",
		RateLimitToken:              "200/1m",
		RateLimitRegister:           "5/1h",
		RateLimitAccount:            "4/30m",
		OIDCEnabled:                 true,
		OIDCProviderName:            "Authentik",
		OIDCIssuerURL:               "https://idp.example.com",
		OIDCClientID:                "client",
		OIDCClientSecret:            "secret",
		OIDCRedirectURL:             "https://wish.example.com/api/open/oidc/callback",
		OIDCAutoCreateUsers:         true,
		LocalLoginDisabled:          true,
		MCPEnabled:                  true,
	}
	if out != want {
		t.Errorf("parsed config mismatch:\n got %+v\nwant %+v", out, want)
	}
	if logger.Log.GetLevel() != logrus.DebugLevel {
		t.Errorf("logger level = %v, want debug", logger.Log.GetLevel())
	}
}

func TestParseFlagsInvalidAdditionalURLsFails(t *testing.T) {
	withArgs(t, "-additionalurls", "http://wish.lan,192.168.1.10:8080")

	_, _, _, err := parseFlags(models.ConfigStruct{PoenskelistenAdditionalURLs: "http://kept.lan"})
	if err == nil || !strings.Contains(err.Error(), "additionalurls") {
		t.Errorf("parseFlags error = %v, want an invalid -additionalurls error", err)
	}
}

func TestParseFlagsInvalidTrustedProxiesFails(t *testing.T) {
	withArgs(t, "-trustedproxies", "10.0.0.1,0.0.0.0/0")

	_, _, _, err := parseFlags(models.ConfigStruct{PoenskelistenTrustedProxies: "10.0.0.2"})
	if err == nil || !strings.Contains(err.Error(), "trustedproxies") {
		t.Errorf("parseFlags error = %v, want an invalid -trustedproxies error", err)
	}
}

func TestParseFlagsInvalidLanguageFails(t *testing.T) {
	withArgs(t, "-language", "klingon")

	_, _, _, err := parseFlags(models.ConfigStruct{PoenskelistenLanguage: "en-GB"})
	if err == nil || !strings.Contains(err.Error(), "language") {
		t.Errorf("parseFlags error = %v, want an invalid -language error", err)
	}
}

// An empty -language (e.g. an unset variable expanded by a wrapper) puts the
// default back rather than failing.
func TestParseFlagsBlankLanguageResetsToDefault(t *testing.T) {
	withArgs(t, "-language", " ")

	out, _, _, err := parseFlags(models.ConfigStruct{PoenskelistenLanguage: "en-GB"})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.PoenskelistenLanguage != "" {
		t.Errorf("PoenskelistenLanguage = %q, want empty (the default)", out.PoenskelistenLanguage)
	}
}

func TestParseFlagsOutOfRangeTokenLifetimesFail(t *testing.T) {
	cases := []struct {
		flag  string
		value string
	}{
		{"accesstokenminutes", "61"},
		{"accesstokenminutes", "-1"},
		{"refreshtokendays", "366"},
		{"refreshtokendays", "-1"},
	}
	for _, c := range cases {
		withArgs(t, "-"+c.flag, c.value)

		_, _, _, err := parseFlags(models.ConfigStruct{})
		if err == nil || !strings.Contains(err.Error(), c.flag) {
			t.Errorf("parseFlags with -%s %s error = %v, want an invalid -%s error", c.flag, c.value, err, c.flag)
		}
	}
}

func TestParseFlagsZeroTokenLifetimeResetsToDefault(t *testing.T) {
	withArgs(t, "-accesstokenminutes", "0", "-refreshtokendays", "0")

	out, _, _, err := parseFlags(models.ConfigStruct{AccessTokenMinutes: 30, RefreshTokenDays: 14})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.AccessTokenMinutes != 0 || out.RefreshTokenDays != 0 {
		t.Errorf("lifetimes = %d min / %d days, want 0 / 0 (the defaults)", out.AccessTokenMinutes, out.RefreshTokenDays)
	}
}

func TestParseFlagsInvalidRateLimitFails(t *testing.T) {
	for _, value := range []string{"20", "0/15m", "20/15", "lots"} {
		withArgs(t, "-ratelimitmfa", value)

		_, _, _, err := parseFlags(models.ConfigStruct{})
		if err == nil || !strings.Contains(err.Error(), "ratelimitmfa") {
			t.Errorf("parseFlags with -ratelimitmfa %s error = %v, want an invalid -ratelimitmfa error", value, err)
		}
	}
}

func TestParseFlagsEmptyRateLimitResetsToDefault(t *testing.T) {
	withArgs(t, "-ratelimitlogin", "")

	out, _, _, err := parseFlags(models.ConfigStruct{RateLimitLogin: "30/15m"})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.RateLimitLogin != "" {
		t.Errorf("RateLimitLogin = %q, want empty (the default)", out.RateLimitLogin)
	}
}

func TestParseFlagsOutOfRangeMaxImagePixelsFails(t *testing.T) {
	for _, value := range []string{"999999", "50000001", "-1"} {
		withArgs(t, "-maximagepixels", value)

		_, _, _, err := parseFlags(models.ConfigStruct{})
		if err == nil || !strings.Contains(err.Error(), "maximagepixels") {
			t.Errorf("parseFlags with -maximagepixels %s error = %v, want an invalid -maximagepixels error", value, err)
		}
	}
}

// The secrets come from the environment, which entrypoint.sh no longer
// copies into the process's arguments; a flag given explicitly wins.
func TestParseFlagsReadsSecretsFromTheEnvironment(t *testing.T) {
	t.Setenv("dbpassword", "db-from-env")
	t.Setenv("smtppassword", "smtp-from-env")
	t.Setenv("oidcclientsecret", "oidc-from-env")

	withArgs(t)
	out, _, provided, err := parseFlags(models.ConfigStruct{DBPassword: "db-from-config"})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.DBPassword != "db-from-env" || out.SMTPPassword != "smtp-from-env" || out.OIDCClientSecret != "oidc-from-env" || !provided {
		t.Errorf("secrets = %q %q %q (provided %v), want the environment's, to be saved", out.DBPassword, out.SMTPPassword, out.OIDCClientSecret, provided)
	}

	withArgs(t, "-dbpassword", "db-from-flag")
	out, _, _, err = parseFlags(models.ConfigStruct{})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.DBPassword != "db-from-flag" || out.SMTPPassword != "smtp-from-env" {
		t.Errorf("secrets = %q %q, want the flag's, then the environment's", out.DBPassword, out.SMTPPassword)
	}
}

// Any user who can see a process can read its arguments, so entrypoint.sh
// must leave the secrets in the environment.
func TestEntrypointKeepsSecretsOutOfArguments(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("as root, entrypoint.sh changes file owners and switches user")
	}
	script, err := os.ReadFile("entrypoint.sh")
	if err != nil {
		t.Fatalf("failed to read entrypoint.sh: %v", err)
	}
	printsArguments := strings.Replace(string(script), "set -- /app/poenskelisten", "set -- echo", 1)
	path := filepath.Join(t.TempDir(), "entrypoint.sh")
	if err := os.WriteFile(path, []byte(printsArguments), 0o700); err != nil {
		t.Fatalf("failed to write the script: %v", err)
	}

	cmd := exec.Command("sh", path, "--port", "9000")
	cmd.Env = append(os.Environ(), "dbusername=wishlist", "dbpassword=db-secret", "smtppassword=smtp-secret", "oidcclientsecret=oidc-secret")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("entrypoint.sh failed: %v", err)
	}
	arguments := string(out)
	if !strings.Contains(arguments, "--dbusername wishlist") || !strings.HasSuffix(strings.TrimSpace(arguments), "--port 9000") {
		t.Fatalf("arguments = %q, want the environment as flags, then the container's", arguments)
	}
	if strings.Contains(arguments, "secret") {
		t.Errorf("arguments = %q, want no secret", arguments)
	}
}

func TestParseFlagsDisableSMTPTrueDisablesSMTP(t *testing.T) {
	withArgs(t, "-disablesmtp", "true")

	out, _, _, err := parseFlags(models.ConfigStruct{SMTPEnabled: true})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.SMTPEnabled {
		t.Error("SMTPEnabled = true after -disablesmtp true")
	}
}

func TestParseFlagsInvalidLogLevelKeepsConfigured(t *testing.T) {
	withArgs(t, "-loglevel", "not-a-level")
	logLevel := logger.Log.GetLevel()
	t.Cleanup(func() { logger.Log.SetLevel(logLevel) })

	out, _, _, err := parseFlags(models.ConfigStruct{PoenskelistenLogLevel: "info"})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.PoenskelistenLogLevel != "info" {
		t.Errorf("PoenskelistenLogLevel = %q, want unchanged %q", out.PoenskelistenLogLevel, "info")
	}
	if logger.Log.GetLevel() != logLevel {
		t.Errorf("logger level changed to %v on an unparseable -loglevel", logger.Log.GetLevel())
	}
}

func serve(router *gin.Engine, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

// TestInitRouterServesTemplatedFrontend renders every kind of templated static
// file through the real router, which also proves each template executes
// against the data initRouter hands it (a broken template would 500 here
// rather than only in a browser).
func TestInitRouterServesTemplatedFrontend(t *testing.T) {
	router := initRouter(models.ConfigStruct{
		PoenskelistenName:        "Wishes",
		PoenskelistenCurrency:    "NOK",
		PoenskelistenDescription: "A wishlist app",
	})

	cases := []struct {
		path        string
		contentType string
	}{
		{"/", "text/html"},
		{"/login", "text/html"},
		{"/login/mfa", "text/html"},
		{"/groups/abc", "text/html"},
		{"/wishlists/abc", "text/html"},
		{"/wishlists/public/abc", "text/html"},
		{"/oauth/callback", "text/html"},
		{"/enroll", "text/html"},
		{"/account", "text/html"},
		{"/js/login.js", "application/javascript"},
		{"/js/functions.js", "application/javascript"},
		{"/service-worker.js", "application/javascript"},
		{"/manifest.json", "application/json"},
		{"/robots.txt", "text/plain"},
		{"/css/main.css", "text/css"},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			w := serve(router, http.MethodGet, c.path)
			if w.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200; body: %s", c.path, w.Code, w.Body.String())
			}
			if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, c.contentType) {
				t.Errorf("GET %s Content-Type = %q, want prefix %q", c.path, got, c.contentType)
			}
		})
	}
}

// Pages render in the language their cookie names, falling back to the
// configured default, and say so to caches.
func TestInitRouterRendersPagesInTheRequestLanguage(t *testing.T) {
	origConfig := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = origConfig })
	router := initRouter(models.ConfigStruct{})

	cases := []struct {
		name       string
		configured string
		path       string
		cookie     string
		lang       string
		dir        string
		text       string
	}{
		{"configured default", "en-GB", "/login", "", "en-GB", "ltr", "LOG IN"},
		{"cookie", "", "/login", "en-GB", "en-GB", "ltr", "LOG IN"},
		{"cookie over the default", "en-GB", "/login", "en", "en", "ltr", "Log in"},
		{"cookie without a catalog", "en-GB", "/register", "de", "en-GB", "ltr", "LOG IN"},
		{"MFA step", "", "/login/mfa", "en-GB", "en-GB", "ltr", "LOG IN"},
		{"page without a navbar", "", "/enroll", "en-GB", "en-GB", "ltr", "SET UP TWO-FACTOR AUTHENTICATION"},
		{"English", "", "/", "en", "en", "ltr", "My wishlists"},
		{"right to left", "", "/login", "ar", "ar", "rtl", i18n.T("ar", "Log in")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config.ConfigFile.PoenskelistenLanguage = c.configured
			request := httptest.NewRequest(http.MethodGet, c.path, nil)
			if c.cookie != "" {
				request.AddCookie(&http.Cookie{Name: "poenskelisten_language", Value: c.cookie})
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, request)

			if w.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", c.path, w.Code)
			}
			body := w.Body.String()
			for _, want := range []string{`<html lang="` + c.lang + `" dir="` + c.dir + `">`, `<script defer src="/locales/` + c.lang + `.js?v=`, c.text} {
				if !strings.Contains(body, want) {
					t.Errorf("GET %s lacks %s", c.path, want)
				}
			}
			if got := w.Header().Get("Vary"); got != controllers.LanguageVary {
				t.Errorf("Vary = %q, want %q", got, controllers.LanguageVary)
			}
		})
	}
}

// The default description is shown translated, in the page's meta tag and
// on the front page; one the operator wrote is shown as written.
func TestInitRouterTranslatesTheDefaultDescription(t *testing.T) {
	origConfig := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = origConfig })

	get := func(router *gin.Engine, path string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.AddCookie(&http.Cookie{Name: "poenskelisten_language", Value: "en-GB"})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, request)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, w.Code)
		}
		return w.Body.String()
	}

	router := initRouter(models.ConfigStruct{PoenskelistenDescription: "Share wishlists in a meaningful way."})
	if page := get(router, "/"); !strings.Contains(page, `<meta name="description" content="SHARE WISHLISTS IN A MEANINGFUL WAY.">`) {
		t.Error("the front page's meta description isn't translated")
	}
	if script := get(router, "/js/frontpage.js"); !strings.Contains(script, `${t("Share wishlists in a meaningful way.")}`) {
		t.Error("frontpage.js doesn't translate the default description")
	}

	router = initRouter(models.ConfigStruct{PoenskelistenDescription: "Our wishlists"})
	if page := get(router, "/"); !strings.Contains(page, `<meta name="description" content="Our wishlists">`) {
		t.Error("the operator's description isn't shown as written")
	}
	if script := get(router, "/js/frontpage.js"); !strings.Contains(script, "Our wishlists") || strings.Contains(script, "meaningful") {
		t.Error("frontpage.js doesn't show the operator's description as written")
	}
}

func TestInitRouterServesLocaleScripts(t *testing.T) {
	router := initRouter(models.ConfigStruct{})

	w := serve(router, http.MethodGet, "/locales/en-GB.js")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `var I18N_LANGUAGE = "en-GB";`) {
		t.Fatalf("GET /locales/en-GB.js = %d; body: %s", w.Code, w.Body.String())
	}
	if w := serve(router, http.MethodGet, "/locales/de.js"); w.Code != http.StatusNotFound {
		t.Errorf("GET /locales/de.js = %d, want 404", w.Code)
	}
}

// i18nScriptChecks exercises web/js/i18n.js under node: a page in
// British English with a small catalog, then a page whose catalog script
// failed to load. Each check prints a line only when it fails.
const i18nScriptChecks = `
var failures = 0;
function check(name, got, want) {
    if(got !== want) {
        failures++;
        console.log(name + ": got " + JSON.stringify(got) + ", want " + JSON.stringify(want));
    }
}

var reloads = 0;
globalThis.window = {location: {reload: function() { reloads++; }}};
// A cookie jar like a browser's: writing one cookie leaves the others, and
// max-age=0 deletes it. written keeps each cookie's last assignment.
var jar = {};
var written = {};
globalThis.document = {};
Object.defineProperty(globalThis.document, "cookie", {
    get: function() {
        return Object.keys(jar).map(function(name) { return name + "=" + jar[name]; }).join("; ");
    },
    set: function(value) {
        var pair = value.split(";")[0];
        var name = pair.substring(0, pair.indexOf("="));
        written[name] = value;
        if(/max-age=0(;|$)/.test(value)) {
            delete jar[name];
        } else {
            jar[name] = pair.substring(pair.indexOf("=") + 1);
        }
    }
});
var stored = {};
globalThis.sessionStorage = {
    getItem: function(key) { return Object.prototype.hasOwnProperty.call(stored, key) ? stored[key] : null; },
    setItem: function(key, value) { stored[key] = String(value); },
    removeItem: function(key) { delete stored[key]; }
};

check("translated", t("Log in"), "Sign in");
check("missing from the catalog", t("Groups"), "Groups");
check("placeholder", t("Hello {name}!", {name: "Ada"}), "Hi Ada!");
check("missing parameter", t("Hello {name}!"), "Hi {name}!");
check("replacement patterns stay literal", t("Price: {price}", {price: "$& $1"}), "Cost: $& $1");
check("inherited property", t("constructor"), "constructor");
check("API message", translateAPIMessage("Wish claimed."), "Wish reserved.");
check("unknown API message", translateAPIMessage("Built from parts: 3"), "Built from parts: 3");
check("API value that isn't a string", translateAPIMessage(undefined), undefined);
check("plural, one", tPlural(1, "{count} wish", "{count} wishes"), "1 present");
check("plural, other", tPlural(3, "{count} wish", "{count} wishes"), "3 presents");
check("plural, other parameters", tPlural(2, "{count} wish for {name}", "{count} wishes for {name}", {name: "Bob"}), "2 presents for Bob");
check("plural, zero", tPlural(0, "{count} wish", "{count} wishes"), "0 presents");
check("plural, the count wins over a parameter", tPlural(2, "{count} wish", "{count} wishes", {count: 9}), "2 presents");
check("plural not translated", tPlural(1, "{count} gift", "{count} gifts"), "1 gift");
check("context", t("Open", {context: "verb"}), "Unlock");
check("context not translated", t("Open", {context: "adjective"}), "Open");
check("isolated name", t("Hello {name}!", {name: isolate("Ada!")}), "Hi \u2068Ada!\u2069!");
check("isolated price", isolateLTR("499 kr"), "\u2066499 kr\u2069");
check("no nesting", t("See $t(Log in)"), "See $t(Log in)");
// i18n.Fill leaves {a, number} as text; i18next mustn't read it as a format.
check("no formats", t("Total {a, number}", {a: 5}), "Total {a, number}");
check("null parameter", t("Hello {name}!", {name: null}), "Hi !");
check("undefined parameter", t("Hello {name}!", {name: undefined}), "Hi {name}!");
check("keys keep their dots and colons", t("Groups: one. Two"), "Groups: one. Two");
I18N.changeLanguage("en");
check("English plural, one", tPlural(1, "{count} wish", "{count} wishes"), "1 wish");
check("English plural, other", tPlural(2, "{count} wish", "{count} wishes"), "2 wishes");
I18N.changeLanguage("pl");
check("Polish plural, few", tPlural(3, "{count} wish", "{count} wishes"), "3 życzenia");
check("Polish plural, many", tPlural(5, "{count} wish", "{count} wishes"), "5 życzeń");
check("Polish, a message it lacks", t("Log in"), "Log in");
I18N.changeLanguage("fr");
check("count given as text picks the French plural", tPlural("2", "{count} wish", "{count} wishes"), "2 souhaits");
check("count given as text, one", tPlural("1", "{count} wish", "{count} wishes"), "1 souhait");
I18N_LANGUAGE = "fr";
check("French numbers", formatNumber(1234.5), "1\u202f234,5");
check("French count written as French numbers", tPlural(2000, "{count} wish", "{count} wishes"), "2\u202f000 souhaits");
I18N_LANGUAGE = "en";
I18N.changeLanguage("en");
check("English numbers as before translation", formatNumber(1234.5), "1234.5");
check("English count as before translation", tPlural(2000, "{count} wish", "{count} wishes"), "2000 wishes");
check("prices to two decimals", formatNumber(0.1 + 0.2), "0.3");
check("not a number", formatNumber(null), "null");
I18N_LANGUAGE = "en-GB";
check("British numbers grouped", formatNumber(1234.5), "1,234.5");
I18N.changeLanguage("en-GB");
check("language name", languageName("en-US"), "English (US)");
check("dates in the page's language", dateLocale(), "en-GB");
check("available language", isAvailableLanguage("en-US"), true);
check("unavailable language", isAvailableLanguage("de"), false);

check("same language: no reload", applyUserLanguage("en-GB"), false);
check("saved language reloads", applyUserLanguage("en-US"), true);
check("cookie set", written.poenskelisten_language.indexOf("poenskelisten_language=en-US;") === 0, true);
check("cookie marked as from the account", jar.poenskelisten_language_from, "account");
check("reloaded once", reloads, 1);
check("no second reload for the same language", applyUserLanguage("en-US"), false);
check("still reloaded once", reloads, 1);
check("back in step: no reload", applyUserLanguage("en-GB"), false);
check("a later change reloads again", applyUserLanguage("en-US"), true);
check("reloaded twice", reloads, 2);
// An account without a language follows the server's default, "en", not the
// language the page was rendered in.
check("account on the default reloads into it", applyUserLanguage(""), true);
check("cookie set to the default", jar.poenskelisten_language, "en");
check("default marked as from the account", jar.poenskelisten_language_from, "account");
check("reloaded three times", reloads, 3);
// A language there is no catalog for any more is the default too; the
// session already tried reloading into it.
check("unknown language follows the default, once a session", applyUserLanguage("de"), false);
check("still reloaded three times", reloads, 3);
// A language picked in this browser before signing in gives way to the
// account's, the default included.
setLanguageCookie("en-US");
check("picked in the browser: not marked", jar.poenskelisten_language_from, undefined);
delete stored.language_reload;
check("picked language gives way to the default", applyUserLanguage(""), true);
check("cookie set to the default over the picked one", jar.poenskelisten_language, "en");
check("reloaded four times", reloads, 4);
// The page already is in the default: no reload, and the guard goes.
I18N_DEFAULT_LANGUAGE = "en-GB";
stored.language_reload = "en";
check("account on the default, page in it: no reload", applyUserLanguage(""), false);
check("reload guard forgotten", stored.language_reload, undefined);
check("unknown language, page in the default: no reload", applyUserLanguage("de"), false);
check("still reloaded four times", reloads, 4);
I18N_DEFAULT_LANGUAGE = "en";
setLanguageCookie("");
check("cookie cleared", written.poenskelisten_language.indexOf("poenskelisten_language=;") === 0, true);
check("cookie gone", document.cookie, "");

if(failures > 0) {
    process.exit(1);
}
`

const i18nCatalogForChecks = `
var I18N_LANGUAGE = "en-GB";
var I18N_DEFAULT_LANGUAGE = "en";
var I18N_LANGUAGES = [{"tag":"en","name":"English"},{"tag":"en-GB","name":"English (UK)"},{"tag":"en-US","name":"English (US)"}];
var I18N_RESOURCES = {
    "en": {"translation": {
        "{count} wishes_one": "{count} wish",
        "{count} wishes_other": "{count} wishes"
    }},
    "en-GB": {"translation": {
        "Log in": "Sign in",
        "Hello {name}!": "Hi {name}!",
        "Price: {price}": "Cost: {price}",
        "Wish claimed.": "Wish reserved.",
        "Open_verb": "Unlock",
        "Delete": "Remove",
        "{count} wishes_one": "{count} present",
        "{count} wishes_other": "{count} presents",
        "{count} wishes for {name}_one": "{count} present for {name}",
        "{count} wishes for {name}_other": "{count} presents for {name}"
    }},
    "fr": {"translation": {
        "{count} wishes_one": "{count} souhait",
        "{count} wishes_many": "{count} de souhaits",
        "{count} wishes_other": "{count} souhaits"
    }},
    "pl": {"translation": {
        "{count} wishes_one": "{count} życzenie",
        "{count} wishes_few": "{count} życzenia",
        "{count} wishes_many": "{count} życzeń",
        "{count} wishes_other": "{count} życzenia"
    }}
};
`

// The fallback checks run i18n.js without its catalog script.
const i18nFallbackChecks = `
var failures = 0;
function check(name, got, want) {
    if(got !== want) {
        failures++;
        console.log(name + ": got " + JSON.stringify(got) + ", want " + JSON.stringify(want));
    }
}
check("English without a catalog", t("Log in"), "Log in");
check("placeholders without a catalog", t("Hello {name}!", {name: "Ada"}), "Hello Ada!");
check("null parameter without a catalog, as with i18next", t("Hello {name}!", {name: null}), "Hello !");
check("undefined parameter without a catalog", t("Hello {name}!", {name: undefined}), "Hello {name}!");
check("count given as text without a catalog", tPlural("1", "{count} wish", "{count} wishes"), "1 wish");
check("language without a catalog", I18N_LANGUAGE, "en");
check("languages without a catalog", I18N_LANGUAGES.length, 1);
check("plural without a catalog", tPlural(1, "{count} wish", "{count} wishes"), "1 wish");
check("duration", formatDuration(15, "minute"), "15 minutes");
check("long duration, digits not grouped", formatDuration(1440, "minute"), "1440 minutes");
check("English dates follow the browser", dateLocale(), undefined);
check("date", formatDate(new Date(Date.UTC(2025, 0, 5, 12)), {day: "numeric", month: "long", year: "numeric", timeZone: "UTC"}), "January 5, 2025");
check("invalid date", formatDate("not a date", {}), "not a date");
if(failures > 0) {
    process.exit(1);
}
`

// i18nPluralAgreement checks, in node's Intl, the plural categories
// i18n.PluralCategory gives in Go; i18nPluralCases fills it in.
const i18nPluralAgreement = `
var failures = 0;
I18N_PLURAL_CASES.forEach(function(c) {
    var got = new Intl.PluralRules(c.lang).select(c.count);
    if(got !== c.want) {
        failures++;
        console.log(c.lang + " " + c.count + ": Intl " + got + ", Go " + c.want);
    }
});
if(failures > 0) {
    process.exit(1);
}
`

// i18nPluralCases is a script defining I18N_PLURAL_CASES: for each shipped
// language and a few others, the Go plural category of counts up to 200.
// Counts of a million and more are left out: newer CLDR data in browsers
// gives some languages a "many" form there (French "1 000 000 de souhaits")
// that x/text doesn't, and i18next falls back to "other" without it.
func i18nPluralCases(t *testing.T) string {
	t.Helper()
	type pluralCase struct {
		Lang  string `json:"lang"`
		Count int    `json:"count"`
		Want  string `json:"want"`
	}
	var cases []pluralCase
	langs := []string{"pl", "ru", "ar", "cs"}
	for _, language := range i18n.Languages() {
		langs = append(langs, language.Tag)
	}
	for _, lang := range langs {
		for count := 0; count <= 200; count++ {
			cases = append(cases, pluralCase{lang, count, i18n.PluralCategory(lang, count)})
		}
	}
	encoded, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	return "var I18N_PLURAL_CASES = " + string(encoded) + ";\n"
}

// TestI18nScript runs web/js/i18n.js under node, where node is installed (as
// on the CI runners); the Go toolchain alone can't execute it.
func TestI18nScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	runtime, err := os.ReadFile("web/js/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	vendored, err := os.ReadFile("web/js/vendor/i18next.min.js")
	if err != nil {
		t.Fatal(err)
	}
	// Under node, i18next's UMD build would export itself as a module;
	// without module and exports it becomes a global, as in a browser.
	i18next := "var exports = undefined, module = undefined;\n" + string(vendored) + "\n"

	for _, run := range []struct {
		name    string
		program string
	}{
		{"with a catalog", i18next + i18nCatalogForChecks + string(runtime) + i18nScriptChecks},
		{"without a catalog", i18next + string(runtime) + i18nFallbackChecks},
		{"without i18next or a catalog", string(runtime) + i18nFallbackChecks},
		{"plural forms agree with Go", i18nPluralCases(t) + i18nPluralAgreement},
	} {
		t.Run(run.name, func(t *testing.T) {
			cmd := exec.Command(node, "-")
			cmd.Stdin = strings.NewReader(run.program)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("i18n.js checks failed: %v\n%s", err, out)
			}
		})
	}
}

// Every page script may call t(), so each page loads i18next, its catalog
// and i18n.js before any other script, and declares its language.
func TestPagesLoadTranslationsFirst(t *testing.T) {
	pages, err := filepath.Glob("./web/html/*.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) == 0 {
		t.Fatal("found no pages")
	}

	// Every script is deferred: one that isn't would run before the
	// translations, and hold back the page's first paint.
	anyScript := regexp.MustCompile(`<script\b`)
	scriptTag := regexp.MustCompile(`<script defer src="\{\{(?:asset "([^"]+)"|(localeScript \.lang))\}\}">`)
	for _, page := range pages {
		content, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), `<html lang="{{.lang}}" dir="{{dir .lang}}">`) {
			t.Errorf("%s: want <html lang=\"{{.lang}}\" dir=\"{{dir .lang}}\">", page)
		}
		scripts := scriptTag.FindAllStringSubmatch(string(content), -1)
		if all := len(anyScript.FindAllString(string(content), -1)); all != len(scripts) {
			t.Errorf("%s: %d of its %d scripts aren't written as <script defer src=\"{{asset \"/js/...\"}}\">", page, all-len(scripts), all)
		}
		if len(scripts) < 3 || scripts[0][1] != "/js/vendor/i18next.min.js" || scripts[1][2] == "" || scripts[2][1] != "/js/i18n.js" {
			t.Errorf("%s: the first scripts must be /js/vendor/i18next.min.js, {{localeScript .lang}}, then /js/i18n.js; got %v", page, scripts)
		}
	}
}

// Pages link to their scripts and stylesheet with a version, and a versioned
// one may be cached for good, so moving between pages downloads none again.
func TestPagesLinkToCacheableAssets(t *testing.T) {
	router := initRouter(models.ConfigStruct{})
	link := regexp.MustCompile(`(?:src|href)="(/(?:js|css|locales)/[^"]*)"`)

	checked := map[string]bool{}
	for _, page := range []string{"/", "/account", "/admin", "/oauth/callback", "/claims", "/enroll", "/groups/abc", "/groups", "/login", "/wishlists/public/abc", "/register", "/verify", "/wishlists/abc", "/wishlists", "/received"} {
		w := serve(router, http.MethodGet, page)
		if got := w.Header().Get("Cache-Control"); got != "private, no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want private, no-cache", page, got)
		}
		links := link.FindAllStringSubmatch(w.Body.String(), -1)
		if len(links) < 6 {
			t.Errorf("GET %s links to %d scripts and stylesheets; the scan no longer matches the pages", page, len(links))
		}
		for _, m := range links {
			if checked[m[1]] {
				continue
			}
			checked[m[1]] = true
			asset := serve(router, http.MethodGet, m[1])
			if asset.Code != http.StatusOK || !strings.Contains(asset.Header().Get("Cache-Control"), "immutable") {
				t.Errorf("GET %s = %d with Cache-Control %q, want 200 and immutable", m[1], asset.Code, asset.Header().Get("Cache-Control"))
			}
		}
	}

	for _, path := range []string{"/js/functions.js", "/css/main.css", "/service-worker.js"} {
		if got := serve(router, http.MethodGet, path).Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s without a version: Cache-Control = %q, want no-cache", path, got)
		}
	}
}

// The menu cookie decides which navbar a page is drawn with, and nothing
// else.
func TestInitRouterDrawsTheMenu(t *testing.T) {
	router := initRouter(models.ConfigStruct{})
	get := func(path string, cookie string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if cookie != "" {
			request.AddCookie(&http.Cookie{Name: "poenskelisten_menu", Value: cookie})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, request)
		return w
	}

	item := regexp.MustCompile(`<a class="nav-item (enabled|disabled)( current)?"[^>]* id='(\w+)'`)
	const signedOut = "login register"
	const user = "wishlists claims groups account logout"
	const admin = "wishlists claims groups admin account logout"
	for _, c := range []struct {
		path, cookie, shown, current string
	}{
		{"/", "", signedOut, ""},
		{"/", "user", user, ""},
		{"/", "admin", admin, ""},
		{"/", "root", signedOut, ""},
		{"/wishlists", "user", user, "wishlists"},
		{"/wishlists/abc", "user", user, "wishlists"},
		{"/groups/abc", "admin", admin, "groups"},
		{"/admin", "admin", admin, "admin"},
		{"/login", "admin", signedOut, "login"},
		{"/register", "user", signedOut, "register"},
		{"/verify", "user", signedOut, ""},
	} {
		t.Run(c.path+" "+c.cookie, func(t *testing.T) {
			items := item.FindAllStringSubmatch(get(c.path, c.cookie).Body.String(), -1)
			if len(items) != 8 {
				t.Fatalf("found %d menu items, want 8", len(items))
			}
			var shown, current []string
			for _, m := range items {
				if m[1] == "enabled" {
					shown = append(shown, m[3])
				}
				if m[2] != "" {
					current = append(current, m[3])
				}
			}
			if got := strings.Join(shown, " "); got != c.shown {
				t.Errorf("shows %q, want %q", got, c.shown)
			}
			if got := strings.Join(current, " "); got != c.current {
				t.Errorf("marks %q as current, want %q", got, c.current)
			}
		})
	}

	if w := get("/api/admin/users", "admin"); w.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/admin/users with only a menu cookie = %d, want 401", w.Code)
	}
}

func TestRenderScriptReportsABrokenTemplate(t *testing.T) {
	tmpl := textTemplate.Must(textTemplate.New("ok").Parse("hello {{.}}"))
	if _, err := renderScript(tmpl, "missing", nil); err == nil {
		t.Error("rendering a missing script gave no error")
	}
}

func TestInitRouterInjectsTemplateData(t *testing.T) {
	router := initRouter(models.ConfigStruct{PoenskelistenName: "Distinctive App Name"})

	w := serve(router, http.MethodGet, "/manifest.json")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /manifest.json = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Distinctive App Name") {
		t.Errorf("manifest.json does not contain the configured app name; body: %s", w.Body.String())
	}
}

// The SSO button has to start the flow on external_url even when the page was
// opened on an additional URL, since that's the only origin the IdP returns to.
func TestInitRouterRendersOIDCLoginURL(t *testing.T) {
	origConfig := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = origConfig })
	config.ConfigFile.PoenskelistenExternalURL = "https://wishes.example.com"
	config.ConfigFile.PoenskelistenAdditionalURLs = "http://192.168.1.10:8080"
	config.ConfigFile.OIDCRedirectURL = ""

	router := initRouter(models.ConfigStruct{})
	w := serve(router, http.MethodGet, "/js/functions.js")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /js/functions.js = %d, want 200", w.Code)
	}
	want := `var OIDC_LOGIN_URL = "https://wishes.example.com/api/open/oidc/login";`
	if !strings.Contains(w.Body.String(), want) {
		t.Errorf("functions.js does not contain %s", want)
	}
}

func TestInitRouterProtectsAuthAndAdminGroups(t *testing.T) {
	router := initRouter(models.ConfigStruct{})

	for _, path := range []string{"/api/auth/me", "/api/admin/invites", "/api/admin/users"} {
		w := serve(router, http.MethodGet, path)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without a token = %d, want 401", path, w.Code)
		}
	}
}

// Every response, including API errors and 404s, carries the security headers,
// so the CSP also covers pages that render untrusted wish data.
func TestInitRouterSetsSecurityHeaders(t *testing.T) {
	router := initRouter(models.ConfigStruct{})

	for _, path := range []string{"/", "/wishlists/public/abc", "/api/auth/me", "/does-not-exist"} {
		w := serve(router, http.MethodGet, path)
		if got := w.Header().Get("Content-Security-Policy"); got != middlewares.ContentSecurityPolicy {
			t.Errorf("GET %s Content-Security-Policy = %q, want the shared policy", path, got)
		}
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET %s X-Content-Type-Options = %q, want nosniff", path, got)
		}
	}
}

// Verifies the body-size override table in initRouter matches real routes: a
// renamed image route would otherwise silently fall back to the 1 MB default.
func TestInitRouterBodySizeLimits(t *testing.T) {
	router := initRouter(models.ConfigStruct{})

	cases := []struct {
		path          string
		contentLength int64
		want          int
	}{
		// Under the image limit: passes the size check, stopped by auth instead.
		{"/api/auth/wishes", 5 << 20, http.StatusUnauthorized},
		{"/api/auth/wishes/00000000-0000-0000-0000-000000000001", 5 << 20, http.StatusUnauthorized},
		{"/api/auth/users/update", 5 << 20, http.StatusUnauthorized},
		{"/api/auth/users/update", 16 << 20, http.StatusRequestEntityTooLarge},
		// Routes without an override keep the default.
		{"/api/auth/groups", 2 << 20, http.StatusRequestEntityTooLarge},
		{"/api/open/users", 2 << 20, http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		request := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader("{}"))
		request.ContentLength = c.contentLength
		w := httptest.NewRecorder()
		router.ServeHTTP(w, request)
		if w.Code != c.want {
			t.Errorf("POST %s with Content-Length %d = %d, want %d", c.path, c.contentLength, w.Code, c.want)
		}
	}
}

func TestInitRouterUnknownPathIs404(t *testing.T) {
	router := initRouter(models.ConfigStruct{})

	if w := serve(router, http.MethodGet, "/no-such-page"); w.Code != http.StatusNotFound {
		t.Errorf("GET /no-such-page = %d, want 404", w.Code)
	}
}

// The access log goes to stdout, so to the container's logs: whoever reads
// them mustn't find a code there that signs in, resets a password or opens
// a public wishlist. Other IDs are kept, for tracing a request.
func TestInitRouterLogsNoCodes(t *testing.T) {
	var logged strings.Builder
	original := gin.DefaultWriter
	t.Cleanup(func() { gin.DefaultWriter = original })
	gin.DefaultWriter = &logged
	router, _ := setupRouterTest(t)

	listID := uuid.NewString()
	requests := []struct{ method, path string }{
		{http.MethodGet, "/api/open/users/reset/RESET-CODE-SECRET"},
		{http.MethodPost, "/api/open/users/verify/VERIFY-CODE-SECRET"},
		{http.MethodGet, "/api/open/wishlists/public/PUBLIC-HASH-SECRET"},
		{http.MethodGet, "/wishlists/public/PUBLIC-PAGE-SECRET"},
		{http.MethodHead, "/wishlists/public/HEAD-PAGE-SECRET"},
		{http.MethodGet, "/api/open/users/verify/WRONG-METHOD-SECRET"},
		{http.MethodGet, "/login?reset_code=LINK-CODE-SECRET"},
		{http.MethodGet, "/oauth/callback?code=OAUTH-CODE-SECRET&state=STATE-SECRET"},
		{http.MethodGet, "/api/open/oidc/callback?code=OIDC-CODE-SECRET&state=OIDC-STATE-SECRET"},
		{http.MethodGet, "/api/auth/wishlists/" + listID},
	}
	for _, request := range requests {
		serve(router, request.method, request.path)
	}

	output := logged.String()
	if strings.Contains(output, "SECRET") {
		t.Errorf("the access log holds a code:\n%s", output)
	}
	for _, want := range []string{`"/api/open/users/reset/:resetCode"`, `"/wishlists/public/:wishlist_hash"`, `"/login"`, `"/api/auth/wishlists/` + listID + `"`} {
		if !strings.Contains(output, want) {
			t.Errorf("the access log lacks %s:\n%s", want, output)
		}
	}
	if lines := strings.Count(output, "[GIN] "); lines != len(requests) {
		t.Errorf("%d access log lines, want one per request (%d):\n%s", lines, len(requests), output)
	}
}

func TestRegisterTemplatedStaticFilesForDirectoryMissingDirRegistersNothing(t *testing.T) {
	router := gin.New()

	got, err := registerTemplatedStaticFilesForDirectory(router, "/js", true, "./does-not-exist", nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Routes()) != 0 {
		t.Errorf("registered %d routes for a missing directory, want 0", len(got.Routes()))
	}
}

func TestMustLoadTemplatesNoMatchReturnsNil(t *testing.T) {
	if tmpl := MustLoadTemplates("./does-not-exist/*.js"); tmpl != nil {
		t.Errorf("MustLoadTemplates on an empty glob = %v, want nil", tmpl)
	}
}

func TestRenderTemplateHandlers(t *testing.T) {
	tmpl := textTemplate.Must(textTemplate.New("ok").Parse("hello {{.}}"))

	cases := []struct {
		name        string
		handler     func(*textTemplate.Template, string, any) gin.HandlerFunc
		contentType string
	}{
		{"json", RenderJSONTemplate, "application/json; charset=utf-8"},
		{"text", RenderTextTemplate, "text/plain; charset=utf-8"},
	}
	for _, c := range cases {
		t.Run(c.name+"/ok", func(t *testing.T) {
			router := gin.New()
			router.GET("/", c.handler(tmpl, "ok", "world"))

			w := serve(router, http.MethodGet, "/")
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			if w.Body.String() != "hello world" {
				t.Errorf("body = %q, want %q", w.Body.String(), "hello world")
			}
			if got := w.Header().Get("Content-Type"); got != c.contentType {
				t.Errorf("Content-Type = %q, want %q", got, c.contentType)
			}
		})
		t.Run(c.name+"/missing template", func(t *testing.T) {
			router := gin.New()
			router.GET("/", c.handler(tmpl, "missing", nil))

			w := serve(router, http.MethodGet, "/")
			if w.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", w.Code)
			}
			if !strings.Contains(w.Body.String(), "template error") {
				t.Errorf("body = %q, want a template error", w.Body.String())
			}
		})
	}
}

// setupRecoveryDB points database.Instance at a fresh in-memory SQLite DB
// holding the tables the account-recovery actions touch, restoring the
// previous instance afterwards.
func setupRecoveryDB(t *testing.T) {
	t.Helper()
	dbSQL, err := sql.Open("sqlite", "file:"+uuid.NewString()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	t.Cleanup(func() { dbSQL.Close() })
	dbSQL.SetMaxOpenConns(1)

	instance, err := gorm.Open(sqlite.Dialector{Conn: dbSQL}, &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open gorm: %v", err)
	}
	if err := instance.AutoMigrate(&models.User{}, &models.MFARecoveryCode{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	origInstance := database.Instance
	t.Cleanup(func() { database.Instance = origInstance })
	database.Instance = instance
}

// createRecoveryUser inserts an enabled user with MFA switched on.
func createRecoveryUser(t *testing.T, email string) models.User {
	t.Helper()
	enabled, mfaEnabled, secret := true, true, "encrypted-secret"
	user := models.User{FirstName: "Ada", Email: &email, Enabled: &enabled, MFAEnabled: &mfaEnabled, MFASecret: &secret}
	user.ID = uuid.New()
	if r := database.Instance.Create(&user); r.Error != nil {
		t.Fatalf("failed to create user: %v", r.Error)
	}
	return user
}

// captureLogs attaches a test hook to logger.Log for the duration of the test.
func captureLogs(t *testing.T) *logrusTest.Hook {
	t.Helper()
	hook := logrusTest.NewLocal(logger.Log)
	t.Cleanup(func() { logger.Log.ReplaceHooks(make(logrus.LevelHooks)) })
	return hook
}

// logged reports whether an entry at level containing substr was captured.
func logged(hook *logrusTest.Hook, level logrus.Level, substr string) bool {
	for _, entry := range hook.AllEntries() {
		if entry.Level == level && strings.Contains(entry.Message, substr) {
			return true
		}
	}
	return false
}

func TestRunAccountRecoveryActionsNoneIsNoop(t *testing.T) {
	hook := captureLogs(t)
	// No DB is set up: with no actions requested, nothing may touch it.
	runAccountRecoveryActions(startupActions{generateInvite: true})
	if n := len(hook.AllEntries()); n != 0 {
		t.Errorf("logged %d entries with no recovery actions, want 0: %+v", n, hook.AllEntries())
	}
}

func TestRunAccountRecoveryActionsResetMFA(t *testing.T) {
	setupRecoveryDB(t)
	user := createRecoveryUser(t, "ada@example.com")
	hook := captureLogs(t)

	runAccountRecoveryActions(startupActions{resetMFAEmail: "ada@example.com"})

	var got models.User
	if r := database.Instance.First(&got, "id = ?", user.ID); r.Error != nil {
		t.Fatalf("failed to reload user: %v", r.Error)
	}
	if got.MFAEnabled == nil || *got.MFAEnabled || got.MFASecret != nil {
		t.Errorf("after resetmfa MFAEnabled = %v, MFASecret = %v; want false and nil", got.MFAEnabled, got.MFASecret)
	}
	if !logged(hook, logrus.WarnLevel, "removed MFA for user "+user.ID.String()) {
		t.Errorf("missing resetmfa success warning; entries: %+v", hook.AllEntries())
	}
}

func TestRunAccountRecoveryActionsUnknownEmailLogsErrors(t *testing.T) {
	setupRecoveryDB(t)
	hook := captureLogs(t)

	// Must log and carry on rather than exit: these flags often linger as env
	// vars after the user they named is gone.
	runAccountRecoveryActions(startupActions{resetMFAEmail: "ghost@example.com", resetPasswordEmail: "ghost@example.com"})

	if !logged(hook, logrus.ErrorLevel, "resetmfa: failed to remove MFA for 'ghost@example.com'") {
		t.Errorf("missing resetmfa error; entries: %+v", hook.AllEntries())
	}
	if !logged(hook, logrus.ErrorLevel, "resetpassword: failed to issue a reset link for 'ghost@example.com'") {
		t.Errorf("missing resetpassword error; entries: %+v", hook.AllEntries())
	}
}

func TestRunAccountRecoveryActionsResetPassword(t *testing.T) {
	cases := []struct {
		name          string
		oidcOnly      bool
		wantOIDCNotes bool
	}{
		{"local login enabled", false, false},
		{"OIDC-only instance warns link is refused", true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			origConfig := config.ConfigFile
			t.Cleanup(func() { config.ConfigFile = origConfig })
			config.ConfigFile.PoenskelistenExternalURL = "https://wishes.example.com"
			config.ConfigFile.LocalLoginDisabled = c.oidcOnly
			config.ConfigFile.OIDCEnabled = c.oidcOnly
			config.ConfigFile.OIDCIssuerURL = "https://idp.example.com"
			config.ConfigFile.OIDCClientID = "client"

			setupRecoveryDB(t)
			user := createRecoveryUser(t, "ada@example.com")
			hook := captureLogs(t)

			runAccountRecoveryActions(startupActions{resetPasswordEmail: "ada@example.com"})

			var got models.User
			if r := database.Instance.First(&got, "id = ?", user.ID); r.Error != nil {
				t.Fatalf("failed to reload user: %v", r.Error)
			}
			if got.ResetCode == nil || *got.ResetCode == "" {
				t.Fatal("no reset code was stored for the user")
			}
			wantLink := "https://wishes.example.com/login?reset_code=" + *got.ResetCode
			if !logged(hook, logrus.WarnLevel, wantLink) {
				t.Errorf("missing warning containing %q; entries: %+v", wantLink, hook.AllEntries())
			}
			if gotNote := logged(hook, logrus.WarnLevel, "password login is disabled"); gotNote != c.wantOIDCNotes {
				t.Errorf("OIDC-only warning logged = %v, want %v", gotNote, c.wantOIDCNotes)
			}
		})
	}
}

func TestParseFlagsCleansAppText(t *testing.T) {
	withArgs(t, "-name", "   ", "-description", "  A wishlist app \n")

	out, _, _, err := parseFlags(models.ConfigStruct{PoenskelistenName: "Wishes"})
	if err != nil {
		t.Fatalf("parseFlags returned error: %v", err)
	}
	if out.PoenskelistenName != "Pønskelisten" {
		t.Errorf("PoenskelistenName = %q, want the default for a blank -name", out.PoenskelistenName)
	}
	if out.PoenskelistenDescription != "A wishlist app" {
		t.Errorf("PoenskelistenDescription = %q, want it trimmed", out.PoenskelistenDescription)
	}
}

// TestInitRouterEscapesAppText checks that an app name full of characters
// special to HTML, JS template literals and JSON can't break out of the
// text/template-rendered JS and JSON files.
func TestInitRouterEscapesAppText(t *testing.T) {
	name := "A`${alert(1)}\\ & <b>\"'"
	router := initRouter(models.ConfigStruct{PoenskelistenName: name, PoenskelistenDescription: name})

	w := serve(router, http.MethodGet, "/js/frontpage.js")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /js/frontpage.js = %d, want 200", w.Code)
	}
	escaped := "A&#96;&#36;{alert(1)}&#92; &amp; &lt;b&gt;&#34;&#39;"
	if !strings.Contains(w.Body.String(), escaped) {
		t.Errorf("frontpage.js does not contain the escaped app name %q", escaped)
	}
	if strings.Contains(w.Body.String(), name) || strings.Contains(w.Body.String(), "${alert") {
		t.Error("frontpage.js contains the raw app name")
	}

	w = serve(router, http.MethodGet, "/manifest.json")
	var manifest struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("manifest.json is not valid JSON: %v\n%s", err, w.Body.String())
	}
	if manifest.Name != name || manifest.Description != name {
		t.Errorf("manifest.json name/description = %q, %q; want %q", manifest.Name, manifest.Description, name)
	}
}

// routerTestModels is the full schema, for tests that run requests through
// the real router.
var routerTestModels = []interface{}{
	&models.User{}, &models.Invite{}, &models.Group{}, &models.GroupMembership{},
	&models.Wishlist{}, &models.WishlistMembership{}, &models.WishlistCollaborator{},
	&models.WishCategory{}, &models.Wish{}, &models.WishlistWish{}, &models.WishClaim{}, &models.WishClaimParticipant{}, &models.News{},
	&models.MFARecoveryCode{}, &models.Session{}, &models.OAuthClient{},
	&models.AuthorizationCode{}, &models.OAuthConsent{},
}

// setupRouterTest gives the real router a fresh database and an OAuth signing
// key, and returns a function minting first-party access tokens.
func setupRouterTest(t *testing.T) (*gin.Engine, func(userID uuid.UUID, admin bool) string) {
	t.Helper()
	dbSQL, err := sql.Open("sqlite", "file:"+uuid.NewString()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	t.Cleanup(func() { dbSQL.Close() })
	dbSQL.SetMaxOpenConns(1)
	instance, err := gorm.Open(sqlite.Dialector{Conn: dbSQL}, &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open gorm: %v", err)
	}
	if err := instance.AutoMigrate(routerTestModels...); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	origInstance, origConfig := database.Instance, config.ConfigFile
	t.Cleanup(func() { database.Instance, config.ConfigFile = origInstance, origConfig })
	database.Instance = instance

	keyPEM, kid, err := config.GenerateOAuthSigningKey(config.OAuthAlgES256)
	if err != nil {
		t.Fatalf("failed to generate signing key: %v", err)
	}
	config.ConfigFile.PoenskelistenExternalURL = "https://wishlist.example.com"
	config.ConfigFile.OAuthSigningKey = keyPEM
	config.ConfigFile.OAuthSigningKeyID = kid
	// The per-IP limits are tested with one e-mail address; the per-account
	// lock has tests of its own.
	config.ConfigFile.RateLimitAccount = "off"

	token := func(userID uuid.UUID, admin bool) string {
		signed, err := auth.GenerateOAuthAccessToken(userID, models.FirstPartyClientID, config.APIResource(), "openid profile email", admin, true)
		if err != nil {
			t.Fatalf("failed to sign access token: %v", err)
		}
		return "Bearer " + signed
	}
	return initRouter(config.ConfigFile), token
}

// snapshotRouterTables dumps every row of every table, deleted ones included,
// so a test can check that nothing at all was written.
func snapshotRouterTables(t *testing.T) string {
	t.Helper()
	dump := map[string][]map[string]interface{}{}
	for _, model := range routerTestModels {
		statement := &gorm.Statement{DB: database.Instance}
		if err := statement.Parse(model); err != nil {
			t.Fatalf("failed to parse model: %v", err)
		}
		rows := []map[string]interface{}{}
		if err := database.Instance.Table(statement.Schema.Table).Order("id").Find(&rows).Error; err != nil {
			t.Fatalf("failed to read %s: %v", statement.Schema.Table, err)
		}
		dump[statement.Schema.Table] = rows
	}
	raw, err := json.Marshal(dump)
	if err != nil {
		t.Fatalf("failed to encode snapshot: %v", err)
	}
	return string(raw)
}

func createRouterRecord(t *testing.T, record interface{}) {
	t.Helper()
	if err := database.Instance.Create(record).Error; err != nil {
		t.Fatalf("failed to create %T: %v", record, err)
	}
}

// createRouterWish stores a wish through the database layer, which also
// places it on its wishlist.
func createRouterWish(t *testing.T, wish models.Wish) {
	t.Helper()
	if _, err := database.CreateWishInDB(wish); err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}
}

func createRouterUser(t *testing.T, name string, admin bool) models.User {
	t.Helper()
	email := strings.ToLower(name) + "-" + uuid.NewString() + "@example.com"
	enabled, mfa := true, true
	user := models.User{FirstName: name, LastName: "Test", Email: &email, Enabled: &enabled, Verified: &enabled, MFAEnabled: &mfa, Admin: admin}
	user.ID = uuid.New()
	createRouterRecord(t, &user)
	return user
}

// Every route that takes an ID must refuse the nil UUID, wherever the request
// carries it, without answering with anyone's data and without writing
// anything.
func TestRoutesRefuseNilID(t *testing.T) {
	router, token := setupRouterTest(t)
	now := time.Now()
	truth := true

	admin := createRouterUser(t, "Admin", true)
	other := createRouterUser(t, "Other", false)
	claimer := createRouterUser(t, "Claimer", false)
	caller := createRouterUser(t, "Caller", false)

	otherGroup := models.Group{Name: "Other group", Description: "Other group", Enabled: true, OwnerID: other.ID}
	otherGroup.ID = uuid.New()
	createRouterRecord(t, &otherGroup)
	otherList := models.Wishlist{Name: "Other list", Enabled: true, OwnerID: other.ID, Date: &now, Claimable: &truth}
	otherList.ID = uuid.New()
	createRouterRecord(t, &otherList)
	publicList := models.Wishlist{Name: "Other public list", Enabled: true, OwnerID: other.ID, Date: &now, Public: &truth, PublicHash: uuid.New()}
	publicList.ID = uuid.New()
	createRouterRecord(t, &publicList)
	otherWish := models.Wish{Name: "Other wish", Enabled: true, OwnerID: other.ID, WishlistID: otherList.ID}
	otherWish.ID = uuid.New()
	createRouterWish(t, otherWish)
	otherCategory := models.WishCategory{Name: "Other category", Enabled: true, OwnerID: other.ID, WishlistID: otherList.ID}
	otherCategory.ID = uuid.New()
	createRouterRecord(t, &otherCategory)
	for _, memberID := range []uuid.UUID{other.ID, claimer.ID} {
		membership := models.GroupMembership{GroupID: otherGroup.ID, MemberID: memberID, Enabled: true}
		membership.ID = uuid.New()
		createRouterRecord(t, &membership)
	}
	share := models.WishlistMembership{GroupID: otherGroup.ID, WishlistID: otherList.ID, Enabled: true}
	share.ID = uuid.New()
	createRouterRecord(t, &share)
	claim := models.WishClaim{WishID: otherWish.ID, UserID: claimer.ID}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatal(err)
	}
	collaborator := models.WishlistCollaborator{WishlistID: otherList.ID, UserID: claimer.ID, Enabled: true}
	collaborator.ID = uuid.New()
	createRouterRecord(t, &collaborator)
	for _, user := range []models.User{other, claimer} {
		code := models.MFARecoveryCode{UserID: user.ID, CodeHash: "hash"}
		code.ID = uuid.New()
		createRouterRecord(t, &code)
		session := models.Session{UserID: user.ID, RefreshTokenHash: uuid.NewString(), Kind: models.SessionKindWebRefresh, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}
		session.ID = uuid.New()
		createRouterRecord(t, &session)
	}
	invite := models.Invite{Code: "INVITECODE", Enabled: &truth}
	invite.ID = uuid.New()
	createRouterRecord(t, &invite)
	news := models.News{Title: "News", Body: "Body", Enabled: true, Date: now}
	news.ID = uuid.New()
	createRouterRecord(t, &news)

	// The caller owns a wishlist, a wish and a group, so ownership and
	// membership checks have records of theirs to match.
	callerGroup := models.Group{Name: "Caller group", Enabled: true, OwnerID: caller.ID}
	callerGroup.ID = uuid.New()
	createRouterRecord(t, &callerGroup)
	callerMembership := models.GroupMembership{GroupID: callerGroup.ID, MemberID: caller.ID, Enabled: true}
	callerMembership.ID = uuid.New()
	createRouterRecord(t, &callerMembership)
	callerList := models.Wishlist{Name: "Caller list", Enabled: true, OwnerID: caller.ID, Date: &now, Claimable: &truth}
	callerList.ID = uuid.New()
	createRouterRecord(t, &callerList)
	callerWish := models.Wish{Name: "Caller wish", Enabled: true, OwnerID: caller.ID, WishlistID: callerList.ID}
	callerWish.ID = uuid.New()
	createRouterWish(t, callerWish)

	nilID := uuid.Nil.String()
	future := now.AddDate(1, 0, 0).Format("2006-01-02")
	callerToken, adminToken := token(caller.ID, false), token(admin.ID, true)
	ownList, ownGroup, ownWish := callerList.ID.String(), callerGroup.ID.String(), callerWish.ID.String()

	cases := []struct {
		token, method, path, body string
	}{
		{callerToken, "GET", "/api/auth/wishes?wishlist=" + nilID, ""},
		{callerToken, "GET", "/api/auth/wishes?wishlist=00000000000000000000000000000000", ""},
		{callerToken, "GET", "/api/auth/wishes?wishlist=" + url.QueryEscape("{"+nilID+"}"), ""},
		{callerToken, "GET", "/api/auth/wishes?wishlist=" + url.QueryEscape("urn:uuid:"+nilID), ""},
		{callerToken, "POST", "/api/auth/wishes?wishlist=" + nilID, `{"name":"Nil wish name"}`},
		{callerToken, "POST", "/api/auth/wishes?wishlist=" + ownList, `{"name":"Nil category wish","category_id":"` + nilID + `"}`},
		{callerToken, "GET", "/api/auth/wishes/" + nilID, ""},
		{callerToken, "POST", "/api/auth/wishes/" + nilID, `{"name":"Renamed wish"}`},
		{callerToken, "POST", "/api/auth/wishes/" + ownWish, `{"name":"Caller wish","category_id":"` + nilID + `"}`},
		{callerToken, "DELETE", "/api/auth/wishes/" + nilID, ""},
		{callerToken, "POST", "/api/auth/wishes/" + nilID + "/claim", `{}`},
		{callerToken, "POST", "/api/auth/wishes/" + nilID + "/unclaim", `{}`},
		{callerToken, "POST", "/api/auth/wishes/" + otherWish.ID.String() + "/claim", `{"wishlist_id":"` + nilID + `"}`},
		{callerToken, "GET", "/api/auth/wishes/" + nilID + "/wishlists", ""},
		{callerToken, "POST", "/api/auth/wishes/" + nilID + "/wishlists/" + ownList, ""},
		{callerToken, "POST", "/api/auth/wishes/" + ownWish + "/wishlists/" + nilID, ""},
		{callerToken, "DELETE", "/api/auth/wishes/" + nilID + "/wishlists/" + ownList, ""},
		{callerToken, "DELETE", "/api/auth/wishes/" + ownWish + "/wishlists/" + nilID, ""},
		{callerToken, "DELETE", "/api/auth/wishes/" + ownWish + "?wishlist=" + nilID, ""},
		{callerToken, "POST", "/api/auth/wishes/" + ownWish + "?wishlist=" + nilID, `{"name":"Caller wish"}`},
		{callerToken, "GET", "/api/auth/wishes/" + ownWish + "?wishlist=" + nilID, ""},
		{callerToken, "GET", "/api/both/wishes/" + nilID + "/image", ""},
		{"", "GET", "/api/both/wishes/" + nilID + "/image", ""},
		{"", "GET", "/api/open/wishlists/public/" + nilID, ""},
		{callerToken, "GET", "/api/auth/wishlists/" + nilID, ""},
		{callerToken, "POST", "/api/auth/wishlists/" + nilID, `{"name":"Renamed list","date":"` + future + `"}`},
		{callerToken, "DELETE", "/api/auth/wishlists/" + nilID, ""},
		{callerToken, "DELETE", "/api/auth/wishlists/" + ownList + "?group=" + nilID, ""},
		{callerToken, "POST", "/api/auth/wishlists/" + nilID + "/join", `{"groups":["` + ownGroup + `"]}`},
		{callerToken, "POST", "/api/auth/wishlists/" + ownList + "/join", `{"groups":["` + nilID + `"]}`},
		{callerToken, "POST", "/api/auth/wishlists/" + nilID + "/remove", `{"group_id":"` + otherGroup.ID.String() + `"}`},
		{callerToken, "POST", "/api/auth/wishlists/" + ownList + "/remove", `{"group_id":"` + nilID + `"}`},
		{callerToken, "POST", "/api/auth/wishlists/" + ownList + "/remove", `{}`},
		{callerToken, "POST", "/api/auth/wishlists/" + nilID + "/collaborate", `{"users":["` + admin.ID.String() + `"]}`},
		{callerToken, "POST", "/api/auth/wishlists/" + ownList + "/collaborate", `{"users":["` + nilID + `"]}`},
		{callerToken, "POST", "/api/auth/wishlists/" + nilID + "/un-collaborate", `{"user_id":"` + claimer.ID.String() + `"}`},
		{callerToken, "POST", "/api/auth/wishlists/" + ownList + "/un-collaborate", `{"user_id":"` + nilID + `"}`},
		{callerToken, "GET", "/api/auth/wishlists/" + nilID + "/categories", ""},
		{callerToken, "GET", "/api/auth/wishlists/" + nilID + "/placement-options", ""},
		{callerToken, "POST", "/api/auth/wishes?wishlist=" + ownList, `{"name":"Nil also list","also_wishlist_ids":["` + nilID + `"]}`},
		{callerToken, "GET", "/api/auth/wishlists?group=" + nilID, ""},
		{callerToken, "GET", "/api/auth/wishlists?notAMemberOfGroupID=" + nilID, ""},
		{callerToken, "POST", "/api/auth/wishlists", `{"name":"Nil group list","date":"` + future + `","groups":["` + nilID + `"]}`},
		{callerToken, "POST", "/api/auth/wishlists?groupContextID=" + nilID, `{"name":"Nil context list","date":"` + future + `"}`},
		{callerToken, "GET", "/api/auth/groups/" + nilID, ""},
		{callerToken, "GET", "/api/auth/groups/" + nilID + "/members", ""},
		{callerToken, "POST", "/api/auth/groups/" + nilID, `{"name":"Renamed group","description":"Renamed"}`},
		{callerToken, "DELETE", "/api/auth/groups/" + nilID, ""},
		{callerToken, "POST", "/api/auth/groups/" + nilID + "/join", `{"members":["` + admin.ID.String() + `"]}`},
		{callerToken, "POST", "/api/auth/groups/" + ownGroup + "/join", `{"members":["` + nilID + `"]}`},
		{callerToken, "POST", "/api/auth/groups/" + nilID + "/leave", ""},
		{callerToken, "POST", "/api/auth/groups/" + nilID + "/remove", `{"member_id":"` + claimer.ID.String() + `"}`},
		{callerToken, "POST", "/api/auth/groups/" + ownGroup + "/remove", `{"member_id":"` + nilID + `"}`},
		{callerToken, "POST", "/api/auth/groups/" + nilID + "/add", `{"wishlists":["` + ownList + `"]}`},
		{callerToken, "POST", "/api/auth/groups/" + ownGroup + "/add", `{"wishlists":["` + nilID + `"]}`},
		{callerToken, "POST", "/api/auth/groups", `{"name":"Nil member group","members":["` + nilID + `"]}`},
		{callerToken, "GET", "/api/auth/groups?memberOfWishlistID=" + nilID, ""},
		{callerToken, "GET", "/api/auth/groups?notAMemberOfWishlistID=" + nilID, ""},
		{callerToken, "GET", "/api/auth/news/" + nilID, ""},
		{callerToken, "GET", "/api/auth/users/" + nilID, ""},
		{callerToken, "GET", "/api/auth/users/" + nilID + "/image", ""},
		{callerToken, "GET", "/api/auth/users?notAMemberOfGroupID=" + nilID, ""},
		{callerToken, "GET", "/api/auth/users?notACollaboratorOfWishlistID=" + nilID, ""},
		{adminToken, "GET", "/api/admin/users/" + nilID, ""},
		{adminToken, "DELETE", "/api/admin/users/" + nilID, ""},
		{adminToken, "DELETE", "/api/admin/users/" + nilID + "/mfa", ""},
		{adminToken, "DELETE", "/api/admin/users/" + nilID + "/sessions", ""},
		{adminToken, "DELETE", "/api/admin/invites/" + nilID, ""},
		{adminToken, "DELETE", "/api/admin/news/" + nilID, ""},
		{adminToken, "POST", "/api/admin/news/" + nilID, `{"title":"Renamed news","body":"Renamed"}`},
		// A token for the nil UUID can't be forged without the signing key,
		// but it must not stand for every account either.
		{token(uuid.Nil, false), "GET", "/api/auth/wishlists", ""},
		{token(uuid.Nil, false), "GET", "/api/auth/wishes?wishlist=" + otherList.ID.String(), ""},
		{token(uuid.Nil, false), "GET", "/api/auth/groups", ""},
	}

	send := func(token, method, path, body string) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// The same requests with real IDs work, so the refusals below come from
	// the nil UUID and not from a broken setup.
	for _, control := range []struct{ token, path, want string }{
		{callerToken, "/api/auth/wishes?wishlist=" + ownList, "Caller wish"},
		{callerToken, "/api/auth/groups/" + ownGroup, "Caller group"},
		{adminToken, "/api/admin/invites", "INVITECODE"},
		{"", "/api/open/wishlists/public/" + publicList.PublicHash.String(), "Other public list"},
	} {
		if w := send(control.token, "GET", control.path, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), control.want) {
			t.Fatalf("GET %s = %d %s, want 200 with %q", control.path, w.Code, w.Body.String(), control.want)
		}
	}

	secrets := []string{*other.Email, *claimer.Email, "Other", otherList.ID.String(), publicList.PublicHash.String()}
	before := snapshotRouterTables(t)
	for _, c := range cases {
		w := send(c.token, c.method, c.path, c.body)
		switch w.Code {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		default:
			t.Errorf("%s %s = %d, want 400 or 404: %s", c.method, c.path, w.Code, w.Body.String())
		}
		for _, secret := range secrets {
			if strings.Contains(w.Body.String(), secret) {
				t.Errorf("%s %s leaked %q: %s", c.method, c.path, secret, w.Body.String())
			}
		}
	}
	if after := snapshotRouterTables(t); after != before {
		t.Errorf("requests naming the nil UUID changed the database:\nbefore %s\nafter  %s", before, after)
	}
}

// The login page reads ?error=, ?reset_code= and ?next= from the URL, and
// anyone can write that URL. Without these guards, /login?error=<a ...> or
// /login?reset_code=../../oidc/config?"><a ...> put attacker markup on our own
// login page (#227), and /login?next=https://evil.example sent a freshly
// signed-in user to a look-alike site. The frontend has no JS test runner, so
// like TestFrontendHasNoInlineScript this checks the source.
func TestLoginGuardsURLParameters(t *testing.T) {
	content, err := os.ReadFile("./web/js/login.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(content)

	// Every error(...) showing ?error= must escape it, however the message is
	// wrapped otherwise (e.g. in translateAPIMessage once that lands).
	if !strings.Contains(src, `url.searchParams.get("error")`) {
		t.Fatal("web/js/login.js no longer reads the ?error= parameter; update this test")
	}
	errorCalls := regexp.MustCompile(`\berror\(([^;\n]*\berrorMessage\b[^;\n]*)\)`).FindAllStringSubmatch(src, -1)
	if len(errorCalls) == 0 {
		t.Error("found no error(...) call showing the ?error= parameter; update this test")
	}
	for _, call := range errorCalls {
		if !strings.Contains(call[1], "escapeHTML(") {
			t.Errorf("web/js/login.js shows the ?error= parameter unescaped: error(%s); wrap it in escapeHTML", call[1])
		}
	}

	// ?reset_code= goes into the reset request's path and the reset form.
	if regexp.MustCompile(`"open/users/reset/"\s*\+\s*resetCode\b`).MatchString(src) {
		t.Error("checkResetCode puts the reset code into the request path raw; wrap it in encodeURIComponent")
	}
	if regexp.MustCompile("value=\"`\\s*\\+\\s*reset_code\\b").MatchString(src) {
		t.Error("the reset form puts reset_code into its value attribute raw; wrap it in escapeHTML")
	}

	// ?next= must stay on this site, both after login and on the way to MFA.
	for _, fn := range []string{"redirectAfterLogin", "goToMfaStep"} {
		start := strings.Index(src, "function "+fn+"(")
		if start < 0 {
			t.Errorf("web/js/login.js no longer defines %s; update this test", fn)
			continue
		}
		body := src[start:]
		if end := strings.Index(body[1:], "\nfunction "); end >= 0 {
			body = body[:end+1]
		}
		if !strings.Contains(body, "localPath(") {
			t.Errorf("%s follows the ?next= parameter without checking it with localPath", fn)
		}
	}
}

// The Content-Security-Policy's script-src is 'self' only, so any inline script
// in the frontend is silently refused by the browser: the button simply does
// nothing. This keeps the markup in the shape the CSP needs (and that keeps
// API data out of code): no inline handlers, inline <script> blocks or
// javascript: URLs, and every action named in markup registered via
// registerActions (web/js/actions.js).
func TestFrontendHasNoInlineScript(t *testing.T) {
	files, err := filepath.Glob("./web/html/*.html")
	if err != nil {
		t.Fatal(err)
	}
	partials, err := filepath.Glob("./web/partials/*.html")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, partials...)
	jsFiles, err := filepath.Glob("./web/js/*.js")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, jsFiles...)

	inlineHandler := regexp.MustCompile(`(?i)[\s"'](on[a-z]+)\s*=\s*["'\\]`)
	inlineScript := regexp.MustCompile(`(?i)<script(\s[^>]*)?>`)
	scriptURL := regexp.MustCompile(`(?i)(href|src|action|formaction)\s*=\s*["']\s*javascript:`)
	actionAttr := regexp.MustCompile(`data-on-[a-z]+="([A-Za-z_$][\w$]*)"`)
	actionHelper := regexp.MustCompile(`\bon(?:Click|Submit|Change)\(\s*['"]([A-Za-z_$][\w$]*)['"]`)
	registration := regexp.MustCompile(`(?s)registerActions\(\{(.*?)\}\);`)
	registeredName := regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*[,:]`)

	used := map[string]string{}
	registered := map[string]bool{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(content)

		for _, m := range inlineHandler.FindAllStringSubmatch(src, -1) {
			t.Errorf("%s: inline %s handler; use data-on-* / onClick() and registerActions instead", file, m[1])
		}
		for _, m := range scriptURL.FindAllString(src, -1) {
			t.Errorf("%s: javascript: URL %q", file, m)
		}
		if strings.HasSuffix(file, ".html") {
			for _, m := range inlineScript.FindAllStringSubmatch(src, -1) {
				if !strings.Contains(strings.ToLower(m[1]), "src=") {
					t.Errorf("%s: inline <script> block; move it to a web/js file", file)
				}
			}
		}

		for _, re := range []*regexp.Regexp{actionAttr, actionHelper} {
			for _, m := range re.FindAllStringSubmatch(src, -1) {
				used[m[1]] = file
			}
		}
		for _, block := range registration.FindAllStringSubmatch(src, -1) {
			for _, m := range registeredName.FindAllStringSubmatch(block[1]+",", -1) {
				registered[m[1]] = true
			}
		}
	}

	if len(used) == 0 {
		t.Fatal("found no actions in markup; the scan patterns no longer match the frontend")
	}
	for name, file := range used {
		if !registered[name] {
			t.Errorf("%s: action %q is used in markup but never passed to registerActions", file, name)
		}
	}
}

// User-supplied text (names, e-mail addresses, and group, wishlist, wish and
// news fields) reaches other users' pages through innerHTML, so it must pass
// through escapeHTML on the way in (userText calls it); the server's "text"
// rule doesn't cover e-mail addresses, or names stored before it applied. This
// flags a template interpolation, or an html/innerHTML assignment, that
// mentions such a field without escapeHTML. Action arguments (onClick(...) and friends) travel as
// escaped data already and are exempt, as are the helpers that escape what
// they are given (escapingHelpers).
func TestFrontendEscapesUserText(t *testing.T) {
	files, err := filepath.Glob("./web/js/*.js")
	if err != nil {
		t.Fatal(err)
	}

	userField := regexp.MustCompile(`\b(first_name|last_name|email|description|note|displayName|owner_name)\b|\.(name|title|body)\b`)
	interpolation := regexp.MustCompile(`\$\{([^{}]*(?:\{[^{}]*\}[^{}]*)*)\}`)
	actionHelper := regexp.MustCompile(`^\s*on(?:Click|Submit|Change|Input)\(`)
	markupAssignment := regexp.MustCompile(`\b(html\w*|\w*HTML|innerHTML)\s*\+?=[^=]`)
	// Quoted text is markup or a translation, never a field read.
	stringLiteral := regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'`)
	escapingHelpers := []string{"escapeHTML(", "userText(", "pickerDatalistsHTML(", "categorySectionHTML(", "claimNoteHTML(", "claimIconButtonHTML("}
	escaped := func(code string) bool {
		for _, helper := range escapingHelpers {
			if strings.Contains(code, helper) {
				return true
			}
		}
		return false
	}

	checked := 0
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(content), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			for _, m := range interpolation.FindAllStringSubmatch(line, -1) {
				expr := m[1]
				if !userField.MatchString(stringLiteral.ReplaceAllString(expr, `""`)) || actionHelper.MatchString(expr) {
					continue
				}
				checked++
				if !escaped(expr) {
					t.Errorf("%s:%d: ${%s} puts user text into markup without escapeHTML", file, i+1, expr)
				}
			}
			if !markupAssignment.MatchString(line) || strings.Contains(line, "${") {
				continue
			}
			rhs := line[markupAssignment.FindStringIndex(line)[1]-1:]
			if !userField.MatchString(stringLiteral.ReplaceAllString(rhs, `""`)) {
				continue
			}
			checked++
			if !escaped(rhs) {
				t.Errorf("%s:%d: %q puts user text into markup without escapeHTML", file, i+1, trimmed)
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no user text in markup; the scan patterns no longer match the frontend")
	}
}

// The endpoints that check a secret, or send an e-mail, are each
// rate-limited per client IP, and routes checking the same kind of secret
// draw on one shared budget. httptest gives every request the same
// RemoteAddr, so they all count against one client.
func TestInitRouterRateLimitsSecretChecks(t *testing.T) {
	cases := []struct {
		method string
		path   string
		limit  int
	}{
		{http.MethodPost, "/api/open/tokens/register", 20},
		{http.MethodPost, "/api/open/users", 20},
		{http.MethodGet, "/api/open/users/reset/CODE", 20},
		{http.MethodPost, "/api/open/users/password", 20},
		{http.MethodPost, "/api/open/users/verify/CODE", 20},
		{http.MethodPost, "/api/auth/users/update", 20},
		{http.MethodPost, "/api/open/tokens/mfa", 10},
		{http.MethodPost, "/api/open/users/reset", 5},
		{http.MethodPost, "/api/open/users/verification", 5},
		{http.MethodPost, "/api/open/users/mfa/activate", 10},
		{http.MethodPost, "/api/auth/users/mfa/disable", 10},
		{http.MethodGet, "/oauth/authorize", 60},
		{http.MethodPost, "/oauth/consent", 60},
		{http.MethodPost, "/oauth/token", 120},
		{http.MethodPost, "/oauth/revoke", 120},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			// A fresh router per case, so every limiter starts empty.
			router, token := setupRouterTest(t)
			user := createRouterUser(t, "Limited", false)
			send := func() *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
				req.Header.Set("Authorization", token(user.ID, false))
				router.ServeHTTP(w, req)
				return w
			}

			for i := 0; i < c.limit; i++ {
				if w := send(); w.Code == http.StatusTooManyRequests {
					t.Fatalf("request %d of %d was rate-limited", i+1, c.limit)
				}
			}
			w := send()
			if w.Code != http.StatusTooManyRequests {
				t.Errorf("request over the limit = %d, want 429", w.Code)
			}
			if w.Header().Get("Retry-After") == "" {
				t.Error("429 response has no Retry-After header")
			}
		})
	}

	sharedBudgets := []struct {
		name   string
		spend  string
		limit  int
		others []string
	}{
		{"MFA", "POST /api/open/tokens/mfa", 10, []string{
			"POST /api/open/users/mfa/activate",
			"POST /api/auth/users/mfa/disable",
		}},
		{"password", "POST /api/open/tokens/register", 20, []string{
			"POST /api/open/users",
			"GET /api/open/users/reset/CODE",
			"POST /api/open/users/password",
			"POST /api/open/users/verify/CODE",
			"POST /api/auth/users/update",
		}},
		{"e-mail", "POST /api/open/users/reset", 5, []string{
			"POST /api/open/users/verification",
		}},
		{"authorize", "GET /oauth/authorize", 60, []string{"POST /oauth/consent"}},
		{"token", "POST /oauth/token", 120, []string{"POST /oauth/revoke"}},
	}
	for _, budget := range sharedBudgets {
		t.Run(budget.name+" routes share a budget", func(t *testing.T) {
			router, token := setupRouterTest(t)
			user := createRouterUser(t, "Limited", false)
			send := func(route string) int {
				method, path, _ := strings.Cut(route, " ")
				w := httptest.NewRecorder()
				req := httptest.NewRequest(method, path, strings.NewReader("{}"))
				req.Header.Set("Authorization", token(user.ID, false))
				router.ServeHTTP(w, req)
				return w.Code
			}

			for i := 0; i < budget.limit; i++ {
				send(budget.spend)
			}
			for _, route := range budget.others {
				if code := send(route); code != http.StatusTooManyRequests {
					t.Errorf("%s after the %s budget was spent = %d, want 429", route, budget.name, code)
				}
			}
		})
	}
}

// X-Forwarded-For only picks the client IP the rate limits count against when
// the peer is a configured proxy; from anyone else, a fresh header per request
// must not buy a fresh budget. httptest's peer address is 192.0.2.1.
func TestInitRouterTrustsForwardedForOnlyFromTrustedProxies(t *testing.T) {
	cases := []struct {
		name          string
		trusted       string
		wantLimitedAt int // 0: never limited within the requests sent
	}{
		{"no trusted proxies", "", 21},
		{"other proxy trusted", "10.0.0.0/8", 21},
		{"peer is a trusted proxy", "192.0.2.0/24", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupRouterTest(t)
			cfg := config.ConfigFile
			cfg.PoenskelistenTrustedProxies = c.trusted
			router := initRouter(cfg)

			limitedAt := 0
			for i := 1; i <= 25; i++ {
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "/api/open/tokens/register", strings.NewReader("{}"))
				req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i))
				router.ServeHTTP(w, req)
				if w.Code == http.StatusTooManyRequests {
					limitedAt = i
					break
				}
			}
			if limitedAt != c.wantLimitedAt {
				t.Errorf("first 429 at request %d, want %d", limitedAt, c.wantLimitedAt)
			}
		})
	}
}

// Configured limits replace the defaults, and "off" removes a limit.
func TestInitRouterUsesConfiguredRateLimits(t *testing.T) {
	setupRouterTest(t)
	cfg := config.ConfigFile
	cfg.RateLimitLogin = "2/1m"
	cfg.RateLimitToken = "off"
	router := initRouter(cfg)

	// A 500 counts too: a limiter set to off must stay out of the way.
	firstRefused := func(path string, requests int) int {
		for i := 1; i <= requests; i++ {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
			if w.Code == http.StatusTooManyRequests || w.Code >= http.StatusInternalServerError {
				return i
			}
		}
		return 0
	}
	if got := firstRefused("/api/open/tokens/register", 5); got != 3 {
		t.Errorf("first refusal on login at request %d, want 3", got)
	}
	if got := firstRefused("/oauth/token", 130); got != 0 {
		t.Errorf("first refusal on /oauth/token at request %d, want none", got)
	}
	if got := firstRefused("/oauth/register", 11); got != 11 {
		t.Errorf("first refusal on /oauth/register at request %d, want 11 (the default)", got)
	}
}

// Wrong passwords for one account add up whichever IP they come from, and
// rate_limit_account sets how many it takes.
func TestInitRouterLocksAnAccountAcrossClientIPs(t *testing.T) {
	setupRouterTest(t)
	cfg := config.ConfigFile
	cfg.PoenskelistenTrustedProxies = "192.0.2.0/24"
	cfg.RateLimitAccount = "3/15m"
	router := initRouter(cfg)

	limitedAt := 0
	for i := 1; i <= 5; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/open/tokens/register", strings.NewReader(`{"email":"someone@example.com","password":"wrong"}`))
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i))
		router.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			limitedAt = i
			break
		}
	}
	if limitedAt != 4 {
		t.Errorf("first 429 at request %d, want 4", limitedAt)
	}
}

// setupRunDir runs the test in a fresh working directory, so run's files/
// directory (config, log, SQLite database) lands there, with the repository's
// web/ linked in for initRouter. It restores every global run replaces.
func setupRunDir(t *testing.T) string {
	t.Helper()
	webDir, err := filepath.Abs("web")
	if err != nil {
		t.Fatalf("failed to resolve web directory: %v", err)
	}
	dir := t.TempDir()
	if err := os.Symlink(webDir, filepath.Join(dir, "web")); err != nil {
		t.Fatalf("failed to link web directory: %v", err)
	}
	t.Chdir(dir)

	origConfig, origInstance, origLog, origLocal := config.ConfigFile, database.Instance, logger.Log, time.Local
	t.Cleanup(func() {
		if database.Instance != nil && database.Instance != origInstance {
			if sqlDB, err := database.Instance.DB(); err == nil {
				sqlDB.Close()
			}
		}
		config.ConfigFile, database.Instance, logger.Log, time.Local = origConfig, origInstance, origLog, origLocal
	})
	return dir
}

// readSavedConfig decodes files/config.json in the working directory.
func readSavedConfig(t *testing.T) models.ConfigStruct {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("files", "config.json"))
	if err != nil {
		t.Fatalf("failed to read config.json: %v", err)
	}
	var saved models.ConfigStruct
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("failed to parse config.json: %v", err)
	}
	return saved
}

// A page of another site can make a visitor's browser post the attacker's
// password to the sign-in endpoint, the JSON in a text/plain body so no
// preflight stops it, and leave the visitor signed in to the attacker's
// account. The sign-in, MFA and consent entry points take requests only from
// Pønskelisten's own pages, which keep signing in.
func TestInitRouterRefusesSignInFromOtherSites(t *testing.T) {
	setupRouterTest(t)
	key, err := config.GenerateSecureKey(64)
	if err != nil {
		t.Fatalf("failed to generate private key: %v", err)
	}
	config.ConfigFile.PrivateKey = key
	router := initRouter(config.ConfigFile)
	cost := models.BcryptCost
	t.Cleanup(func() { models.BcryptCost = cost })
	models.BcryptCost = bcrypt.MinCost

	email := "mallory-" + uuid.NewString() + "@example.com"
	enabled, mfa := true, false
	user := models.User{FirstName: "Mallory", LastName: "Test", Email: &email, Password: new(string), Enabled: &enabled, Verified: &enabled, MFAEnabled: &mfa}
	user.ID = uuid.New()
	if err := user.HashPassword("correct horse battery"); err != nil {
		t.Fatalf("failed to hash password: %v", err)
	}
	createRouterRecord(t, &user)

	post := func(path, origin, fetchSite string) *httptest.ResponseRecorder {
		body := `{"email":"` + email + `","password":"correct horse battery"}`
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", fetchSite)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	for _, path := range []string{
		"/api/open/tokens/register",
		"/api/open/tokens/mfa",
		"/api/open/users/mfa/enroll",
		"/api/open/users/mfa/activate",
		"/api/open/users/verify/123456",
		"/api/open/users",
		"/api/open/users/password",
		"/api/open/users/reset",
		"/api/open/users/verification",
		"/oauth/consent",
	} {
		w := post(path, "https://evil.example", "cross-site")
		if w.Code != http.StatusForbidden || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("POST %s from another site = %d, Set-Cookie %q, want 403 and no cookie", path, w.Code, w.Header().Get("Set-Cookie"))
		}
		// The consent page is a plain form, so the browser shows the refusal
		// as the page itself: it must not be JSON.
		want := "application/json"
		if path == "/oauth/consent" {
			want = "text/plain"
		}
		if contentType := w.Header().Get("Content-Type"); !strings.HasPrefix(contentType, want) {
			t.Errorf("POST %s from another site answered %q, want %s", path, contentType, want)
		}
	}
	// Refused requests don't spend the visitor's sign-in budget, including a
	// plain GET of the reset-code check, which an <img> on any page can send.
	for i := 0; i < 20; i++ {
		post("/api/open/tokens/register", "https://evil.example", "cross-site")
		post("/api/open/users", "https://evil.example", "cross-site")
		req := httptest.NewRequest(http.MethodGet, "/api/open/users/reset/bogus", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("GET /api/open/users/reset/bogus from another site = %d, want 403", w.Code)
		}
	}
	// Nor the e-mail budget shared by reset requests and verification e-mails.
	for i := 0; i < 5; i++ {
		post("/api/open/users/verification", "https://evil.example", "cross-site")
	}
	if w := post("/api/open/users/reset", "https://wishlist.example.com", "same-origin"); w.Code == http.StatusTooManyRequests {
		t.Error("reset request from the app was rate-limited after cross-site requests")
	}

	w := post("/api/open/tokens/register", "https://wishlist.example.com", "same-origin")
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Set-Cookie"), "poenskelisten_sso=") {
		t.Errorf("sign-in from the app = %d, Set-Cookie %q, want 200 and the sign-in cookie", w.Code, w.Header().Get("Set-Cookie"))
	}
}

// TestRunFirstStartServesFrontend is a first start in an empty directory: run
// creates the config, log and SQLite database, then hands serve a router that
// renders the frontend.
func TestRunFirstStartServesFrontend(t *testing.T) {
	setupRunDir(t)
	withArgs(t)

	var address string
	var status int
	err := run(func(router *gin.Engine, addr string) error {
		address = addr
		status = serve(router, http.MethodGet, "/").Code
		return nil
	})
	if err != nil {
		t.Fatalf("run returned error: %v", err)
	}
	if address != ":8080" {
		t.Errorf("serve address = %q, want :8080", address)
	}
	if status != http.StatusOK {
		t.Errorf("GET / = %d, want 200", status)
	}
	for _, name := range []string{"config.json", "poenskelisten.log", "data.db"} {
		if _, err := os.Stat(filepath.Join("files", name)); err != nil {
			t.Errorf("files/%s not created: %v", name, err)
		}
	}
	if !database.Instance.Migrator().HasTable(&models.User{}) {
		t.Error("database was not migrated")
	}
}

// TestRunPersistsFlagsAndGeneratesInvite checks that a configuration flag is
// saved to config.json and that -generateinvite adds an invite.
func TestRunPersistsFlagsAndGeneratesInvite(t *testing.T) {
	setupRunDir(t)
	withArgs(t, "-port", "9123", "-generateinvite", "true")

	var address string
	err := run(func(router *gin.Engine, addr string) error {
		address = addr
		return nil
	})
	if err != nil {
		t.Fatalf("run returned error: %v", err)
	}
	if address != ":9123" {
		t.Errorf("serve address = %q, want :9123", address)
	}
	if port := readSavedConfig(t).PoenskelistenPort; port != 9123 {
		t.Errorf("saved port = %d, want 9123", port)
	}
	var invites int64
	if err := database.Instance.Model(&models.Invite{}).Count(&invites).Error; err != nil {
		t.Fatalf("failed to count invites: %v", err)
	}
	if invites != 1 {
		t.Errorf("invites = %d, want 1", invites)
	}
}

// TestRunUnknownTimezoneFallsBackToParis checks that an unloadable time zone
// is replaced in the saved config rather than stopping startup.
func TestRunUnknownTimezoneFallsBackToParis(t *testing.T) {
	setupRunDir(t)
	withArgs(t, "-timezone", "Not/AZone")

	if err := run(func(*gin.Engine, string) error { return nil }); err != nil {
		t.Fatalf("run returned error: %v", err)
	}
	if tz := readSavedConfig(t).Timezone; tz != "Europe/Paris" {
		t.Errorf("saved timezone = %q, want Europe/Paris", tz)
	}
}

// TestRunReturnsServeError checks that a server failure comes back from run
// (main exits non-zero on it) instead of being swallowed.
func TestRunReturnsServeError(t *testing.T) {
	setupRunDir(t)
	withArgs(t)

	serveErr := fmt.Errorf("address already in use")
	err := run(func(*gin.Engine, string) error { return serveErr })
	if !errors.Is(err, serveErr) {
		t.Errorf("run error = %v, want it to wrap %v", err, serveErr)
	}
}

// A client sending or reading slowly mustn't keep its connection open for as
// long as it likes, but the largest image request must still have time to
// upload over a slow line.
func TestNewServerBoundsSlowClients(t *testing.T) {
	server := newServer(":8080", http.NotFoundHandler())
	if server.Addr != ":8080" || server.Handler == nil {
		t.Fatalf("server = %+v, want it on :8080 with the handler", server)
	}
	if server.ReadHeaderTimeout <= 0 || server.ReadHeaderTimeout > 30*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want a few seconds", server.ReadHeaderTimeout)
	}
	slowestUpload := time.Duration(middlewares.ImageUploadMaxBodyBytes*8/700_000) * time.Second
	if server.ReadTimeout < slowestUpload || server.ReadTimeout > 5*time.Minute {
		t.Errorf("ReadTimeout = %v, want between %v and 5m", server.ReadTimeout, slowestUpload)
	}
	if server.WriteTimeout <= server.ReadTimeout || server.WriteTimeout > 5*time.Minute {
		t.Errorf("WriteTimeout = %v, want longer than ReadTimeout (%v), at most 5m", server.WriteTimeout, server.ReadTimeout)
	}
	if server.IdleTimeout <= 0 || server.IdleTimeout > 5*time.Minute {
		t.Errorf("IdleTimeout = %v, want a few minutes", server.IdleTimeout)
	}
}

// TestRunStartupFailures covers each step that stops startup.
func TestRunStartupFailures(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T)
		args    []string
		want    string
	}{
		{
			name: "files is not a directory",
			prepare: func(t *testing.T) {
				if err := os.WriteFile("files", nil, 0600); err != nil {
					t.Fatal(err)
				}
			},
			want: "failed to create 'files' directory",
		},
		{
			name: "config is not JSON",
			prepare: func(t *testing.T) {
				if err := os.Mkdir("files", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join("files", "config.json"), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			},
			want: "failed to load configuration file",
		},
		{
			name: "invalid flag",
			args: []string{"-additionalurls", "not a url"},
			want: "failed to parse input flags",
		},
		{
			name: "invalid rate limit in config.json",
			prepare: func(t *testing.T) {
				if err := os.Mkdir("files", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join("files", "config.json"), []byte(`{"rate_limit_login": "lots"}`), 0600); err != nil {
					t.Fatal(err)
				}
			},
			want: "rate_limit_login",
		},
		{
			name: "unknown database type",
			args: []string{"-dbtype", "oracle"},
			want: "failed to connect to database",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupRunDir(t)
			withArgs(t, tc.args...)
			if tc.prepare != nil {
				tc.prepare(t)
			}

			served := false
			err := run(func(*gin.Engine, string) error {
				served = true
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("run error = %v, want it to contain %q", err, tc.want)
			}
			if served {
				t.Error("serve was called despite the startup failure")
			}
		})
	}
}

// The admin user list names every account with its e-mail address and how it
// signs in, so only admins may read it, whichever account a token is for.
func TestAdminUserListIsForAdminsOnly(t *testing.T) {
	router, token := setupRouterTest(t)
	member := createRouterUser(t, "Member", false)
	admin := createRouterUser(t, "Admin", true)

	get := func(token, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	for _, path := range []string{"/api/admin/users", "/api/admin/users/" + admin.ID.String()} {
		w := get(token(member.ID, false), path)
		if w.Code != http.StatusForbidden {
			t.Errorf("GET %s as a member = %d, want 403: %s", path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), *admin.Email) {
			t.Errorf("GET %s as a member leaked an e-mail address: %s", path, w.Body.String())
		}
	}

	if w := get(token(admin.ID, true), "/api/admin/users"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), *member.Email) {
		t.Errorf("GET /api/admin/users as an admin = %d, want 200 listing the member: %s", w.Code, w.Body.String())
	}
}

// Any account can put any other in a group or make it a collaborator, without
// its say. Other users, wherever they show up, are only an ID and a name: no
// e-mail address, no admin or MFA flag.
func TestResponsesShowOtherUsersOnlyByName(t *testing.T) {
	router, token := setupRouterTest(t)
	now := time.Now()
	truth := true

	erin := createRouterUser(t, "Erin", false)
	erin.MFAEnabled = new(bool)
	if err := database.Instance.Save(&erin).Error; err != nil {
		t.Fatal(err)
	}
	dave := createRouterUser(t, "Dave", true)
	alice := createRouterUser(t, "Alice", true)

	family := models.Group{Name: "Family", Enabled: true, OwnerID: alice.ID}
	family.ID = uuid.New()
	createRouterRecord(t, &family)
	for _, memberID := range []uuid.UUID{alice.ID, erin.ID, dave.ID} {
		membership := models.GroupMembership{GroupID: family.ID, MemberID: memberID, Enabled: true}
		membership.ID = uuid.New()
		createRouterRecord(t, &membership)
	}
	shared := models.Wishlist{Name: "Alice list", Enabled: true, OwnerID: alice.ID, Date: &now, Claimable: &truth}
	shared.ID = uuid.New()
	createRouterRecord(t, &shared)
	share := models.WishlistMembership{GroupID: family.ID, WishlistID: shared.ID, Enabled: true}
	share.ID = uuid.New()
	createRouterRecord(t, &share)
	wish := models.Wish{Name: "Alice wish", Enabled: true, OwnerID: alice.ID, WishlistID: shared.ID}
	wish.ID = uuid.New()
	createRouterWish(t, wish)
	claim := models.WishClaim{WishID: wish.ID, UserID: dave.ID}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatal(err)
	}
	own := models.Wishlist{Name: "Erin list", Enabled: true, OwnerID: erin.ID, Date: &now}
	own.ID = uuid.New()
	createRouterRecord(t, &own)

	erinToken := token(erin.ID, false)
	send := func(method, path, body string) string {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", erinToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code >= 300 {
			t.Fatalf("%s %s = %d: %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	created := send("POST", "/api/auth/groups", `{"name":"Throwaway group","members":["`+dave.ID.String()+`"]}`)
	var groups struct {
		Groups []struct{ ID string } `json:"groups"`
	}
	if err := json.Unmarshal([]byte(created), &groups); err != nil || len(groups.Groups) == 0 {
		t.Fatalf("no group in %s", created)
	}
	responses := map[string]string{
		"new group":       created,
		"collaborator":    send("POST", "/api/auth/wishlists/"+own.ID.String()+"/collaborate", `{"users":["`+dave.ID.String()+`"]}`),
		"group members":   send("GET", "/api/auth/groups/"+family.ID.String()+"/members", ""),
		"groups":          send("GET", "/api/auth/groups", ""),
		"directory":       send("GET", "/api/auth/users", ""),
		"user":            send("GET", "/api/auth/users/"+dave.ID.String(), ""),
		"shared wishlist": send("GET", "/api/auth/wishlists/"+shared.ID.String(), ""),
		"wishlists":       send("GET", "/api/auth/wishlists", ""),
		"wishes":          send("GET", "/api/auth/wishes?wishlist="+shared.ID.String(), ""),
		"wish":            send("GET", "/api/auth/wishes/"+wish.ID.String(), ""),
	}
	for name, body := range responses {
		for _, leak := range []string{*dave.Email, *alice.Email, `"admin":true`, `"mfa_enabled":true`} {
			if strings.Contains(body, leak) {
				t.Errorf("%s response carries %s: %s", name, leak, body)
			}
		}
	}
}
