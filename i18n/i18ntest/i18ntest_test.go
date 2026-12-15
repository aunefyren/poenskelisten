package i18ntest

import (
	"aunefyren/poenskelisten/i18n"
	"testing"
)

func TestTranslate(t *testing.T) {
	cases := []struct {
		message string
		want    string
	}{
		{"Log in", "LOG IN"},
		{"Hello {name}!", "HELLO {name}!"},
		{"{count} wishes for {appName}", "{count} WISHES FOR {appName}"},
		{"{ not a placeholder }", "{ NOT A PLACEHOLDER }"},
		{"Can't log in", "CAN'T LOG IN"},
		{"", ""},
	}
	for _, c := range cases {
		if got := Translate(c.message); got != c.want {
			t.Errorf("Translate(%q) = %q, want %q", c.message, got, c.want)
		}
	}
}

// Importing the package makes the test language available, with every
// message the code uses.
func TestTheLanguageIsAvailable(t *testing.T) {
	if tag, ok := i18n.Match("EN-GB"); !ok || tag != Tag {
		t.Fatalf("Match(EN-GB) = %q, %v; want the test language", tag, ok)
	}

	found := false
	for _, language := range i18n.Languages() {
		if language.Tag == Tag {
			found = language.Name == Name
		}
	}
	if !found {
		t.Errorf("Languages() lacks %s named %q", Tag, Name)
	}

	english, _ := i18n.Messages(i18n.Fallback)
	translated, ok := i18n.Messages(Tag)
	if !ok || len(translated) != len(english) {
		t.Fatalf("the test language has %d messages, en.json %d", len(translated), len(english))
	}
	if got := i18n.T(Tag, "Log in"); got != "LOG IN" {
		t.Errorf("T(en-GB, Log in) = %q, want LOG IN", got)
	}
}
