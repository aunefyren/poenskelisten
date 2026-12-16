package database

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/models"
	"errors"
	"testing"

	"github.com/google/uuid"
)

const testIssuer = "https://auth.example.com"

func TestResolveOIDCUserByExistingLink(t *testing.T) {
	setupTestDB(t)

	// Auto-create a user, then resolve the same subject again: it must return the
	// same account without creating a duplicate.
	created, err := ResolveOIDCUser(testIssuer, "sub-1", "sso@example.com", "Ada", "Lovelace", true, true, "")
	if err != nil {
		t.Fatalf("initial ResolveOIDCUser error: %v", err)
	}

	again, err := ResolveOIDCUser(testIssuer, "sub-1", "sso@example.com", "Ada", "Lovelace", true, true, "")
	if err != nil {
		t.Fatalf("second ResolveOIDCUser error: %v", err)
	}
	if again.ID != created.ID {
		t.Errorf("resolved a different user on repeat: %v vs %v", again.ID, created.ID)
	}

	users, err := GetAllUsers()
	if err != nil {
		t.Fatalf("GetAllUsers error: %v", err)
	}
	if len(users) != 1 {
		t.Errorf("expected exactly 1 user, got %d", len(users))
	}
}

func TestResolveOIDCUserLinksVerifiedEmail(t *testing.T) {
	setupTestDB(t)
	withSMTP(t, true)

	local := createTestUser(t) // enabled, verified, has password

	resolved, err := ResolveOIDCUser(testIssuer, "sub-2", *local.Email, "Test", "User", true, false, "")
	if err != nil {
		t.Fatalf("ResolveOIDCUser error: %v", err)
	}
	if resolved.ID != local.ID {
		t.Errorf("linked to a different account: %v vs %v", resolved.ID, local.ID)
	}

	// The subject is now linked; the existing password must remain (still local).
	stored, err := GetAllUserInformation(local.ID)
	if err != nil {
		t.Fatalf("GetAllUserInformation error: %v", err)
	}
	if stored.OIDCSubject == nil || *stored.OIDCSubject != "sub-2" {
		t.Errorf("OIDCSubject = %v, want 'sub-2'", stored.OIDCSubject)
	}
	if !stored.HasPassword() {
		t.Error("linking cleared the local password, want it kept")
	}
	if !stored.IsLocalAuth() {
		t.Error("linked account should still be treated as local auth")
	}
}

func TestResolveOIDCUserRefusesUnverifiedEmailLink(t *testing.T) {
	setupTestDB(t)

	local := createTestUser(t)

	_, err := ResolveOIDCUser(testIssuer, "sub-3", *local.Email, "Test", "User", false, false, "")
	if !errors.Is(err, ErrOIDCEmailNotVerified) {
		t.Errorf("error = %v, want ErrOIDCEmailNotVerified", err)
	}
}

func TestResolveOIDCUserAutoCreateOff(t *testing.T) {
	setupTestDB(t)

	// Seed a user so this isn't the first-account case, then attempt an unknown
	// OIDC login with auto-create disabled.
	_ = createTestUser(t)

	_, err := ResolveOIDCUser(testIssuer, "sub-4", "new@example.com", "New", "Person", true, false, "")
	if !errors.Is(err, ErrOIDCUserNotFound) {
		t.Errorf("error = %v, want ErrOIDCUserNotFound", err)
	}
}

func TestResolveOIDCUserAutoCreateOn(t *testing.T) {
	setupTestDB(t)

	_ = createTestUser(t) // ensure the new account is not the first (not admin)

	created, err := ResolveOIDCUser(testIssuer, "sub-5", "new@example.com", "New", "Person", true, true, "en-GB")
	if err != nil {
		t.Fatalf("ResolveOIDCUser error: %v", err)
	}

	stored, err := GetAllUserInformation(created.ID)
	if err != nil {
		t.Fatalf("GetAllUserInformation error: %v", err)
	}
	if stored.AuthSource == nil || *stored.AuthSource != models.AuthSourceOIDC {
		t.Errorf("AuthSource = %v, want oidc", stored.AuthSource)
	}
	if stored.IsLocalAuth() {
		t.Error("auto-created OIDC user reported as local auth")
	}
	if stored.HasPassword() {
		t.Error("auto-created OIDC user should have no local password")
	}
	if stored.Verified == nil || !*stored.Verified {
		t.Error("auto-created OIDC user should be pre-verified")
	}
	if stored.Admin {
		t.Error("second account should not be admin")
	}
	if stored.Language != "en-GB" {
		t.Errorf("Language = %q, want the browser's en-GB", stored.Language)
	}
}

