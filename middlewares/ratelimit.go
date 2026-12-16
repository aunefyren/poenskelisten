package middlewares

import (
	"aunefyren/poenskelisten/logger"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// maxTrackedClients caps how many clients one limiter remembers, so requests
// from many addresses can't grow it without bound. What happens to new clients
// once it's full depends on the limiter: see rateLimiter.letThroughWhenFull.
const maxTrackedClients = 100000

// rateLimiter is a simple in-memory, per-key sliding-window limiter. State lives
// in the process, which is fine for a single-binary app.
type rateLimiter struct {
	mu      sync.Mutex
	clients map[string]*rateLimitClient
	max     int
	window  time.Duration
	// letThroughWhenFull lets new clients through untracked once the limiter
	// is full, instead of refusing them. The limiters that guard secret checks
	// fail closed; the OAuth ones, which only cap abuse and sit in front of
	// every page load, would otherwise lock new visitors out of the site.
	letThroughWhenFull bool
	lastSweep          time.Time
	// fullWarned is when the limiter last logged that it was full.
	fullWarned time.Time
	now        func() time.Time
}

type rateLimitClient struct {
	hits []time.Time
	// warned is when a refusal was last logged, so a client hammering a limit
	// is logged once per window rather than once per request.
	warned time.Time
	// pending counts the attempts reserve let through that haven't ended.
	pending int
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		clients:   make(map[string]*rateLimitClient),
		max:       max,
		window:    window,
		lastSweep: time.Now(),
		now:       time.Now,
	}
}

// allow records a hit for key and reports whether it is within the limit. When
// it is not, retryAfter is how long until the oldest hit leaves the window,
// and firstRefusal whether this is key's first refusal in a window.
func (r *rateLimiter) allow(key string) (allowed bool, retryAfter time.Duration, firstRefusal bool) {
	allowed, retryAfter, firstRefusal, _ = r.take(key, false)
	return allowed, retryAfter, firstRefusal
}

// reserve is allow for limits that count failures rather than requests: it
// counts a pending attempt instead of a hit, and refuses once hits and pending
// attempts reach the max. reserved reports whether it counted one, which end
// must then release.
func (r *rateLimiter) reserve(key string) (allowed bool, retryAfter time.Duration, firstRefusal bool, reserved bool) {
	return r.take(key, true)
}

// end releases an attempt counted by reserve, recording a hit if it failed.
func (r *rateLimiter) end(key string, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	client, ok := r.clients[key]
	if !ok || client.pending == 0 {
		return
	}
	client.pending--
	if failed {
		client.hits = append(client.hits, r.now())
	}
}

