package controllers

import (
	"aunefyren/poenskelisten/auth"
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/oauth"
	"aunefyren/poenskelisten/utilities"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

const authorizationCodeTTL = 60 * time.Second

// resolveSSOUser validates the SSO cookie and returns the logged-in user. It
// enforces the global logout marker (SessionsInvalidatedAt).
func resolveSSOUser(ctx *gin.Context) (models.User, bool) {
	ssoToken, err := ctx.Cookie(ssoCookieName)
	if err != nil || ssoToken == "" {
		return models.User{}, false
	}
	claims, err := auth.ValidateSSOToken(ssoToken)
	if err != nil {
		return models.User{}, false
	}
	user, err := database.GetAllUserInformation(claims.UserID)
	if err != nil {
		return models.User{}, false
	}
	if auth.IssuedBeforeSignOut(claims.IssuedAt, user.SessionsInvalidatedAt) {
		return models.User{}, false
	}
	return user, true
}

// resolveGateUser identifies the user for endpoints used during the login gate
// (email verification, forced MFA enrollment). Such a user is authenticated at
// the SSO layer but may not yet hold an OAuth access token, so we accept either:
// the access token (fully logged-in, e.g. voluntary MFA setup from the account
// page) or, failing that, the SSO cookie (logged in but gated before tokens).
func resolveGateUser(ctx *gin.Context) (models.User, bool) {
	if userID, err := middlewares.GetAuthUsername(ctx.GetHeader("Authorization")); err == nil {
		if user, err := database.GetAllUserInformation(userID); err == nil {
			return user, true
		}
	}
	return resolveSSOUser(ctx)
}

// resolveResource applies the audience rule shared by /oauth/authorize, the
// consent form and both token grants, returning the resource to issue for. The
// JSON API is reserved for the first-party web app: it has no per-route scope
// checks, so an API token held by a third-party client would be full account
// (and admin) access whatever the user consented to. Third-party clients may
// only target MCP, whose tools each enforce an mcp:* scope, and only while MCP is
// enabled. An omitted resource defaults to the one the client is allowed.
func resolveResource(client models.OAuthClient, requested string) (string, bool) {
	if requested == "" {
		requested = config.MCPResource()
		if client.IsFirstParty {
			requested = config.APIResource()
		}
	}
	switch requested {
	case config.APIResource():
		return requested, client.IsFirstParty
	case config.MCPResource():
		return requested, config.ConfigFile.MCPEnabled
	}
	return "", false
}

// loginGate is the page a signed-in user must go through before any client
// gets tokens for them, or "" when there is none: verifying their e-mail,
// then enrolling in MFA where it is enforced. Authorize, consent and both
// token grants check it, so none of them is a way around it.
func loginGate(user models.User) string {
	if config.ConfigFile.SMTPEnabled && (user.Verified == nil || !*user.Verified) {
		return "/verify"
	}
	// Local MFA only guards password login; with that disabled, a linked local
	// account signs in via the IdP (which owns MFA), so enrollment would be moot.
	if config.ConfigFile.MFAEnforced && config.LocalLoginEnabled() && user.IsLocalAuth() && !user.IsMFAEnabled() {
		return "/enroll"
	}
	return ""
}

// APIOAuthAuthorize is the authorization endpoint (RFC 6749 §4.1 + PKCE).
func APIOAuthAuthorize(ctx *gin.Context) {
	q := ctx.Request.URL.Query()
	clientID := q.Get("client_id")
	redirectURI := q.Get("redirect_uri")
	responseType := q.Get("response_type")
	scopeParam := q.Get("scope")
	state := q.Get("state")
	challenge := q.Get("code_challenge")
	challengeMethod := q.Get("code_challenge_method")
	resource := q.Get("resource")

	client, found, err := database.GetOAuthClient(clientID)
	if err != nil {
		logger.Log.Error("Failed to load OAuth client. Error: " + err.Error())
		ctx.String(http.StatusInternalServerError, i18n.T(RequestLanguage(ctx), "Authorization error."))
		return
	}
	// Before redirect_uri is validated we must not redirect anywhere.
	if !found || !client.IsEnabled() {
		ctx.String(http.StatusBadRequest, i18n.T(RequestLanguage(ctx), "Unknown or disabled client."))
		return
	}
	if !client.HasRedirectURI(redirectURI) {
		if client.IsFirstParty {
			logger.Log.Warn("Login attempted from an origin that isn't allowed (redirect URI " + strconv.Quote(redirectURI) + "). Open Pønskelisten on " + config.OAuthIssuer() + ", or add the origin to additionalurls.")
			renderOriginNotAllowedPage(ctx, redirectURI)
			return
		}
		ctx.String(http.StatusBadRequest, i18n.T(RequestLanguage(ctx), "Invalid redirect URI."))
		return
	}

	// Anyone can register a client with any redirect URI, so errors found
	// before the user has signed in and approved it are shown here instead
	// of redirecting there (RFC 9700 section 4.11.2): otherwise this endpoint
	// would send anyone anywhere. The web app's URIs come from the config.
	authError := func(code string) {
		if client.IsFirstParty {
			redirectAuthError(ctx, redirectURI, state, code)
			return
		}
		ctx.String(http.StatusBadRequest, i18n.T(RequestLanguage(ctx), "Invalid authorization request ({code}).", "code", code))
	}
	if responseType != "code" {
		authError("unsupported_response_type")
		return
	}
	if challenge == "" || challengeMethod != "S256" {
		authError("invalid_request")
		return
	}

	requested := oauth.FilterValid(oauth.Parse(scopeParam))
	if len(requested) == 0 || !client.AllowsScopes(requested) {
		authError("invalid_scope")
		return
	}

	resource, ok := resolveResource(client, resource)
	if !ok {
		authError("invalid_target")
		return
	}

	// Authenticate the resource owner via the SSO session.
	user, loggedIn := resolveSSOUser(ctx)
	if !loggedIn {
		next := ctx.Request.URL.RequestURI()
		ctx.Redirect(http.StatusFound, "/login?next="+url.QueryEscape(next))
		return
	}

	if gate := loginGate(user); gate != "" {
		ctx.Redirect(http.StatusFound, gate)
		return
	}

	// Consent (auto-approved for the first-party client).
	if !client.IsFirstParty {
		consent, haveConsent, _ := database.GetConsent(user.ID, clientID)
		if !haveConsent || !consent.Covers(requested) {
			renderConsentPage(ctx, client, requested, redirectURI, state, challenge, resource)
			return
		}
	}

	issueAuthorizationCode(ctx, client, user, redirectURI, requested, resource, challenge, state)
}

// APIOAuthConsent handles the consent form submission for non-first-party clients.
func APIOAuthConsent(ctx *gin.Context) {
	user, loggedIn := resolveSSOUser(ctx)
	if !loggedIn {
		ctx.Redirect(http.StatusFound, "/login")
		return
	}

	clientID := ctx.PostForm("client_id")
	redirectURI := ctx.PostForm("redirect_uri")
	state := ctx.PostForm("state")
	challenge := ctx.PostForm("code_challenge")
	resource := ctx.PostForm("resource")
	requested := oauth.FilterValid(oauth.Parse(ctx.PostForm("scope")))

	// The web app never asks for consent: a consent posted for it would only
	// be a way to a code that skips authorize.
	client, found, err := database.GetOAuthClient(clientID)
	if err != nil || !found || !client.IsEnabled() || client.IsFirstParty || !client.HasRedirectURI(redirectURI) {
		ctx.String(http.StatusBadRequest, i18n.T(RequestLanguage(ctx), "Invalid consent request."))
		return
	}
	if gate := loginGate(user); gate != "" {
		ctx.Redirect(http.StatusFound, gate)
		return
	}

	if ctx.PostForm("action") != "allow" {
		redirectAuthError(ctx, redirectURI, state, "access_denied")
		return
	}
	if len(requested) == 0 || !client.AllowsScopes(requested) {
		redirectAuthError(ctx, redirectURI, state, "invalid_scope")
		return
	}
	// The form round-trips through the browser, so its resource is re-checked
	// rather than trusted from the consent page.
	resource, ok := resolveResource(client, resource)
	if !ok {
		redirectAuthError(ctx, redirectURI, state, "invalid_target")
		return
	}

	if err := database.UpsertConsent(user.ID, clientID, requested); err != nil {
		logger.Log.Error("Failed to store consent. Error: " + err.Error())
		ctx.String(http.StatusInternalServerError, i18n.T(RequestLanguage(ctx), "Failed to store consent."))
		return
	}

	issueAuthorizationCode(ctx, client, user, redirectURI, requested, resource, challenge, state)
}

// issueAuthorizationCode mints a single-use code and redirects back to the client.
func issueAuthorizationCode(ctx *gin.Context, client models.OAuthClient, user models.User, redirectURI string, scopes []string, resource string, challenge string, state string) {
	codePlain, err := utilities.GenerateOpaqueToken()
	if err != nil {
		logger.Log.Error("Failed to generate authorization code. Error: " + err.Error())
		redirectAuthError(ctx, redirectURI, state, "server_error")
		return
	}

	code := models.AuthorizationCode{
		CodeHash:            utilities.HashOpaqueToken(codePlain),
		ClientID:            client.ClientID,
		UserID:              user.ID,
		RedirectURI:         redirectURI,
		Scope:               strings.Join(scopes, " "),
		Resource:            resource,
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		ExpiresAt:           time.Now().Add(authorizationCodeTTL),
	}
	if _, err := database.CreateAuthorizationCode(code); err != nil {
		logger.Log.Error("Failed to store authorization code. Error: " + err.Error())
		redirectAuthError(ctx, redirectURI, state, "server_error")
		return
	}

	target, err := url.Parse(redirectURI)
	if err != nil {
		ctx.String(http.StatusBadRequest, i18n.T(RequestLanguage(ctx), "Invalid redirect URI."))
		return
	}
	rq := target.Query()
	rq.Set("code", codePlain)
	if state != "" {
		rq.Set("state", state)
	}
	target.RawQuery = rq.Encode()
	ctx.Redirect(http.StatusFound, target.String())
}

// APIOAuthToken is the token endpoint.
func APIOAuthToken(ctx *gin.Context) {
	switch ctx.PostForm("grant_type") {
	case "authorization_code":
		handleAuthorizationCodeGrant(ctx)
	case "refresh_token":
		handleRefreshTokenGrant(ctx)
	default:
		tokenError(ctx, http.StatusBadRequest, "unsupported_grant_type", "")
	}
}

func handleAuthorizationCodeGrant(ctx *gin.Context) {
	clientID := ctx.PostForm("client_id")
	client, ok := authenticateClient(ctx, clientID)
	if !ok {
		return
	}

	code, err := database.ConsumeAuthorizationCode(utilities.HashOpaqueToken(ctx.PostForm("code")))
	if err != nil {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "authorization code invalid, expired, or already used")
		return
	}
	if code.ClientID != client.ClientID || code.RedirectURI != ctx.PostForm("redirect_uri") {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "code binding mismatch")
		return
	}
	if !auth.VerifyPKCE(ctx.PostForm("code_verifier"), code.CodeChallenge) {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}
	if resource, ok := resolveResource(client, code.Resource); !ok || resource != code.Resource {
		tokenError(ctx, http.StatusBadRequest, "invalid_target", "resource not allowed for this client")
		return
	}

	user, err := database.GetAllUserInformation(code.UserID)
	if err != nil {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "user not found")
		return
	}
	if loginGate(user) != "" {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "the account must finish signing in first")
		return
	}

	issueTokenResponse(ctx, client, user, code.Scope, code.Resource)
}

