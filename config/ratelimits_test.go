package config

import (
	"aunefyren/poenskelisten/models"
	"strings"
	"testing"
	"time"
)

func TestParseRateLimit(t *testing.T) {
	cases := []struct {
		raw     string
		want    RateLimit
		wantErr bool
	}{
		{"20/15m", RateLimit{20, 15 * time.Minute}, false},
		{" 3 / 1h ", RateLimit{3, time.Hour}, false},
		{"1/1s", RateLimit{1, time.Second}, false},
		{"off", RateLimit{}, false},
		{"OFF", RateLimit{}, false},
		{"", RateLimit{}, true},
		{"20", RateLimit{}, true},
		{"0/15m", RateLimit{}, true},
		{"-1/15m", RateLimit{}, true},
		{"x/15m", RateLimit{}, true},
		{"20/15", RateLimit{}, true},
		{"20/500ms", RateLimit{}, true},
		{"20/-1m", RateLimit{}, true},
	}
	for _, c := range cases {
		got, err := ParseRateLimit(c.raw)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("ParseRateLimit(%q) = %+v, %v; want %+v, error %v", c.raw, got, err, c.want, c.wantErr)
		}
	}
}

func TestRateLimitDefaults(t *testing.T) {
	want := map[string]RateLimit{
		"rate_limit_login":     {20, 15 * time.Minute},
		"rate_limit_mfa":       {10, 15 * time.Minute},
		"rate_limit_reset":     {5, 15 * time.Minute},
		"rate_limit_authorize": {60, time.Minute},
		"rate_limit_token":     {120, time.Minute},
		"rate_limit_register":  {10, time.Hour},
		"rate_limit_account":   {10, 15 * time.Minute},
	}
	if len(RateLimitSettings) != len(want) {
		t.Fatalf("%d rate limit settings, want %d", len(RateLimitSettings), len(want))
	}
	for _, setting := range RateLimitSettings {
		if got := setting.Get(models.ConfigStruct{}); got != want[setting.Key] {
			t.Errorf("%s default = %+v, want %+v", setting.Key, got, want[setting.Key])
		}
	}
}

func TestRateLimitSettingGet(t *testing.T) {
	configFile := models.ConfigStruct{RateLimitLogin: "3/1m", RateLimitMFA: "off", RateLimitReset: "bogus"}

	if got := LoginRateLimit.Get(configFile); got != (RateLimit{3, time.Minute}) {
		t.Errorf("configured limit = %+v, want 3/1m", got)
	}
	if got := MFARateLimit.Get(configFile); got != (RateLimit{}) {
		t.Errorf("limit set to off = %+v, want none", got)
	}
	if got := ResetRateLimit.Get(configFile); got != (RateLimit{5, 15 * time.Minute}) {
		t.Errorf("invalid limit = %+v, want the default", got)
	}
}

func TestValidateRateLimits(t *testing.T) {
	if err := ValidateRateLimits(models.ConfigStruct{RateLimitLogin: "30/15m", RateLimitToken: "off"}); err != nil {
		t.Errorf("valid limits refused: %v", err)
	}
	err := ValidateRateLimits(models.ConfigStruct{RateLimitRegister: "10 per hour"})
	if err == nil || !strings.Contains(err.Error(), "rate_limit_register") {
		t.Errorf("ValidateRateLimits error = %v, want one naming rate_limit_register", err)
	}
}
