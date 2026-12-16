package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/models"
	"database/sql/driver"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"modernc.org/sqlite"
)

func postGenerateToken(body string) (int, map[string]interface{}) {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("POST", "/api/open/tokens/register", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	GenerateToken(ctx)

	var parsed map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	return w.Code, parsed
}

func TestGenerateTokenBadJSON(t *testing.T) {
	setupControllersDB(t)
	if code, _ := postGenerateToken("not json"); code != 400 {
		t.Errorf("status = %d, want 400 for malformed JSON", code)
	}
}

func TestGenerateTokenUnknownEmail(t *testing.T) {
	setupControllersDB(t)

	// The same status and message as a wrong password, so the response doesn't
	// tell whether the account exists.
	code, body := postGenerateToken(`{"email":"nobody@example.com","password":"whatever"}`)
	if code != 401 {
		t.Fatalf("status = %d, want 401 for an unknown e-mail; body=%v", code, body)
	}
	if body["error"] != "Invalid credentials." {
		t.Errorf("error = %v, want a generic invalid-credentials message", body["error"])
	}
}

func TestGenerateTokenWrongPassword(t *testing.T) {
	setupControllersDB(t)
	user := createTestUserWithPassword(t, "correct-horse-battery-staple")

	code, body := postGenerateToken(`{"email":"` + *user.Email + `","password":"wrong-password"}`)
	if code != 401 {
		t.Fatalf("status = %d, want 401 for a wrong password; body=%v", code, body)
	}
}

func TestGenerateTokenSuccess(t *testing.T) {
	setupControllersDB(t)
	enablePrivateKey(t)
	user := createTestUserWithPassword(t, "correct-horse-battery-staple")

	code, body := postGenerateToken(`{"email":"` + *user.Email + `","password":"correct-horse-battery-staple"}`)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, body)
	}
	if body["message"] != "Logged in!" {
		t.Errorf("message = %v", body["message"])
	}
	if body["mfa_required"] != nil {
		t.Errorf("mfa_required = %v, want absent for a user without MFA", body["mfa_required"])
	}
}

func TestGenerateTokenMFARequired(t *testing.T) {
	setupControllersDB(t)
	// The MFA challenge token is HS256-signed; don't rely on an earlier test
	// having left a key configured.
	origKey := config.ConfigFile.PrivateKey
	t.Cleanup(func() { config.ConfigFile.PrivateKey = origKey })
	enablePrivateKey(t)
	user := createTestUserWithPassword(t, "correct-horse-battery-staple")

	user.MFAEnabled = boolPtr(true)
	user.MFASecret = strPtr("JBSWY3DPEHPK3PXP")
	updated, err := database.UpdateUserInDB(user)
	if err != nil {
		t.Fatalf("failed to enable MFA on test user: %v", err)
	}

	code, body := postGenerateToken(`{"email":"` + *updated.Email + `","password":"correct-horse-battery-staple"}`)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, body)
	}
	if body["mfa_required"] != true {
		t.Errorf("mfa_required = %v, want true", body["mfa_required"])
	}
	if body["mfa_token"] == nil || body["mfa_token"] == "" {
		t.Error("expected a non-empty mfa_token")
	}
}

func strPtr(s string) *string { return &s }

// tokenTestClearPrivateKey unsets the HS256 signing key for the rest of the
// test, so minting the MFA challenge token or SSO cookie fails.
func tokenTestClearPrivateKey(t *testing.T) {
	t.Helper()
	orig := config.ConfigFile.PrivateKey
	t.Cleanup(func() { config.ConfigFile.PrivateKey = orig })
	config.ConfigFile.PrivateKey = ""
}

func TestGenerateTokenSessionFailure(t *testing.T) {
	setupControllersDB(t)
	user := createTestUserWithPassword(t, "correct-horse-battery-staple")
	tokenTestClearPrivateKey(t)

	code, body := postGenerateToken(`{"email":"` + *user.Email + `","password":"correct-horse-battery-staple"}`)
	if code != 500 {
		t.Fatalf("status = %d, want 500 when the session cookie can't be signed; body=%v", code, body)
	}
	if body["error"] != "Failed to log in." {
		t.Errorf("error = %v", body["error"])
	}
}

func TestGenerateTokenMFAChallengeFailure(t *testing.T) {
	setupControllersDB(t)
	user := createTestUserWithPassword(t, "correct-horse-battery-staple")
	user.MFAEnabled = boolPtr(true)
	user.MFASecret = strPtr("JBSWY3DPEHPK3PXP")
	if _, err := database.UpdateUserInDB(user); err != nil {
		t.Fatalf("failed to enable MFA on test user: %v", err)
	}
	tokenTestClearPrivateKey(t)

	code, body := postGenerateToken(`{"email":"` + *user.Email + `","password":"correct-horse-battery-staple"}`)
	if code != 500 {
		t.Fatalf("status = %d, want 500 when the MFA challenge token can't be signed; body=%v", code, body)
	}
	if body["mfa_token"] != nil {
		t.Errorf("mfa_token = %v, want absent", body["mfa_token"])
	}
}