func (r *rateLimiter) take(key string, pending bool) (allowed bool, retryAfter time.Duration, firstRefusal bool, reserved bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	cutoff := now.Add(-r.window)
	if now.Sub(r.lastSweep) >= r.window {
		r.sweep(now, cutoff)
	}

	client, ok := r.clients[key]
	if !ok {
		// Sweeping a full limiter scans every client, so do it at most once
		// a second rather than on every request from a new address.
		if len(r.clients) >= maxTrackedClients && now.Sub(r.lastSweep) >= time.Second {
			r.sweep(now, cutoff)
		}
		if len(r.clients) >= maxTrackedClients {
			if now.Sub(r.fullWarned) >= r.window {
				r.fullWarned = now
				if r.letThroughWhenFull {
					logger.Log.Warn("rate limiter is tracking " + strconv.Itoa(maxTrackedClients) + " clients, letting new ones through untracked until some expire.")
				} else {
					logger.Log.Warn("rate limiter is tracking " + strconv.Itoa(maxTrackedClients) + " clients, refusing new ones until some expire.")
				}
			}
			if r.letThroughWhenFull {
				return true, 0, false, false
			}
			return false, r.window, false, false
		}
		client = &rateLimitClient{}
		r.clients[key] = client
	}

	kept := client.hits[:0]
	for _, t := range client.hits {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	client.hits = kept

	if len(kept)+client.pending >= r.max {
		firstRefusal = now.Sub(client.warned) >= r.window
		if firstRefusal {
			client.warned = now
		}
		// Refused only for attempts still pending, it may get through as
		// soon as they end.
		retryAfter = time.Second
		if len(kept) >= r.max {
			retryAfter = kept[0].Add(r.window).Sub(now)
		}
		return false, retryAfter, firstRefusal, false
	}

	if pending {
		client.pending++
		return true, 0, false, true
	}
	client.hits = append(kept, now)
	return true, 0, false, false
}

// sweep drops keys with no hit inside the window and no pending attempt.
// Without it every client IP ever seen would stay in the map for the life of
// the process. Running about once per window keeps the full scan amortized.
// Callers hold r.mu.
func (r *rateLimiter) sweep(now, cutoff time.Time) {
	r.lastSweep = now
	for key, client := range r.clients {
		if client.pending == 0 && (len(client.hits) == 0 || !client.hits[len(client.hits)-1].After(cutoff)) {
			delete(r.clients, key)
		}
	}
}

// clientKey is what a request is counted under: the client IP, or for IPv6 its
// /64, since a single home or server is usually handed a whole /64 and could
// otherwise use a fresh address per request.
func clientKey(ctx *gin.Context) string {
	address := ctx.ClientIP()
	ip := net.ParseIP(address)
	if ip == nil {
		return address
	}
	if ip.To4() != nil || ip.IsLoopback() {
		return ip.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// RateLimit limits requests per client IP to max within a sliding window,
// returning 429 with an OAuth-style error body. Use it on the /oauth/*
// endpoints, whose clients expect RFC 6749-shaped errors.
func RateLimit(max int, window time.Duration) gin.HandlerFunc {
	limiter := newRateLimiter(max, window)
	limiter.letThroughWhenFull = true
	return rateLimit(limiter, gin.H{
		"error":             "rate_limited",
		"error_description": "Too many requests. Please try again later.",
	})
}

// apiRateLimitBody is the 429 body on /api routes: a readable message under
// "error", since the frontend shows that field to the user as is.
var apiRateLimitBody = gin.H{"error": "Too many attempts. Please wait a while and try again."}

// RateLimitAPI is RateLimit for /api routes.
func RateLimitAPI(max int, window time.Duration) gin.HandlerFunc {
	return rateLimit(newRateLimiter(max, window), apiRateLimitBody)
}

// Every route sharing one returned handler shares its budget, so register a
// single instance on related routes to give them a common limit. A max of 0
// turns the limit off.
func rateLimit(limiter *rateLimiter, body gin.H) gin.HandlerFunc {
	if limiter.max <= 0 {
		return func(ctx *gin.Context) { ctx.Next() }
	}
	window := limiter.window
	return func(ctx *gin.Context) {
		key := clientKey(ctx)
		allowed, retryAfter, firstRefusal := limiter.allow(key)
		if !allowed {
			if firstRefusal {
				logger.Log.Warn("rate limit reached for " + key + " on " + ctx.Request.Method + " " + ctx.FullPath() + ", refusing its requests for up to " + window.String() + ".")
			}
			refuse(ctx, retryAfter, body)
			return
		}
		ctx.Next()
	}
}

func refuse(ctx *gin.Context, retryAfter time.Duration, body gin.H) {
	seconds := int(math.Ceil(retryAfter.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	ctx.Header("Retry-After", strconv.Itoa(seconds))
	ctx.JSON(http.StatusTooManyRequests, body)
	ctx.Abort()
}

// AccountLimiter counts failed sign-in attempts per account instead of per
// client, so guesses spread over many addresses still add up. An account that
// has used up its budget is locked until its oldest failure leaves the window:
// its attempts are refused before anything is checked, and aren't counted, so
// keeping it locked takes a full budget of failures every window. An attempt
// holds a place in the budget from Begin until it ends, so attempts sent at
// once can't all get past the lock before their failures are counted.
//
// While it's full, it lets accounts it has no room to track through
// uncounted. Each wrong password for a made-up address takes a place, so far
// fewer clients can fill it than the per-IP limits in front of it, which
// already refuse new clients when full.
type AccountLimiter struct {
	limiter *rateLimiter
}

// NewAccountLimiter allows max failures per account within window. A max of 0
// turns it off.
func NewAccountLimiter(max int, window time.Duration) *AccountLimiter {
	limiter := newRateLimiter(max, window)
	limiter.letThroughWhenFull = true
	return &AccountLimiter{limiter: limiter}
}

// AccountAttempt is an attempt on an account, holding a place in its budget
// until Failed or Done. Defer Done, so the place is released whatever happens.
type AccountAttempt struct {
	limiter  *rateLimiter
	key      string
	reserved bool
}

// Begin starts an attempt on key. It returns nil when key is locked, with for
// how long and whether this is its first refusal in a window.
func (a *AccountLimiter) Begin(key string) (attempt *AccountAttempt, retryAfter time.Duration, firstRefusal bool) {
	if a.limiter.max <= 0 {
		return &AccountAttempt{}, 0, false
	}
	allowed, retryAfter, firstRefusal, reserved := a.limiter.reserve(key)
	if !allowed {
		return nil, retryAfter, firstRefusal
	}
	return &AccountAttempt{limiter: a.limiter, key: key, reserved: reserved}, 0, false
}

// Failed ends the attempt as a failure, which counts against the account.
func (t *AccountAttempt) Failed() {
	t.end(true)
}

// Done ends the attempt without counting it, unless it already failed.
func (t *AccountAttempt) Done() {
	t.end(false)
}

func (t *AccountAttempt) end(failed bool) {
	if t.reserved {
		t.reserved = false
		t.limiter.end(t.key, failed)
	}
}

// RefuseLockedAccount answers an attempt on a locked account the way
// RateLimitAPI refuses a client, so neither tells which limit was hit.
func RefuseLockedAccount(ctx *gin.Context, retryAfter time.Duration) {
	refuse(ctx, retryAfter, apiRateLimitBody)
}