func handleRefreshTokenGrant(ctx *gin.Context) {
	clientID := ctx.PostForm("client_id")
	client, ok := authenticateClient(ctx, clientID)
	if !ok {
		return
	}

	oldPlain := ctx.PostForm("refresh_token")
	if client.IsFirstParty {
		if cookie, err := ctx.Cookie(refreshCookieName); err == nil {
			oldPlain = cookie
		}
	}
	if oldPlain == "" {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "missing refresh token")
		return
	}

	newPlain, err := utilities.GenerateOpaqueToken()
	if err != nil {
		tokenError(ctx, http.StatusInternalServerError, "server_error", "")
		return
	}
	result, err := database.RotateSession(utilities.HashOpaqueToken(oldPlain), utilities.HashOpaqueToken(newPlain), ctx.GetHeader("User-Agent"), ctx.ClientIP())
	if err != nil {
		if client.IsFirstParty {
			clearRefreshCookie(ctx)
		}
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "refresh token invalid or expired")
		return
	}

	// A refresh token only works for the client it was issued to, and only for
	// an audience that client may still hold. Sessions minted before the
	// audience rule existed are cut off here rather than refreshed forever.
	if resource, ok := resolveResource(client, result.Resource); result.ClientID != client.ClientID || !ok || resource != result.Resource {
		if result.Rotated {
			if err := database.RevokeSessionByRefreshHash(utilities.HashOpaqueToken(newPlain)); err != nil {
				logger.Log.Error("Failed to revoke rejected refresh session. Error: " + err.Error())
			}
		}
		if client.IsFirstParty {
			clearRefreshCookie(ctx)
		}
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "refresh token not valid for this client or resource")
		return
	}

	user, err := database.GetAllUserInformation(result.UserID)
	if err != nil {
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "user not found")
		return
	}
	// An account may have to verify a new e-mail address or enroll in MFA
	// since its session began; it gets no new token until it has.
	if loginGate(user) != "" {
		if result.Rotated {
			if err := database.RevokeSessionByRefreshHash(utilities.HashOpaqueToken(newPlain)); err != nil {
				logger.Log.Error("Failed to revoke refused refresh session. Error: " + err.Error())
			}
		}
		if client.IsFirstParty {
			clearRefreshCookie(ctx)
		}
		tokenError(ctx, http.StatusBadRequest, "invalid_grant", "the account must finish signing in first")
		return
	}

	accessToken, err := auth.GenerateOAuthAccessToken(user.ID, client.ClientID, result.Resource, result.Scope, user.Admin, *user.Verified)
	if err != nil {
		tokenError(ctx, http.StatusInternalServerError, "server_error", "")
		return
	}

	resp := gin.H{
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   int(config.AccessTokenLifetime().Seconds()),
		"scope":        result.Scope,
	}
	if scopeContains(result.Scope, "openid") {
		if idToken, err := idTokenFor(user, client.ClientID, result.Scope); err == nil {
			resp["id_token"] = idToken
		}
	}

	if client.IsFirstParty {
		if result.Rotated {
			setRefreshCookie(ctx, newPlain)
		}
		setMenuCookie(ctx, user.Admin)
	} else if result.Rotated {
		resp["refresh_token"] = newPlain
	} else {
		resp["refresh_token"] = oldPlain
	}

	ctx.JSON(http.StatusOK, resp)
}

