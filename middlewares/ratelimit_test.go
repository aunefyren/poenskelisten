package middlewares

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"aunefyren/poenskelisten/logger"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
)

func allowed(limiter *rateLimiter, key string) bool {
	ok, _, _ := limiter.allow(key)
	return ok
}

// fakeClock lets a test move the limiter's time forward without sleeping.
func fakeClock(limiter *rateLimiter) *time.Time {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	limiter.lastSweep = now
	return &now
}

func TestRateLimiterAllowsUpToMax(t *testing.T) {
	limiter := newRateLimiter(3, time.Minute)

	for i := 0; i < 3; i++ {
		if !allowed(limiter, "1.2.3.4") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if allowed(limiter, "1.2.3.4") {
		t.Error("request over the limit should be blocked")
	}
}

func TestRateLimiterPerKey(t *testing.T) {
	limiter := newRateLimiter(1, time.Minute)

	if !allowed(limiter, "a") {
		t.Error("first request for key a should be allowed")
	}
	if allowed(limiter, "a") {
		t.Error("second request for key a should be blocked")
	}
	// A different key has its own budget.
	if !allowed(limiter, "b") {
		t.Error("first request for key b should be allowed")
	}
}

func TestRateLimiterWindowExpiry(t *testing.T) {
	limiter := newRateLimiter(1, 20*time.Millisecond)

	if !allowed(limiter, "k") {
		t.Fatal("first request should be allowed")
	}
	if allowed(limiter, "k") {
		t.Fatal("second request within window should be blocked")
	}
	time.Sleep(30 * time.Millisecond)
	if !allowed(limiter, "k") {
		t.Error("request after the window should be allowed again")
	}
}

func rateLimitTestContext() *gin.Context {
	ctx, _ := rateLimitTestRecorder()
	return ctx
}

// rateLimitTestRecorder is rateLimitTestContext for tests that inspect the
// response, all from the same client IP.
func rateLimitTestRecorder() (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	ctx.Request.RemoteAddr = "203.0.113.1:12345"
	return ctx, w
}

func TestRateLimitMiddlewareAllowsWithinLimit(t *testing.T) {
	handler := RateLimit(2, time.Minute)

	ctx := rateLimitTestContext()
	handler(ctx)
	if ctx.IsAborted() {
		t.Error("first request should not be aborted")
	}
}

func TestRateLimitMiddlewareBlocksOverLimit(t *testing.T) {
	handler := RateLimit(1, time.Minute)

	first := rateLimitTestContext()
	handler(first)
	if first.IsAborted() {
		t.Fatal("first request should not be aborted")
	}

	// Same middleware instance (same limiter state), same client IP.
	second := rateLimitTestContext()
	handler(second)
	if !second.IsAborted() {
		t.Error("second request over the limit should be aborted")
	}
	if second.Writer.Status() != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", second.Writer.Status())
	}
}

func TestRateLimiterRetryAfterCountsFromOldestHit(t *testing.T) {
	limiter := newRateLimiter(2, time.Minute)
	now := fakeClock(limiter)

	limiter.allow("k")
	*now = now.Add(20 * time.Second)
	limiter.allow("k")
	*now = now.Add(10 * time.Second)

	ok, retryAfter, _ := limiter.allow("k")
	if ok {
		t.Fatal("third request should be blocked")
	}
	// The first hit leaves the window 60s after it was made, 30s from now.
	if retryAfter != 30*time.Second {
		t.Errorf("retryAfter = %v, want 30s", retryAfter)
	}
}

func TestRateLimiterSweepDropsIdleKeys(t *testing.T) {
	limiter := newRateLimiter(5, time.Minute)
	now := fakeClock(limiter)

	limiter.allow("idle")
	*now = now.Add(30 * time.Second)
	limiter.allow("active")

	// One window after the last sweep, "idle" has no hit left inside the window
	// but "active" does.
	*now = now.Add(31 * time.Second)
	limiter.allow("trigger")

	if _, ok := limiter.clients["idle"]; ok {
		t.Error("idle key should have been swept")
	}
	if _, ok := limiter.clients["active"]; !ok {
		t.Error("active key should be kept")
	}
	if _, ok := limiter.clients["trigger"]; !ok {
		t.Error("key hit during the sweep should be kept")
	}
}

