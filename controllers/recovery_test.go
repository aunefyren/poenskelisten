package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestIssuePasswordResetLink(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	originalURL := config.ConfigFile.PoenskelistenExternalURL
	t.Cleanup(func() { config.ConfigFile.PoenskelistenExternalURL = originalURL })
	config.ConfigFile.PoenskelistenExternalURL = "https://wish.example.com"

	user := createTestUser(t)

	// Operators may not know the capitalisation used at registration.
	got, link, err := IssuePasswordResetLink(strings.ToUpper(*user.Email))
	if err != nil {
		t.Fatalf("IssuePasswordResetLink failed: %v", err)
	}
	if got.ID != user.ID {
		t.Errorf("user = %v, want %v", got.ID, user.ID)
	}

	reloaded, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}
	if reloaded.ResetCode == nil || link != "https://wish.example.com/login?reset_code="+*reloaded.ResetCode {
		t.Errorf("link = %q, want it to carry the stored reset code", link)
	}

	// The link must be usable with the normal reset flow, which rejects expired codes.
	byCode, err := database.GetAllUserInformationByResetCode(*reloaded.ResetCode)
	if err != nil || byCode.ID != user.ID || byCode.ResetExpiration == nil || !byCode.ResetExpiration.After(reloaded.CreatedAt) {
		t.Errorf("reset code lookup = %v (expiration %v) err %v, want the user with a future expiry", byCode.ID, byCode.ResetExpiration, err)
	}
}

func TestIssuePasswordResetLinkUnknownUser(t *testing.T) {
	setupControllersDB(t)

	if _, _, err := IssuePasswordResetLink("nobody@example.com"); err == nil {
		t.Error("expected an error for an unknown e-mail")
	}
}

func TestResetUserMFA(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	user.MFAEnabled = boolPtr(true)
	user, err := database.UpdateUserInDB(user)
	if err != nil {
		t.Fatalf("failed to enable MFA: %v", err)
	}
	if err := database.StoreRecoveryCodes(user.ID, []string{"hash-1", "hash-2"}); err != nil {
		t.Fatalf("failed to store recovery codes: %v", err)
	}

	if _, err := ResetUserMFA(strings.ToUpper(*user.Email)); err != nil {
		t.Fatalf("ResetUserMFA failed: %v", err)
	}

	reloaded, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}
	if reloaded.IsMFAEnabled() {
		t.Error("expected MFA to be disabled")
	}
	codes, err := database.GetActiveRecoveryCodes(user.ID)
	if err != nil || len(codes) != 0 {
		t.Errorf("recovery codes = %d err %v, want none left", len(codes), err)
	}
}

func TestResetUserMFAUnknownUser(t *testing.T) {
	setupControllersDB(t)

	if _, err := ResetUserMFA("nobody@example.com"); err == nil {
		t.Error("expected an error for an unknown e-mail")
	}
}

func TestIssuePasswordResetLinkStoreFails(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	failDBOperation(t, "update", "users", 0)

	_, link, err := IssuePasswordResetLink(*user.Email)
	if err == nil || err.Error() != "Failed to generate reset code." || link != "" {
		t.Errorf("link = %q err = %v, want 'Failed to generate reset code.'", link, err)
	}
}

func TestResetUserMFAStoreFails(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	user.MFAEnabled = boolPtr(true)
	user, err := database.UpdateUserInDB(user)
	if err != nil {
		t.Fatalf("failed to enable MFA: %v", err)
	}
	failDBOperation(t, "update", "users", 0)

	if _, err := ResetUserMFA(*user.Email); err == nil || err.Error() != "Failed to disable MFA." {
		t.Errorf("err = %v, want 'Failed to disable MFA.'", err)
	}
	reloaded, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}
	if !reloaded.IsMFAEnabled() {
		t.Error("MFA should still be enabled after a failed reset")
	}
}

// runAdminPasswordReset takes the Authorization header made beforehand: a
// token only validates against the external URL it was minted for, which some
// tests then change.
func runAdminPasswordReset(header string, targetID string) (int, map[string]interface{}) {
	return runJSONHandler(APIAdminIssuePasswordReset, "POST", "/api/admin/users/"+targetID+"/password/reset", "", map[string]string{
		"Authorization": header,
	}, gin.Params{{Key: "user_id", Value: targetID}})
}

