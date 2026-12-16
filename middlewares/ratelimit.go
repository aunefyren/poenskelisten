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
	return r.check(key, true)
}

// check is allow, but only records the hit when record is set.
func (r *rateLimiter) check(key string, record bool) (allowed bool, retryAfter time.Duration, firstRefusal bool) {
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
				return true, 0, false
			}
			return false, r.window, false
		}
		if !record {
			return true, 0, false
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

	if len(kept) >= r.max {
		firstRefusal = now.Sub(client.warned) >= r.window
		if firstRefusal {
			client.warned = now
		}
		return false, kept[0].Add(r.window).Sub(now), firstRefusal
	}

	if record {
		client.hits = append(kept, now)
	}
	return true, 0, false
}

// sweep drops keys with no hit inside the window. Without it every client IP
// ever seen would stay in the map for the life of the process. Running about
// once per window keeps the full scan amortized. Callers hold r.mu.
func (r *rateLimiter) sweep(now, cutoff time.Time) {
	r.lastSweep = now
	for key, client := range r.clients {
		if len(client.hits) == 0 || !client.hits[len(client.hits)-1].After(cutoff) {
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
// keeping it locked takes a full budget of failures every window. Like
// RateLimitAPI, it refuses accounts it has no room to track while it's full.
type AccountLimiter struct {
	limiter *rateLimiter
}

// NewAccountLimiter allows max failures per account within window. A max of 0
// turns it off.
func NewAccountLimiter(max int, window time.Duration) *AccountLimiter {
	return &AccountLimiter{limiter: newRateLimiter(max, window)}
}

// Locked reports whether key's attempts are refused for now, for how long, and
// whether this is its first refusal in a window.
func (a *AccountLimiter) Locked(key string) (locked bool, retryAfter time.Duration, firstRefusal bool) {
	if a.limiter.max <= 0 {
		return false, 0, false
	}
	allowed, retryAfter, firstRefusal := a.limiter.check(key, false)
	return !allowed, retryAfter, firstRefusal
}

// Failed counts a failed attempt for key.
func (a *AccountLimiter) Failed(key string) {
	if a.limiter.max > 0 {
		a.limiter.allow(key)
	}
}

// RefuseLockedAccount answers an attempt on a locked account the way
// RateLimitAPI refuses a client, so neither tells which limit was hit.
func RefuseLockedAccount(ctx *gin.Context, retryAfter time.Duration) {
	refuse(ctx, retryAfter, apiRateLimitBody)
}