func TestResolveOIDCUserAutoCreateRequiresVerifiedEmail(t *testing.T) {
	setupTestDB(t)

	_, err := ResolveOIDCUser(testIssuer, "sub-6", "unverified@example.com", "N", "P", false, true, "")
	if !errors.Is(err, ErrOIDCEmailNotVerified) {
		t.Errorf("error = %v, want ErrOIDCEmailNotVerified", err)
	}
}

func TestResolveOIDCUserRequiresEmail(t *testing.T) {
	setupTestDB(t)

	_, err := ResolveOIDCUser(testIssuer, "sub-7", "   ", "N", "P", true, true, "")
	if !errors.Is(err, ErrOIDCNoEmail) {
		t.Errorf("error = %v, want ErrOIDCNoEmail", err)
	}
}

func TestResolveOIDCUserFirstAccountBecomesAdmin(t *testing.T) {
	setupTestDB(t)

	created, err := ResolveOIDCUser(testIssuer, "sub-8", "first@example.com", "First", "Admin", true, true, "")
	if err != nil {
		t.Fatalf("ResolveOIDCUser error: %v", err)
	}
	if !created.Admin {
		t.Error("first auto-created account should be admin")
	}
}

func TestOidcQueriesFailOnClosedDB(t *testing.T) {
	runClosedDBCases(t, map[string]func() error{
		"GetUserByOIDCSubject": func() error {
			_, _, err := GetUserByOIDCSubject("x", "x")
			return err
		},
		"getEnabledUserByEmail": func() error {
			_, _, err := getEnabledUserByEmail("x")
			return err
		},
		"linkUserOIDC": func() error {
			return linkUserOIDC(uuid.New(), "x", "x")
		},
		"createOIDCUser": func() error {
			_, err := createOIDCUser("x", "x", "x", "x", "x", "")
			return err
		},
		"ResolveOIDCUser": func() error {
			_, err := ResolveOIDCUser("x", "x", "x", "x", "x", true, true, "")
			return err
		},
	})
}

func TestOIDCLookupsRejectDuplicates(t *testing.T) {
	setupTestDB(t)
	forceRowsAffected(t, "query", "users", 2)

	if _, found, err := GetUserByOIDCSubject("iss", "sub"); found || err == nil {
		t.Errorf("GetUserByOIDCSubject = (found=%v, err=%v), want a duplicate error", found, err)
	}
}

// Two legacy accounts that differ only by case, with no exact match for the
// address the identity provider sent: linking must fail rather than report
// "not found", which would provision a third account.
func TestGetEnabledUserByEmailRejectsAmbiguousCase(t *testing.T) {
	setupTestDB(t)
	createTestUserWithEmail(t, "Ada@example.com")
	createTestUserWithEmail(t, "ADA@example.com")

	if _, found, err := getEnabledUserByEmail("ada@example.com"); found || !errors.Is(err, ErrUserEmailAmbiguous) {
		t.Errorf("getEnabledUserByEmail = (found=%v, err=%v), want ErrUserEmailAmbiguous", found, err)
	}
}

func TestCreateOIDCUserLowercasesEmail(t *testing.T) {
	setupTestDB(t)
	user, err := createOIDCUser("iss", "sub", "Grace@Example.com", "Grace", "Hopper", "")
	if err != nil {
		t.Fatalf("createOIDCUser: %v", err)
	}
	if *user.Email != "grace@example.com" {
		t.Errorf("stored email = %q, want %q", *user.Email, "grace@example.com")
	}
}

func TestLinkUserOIDCUnknownUserFails(t *testing.T) {
	setupTestDB(t)
	if err := linkUserOIDC(uuid.New(), "iss", "sub"); err == nil || err.Error() != "OIDC link not stored in database" {
		t.Fatalf("error = %v, want \"OIDC link not stored in database\"", err)
	}
}

func TestResolveOIDCUserPropagatesDBFailures(t *testing.T) {
	t.Run("email lookup fails", func(t *testing.T) {
		setupTestDB(t)
		// The first users query is the subject lookup; fail the email lookup.
		injectFault(t, "query", "users", 1)
		if _, err := ResolveOIDCUser("iss", "sub", "a@example.com", "A", "B", true, true, ""); !errors.Is(err, errInjected) {
			t.Fatalf("error = %v, want the injected fault", err)
		}
	})

	t.Run("linking fails", func(t *testing.T) {
		setupTestDB(t)
		withSMTP(t, true)
		user := createTestUser(t)
		injectFault(t, "update", "users", 0)
		if _, err := ResolveOIDCUser("iss", "sub", *user.Email, "A", "B", true, false, ""); !errors.Is(err, errInjected) {
			t.Fatalf("error = %v, want the injected fault", err)
		}
	})

	t.Run("account creation fails", func(t *testing.T) {
		setupTestDB(t)
		injectFault(t, "create", "users", 0)
		// CreateUserInDB replaces the driver error with its own message.
		user, err := ResolveOIDCUser("iss", "sub", "new@example.com", "A", "B", true, true, "")
		if err == nil || user.ID != uuid.Nil {
			t.Fatalf("got (%v, %v), want an error and no user", user.ID, err)
		}
	})
}

