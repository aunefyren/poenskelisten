package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"errors"
	"fmt"
	"image"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/thanhpk/randstr"
)

func RegisterUser(context *gin.Context) {

	// Initialize variables
	var user models.User
	var userCreationRequest models.UserCreationRequest

	// Parse creation request
	if !bindJSON(context, &userCreationRequest) {
		return
	}

	// Trim request input

	// Make sure password match
	if userCreationRequest.Password != userCreationRequest.PasswordRepeat {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Passwords must match."})
		context.Abort()
		return
	}

	// Make password is strong enough
	valid, requirements := utilities.ValidatePasswordFormat(userCreationRequest.Password)
	if !valid {
		context.JSON(http.StatusBadRequest, gin.H{"error": requirements})
		context.Abort()
		return
	}

	// Move values from request to object
	user.Email = &userCreationRequest.Email
	user.Password = &userCreationRequest.Password
	user.FirstName = userCreationRequest.FirstName

	user.LastName = userCreationRequest.LastName
	// The language this browser picked, which the verification e-mail is
	// written in; none keeps the user on the server's default.
	user.Language = newAccountLanguage(context)

	var trueVariable = true
	var now = time.Now()
	randomString := randstr.String(8)
	var verificationCode = strings.ToUpper(randomString)
	randomString = randstr.String(8)
	var resetCode = strings.ToUpper(randomString)
	user.Enabled = &trueVariable
	user.ID = uuid.New()
	user.ResetExpiration = &now
	user.VerificationCode = &verificationCode
	user.ResetCode = &resetCode

	// Check if any users exist, if not, make new user admin
	userAmount, err := database.GetAmountOfEnabledUsers()
	if err != nil {
		logger.Log.Error("Failed to verify user amount. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify user amount."})
		context.Abort()
		return
	} else if userAmount == 0 {
		user.Admin = true
		logger.Log.Info("No other users found. New user is set to admin.")
	}

	// If SMTP is disabled, create the user as verified
	if config.ConfigFile.SMTPEnabled {
		var verifiedBool bool = false
		user.Verified = &verifiedBool
	} else {
		var verifiedBool bool = true
		user.Verified = &verifiedBool
	}

	// Verify unsued invite code exists
	unique_invitecode, err := database.VerifyUnusedUserInviteCode(userCreationRequest.InviteCode)
	if err != nil {
		logger.Log.Error("Failed to verify invite code. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify invite code."})
		context.Abort()
		return
	} else if !unique_invitecode {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invitiation code is not valid."})
		context.Abort()
		return
	}

	// Verify e-mail is not in use
	unique_email, err := database.VerifyUniqueUserEmail(*user.Email)
	if err != nil {
		logger.Log.Error("Failed to verify unique e-mail. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify unique e-mail."})
		context.Abort()
		return
	} else if !unique_email {
		context.JSON(http.StatusBadRequest, gin.H{"error": "E-mail is already in use."})
		context.Abort()
		return
	}

	// Hash the selected password. Hashing is deliberately slow, so it only runs
	// once the request is otherwise valid: before the invite check, it was free
	// CPU load for anyone who could reach the registration endpoint.
	if err := user.HashPassword(*user.Password); err != nil {
		logger.Log.Error("Failed to hash password. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password."})
		context.Abort()
		return
	}

	// Create the user and claim the invite together
	user, err = database.CreateUserWithInviteCode(user, userCreationRequest.InviteCode)
	if errors.Is(err, database.ErrInviteCodeUnavailable) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invitiation code is not valid."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to create user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user."})
		context.Abort()
		return
	}

	// If user is not verified and SMTP is enabled, send verification e-mail
	if !*user.Verified && config.ConfigFile.SMTPEnabled {

		logger.Log.Debug("Sending verification e-mail to new user: " + user.FirstName + " " + user.LastName + ".")

		err = utilities.SendSMTPVerificationEmail(user)
		if err != nil {
			logger.Log.Error("Failed to send e-mail. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to send e-mail."})
			context.Abort()
			return
		}
	}

	// Return response
	context.JSON(http.StatusCreated, gin.H{"message": "User created!"})
}

