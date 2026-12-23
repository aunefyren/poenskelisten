package controllers

import (
	"aunefyren/poenskelisten/auth"
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	// The OAuth refresh cookie (first-party web client). Scoped to /oauth so it is
	// only sent to the token/revoke endpoints.
	refreshCookieName = "poenskelisten_refresh"
	refreshCookiePath = "/oauth"

	// The SSO login-state cookie, read only by /oauth/authorize.
	ssoCookieName   = "poenskelisten_sso"
	ssoCookieMaxAge = 12 * 3600
	ssoCookiePath   = "/"

	// Which navbar the server draws; see MenuState.
	menuCookieName = "poenskelisten_menu"
	menuCookiePath = "/"
)

// The menus a signed-in browser can be drawn with, as the menu cookie holds
// them.
const (
	MenuUser  = "user"
	MenuAdmin = "admin"
)

func setRefreshCookie(ctx *gin.Context, token string) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(refreshCookieName, token, int(config.RefreshTokenLifetime().Seconds()), refreshCookiePath, "", cookieSecure(ctx), true)
}

// clearRefreshCookie ends the web client's session in this browser, and with
// it the signed-in menu.
func clearRefreshCookie(ctx *gin.Context) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(refreshCookieName, "", -1, refreshCookiePath, "", cookieSecure(ctx), true)
	ctx.SetCookie(menuCookieName, "", -1, menuCookiePath, "", cookieSecure(ctx), true)
}

// setMenuCookie remembers which menu to draw for this browser, for as long as
// a refresh cookie set now would last. It is set on every refresh, so it
// follows a change of administrator rights.
func setMenuCookie(ctx *gin.Context, admin bool) {
	menu := MenuUser
	if admin {
		menu = MenuAdmin
	}
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(menuCookieName, menu, int(config.RefreshTokenLifetime().Seconds()), menuCookiePath, "", cookieSecure(ctx), true)
}

// MenuState is the menu to draw a page with: MenuUser, MenuAdmin, or "" for a
// signed-out visitor. The page itself can't tell who is asking, as it only
// gets its access token later, so without this every page would first show
// the signed-out menu.
//
// It is a hint about looks and nothing else: the cookie isn't signed, and
// anyone can write "admin" in it to see the link. Never use it to decide what
// someone may do or read; the API checks the access token for that.
func MenuState(ctx *gin.Context) string {
	menu, _ := ctx.Cookie(menuCookieName)
	if menu != MenuUser && menu != MenuAdmin {
		return ""
	}
	return menu
}

func setSSOCookie(ctx *gin.Context, token string) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(ssoCookieName, token, ssoCookieMaxAge, ssoCookiePath, "", cookieSecure(ctx), true)
}

func clearSSOCookie(ctx *gin.Context) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(ssoCookieName, "", -1, ssoCookiePath, "", cookieSecure(ctx), true)
}

// issueSSOSession records "this browser is logged in as this user" by setting the
// HS256 SSO cookie. This is the single place every browser login funnels through
// (password, MFA, OIDC, email verification). It does NOT issue OAuth tokens —
// those come from the /oauth/authorize + /oauth/token flow.
func issueSSOSession(ctx *gin.Context, user models.User) error {
	token, err := auth.GenerateSSOToken(user.ID)
	if err != nil {
		return err
	}
	setSSOCookie(ctx, token)
	syncLanguageCookie(ctx, user)
	return nil
}

// APILogoutAll signs the authenticated user out everywhere: it stamps the global
// invalidation marker (killing all SSO + access tokens issued before now) and
// revokes every refresh session.
func APILogoutAll(ctx *gin.Context) {
	userID, err := middlewares.GetAuthUsername(ctx.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		return
	}

	if err := revokeAllForUser(userID); err != nil {
		logger.Log.Error("Failed to sign out of all sessions. Error: " + err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to sign out of all sessions."})
		return
	}

	clearRefreshCookie(ctx)
	clearSSOCookie(ctx)
	ctx.JSON(http.StatusOK, gin.H{"message": "Signed out of all sessions."})
}

// APIAdminRevokeUserSessions lets an admin force-log-out a user everywhere.
func APIAdminRevokeUserSessions(ctx *gin.Context) {
	targetID, err := utilities.ParseID(ctx.Param("user_id"))
	if err != nil {
		logger.Log.Error("Failed to parse user ID. Error: " + err.Error())
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse user ID."})
		return
	}

	if err := revokeAllForUser(targetID); err != nil {
		logger.Log.Error("Failed to revoke user sessions. Error: " + err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to revoke user sessions."})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"message": "Sessions revoked for user."})
}

// revokeAllForUser stamps the global invalidation marker and revokes all refresh
// sessions for a user.
func revokeAllForUser(userID uuid.UUID) error {
	if err := database.SetUserSessionsInvalidatedAt(userID, time.Now()); err != nil {
		return err
	}
	return database.RevokeAllUserSessions(userID)
}