// A deleted single sign-on account can come back (#216): with auto-create on
// its next sign-in makes a fresh account, and with it off the person is
// treated like anyone without an account, instead of failing on the e-mail
// address the deleted account still held.
func TestResolveOIDCUserAfterTheAccountWasDeleted(t *testing.T) {
	setupTestDB(t)
	_ = createTestUser(t) // not the first account

	first, err := ResolveOIDCUser(testIssuer, "sub-216", "back@example.com", "Back", "Again", true, true, "")
	if err != nil {
		t.Fatalf("initial ResolveOIDCUser error: %v", err)
	}
	if err := DeleteUser(first.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := ResolveOIDCUser(testIssuer, "sub-216", "back@example.com", "Back", "Again", true, false, ""); !errors.Is(err, ErrOIDCUserNotFound) {
		t.Errorf("auto-create off: error = %v, want ErrOIDCUserNotFound", err)
	}

	again, err := ResolveOIDCUser(testIssuer, "sub-216", "back@example.com", "Back", "Again", true, true, "")
	if err != nil {
		t.Fatalf("auto-create on: ResolveOIDCUser error: %v", err)
	}
	if again.ID == first.ID {
		t.Error("signed in to the deleted account")
	}
	if again.Email == nil || *again.Email != "back@example.com" {
		t.Errorf("email = %v, want back@example.com", again.Email)
	}
}

// withSMTP sets whether e-mail is set up for the length of the test.
func withSMTP(t *testing.T, enabled bool) {
	t.Helper()
	original := config.ConfigFile.SMTPEnabled
	config.ConfigFile.SMTPEnabled = enabled
	t.Cleanup(func() { config.ConfigFile.SMTPEnabled = original })
}

// Registering an address proves nothing about who owns it: until the account
// confirms it, single sign-on must not hand that account to the address's
// owner, as whoever registered it would keep its password.
func TestResolveOIDCUserRefusesUnconfirmedAccount(t *testing.T) {
	cases := map[string]struct {
		smtp     bool
		verified bool
	}{
		// Without SMTP, registration marks every account verified unchecked.
		"no SMTP":                    {smtp: false, verified: true},
		"SMTP, address not verified": {smtp: true, verified: false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			setupTestDB(t)
			withSMTP(t, c.smtp)
			local := createTestUser(t)
			if err := SetUserVerification(local.ID, c.verified); err != nil {
				t.Fatalf("SetUserVerification: %v", err)
			}

			_, err := ResolveOIDCUser(testIssuer, "sub-9", *local.Email, "Test", "User", true, false, "")
			if !errors.Is(err, ErrOIDCAccountNotConfirmed) {
				t.Errorf("error = %v, want ErrOIDCAccountNotConfirmed", err)
			}
			stored, err := GetAllUserInformation(local.ID)
			if err != nil {
				t.Fatalf("GetAllUserInformation: %v", err)
			}
			if stored.HasOIDCIdentity() {
				t.Error("the account was linked to the identity provider")
			}
		})
	}
}

// An account without a password has nothing anyone else could sign in with,
// so it is linked whatever its verification.
func TestResolveOIDCUserLinksAccountWithoutPassword(t *testing.T) {
	setupTestDB(t)
	withSMTP(t, false)
	local, err := createOIDCUser("https://old.example.com", "old-sub", "moved@example.com", "Ada", "Lovelace", "")
	if err != nil {
		t.Fatalf("createOIDCUser: %v", err)
	}

	resolved, err := ResolveOIDCUser(testIssuer, "sub-10", "moved@example.com", "Ada", "Lovelace", true, false, "")
	if err != nil {
		t.Fatalf("ResolveOIDCUser error: %v", err)
	}
	if resolved.ID != local.ID {
		t.Errorf("linked to a different account: %v vs %v", resolved.ID, local.ID)
	}
}

// newSSOOnlyUser provisions an account without a password, the kind
// SyncOIDCProfile keeps in step with its identity provider.
func newSSOOnlyUser(t *testing.T, email string) models.User {
	t.Helper()
	user, err := createOIDCUser(testIssuer, uuid.NewString(), email, "Ada", "Lovelace", "")
	if err != nil {
		t.Fatalf("createOIDCUser: %v", err)
	}
	return user
}

