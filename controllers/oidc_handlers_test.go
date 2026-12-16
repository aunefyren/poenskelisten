package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	_ "aunefyren/poenskelisten/i18n/i18ntest" // adds the test language en-GB
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

// startFakeOIDCServer serves just enough of the OIDC discovery document for
// oidcprovider.Get() to build a client: a real network call would be a live
// IdP, but this is an in-process fake, so OIDCLogin/OIDCCallback can be
// exercised up to (not including) verifying a real signed ID token — that
// last step would need a full JWKS + signed JWT and is left untested here.
func startFakeOIDCServer(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"issuer":                 server.URL,
			"authorization_endpoint": server.URL + "/authorize",
			"token_endpoint":         server.URL + "/token",
			"jwks_uri":               server.URL + "/keys",
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"keys":[]}`))
	})
	// The token endpoint always fails, so callback tests that reach the code
	// exchange step exercise the "exchange failed" branch.
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	})

	return server
}

// enableFakeOIDC points the app config at a fake IdP so oidcprovider.Get()
// succeeds, and returns the server for further customization/inspection.
func enableFakeOIDC(t *testing.T) *httptest.Server {
	t.Helper()
	restoreConfig(t)
	server := startFakeOIDCServer(t)
	config.ConfigFile.OIDCEnabled = true
	config.ConfigFile.OIDCIssuerURL = server.URL
	config.ConfigFile.OIDCClientID = "test-client"
	config.ConfigFile.OIDCClientSecret = "test-secret"
	config.ConfigFile.OIDCRedirectURL = server.URL + "/callback"
	config.ConfigFile.OIDCProviderName = "Test IdP"
	return server
}

func disableOIDC() {
	config.ConfigFile.OIDCEnabled = false
	config.ConfigFile.OIDCIssuerURL = ""
	config.ConfigFile.OIDCClientID = ""
	config.ConfigFile.OIDCClientSecret = ""
	config.ConfigFile.OIDCRedirectURL = ""
}

func TestGetOIDCConfigDisabled(t *testing.T) {
	disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/config", nil)
	ctxTestHelper(w, req, APIGetOIDCConfig)

	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body["enabled"] != false {
		t.Errorf("enabled = %v, want false", body["enabled"])
	}
}

func TestGetOIDCConfigEnabled(t *testing.T) {
	server := enableFakeOIDC(t)
	defer disableOIDC()
	_ = server

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/config", nil)
	ctxTestHelper(w, req, APIGetOIDCConfig)

	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body["enabled"] != true {
		t.Errorf("enabled = %v, want true", body["enabled"])
	}
	if body["provider_name"] != "Test IdP" {
		t.Errorf("provider_name = %v, want Test IdP", body["provider_name"])
	}
	if body["local_login_enabled"] != true {
		t.Errorf("local_login_enabled = %v, want true by default", body["local_login_enabled"])
	}
	// Absolute, on the callback's origin, so a page opened on an additional URL
	// still starts the flow where the callback can read its cookies.
	if body["login_url"] != config.OIDCLoginURL() || !strings.HasPrefix(body["login_url"].(string), "http") {
		t.Errorf("login_url = %v, want the absolute %q", body["login_url"], config.OIDCLoginURL())
	}
}

func TestGetOIDCConfigLocalLoginDisabled(t *testing.T) {
	restoreConfig(t)
	enableFakeOIDC(t)
	defer disableOIDC()
	config.ConfigFile.LocalLoginDisabled = true
	defer func() { config.ConfigFile.LocalLoginDisabled = false }()

	w := httptest.NewRecorder()
	ctxTestHelper(w, httptest.NewRequest("GET", "/api/open/oidc/config", nil), APIGetOIDCConfig)

	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if body["local_login_enabled"] != false {
		t.Errorf("local_login_enabled = %v, want false", body["local_login_enabled"])
	}
}

func TestOIDCLoginNotConfigured(t *testing.T) {
	disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/login", nil)
	ctxTestHelper(w, req, OIDCLogin)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	loc := w.Header().Get("Location")
	if loc != "/login?error=Single+sign-on+is+not+available." {
		t.Errorf("Location = %q", loc)
	}
}

func TestOIDCLoginSuccess(t *testing.T) {
	server := enableFakeOIDC(t)
	defer disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/login", nil)
	ctxTestHelper(w, req, OIDCLogin)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	wantPrefix := server.URL + "/authorize"
	if len(loc) < len(wantPrefix) || loc[:len(wantPrefix)] != wantPrefix {
		t.Errorf("Location = %q, want prefix %q", loc, wantPrefix)
	}

	foundState, foundNonce := false, false
	for _, c := range w.Result().Cookies() {
		if c.Name == oidcStateCookie && c.Value != "" {
			foundState = true
		}
		if c.Name == oidcNonceCookie && c.Value != "" {
			foundNonce = true
		}
	}
	if !foundState {
		t.Error("expected the OIDC state cookie to be set")
	}
	if !foundNonce {
		t.Error("expected the OIDC nonce cookie to be set")
	}
}

func TestOIDCCallbackNotConfigured(t *testing.T) {
	disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/callback", nil)
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/login?error=Single+sign-on+is+not+available." {
		t.Errorf("Location = %q", loc)
	}
}

func TestOIDCCallbackStateMismatch(t *testing.T) {
	enableFakeOIDC(t)
	defer disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/callback?state=from-query&code=abc", nil)
	req.AddCookie(&http.Cookie{Name: oidcStateCookie, Value: "from-cookie"})
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	loc := w.Header().Get("Location")
	if loc != "/login?error=Single+sign-on+failed.+Please+try+again." {
		t.Errorf("Location = %q", loc)
	}

	// NOTE: OIDCCallback registers `defer clearFlowCookie(...)` for both flow
	// cookies, intending to always clear them. But every return path in that
	// function ends by calling ctx.Redirect, which (via gin's Render) calls
	// WriteHeader synchronously — finalizing the response headers immediately.
	// The deferred SetCookie calls run afterward, so they mutate the header
	// map too late to ever reach the client on any path, success or failure.
	// Not asserting cookie-clearing here since it doesn't currently happen;
	// see the test file's top-level report for this finding.
}

func TestOIDCCallbackMissingCode(t *testing.T) {
	enableFakeOIDC(t)
	defer disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/callback?state=matching-state", nil)
	req.AddCookie(&http.Cookie{Name: oidcStateCookie, Value: "matching-state"})
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/login?error=Single+sign-on+was+cancelled+or+failed." {
		t.Errorf("Location = %q", loc)
	}
}

// oidcSigningFixture is a fake IdP that also completes the token exchange with
// a real RS256-signed ID token, so OIDCCallback can be driven all the way
// through ID-token verification and account resolution.
type oidcSigningFixture struct {
	server    *httptest.Server
	signer    jose.Signer
	kid       string
	nextIDTok string
	// userInfo, when set, is served from the advertised userinfo endpoint;
	// userInfoCalls counts requests to it.
	userInfo      map[string]interface{}
	userInfoCalls int
}

func startFakeOIDCServerWithSigning(t *testing.T) *oidcSigningFixture {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate signing key: %v", err)
	}
	const kid = "test-key"
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: privateKey}, (&jose.SignerOptions{}).WithHeader(jose.HeaderKey("kid"), kid))
	if err != nil {
		t.Fatalf("failed to build signer: %v", err)
	}

	fixture := &oidcSigningFixture{signer: signer, kid: kid}

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	fixture.server = server

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"issuer":                 server.URL,
			"authorization_endpoint": server.URL + "/authorize",
			"token_endpoint":         server.URL + "/token",
			"jwks_uri":               server.URL + "/keys",
			"userinfo_endpoint":      server.URL + "/userinfo",
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		fixture.userInfoCalls++
		if fixture.userInfo == nil || r.Header.Get("Authorization") != "Bearer test-access-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(fixture.userInfo)
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
			Key:       &privateKey.PublicKey,
			KeyID:     kid,
			Algorithm: string(jose.RS256),
			Use:       "sig",
		}}}
		_ = json.NewEncoder(w).Encode(jwks)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"access_token": "test-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     fixture.nextIDTok,
		})
	})

	return fixture
}

// idTokenClaims mirrors the subset of standard + OIDC claims OIDCCallback reads.
type idTokenClaims struct {
	jwt.Claims
	Nonce         string `json:"nonce,omitempty"`
	Email         string `json:"email,omitempty"`
	EmailVerified bool   `json:"email_verified,omitempty"`
	GivenName     string `json:"given_name,omitempty"`
	FamilyName    string `json:"family_name,omitempty"`
	Name          string `json:"name,omitempty"`
}

// sign builds and sets the next ID token this fixture's /token endpoint will
// return, using the fixture's own server URL as both issuer and (implicitly)
// the audience the client validates against.
func (f *oidcSigningFixture) sign(t *testing.T, subject, nonce, email string, emailVerified bool, given, family, name string) {
	t.Helper()
	claims := idTokenClaims{
		Claims: jwt.Claims{
			Issuer:   f.server.URL,
			Subject:  subject,
			Audience: jwt.Audience{"test-client"},
			Expiry:   jwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt: jwt.NewNumericDate(time.Now()),
		},
		Nonce:         nonce,
		Email:         email,
		EmailVerified: emailVerified,
		GivenName:     given,
		FamilyName:    family,
		Name:          name,
	}
	tok, err := jwt.Signed(f.signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatalf("failed to sign ID token: %v", err)
	}
	f.nextIDTok = tok
}

func enableFakeOIDCWithSigning(t *testing.T) *oidcSigningFixture {
	t.Helper()
	restoreConfig(t)
	fixture := startFakeOIDCServerWithSigning(t)
	config.ConfigFile.OIDCEnabled = true
	config.ConfigFile.OIDCIssuerURL = fixture.server.URL
	config.ConfigFile.OIDCClientID = "test-client"
	config.ConfigFile.OIDCClientSecret = "test-secret"
	config.ConfigFile.OIDCRedirectURL = fixture.server.URL + "/callback"
	config.ConfigFile.OIDCProviderName = "Test IdP"
	return fixture
}

func callbackRequest(state string) *http.Request {
	req := httptest.NewRequest("GET", "/api/open/oidc/callback?state="+state+"&code=some-code", nil)
	req.AddCookie(&http.Cookie{Name: oidcStateCookie, Value: state})
	req.AddCookie(&http.Cookie{Name: oidcNonceCookie, Value: "matching-nonce"})
	return req
}

func TestOIDCCallbackMissingIDToken(t *testing.T) {
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	fixture.nextIDTok = "" // /token responds 200 but with an empty id_token

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login?error=Single+sign-on+failed." {
		t.Errorf("Location = %q", loc)
	}
}

func TestOIDCCallbackInvalidSignature(t *testing.T) {
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()

	// Sign with an unrelated key never published in this fixture's JWKS.
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate a second key: %v", err)
	}
	otherSigner, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: otherKey}, (&jose.SignerOptions{}).WithHeader(jose.HeaderKey("kid"), fixture.kid))
	if err != nil {
		t.Fatalf("failed to build a second signer: %v", err)
	}
	claims := idTokenClaims{
		Claims: jwt.Claims{
			Issuer: fixture.server.URL, Subject: "user-1", Audience: jwt.Audience{"test-client"},
			Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now()),
		},
		Nonce: "matching-nonce", Email: "ada@example.com", EmailVerified: true,
	}
	tok, err := jwt.Signed(otherSigner).Claims(claims).Serialize()
	if err != nil {
		t.Fatalf("failed to sign with the second key: %v", err)
	}
	fixture.nextIDTok = tok

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login?error=Single+sign-on+failed." {
		t.Errorf("Location = %q, want the generic sign-on-failed redirect for a bad signature", loc)
	}
}

func TestOIDCCallbackNonceMismatch(t *testing.T) {
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	fixture.sign(t, "user-1", "a-different-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login?error=Single+sign-on+failed.+Please+try+again." {
		t.Errorf("Location = %q", loc)
	}
}

func TestOIDCCallbackUnknownUserAutoCreateDisabled(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = false
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	if loc != "/login?error=No+account+is+linked+to+this+login.+Please+contact+an+administrator." {
		t.Errorf("Location = %q", loc)
	}
}

// Someone who registered the address without owning it must not get the
// owner's single sign-on: no session, and the account stays unlinked.
func TestOIDCCallbackRefusesUnconfirmedAccount(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	enablePrivateKey(t)
	config.ConfigFile.SMTPEnabled = false
	local := createTestUser(t)
	fixture.sign(t, "user-1", "matching-nonce", *local.Email, true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, "/login?error=An+account+already+uses+this+e-mail+address") {
		t.Errorf("Location = %q", loc)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == ssoCookieName && c.Value != "" {
			t.Error("an SSO session was issued for the unconfirmed account")
		}
	}
	stored, err := database.GetAllUserInformation(local.ID)
	if err != nil {
		t.Fatalf("GetAllUserInformation: %v", err)
	}
	if stored.HasOIDCIdentity() {
		t.Error("the account was linked to the identity provider")
	}
}

func TestOIDCCallbackSuccessAutoCreatesUser(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t) // issueSSOSession needs it
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
	foundSSOCookie := false
	for _, c := range w.Result().Cookies() {
		if c.Name == ssoCookieName && c.Value != "" {
			foundSSOCookie = true
		}
	}
	if !foundSSOCookie {
		t.Error("expected an SSO cookie to be set after a successful OIDC login")
	}
}

// An account created at single sign-on keeps the language the browser
// signed in with, as a locally registered one does.
func TestOIDCCallbackAutoCreatedUserKeepsBrowserLanguage(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	req := callbackRequest("matching-state")
	req.AddCookie(&http.Cookie{Name: LanguageCookie, Value: "en-GB"})
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	user, err := database.GetUserInformationByEmail("ada@example.com")
	if err != nil {
		t.Fatalf("auto-created user not found: %v", err)
	}
	full, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.Language != "en-GB" {
		t.Errorf("Language = %q, want the browser's en-GB", full.Language)
	}
}

// Without a language cookie, an account single sign-on creates takes the
// language the browser asks for, and the browser gets the account's
// language cookie as it signs in.
func TestOIDCCallbackAutoCreatedUserTakesTheAcceptedLanguage(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	req := callbackRequest("matching-state")
	req.Header.Set("Accept-Language", "en-GB,en;q=0.8")
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	user, err := database.GetUserInformationByEmail("ada@example.com")
	if err != nil {
		t.Fatalf("auto-created user not found: %v", err)
	}
	full, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.Language != "en-GB" {
		t.Errorf("Language = %q, want en-GB from Accept-Language", full.Language)
	}
	cookies := map[string]string{}
	for _, cookie := range w.Result().Cookies() {
		cookies[cookie.Name] = cookie.Value
	}
	if cookies[LanguageCookie] != "en-GB" || cookies[i18n.LanguageSourceCookie] != "account" {
		t.Errorf("language cookies = %v, want en-GB from the account", cookies)
	}
}

// A language cookie that came from another account, the previous user's on a
// shared computer, isn't carried into an account single sign-on creates.
func TestOIDCCallbackAutoCreatedUserIgnoresAnotherAccountsLanguage(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	req := callbackRequest("matching-state")
	req.AddCookie(&http.Cookie{Name: LanguageCookie, Value: "en-GB"})
	req.AddCookie(&http.Cookie{Name: i18n.LanguageSourceCookie, Value: "account"})
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", w.Code, w.Body.String())
	}
	user, err := database.GetUserInformationByEmail("ada@example.com")
	if err != nil {
		t.Fatalf("auto-created user not found: %v", err)
	}
	full, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.Language != "" {
		t.Errorf("Language = %q, want the server's default", full.Language)
	}
}

// Authelia >= 4.39 (by default) and other IdPs leave email/profile claims out
// of the ID token and serve them only from userinfo.
func TestOIDCCallbackUsesUserInfoClaims(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)
	fixture.sign(t, "user-1", "matching-nonce", "", false, "", "", "")
	fixture.userInfo = map[string]interface{}{
		"sub": "user-1", "email": "grace@example.com", "email_verified": true,
		"given_name": "Grace", "family_name": "Hopper",
	}

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if loc := w.Header().Get("Location"); w.Code != http.StatusFound || loc != "/" {
		t.Fatalf("status = %d, Location = %q; want 302 to /", w.Code, loc)
	}
	user, err := database.GetUserInformationByEmail("grace@example.com")
	if err != nil {
		t.Fatalf("expected an account provisioned from the userinfo email: %v", err)
	}
	if user.FirstName != "Grace" || user.LastName != "Hopper" {
		t.Errorf("name = %q %q, want Grace Hopper from userinfo", user.FirstName, user.LastName)
	}
}

func TestOIDCCallbackIgnoresUserInfoForOtherSubject(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	fixture.sign(t, "user-1", "matching-nonce", "", false, "", "", "")
	fixture.userInfo = map[string]interface{}{"sub": "someone-else", "email": "mallory@example.com", "email_verified": true}

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if loc := w.Header().Get("Location"); loc != "/login?error=Your+identity+provider+did+not+share+an+email+address." {
		t.Errorf("Location = %q, want the no-email error", loc)
	}
	if _, err := database.GetUserInformationByEmail("mallory@example.com"); err == nil {
		t.Error("an account was provisioned from another subject's userinfo")
	}
}

func TestOIDCCallbackSkipsUserInfoWhenIDTokenComplete(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	if fixture.userInfoCalls != 0 {
		t.Errorf("userinfo called %d times, want 0 when the ID token has email and name", fixture.userInfoCalls)
	}
}

func TestOIDCCallbackExchangeFails(t *testing.T) {
	enableFakeOIDC(t)
	defer disableOIDC()

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/open/oidc/callback?state=matching-state&code=some-code", nil)
	req.AddCookie(&http.Cookie{Name: oidcStateCookie, Value: "matching-state"})
	ctxTestHelper(w, req, OIDCCallback)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/login?error=Single+sign-on+failed." {
		t.Errorf("Location = %q", loc)
	}
}

// ctxTestHelper builds a gin test context around req and runs handler. It's
// named distinctly from the package's other test helpers (e.g. runHandler in
// oauth_metadata_test.go) since it also propagates the request's cookies,
// which those don't need.
func ctxTestHelper(w *httptest.ResponseRecorder, req *http.Request, handler gin.HandlerFunc) {
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = req
	handler(ctx)
}

func TestOIDCCallbackMalformedClaims(t *testing.T) {
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	// A well-formed, correctly signed token whose email claim has the wrong
	// type, so decoding into oidcClaims fails after verification succeeds.
	tok, err := jwt.Signed(fixture.signer).Claims(map[string]interface{}{
		"iss": fixture.server.URL, "sub": "user-1", "aud": "test-client",
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
		"nonce": "matching-nonce", "email": 42,
	}).Serialize()
	if err != nil {
		t.Fatalf("failed to sign ID token: %v", err)
	}
	fixture.nextIDTok = tok

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if loc := w.Header().Get("Location"); w.Code != http.StatusFound || loc != "/login?error=Single+sign-on+failed." {
		t.Errorf("status = %d Location = %q, want the generic sign-on-failed redirect", w.Code, loc)
	}
}

func TestOIDCCallbackSessionIssueFails(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	origAutoCreate, origKey := config.ConfigFile.OIDCAutoCreateUsers, config.ConfigFile.PrivateKey
	t.Cleanup(func() {
		config.ConfigFile.OIDCAutoCreateUsers, config.ConfigFile.PrivateKey = origAutoCreate, origKey
	})
	config.ConfigFile.OIDCAutoCreateUsers = true
	config.ConfigFile.PrivateKey = "" // GenerateSSOToken can't sign without it
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")

	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)

	if loc := w.Header().Get("Location"); w.Code != http.StatusFound || loc != "/login?error=Single+sign-on+failed." {
		t.Errorf("status = %d Location = %q, want the generic sign-on-failed redirect", w.Code, loc)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == ssoCookieName && c.Value != "" {
			t.Error("no SSO cookie should be set when the session can't be issued")
		}
	}
}

// oidcTestProvider discovers the signing fixture as a real *oidc.Provider, so
// mergeUserInfoClaims can be called directly against its userinfo endpoint.
func oidcTestProvider(t *testing.T, fixture *oidcSigningFixture) *oidc.Provider {
	t.Helper()
	provider, err := oidc.NewProvider(context.Background(), fixture.server.URL)
	if err != nil {
		t.Fatalf("failed to discover fake provider: %v", err)
	}
	return provider
}

func TestMergeUserInfoClaims(t *testing.T) {
	token := &oauth2.Token{AccessToken: "test-access-token", TokenType: "Bearer"}

	cases := []struct {
		name      string
		userInfo  map[string]interface{}
		claims    oidcClaims
		wantErr   bool
		wantClaim oidcClaims
	}{
		{
			name:      "userinfo request rejected",
			userInfo:  nil,
			claims:    oidcClaims{},
			wantErr:   true,
			wantClaim: oidcClaims{},
		},
		{
			name:      "undecodable extra claims",
			userInfo:  map[string]interface{}{"sub": "user-1", "given_name": 42},
			claims:    oidcClaims{},
			wantErr:   true,
			wantClaim: oidcClaims{},
		},
		{
			name:      "same email verified by userinfo",
			userInfo:  map[string]interface{}{"sub": "user-1", "email": "ada@example.com", "email_verified": true, "name": "Ada Lovelace"},
			claims:    oidcClaims{Email: "Ada@Example.com"},
			wantClaim: oidcClaims{Email: "Ada@Example.com", EmailVerified: true, Name: "Ada Lovelace"},
		},
		{
			name:      "different email does not verify",
			userInfo:  map[string]interface{}{"sub": "user-1", "email": "other@example.com", "email_verified": true},
			claims:    oidcClaims{Email: "ada@example.com", GivenName: "Ada"},
			wantClaim: oidcClaims{Email: "ada@example.com", GivenName: "Ada"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fixture := startFakeOIDCServerWithSigning(t)
			fixture.userInfo = c.userInfo
			provider := oidcTestProvider(t, fixture)

			claims := c.claims
			err := mergeUserInfoClaims(provider, token, "user-1", &claims)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if claims != c.wantClaim {
				t.Errorf("claims = %+v, want %+v", claims, c.wantClaim)
			}
		})
	}
}

// oidcSignIn completes one callback for the fixture's current ID token and
// fails the test unless it lands on the app.
func oidcSignIn(t *testing.T) {
	t.Helper()
	w := httptest.NewRecorder()
	ctxTestHelper(w, callbackRequest("matching-state"), OIDCCallback)
	if loc := w.Header().Get("Location"); w.Code != http.StatusFound || loc != "/" {
		t.Fatalf("status = %d, Location = %q; want 302 to /", w.Code, loc)
	}
}

// Issue #159: an email or name changed at the identity provider follows at
// the next sign-in, for an account that can't change them here.
func TestOIDCCallbackUpdatesChangedEmailAndName(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)

	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")
	oidcSignIn(t)
	created, err := database.GetUserInformationByEmail("ada@example.com")
	if err != nil {
		t.Fatalf("account not provisioned: %v", err)
	}

	fixture.sign(t, "user-1", "matching-nonce", "Ada.King@example.com", true, "ada", "king", "")
	oidcSignIn(t)

	user, err := database.GetUserInformationByEmail("ada.king@example.com")
	if err != nil {
		t.Fatalf("the new email doesn't resolve: %v", err)
	}
	if user.ID != created.ID {
		t.Errorf("new email resolves to %v, want the same account %v", user.ID, created.ID)
	}
	if user.FirstName != "Ada" || user.LastName != "King" {
		t.Errorf("name = %q %q, want Ada King", user.FirstName, user.LastName)
	}
	if _, err := database.GetUserInformationByEmail("ada@example.com"); err == nil {
		t.Error("the old email still resolves to an account")
	}
}

// An address another account uses isn't taken over, and doesn't stop the
// sign-in.
func TestOIDCCallbackKeepsEmailUsedByAnotherAccount(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)
	other := createTestUser(t)

	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")
	oidcSignIn(t)
	fixture.sign(t, "user-1", "matching-nonce", *other.Email, true, "Ada", "Lovelace", "")
	oidcSignIn(t)

	user, err := database.GetUserInformationByEmail("ada@example.com")
	if err != nil {
		t.Fatalf("the account lost its email: %v", err)
	}
	if owner, _ := database.GetUserInformationByEmail(*other.Email); owner.ID != other.ID || user.ID == other.ID {
		t.Error("the other account's email moved")
	}
}

// A sign-in without name claims keeps the stored name rather than replacing
// it with one made from the email.
func TestOIDCCallbackDoesNotOverwriteNameWithoutNameClaims(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	fixture := enableFakeOIDCWithSigning(t)
	defer disableOIDC()
	config.ConfigFile.OIDCAutoCreateUsers = true
	enablePrivateKey(t)

	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "Ada", "Lovelace", "")
	oidcSignIn(t)
	fixture.sign(t, "user-1", "matching-nonce", "ada@example.com", true, "", "", "")
	oidcSignIn(t)

	user, err := database.GetUserInformationByEmail("ada@example.com")
	if err != nil {
		t.Fatalf("GetUserInformationByEmail: %v", err)
	}
	if user.FirstName != "Ada" || user.LastName != "Lovelace" {
		t.Errorf("name = %q %q, want Ada Lovelace kept", user.FirstName, user.LastName)
	}
}
