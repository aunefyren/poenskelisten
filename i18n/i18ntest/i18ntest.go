// Package i18ntest gives tests a language other than the fallback English
// whatever catalogs the build ships. Importing it adds Tag, British English
// written in upper case: every message of en.json in capitals (each plural
// form too), its
// {placeholders} left alone, so a test can tell translated text from the
// fallback. Only tests should import it.
package i18ntest

import (
	"aunefyren/poenskelisten/i18n"
	"regexp"
	"strings"
)

// Tag is the test language's tag. No catalog in i18n/locales may use it.
const Tag = "en-GB"

// Name is the test language's name, as language pickers list it.
const Name = "English (UK)"

// placeholderPattern matches a {name} placeholder, as the i18n package
// writes them.
var placeholderPattern = regexp.MustCompile(`\{[A-Za-z][A-Za-z0-9_]*\}`)

func init() {
	english, _ := i18n.Messages(i18n.Fallback)
	messages := make(map[string]string, len(english))
	for key, message := range english {
		messages[key] = Translate(message)
	}
	if err := i18n.AddLanguage(Tag, Name, messages); err != nil {
		panic("i18ntest: " + err.Error())
	}
}

// Translate returns message as the test language writes it: in upper case,
// except for its placeholders.
func Translate(message string) string {
	var translated strings.Builder
	last := 0
	for _, match := range placeholderPattern.FindAllStringIndex(message, -1) {
		translated.WriteString(strings.ToUpper(message[last:match[0]]))
		translated.WriteString(message[match[0]:match[1]])
		last = match[1]
	}
	translated.WriteString(strings.ToUpper(message[last:]))
	return translated.String()
}