// APICurrentUser returns the authenticated user's basic profile, in the shape the
// frontend's page bootstrap expects (it replaces the old token-validate call).
func APICurrentUser(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid session."})
		context.Abort()
		return
	}

	user, err := database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get current user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"data": gin.H{
		"id":         user.ID,
		"first_name": user.FirstName,
		"last_name":  user.LastName,
		"email":      derefString(user.Email),
		"admin":      user.Admin,
		"verified":   user.Verified,
		"language":   user.Language,
	}})
}

// APIUpdateUserLanguage saves the interface language the user chose. It is
// what the e-mails sent to them use, and what the frontend switches every
// browser they sign in on to. An empty language goes back to the server's
// default. Unlike other account changes it asks for no password: a language
// grants nothing.
func APIUpdateUserLanguage(context *gin.Context) {
	var request models.UserLanguageRequest
	if !bindJSON(context, &request) {
		return
	}

	language := ""
	if request.Language != "" {
		tag, ok := i18n.Match(request.Language)
		if !ok {
			context.JSON(http.StatusBadRequest, gin.H{"error": "There is no translation for this language."})
			context.Abort()
			return
		}
		language = tag
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	err = database.SetUserLanguage(userID, language)
	if errors.Is(err, database.ErrUserNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find user."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to update language. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update language."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Language updated.", "language": language})
}

func GetUser(context *gin.Context) {

	// Create user request
	var user = context.Param("user_id")

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	requestingUserObject, err := database.GetUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user object."})
		context.Abort()
		return
	}

	targetUserID, err := utilities.ParseID(user)
	if err != nil {
		logger.Log.Error("Failed to parse user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse user ID."})
		context.Abort()
		return
	}

	// Self and admins may see disabled accounts, but the response is still
	// redacted: secrets like the password hash and reset codes never leave the
	// server, whoever is asking.
	userObject := models.User{}
	if userID == targetUserID || requestingUserObject.Admin {
		userObject, err = database.GetUserInformationAnyState(targetUserID)
		if err != nil {
			logger.Log.Error("Failed to get user. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user (all)."})
			context.Abort()
			return
		}
	} else {
		userObject, err = database.GetUserInformation(targetUserID)
		if err != nil {
			logger.Log.Error("Failed to get user. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user."})
			context.Abort()
			return
		}
		userObject = database.UserProfile(userObject)
	}

	// Reply
	context.JSON(http.StatusOK, gin.H{"user": userObject, "message": "User retrieved."})
}