func TestGenerateTokenIgnoresEmailCaseAndSpace(t *testing.T) {
	setupControllersDB(t)
	enablePrivateKey(t)
	user := createTestUserWithPassword(t, "correct-horse-battery-staple")

	code, body := postGenerateToken(`{"email":"  ` + strings.ToUpper(*user.Email) + ` ","password":"correct-horse-battery-staple"}`)
	if code != 200 {
		t.Fatalf("status = %d, want 200; body=%v", code, body)
	}
}

// An OIDC-only account has no password; it is refused like any wrong
// password rather than with a quicker or different answer.
func TestGenerateTokenPasswordlessAccount(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	user.Password = nil
	if _, err := database.UpdateUserInDB(user); err != nil {
		t.Fatalf("failed to clear password: %v", err)
	}

	code, body := postGenerateToken(`{"email":"` + *user.Email + `","password":"anything"}`)
	if code != 401 || body["error"] != "Invalid credentials." {
		t.Errorf("got %d %v, want 401 invalid credentials", code, body)
	}
}

func TestGenerateTokenDatabaseFailure(t *testing.T) {
	setupControllersDB(t)
	breakControllersDB(t)

	code, body := postGenerateToken(`{"email":"nobody@example.com","password":"whatever"}`)
	if code != 500 || body["error"] != "Failed to log in." {
		t.Errorf("got %d %v, want 500 when the lookup itself fails", code, body)
	}
}

// The placeholder must cost what a real password check costs, or the time
// taken would still tell unknown e-mails apart.
func TestDummyPasswordHashUsesTheRealCost(t *testing.T) {
	PreparePasswordLogin()
	cost, err := bcrypt.Cost(dummyPasswordHash())
	if err != nil {
		t.Fatalf("placeholder hash is invalid: %v", err)
	}
	if cost != models.BcryptCost {
		t.Errorf("cost = %d, want models.BcryptCost (%d)", cost, models.BcryptCost)
	}
	if passwordMatches(models.User{}, false, "no account has this password") {
		t.Error("passwordMatches must never accept a login without an account")
	}
}

// limitAccountAttempts gives one test its own per-account budget.
func limitAccountAttempts(t *testing.T, max int) {
	t.Helper()
	SetAccountRateLimit(config.RateLimit{Max: max, Window: time.Minute})
	t.Cleanup(func() { SetAccountRateLimit(config.AccountRateLimit.Get(models.ConfigStruct{})) })
}

func postGenerateTokenRecorder(body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("POST", "/api/open/tokens/register", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	GenerateToken(ctx)
	return w
}

func TestGenerateTokenLocksAccountAfterFailures(t *testing.T) {
	setupControllersDB(t)
	enablePrivateKey(t)
	limitAccountAttempts(t, 3)
	user := createTestUserWithPassword(t, "Correct-Passw0rd")
	other := createTestUserWithPassword(t, "Other-Passw0rd")

	for i := 0; i < 3; i++ {
		if code, _ := postGenerateToken(`{"email":"` + *user.Email + `","password":"wrong"}`); code != 401 {
			t.Fatalf("attempt %d = %d, want 401", i+1, code)
		}
	}

	// Locked whatever the case of the address, even with the right password.
	w := postGenerateTokenRecorder(`{"email":" ` + strings.ToUpper(*user.Email) + `","password":"Correct-Passw0rd"}`)
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Errorf("locked attempt = %d (Retry-After %q), want 429 with Retry-After", w.Code, w.Header().Get("Retry-After"))
	}
	if code, _ := postGenerateToken(`{"email":"` + *other.Email + `","password":"Other-Passw0rd"}`); code != 200 {
		t.Errorf("other account = %d, want 200", code)
	}
}

// An address without an account locks the same way as one with, so the lock
// doesn't tell which addresses have an account.
func TestGenerateTokenLockLooksTheSameWithoutAnAccount(t *testing.T) {
	setupControllersDB(t)
	limitAccountAttempts(t, 2)
	user := createTestUserWithPassword(t, "Correct-Passw0rd")

	answers := func(email string) []string {
		var got []string
		for i := 0; i < 3; i++ {
			w := postGenerateTokenRecorder(`{"email":"` + email + `","password":"wrong"}`)
			got = append(got, strconv.Itoa(w.Code)+" "+w.Body.String())
		}
		return got
	}
	known, unknown := answers(*user.Email), answers("nobody@example.com")
	if !strings.HasPrefix(known[2], "429 ") {
		t.Fatalf("third attempt = %q, want 429", known[2])
	}
	if strings.Join(known, "\n") != strings.Join(unknown, "\n") {
		t.Errorf("answers differ:\n with an account    %q\n without an account %q", known, unknown)
	}
}

