package database

import (
	"aunefyren/poenskelisten/models"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestGetUserInformationRedactsAndFiltersEnabled(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)

	got, err := GetUserInformation(user.ID)
	if err != nil {
		t.Fatalf("GetUserInformation returned error: %v", err)
	}
	if got.ID != user.ID {
		t.Fatalf("expected user %v, got %v", user.ID, got.ID)
	}

	// GetUserInformation must never leak sensitive fields.
	if got.Password != nil || got.VerificationCode != nil || got.Verified != nil ||
		got.ResetCode != nil || got.ResetExpiration != nil {
		t.Fatalf("expected sensitive fields to be redacted, got %+v", got)
	}

	// A disabled user must not be found by the enabled-only lookup.
	user.Enabled = boolPtr(false)
	if _, err := UpdateUserInDB(user); err != nil {
		t.Fatalf("failed to disable user: %v", err)
	}
	if _, err := GetUserInformation(user.ID); err == nil {
		t.Fatalf("expected error looking up disabled user, got nil")
	}
}

func TestGetAllUserInformationKeepsSensitiveFields(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)

	got, err := GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatalf("GetAllUserInformation returned error: %v", err)
	}
	if got.Password == nil || *got.Password != "hashed-password" {
		t.Fatalf("expected password to be retained, got %v", got.Password)
	}
}

func TestAnyStateLookupsFindDisabledUsers(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)
	user.Enabled = boolPtr(false)
	if _, err := UpdateUserInDB(user); err != nil {
		t.Fatalf("failed to disable user: %v", err)
	}

	// The enabled-only lookup must not find the disabled user...
	if _, err := GetUserInformation(user.ID); err == nil {
		t.Fatalf("expected enabled-only lookup to fail for disabled user")
	}

	// ...but the AnyState variants must, redacted and non-redacted respectively.
	redacted, err := GetUserInformationAnyState(user.ID)
	if err != nil {
		t.Fatalf("GetUserInformationAnyState returned error: %v", err)
	}
	if redacted.ID != user.ID || redacted.Password != nil {
		t.Fatalf("expected redacted disabled user, got %+v", redacted)
	}

	full, err := GetAllUserInformationAnyState(user.ID)
	if err != nil {
		t.Fatalf("GetAllUserInformationAnyState returned error: %v", err)
	}
	if full.Password == nil || *full.Password != "hashed-password" {
		t.Fatalf("expected password retained in AnyState full lookup")
	}
}

func TestGetUserInformationByEmail(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)

	got, err := GetUserInformationByEmail(*user.Email)
	if err != nil {
		t.Fatalf("GetUserInformationByEmail returned error: %v", err)
	}
	if got.ID != user.ID {
		t.Fatalf("expected user %v, got %v", user.ID, got.ID)
	}
	// Redacted variant must not leak the password.
	if got.Password != nil {
		t.Fatalf("expected redacted user from GetUserInformationByEmail")
	}

	// The full-information variant keeps sensitive fields.
	full, err := GetAllUserInformationByEmail(*user.Email)
	if err != nil {
		t.Fatalf("GetAllUserInformationByEmail returned error: %v", err)
	}
	if full.Password == nil {
		t.Fatalf("expected password retained in GetAllUserInformationByEmail")
	}

	if _, err := GetUserInformationByEmail("missing@example.com"); err == nil {
		t.Fatalf("expected error for unknown e-mail, got nil")
	}
}

func TestVerifyUniqueUserEmail(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)

	unique, err := VerifyUniqueUserEmail("fresh@example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !unique {
		t.Fatalf("expected unused e-mail to be unique")
	}

	taken, err := VerifyUniqueUserEmail(*user.Email)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if taken {
		t.Fatalf("expected existing e-mail to be reported as not unique")
	}
}

func TestGetAmountOfEnabledUsersAndListings(t *testing.T) {
	setupTestDB(t)

	createTestUser(t)
	createTestUser(t)
	disabled := createTestUser(t)
	disabled.Enabled = boolPtr(false)
	if _, err := UpdateUserInDB(disabled); err != nil {
		t.Fatalf("failed to disable user: %v", err)
	}

	count, err := GetAmountOfEnabledUsers()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 enabled users, got %d", count)
	}

	enabled, err := GetEnabledUsers()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(enabled) != 2 {
		t.Fatalf("expected 2 enabled users listed, got %d", len(enabled))
	}
	// Listings must be redacted.
	for _, u := range enabled {
		if u.Password != nil {
			t.Fatalf("expected redacted password in listing")
		}
	}

	all, err := GetAllUsers()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 users including disabled, got %d", len(all))
	}
}