func GetUsers(context *gin.Context) {
	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	requestingUserObject, err := database.GetUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user object."})
		context.Abort()
		return
	}

	users := []models.User{}

	includeDisabled, okay := context.GetQuery("includeDisabled")
	if okay && strings.ToLower(includeDisabled) == "true" && requestingUserObject.Admin == true {
		users, err = database.GetAllUsers()
		if err != nil {
			logger.Log.Error("Failed to get all users. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get all users."})
			context.Abort()
			return
		}
	} else {
		users, err = database.GetEnabledUsers()
		if err != nil {
			logger.Log.Error("Failed to get enabled users. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get enabled users."})
			context.Abort()
			return
		}
	}

	notAMemberOfGroupIDString, notAMemberOfGroupIDOkay := context.GetQuery("notAMemberOfGroupID")
	if notAMemberOfGroupIDOkay {
		newUsers := []models.User{}
		notAMemberOfGroupID, err := utilities.ParseID(notAMemberOfGroupIDString)
		if err != nil {
			logger.Log.Error("Failed to parse group ID. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse group ID."})
			context.Abort()
			return
		}

		// The filtered list tells who is in the group, which only its members
		// may know.
		isMember, err := database.VerifyUserMembershipToGroup(userID, notAMemberOfGroupID)
		if err != nil {
			logger.Log.Error("Failed to verify membership to group. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify membership to group."})
			context.Abort()
			return
		} else if !isMember {
			context.JSON(http.StatusForbidden, gin.H{"error": "You are not a member of this group."})
			context.Abort()
			return
		}

		for _, user := range users {
			member, err := database.VerifyUserMembershipToGroup(user.ID, notAMemberOfGroupID)
			if err != nil {
				logger.Log.Error("Failed to verify ownership to group. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership to group."})
				context.Abort()
				return
			}

			if !member {
				newUsers = append(newUsers, user)
			}
		}

		users = newUsers
	}

	notACollaboratorOfWishlistString, notACollaboratorOfWishlistOkay := context.GetQuery("notACollaboratorOfWishlistID")
	if notACollaboratorOfWishlistOkay {
		newUsers := []models.User{}
		notACollaboratorOfWishlistID, err := utilities.ParseID(notACollaboratorOfWishlistString)
		if err != nil {
			logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
			context.Abort()
			return
		}

		// The filter is for the owner choosing collaborators; to anyone else
		// it would tell who edits a list they may not even see.
		owns, err := database.VerifyUserOwnershipToWishlist(userID, notACollaboratorOfWishlistID)
		if err != nil {
			logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ownership of wishlist."})
			context.Abort()
			return
		} else if !owns {
			context.JSON(http.StatusForbidden, gin.H{"error": "Only the owner of a wishlist can choose its collaborators."})
			context.Abort()
			return
		}

		wishlist, err := database.GetWishlist(notACollaboratorOfWishlistID)
		if errors.Is(err, database.ErrWishlistNotFound) {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wishlist."})
			context.Abort()
			return
		} else if err != nil {
			logger.Log.Error("Failed to get wishlist. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wishlist."})
			context.Abort()
			return
		}

		wishlistObject, err := ConvertWishlistToWishlistObject(wishlist, nil)
		if err != nil {
			logger.Log.Error("Failed to convert wishlist to wishlist object. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert wishlist to wishlist object."})
			context.Abort()
			return
		}

		for _, user := range users {
			userFound := false

			for _, collaborator := range wishlistObject.Collaborators {
				if collaborator.User.ID == user.ID {
					userFound = true
					break
				}
			}

			if !userFound {
				newUsers = append(newUsers, user)
			}
		}

		users = newUsers
	}

	if !requestingUserObject.Admin {
		for i := range users {
			if users[i].ID != userID {
				users[i] = database.UserProfile(users[i])
			}
		}
	}

	// Reply
	context.JSON(http.StatusOK, gin.H{"users": users, "message": "Users retrieved."})
}

func VerifyUser(context *gin.Context) {

	// Get code from URL
	var code = context.Param("code")

	// Check if the string is empty
	if code == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "No code found."})
		context.Abort()
		return
	}

	// Identify the user via their login (SSO) session — an unverified user has no
	// OAuth access token yet.
	gateUser, ok := resolveGateUser(context)
	if !ok {
		context.JSON(http.StatusUnauthorized, gin.H{"error": "Please log in first."})
		context.Abort()
		return
	}
	userID := gateUser.ID

	// Check the code and mark the account verified in one step. Single sign-on
	// trusts a verified address enough to link the account to it, so a code
	// mailed to an earlier address must not confirm one the user changed to
	// meanwhile.
	match, err := database.ConfirmUserVerificationCode(userID, code)
	if err != nil {
		logger.Log.Error("Failed to set user verification. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to set user verification."})
		context.Abort()
		return
	}
	if !match {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Verificaton code invalid."})
		context.Abort()
		return
	}

	// Get user object
	user, err := database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user details. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user details."})
		context.Abort()
		return
	}

	// Verifying the account logs the user in at the AS; the frontend continues the
	// OAuth flow to obtain tokens.
	if err := issueSSOSession(context, user); err != nil {
		logger.Log.Error("Failed to issue session. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log in."})
		context.Abort()
		return
	}

	// Reply
	context.JSON(http.StatusOK, gin.H{"message": "User verified."})

}

func SendUserVerificationCode(context *gin.Context) {

	// Identify the user via their login (SSO) session.
	gateUser, ok := resolveGateUser(context)
	if !ok {
		context.JSON(http.StatusUnauthorized, gin.H{"error": "Please log in first."})
		context.Abort()
		return
	}
	userID := gateUser.ID

	// Create a new code
	_, err := database.GenerateRandomVerificationCodeForUser(userID)
	if err != nil {
		logger.Log.Error("Failed to generate verification code. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate verification code."})
		context.Abort()
		return
	}

	// Get user object
	user, err := database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user."})
		context.Abort()
		return
	}

	// Send new e-mail
	err = utilities.SendSMTPVerificationEmail(user)
	if err != nil {
		logger.Log.Error("Failed to send e-mail. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to send e-mail."})
		context.Abort()
		return
	}

	// Reply
	context.JSON(http.StatusOK, gin.H{"message": "New verification code sent."})

}