func TestRateLimiterSweepWaitsAWindow(t *testing.T) {
	limiter := newRateLimiter(5, time.Minute)
	now := fakeClock(limiter)

	limiter.allow("old")
	// Expired, but less than a window since the last sweep: left alone for now.
	*now = now.Add(time.Minute)
	limiter.lastSweep = now.Add(-time.Second)
	limiter.allow("other")

	if _, ok := limiter.clients["old"]; !ok {
		t.Error("sweep should not run more than once per window")
	}
}

func TestRateLimitMiddlewareSetsRetryAfter(t *testing.T) {
	handler := RateLimit(1, time.Minute)

	handler(rateLimitTestContext())
	ctx, w := rateLimitTestRecorder()
	handler(ctx)

	got := w.Header().Get("Retry-After")
	if got != "60" {
		t.Errorf("Retry-After = %q, want \"60\"", got)
	}
}

func TestRateLimitBodies(t *testing.T) {
	cases := []struct {
		name    string
		handler gin.HandlerFunc
		want    map[string]string
	}{
		{"oauth", RateLimit(1, time.Minute), map[string]string{
			"error":             "rate_limited",
			"error_description": "Too many requests. Please try again later.",
		}},
		{"api", RateLimitAPI(1, time.Minute), map[string]string{
			"error": "Too many attempts. Please wait a while and try again.",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.handler(rateLimitTestContext())
			ctx, w := rateLimitTestRecorder()
			c.handler(ctx)

			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429", w.Code)
			}
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("body is not JSON: %v", err)
			}
			if len(body) != len(c.want) {
				t.Errorf("body = %v, want %v", body, c.want)
			}
			for key, value := range c.want {
				if body[key] != value {
					t.Errorf("body[%q] = %q, want %q", key, body[key], value)
				}
			}
		})
	}
}

func TestClientKey(t *testing.T) {
	cases := []struct {
		remoteAddr string
		want       string
	}{
		{"203.0.113.1:1234", "203.0.113.1"},
		{"[::ffff:203.0.113.1]:1234", "203.0.113.1"},
		{"[2001:db8:1:2:aaaa::1]:1234", "2001:db8:1:2::/64"},
		{"[2001:db8:1:2:bbbb:cccc:dddd:eeee]:1234", "2001:db8:1:2::/64"},
		{"[2001:db8:1:3::1]:1234", "2001:db8:1:3::/64"},
		{"[::1]:1234", "::1"},
		{"127.0.0.1:1234", "127.0.0.1"},
	}
	for _, c := range cases {
		ctx, _ := rateLimitTestRecorder()
		ctx.Request.RemoteAddr = c.remoteAddr
		if got := clientKey(ctx); got != c.want {
			t.Errorf("clientKey(%s) = %q, want %q", c.remoteAddr, got, c.want)
		}
	}
}

func TestRateLimitCountsIPv6By64(t *testing.T) {
	handler := RateLimit(1, time.Minute)

	first := rateLimitTestContext()
	first.Request.RemoteAddr = "[2001:db8::1]:1234"
	handler(first)

	sameNetwork := rateLimitTestContext()
	sameNetwork.Request.RemoteAddr = "[2001:db8::ffff:2]:1234"
	handler(sameNetwork)
	if !sameNetwork.IsAborted() {
		t.Error("another address in the same /64 should share the budget")
	}

	otherNetwork := rateLimitTestContext()
	otherNetwork.Request.RemoteAddr = "[2001:db8:0:1::1]:1234"
	handler(otherNetwork)
	if otherNetwork.IsAborted() {
		t.Error("an address in another /64 should have its own budget")
	}
}

func TestRateLimiterRefusesNewClientsWhenFull(t *testing.T) {
	ensureLogger()
	limiter := newRateLimiter(5, time.Minute)
	now := fakeClock(limiter)
	for i := 0; i < maxTrackedClients; i++ {
		limiter.clients[strconv.Itoa(i)] = &rateLimitClient{hits: []time.Time{*now}}
	}

	*now = now.Add(2 * time.Second)
	if allowed(limiter, "new") {
		t.Error("a new client should be refused while the limiter is full")
	}
	if !allowed(limiter, "0") {
		t.Error("a tracked client should keep its budget while the limiter is full")
	}
	if len(limiter.clients) != maxTrackedClients {
		t.Errorf("tracking %d clients, want %d", len(limiter.clients), maxTrackedClients)
	}

	// Once their hits leave the window, the sweep makes room again.
	*now = now.Add(time.Minute)
	if !allowed(limiter, "new") {
		t.Error("a new client should be allowed once expired clients are swept")
	}
}

