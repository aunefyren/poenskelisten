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
	// or client registration fail closed; the other OAuth ones, which only cap
	// abuse and sit in front of every page load, would otherwise lock new
	// visitors out of the site.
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

	client.hits = append(kept, now)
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

// oauthLimitBody is the 429 body of the /oauth/* limiters, whose clients expect
// RFC 6749-shaped errors.
var oauthLimitBody = gin.H{
	"error":             "rate_limited",
	"error_description": "Too many requests. Please try again later.",
}

// RateLimit limits requests per client IP to max within a sliding window,
// returning 429 with an OAuth-style error body. Use it on the /oauth/*
// endpoints the web client goes through on every page load: once it is full,
// it lets new clients through untracked.
func RateLimit(max int, window time.Duration) gin.HandlerFunc {
	limiter := newRateLimiter(max, window)
	limiter.letThroughWhenFull = true
	return rateLimit(limiter, oauthLimitBody)
}

// RateLimitStrict is RateLimit for /oauth/* endpoints no page load depends on:
// once it is full, it refuses new clients like RateLimitAPI does, so the limit
// holds however many addresses the requests come from.
func RateLimitStrict(max int, window time.Duration) gin.HandlerFunc {
	return rateLimit(newRateLimiter(max, window), oauthLimitBody)
}

// RateLimitAPI is RateLimit for /api routes: the 429 body carries a readable
// message under "error", since the frontend shows that field to the user as is.
func RateLimitAPI(max int, window time.Duration) gin.HandlerFunc {
	return rateLimit(newRateLimiter(max, window), gin.H{
		"error": "Too many attempts. Please wait a while and try again.",
	})
}

// Every route sharing one returned handler shares its budget, so register a
// single instance on related routes to give them a common limit.
func rateLimit(limiter *rateLimiter, body gin.H) gin.HandlerFunc {
	window := limiter.window
	return func(ctx *gin.Context) {
		key := clientKey(ctx)
		allowed, retryAfter, firstRefusal := limiter.allow(key)
		if !allowed {
			if firstRefusal {
				logger.Log.Warn("rate limit reached for " + key + " on " + ctx.Request.Method + " " + ctx.FullPath() + ", refusing its requests for up to " + window.String() + ".")
			}
			seconds := int(math.Ceil(retryAfter.Seconds()))
			if seconds < 1 {
				seconds = 1
			}
			ctx.Header("Retry-After", strconv.Itoa(seconds))
			ctx.JSON(http.StatusTooManyRequests, body)
			ctx.Abort()
			return
		}
		ctx.Next()
	}
}