func UpdateUser(context *gin.Context) {

	// Initialize variables
	var userUpdateRequest models.UserUpdateRequest
	var err error

	// Parse creation request
	if !bindJSON(context, &userUpdateRequest) {
		return
	}

	// Trim request input

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	user, err := database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user."})
		context.Abort()
		return
	}

	// Local accounts must confirm their current password. OIDC-only accounts have
	// no local password; they are already authenticated via their session token.
	if user.HasPassword() {
		// With a stolen session, this is another place to guess the password
		// from, so it shares the login's lock.
		attempt := beginAttempt(context, passwordAttemptKey(*user.Email), "user "+userID.String())
		if attempt == nil {
			return
		}
		defer attempt.Done()
		credentialError := user.CheckPassword(userUpdateRequest.PasswordOriginal)
		if credentialError != nil {
			attempt.Failed()
			logger.Log.Error("Invalid credentials.")
			context.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials."})
			context.Abort()
			return
		}
	}

	// Make sure password match
	if userUpdateRequest.Password != "" && userUpdateRequest.Password != userUpdateRequest.PasswordRepeat {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Passwords must match."})
		context.Abort()
		return
	}

	// Make password is strong enough
	valid, requirements := utilities.ValidatePasswordFormat(userUpdateRequest.Password)
	if !valid && userUpdateRequest.Password != "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": requirements})
		context.Abort()
		return
	}

	// Get user object
	userOriginal, err := database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user details. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user details."})
		context.Abort()
		return
	}

	// Decoded before anything is written, so a refused image changes nothing.
	var profileImage image.Image
	if userUpdateRequest.ProfileImage != "" {
		profileImage, err = decodeImageUpload(context.Request.Context(), userID, userUpdateRequest.ProfileImage)
		if err != nil {
			respondImageUploadError(context, err)
			return
		}
	}

	// Email changes are only allowed for local accounts; an OIDC account's email
	// is owned by the identity provider and used for linking, so it is left as-is.
	// The request's email arrives lowercased, so compare ignoring case: an
	// account registered before emails were lowercased must be able to save its
	// settings without that counting as an email change (which would collide
	// with itself in the uniqueness check). Its stored capitalisation is kept.
	if userOriginal.HasPassword() && !strings.EqualFold(*userOriginal.Email, userUpdateRequest.Email) {

		// Verify e-mail is not in use
		unique_email, err := database.VerifyUniqueUserEmail(userUpdateRequest.Email)
		if err != nil {
			logger.Log.Error("Failed to verify e-mail. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify e-mail."})
			context.Abort()
			return
		} else if !unique_email {
			context.JSON(http.StatusBadRequest, gin.H{"error": "E-mail is already in use."})
			context.Abort()
			return
		}

		// Set account to not verified
		err = database.SetUserVerification(userID, false)
		if err != nil {
			logger.Log.Error("Failed to change verification. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to change verification."})
			context.Abort()
			return
		}

		var verifiedBool bool = false
		userOriginal.Verified = &verifiedBool

		// Replace the code in the same write as the address: until then, the
		// code sent to the old address would confirm the new one.
		verificationCode := database.NewVerificationCode()
		userOriginal.VerificationCode = &verificationCode

		*userOriginal.Email = userUpdateRequest.Email

	}

	// Hash the selected password (local accounts only; OIDC accounts have none).
	passwordChanged := userUpdateRequest.Password != "" && userOriginal.HasPassword()
	if passwordChanged {
		if err := userOriginal.HashPassword(userUpdateRequest.Password); err != nil {
			logger.Log.Error("Failed to hash password. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password."})
			context.Abort()
			return
		}
	}

	// Update profile image
	if profileImage != nil {
		err = storeImage(profileImageDir, userOriginal.ID, profileImage)
		if err != nil {
			logger.Log.Error("Failed to update profile image. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update profile image."})
			context.Abort()
			return
		}
	}

	// Update user in database
	userOriginal, err = database.UpdateUserInDB(userOriginal)
	if err != nil {
		logger.Log.Error("Failed to update user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user."})
		context.Abort()
		return
	}

	// A sign-in begun with the old password can't be finished with the new one.
	if passwordChanged {
		if err := database.ClearMFAChallenge(userOriginal.ID); err != nil {
			logger.Log.Error("Failed to clear the MFA challenge. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user."})
			context.Abort()
			return
		}
	}

	// Get updated user object
	user, err = database.GetAllUserInformation(userID)
	if err != nil {
		logger.Log.Error("Failed to get user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user."})
		context.Abort()
		return
	}

	// A new password signs out every other session, on any device or app, in
	// case the old one was known to someone else. This browser gets a fresh SSO
	// cookie, so when the account page reloads, its refresh fails and the web
	// app gets new tokens from /oauth/authorize without asking for a login.
	if passwordChanged {
		if err := revokeAllForUser(userID); err != nil {
			logger.Log.Error("Failed to revoke sessions after password change. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Password changed, but signing out other sessions failed."})
			context.Abort()
			return
		}
		// Not fatal: the change is saved, and the user just logs in again.
		if err := issueSSOSession(context, user); err != nil {
			logger.Log.Error("Failed to renew session after password change. Error: " + err.Error())
		}
	}

	// If user is not verified and SMTP is enabled, send verification e-mail
	if config.ConfigFile.SMTPEnabled && !*user.Verified {

		verificationCode, err := database.GenerateRandomVerificationCodeForUser(userID)
		if err != nil {
			logger.Log.Error("Failed to generate verification code. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate verification code."})
			context.Abort()
			return
		}

		user.VerificationCode = &verificationCode

		logger.Log.Debug("Sending verification e-mail to new user: " + user.FirstName + " " + user.LastName + ".")

		err = utilities.SendSMTPVerificationEmail(user)
		if err != nil {
			logger.Log.Error("Failed to send e-mail. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to send e-mail."})
			context.Abort()
			return
		}
	}

	// Reply
	context.JSON(http.StatusOK, gin.H{"message": "Account updated.", "verified": user.Verified})

}