// issueTokenResponse mints and delivers access + refresh (+ id) tokens.
func issueTokenResponse(ctx *gin.Context, client models.OAuthClient, user models.User, scope string, resource string) {
	refreshPlain, err := utilities.GenerateOpaqueToken()
	if err != nil {
		tokenError(ctx, http.StatusInternalServerError, "server_error", "")
		return
	}
	if _, err := database.CreateOAuthRefreshSession(user.ID, utilities.HashOpaqueToken(refreshPlain), client.ClientID, scope, resource, ctx.GetHeader("User-Agent"), ctx.ClientIP()); err != nil {
		tokenError(ctx, http.StatusInternalServerError, "server_error", "")
		return
	}

	accessToken, err := auth.GenerateOAuthAccessToken(user.ID, client.ClientID, resource, scope, user.Admin, *user.Verified)
	if err != nil {
		tokenError(ctx, http.StatusInternalServerError, "server_error", "")
		return
	}

	resp := gin.H{
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   int(config.AccessTokenLifetime().Seconds()),
		"scope":        scope,
	}
	if scopeContains(scope, "openid") {
		if idToken, err := idTokenFor(user, client.ClientID, scope); err == nil {
			resp["id_token"] = idToken
		}
	}

	// First-party browser client keeps the refresh token in an HttpOnly cookie
	// (XSS-safe); other clients receive it in the response body.
	if client.IsFirstParty {
		setRefreshCookie(ctx, refreshPlain)
		setMenuCookie(ctx, user.Admin)
	} else {
		resp["refresh_token"] = refreshPlain
	}

	ctx.JSON(http.StatusOK, resp)
}

