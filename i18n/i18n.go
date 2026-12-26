// Package i18n reads the translation catalogs for what Go writes itself
// (e-mails, server-rendered pages, translated API messages). The browser
// translates with i18next (web/js/i18n.js); the catalogs are i18next v4 flat
// JSON under locales/, keyed by the English text, with plural forms as
// _one/_few/_many/_other suffixes. This is only a reader of that format, not
// a second translation engine; see docs/translations.md.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Fallback is the language every message is written in.
const Fallback = "en"

// LanguageCookie holds the interface language a browser chose. It authorizes
// nothing.
const LanguageCookie = "poenskelisten_language"

// LanguageSourceCookie, set to "account", marks a LanguageCookie that came
// from the signed-in user's account rather than a choice made in the browser.
const LanguageSourceCookie = "poenskelisten_language_from"

// namesFile names each language. It sits outside locales/, where every
// .json file is a catalog, as translation platforms expect.
const namesFile = "languages.json"

// Language is one available language: its tag and its name in itself.
type Language struct {
	Tag  string `json:"tag"`
	Name string `json:"name"`
}

type catalog struct {
	name     string
	messages map[string]string
}

//go:embed locales/*.json languages.json
var localeFiles embed.FS

var (
	catalogs  map[string]catalog
	languages []Language
	// acceptMatcher matches an Accept-Language header against languages;
	// acceptTags[i] is the catalog tag of its i-th supported language.
	acceptMatcher language.Matcher
	acceptTags    []string
)

func init() {
	loaded, err := load(localeFiles)
	if err != nil {
		panic("i18n: " + err.Error()) // the tests load the same files
	}
	use(loaded)
}

// use makes loaded the available catalogs.
func use(loaded map[string]catalog) {
	langs := make([]Language, 0, len(loaded))
	for tag, c := range loaded {
		langs = append(langs, Language{Tag: tag, Name: c.name})
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].Tag < langs[j].Tag })
	catalogs, languages = loaded, langs
	acceptMatcher, acceptTags = newAcceptMatcher(langs)
	resetScripts()
}

// newAcceptMatcher builds the matcher MatchAcceptLanguage uses. English goes
// first, since a matcher falls back to its first language; a fallback match
// is refused anyway.
func newAcceptMatcher(langs []Language) (language.Matcher, []string) {
	var supported []language.Tag
	var tags []string
	add := func(tag string) {
		parsed, err := language.Parse(tag)
		if err == nil {
			supported = append(supported, parsed)
			tags = append(tags, tag)
		}
	}
	add(Fallback)
	for _, l := range langs {
		if l.Tag != Fallback {
			add(l.Tag)
		}
	}
	return language.NewMatcher(supported), tags
}

// MatchAcceptLanguage returns the available language that best suits an
// Accept-Language header, if one suits it well: "fr-CA, en;q=0.5" gives "fr"
// when there is French. A weak match (x/text's confidence below High) or
// none gives "" and false, so the server's default applies.
func MatchAcceptLanguage(header string) (string, bool) {
	wanted, _, err := language.ParseAcceptLanguage(header)
	if err != nil || len(wanted) == 0 {
		return "", false
	}
	_, index, confidence := acceptMatcher.Match(wanted...)
	if confidence < language.High || index < 0 || index >= len(acceptTags) {
		return "", false
	}
	return acceptTags[index], true
}

var tagPattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// checkTag refuses a tag that isn't a language tag, or that differs from
// another only in case, since tags match without regard to case.
func checkTag(tag string, existing map[string]catalog) error {
	if !tagPattern.MatchString(tag) {
		return fmt.Errorf("%q is not a language tag", tag)
	}
	for other := range existing {
		if strings.EqualFold(other, tag) {
			return fmt.Errorf("catalogs %q and %q differ only in case", other, tag)
		}
	}
	return nil
}

// load reads the catalogs and the languages' names from files. The rules for
// translations themselves are enforced by the tests, not here.
func load(files fs.FS) (map[string]catalog, error) {
	names := map[string]string{}
	if err := readJSON(files, namesFile, &names); err != nil {
		return nil, err
	}
	paths, err := fs.Glob(files, "locales/*.json")
	if err != nil {
		return nil, err
	}
	loaded := map[string]catalog{}
	for _, file := range paths {
		tag := strings.TrimSuffix(path.Base(file), ".json")
		if err := checkTag(tag, loaded); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		// A catalog languages.json doesn't name yet goes by its tag, so a
		// new language never stops the server; the tests demand the name.
		name := strings.TrimSpace(names[tag])
		if name == "" {
			name = tag
		}
		var messages map[string]string
		if err := readJSON(files, file, &messages); err != nil {
			return nil, err
		}
		if messages == nil { // a file holding just null
			messages = map[string]string{}
		}
		loaded[tag] = catalog{name: name, messages: messages}
	}
	for tag := range names {
		if _, ok := loaded[tag]; !ok {
			return nil, fmt.Errorf("%s names %q, which has no catalog", namesFile, tag)
		}
	}
	if _, ok := loaded[Fallback]; !ok {
		return nil, fmt.Errorf("no catalog for the fallback language %q", Fallback)
	}
	return loaded, nil
}

