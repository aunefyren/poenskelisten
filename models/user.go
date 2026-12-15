package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	GormModel
	FirstName string  `json:"first_name" gorm:"not null"`
	LastName  string  `json:"last_name" gorm:"not null"`
	Email     *string `json:"email" gorm:"unique; not null"`
	// Password is nullable: OIDC-only users (introduced in a later phase) have no
	// local password. Local accounts always set one during registration.
	Password         *string    `json:"password" gorm:"type: varchar(256);"`
	Admin            bool       `json:"admin" gorm:"not null; default: false"`
	Enabled          *bool      `json:"enabled" gorm:"not null; default: false"`
	Verified         *bool      `json:"verified" gorm:"not null; default: false"`
	VerificationCode *string    `json:"verification_code"`
	ResetCode        *string    `json:"reset_code"`
	ResetExpiration  *time.Time `json:"reset_expiration"`

	// MFA (TOTP) fields.
	// MFASecret holds the TOTP shared secret encrypted at rest (see
	// utilities.EncryptString); it is never returned to clients.
	MFAEnabled    *bool      `json:"mfa_enabled" gorm:"not null; default: false"`
	MFASecret     *string    `json:"-"`
	MFAEnrolledAt *time.Time `json:"mfa_enrolled_at"`
	// MFALastStep is the 30-second step of the last TOTP code accepted, so a
	// code can't be used twice.
	MFALastStep *int64 `json:"-"`
	// MFAChallengeID is the challenge token the user's last password sign-in
	// got, cleared once its second factor is done, so it serves once.
	MFAChallengeID *uuid.UUID `json:"-" gorm:"type:varchar(100)"`

	// OIDC linkage fields (reserved for the OpenID Connect phase; added now so the
	// schema is migrated once). OIDCSubject stores the IdP 'sub' claim.
	OIDCSubject *string `json:"-" gorm:"index"`
	OIDCIssuer  *string `json:"-"`
	AuthSource  *string `json:"auth_source"`

	// Language is the interface language the user chose (a catalog tag, see
	// the i18n package), or empty to follow the server's default. It drives
	// the e-mails sent to them, and the frontend brings the browser's
	// language cookie in line with it.
	Language string `json:"language" gorm:"type:varchar(35)"`

	// SessionsInvalidatedAt is a global logout marker: SSO login-state tokens and
	// access tokens issued before this instant are rejected. Set by "sign out
	// everywhere" and admin session revocation.
	SessionsInvalidatedAt *time.Time `json:"-"`
}

// MFARecoveryCode is a single-use backup code that lets a user complete MFA when
// they can't produce a TOTP code. Codes are stored hashed (bcrypt); UsedAt marks
// a code as consumed.
type MFARecoveryCode struct {
	GormModel
	UserID   uuid.UUID  `json:"user_id" gorm:"not null; index"`
	CodeHash string     `json:"-" gorm:"not null"`
	UsedAt   *time.Time `json:"used_at"`
}

// AuthSourceLocal / AuthSourceOIDC are the recognized values for User.AuthSource.
const (
	AuthSourceLocal = "local"
	AuthSourceOIDC  = "oidc"
)

type UserMinimal struct {
	GormModel
	FirstName string  `json:"first_name"`
	LastName  string  `json:"last_name"`
	Email     *string `json:"email"`
}

type UserCreationRequest struct {
	FirstName      string `json:"first_name" sanitize:"trim,capfirst,text"`
	LastName       string `json:"last_name" sanitize:"trim,capfirst,text"`
	Email          string `json:"email" sanitize:"trim,lower"`
	Password       string `json:"password" sanitize:"none"`
	PasswordRepeat string `json:"password_repeat" sanitize:"none"`
	InviteCode     string `json:"invite_code" sanitize:"trim"`
}

type UserUpdateRequest struct {
	Email            string `json:"email" sanitize:"trim,lower"`
	Password         string `json:"password" sanitize:"none"`
	PasswordRepeat   string `json:"password_repeat" sanitize:"none"`
	ProfileImage     string `json:"profile_image" sanitize:"none"`
	PasswordOriginal string `json:"password_original" sanitize:"none"`
}

// UserAdminRequest grants (true) or withdraws (false) administrator rights.
// A pointer, so a body without the field is refused rather than read as false.
type UserAdminRequest struct {
	Admin *bool `json:"admin"`
}

// UserLanguageRequest sets the interface language a user chose; an empty
// language goes back to the server's default.
type UserLanguageRequest struct {
	Language string `json:"language" sanitize:"trim"`
}

type UserUpdatePasswordRequest struct {
	ResetCode      string `json:"reset_code" sanitize:"trim"`
	Password       string `json:"password" sanitize:"none"`
	PasswordRepeat string `json:"password_repeat" sanitize:"none"`
}

