package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Account recovery for operators with access to the server: these back the
// -resetpassword and -resetmfa startup flags. Being able to start the binary
// already means full control of the instance, so they add no new trust
// boundary. Neither depends on SMTP.

// IssuePasswordResetLink creates a reset code for the user with the given
// e-mail and returns the link to choose a new password. It goes through the
// same reset flow as the e-mailed link, so password rules and hashing apply
// as usual, and the code expires after a day or once used.
func IssuePasswordResetLink(email string) (models.User, string, error) {
	user, err := database.GetAllUserInformationByEmailCaseInsensitive(email)
	if err != nil {
		logger.Log.Error("Failed to find user for password reset. Error: " + err.Error())
		return models.User{}, "", errors.New("Failed to find user.")
	}

	resetCode, err := database.GenerateRandomResetCodeForUser(user.ID, true)
	if err != nil {
		logger.Log.Error("Failed to generate reset code. Error: " + err.Error())
		return models.User{}, "", errors.New("Failed to generate reset code.")
	}

	return user, utilities.PasswordResetLink(resetCode), nil
}

// ResetUserMFA removes MFA and recovery codes for the user with the given
// e-mail, the same as the admin "remove MFA" action.
func ResetUserMFA(email string) (models.User, error) {
	user, err := database.GetAllUserInformationByEmailCaseInsensitive(email)
	if err != nil {
		logger.Log.Error("Failed to find user for MFA reset. Error: " + err.Error())
		return models.User{}, errors.New("Failed to find user.")
	}

	err = database.DisableUserMFA(user.ID)
	if err != nil {
		logger.Log.Error("Failed to disable MFA. Error: " + err.Error())
		return models.User{}, errors.New("Failed to disable MFA.")
	}

	return user, nil
}

// APIAdminIssuePasswordReset gives an administrator the password reset link of
// a user who can't get one by e-mail (SMTP off, mailbox lost), to pass on to
// them. It's the -resetpassword link: valid for a day, single use, and the
// current password keeps working until it's used. With SMTP on, the user is
// also sent the link, like a reset they asked for.
func APIAdminIssuePasswordReset(context *gin.Context) {
	// The reset page belongs to password login, and the link is only useful
	// with the address users open Pønskelisten on.
	if !config.LocalLoginEnabled() {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Password login is disabled."})
		context.Abort()
		return
	}
	if config.ConfigFile.PoenskelistenExternalURL == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The website administrator has not setup an external website URL."})
		context.Abort()
		return
	}

	adminID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	targetID, err := utilities.ParseID(context.Param("user_id"))
	if err != nil {
		logger.Log.Error("Failed to parse user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse user ID."})
		context.Abort()
		return
	}

	user, err := database.GetAllUserInformation(targetID)
	if errors.Is(err, database.ErrUserNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find user."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to get user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user."})
		context.Abort()
		return
	}

	// The link sets a password. An account that signs in only through the
	// identity provider has none, and giving it one would let it sign in
	// without the identity provider. A local account linked to it keeps its
	// password, so it can still get a link.
	if !user.IsLocalAuth() {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This user signs in through single sign-on and has no password to reset."})
		context.Abort()
		return
	}

	resetCode, err := database.GenerateRandomResetCodeForUser(user.ID, true)
	if err != nil {
		logger.Log.Error("Failed to generate reset code. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate reset code."})
		context.Abort()
		return
	}
	logger.Log.Info("Admin " + adminID.String() + " issued a password reset link for user " + user.ID.String() + ".")

	emailed := false
	if config.ConfigFile.SMTPEnabled {
		user.ResetCode = &resetCode
		if err := utilities.SendSMTPResetEmail(user); err != nil {
			logger.Log.Error("Failed to send password reset e-mail to user " + user.ID.String() + ". Error: " + err.Error())
		} else {
			emailed = true
		}
	}

	context.JSON(http.StatusOK, gin.H{"message": "Password reset link created.", "link": utilities.PasswordResetLink(resetCode), "emailed": emailed})
}
