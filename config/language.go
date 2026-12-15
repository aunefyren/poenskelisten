package config

import (
	"aunefyren/poenskelisten/i18n"
	"fmt"
	"strings"
)

// ParseLanguage checks a configured default language and returns it as the
// catalog spells its tag ("DE" gives "de"). Blank means unset, which
// DefaultLanguage turns into English, and parses to "".
func ParseLanguage(tag string) (string, error) {
	if strings.TrimSpace(tag) == "" {
		return "", nil
	}
	matched, ok := i18n.Match(tag)
	if !ok {
		return "", fmt.Errorf("no translation for language %q; available: %s", tag, strings.Join(languageTags(), ", "))
	}
	return matched, nil
}

// DefaultLanguage is the language pages, e-mails and messages use for anyone
// who hasn't chosen one: poenskelisten_language, or English when it is unset
// or names a language there is no catalog for (a hand-edited config.json;
// flags are rejected at startup).
func DefaultLanguage() string {
	if tag, ok := i18n.Match(ConfigFile.PoenskelistenLanguage); ok {
		return tag
	}
	return i18n.Fallback
}

// LanguageFor is the language to address a user in, given the one saved in
// their account: that one while it is still available, otherwise the default.
func LanguageFor(preference string) string {
	if tag, ok := i18n.Match(preference); ok {
		return tag
	}
	return DefaultLanguage()
}

func languageTags() []string {
	languages := i18n.Languages()
	tags := make([]string, 0, len(languages))
	for _, language := range languages {
		tags = append(tags, language.Tag)
	}
	return tags
}
