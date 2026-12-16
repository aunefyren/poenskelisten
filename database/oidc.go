package database

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/models"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// Sentinel errors returned by ResolveOIDCUser so the controller can map them to
// friendly, safe messages.
var (
	// ErrOIDCEmailNotVerified means the IdP did not assert a verified email, so we
	// refuse to link to or create a local account (guards against takeover).
	ErrOIDCEmailNotVerified = errors.New("oidc email is not verified")
	// ErrOIDCUserNotFound means no account matched and auto-provisioning is off.
	ErrOIDCUserNotFound = errors.New("no matching account and auto-create is disabled")
	// ErrOIDCAccountNotConfirmed means an account with a password uses the
	// email but never confirmed it, so it may belong to someone else.
	ErrOIDCAccountNotConfirmed = errors.New("matching account has not confirmed its email")
	// ErrOIDCNoEmail means the IdP returned no email, so we can't link or create.
	ErrOIDCNoEmail = errors.New("oidc token contained no email")
	// ErrOIDCEmailInUse means the IdP's current email belongs to another
	// account, so SyncOIDCProfile kept the old one.
	ErrOIDCEmailInUse = errors.New("oidc email is used by another account")
)

// GetUserByOIDCSubject looks up an enabled user previously linked to the given
// issuer + subject.
func GetUserByOIDCSubject(issuer string, subject string) (models.User, bool, error) {
	var user models.User
	// GORM's naming turns OIDCIssuer and OIDCSubject into these column names.
	record := Instance.
		Where("enabled = ? AND o_id_c_issuer = ? AND o_id_c_subject = ?", true, issuer, subject).
		Find(&user)
	if record.Error != nil {
		return models.User{}, false, record.Error
	}
	if record.RowsAffected == 0 {
		return models.User{}, false, nil
	}
	if record.RowsAffected != 1 {
		return models.User{}, false, errors.New("multiple users share the same OIDC subject")
	}
	return user, true, nil
}

// getEnabledUserByEmail returns an enabled user with the given email (matched
// as findEnabledUserByEmail does), reporting whether one was found without
// treating "not found" as an error. An ambiguous address stays an error, so
// it can't fall through to provisioning a third account.
func getEnabledUserByEmail(email string) (models.User, bool, error) {
	user, err := findEnabledUserByEmail(email)
	if errors.Is(err, ErrUserNotFound) {
		return models.User{}, false, nil
	} else if err != nil {
		return models.User{}, false, err
	}
	return user, true, nil
}

// linkUserOIDC attaches an OIDC identity to an existing account. It deliberately
// leaves AuthSource untouched: a linked local account keeps its password and is
// still treated as a local account (e.g. for MFA enforcement).
func linkUserOIDC(userID uuid.UUID, issuer string, subject string) error {
	// Use a struct (not a raw map) so GORM resolves the actual column names for
	// the OIDC fields; only the non-zero pointer fields are updated.
	record := Instance.
		Model(&models.User{}).
		Where("id = ? AND enabled = ?", userID, true).
		Updates(models.User{OIDCIssuer: &issuer, OIDCSubject: &subject})
	if record.Error != nil {
		return record.Error
	}
	if record.RowsAffected != 1 {
		return errors.New("OIDC link not stored in database")
	}
	return nil
}

// createOIDCUser provisions a new account for an OIDC identity. The account is
// created pre-verified (the IdP vouched for the email) with no local password,
// in language, the one the browser used ("" for the server's default), as a
// locally registered account is.
func createOIDCUser(issuer string, subject string, email string, firstName string, lastName string, language string) (models.User, error) {
	trueVar := true
	authSource := models.AuthSourceOIDC
	// Stored lowercased like a locally registered address.
	email = strings.ToLower(email)

	user := models.User{
		FirstName:   firstName,
		LastName:    lastName,
		Email:       &email,
		Enabled:     &trueVar,
		Verified:    &trueVar,
		OIDCIssuer:  &issuer,
		OIDCSubject: &subject,
		AuthSource:  &authSource,
		Language:    language,
	}
	user.ID = uuid.New()

	// Mirror local registration: the very first account becomes an admin.
	count, err := GetAmountOfEnabledUsers()
	if err != nil {
		return models.User{}, err
	}
	if count == 0 {
		user.Admin = true
	}

	created, err := CreateUserInDB(user)
	if err != nil {
		return models.User{}, err
	}
	return created, nil
}

