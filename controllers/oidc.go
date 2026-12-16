package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/oidcprovider"
	"aunefyren/poenskelisten/utilities"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	oidcStateCookie = "oidc_state"
	oidcNonceCookie = "oidc_nonce"
	// oidcFlowCookieMaxAge bounds how long a login attempt (state/nonce) is valid.
	oidcFlowCookieMaxAge = 600 // 10 minutes
)

// htmlTagPattern matches a whole tag-like span, so a provider name such as
// "<img src=x>" is removed outright instead of leaving "img src=x" behind.
var htmlTagPattern = regexp.MustCompile(`<[^<>]*>`)

// APIGetOIDCConfig exposes just enough for the login page to render (or hide) the
// single sign-on button. It is intentionally public and reveals no secrets.
func APIGetOIDCConfig(context *gin.Context) {
	context.JSON(http.StatusOK, gin.H{
		"enabled":             config.ConfigFile.OIDCEnabled,
		"provider_name":       config.OIDCDisplayName(),
		"login_url":           config.OIDCLoginURL(),
		"local_login_enabled": config.LocalLoginEnabled(),
	})
}

// OIDCLogin starts the authorization-code flow: it stores a random state and
// nonce in short-lived cookies and redirects the browser to the identity
// provider.
func OIDCLogin(ctx *gin.Context) {
	client, err := oidcprovider.Get()
	if err != nil {
		logger.Log.Error("OIDC login requested but not available. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on is not available."))
		return
	}

	state, err := randomToken()
	if err != nil {
		logger.Log.Error("Failed to generate OIDC state. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on failed to start."))
		return
	}
	nonce, err := randomToken()
	if err != nil {
		logger.Log.Error("Failed to generate OIDC nonce. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on failed to start."))
		return
	}

	setFlowCookie(ctx, oidcStateCookie, state)
	setFlowCookie(ctx, oidcNonceCookie, nonce)

	authURL := client.OAuth2Config.AuthCodeURL(state, oidc.Nonce(nonce))
	ctx.Redirect(http.StatusFound, authURL)
}

