package controllers

import (
	"aunefyren/poenskelisten/auth"
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// TokenRequest is the password login body. The e-mail is trimmed but not
// lowercased, for the same reason as resetRequest's.
type TokenRequest struct {
	Email    string `json:"email" sanitize:"trim"`
	Password string `json:"password" sanitize:"none"`
}

// accountAttempts counts wrong passwords and MFA codes per account, from any
// client IP. initRouter sizes it from rate_limit_account.
var accountAttempts = newAccountLimiter(config.AccountRateLimit.Get(models.ConfigStruct{}))

func newAccountLimiter(limit config.RateLimit) *middlewares.AccountLimiter {
	return middlewares.NewAccountLimiter(limit.Max, limit.Window)
}

// SetAccountRateLimit replaces the per-account limit. Call it before serving
// requests.
func SetAccountRateLimit(limit config.RateLimit) {
	accountAttempts = newAccountLimiter(limit)
}

// passwordAttemptKey is what wrong passwords are counted under: the e-mail
// address as typed, ignoring case and surrounding space, whether or not it has
// an account, so a lock tells nothing about which addresses do. It's hashed so
// every key has the same size, however long the address typed.
func passwordAttemptKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "password:" + hex.EncodeToString(sum[:])
}

// codeAttemptKey is what wrong MFA codes are counted under. It's separate from
// the password's, which whoever is guessing the code already knows.
func codeAttemptKey(userID uuid.UUID) string {
	return "code:" + userID.String()
}

// beginAttempt starts an attempt on key, to be deferred Done. When key has had
// too many failed attempts, it refuses the request and returns nil. subject
// names the account in the log.
func beginAttempt(context *gin.Context, key string, subject string) *middlewares.AccountAttempt {
	attempt, retryAfter, firstRefusal := accountAttempts.Begin(key)
	if attempt != nil {
		return attempt
	}
	if firstRefusal {
		logger.Log.Warn("too many failed attempts for " + subject + ", refusing its sign-in for up to " + retryAfter.Round(time.Second).String() + ".")
	}
	middlewares.RefuseLockedAccount(context, retryAfter)
	return nil
}

// dummyPasswordHash is checked against when there's no password to compare
// with, so that a login for an unknown account takes as long as one for a
// real account with a wrong password. It's built once, at the cost real
// passwords are hashed with; PreparePasswordLogin builds it at startup.
var dummyPasswordHash = sync.OnceValue(func() []byte {
	hash, err := bcrypt.GenerateFromPassword([]byte("no account has this password"), models.BcryptCost)
	if err != nil {
		logger.Log.Error("Failed to build the placeholder password hash. Error: " + err.Error())
	}
	return hash
})

// PreparePasswordLogin builds the placeholder hash before the server takes
// requests. Built lazily instead, the first login for an unknown e-mail would
// also pay for hashing it and take about twice as long as any other.
func PreparePasswordLogin() {
	dummyPasswordHash()
}

// passwordMatches reports whether password is the user's. When there's no
// account (found is false) or it has no local password (OIDC), it still does
// the bcrypt work before saying no, so the response time doesn't tell an
// attacker which e-mail addresses have an account.
func passwordMatches(user models.User, found bool, password string) bool {
	if found && user.HasPassword() {
		return user.CheckPassword(password) == nil
	}
	_ = bcrypt.CompareHashAndPassword(dummyPasswordHash(), []byte(password))
	return false
}

func GenerateToken(context *gin.Context) {
	var request TokenRequest

	if !bindJSON(context, &request) {
		return
	}

	// check if email exists and password is correct
	user, err := database.GetAllUserInformationByEmail(request.Email)
	found := err == nil
	if err != nil && !errors.Is(err, database.ErrUserNotFound) {
		logger.Log.Error("Failed to get user by e-mail. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log in."})
		context.Abort()
		return
	}

	// MySQL's default collations also ignore accents, so the lookup can find
	// an account from its address spelt with other accents, each spelling with
	// a lock of its own. Only the account's own address reaches it.
	attemptKey := passwordAttemptKey(request.Email)
	if found && passwordAttemptKey(*user.Email) != attemptKey {
		found = false
	}

	// A locked account is refused before the password is checked, so guesses
	// made meanwhile can't be told right from wrong.
	subject := "an e-mail address without an account"
	if found {
		subject = "user " + user.ID.String()
	}
	attempt := beginAttempt(context, attemptKey, subject)
	if attempt == nil {
		return
	}
	defer attempt.Done()

	// An unknown e-mail gets the same answer as a wrong password: the same
	// status, the same message and, through passwordMatches, the same delay.
	if !passwordMatches(user, found, request.Password) {
		attempt.Failed()
		logger.Log.Info("Failed login attempt: invalid credentials.")
		context.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials."})
		context.Abort()
		return
	}

	// If MFA is enabled, the password alone is not enough: issue a short-lived
	// challenge token and require the second factor via /open/tokens/mfa instead
	// of handing out a session token here.
	if user.IsMFAEnabled() {
		challengeToken, challengeID, err := auth.GenerateMFAChallengeToken(user.ID)
		if err == nil {
			err = database.SetMFAChallenge(user.ID, challengeID)
		}
		if err != nil {
			logger.Log.Error("Failed to generate MFA challenge token. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid credentials."})
			context.Abort()
			return
		}

		context.JSON(http.StatusOK, gin.H{"mfa_required": true, "mfa_token": challengeToken, "message": "Multi-factor authentication required."})
		return
	}

	if err := issueSSOSession(context, user); err != nil {
		logger.Log.Error("Failed to issue session. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log in."})
		context.Abort()
		return
	}

	// The browser is now logged in at the AS; the frontend continues the OAuth
	// authorization flow to obtain tokens. No token is returned here.
	context.JSON(http.StatusOK, gin.H{"message": "Logged in!"})
}