// ResolveOIDCUser maps a validated set of OIDC claims to a local account,
// applying the linking policy:
//
//  1. Match by issuer+subject (already linked) → log in.
//  2. Else match by email, but only link when the email is verified, and the
//     account has no password or confirmed the address by e-mail.
//  3. Else create a new account, but only when auto-create is enabled and the
//     email is verified. It gets language, the browser's language ("" for
//     the server's default).
func ResolveOIDCUser(issuer string, subject string, email string, firstName string, lastName string, emailVerified bool, autoCreate bool, language string) (models.User, error) {
	// 1. Already linked by subject.
	if user, found, err := GetUserByOIDCSubject(issuer, subject); err != nil {
		return models.User{}, err
	} else if found {
		return user, nil
	}

	// Linking or creating both require an email.
	email = strings.TrimSpace(email)
	if email == "" {
		return models.User{}, ErrOIDCNoEmail
	}

	// 2. Link to an existing local account by verified email.
	existing, found, err := getEnabledUserByEmail(email)
	if err != nil {
		return models.User{}, err
	}
	if found {
		if !emailVerified {
			return models.User{}, ErrOIDCEmailNotVerified
		}
		// The IdP vouches for the address, not for the account: anyone can
		// register an address they don't own and keep its password. Only a code
		// e-mailed to the address shows the account belongs to its owner, and
		// without SMTP every account is created verified unchecked.
		if existing.HasPassword() && !(config.ConfigFile.SMTPEnabled && existing.Verified != nil && *existing.Verified) {
			return models.User{}, ErrOIDCAccountNotConfirmed
		}
		if err := linkUserOIDC(existing.ID, issuer, subject); err != nil {
			return models.User{}, err
		}
		return GetAllUserInformation(existing.ID)
	}

	// 3. Auto-provision a new account.
	if !autoCreate {
		return models.User{}, ErrOIDCUserNotFound
	}
	if !emailVerified {
		return models.User{}, ErrOIDCEmailNotVerified
	}
	return createOIDCUser(issuer, subject, email, firstName, lastName, language)
}

// SyncOIDCProfile brings an account without a password up to date with what
// its identity provider says now, so an email or name changed there follows
// at the next sign-in. Such an account can't edit either here. An account with
// a password manages its own profile and is returned unchanged.
//
// The email moves only when the IdP vouches for it and no other enabled
// account uses it; otherwise the old one stays and, if it was taken,
// ErrOIDCEmailInUse comes back with the (name-updated) user, so the caller
// can log it without failing the sign-in. An empty firstName means the IdP
// sent no usable name, and the stored one stays.
func SyncOIDCProfile(user models.User, email string, emailVerified bool, firstName string, lastName string) (models.User, error) {
	if user.HasPassword() {
		return user, nil
	}

	updates := map[string]any{}
	var emailErr error

	email = strings.TrimSpace(email)
	// A case-only difference isn't a change: an account stored before
	// addresses were lowercased keeps its capitalisation.
	if email != "" && emailVerified && (user.Email == nil || !strings.EqualFold(*user.Email, email)) {
		unique, err := VerifyUniqueUserEmail(email)
		if err != nil {
			return user, err
		}
		if unique {
			updates["email"] = strings.ToLower(email)
		} else {
			emailErr = ErrOIDCEmailInUse
		}
	}

	if firstName != "" && (user.FirstName != firstName || user.LastName != lastName) {
		updates["first_name"] = firstName
		updates["last_name"] = lastName
	}

	if len(updates) == 0 {
		return user, emailErr
	}

	record := Instance.
		Model(&models.User{}).
		Where("id = ? AND enabled = ?", user.ID, true).
		Updates(updates)
	if record.Error != nil {
		return user, record.Error
	}
	if record.RowsAffected != 1 {
		return user, errors.New("OIDC profile update not stored in database")
	}

	updated, err := GetAllUserInformation(user.ID)
	if err != nil {
		return user, err
	}
	return updated, emailErr
}