// resetRequest is the body of a password reset request. It's declared at
// package level, not inside APIResetPassword, so the sanitize-tag test can
// reach it by reflection. The e-mail is trimmed but not lowercased: lookups
// prefer an exact match, which keeps legacy accounts differing only by case
// reachable.
type resetRequest struct {
	Email string `json:"email" sanitize:"trim"`
}

func APIResetPassword(context *gin.Context) {
	if !config.ConfigFile.SMTPEnabled {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The website administrator has not enabled SMTP."})
		context.Abort()
		return
	}

	if config.ConfigFile.PoenskelistenExternalURL == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The website administrator has not setup an external website URL."})
		context.Abort()
		return
	}

	var resetRequestVar resetRequest

	// Parse reset request
	if !bindJSON(context, &resetRequestVar) {
		return
	}

	// Whether the address has an account shows neither in the answer nor in
	// how long it takes: the account is looked up, and the e-mail sent, after
	// replying.
	passwordResets.Add(1)
	go func() {
		defer passwordResets.Done()
		defer logPanic("sending a password reset")
		sendPasswordReset(resetRequestVar.Email)
	}()

	context.JSON(http.StatusOK, gin.H{"message": "If the user exists, an email with a password reset has been sent."})
}

// logPanic, deferred at the top of a goroutine, logs a panic instead of
// letting it end the process: gin's recovery only covers the request's own
// goroutine.
func logPanic(task string) {
	if recovered := recover(); recovered != nil {
		logger.Log.Error(fmt.Sprintf("Panic while %s: %v", task, recovered))
	}
}

// passwordResets counts the reset e-mails still being sent; tests wait on it.
var passwordResets sync.WaitGroup