// MFAActivateRequest carries the TOTP code a user enters to confirm enrollment.
type MFAActivateRequest struct {
	Code string `json:"code" sanitize:"trim"`
}

// MFADisableRequest carries the credentials required to turn MFA off: the current
// password plus a valid TOTP or recovery code.
type MFADisableRequest struct {
	Password string `json:"password" sanitize:"none"`
	Code     string `json:"code" sanitize:"trim"`
}

// MFAValidateRequest is the second login step: the challenge token issued after a
// correct password, plus a TOTP or recovery code.
type MFAValidateRequest struct {
	MFAToken string `json:"mfa_token" sanitize:"trim"`
	Code     string `json:"code" sanitize:"trim"`
}

// ServerSettingsRequest is the admin-editable runtime settings payload.
type ServerSettingsRequest struct {
	MFAEnforced             bool `json:"mfa_enforced"`
	MFARecoveryCodesEnabled bool `json:"mfa_recovery_codes_enabled"`
}

// BcryptCost is the work factor passed to bcrypt when hashing a password.
// It's a package variable rather than a literal so tests can override it to
// bcrypt.MinCost: at the production value, hashing is CPU-heavy by design
// (that's the point of bcrypt), and under `go test -race` that cost is
// amplified roughly another order of magnitude, since -race instruments
// bcrypt's tight blowfish key-expansion loop - real tests that hash or check
// a handful of passwords would otherwise add minutes to the suite for no
// correctness benefit.
var BcryptCost = 14

func (user *User) HashPassword(password string) error {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return err
	}
	*user.Password = string(bytes)
	return nil
}

func (user *User) CheckPassword(providedPassword string) error {
	if !user.HasPassword() {
		return errors.New("user has no local password")
	}
	err := bcrypt.CompareHashAndPassword([]byte(*user.Password), []byte(providedPassword))
	if err != nil {
		return err
	}
	return nil
}

// HasPassword reports whether the user has a usable local password. OIDC-only
// users (later phase) do not.
func (user *User) HasPassword() bool {
	return user.Password != nil && *user.Password != ""
}

// IsMFAEnabled reports whether TOTP is active for the user, tolerating a nil
// pointer (treated as disabled).
func (user *User) IsMFAEnabled() bool {
	return user.MFAEnabled != nil && *user.MFAEnabled
}

// IsLocalAuth reports whether the account authenticates with a local password
// rather than an external identity provider. A nil/empty AuthSource is treated
// as local, since every account today is local.
func (user *User) IsLocalAuth() bool {
	return user.AuthSource == nil || *user.AuthSource == "" || *user.AuthSource == AuthSourceLocal
}

// HasOIDCIdentity reports whether an identity provider account is attached to
// the user: one provisioned through single sign-on, or a local account linked
// on its owner's first single sign-on.
func (user *User) HasOIDCIdentity() bool {
	return user.OIDCSubject != nil && *user.OIDCSubject != ""
}

// AdminUser is what the admin dashboard shows of an account. NewAdminUser
// copies it field by field, so nothing else of the account (password hash,
// codes, OIDC subject or issuer) can reach the response.
type AdminUser struct {
	ID         uuid.UUID `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	FirstName  string    `json:"first_name"`
	LastName   string    `json:"last_name"`
	Email      string    `json:"email"`
	Admin      bool      `json:"admin"`
	Enabled    bool      `json:"enabled"`
	MFAEnabled bool      `json:"mfa_enabled"`
	// AuthSource is AuthSourceLocal or AuthSourceOIDC. A local account linked
	// to an identity provider stays local, with OIDCLinked set.
	AuthSource string `json:"auth_source"`
	OIDCLinked bool   `json:"oidc_linked"`
}

// NewAdminUser builds the admin dashboard's view of an account.
func NewAdminUser(user User) AdminUser {
	adminUser := AdminUser{
		ID:         user.ID,
		CreatedAt:  user.CreatedAt,
		FirstName:  user.FirstName,
		LastName:   user.LastName,
		Admin:      user.Admin,
		Enabled:    user.Enabled != nil && *user.Enabled,
		MFAEnabled: user.IsMFAEnabled(),
		AuthSource: AuthSourceLocal,
		OIDCLinked: user.HasOIDCIdentity(),
	}
	// A deleted account's address was freed for someone else to use; what it
	// holds now is a placeholder, not worth showing.
	if user.Email != nil && adminUser.Enabled {
		adminUser.Email = *user.Email
	}
	if !user.IsLocalAuth() {
		adminUser.AuthSource = *user.AuthSource
	}
	return adminUser
}