func TestRateLimiterLetsNewClientsThroughWhenFull(t *testing.T) {
	ensureLogger()
	limiter := newRateLimiter(1, time.Minute)
	limiter.letThroughWhenFull = true
	now := fakeClock(limiter)
	for i := 0; i < maxTrackedClients; i++ {
		limiter.clients[strconv.Itoa(i)] = &rateLimitClient{hits: []time.Time{*now}}
	}

	*now = now.Add(2 * time.Second)
	if !allowed(limiter, "new") || !allowed(limiter, "new") {
		t.Error("a new client should be let through, untracked, while the limiter is full")
	}
	if allowed(limiter, "0") {
		t.Error("a tracked client should keep its limit while the limiter is full")
	}
	if len(limiter.clients) != maxTrackedClients {
		t.Errorf("tracking %d clients, want %d", len(limiter.clients), maxTrackedClients)
	}
}

func TestRateLimiterReportsFirstRefusalPerWindow(t *testing.T) {
	limiter := newRateLimiter(1, time.Minute)
	now := fakeClock(limiter)

	limiter.allow("k")
	var firsts []bool
	for i := 0; i < 3; i++ {
		_, _, first := limiter.allow("k")
		firsts = append(firsts, first)
	}
	*now = now.Add(time.Minute)
	limiter.allow("k")
	_, _, first := limiter.allow("k")
	firsts = append(firsts, first)

	want := []bool{true, false, false, true}
	for i := range want {
		if firsts[i] != want[i] {
			t.Errorf("refusals reported as first = %v, want %v", firsts, want)
			break
		}
	}
}

func TestRateLimitLogsFirstRefusal(t *testing.T) {
	ensureLogger()
	hook := test.NewLocal(logger.Log)
	t.Cleanup(hook.Reset)
	handler := RateLimitAPI(1, time.Minute)

	for i := 0; i < 4; i++ {
		handler(rateLimitTestContext())
	}

	var warnings []string
	for _, entry := range hook.AllEntries() {
		if entry.Level == logrus.WarnLevel && strings.Contains(entry.Message, "rate limit") {
			warnings = append(warnings, entry.Message)
		}
	}
	if len(warnings) != 1 {
		t.Fatalf("logged %d rate limit warnings, want 1: %v", len(warnings), warnings)
	}
	if !strings.Contains(warnings[0], "203.0.113.1") {
		t.Errorf("warning %q does not name the client", warnings[0])
	}
}

func ensureLogger() {
	if logger.Log == nil {
		logger.Log = logrus.New()
		logger.Log.SetOutput(io.Discard)
	}
}

// fail makes a failed attempt on key and reports whether it got through.
func fail(accounts *AccountLimiter, key string) bool {
	attempt, _, _ := accounts.Begin(key)
	if attempt == nil {
		return false
	}
	attempt.Failed()
	attempt.Done()
	return true
}

func TestAccountLimiterLocksAfterFailures(t *testing.T) {
	ensureLogger()
	accounts := NewAccountLimiter(3, time.Minute)
	now := fakeClock(accounts.limiter)

	for i := 0; i < 3; i++ {
		if !fail(accounts, "k") {
			t.Fatalf("locked after %d failures, want 3", i)
		}
		*now = now.Add(time.Second)
	}
	attempt, retryAfter, first := accounts.Begin("k")
	if attempt != nil || retryAfter != time.Minute-3*time.Second || !first {
		t.Errorf("Begin = %v, %v, %v; want locked until the first failure leaves the window, first refusal", attempt, retryAfter, first)
	}
	if !fail(accounts, "other") {
		t.Error("another account shouldn't be locked")
	}

	// Attempts refused meanwhile aren't counted, so the lock lifts on time.
	for i := 0; i < 50; i++ {
		fail(accounts, "k")
	}
	*now = now.Add(retryAfter)
	if !fail(accounts, "k") {
		t.Error("the lock should lift once the first failure leaves the window")
	}
}