func TestPasswordAttemptKeyHasAFixedSize(t *testing.T) {
	short := passwordAttemptKey("a@example.com")
	long := passwordAttemptKey(strings.Repeat("a", 1<<20) + "@example.com")
	if len(short) != len(long) || len(long) > 80 {
		t.Errorf("key sizes %d and %d, want the same small size", len(short), len(long))
	}
	if passwordAttemptKey(" A@Example.com ") != short {
		t.Error("the key should ignore case and surrounding space")
	}
}

func TestAccountRateLimitOff(t *testing.T) {
	setupControllersDB(t)
	SetAccountRateLimit(config.RateLimit{})
	t.Cleanup(func() { SetAccountRateLimit(config.AccountRateLimit.Get(models.ConfigStruct{})) })

	for i := 0; i < 15; i++ {
		if code, _ := postGenerateToken(`{"email":"nobody@example.com","password":"wrong"}`); code != 401 {
			t.Fatalf("attempt %d = %d, want 401 with the limit off", i+1, code)
		}
	}
}

// A sign-in doesn't clear earlier failures: they expire on their own, so a
// stream of guesses gets no fresh budget whenever the real user signs in.
func TestGenerateTokenSuccessKeepsFailures(t *testing.T) {
	setupControllersDB(t)
	enablePrivateKey(t)
	limitAccountAttempts(t, 3)
	user := createTestUserWithPassword(t, "Correct-Passw0rd")
	wrong := `{"email":"` + *user.Email + `","password":"wrong"}`

	postGenerateToken(wrong)
	postGenerateToken(wrong)
	if code, _ := postGenerateToken(`{"email":"` + *user.Email + `","password":"Correct-Passw0rd"}`); code != 200 {
		t.Fatalf("sign-in = %d, want 200", code)
	}
	postGenerateToken(wrong)
	if code, _ := postGenerateToken(wrong); code != 429 {
		t.Errorf("attempt after a third failure = %d, want 429", code)
	}
}

var lowerIgnoresAccents atomic.Bool
var registerLower sync.Once

// likeMySQL makes SQLite's LOWER() also drop accents until the test ends, so
// the e-mail lookup matches like MySQL's default, accent-insensitive
// collations. It applies to connections opened afterwards. Meanwhile, and in
// later tests, it folds ASCII only, like SQLite's own LOWER().
func likeMySQL(t *testing.T) {
	t.Helper()
	registerLower.Do(func() {
		dropAccents := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
		sqlite.MustRegisterDeterministicScalarFunction("lower", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			s, ok := args[0].(string)
			if !ok {
				return args[0], nil
			}
			if lowerIgnoresAccents.Load() {
				s, _, _ = transform.String(dropAccents, s)
			}
			return strings.Map(func(r rune) rune {
				if 'A' <= r && r <= 'Z' {
					return r + 'a' - 'A'
				}
				return r
			}, s), nil
		})
	})
	lowerIgnoresAccents.Store(true)
	t.Cleanup(func() { lowerIgnoresAccents.Store(false) })
}

// Under MySQL's default collations, the lookup also finds an account from its
// address spelt with other accents, and each spelling would have a lock of its
// own. Only the account's own address may sign in to it.
func TestGenerateTokenOnlyUnderTheAccountsOwnAddress(t *testing.T) {
	likeMySQL(t)
	setupControllersDB(t)
	enablePrivateKey(t)
	limitAccountAttempts(t, 2)
	user := createTestUserWithPassword(t, "Correct-Passw0rd")
	variant := strings.Replace(*user.Email, "@example", "@éxample", 1)

	if found, err := database.GetAllUserInformationByEmail(variant); err != nil || found.ID != user.ID {
		t.Fatalf("the lookup should find the account from %q, as MySQL does: %v", variant, err)
	}
	if code, _ := postGenerateToken(`{"email":"` + variant + `","password":"Correct-Passw0rd"}`); code != 401 {
		t.Errorf("sign-in under another spelling = %d, want 401", code)
	}

	postGenerateToken(`{"email":"` + *user.Email + `","password":"wrong"}`)
	postGenerateToken(`{"email":"` + *user.Email + `","password":"wrong"}`)
	if code, _ := postGenerateToken(`{"email":"` + variant + `","password":"Correct-Passw0rd"}`); code == 200 {
		t.Error("another spelling signed in to a locked account")
	}
}

// Attempts sent at once each take their place in the budget before the
// password is checked, so no more than the budget get checked.
func TestGenerateTokenParallelAttemptsStayWithinTheBudget(t *testing.T) {
	setupControllersDB(t)
	limitAccountAttempts(t, 3)
	// A real cost, so the checks overlap.
	cost := models.BcryptCost
	models.BcryptCost = bcrypt.DefaultCost
	user := createTestUserWithPassword(t, "Correct-Passw0rd")
	models.BcryptCost = cost

	var checked atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, _ := postGenerateToken(`{"email":"` + *user.Email + `","password":"wrong"}`); code == 401 {
				checked.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := checked.Load(); n > 3 {
		t.Errorf("%d attempts had their password checked, want at most 3", n)
	}
}