func TestAdminIssuePasswordReset(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	admin := createTestUser(t)
	target := createTestUser(t)
	header := authHeader(t, admin.ID, true)
	config.ConfigFile.SMTPEnabled = false

	code, parsed := runAdminPasswordReset(header, target.ID.String())
	if code != 200 {
		t.Fatalf("status = %d body = %v, want 200", code, parsed)
	}
	reloaded, err := database.GetAllUserInformation(target.ID)
	if err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}
	if reloaded.ResetCode == nil || parsed["link"] != config.ConfigFile.PoenskelistenExternalURL+"/login?reset_code="+*reloaded.ResetCode {
		t.Errorf("link = %v, want it to carry the stored reset code", parsed["link"])
	}
	if parsed["emailed"] != false {
		t.Errorf("emailed = %v, want false with SMTP off", parsed["emailed"])
	}
	// The current password keeps working until the link is used.
	if reloaded.Password == nil || *reloaded.Password != *target.Password {
		t.Error("issuing a link must not change the password")
	}
}

func TestAdminIssuePasswordResetRefusals(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	admin := createTestUser(t)
	target := createTestUser(t)
	header := authHeader(t, admin.ID, true)

	cases := []struct {
		name      string
		targetID  string
		configure func()
		want      string
	}{
		{"malformed ID", "not-a-uuid", func() {}, "Failed to parse user ID."},
		{"unknown user", uuid.NewString(), func() {}, "Failed to find user."},
		{"no external URL", target.ID.String(), func() { config.ConfigFile.PoenskelistenExternalURL = "" }, "The website administrator has not setup an external website URL."},
		{"password login disabled", target.ID.String(), func() {
			config.ConfigFile.LocalLoginDisabled = true
			config.ConfigFile.OIDCEnabled = true
			config.ConfigFile.OIDCIssuerURL = "https://idp.example.com"
			config.ConfigFile.OIDCClientID = "client"
		}, "Password login is disabled."},
	}
	externalURL := config.ConfigFile.PoenskelistenExternalURL
	for _, c := range cases {
		config.ConfigFile.PoenskelistenExternalURL = externalURL
		config.ConfigFile.LocalLoginDisabled = false
		c.configure()
		code, parsed := runAdminPasswordReset(header, c.targetID)
		if code != 400 || parsed["error"] != c.want {
			t.Errorf("%s: status = %d body = %v, want 400 %q", c.name, code, parsed, c.want)
		}
	}
	reloaded, err := database.GetAllUserInformation(target.ID)
	if err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}
	if reloaded.ResetCode != nil {
		t.Error("a refused request must not issue a reset code")
	}
}

// A link would give an account that signs in only through the identity
// provider a password; a local account linked to the provider has one already.
func TestAdminIssuePasswordResetSingleSignOn(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	admin := createTestUser(t)
	ssoUser := createTestOIDCUser(t)
	linked := createTestUser(t)
	subject := "linked-subject"
	linked.OIDCSubject = &subject
	if _, err := database.UpdateUserInDB(linked); err != nil {
		t.Fatalf("failed to link the user: %v", err)
	}
	header := authHeader(t, admin.ID, true)
	config.ConfigFile.SMTPEnabled = false

	code, parsed := runAdminPasswordReset(header, ssoUser.ID.String())
	if code != 400 || parsed["error"] != "This user signs in through single sign-on and has no password to reset." {
		t.Errorf("single sign-on account: status = %d body = %v, want 400", code, parsed)
	}
	reloaded, err := database.GetAllUserInformation(ssoUser.ID)
	if err != nil {
		t.Fatalf("failed to reload user: %v", err)
	}
	if reloaded.ResetCode != nil {
		t.Error("a single sign-on account must not get a reset code")
	}

	if code, parsed := runAdminPasswordReset(header, linked.ID.String()); code != 200 {
		t.Errorf("linked local account: status = %d body = %v, want 200", code, parsed)
	}
}

func TestAdminIssuePasswordResetDatabaseErrors(t *testing.T) {
	runDatabaseErrorCases(t, []dbErrorCase{
		{name: "APIAdminIssuePasswordReset", handler: APIAdminIssuePasswordReset, method: "POST", path: "/api/admin/users/00000000-0000-0000-0000-00000000000a/password/reset", params: gin.Params{{Key: "user_id", Value: "00000000-0000-0000-0000-00000000000a"}}, admin: true},
	})
}

func TestAdminIssuePasswordResetCodeFails(t *testing.T) {
	restoreConfig(t)
	setupControllersDB(t)
	admin := createTestUser(t)
	target := createTestUser(t)
	header := authHeader(t, admin.ID, true)
	failDBOperation(t, "update", "users", 0)

	code, parsed := runAdminPasswordReset(header, target.ID.String())
	if code != 500 || parsed["error"] != "Failed to generate reset code." {
		t.Errorf("status = %d body = %v, want 500", code, parsed)
	}
}