func TestGenerateAndLookupResetCode(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)

	code, err := GenerateRandomResetCodeForUser(user.ID, true)
	if err != nil {
		t.Fatalf("GenerateRandomResetCodeForUser returned error: %v", err)
	}
	if code == "" {
		t.Fatalf("expected a non-empty reset code")
	}

	got, err := GetAllUserInformationByResetCode(code)
	if err != nil {
		t.Fatalf("GetAllUserInformationByResetCode returned error: %v", err)
	}
	if got.ID != user.ID {
		t.Fatalf("expected user %v, got %v", user.ID, got.ID)
	}
	if got.ResetExpiration == nil {
		t.Fatalf("expected a reset expiration to be set")
	}
}

func TestGenerateResetCodeForMissingUser(t *testing.T) {
	setupTestDB(t)

	if _, err := GenerateRandomResetCodeForUser(uuid.New(), true); err == nil {
		t.Fatalf("expected error generating reset code for unknown user, got nil")
	}
}

func TestGetAdminUsersListsEnabledAccountsByName(t *testing.T) {
	setupTestDB(t)

	zed := createTestUser(t)
	zed.FirstName = "zed"
	ada := createTestUser(t)
	ada.FirstName = "Ada"
	ada.AuthSource = strPtr(models.AuthSourceOIDC)
	ada.Password = nil
	ada.OIDCSubject = strPtr("ada-sub")
	ada.OIDCIssuer = strPtr("https://idp.example.com")
	gone := createTestUser(t)
	gone.FirstName = "Gone"
	gone.Enabled = boolPtr(false)
	for _, user := range []models.User{zed, ada, gone} {
		if _, err := UpdateUserInDB(user); err != nil {
			t.Fatalf("failed to update user: %v", err)
		}
	}

	users, err := GetAdminUsers()
	if err != nil {
		t.Fatalf("GetAdminUsers returned error: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("len(users) = %d, want 2 (the deleted account left out): %+v", len(users), users)
	}
	// Sorted ignoring case: "Ada" before "zed".
	if users[0].ID != ada.ID || users[1].ID != zed.ID {
		t.Errorf("users = %s, %s; want Ada, then zed", users[0].FirstName, users[1].FirstName)
	}
	if users[0].AuthSource != models.AuthSourceOIDC || !users[0].OIDCLinked {
		t.Errorf("single sign-on account shown as %q, linked %v", users[0].AuthSource, users[0].OIDCLinked)
	}
	if users[1].AuthSource != models.AuthSourceLocal || users[1].OIDCLinked {
		t.Errorf("local account shown as %q, linked %v", users[1].AuthSource, users[1].OIDCLinked)
	}
}

func TestGetAdminUserFindsDeletedAccounts(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)
	user.Enabled = boolPtr(false)
	if _, err := UpdateUserInDB(user); err != nil {
		t.Fatalf("failed to disable user: %v", err)
	}

	got, err := GetAdminUser(user.ID)
	if err != nil {
		t.Fatalf("GetAdminUser returned error: %v", err)
	}
	if got.ID != user.ID || got.Enabled {
		t.Errorf("got %+v, want the deleted account, not enabled", got)
	}

	if _, err := GetAdminUser(uuid.New()); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown account: err = %v, want ErrUserNotFound", err)
	}
}

func TestUserQueriesFailOnClosedDB(t *testing.T) {
	runClosedDBCases(t, map[string]func() error{
		"GetUserInformation": func() error {
			_, err := GetUserInformation(uuid.New())
			return err
		},
		"GetUserInformationAnyState": func() error {
			_, err := GetUserInformationAnyState(uuid.New())
			return err
		},
		"GetAllUserInformation": func() error {
			_, err := GetAllUserInformation(uuid.New())
			return err
		},
		"GetAllUserInformationAnyState": func() error {
			_, err := GetAllUserInformationAnyState(uuid.New())
			return err
		},
		"GetUserInformationByEmail": func() error {
			_, err := GetUserInformationByEmail("x")
			return err
		},
		"GetAllUserInformationByEmail": func() error {
			_, err := GetAllUserInformationByEmail("x")
			return err
		},
		"GenerateRandomResetCodeForUser": func() error {
			_, err := GenerateRandomResetCodeForUser(uuid.New(), true)
			return err
		},
		"GetAllUserInformationByResetCode": func() error {
			_, err := GetAllUserInformationByResetCode("x")
			return err
		},
		"GetAmountOfEnabledUsers": func() error {
			_, err := GetAmountOfEnabledUsers()
			return err
		},
		"GetEnabledUsers": func() error {
			_, err := GetEnabledUsers()
			return err
		},
		"GetAllUsers": func() error {
			_, err := GetAllUsers()
			return err
		},
		"GetAdminUsers": func() error {
			_, err := GetAdminUsers()
			return err
		},
		"GetAdminUser": func() error {
			_, err := GetAdminUser(uuid.New())
			return err
		},
		"UpdateUserInDB": func() error {
			_, err := UpdateUserInDB(models.User{})
			return err
		},
		"CreateUserInDB": func() error {
			_, err := CreateUserInDB(models.User{})
			return err
		},
	})
}