func readJSON(files fs.FS, name string, into any) error {
	content, err := fs.ReadFile(files, name)
	if err == nil {
		err = json.Unmarshal(content, into)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// AddLanguage makes a language available next to the embedded ones. It is
// for tests (package i18ntest) and must be called during initialization.
func AddLanguage(tag string, name string, messages map[string]string) error {
	if _, ok := catalogs[tag]; ok {
		return fmt.Errorf("there is already a catalog for %q", tag)
	}
	if err := checkTag(tag, catalogs); err != nil {
		return err
	}
	if name = strings.TrimSpace(name); name == "" {
		return fmt.Errorf("language %q has no name", tag)
	}
	if messages = maps.Clone(messages); messages == nil {
		messages = map[string]string{}
	}
	extended := maps.Clone(catalogs)
	extended[tag] = catalog{name: name, messages: messages}
	use(extended)
	return nil
}

// Languages returns every available language, ordered by tag.
func Languages() []Language {
	return append([]Language(nil), languages...)
}

// Match returns the available tag equal to tag, ignoring case and
// surrounding space.
func Match(tag string) (string, bool) {
	tag = strings.TrimSpace(tag)
	for _, l := range languages {
		if tag != "" && strings.EqualFold(l.Tag, tag) {
			return l.Tag, true
		}
	}
	return "", false
}

// Messages returns a copy of lang's catalog.
func Messages(lang string) (map[string]string, bool) {
	c, ok := catalogs[lang]
	return maps.Clone(c.messages), ok
}

// lookup returns message translated into lang, or message itself.
func lookup(lang string, message string) string {
	if translated := catalogs[lang].messages[message]; translated != "" {
		return translated
	}
	return message
}

// T translates message (English text) into lang and fills its placeholders
// from params, name/value pairs: i18n.T(lang, "Hello {name}!", "name", n).
// It doesn't escape; the caller escapes the result for where it goes.
func T(lang string, message string, params ...string) string {
	return Fill(lookup(lang, message), params...)
}

// HTML is T for HTML built in Go: the translation is escaped, then filled
// with params, whose values must already be HTML.
func HTML(lang string, message string, params ...string) string {
	return Fill(html.EscapeString(lookup(lang, message)), params...)
}

// TPlural is T for a message that depends on a count: one is the English
// text for a count of one, other for any other count, and other is the key,
// as with tPlural in web/js/i18n.js. lang's plural rules pick the form, and
// {count} is filled in with count, after params.
func TPlural(lang string, count int, one string, other string, params ...string) string {
	return Fill(pluralLookup(lang, count, one, other), withCount(params, count)...)
}

// HTMLPlural is HTML for a message that depends on a count, as TPlural.
func HTMLPlural(lang string, count int, one string, other string, params ...string) string {
	return Fill(html.EscapeString(pluralLookup(lang, count, one, other)), withCount(params, count)...)
}

// pluralLookup returns the form of the plural message other that lang uses
// for count, as i18next picks it: lang's form for count's category, or its
// "other" form, or else English's.
func pluralLookup(lang string, count int, one string, other string) string {
	messages := catalogs[lang].messages
	if translated := messages[other+"_"+PluralCategory(lang, count)]; translated != "" {
		return translated
	}
	if translated := messages[other+"_other"]; translated != "" {
		return translated
	}
	if PluralCategory(Fallback, count) == "one" {
		return one
	}
	return other
}

// withCount appends count to params, so it fills {count} even should params
// name one too.
func withCount(params []string, count int) []string {
	return append(append([]string(nil), params...), "count", strconv.Itoa(count))
}

var pluralCategories = map[plural.Form]string{
	plural.Other: "other", plural.Zero: "zero", plural.One: "one",
	plural.Two: "two", plural.Few: "few", plural.Many: "many",
}

// PluralCategory returns count's CLDR plural category in lang ("one",
// "few", "other"...), the catalog key's suffix, as Intl.PluralRules does.
func PluralCategory(lang string, count int) string {
	tag, err := language.Parse(lang)
	if err != nil {
		tag = language.English
	}
	if count < 0 {
		count = -count
	}
	return pluralCategories[plural.Cardinal.MatchPlural(tag, count, 0, 0, 0, 0)]
}

// rightToLeftScripts are the scripts written right to left (ISO 15924).
var rightToLeftScripts = map[string]bool{
	"Adlm": true, "Arab": true, "Hebr": true, "Mand": true, "Nkoo": true,
	"Rohg": true, "Samr": true, "Syrc": true, "Thaa": true, "Yezi": true,
}

// Direction returns "rtl" for a language written right to left, from the
// script its tag names or, failing that, the script it is most likely written
// in ("ar" and "fa" are Arabic script, "az-Arab" too, "az" isn't), and "ltr"
// for any other tag, an unknown one included. Pages set it as <html dir>.
func Direction(lang string) string {
	tag, err := language.Parse(lang)
	if err != nil {
		return "ltr"
	}
	script, confidence := tag.Script()
	if confidence != language.No && rightToLeftScripts[script.String()] {
		return "rtl"
	}
	return "ltr"
}

var placeholderPattern = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]*)\}`)

// Fill replaces each {name} in text with its value from params, name/value
// pairs. A placeholder without a value is left as it is, so it shows.
func Fill(text string, params ...string) string {
	if len(params) < 2 {
		return text
	}
	values := map[string]string{}
	for i := 0; i+1 < len(params); i += 2 {
		values[params[i]] = params[i+1]
	}
	return placeholderPattern.ReplaceAllStringFunc(text, func(p string) string {
		if value, ok := values[p[1:len(p)-1]]; ok {
			return value
		}
		return p
	})
}

// N marks message as text to translate later (an API message held in a
// variable, say) and returns it unchanged. The catalog test collects it.
func N(message string) string {
	return message
}