// APIOAuthRevoke revokes a refresh token (RFC 7009) and clears the browser's
// refresh + SSO cookies — it doubles as the web app's logout.
func APIOAuthRevoke(ctx *gin.Context) {
	token := ctx.PostForm("token")
	if token == "" {
		if cookie, err := ctx.Cookie(refreshCookieName); err == nil {
			token = cookie
		}
	}
	if token != "" {
		if err := database.RevokeSessionByRefreshHash(utilities.HashOpaqueToken(token)); err != nil {
			logger.Log.Error("Failed to revoke session. Error: " + err.Error())
		}
	}
	clearRefreshCookie(ctx)
	clearSSOCookie(ctx)
	ctx.JSON(http.StatusOK, gin.H{"message": "Revoked."})
}

// authenticateClient loads and authenticates the client at the token endpoint.
// Public clients need no secret (PKCE proves possession); confidential clients
// present a secret.
func authenticateClient(ctx *gin.Context, clientID string) (models.OAuthClient, bool) {
	client, found, err := database.GetOAuthClient(clientID)
	if err != nil || !found || !client.IsEnabled() {
		tokenError(ctx, http.StatusUnauthorized, "invalid_client", "")
		return models.OAuthClient{}, false
	}
	if !client.IsPublic {
		secret := ctx.PostForm("client_secret")
		if client.ClientSecretHash == nil || bcrypt.CompareHashAndPassword([]byte(*client.ClientSecretHash), []byte(secret)) != nil {
			tokenError(ctx, http.StatusUnauthorized, "invalid_client", "")
			return models.OAuthClient{}, false
		}
	}
	return client, true
}

