package config

import (
	_ "aunefyren/poenskelisten/i18n/i18ntest" // adds the test language en-GB
	"strings"
	"testing"
)

func TestParseLanguage(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"  ", "", false},
		{"en", "en", false},
		{"EN-GB", "en-GB", false},
		{" en-GB ", "en-GB", false},
		{"en-US", "", true},
		{"klingon", "", true},
	}
	for _, c := range cases {
		got, err := ParseLanguage(c.in)
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("ParseLanguage(%q) = %q, %v; want %q, error %v", c.in, got, err, c.want, c.wantErr)
		}
	}

	_, err := ParseLanguage("klingon")
	if err == nil || !strings.Contains(err.Error(), "available: ") || !strings.Contains(err.Error(), "en, en-GB") {
		t.Errorf("error %v should list the available languages", err)
	}
}

func TestDefaultLanguage(t *testing.T) {
	original := ConfigFile.PoenskelistenLanguage
	t.Cleanup(func() { ConfigFile.PoenskelistenLanguage = original })

	cases := []struct {
		configured string
		want       string
	}{
		{"", "en"},
		{"en-GB", "en-GB"},
		{"EN-GB", "en-GB"},
		{"klingon", "en"},
	}
	for _, c := range cases {
		ConfigFile.PoenskelistenLanguage = c.configured
		if got := DefaultLanguage(); got != c.want {
			t.Errorf("DefaultLanguage() with %q configured = %q, want %q", c.configured, got, c.want)
		}
	}
}

func TestLanguageFor(t *testing.T) {
	original := ConfigFile.PoenskelistenLanguage
	t.Cleanup(func() { ConfigFile.PoenskelistenLanguage = original })

	cases := []struct {
		configured string
		preference string
		want       string
	}{
		{"en-GB", "", "en-GB"},
		{"en-GB", "EN", "en"},
		{"", "EN-GB", "en-GB"},
		{"en-GB", "removed-language", "en-GB"},
	}
	for _, c := range cases {
		ConfigFile.PoenskelistenLanguage = c.configured
		if got := LanguageFor(c.preference); got != c.want {
			t.Errorf("LanguageFor(%q) with %q configured = %q, want %q", c.preference, c.configured, got, c.want)
		}
	}
}

func TestRequestLanguage(t *testing.T) {
	original := ConfigFile.PoenskelistenLanguage
	t.Cleanup(func() { ConfigFile.PoenskelistenLanguage = original })

	cases := []struct {
		name, configured, cookie, accept, want string
	}{
		{"nothing", "", "", "", "en"},
		{"default", "en-GB", "", "", "en-GB"},
		{"cookie", "", "en-GB", "", "en-GB"},
		{"cookie over Accept-Language", "", "en", "en-GB", "en"},
		{"Accept-Language over the default", "en-GB", "", "en", "en"},
		{"cookie without a catalog", "", "de", "en-GB", "en-GB"},
		{"Accept-Language without a catalog", "en-GB", "", "de", "en-GB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ConfigFile.PoenskelistenLanguage = c.configured
			if got := RequestLanguage(c.cookie, c.accept); got != c.want {
				t.Errorf("RequestLanguage(%q, %q) = %q, want %q", c.cookie, c.accept, got, c.want)
			}
		})
	}
}

// The default description is translated; one the operator wrote isn't, even
// when it is the text of another message.
func TestAppDescription(t *testing.T) {
	cases := []struct {
		lang, description, want string
	}{
		{"en", defaultAppDescription, "Share wishlists in a meaningful way."},
		{"en-GB", defaultAppDescription, "SHARE WISHLISTS IN A MEANINGFUL WAY."},
		{"en-GB", "Our family's wishlists", "Our family's wishlists"},
		{"en-GB", "Log in", "Log in"},
	}
	for _, c := range cases {
		if got := AppDescription(c.lang, c.description); got != c.want {
			t.Errorf("AppDescription(%q, %q) = %q, want %q", c.lang, c.description, got, c.want)
		}
	}
	if !IsDefaultAppDescription(defaultAppDescription) || IsDefaultAppDescription("Log in") {
		t.Error("IsDefaultAppDescription should hold for the default description only")
	}
}
