package database

import (
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/models"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/thanhpk/randstr"
	"gorm.io/gorm"
)

// ErrUserNotFound means the lookup ran but matched no user, as opposed to the
// query itself failing - callers use it to tell a caller mistake (400) from a
// server fault (500).
var ErrUserNotFound = errors.New("Failed to find correct user in DB.")

// ErrUserEmailAmbiguous means several accounts match an e-mail address when
// case is ignored and none matches it exactly (accounts created before e-mail
// addresses were lowercased on write).
var ErrUserEmailAmbiguous = errors.New("More than one user matches this e-mail address when ignoring case.")

// ErrInviteCodeUnavailable means the invite code was already used or disabled
// by the time registration tried to claim it.
var ErrInviteCodeUnavailable = errors.New("Invite code is not valid.")

// Get redacted user information based on User ID for enabled users
func GetUserInformation(UserID uuid.UUID) (models.User, error) {
	var user models.User

	userRecord := Instance.
		Where("id = ? AND enabled = ?", UserID, true).
		Find(&user)

	if userRecord.Error != nil {
		return models.User{}, userRecord.Error
	} else if userRecord.RowsAffected != 1 {
		return models.User{}, ErrUserNotFound
	}

	// Redact user information
	user = RedactUserObject(user)

	return user, nil
}

// Get redacted user information based on User ID for all users
func GetUserInformationAnyState(UserID uuid.UUID) (models.User, error) {
	var user models.User

	userRecord := Instance.
		Where("id = ?", UserID).
		Find(&user)

	if userRecord.Error != nil {
		return models.User{}, userRecord.Error
	} else if userRecord.RowsAffected != 1 {
		return models.User{}, ErrUserNotFound
	}

	// Redact user information
	user = RedactUserObject(user)

	return user, nil
}

// Get ALL user information for enabled users (non-redacted)
func GetAllUserInformation(UserID uuid.UUID) (models.User, error) {
	var user models.User

	userRecord := Instance.
		Where("id = ? AND enabled = ?", UserID, true).
		Find(&user)

	if userRecord.Error != nil {
		return models.User{}, userRecord.Error
	} else if userRecord.RowsAffected != 1 {
		return models.User{}, ErrUserNotFound
	}

	return user, nil
}

// Get ALL user information for ALL users (non-redacted)
func GetAllUserInformationAnyState(UserID uuid.UUID) (models.User, error) {
	var user models.User

	userRecord := Instance.
		Where("id = ?", UserID).
		Find(&user)

	if userRecord.Error != nil {
		return models.User{}, userRecord.Error
	} else if userRecord.RowsAffected != 1 {
		return models.User{}, ErrUserNotFound
	}

	return user, nil
}

// findEnabledUserByEmail looks an enabled user up by e-mail, ignoring case:
// new addresses are stored lowercased, but accounts created before that keep
// the capitalisation they registered with. If legacy accounts differ only by
// case, an exact match wins so each can still be reached; with no exact match
// among several, it returns ErrUserEmailAmbiguous.
func findEnabledUserByEmail(email string) (models.User, error) {
	var users []models.User

	userRecords := Instance.
		Where("enabled = ? AND LOWER(email) = LOWER(?)", true, email).
		Find(&users)

	if userRecords.Error != nil {
		return models.User{}, userRecords.Error
	}
	for _, user := range users {
		if user.Email != nil && *user.Email == email {
			return user, nil
		}
	}
	switch len(users) {
	case 0:
		return models.User{}, ErrUserNotFound
	case 1:
		return users[0], nil
	default:
		return models.User{}, ErrUserEmailAmbiguous
	}
}

// Get redacted user information using email
func GetUserInformationByEmail(email string) (models.User, error) {
	user, err := findEnabledUserByEmail(email)
	if err != nil {
		return models.User{}, err
	}

	// Redact user information
	user = RedactUserObject(user)

	return user, nil
}

// Get ALL user information using email
func GetAllUserInformationByEmail(email string) (models.User, error) {
	return findEnabledUserByEmail(email)
}

// GetAllUserInformationByEmailCaseInsensitive finds an enabled user by e-mail,
// ignoring case. Used for addresses typed by an operator (the account recovery
// startup flags), where the capitalisation used at registration isn't known.
// More than one match is an error rather than a guess.
func GetAllUserInformationByEmailCaseInsensitive(email string) (models.User, error) {
	var users []models.User

	userRecords := Instance.
		Where("enabled = ? AND LOWER(email) = LOWER(?)", true, email).
		Limit(2).
		Find(&users)

	if userRecords.Error != nil {
		return models.User{}, userRecords.Error
	} else if len(users) == 0 {
		return models.User{}, ErrUserNotFound
	} else if len(users) > 1 {
		return models.User{}, errors.New("More than one user matches this e-mail address when ignoring case.")
	}

	return users[0], nil
}