// OIDCCallback completes the flow: it validates state, exchanges the code,
// verifies the ID token (signature, audience, nonce), resolves the local account,
// and issues a session cookie before redirecting back into the app.
func OIDCCallback(ctx *gin.Context) {
	client, err := oidcprovider.Get()
	if err != nil {
		logger.Log.Error("OIDC callback but provider unavailable. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on is not available."))
		return
	}

	// Validate state (CSRF protection).
	stateParam := ctx.Query("state")
	stateCookie, _ := ctx.Cookie(oidcStateCookie)
	if stateParam == "" || stateCookie == "" || stateParam != stateCookie {
		logger.Log.Error("OIDC callback state mismatch.")
		redirectLoginError(ctx, i18n.N("Single sign-on failed. Please try again."))
		return
	}

	code := ctx.Query("code")
	if code == "" {
		logger.Log.Error("OIDC callback missing code. Provider error: " + ctx.Query("error"))
		redirectLoginError(ctx, i18n.N("Single sign-on was cancelled or failed."))
		return
	}

	oauth2Token, err := client.OAuth2Config.Exchange(context.Background(), code)
	if err != nil {
		logger.Log.Error("OIDC code exchange failed. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on failed."))
		return
	}

	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		logger.Log.Error("OIDC token response missing id_token.")
		redirectLoginError(ctx, i18n.N("Single sign-on failed."))
		return
	}

	idToken, err := client.Verifier.Verify(context.Background(), rawIDToken)
	if err != nil {
		logger.Log.Error("OIDC ID token verification failed. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on failed."))
		return
	}

	// Bind the token to this browser's login attempt.
	nonceCookie, _ := ctx.Cookie(oidcNonceCookie)
	if idToken.Nonce == "" || idToken.Nonce != nonceCookie {
		logger.Log.Error("OIDC nonce mismatch.")
		redirectLoginError(ctx, i18n.N("Single sign-on failed. Please try again."))
		return
	}

	var claims oidcClaims
	if err := idToken.Claims(&claims); err != nil {
		logger.Log.Error("Failed to parse OIDC claims. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on failed."))
		return
	}

	// Many IdPs (e.g. Authelia >= 4.39, by default) put the email/profile claims
	// only in the userinfo response, not the ID token. A userinfo failure isn't
	// fatal here: account resolution below still refuses a missing email.
	if claims.Email == "" || !claims.hasName() {
		if err := mergeUserInfoClaims(client.Provider, oauth2Token, idToken.Subject, &claims); err != nil {
			logger.Log.Warn("Failed to read OIDC userinfo claims. Error: " + err.Error())
		}
	}

	firstName, lastName := deriveNames(claims.GivenName, claims.FamilyName, claims.Name, claims.Email)
	// Same normalisation a locally registered name gets from its sanitize tag.
	firstName, lastName = utilities.CapitalizeFirst(firstName), utilities.CapitalizeFirst(lastName)

	user, err := database.ResolveOIDCUser(
		idToken.Issuer,
		idToken.Subject,
		claims.Email,
		firstName,
		lastName,
		claims.EmailVerified,
		config.ConfigFile.OIDCAutoCreateUsers,
		// A new account keeps the language this browser picked, as at
		// registration.
		newAccountLanguage(ctx),
	)
	if err != nil {
		logger.Log.Error("Failed to resolve OIDC user. Error: " + err.Error())
		redirectLoginError(ctx, oidcResolveErrorMessage(err))
		return
	}

	// An account without a password can't change its email or name here, so
	// it follows the IdP. A failure here mustn't lock the person out: they
	// sign in with the profile as it was.
	syncFirstName, syncLastName, hasName := providerNames(claims.GivenName, claims.FamilyName, claims.Name)
	if hasName {
		syncFirstName, syncLastName = utilities.CapitalizeFirst(syncFirstName), utilities.CapitalizeFirst(syncLastName)
	}
	synced, err := database.SyncOIDCProfile(user, claims.Email, claims.EmailVerified, syncFirstName, syncLastName)
	if err != nil {
		logger.Log.Warn("Failed to update the account from OIDC claims. Error: " + err.Error())
	}
	user = synced

	// OIDC login establishes the SSO session; the frontend then continues the OAuth
	// authorization flow (on load) to obtain tokens.
	if err := issueSSOSession(ctx, user); err != nil {
		logger.Log.Error("Failed to issue session after OIDC login. Error: " + err.Error())
		redirectLoginError(ctx, i18n.N("Single sign-on failed."))
		return
	}

	// gin finalizes response headers at redirect time, so the one-time flow
	// cookies must be cleared before Redirect is called, not deferred after it.
	clearFlowCookie(ctx, oidcStateCookie)
	clearFlowCookie(ctx, oidcNonceCookie)

	ctx.Redirect(http.StatusFound, "/")
}

// oidcClaims is the subset of ID-token/userinfo claims used to resolve and
// provision the local account.
type oidcClaims struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Name          string `json:"name"`
}

func (c oidcClaims) hasName() bool {
	return c.GivenName != "" || c.FamilyName != "" || c.Name != ""
}

// mergeUserInfoClaims fills claims missing from the ID token from the IdP's
// userinfo endpoint. Claims the ID token did carry are never overridden.
func mergeUserInfoClaims(provider *oidc.Provider, token *oauth2.Token, subject string, claims *oidcClaims) error {
	info, err := provider.UserInfo(context.Background(), oauth2.StaticTokenSource(token))
	if err != nil {
		return err
	}
	// OIDC Core 5.3.2: a userinfo response for a different subject than the ID
	// token must not be used (it could be a substituted token's).
	if info.Subject != subject {
		return errors.New("userinfo subject does not match the ID token subject")
	}

	var extra oidcClaims
	if err := info.Claims(&extra); err != nil {
		return err
	}

	// email and email_verified travel together: verification only counts for
	// the address it was asserted about.
	if claims.Email == "" {
		claims.Email = extra.Email
		claims.EmailVerified = extra.EmailVerified
	} else if strings.EqualFold(claims.Email, extra.Email) && extra.EmailVerified {
		claims.EmailVerified = true
	}
	if !claims.hasName() {
		claims.GivenName = extra.GivenName
		claims.FamilyName = extra.FamilyName
		claims.Name = extra.Name
	}
	return nil
}

// deriveNames picks a first/last name from the available claims, falling back to
// the display name and finally the email local-part so the account always has
// something readable. Characters a local registration rejects are dropped rather
// than failing the sign-in, since the user can't fix them from here.
func deriveNames(given string, family string, name string, email string) (firstName string, lastName string) {
	if firstName, lastName, ok := providerNames(given, family, name); ok {
		return firstName, lastName
	}

	firstName = "User"
	if local, _, found := strings.Cut(email, "@"); found {
		if local = cleanProviderName(local); local != "" {
			firstName = local
		}
	}
	return firstName, cleanProviderName(family)
}

