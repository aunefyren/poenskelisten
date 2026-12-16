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

// AppDescription is the instance's description as a reader of lang sees it:
// the default one is translated, one the operator wrote is shown as written.
func AppDescription(lang string, description string) string {
	if IsDefaultAppDescription(description) {
		return i18n.T(lang, defaultAppDescription)
	}
	return description
}

// IsDefaultAppDescription reports whether description is the default one,
// which pages show translated.
func IsDefaultAppDescription(description string) bool {
	return description == defaultAppDescription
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

// RequestLanguage is the language to answer a browser in, given its language
// cookie and Accept-Language header: the cookie's language if there is a
// catalog for it, else the best match for the header, else the default.
func RequestLanguage(cookie string, acceptLanguage string) string {
	if tag, ok := i18n.Match(cookie); ok {
		return tag
	}
	if tag, ok := i18n.MatchAcceptLanguage(acceptLanguage); ok {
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