func TestGetAllUserInformationByEmailCaseInsensitive(t *testing.T) {
	setupTestDB(t)

	user := createTestUser(t)
	mixedCase := "Mixed.Case." + *user.Email
	user.Email = &mixedCase
	if _, err := UpdateUserInDB(user); err != nil {
		t.Fatalf("failed to update user: %v", err)
	}

	got, err := GetAllUserInformationByEmailCaseInsensitive(strings.ToUpper(mixedCase))
	if err != nil || got.ID != user.ID {
		t.Fatalf("got user %v err %v, want %v", got.ID, err, user.ID)
	}

	if _, err := GetAllUserInformationByEmailCaseInsensitive("nobody@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("err = %v, want ErrUserNotFound", err)
	}

	// Two accounts differing only in case must not resolve to either one.
	other := createTestUser(t)
	lowerCase := strings.ToLower(mixedCase)
	other.Email = &lowerCase
	if _, err := UpdateUserInDB(other); err != nil {
		t.Fatalf("failed to update second user: %v", err)
	}
	if _, err := GetAllUserInformationByEmailCaseInsensitive(mixedCase); err == nil {
		t.Error("expected an error when two users match ignoring case")
	}
}

func TestUserLookupsForUnknownUserReturnErrUserNotFound(t *testing.T) {
	setupTestDB(t)
	missing := uuid.New()

	lookups := map[string]func() error{
		"GetUserInformationAnyState": func() error {
			_, err := GetUserInformationAnyState(missing)
			return err
		},
		"GetAllUserInformation": func() error {
			_, err := GetAllUserInformation(missing)
			return err
		},
		"GetAllUserInformationAnyState": func() error {
			_, err := GetAllUserInformationAnyState(missing)
			return err
		},
		"GetAllUserInformationByEmail": func() error {
			_, err := GetAllUserInformationByEmail("nobody@example.com")
			return err
		},
		"GetAllUserInformationByResetCode": func() error {
			_, err := GetAllUserInformationByResetCode("NOSUCHCODE")
			return err
		},
	}
	for name, lookup := range lookups {
		if err := lookup(); !errors.Is(err, ErrUserNotFound) {
			t.Errorf("%s error = %v, want ErrUserNotFound", name, err)
		}
	}
}

func TestGetAllUserInformationByEmailCaseInsensitiveQueryFails(t *testing.T) {
	setupTestDB(t)
	injectFault(t, "query", "users", 0)

	if _, err := GetAllUserInformationByEmailCaseInsensitive("a@example.com"); !errors.Is(err, errInjected) {
		t.Fatalf("error = %v, want the injected fault", err)
	}
}

// GenerateRandomResetCodeForUser writes the code and its expiry separately;
// a failure of the expiry write must not be reported as success.
func TestGenerateRandomResetCodeForUserExpiryWriteFailures(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		setupTestDB(t)
		user := createTestUser(t)
		injectFault(t, "update", "users", 1)

		if code, err := GenerateRandomResetCodeForUser(user.ID, true); !errors.Is(err, errInjected) || code != "" {
			t.Fatalf("got (%q, %v), want no code and the injected fault", code, err)
		}
	})

	t.Run("no rows", func(t *testing.T) {
		setupTestDB(t)
		user := createTestUser(t)
		if err := registerCallback("update", true, func(db *gorm.DB) {
			if dest, ok := db.Statement.Dest.(map[string]interface{}); ok {
				if _, isExpiry := dest["reset_expiration"]; isExpiry {
					db.RowsAffected = 0
				}
			}
		}); err != nil {
			t.Fatalf("failed to register callback: %v", err)
		}

		code, err := GenerateRandomResetCodeForUser(user.ID, true)
		if code != "" || err == nil || err.Error() != "Reset code expiration not changed in database." {
			t.Fatalf("got (%q, %v), want the expiration error", code, err)
		}
	})
}