// Attempts in progress hold their place, so however many start at once, no
// more than the budget get through. One that ends without failing gives its
// place back without clearing earlier failures.
func TestAccountLimiterCountsAttemptsInProgress(t *testing.T) {
	ensureLogger()
	accounts := NewAccountLimiter(3, time.Minute)
	fail(accounts, "k")

	var started []*AccountAttempt
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if attempt, _, _ := accounts.Begin("k"); attempt != nil {
				mu.Lock()
				started = append(started, attempt)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(started) != 2 {
		t.Fatalf("%d attempts started, want 2 with one failure out of 3", len(started))
	}
	if attempt, retryAfter, _ := accounts.Begin("k"); attempt != nil || retryAfter != time.Second {
		t.Errorf("Begin = %v, %v; want refused for a second while attempts are in progress", attempt, retryAfter)
	}

	started[0].Done()
	started[0].Done()
	started[1].Failed()
	started[1].Done()
	if !fail(accounts, "k") {
		t.Fatal("an attempt that succeeded should give its place back")
	}
	if attempt, _, _ := accounts.Begin("k"); attempt != nil {
		t.Error("an attempt that succeeded shouldn't clear the failures")
	}
}

// A sweep keeps an account with an attempt in progress, which would otherwise
// lose its place.
func TestAccountLimiterSweepKeepsAttemptsInProgress(t *testing.T) {
	accounts := NewAccountLimiter(1, time.Minute)
	now := fakeClock(accounts.limiter)
	attempt, _, _ := accounts.Begin("k")

	*now = now.Add(2 * time.Minute)
	if other, _, _ := accounts.Begin("k"); other != nil {
		t.Error("a sweep let a second attempt through")
	}
	attempt.Failed()
}

func TestAccountLimiterOff(t *testing.T) {
	accounts := NewAccountLimiter(0, time.Minute)
	for i := 0; i < 20; i++ {
		if !fail(accounts, "k") {
			t.Fatal("a limit of 0 should never lock")
		}
	}
}

// The per-IP limits in front of the login already refuse new clients when
// full; this one, which far fewer clients can fill with made-up addresses,
// lets new accounts through uncounted instead, and logs it.
func TestAccountLimiterLetsUntrackedAccountsThroughWhenFull(t *testing.T) {
	ensureLogger()
	hook := test.NewLocal(logger.Log)
	t.Cleanup(hook.Reset)
	accounts := NewAccountLimiter(1, time.Minute)
	now := fakeClock(accounts.limiter)
	for i := 0; i < maxTrackedClients; i++ {
		accounts.limiter.clients[strconv.Itoa(i)] = &rateLimitClient{hits: []time.Time{*now}}
	}

	*now = now.Add(2 * time.Second)
	if !fail(accounts, "new") || !fail(accounts, "new") {
		t.Error("an account the limiter can't count should be let through while it's full")
	}
	if fail(accounts, "0") {
		t.Error("a tracked account should keep its lock while the limiter is full")
	}
	if len(accounts.limiter.clients) != maxTrackedClients {
		t.Errorf("tracking %d accounts, want %d", len(accounts.limiter.clients), maxTrackedClients)
	}
	if entry := hook.LastEntry(); entry == nil || !strings.Contains(entry.Message, "letting new ones through untracked") {
		t.Errorf("last log entry = %v, want a warning that new accounts go untracked", entry)
	}
}

func TestRefuseLockedAccountAnswersLikeRateLimitAPI(t *testing.T) {
	ctx, locked := rateLimitTestRecorder()
	RefuseLockedAccount(ctx, 90*time.Second+time.Millisecond)
	if locked.Code != 429 || locked.Header().Get("Retry-After") != "91" || !ctx.IsAborted() {
		t.Errorf("got %d, Retry-After %q, aborted %v; want 429, 91, aborted", locked.Code, locked.Header().Get("Retry-After"), ctx.IsAborted())
	}

	handler := RateLimitAPI(1, time.Minute)
	handler(rateLimitTestContext())
	limitedCtx, limited := rateLimitTestRecorder()
	handler(limitedCtx)
	if limited.Code != 429 || locked.Body.String() != limited.Body.String() {
		t.Errorf("body %q, want RateLimitAPI's %q", locked.Body.String(), limited.Body.String())
	}
}