// sendPasswordReset gives the account with this address a new reset code and
// e-mails it. Its failures can only be logged: the request was answered.
func sendPasswordReset(email string) {
	user, err := database.GetUserInformationByEmail(email)
	if errors.Is(err, database.ErrUserNotFound) {
		return
	} else if err != nil {
		logger.Log.Error("Failed to find user using email during password reset. Error: " + err.Error())
		return
	}

	// Such an account has no password to reset; the request was answered the
	// same as for any address.
	if !user.IsLocalAuth() {
		return
	}

	_, err = database.GenerateRandomResetCodeForUser(user.ID, true)
	if err != nil {
		logger.Log.Error("Failed to generate reset code for user during password reset. Error: " + err.Error())
		return
	}

	user, err = database.GetAllUserInformation(user.ID)
	if err != nil {
		logger.Log.Error("Failed to retrieve data for user during password reset. Error: " + err.Error())
		return
	}

	err = utilities.SendSMTPResetEmail(user)
	if err != nil {
		logger.Log.Error("Failed to send email to user " + user.ID.String() + " during password reset. Error: " + err.Error())
	}
}

func APIVerifyResetCode(context *gin.Context) {
	// Get code from URL
	var resetCode = context.Param("resetCode")

	// Parse creation request
	if resetCode == "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	// Get user object using reset code
	user, err := database.GetAllUserInformationByResetCode(resetCode)
	if err != nil {
		logger.Log.Error("Failed to retrieve user using reset code. Error: " + err.Error())
		context.JSON(http.StatusOK, gin.H{"message": "Reset code retrieved.", "expired": true})
		context.Abort()
		return
	}

	now := time.Now()

	// Check if code has expired
	if user.ResetExpiration.Before(now) {
		context.JSON(http.StatusOK, gin.H{"message": "Reset code retrieved.", "expired": true})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Reset code retrieved.", "expired": false})
}

func APIChangePassword(context *gin.Context) {
	// Initialize variables
	var user models.User
	var userUpdatePasswordRequest models.UserUpdatePasswordRequest

	// Parse creation request
	if !bindJSON(context, &userUpdatePasswordRequest) {
		return
	}

	// Get user object using reset code
	user, err := database.GetAllUserInformationByResetCode(userUpdatePasswordRequest.ResetCode)
	if err != nil {
		logger.Log.Error("Failed to retrieve user using reset code. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Reset code has expired."})
		context.Abort()
		return
	}

	now := time.Now()

	// Check if code has expired
	if user.ResetExpiration.Before(now) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Reset code has expired."})
		context.Abort()
		return
	}

	// An account that signs in only through the identity provider has no
	// password, and giving it one would let it sign in without the identity
	// provider. Refusing here covers every way a link was issued, older ones too.
	if !user.IsLocalAuth() {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This user signs in through single sign-on and has no password to reset."})
		context.Abort()
		return
	}

	// Make sure password match
	if userUpdatePasswordRequest.Password != userUpdatePasswordRequest.PasswordRepeat {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Passwords must match."})
		context.Abort()
		return
	}

	// Make password is strong enough
	valid, requirements := utilities.ValidatePasswordFormat(userUpdatePasswordRequest.Password)
	if !valid {
		context.JSON(http.StatusBadRequest, gin.H{"error": requirements})
		context.Abort()
		return
	}

	// Hash the selected password
	if err = user.HashPassword(userUpdatePasswordRequest.Password); err != nil {
		logger.Log.Error("Failed to hash password. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process password."})
		context.Abort()
		return
	}

	// Save new password
	user, err = database.UpdateUserInDB(user)
	if err != nil {
		logger.Log.Error("Failed to update user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user."})
		context.Abort()
		return
	}

	// A sign-in begun with the old password can't be finished with the new one.
	if err := database.ClearMFAChallenge(user.ID); err != nil {
		logger.Log.Error("Failed to clear the MFA challenge. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user."})
		context.Abort()
		return
	}

	// Change the reset code
	_, err = database.GenerateRandomResetCodeForUser(user.ID, false)
	if err != nil {
		logger.Log.Error("Failed to generate reset code for user during password reset. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"message": "Error."})
		context.Abort()
		return
	}

	// A reset usually means the old password is lost or known to someone else,
	// so whoever is signed in with it, on any device or app, is signed out.
	if err := revokeAllForUser(user.ID); err != nil {
		logger.Log.Error("Failed to revoke sessions after password reset. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Password reset, but signing out other sessions failed."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Password reset. You can now log in."})
}

// APIAdminGetUsers lists the enabled accounts for the admin dashboard, with
// how each one signs in. Like every /api/admin route it is admin-only
// (middlewares.Auth(true)).
func APIAdminGetUsers(context *gin.Context) {
	users, err := database.GetAdminUsers()
	if err != nil {
		logger.Log.Error("Failed to get users. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get users."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"users": users, "message": "Users retrieved."})
}

// APIAdminGetUser is one account as the admin dashboard shows it, a deleted
// one included.
func APIAdminGetUser(context *gin.Context) {
	userID, err := utilities.ParseID(context.Param("user_id"))
	if err != nil {
		logger.Log.Error("Failed to parse user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse user ID."})
		context.Abort()
		return
	}

	user, err := database.GetAdminUser(userID)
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

	context.JSON(http.StatusOK, gin.H{"user": user, "message": "User retrieved."})
}

func APIDeleteUser(context *gin.Context) {
	var userIDString = context.Param("user_id")

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	// Parse group id
	userToDeleteID, err := utilities.ParseID(userIDString)
	if err != nil {
		logger.Log.Error("Failed to parse user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse user ID."})
		context.Abort()
		return
	}

	if userID == userToDeleteID {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You can't delete yourself."})
		context.Abort()
		return
	}

	user, err := database.GetAllUserInformation(userToDeleteID)
	if err != nil {
		logger.Log.Error("Failed to get user object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user object."})
		context.Abort()
		return
	}

	// Deleting also frees their e-mail address and single sign-on identity,
	// so they can register or be provisioned again.
	if err := database.DeleteUser(user.ID); errors.Is(err, database.ErrUserNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user object."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to update user object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user object."})
		context.Abort()
		return
	}
	*user.Enabled = false

	// The user is already deleted, so a leftover file is logged, not fatal.
	if err := DeleteUserProfileImage(user.ID); err != nil {
		logger.Log.Error("Failed to delete profile image of deleted user. Error: " + err.Error())
	}

	// Their claims already count as free; taking them off frees the units
	// for good and hands any claim they organized to whoever else is on it.
	if err := database.LeaveWishClaimsOfUser(user.ID); err != nil {
		logger.Log.Error("Failed to release the claims of deleted user. Error: " + err.Error())
	}

	user = database.RedactUserObject(user)

	context.JSON(http.StatusOK, gin.H{"user": user, "message": "User deleted."})
}