func TestEmailLookupsIgnoreCase(t *testing.T) {
	setupTestDB(t)
	user := createTestUserWithEmail(t, "Ada@Example.com")

	got, err := GetUserInformationByEmail("ada@example.com")
	if err != nil || got.ID != user.ID {
		t.Errorf("GetUserInformationByEmail = (%v, %v), want user %v", got.ID, err, user.ID)
	}
	full, err := GetAllUserInformationByEmail("ADA@EXAMPLE.COM")
	if err != nil || full.ID != user.ID {
		t.Errorf("GetAllUserInformationByEmail = (%v, %v), want user %v", full.ID, err, user.ID)
	}
	if unique, err := VerifyUniqueUserEmail("ada@example.com"); err != nil || unique {
		t.Errorf("VerifyUniqueUserEmail = (%v, %v), want taken", unique, err)
	}
}

// Accounts created before e-mails were lowercased on write can differ only by
// case. Each must stay reachable by its exact address; an address matching
// several of them only case-insensitively is ambiguous.
func TestEmailLookupPrefersExactMatch(t *testing.T) {
	setupTestDB(t)
	upper := createTestUserWithEmail(t, "Ada@example.com")
	lower := createTestUserWithEmail(t, "ada@example.com")

	for email, want := range map[string]uuid.UUID{"Ada@example.com": upper.ID, "ada@example.com": lower.ID} {
		got, err := GetAllUserInformationByEmail(email)
		if err != nil || got.ID != want {
			t.Errorf("GetAllUserInformationByEmail(%q) = (%v, %v), want user %v", email, got.ID, err, want)
		}
	}
	if _, err := GetUserInformationByEmail("ADA@example.com"); !errors.Is(err, ErrUserEmailAmbiguous) {
		t.Errorf("GetUserInformationByEmail(ambiguous) error = %v, want ErrUserEmailAmbiguous", err)
	}
}

func TestSetUserAdmin(t *testing.T) {
	setupTestDB(t)
	user := createTestUser(t)
	other := createTestUser(t)

	for _, admin := range []bool{true, false} {
		if err := SetUserAdmin(user.ID, admin); err != nil {
			t.Fatalf("SetUserAdmin(%v): %v", admin, err)
		}
		reloaded, err := GetAllUserInformation(user.ID)
		if err != nil {
			t.Fatalf("failed to reload user: %v", err)
		}
		if reloaded.Admin != admin {
			t.Errorf("admin = %v, want %v", reloaded.Admin, admin)
		}
	}

	// Only the named user changes.
	if err := SetUserAdmin(user.ID, true); err != nil {
		t.Fatalf("SetUserAdmin: %v", err)
	}
	if reloaded, _ := GetAllUserInformation(other.ID); reloaded.Admin {
		t.Error("another user was made an administrator")
	}
}

func TestSetUserLanguage(t *testing.T) {
	setupTestDB(t)
	user := createTestUser(t)

	for _, language := range []string{"en-GB", "en-GB", ""} {
		if err := SetUserLanguage(user.ID, language); err != nil {
			t.Fatalf("SetUserLanguage(%q) error: %v", language, err)
		}
		stored, err := GetAllUserInformation(user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Language != language {
			t.Errorf("language = %q, want %q", stored.Language, language)
		}
	}

	if err := SetUserLanguage(uuid.New(), "en-GB"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("SetUserLanguage for an unknown user error = %v, want ErrUserNotFound", err)
	}

	if err := Instance.Model(&models.User{}).Where("users.id = ?", user.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := SetUserLanguage(user.ID, "en-GB"); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("SetUserLanguage for a disabled user error = %v, want ErrUserNotFound", err)
	}
}

// A user record read before the user switched language, saved afterwards,
// doesn't switch it back.
func TestUpdateUserInDBKeepsLanguage(t *testing.T) {
	setupTestDB(t)
	user := createTestUser(t)
	stale, err := GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetUserLanguage(user.ID, "en-GB"); err != nil {
		t.Fatal(err)
	}

	stale.FirstName = "Renamed"
	if _, err := UpdateUserInDB(stale); err != nil {
		t.Fatalf("UpdateUserInDB error: %v", err)
	}

	saved, err := GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.FirstName != "Renamed" {
		t.Errorf("FirstName = %q, the rest of the record must still save", saved.FirstName)
	}
	if saved.Language != "en-GB" {
		t.Errorf("language = %q, want the en-GB set after the record was read", saved.Language)
	}
}

// MySQL reports no affected row for an update that changes nothing; that is
// not a missing user.
func TestSetUserLanguageUnchangedRow(t *testing.T) {
	setupTestDB(t)
	user := createTestUser(t)
	forceRowsAffected(t, "update", "users", 0)

	if err := SetUserLanguage(user.ID, "en-GB"); err != nil {
		t.Errorf("SetUserLanguage error = %v, want nil for an existing user", err)
	}
}

func TestSetUserLanguageFailures(t *testing.T) {
	runClosedDBCases(t, map[string]func() error{
		"SetUserLanguage": func() error { return SetUserLanguage(uuid.New(), "en-GB") },
	})

	setupTestDB(t)
	user := createTestUser(t)
	forceRowsAffected(t, "update", "users", 0)
	injectFault(t, "query", "users", 0)
	if err := SetUserLanguage(user.ID, "en-GB"); !errors.Is(err, errInjected) {
		t.Errorf("SetUserLanguage error = %v, want the failed count", err)
	}
}

// Accounts created before the language column existed get NULL there when it
// is added, and must load as "follow the default".
func TestLanguageColumnAddedToExistingUsers(t *testing.T) {
	setupTestDB(t)
	user := createTestUser(t)
	if err := Instance.Migrator().DropColumn(&models.User{}, "language"); err != nil {
		t.Fatal(err)
	}
	if err := Instance.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}

	stored, err := GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatalf("loading a user whose language is NULL failed: %v", err)
	}
	if stored.Language != "" {
		t.Errorf("language = %q, want empty", stored.Language)
	}
}