// renderOriginNotAllowedPage explains a first-party redirect mismatch to the
// person in front of the browser. It is almost always an instance opened on an
// address that isn't configured (a LAN IP, a new hostname, or no external URL
// at all), so it says which address to use and what an admin can add.
func renderOriginNotAllowedPage(ctx *gin.Context, redirectURI string) {
	origin := strings.TrimSuffix(redirectURI, "/oauth/callback")
	if parsed, err := url.Parse(redirectURI); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origin = parsed.Scheme + "://" + parsed.Host
	}
	issuer := config.OAuthIssuer()
	lang := RequestLanguage(ctx)

	page := `<!doctype html><html lang="` + lang + `" dir="` + i18n.Direction(lang) + `"><head><meta charset="utf-8"><title>` + i18n.HTML(lang, "Can't log in here") + `</title></head><body>` +
		`<h2>` + i18n.HTML(lang, "Can't log in from this address") + `</h2>` +
		`<p>` + i18n.HTML(lang, "This page was opened on {address}, which isn't set up for logging in.", "address", `<code>`+htmlEscape(origin)+`</code>`) + `</p>` +
		`<p>` + i18n.HTML(lang, "Open {address} instead.", "address", `<a href="`+htmlEscape(issuer)+`/">`+htmlEscape(issuer)+`</a>`) + `</p>` +
		`<p>` + i18n.HTML(lang, "Administrators: to allow this address, add it to {additionalurls} (or set {externalurl} if this is the main address) and restart.",
		"additionalurls", `<code>additionalurls</code>`, "externalurl", `<code>externalurl</code>`) + `</p>` +
		`</body></html>`

	ctx.Header("Vary", LanguageVary)
	ctx.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte(page))
}