// SetUserAdmin grants or withdraws administrator rights. Callers check first
// that the user exists: RowsAffected can't tell, as MySQL counts only rows
// whose value changed.
func SetUserAdmin(userID uuid.UUID, admin bool) error {
	return Instance.
		Model(&models.User{}).
		Where("id = ? AND enabled = ?", userID, true).
		Update("admin", admin).
		Error
}

// Generate a random reset code and return it
// If valid bool, the reset time will be in the future
func GenerateRandomResetCodeForUser(userID uuid.UUID, valid bool) (string, error) {
	randomString := randstr.String(16)
	resetCode := strings.ToUpper(randomString)

	expirationDate := time.Now()
	if valid {
		expirationDate = expirationDate.AddDate(0, 0, 1)
	}

	var user models.User
	userRecord := Instance.
		Model(user).Where("id = ? AND enabled = ?", userID, true).
		Update("reset_code", resetCode)

	if userRecord.Error != nil {
		return "", userRecord.Error
	}
	if userRecord.RowsAffected != 1 {
		return "", errors.New("Reset code not changed in database.")
	}

	userRecord = Instance.Model(user).Where("id = ? AND enabled = ?", userID, true).Update("reset_expiration", expirationDate)
	if userRecord.Error != nil {
		return "", userRecord.Error
	}
	if userRecord.RowsAffected != 1 {
		return "", errors.New("Reset code expiration not changed in database.")
	}

	return resetCode, nil
}

// Retrieve ALL user information using the reset code on the user object
func GetAllUserInformationByResetCode(resetCode string) (models.User, error) {
	var user models.User

	userRecord := Instance.
		Where("enabled = ? AND reset_code = ?", true, resetCode).
		Find(&user)

	if userRecord.Error != nil {
		return models.User{}, userRecord.Error
	} else if userRecord.RowsAffected != 1 {
		return models.User{}, ErrUserNotFound
	}

	return user, nil
}

// Retrieves the amount of enabled users in the user table
func GetAmountOfEnabledUsers() (int, error) {
	var users []models.User

	userRecords := Instance.
		Where("enabled = ?", true).
		Find(&users)

	if userRecords.Error != nil {
		return 0, userRecords.Error
	}

	return int(userRecords.RowsAffected), nil
}

// UserProfile keeps what other users may see of a user: their ID and name.
// The e-mail address and the account's flags are for the user and admins
// only; a group or a collaboration can be set up without the user's say, so
// sharing one is no reason to see them.
func UserProfile(user models.User) models.User {
	return models.User{GormModel: models.GormModel{ID: user.ID}, FirstName: user.FirstName, LastName: user.LastName}
}

// GetUserProfile is the UserProfile of an enabled user.
func GetUserProfile(userID uuid.UUID) (models.User, error) {
	user, err := GetUserInformation(userID)
	if err != nil {
		return models.User{}, err
	}
	return UserProfile(user), nil
}

func RedactUserObject(user models.User) (userObject models.User) {
	userObject = user

	// Redact user information
	userObject.Password = nil
	userObject.VerificationCode = nil
	userObject.Verified = nil
	userObject.ResetCode = nil
	userObject.ResetExpiration = nil
	// The TOTP secret and OIDC linkage must never leave the server.
	userObject.MFASecret = nil
	userObject.OIDCSubject = nil
	userObject.OIDCIssuer = nil
	return
}

func GetEnabledUsers() (usersRedacted []models.User, err error) {
	users := []models.User{}
	usersRedacted = []models.User{}
	err = nil

	userRecord := Instance.
		Where("enabled = ?", true).
		Find(&users)

	if userRecord.Error != nil {
		return usersRedacted, userRecord.Error
	}

	// Redact user information
	for _, user := range users {
		redactedUser := RedactUserObject(user)
		usersRedacted = append(usersRedacted, redactedUser)
	}

	return
}

// Gets enabled and disabled users
func GetAllUsers() (usersRedacted []models.User, err error) {
	users := []models.User{}
	usersRedacted = []models.User{}
	err = nil

	userRecord := Instance.Find(&users)

	if userRecord.Error != nil {
		return usersRedacted, userRecord.Error
	}

	// Redact user information
	for _, user := range users {
		redactedUser := RedactUserObject(user)
		usersRedacted = append(usersRedacted, redactedUser)
	}

	return
}

// GetAdminUsers lists the enabled accounts, sorted by name, as the admin
// dashboard shows them.
func GetAdminUsers() ([]models.AdminUser, error) {
	users := []models.User{}

	record := Instance.
		Where("users.enabled = ?", true).
		Order("LOWER(users.first_name), LOWER(users.last_name)").
		Find(&users)
	if record.Error != nil {
		return nil, record.Error
	}

	adminUsers := make([]models.AdminUser, 0, len(users))
	for _, user := range users {
		adminUsers = append(adminUsers, models.NewAdminUser(user))
	}
	return adminUsers, nil
}