// APIAdminSetUserAdmin grants or withdraws a user's administrator rights. An
// admin can't change their own, so nobody removes the last admin by mistake.
// Withdrawing them also signs the user out everywhere: access tokens carry the
// admin claim, and would otherwise keep it until they expire. A promotion
// takes effect at the user's next token refresh.
func APIAdminSetUserAdmin(context *gin.Context) {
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

	var request models.UserAdminRequest
	if !bindJSON(context, &request) {
		return
	}
	if request.Admin == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Missing administrator status."})
		context.Abort()
		return
	}

	if targetID == adminID {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You can't change your own administrator status."})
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

	if err := database.SetUserAdmin(user.ID, *request.Admin); err != nil {
		logger.Log.Error("Failed to update administrator status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update administrator status."})
		context.Abort()
		return
	}

	if !*request.Admin {
		logger.Log.Info("Admin " + adminID.String() + " withdrew administrator rights from user " + user.ID.String() + ".")
		if user.Admin {
			if err := revokeAllForUser(user.ID); err != nil {
				logger.Log.Error("Failed to revoke user sessions. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to revoke user sessions."})
				context.Abort()
				return
			}
		}
		context.JSON(http.StatusOK, gin.H{"message": "User is no longer an administrator."})
		return
	}

	logger.Log.Info("Admin " + adminID.String() + " made user " + user.ID.String() + " an administrator.")
	context.JSON(http.StatusOK, gin.H{"message": "User is now an administrator."})
}