// Deleting an account frees its e-mail address and single sign-on identity,
// so the same person can register again with it (#216).
func TestDeleteUserFreesItsIdentity(t *testing.T) {
	setupTestDB(t)
	user := createTestUserWithEmail(t, "ada@example.com")
	issuer, subject := testIssuer, "sub-deleted"
	if err := linkUserOIDC(user.ID, issuer, subject); err != nil {
		t.Fatal(err)
	}

	if err := DeleteUser(user.ID); err != nil {
		t.Fatalf("DeleteUser error: %v", err)
	}

	stored, err := GetAllUserInformationAnyState(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Enabled == nil || *stored.Enabled {
		t.Error("the deleted account is still enabled")
	}
	if stored.Email == nil || *stored.Email != deletedUserEmail(user.ID) {
		t.Errorf("email = %v, want %q", stored.Email, deletedUserEmail(user.ID))
	}
	if stored.OIDCIssuer != nil || stored.OIDCSubject != nil {
		t.Errorf("single sign-on identity kept: %v %v", stored.OIDCIssuer, stored.OIDCSubject)
	}

	if unique, err := VerifyUniqueUserEmail("ada@example.com"); err != nil || !unique {
		t.Errorf("VerifyUniqueUserEmail = %v, %v; want the address free", unique, err)
	}
	again := createTestUserWithEmail(t, "ada@example.com")
	if again.ID == user.ID {
		t.Error("registering again returned the deleted account")
	}
}

func TestDeleteUserRefusesAMissingOrDeletedAccount(t *testing.T) {
	setupTestDB(t)
	if err := DeleteUser(uuid.New()); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown ID: error = %v, want ErrUserNotFound", err)
	}

	user := createTestUser(t)
	if err := DeleteUser(user.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUser(user.ID); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("deleted twice: error = %v, want ErrUserNotFound", err)
	}
}

// Accounts deleted before deleting freed identities are freed at startup;
// enabled ones are left alone, and running it again changes nothing.
func TestFreeDeletedUserIdentities(t *testing.T) {
	setupTestDB(t)
	deleted := createTestUserWithEmail(t, "old@example.com")
	if err := linkUserOIDC(deleted.ID, testIssuer, "sub-old"); err != nil {
		t.Fatal(err)
	}
	// Deleting used to only disable the account.
	if err := Instance.Model(&models.User{}).Where("users.id = ?", deleted.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	active := createTestUserWithEmail(t, "active@example.com")

	for run := 1; run <= 2; run++ {
		if err := FreeDeletedUserIdentities(); err != nil {
			t.Fatalf("run %d: FreeDeletedUserIdentities error: %v", run, err)
		}
		stored, err := GetAllUserInformationAnyState(deleted.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Email == nil || *stored.Email != deletedUserEmail(deleted.ID) || stored.OIDCSubject != nil || stored.OIDCIssuer != nil {
			t.Errorf("run %d: deleted account not freed: email %v, subject %v", run, stored.Email, stored.OIDCSubject)
		}
		kept, err := GetAllUserInformation(active.ID)
		if err != nil {
			t.Fatal(err)
		}
		if kept.Email == nil || *kept.Email != "active@example.com" {
			t.Errorf("run %d: enabled account changed: email %v", run, kept.Email)
		}
	}
}
