// Package i18n translates the interface. Each language is one JSON catalog
// under locales/, embedded in the binary, mapping English source text to its
// translation:
//
//	{"language": "Deutsch", "messages": {"Log in": "Anmelden"}}
//
// The English text is the key. Code keeps readable English strings (t("Log
// in") in web/js, i18n.T(lang, "Log in") in Go), English needs no lookup, and
// a message a catalog lacks falls back to its English text, so a catalog may
// be partial. locales/en.json lists every message the code uses; it is
// generated from the code with `go test ./i18n -update`, checked against it
// by TestCatalogsMatchTheCode, and is the file translators start from.
// Placeholders are written {name}.
//
// The API's error and success messages are English text as well, and the
// frontend translates them against the same catalogs (translateAPIMessage in
// web/js/i18n.js). Messages Go code doesn't pass to T where they are written
// are marked with N, so the catalog test still finds them.
//
// The package is a leaf: config and the HTTP layer decide which language
// applies and pass its tag in.
package i18n

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Fallback is the language every message is written in, and the one used
// when nothing else applies.
const Fallback = "en"

// LanguageCookie holds the interface language a browser chose. It is read
// when a page is rendered, before anything says who the visitor is, so it
// carries the browser's choice; once a signed-in user is known, the frontend
// brings it in line with the language saved in their account
// (applyUserLanguage in web/js/i18n.js). It authorizes nothing.
const LanguageCookie = "poenskelisten_language"

// Language is one available language.
type Language struct {
	// Tag is the BCP 47 tag the catalog is named after, e.g. "de".
	Tag string `json:"tag"`
	// Name is the language's name in itself, e.g. "Deutsch", which is
	// what a speaker looks for in a language picker.
	Name string `json:"name"`
}

type catalog struct {
	Language string            `json:"language"`
	Messages map[string]string `json:"messages"`
}

//go:embed locales/*.json
var localeFiles embed.FS

var (
	catalogs  map[string]catalog
	languages []Language
	// messagesJSON is each catalog's messages as a JSON object, built once
	// for Script. English has none: its messages are their own keys.
	messagesJSON map[string][]byte
	// globalScripts caches ScriptWithETag's answers by language and default
	// language. use replaces it, so a change of catalogs empties it.
	globalScripts *sync.Map
)

func init() {
	loaded, err := load(localeFiles)
	if err != nil {
		// The catalogs are fixed at build time and the tests load them, so
		// this only happens to a build whose tests didn't run.
		panic("i18n: " + err.Error())
	}
	use(loaded)
}

// use makes loaded the available catalogs, and derives from them the
// language list and the messages Script serves.
func use(loaded map[string]catalog) {
	langs := make([]Language, 0, len(loaded))
	scripts := make(map[string][]byte, len(loaded))
	for tag, c := range loaded {
		langs = append(langs, Language{Tag: tag, Name: c.Language})
		messages := c.Messages
		if tag == Fallback {
			messages = map[string]string{}
		}
		scripts[tag] = marshalForScript(messages)
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].Tag < langs[j].Tag })
	catalogs, languages, messagesJSON = loaded, langs, scripts
	globalScripts = &sync.Map{}
}

// tagPattern accepts the tags catalogs are named after: a language subtag,
// optionally followed by region or script subtags ("de", "pt-BR").
var tagPattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// checkTag reports whether tag can name a catalog next to those in
// existing: it must be a language tag, and not differ from another only in
// case, since tags are matched without regard to case.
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

// load reads every catalog in files. It checks what the program relies on;
// the rules for translations (no orphans, matching placeholders, no markup)
// are enforced by the tests instead, so a catalog that breaks one of them
// still loads.
func load(files fs.FS) (map[string]catalog, error) {
	names, err := fs.Glob(files, "locales/*.json")
	if err != nil {
		return nil, err
	}

	loaded := make(map[string]catalog, len(names))
	for _, name := range names {
		tag := strings.TrimSuffix(path.Base(name), ".json")
		if err := checkTag(tag, loaded); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		content, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		var c catalog
		decoder := json.NewDecoder(bytes.NewReader(content))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&c); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		c.Language = strings.TrimSpace(c.Language)
		if c.Language == "" {
			return nil, fmt.Errorf("%s: \"language\" must name the language", name)
		}
		if c.Messages == nil {
			c.Messages = map[string]string{}
		}

		loaded[tag] = c
	}

	if _, ok := loaded[Fallback]; !ok {
		return nil, fmt.Errorf("no catalog for the fallback language %q", Fallback)
	}
	return loaded, nil
}

// AddLanguage makes a language available next to the embedded catalogs,
// with messages mapping English source text to its translation. It is for
// tests, which need a language other than English whatever catalogs the
// build ships: package i18ntest adds one to the tests that import it. It
// isn't safe to call while anything translates, so call it during
// initialization.
func AddLanguage(tag string, name string, messages map[string]string) error {
	if _, ok := catalogs[tag]; ok {
		return fmt.Errorf("there is already a catalog for %q", tag)
	}
	if err := checkTag(tag, catalogs); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("language %q has no name", tag)
	}

	copied := maps.Clone(messages)
	if copied == nil {
		copied = map[string]string{}
	}
	extended := maps.Clone(catalogs)
	extended[tag] = catalog{Language: name, Messages: copied}
	use(extended)
	return nil
}

// Languages returns every available language, ordered by tag.
func Languages() []Language {
	return append([]Language(nil), languages...)
}