func TestSyncOIDCProfile(t *testing.T) {
	cases := []struct {
		name          string
		email         string
		emailVerified bool
		firstName     string
		lastName      string
		wantEmail     string
		wantFirst     string
		wantLast      string
		wantErr       error
	}{
		{"takes the new email and name", " New@Example.com ", true, "Grace", "Hopper", "new@example.com", "Grace", "Hopper", nil},
		{"ignores an unverified email", "new@example.com", false, "Grace", "Hopper", "ada@example.com", "Grace", "Hopper", nil},
		{"ignores an empty email", "", true, "Grace", "", "ada@example.com", "Grace", "", nil},
		{"keeps an email another account uses", "taken@example.com", true, "Grace", "Hopper", "ada@example.com", "Grace", "Hopper", ErrOIDCEmailInUse},
		{"keeps the name when the provider sends none", "new@example.com", true, "", "", "new@example.com", "Ada", "Lovelace", nil},
		{"changes nothing when nothing changed", "ada@example.com", true, "Ada", "Lovelace", "ada@example.com", "Ada", "Lovelace", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			createTestUserWithEmail(t, "taken@example.com")
			user := newSSOOnlyUser(t, "ada@example.com")

			synced, err := SyncOIDCProfile(user, tc.email, tc.emailVerified, tc.firstName, tc.lastName)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			stored, getErr := GetAllUserInformation(user.ID)
			if getErr != nil {
				t.Fatalf("GetAllUserInformation: %v", getErr)
			}
			for _, got := range []models.User{synced, stored} {
				if *got.Email != tc.wantEmail || got.FirstName != tc.wantFirst || got.LastName != tc.wantLast {
					t.Errorf("profile = %q %q %q, want %q %q %q", *got.Email, got.FirstName, got.LastName, tc.wantEmail, tc.wantFirst, tc.wantLast)
				}
			}
		})
	}
}

// An address stored before emails were lowercased keeps its capitalisation
// when the provider sends the same address in another case.
func TestSyncOIDCProfileIgnoresCaseOnlyChange(t *testing.T) {
	setupTestDB(t)
	user := newSSOOnlyUser(t, "ada@example.com")
	if err := Instance.Model(&models.User{}).Where("id = ?", user.ID).Update("email", "Ada@Example.com").Error; err != nil {
		t.Fatalf("set legacy email: %v", err)
	}
	user, _ = GetAllUserInformation(user.ID)
	injectFault(t, "update", "users", 0)

	synced, err := SyncOIDCProfile(user, "ada@example.com", true, "Ada", "Lovelace")
	if err != nil {
		t.Fatalf("SyncOIDCProfile wrote to the database: %v", err)
	}
	if *synced.Email != "Ada@Example.com" {
		t.Errorf("email = %q, want the stored capitalisation kept", *synced.Email)
	}
}

// An account with a password manages its own email and name.
func TestSyncOIDCProfileLeavesPasswordAccountAlone(t *testing.T) {
	setupTestDB(t)
	user := createTestUserWithEmail(t, "local@example.com")

	if _, err := SyncOIDCProfile(user, "new@example.com", true, "Grace", "Hopper"); err != nil {
		t.Fatalf("SyncOIDCProfile: %v", err)
	}
	stored, _ := GetAllUserInformation(user.ID)
	if *stored.Email != "local@example.com" || stored.FirstName != "Test" {
		t.Errorf("profile = %q %q, want it unchanged", *stored.Email, stored.FirstName)
	}
}

func TestSyncOIDCProfileFailures(t *testing.T) {
	t.Run("email check fails", func(t *testing.T) {
		setupTestDB(t)
		user := newSSOOnlyUser(t, "ada@example.com")
		injectFault(t, "query", "users", 0)
		if synced, err := SyncOIDCProfile(user, "new@example.com", true, "Grace", "Hopper"); err == nil || synced.ID != user.ID {
			t.Errorf("SyncOIDCProfile = (%v, %v), want the user back with an error", synced.ID, err)
		}
	})
	t.Run("update fails", func(t *testing.T) {
		setupTestDB(t)
		user := newSSOOnlyUser(t, "ada@example.com")
		injectFault(t, "update", "users", 0)
		if _, err := SyncOIDCProfile(user, "new@example.com", true, "Grace", "Hopper"); err == nil {
			t.Error("SyncOIDCProfile returned nil error for a failed update")
		}
	})
	t.Run("update not stored", func(t *testing.T) {
		setupTestDB(t)
		user := newSSOOnlyUser(t, "ada@example.com")
		forceRowsAffected(t, "update", "users", 0)
		if _, err := SyncOIDCProfile(user, "new@example.com", true, "Grace", "Hopper"); err == nil {
			t.Error("SyncOIDCProfile returned nil error for an update that changed no row")
		}
	})
	t.Run("reread fails", func(t *testing.T) {
		setupTestDB(t)
		user := newSSOOnlyUser(t, "ada@example.com")
		injectFault(t, "query", "users", 1)
		if _, err := SyncOIDCProfile(user, "new@example.com", true, "Grace", "Hopper"); err == nil {
			t.Error("SyncOIDCProfile returned nil error for a failed reread")
		}
	})
}
