package config

import (
	"aunefyren/poenskelisten/models"
	"errors"
	"strconv"
	"strings"
	"time"
)

// RateLimit is a budget of Max requests per Window for each client. A zero
// Max turns the limit off.
type RateLimit struct {
	Max    int
	Window time.Duration
}

// RateLimitSetting is one configurable limit. An empty value in config.json
// means the default, which keeps following the default if it ever changes
// rather than freezing today's value.
type RateLimitSetting struct {
	Key     string // in config.json
	Flag    string // also the environment variable
	Default string
	Usage   string
	field   func(*models.ConfigStruct) *string
}

var (
	LoginRateLimit = RateLimitSetting{"rate_limit_login", "ratelimitlogin", "20/15m",
		"Requests per client IP to login, registration, e-mail verification, the reset code checks and the account update",
		func(c *models.ConfigStruct) *string { return &c.RateLimitLogin }}
	MFARateLimit = RateLimitSetting{"rate_limit_mfa", "ratelimitmfa", "10/15m",
		"Requests per client IP to the MFA code checks",
		func(c *models.ConfigStruct) *string { return &c.RateLimitMFA }}
	ResetRateLimit = RateLimitSetting{"rate_limit_reset", "ratelimitreset", "5/15m",
		"Requests per client IP for password resets and verification e-mails",
		func(c *models.ConfigStruct) *string { return &c.RateLimitReset }}
	AuthorizeRateLimit = RateLimitSetting{"rate_limit_authorize", "ratelimitauthorize", "60/1m",
		"Requests per client IP to /oauth/authorize and /oauth/consent",
		func(c *models.ConfigStruct) *string { return &c.RateLimitAuthorize }}
	TokenRateLimit = RateLimitSetting{"rate_limit_token", "ratelimittoken", "120/1m",
		"Requests per client IP to /oauth/token and /oauth/revoke",
		func(c *models.ConfigStruct) *string { return &c.RateLimitToken }}
	RegisterRateLimit = RateLimitSetting{"rate_limit_register", "ratelimitregister", "10/1h",
		"Requests per client IP to register OAuth clients",
		func(c *models.ConfigStruct) *string { return &c.RateLimitRegister }}
	AccountRateLimit = RateLimitSetting{"rate_limit_account", "ratelimitaccount", "10/15m",
		"Wrong passwords and MFA codes per account, from any client IP, before its sign-in is locked",
		func(c *models.ConfigStruct) *string { return &c.RateLimitAccount }}

	RateLimitSettings = []RateLimitSetting{LoginRateLimit, MFARateLimit, ResetRateLimit, AuthorizeRateLimit, TokenRateLimit, RegisterRateLimit, AccountRateLimit}
)

// Value is where configFile stores this setting.
func (s RateLimitSetting) Value(configFile *models.ConfigStruct) *string {
	return s.field(configFile)
}

// Get is the limit configured in configFile, or the default when it's unset.
// Invalid values stop startup (ValidateRateLimits), so the fallback for them
// only matters to code that skips that check.
func (s RateLimitSetting) Get(configFile models.ConfigStruct) RateLimit {
	if value := *s.Value(&configFile); strings.TrimSpace(value) != "" {
		if limit, err := ParseRateLimit(value); err == nil {
			return limit
		}
	}
	limit, _ := ParseRateLimit(s.Default)
	return limit
}

// ParseRateLimit reads a limit written as "<requests>/<duration>", such as
// "20/15m" or "10/1h", or "off".
func ParseRateLimit(raw string) (RateLimit, error) {
	value := strings.TrimSpace(raw)
	if strings.EqualFold(value, "off") {
		return RateLimit{}, nil
	}
	count, duration, found := strings.Cut(value, "/")
	max, err := strconv.Atoi(strings.TrimSpace(count))
	if !found || err != nil || max < 1 {
		return RateLimit{}, errors.New("'" + raw + "' must be a number of requests of at least 1 and a duration, like 20/15m, or off")
	}
	window, err := time.ParseDuration(strings.TrimSpace(duration))
	if err != nil || window < time.Second {
		return RateLimit{}, errors.New("'" + raw + "' must end with a duration of at least 1s, like 30s, 15m or 1h")
	}
	return RateLimit{Max: max, Window: window}, nil
}

// ValidateRateLimits reports the first configured limit that can't be read,
// named after its config.json key.
func ValidateRateLimits(configFile models.ConfigStruct) error {
	for _, setting := range RateLimitSettings {
		value := *setting.Value(&configFile)
		if strings.TrimSpace(value) == "" {
			continue
		}
		if _, err := ParseRateLimit(value); err != nil {
			return errors.New(setting.Key + ": " + err.Error())
		}
	}
	return nil
}