// Match returns the available language tag equal to tag, ignoring case and
// surrounding space, and whether there is one. "DE" matches "de"; "de-AT"
// matches nothing unless a catalog has that exact tag.
func Match(tag string) (string, bool) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return "", false
	}
	for _, language := range languages {
		if strings.EqualFold(language.Tag, tag) {
			return language.Tag, true
		}
	}
	return "", false
}

// T translates message, English source text, into the language tagged lang
// and fills its placeholders from params, given as name, value pairs:
//
//	i18n.T(lang, "Hello {name}!", "name", user.FirstName)
//
// A message the catalog lacks, or an unknown lang, gives the English text.
// T does no escaping; the caller escapes the result for where it goes.
func T(lang string, message string, params ...string) string {
	return Fill(Lookup(lang, message), params...)
}

// HTML translates message for an HTML document built in Go (an e-mail, a
// page the server renders by hand): the translation is escaped, then its
// placeholders are filled from params, whose values must already be HTML,
// such as an escaped name in <b> tags or a link.
func HTML(lang string, message string, params ...string) string {
	return Fill(html.EscapeString(Lookup(lang, message)), params...)
}

// Lookup returns message translated into lang without filling placeholders,
// or message itself when the catalog doesn't have it. It is for callers that
// must escape the text before inserting parameters that are already escaped.
func Lookup(lang string, message string) string {
	if c, ok := catalogs[lang]; ok {
		if translated, ok := c.Messages[message]; ok && translated != "" {
			return translated
		}
	}
	return message
}

// placeholderPattern matches a {name} placeholder.
var placeholderPattern = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]*)\}`)

// Fill replaces each {name} in text with its value from params, name, value
// pairs. A placeholder without a value is left as it is, so a missing
// parameter shows up instead of vanishing.
func Fill(text string, params ...string) string {
	if len(params) < 2 {
		return text
	}
	values := make(map[string]string, len(params)/2)
	for i := 0; i+1 < len(params); i += 2 {
		values[params[i]] = params[i+1]
	}
	return placeholderPattern.ReplaceAllStringFunc(text, func(placeholder string) string {
		if value, ok := values[placeholder[1:len(placeholder)-1]]; ok {
			return value
		}
		return placeholder
	})
}

// Placeholders returns the names of the placeholders in text, sorted and
// without duplicates.
func Placeholders(text string) []string {
	seen := map[string]bool{}
	names := []string{}
	for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		if !seen[match[1]] {
			seen[match[1]] = true
			names = append(names, match[1])
		}
	}
	sort.Strings(names)
	return names
}

// N marks message as text to translate where it is defined, and returns it
// unchanged. It is for messages that are translated later, wherever they end
// up: an API message held in a variable, a description a page translates when
// it renders it. The catalog test collects the literals passed to N.
func N(message string) string {
	return message
}

// Messages returns a copy of the catalog for lang, English source text to
// translation, and whether lang has one.
func Messages(lang string) (map[string]string, bool) {
	c, ok := catalogs[lang]
	if !ok {
		return nil, false
	}
	messages := make(map[string]string, len(c.Messages))
	for key, value := range c.Messages {
		messages[key] = value
	}
	return messages, true
}

// Script returns the JavaScript a page loads before web/js/i18n.js, defining
// the language the page is in, the available languages and the server's
// default, and the catalog for lang. It reports false for a tag without a
// catalog; tags match exactly, since the result is served from a URL that
// names one.
func Script(lang string, defaultLang string) ([]byte, bool) {
	messages, ok := messagesJSON[lang]
	if !ok {
		return nil, false
	}

	var script bytes.Buffer
	script.WriteString("// Generated from the i18n catalogs; see web/js/i18n.js.\n")
	script.WriteString("var I18N_LANGUAGE = ")
	script.Write(marshalForScript(lang))
	script.WriteString(";\nvar I18N_DEFAULT_LANGUAGE = ")
	script.Write(marshalForScript(defaultLang))
	script.WriteString(";\nvar I18N_LANGUAGES = ")
	script.Write(marshalForScript(languages))
	script.WriteString(";\nvar I18N_MESSAGES = ")
	script.Write(messages)
	script.WriteString(";\n")
	return script.Bytes(), true
}

// cachedScript is a script ScriptWithETag built, with its ETag.
type cachedScript struct {
	script []byte
	etag   string
}

// ScriptWithETag is Script with a strong ETag for it (a quoted hash of its
// text), both built once per language and default language: every page load
// asks for the script again, if only to revalidate it.
func ScriptWithETag(lang string, defaultLang string) ([]byte, string, bool) {
	cache := globalScripts
	key := lang + "\x00" + defaultLang
	if cached, ok := cache.Load(key); ok {
		entry := cached.(cachedScript)
		return entry.script, entry.etag, true
	}
	script, ok := Script(lang, defaultLang)
	if !ok {
		return nil, "", false
	}
	sum := sha256.Sum256(script)
	entry := cachedScript{script: script, etag: `"` + hex.EncodeToString(sum[:16]) + `"`}
	cache.Store(key, entry)
	return entry.script, entry.etag, true
}

// marshalForScript encodes value as JSON, which is also a JavaScript
// expression. encoding/json escapes <, > and & as < and the like, so the
// text can't close a script element or start markup however it is used.
func marshalForScript(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		// Strings, string maps and Language slices always encode.
		panic("i18n: " + err.Error())
	}
	return encoded
}