// providerNames is the first/last name the IdP's name claims give, cleaned as
// deriveNames cleans them, with ok false when they give no first name. Unlike
// deriveNames it never falls back to the email, so a sign-in that sends no
// name can't overwrite a stored one with it.
func providerNames(given string, family string, name string) (firstName string, lastName string, ok bool) {
	given = cleanProviderName(given)
	family = cleanProviderName(family)
	// The given name decides, not the pair: a family name alone would leave the
	// account with an empty first name.
	if given != "" {
		return given, family, true
	}

	// strings.Fields collapses runs of whitespace, so "Ada  Lovelace" splits
	// cleanly and a middle name folds into the last name.
	if fields := strings.Fields(cleanProviderName(name)); len(fields) > 0 {
		return fields[0], strings.Join(fields[1:], " "), true
	}
	return "", family, false
}

// cleanProviderName removes tag-like spans and then any stray character that
// ValidateTextCharacters rejects, and trims the result.
func cleanProviderName(text string) string {
	text = htmlTagPattern.ReplaceAllString(text, " ")
	text = strings.Map(func(r rune) rune {
		if valid, _ := utilities.ValidateTextCharacters(string(r)); !valid {
			return -1
		}
		return r
	}, text)
	return strings.TrimSpace(text)
}

// oidcResolveErrorMessage maps resolution errors to safe user-facing text.
func oidcResolveErrorMessage(err error) string {
	switch {
	case errors.Is(err, database.ErrOIDCEmailNotVerified):
		return i18n.N("Your identity provider has not verified your email address.")
	case errors.Is(err, database.ErrOIDCUserNotFound):
		return i18n.N("No account is linked to this login. Please contact an administrator.")
	case errors.Is(err, database.ErrOIDCAccountNotConfirmed):
		return i18n.N("An account already uses this e-mail address and has not confirmed it. Sign in with your password, or contact an administrator.")
	case errors.Is(err, database.ErrOIDCNoEmail):
		return i18n.N("Your identity provider did not share an email address.")
	default:
		return i18n.N("Single sign-on failed.")
	}
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// cookieSecure reports whether the auth cookies on this response should be
// Secure. It follows the origin the browser is actually on, not only the external
// URL: with an https external URL plus a plain-http LAN address in the additional
// URLs, a Secure cookie set over http would be dropped by the browser and login
// from the LAN address would silently fail. A configured origin matching the
// Host header wins over X-Forwarded-Proto, so a proxy that mislabels the scheme
// can't downgrade cookies on the external URL.
func cookieSecure(ctx *gin.Context) bool {
	if ctx.Request.TLS != nil {
		return true
	}
	for _, origin := range config.AllowedOrigins() {
		parsed, err := url.Parse(origin)
		if err == nil && strings.EqualFold(parsed.Host, ctx.Request.Host) {
			return parsed.Scheme == "https"
		}
	}
	if proto := ctx.GetHeader("X-Forwarded-Proto"); proto != "" {
		return strings.EqualFold(strings.TrimSpace(strings.Split(proto, ",")[0]), "https")
	}
	return strings.HasPrefix(strings.ToLower(config.ConfigFile.PoenskelistenExternalURL), "https")
}

func setFlowCookie(ctx *gin.Context, name string, value string) {
	// Lax so the cookie survives the top-level redirect back from the IdP, while
	// still not being sent on cross-site subrequests. HttpOnly: JS never needs it.
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(name, value, oidcFlowCookieMaxAge, "/", "", cookieSecure(ctx), true)
}

func clearFlowCookie(ctx *gin.Context, name string) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(name, "", -1, "/", "", cookieSecure(ctx), true)
}

// redirectLoginError sends the browser to the login page with message, which
// stays English in the URL: the login page translates it (callers mark it
// with i18n.N).
func redirectLoginError(ctx *gin.Context, message string) {
	// Cookies must be cleared before Redirect is called: gin finalizes response
	// headers at that point, so a deferred SetCookie afterwards is too late.
	// Clearing cookies that were never set (e.g. failures before the OIDC flow
	// started) is a harmless no-op.
	clearFlowCookie(ctx, oidcStateCookie)
	clearFlowCookie(ctx, oidcNonceCookie)
	ctx.Redirect(http.StatusFound, "/login?error="+url.QueryEscape(message))
}