func renderConsentPage(ctx *gin.Context, client models.OAuthClient, scopes []string, redirectURI string, state string, challenge string, resource string) {
	lang := RequestLanguage(ctx)
	var items strings.Builder
	for _, name := range scopes {
		desc := name
		if s, ok := oauth.Lookup(name); ok {
			desc = i18n.T(lang, s.Description)
		}
		items.WriteString("<li>" + htmlEscape(desc) + "</li>")
	}

	page := `<!doctype html><html lang="` + lang + `" dir="` + i18n.Direction(lang) + `"><head><meta charset="utf-8"><title>` + i18n.HTML(lang, "Authorize") + `</title></head><body>` +
		`<h2>` + i18n.HTML(lang, "{app} wants to access your account", "app", htmlEscape(client.ClientName)) + `</h2>` +
		`<ul>` + items.String() + `</ul>` +
		`<form method="post" action="/oauth/consent">` +
		hiddenField("client_id", client.ClientID) +
		hiddenField("redirect_uri", redirectURI) +
		hiddenField("scope", strings.Join(scopes, " ")) +
		hiddenField("state", state) +
		hiddenField("code_challenge", challenge) +
		hiddenField("resource", resource) +
		`<button type="submit" name="action" value="allow">` + i18n.HTML(lang, "Allow") + `</button> ` +
		`<button type="submit" name="action" value="deny">` + i18n.HTML(lang, "Deny") + `</button>` +
		`</form></body></html>`

	ctx.Header("Vary", LanguageVary)
	ctx.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}

func redirectAuthError(ctx *gin.Context, redirectURI string, state string, errCode string) {
	target, err := url.Parse(redirectURI)
	if err != nil {
		ctx.String(http.StatusBadRequest, i18n.T(RequestLanguage(ctx), "Invalid redirect URI."))
		return
	}
	rq := target.Query()
	rq.Set("error", errCode)
	if state != "" {
		rq.Set("state", state)
	}
	target.RawQuery = rq.Encode()
	ctx.Redirect(http.StatusFound, target.String())
}

func tokenError(ctx *gin.Context, status int, errCode string, desc string) {
	body := gin.H{"error": errCode}
	if desc != "" {
		body["error_description"] = desc
	}
	ctx.JSON(status, body)
}

func scopeContains(scope string, name string) bool {
	for _, s := range strings.Fields(scope) {
		if s == name {
			return true
		}
	}
	return false
}

// idTokenFor carries the e-mail address only with the email scope and the
// name only with the profile scope, as OpenID Connect has it and as the
// consent page tells the user.
func idTokenFor(user models.User, clientID string, scope string) (string, error) {
	email, name := "", ""
	if scopeContains(scope, "email") {
		email = derefString(user.Email)
	}
	if scopeContains(scope, "profile") {
		name = displayName(user)
	}
	return auth.GenerateIDToken(user.ID, clientID, email, name)
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func displayName(user models.User) string {
	return strings.TrimSpace(user.FirstName + " " + user.LastName)
}

func hiddenField(name string, value string) string {
	return `<input type="hidden" name="` + htmlEscape(name) + `" value="` + htmlEscape(value) + `">`
}

func htmlEscape(s string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return replacer.Replace(s)
}