// GetAdminUser is the admin dashboard's view of one account, a deleted one
// included: an invite still names the account that used it.
func GetAdminUser(userID uuid.UUID) (models.AdminUser, error) {
	user, err := GetAllUserInformationAnyState(userID)
	if err != nil {
		return models.AdminUser{}, err
	}
	return models.NewAdminUser(user), nil
}

// deletedEmailDomain is where a deleted account's e-mail address moves: a
// .invalid domain (RFC 2606) can't receive mail or belong to a real account.
const deletedEmailDomain = "@deleted.invalid"

// deletedUserEmail is the address a deleted account keeps, unique per account
// because the e-mail column is unique and not null.
func deletedUserEmail(userID uuid.UUID) string {
	return "deleted-" + userID.String() + deletedEmailDomain
}

// deletedUserIdentityUpdate frees what identifies a person: their e-mail
// address and their single sign-on identity. The row itself stays, since
// invites, wishes and claims still point at it.
func deletedUserIdentityUpdate(userID uuid.UUID) map[string]any {
	return map[string]any{
		"enabled":        false,
		"email":          deletedUserEmail(userID),
		"o_id_c_issuer":  nil,
		"o_id_c_subject": nil,
	}
}

// DeleteUser disables an enabled account and frees its e-mail address and
// single sign-on identity, so the person can register again, or be
// provisioned afresh by their identity provider. Disabling alone kept the
// address, which is unique, so the next account with it couldn't be created.
// ErrUserNotFound means no enabled user has that ID.
func DeleteUser(userID uuid.UUID) error {
	record := Instance.Model(&models.User{}).
		Where("users.id = ? AND users.enabled = ?", userID, true).
		Updates(deletedUserIdentityUpdate(userID))
	if record.Error != nil {
		return record.Error
	}
	if record.RowsAffected == 0 {
		return ErrUserNotFound
	}
	return nil
}

// FreeDeletedUserIdentities does for accounts deleted before DeleteUser freed
// identities what DeleteUser does now. Accounts are only ever disabled by
// being deleted, and one already freed is skipped, so it is safe to run at
// every start.
func FreeDeletedUserIdentities() error {
	var users []models.User
	record := Instance.
		Where("users.enabled = ? AND users.email NOT LIKE ?", false, "deleted-%"+deletedEmailDomain).
		Find(&users)
	if record.Error != nil {
		return record.Error
	}
	for _, user := range users {
		err := Instance.Model(&models.User{}).
			Where("users.id = ? AND users.enabled = ?", user.ID, false).
			Updates(deletedUserIdentityUpdate(user.ID)).Error
		if err != nil {
			return err
		}
	}
	return nil
}

// UpdateUserInDB saves the whole user record, except the one-time MFA state
// (the last TOTP step used and the pending sign-in challenge): the record was
// read earlier, and writing those back could undo a code or challenge used
// in between, making it usable again. They change only through their own
// conditional updates in mfa.go. The language is left out for the same
// reason: it changes only through SetUserLanguage, and a record read before
// the user switched language would otherwise switch it back.
func UpdateUserInDB(userOriginal models.User) (user models.User, err error) {
	err = nil
	user = userOriginal

	record := Instance.Omit("mfa_last_step", "mfa_challenge_id", "language").Save(&user)

	if record.Error != nil {
		return user, record.Error
	}

	return
}

// SetUserLanguage saves the interface language an enabled user chose; ""
// goes back to the server's default. ErrUserNotFound means no enabled user
// has that ID.
func SetUserLanguage(userID uuid.UUID, language string) error {
	record := Instance.Model(&models.User{}).
		Where("users.id = ? AND users.enabled = ?", userID, true).
		Update("language", language)
	if record.Error != nil {
		return record.Error
	}
	if record.RowsAffected == 0 {
		// MySQL counts only the rows it changed, so an update that leaves
		// the row as it was (same language, within the same second) affects
		// none; tell that apart from a missing user.
		var count int64
		if err := Instance.Model(&models.User{}).Where("users.id = ? AND users.enabled = ?", userID, true).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrUserNotFound
		}
	}
	return nil
}

func CreateUserInDB(userRequest models.User) (user models.User, err error) {
	user = userRequest

	record := Instance.Create(&user)
	if record.Error != nil {
		logger.Log.Error("Failed to create user in DB. Error: " + record.Error.Error())
		return user, errors.New("Failed to create user in DB.")
	}

	return
}

// CreateUserWithInviteCode creates the user and claims the invite in one
// transaction. Doing them separately let a failure between the two leave a
// user behind with the invite still reusable, and let two registrations racing
// on one code both succeed; the conditional claim below closes both.
func CreateUserWithInviteCode(userRequest models.User, inviteCode string) (models.User, error) {
	user := userRequest

	err := Instance.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}

		claim := tx.Model(&models.Invite{}).
			Where("code = ? AND used = ? AND enabled = ?", inviteCode, false, true).
			Updates(map[string]interface{}{"used": true, "recipient_id": user.ID})
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return ErrInviteCodeUnavailable
		}
		return nil
	})

	return user, err
}
