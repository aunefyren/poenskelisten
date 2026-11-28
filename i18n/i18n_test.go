package i18n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// Every catalog in locales/ is embedded and loads under its file's name,
// with the name it gives its language.
func TestEmbeddedCatalogsLoad(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("locales", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var c catalog
		if err := json.Unmarshal(content, &c); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		want[strings.TrimSuffix(filepath.Base(file), ".json")] = strings.TrimSpace(c.Language)
	}
	if want[Fallback] != "English" {
		t.Errorf("locales/%s.json names its language %q, want English", Fallback, want[Fallback])
	}

	all := Languages()
	got := map[string]string{}
	for _, language := range all {
		got[language.Tag] = language.Name
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Languages() = %v, want the catalogs in locales/: %v", got, want)
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Tag >= all[i].Tag {
			t.Errorf("Languages() not ordered by tag: %q before %q", all[i-1].Tag, all[i].Tag)
		}
	}
}

func TestLanguagesReturnsACopy(t *testing.T) {
	first := Languages()
	first[0].Name = "changed"
	if Languages()[0].Name == "changed" {
		t.Fatal("changing the slice Languages returned changed the package's list")
	}
}

func TestLoad(t *testing.T) {
	english := &fstest.MapFile{Data: []byte(`{"language": "English", "messages": {"Hi": "Hi"}}`)}

	cases := []struct {
		name    string
		files   fstest.MapFS
		wantErr string
	}{
		{
			name: "valid",
			files: fstest.MapFS{
				"locales/en.json":    english,
				"locales/pt-BR.json": {Data: []byte(`{"language": " Português ", "messages": {"Hi": "Oi"}}`)},
				"locales/en-GB.json": {Data: []byte(`{"language": "English (UK)"}`)},
			},
		},
		{
			name:    "no fallback catalog",
			files:   fstest.MapFS{"locales/en-GB.json": {Data: []byte(`{"language": "English (UK)", "messages": {}}`)}},
			wantErr: "no catalog for the fallback language",
		},
		{
			name: "file name is not a tag",
			files: fstest.MapFS{
				"locales/en.json":         english,
				"locales/English-UK.json": {Data: []byte(`{"language": "English (UK)", "messages": {}}`)},
			},
			wantErr: "is not a language tag",
		},
		{
			name: "tags differ only in case",
			files: fstest.MapFS{
				"locales/en.json":    english,
				"locales/pt-BR.json": {Data: []byte(`{"language": "Português", "messages": {}}`)},
				"locales/pt-br.json": {Data: []byte(`{"language": "Português", "messages": {}}`)},
			},
			wantErr: "differ only in case",
		},
		{
			name: "malformed JSON",
			files: fstest.MapFS{
				"locales/en.json":    english,
				"locales/en-GB.json": {Data: []byte(`{"language": "English (UK)", "messages": {`)},
			},
			wantErr: "en-GB.json",
		},
		{
			name: "unknown field",
			files: fstest.MapFS{
				"locales/en.json":    english,
				"locales/en-GB.json": {Data: []byte(`{"language": "English (UK)", "message": {}}`)},
			},
			wantErr: "unknown field",
		},
		{
			name: "message that isn't a string",
			files: fstest.MapFS{
				"locales/en.json":    english,
				"locales/en-GB.json": {Data: []byte(`{"language": "English (UK)", "messages": {"Hi": 1}}`)},
			},
			wantErr: "en-GB.json",
		},
		{
			name: "no language name",
			files: fstest.MapFS{
				"locales/en.json":    english,
				"locales/en-GB.json": {Data: []byte(`{"language": "  ", "messages": {}}`)},
			},
			wantErr: `"language" must name the language`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			loaded, err := load(c.files)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("load() error = %v, want one containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("load() error = %v", err)
			}
			names := map[string]string{}
			for tag, c := range loaded {
				names[tag] = c.Language
			}
			wantNames := map[string]string{"en": "English", "en-GB": "English (UK)", "pt-BR": "Português"}
			if !reflect.DeepEqual(names, wantNames) {
				t.Errorf("languages = %v, want %v", names, wantNames)
			}
			if loaded["en-GB"].Messages == nil {
				t.Error("a catalog without messages loaded with a nil map")
			}
			if got := loaded["pt-BR"].Messages["Hi"]; got != "Oi" {
				t.Errorf("pt-BR message = %q, want %q", got, "Oi")
			}
		})
	}
}

func TestLoadGlobError(t *testing.T) {
	// A pattern only fails on a malformed glob, which the package never
	// passes; an empty FS just finds no catalog, English included.
	if _, err := load(fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "fallback") {
		t.Fatalf("load(empty) error = %v, want the missing fallback catalog", err)
	}
}

func TestMatch(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {Language: "English", Messages: map[string]string{}},
		"en-US": {Language: "English (US)", Messages: map[string]string{}},
		"en-GB": {Language: "English (UK)", Messages: map[string]string{}},
	})

	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"en-GB", "en-GB", true},
		{"EN-GB", "en-GB", true},
		{" en-us ", "en-US", true},
		{"en", "en", true},
		{"en-AU", "", false},
		{"no", "", false},
		{"", "", false},
		{"   ", "", false},
		{"../en", "", false},
	}
	for _, c := range cases {
		got, ok := Match(c.in)
		if got != c.want || ok != c.wantOK {
			t.Errorf("Match(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

// withCatalogs swaps in catalogs for one test, so lookups don't depend on
// which languages the build ships or what they happen to translate.
func withCatalogs(t *testing.T, replacement map[string]catalog) {
	t.Helper()
	originalCatalogs, originalLanguages, originalScripts, originalCache := catalogs, languages, messagesJSON, globalScripts
	t.Cleanup(func() {
		catalogs, languages, messagesJSON, globalScripts = originalCatalogs, originalLanguages, originalScripts, originalCache
	})
	use(replacement)
}

func TestTAndLookup(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en": {Language: "English", Messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {Language: "English (UK)", Messages: map[string]string{
			"Log in":          "Sign in",
			"Hello {name}!":   "Hi {name}!",
			"Not translated.": "",
		}},
	})

	cases := []struct {
		name    string
		lang    string
		message string
		params  []string
		want    string
	}{
		{"translated", "en-GB", "Log in", nil, "Sign in"},
		{"placeholder filled", "en-GB", "Hello {name}!", []string{"name", "Ada"}, "Hi Ada!"},
		{"missing from the catalog", "en-GB", "Groups", nil, "Groups"},
		{"empty translation", "en-GB", "Not translated.", nil, "Not translated."},
		{"unknown language", "de", "Log in", nil, "Log in"},
		{"English", "en", "Hello {name}!", []string{"name", "Bob"}, "Hello Bob!"},
		{"parameter value is not re-expanded", "en-GB", "Hello {name}!", []string{"name", "{name}"}, "Hi {name}!"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := T(c.lang, c.message, c.params...); got != c.want {
				t.Errorf("T(%q, %q, %v) = %q, want %q", c.lang, c.message, c.params, got, c.want)
			}
		})
	}

	if got := Lookup("en-GB", "Hello {name}!"); got != "Hi {name}!" {
		t.Errorf("Lookup left %q, want the placeholder unfilled", got)
	}
}

func TestHTML(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {Language: "English", Messages: map[string]string{}},
		"en-US": {Language: "English (US)", Messages: map[string]string{"Hello {name}!": "Howdy y’all, {name} & co"}},
	})

	got := HTML("en-US", "Hello {name}!", "name", "<b>Ada &amp; Bob</b>")
	if want := "Howdy y’all, <b>Ada &amp; Bob</b> &amp; co"; got != want {
		t.Errorf("HTML = %q, want %q", got, want)
	}
	if got := HTML("en", "It's {name}", "name", "<i>x</i>"); got != "It&#39;s <i>x</i>" {
		t.Errorf("HTML(en) = %q", got)
	}
}

func TestFill(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		params []string
		want   string
	}{
		{"no params", "Hello {name}", nil, "Hello {name}"},
		{"one value", "Hello {name}", []string{"name", "Ada"}, "Hello Ada"},
		{"repeated placeholder", "{a} and {a}", []string{"a", "x"}, "x and x"},
		{"several", "{a}-{b}", []string{"a", "1", "b", "2"}, "1-2"},
		{"missing value kept", "{a}-{b}", []string{"a", "1"}, "1-{b}"},
		{"odd params ignore the last", "{a}-{b}", []string{"a", "1", "b"}, "1-{b}"},
		{"not a placeholder", "{1} { a } {}", []string{"1", "x", "a", "y"}, "{1} { a } {}"},
		{"value with dollar signs", "Cost: {price}", []string{"price", "$1 ${x}"}, "Cost: $1 ${x}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Fill(c.text, c.params...); got != c.want {
				t.Errorf("Fill(%q, %v) = %q, want %q", c.text, c.params, got, c.want)
			}
		})
	}
}

func TestPlaceholders(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"No placeholders.", []string{}},
		{"{b} then {a} then {b}", []string{"a", "b"}},
		{"{appName}: {count_2}", []string{"appName", "count_2"}},
		{"{1} {} { x }", []string{}},
	}
	for _, c := range cases {
		if got := Placeholders(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Placeholders(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestN(t *testing.T) {
	if got := N("Wish claimed."); got != "Wish claimed." {
		t.Errorf("N changed its message to %q", got)
	}
}

func TestMessages(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {Language: "English", Messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {Language: "English (UK)", Messages: map[string]string{"Log in": "Sign in"}},
	})

	messages, ok := Messages("en-GB")
	if !ok || messages["Log in"] != "Sign in" {
		t.Fatalf("Messages(en-GB) = %v, %v", messages, ok)
	}
	messages["Log in"] = "changed"
	if catalogs["en-GB"].Messages["Log in"] != "Sign in" {
		t.Error("changing the map Messages returned changed the catalog")
	}

	if _, ok := Messages("de"); ok {
		t.Error("Messages(de) reported a catalog that doesn't exist")
	}
}

func TestScript(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {Language: "English", Messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {Language: "English (UK)", Messages: map[string]string{"Log in": "Sign in"}},
	})

	script, ok := Script("en-GB", "en-US")
	if !ok {
		t.Fatal("Script(en-GB) reported no catalog")
	}
	text := string(script)

	for _, want := range []string{
		`var I18N_LANGUAGE = "en-GB";`,
		`var I18N_DEFAULT_LANGUAGE = "en-US";`,
		`"tag":"en-GB","name":"English (UK)"`,
		"var I18N_MESSAGES = " + string(messagesJSON["en-GB"]) + ";",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("script lacks %s; got:\n%s", want, text)
		}
	}

	english, ok := Script("en", "en")
	if !ok || !strings.Contains(string(english), "var I18N_MESSAGES = {};") {
		t.Errorf("Script(en) should carry an empty catalog, got:\n%s", english)
	}

	for _, tag := range []string{"de", "EN-GB", "", "en-GB.js"} {
		if _, ok := Script(tag, "en"); ok {
			t.Errorf("Script(%q) served a catalog; tags must match exactly", tag)
		}
	}
}

// ScriptWithETag answers from its cache until the catalogs change, and the
// ETag is the script's own.
func TestScriptWithETag(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {Language: "English", Messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {Language: "English (UK)", Messages: map[string]string{"Log in": "Sign in"}},
	})

	script, etag, ok := ScriptWithETag("en-GB", "en")
	plain, _ := Script("en-GB", "en")
	sum := sha256.Sum256(plain)
	if !ok || !bytes.Equal(script, plain) || etag != `"`+hex.EncodeToString(sum[:16])+`"` {
		t.Fatalf("ScriptWithETag(en-GB) = %q, %q, %v; want Script's text and its hash", script, etag, ok)
	}
	if again, againTag, _ := ScriptWithETag("en-GB", "en"); &again[0] != &script[0] || againTag != etag {
		t.Error("a second call built the script again instead of using the cache")
	}
	if _, otherTag, _ := ScriptWithETag("en-GB", "en-GB"); otherTag == etag {
		t.Error("another default language got the same script")
	}
	if _, _, ok := ScriptWithETag("de", "en"); ok {
		t.Error("ScriptWithETag(de) served a catalog that doesn't exist")
	}

	if err := AddLanguage("de", "Deutsch", map[string]string{"Log in": "Anmelden"}); err != nil {
		t.Fatal(err)
	}
	if changed, changedTag, _ := ScriptWithETag("en-GB", "en"); changedTag == etag || !strings.Contains(string(changed), `"tag":"de"`) {
		t.Errorf("after AddLanguage the cached script was served: %s", changed)
	}
}

func TestAddLanguage(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {Language: "English", Messages: map[string]string{"Log in": "Log in"}},
		"pt-BR": {Language: "Português", Messages: map[string]string{"Log in": "Entrar"}},
	})

	messages := map[string]string{"Log in": "Sign in"}
	if err := AddLanguage("en-US", " English (US) ", messages); err != nil {
		t.Fatalf("AddLanguage error: %v", err)
	}
	messages["Log in"] = "changed"

	if got := T("en-US", "Log in"); got != "Sign in" {
		t.Errorf("T(en-US, Log in) = %q, want the translation as it was added", got)
	}
	if tag, ok := Match("EN-US"); !ok || tag != "en-US" {
		t.Errorf("Match(EN-US) = %q, %v after adding en-US", tag, ok)
	}
	want := []Language{{Tag: "en", Name: "English"}, {Tag: "en-US", Name: "English (US)"}, {Tag: "pt-BR", Name: "Português"}}
	if got := Languages(); !reflect.DeepEqual(got, want) {
		t.Errorf("Languages() = %v, want %v", got, want)
	}
	if script, ok := Script("en-US", "en"); !ok || !strings.Contains(string(script), `"Log in":"Sign in"`) {
		t.Errorf("Script(en-US) = %s, %v; want the added catalog", script, ok)
	}

	if err := AddLanguage("de", "Deutsch", nil); err != nil {
		t.Fatalf("AddLanguage without messages error: %v", err)
	}
	if tag, ok := Match("de"); !ok || tag != "de" {
		t.Errorf("Match(de) = %q, %v after adding de", tag, ok)
	}
	if script, ok := Script("de", "en"); !ok || !strings.Contains(string(script), "var I18N_MESSAGES = {};") {
		t.Errorf("Script(de) = %s, %v; want an empty catalog", script, ok)
	}
	if got := T("de", "Log in"); got != "Log in" {
		t.Errorf("T(de, Log in) = %q, want the English text", got)
	}

	cases := []struct {
		name    string
		tag     string
		lang    string
		wantErr string
	}{
		{"existing tag", "en-US", "English (US)", "already a catalog"},
		{"the fallback", "en", "English", "already a catalog"},
		{"tag in another case", "pt-br", "Português", "differ only in case"},
		{"not a tag", "English-US", "English (US)", "is not a language tag"},
		{"no name", "it", " ", "has no name"},
	}
	for _, c := range cases {
		if err := AddLanguage(c.tag, c.lang, nil); err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: AddLanguage(%q) error = %v, want one containing %q", c.name, c.tag, err, c.wantErr)
		}
	}
	if _, ok := Match("it"); ok {
		t.Error("a refused language was added")
	}
}

func TestMarshalForScriptEscapesMarkup(t *testing.T) {
	got := string(marshalForScript(map[string]string{"</script><b>": "a & b"}))
	for _, bad := range []string{"<", ">", "&"} {
		if strings.Contains(got, bad) {
			t.Errorf("marshalForScript left %q in %s", bad, got)
		}
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(got), &decoded); err != nil || decoded["</script><b>"] != "a & b" {
		t.Errorf("escaped output doesn't decode back: %v, %v", decoded, err)
	}
}

func TestMarshalForScriptPanicsOnUnencodableValue(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("marshalForScript didn't panic on a value JSON can't encode")
		}
	}()
	marshalForScript(make(chan int))
}

// forbiddenInTranslations are characters a translation may not contain.
// Translations are inserted into innerHTML and into attribute values,
// double-quoted or single-quoted, without escaping, so they must be inert in
// all of them: no markup, no quotes and no character references. Translators
// write the typographic apostrophe ’ instead of '.
const forbiddenInTranslations = "<>\"'`&"

// markupInMessage matches what an English message must not contain: the
// start of a tag, comment or declaration, a backtick or a template action.
// A message may still name the characters, as in "Text must not contain <,
// >, or \"."; its translations then have to put them in words.
var markupInMessage = regexp.MustCompile("<[A-Za-z/!?]|`|\\{\\{")

// checkCatalog returns every way c breaks the translation rules, given the
// English catalog. English's own catalog must map each message to itself and
// keep markup out of the messages; every other catalog may translate any
// subset of them.
func checkCatalog(tag string, c catalog, english catalog) []string {
	var problems []string
	for message, translated := range c.Messages {
		if tag == Fallback {
			if translated != message {
				problems = append(problems, "en.json must map "+quote(message)+" to itself, not "+quote(translated))
			}
			if markupInMessage.MatchString(message) {
				problems = append(problems, "message "+quote(message)+" contains markup or a template action; keep it out of the text")
			}
			if strings.TrimSpace(message) != message || strings.ContainsAny(message, "\n\t") || message == "" {
				problems = append(problems, "message "+quote(message)+" is empty, padded or spans lines")
			}
			continue
		}

		if _, ok := english.Messages[message]; !ok {
			problems = append(problems, tag+".json translates "+quote(message)+", which the code no longer uses")
			continue
		}
		if strings.TrimSpace(translated) == "" {
			problems = append(problems, tag+".json has an empty translation of "+quote(message)+"; remove it to fall back to English")
			continue
		}
		if strings.ContainsAny(translated, forbiddenInTranslations) {
			problems = append(problems, tag+".json translation of "+quote(message)+" contains one of "+forbiddenInTranslations+" (use ’ for an apostrophe)")
		}
		if !reflect.DeepEqual(Placeholders(translated), Placeholders(message)) {
			problems = append(problems, tag+".json translation of "+quote(message)+" has placeholders "+strings.Join(Placeholders(translated), ",")+", want "+strings.Join(Placeholders(message), ","))
		}
	}
	return problems
}

func quote(s string) string {
	encoded, _ := json.Marshal(s)
	return string(encoded)
}

func TestCheckCatalogFindsEachProblem(t *testing.T) {
	english := catalog{Language: "English", Messages: map[string]string{
		"Log in":          "Log in",
		"Hello {name}!":   "Hello {name}!",
		"It's a wish.":    "It's a wish.",
		"Groups and more": "Groups and more",
	}}

	cases := []struct {
		name    string
		tag     string
		c       catalog
		problem string
	}{
		{"fine", "en-GB", catalog{Messages: map[string]string{"Log in": "Sign in", "It's a wish.": "It’s a present."}}, ""},
		{"orphan", "en-GB", catalog{Messages: map[string]string{"Sign in": "Log on"}}, "no longer uses"},
		{"empty", "en-GB", catalog{Messages: map[string]string{"Log in": " "}}, "empty translation"},
		{"apostrophe", "en-US", catalog{Messages: map[string]string{"It's a wish.": "It's a present."}}, "use ’"},
		{"markup", "en-GB", catalog{Messages: map[string]string{"Log in": "<b>Sign in</b>"}}, "contains one of"},
		{"ampersand", "en-GB", catalog{Messages: map[string]string{"Groups and more": "Groups &amp; more"}}, "contains one of"},
		{"lost placeholder", "en-GB", catalog{Messages: map[string]string{"Hello {name}!": "Hi!"}}, "has placeholders"},
		{"renamed placeholder", "en-GB", catalog{Messages: map[string]string{"Hello {name}!": "Hi {username}!"}}, "has placeholders"},
		{"English not identity", "en", catalog{Messages: map[string]string{"Log in": "Sign in"}}, "to itself"},
		{"English markup", "en", catalog{Messages: map[string]string{"<b>Hi</b>": "<b>Hi</b>"}}, "markup"},
		{"English comment", "en", catalog{Messages: map[string]string{"Hi <!-- there -->": "Hi <!-- there -->"}}, "markup"},
		{"English naming characters", "en", catalog{Messages: map[string]string{`Text must not contain <, >, or ".`: `Text must not contain <, >, or ".`}}, ""},
		{"English template action", "en", catalog{Messages: map[string]string{"{{.appName}}": "{{.appName}}"}}, "markup"},
		{"English padded", "en", catalog{Messages: map[string]string{" Hi": " Hi"}}, "padded"},
		{"English multi-line", "en", catalog{Messages: map[string]string{"Hi\nthere": "Hi\nthere"}}, "spans lines"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			problems := checkCatalog(c.tag, c.c, english)
			if c.problem == "" {
				if len(problems) != 0 {
					t.Fatalf("unexpected problems: %v", problems)
				}
				return
			}
			if len(problems) != 1 || !strings.Contains(problems[0], c.problem) {
				t.Fatalf("problems = %v, want one containing %q", problems, c.problem)
			}
		})
	}
}

// TestCatalogsFollowTheRules applies the translation rules to the shipped
// catalogs. That en.json lists exactly the messages the code uses is checked
// by TestCatalogsMatchTheCode.
func TestCatalogsFollowTheRules(t *testing.T) {
	english := catalogs[Fallback]
	for _, language := range Languages() {
		for _, problem := range checkCatalog(language.Tag, catalogs[language.Tag], english) {
			t.Error(problem)
		}
	}
}

// update regenerates locales/en.json from the code: go test ./i18n -update.
// It also rewrites the other catalogs in the same layout, without changing
// what they translate.
var update = flag.Bool("update", false, "regenerate locales/en.json from the messages the code uses")

// repoRoot is where the code the catalogs translate lives, relative to this
// package's directory, where its tests run.
const repoRoot = ".."

// TestCatalogsMatchTheCode checks that en.json lists exactly the messages the
// code uses, so a message added to the code can't miss its catalog entry and
// translators never translate dead text. With -update it rewrites en.json
// instead.
func TestCatalogsMatchTheCode(t *testing.T) {
	used, problems := extractMessages(repoRoot)
	for _, problem := range problems {
		t.Error(problem)
	}
	if len(used) == 0 {
		t.Fatal("found no messages in the code; the extraction patterns no longer match it")
	}

	if *update {
		writeCatalogs(t, used)
		return
	}

	english := catalogs[Fallback].Messages
	var missing, unused []string
	for message := range used {
		if _, ok := english[message]; !ok {
			missing = append(missing, message)
		}
	}
	for message := range english {
		if !used[message] {
			unused = append(unused, message)
		}
	}
	sort.Strings(missing)
	sort.Strings(unused)
	for _, message := range missing {
		t.Errorf("en.json lacks %s, which the code uses; run go test ./i18n -update", quote(message))
	}
	for _, message := range unused {
		t.Errorf("en.json lists %s, which the code no longer uses; run go test ./i18n -update", quote(message))
	}
}

// writeCatalogs rewrites en.json to hold messages, each mapped to itself,
// and every other catalog in the same layout.
func writeCatalogs(t *testing.T, messages map[string]bool) {
	t.Helper()
	for _, language := range Languages() {
		c := catalogs[language.Tag]
		if language.Tag == Fallback {
			c.Messages = make(map[string]string, len(messages))
			for message := range messages {
				c.Messages[message] = message
			}
		}

		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(c); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join("locales", language.Tag+".json"), encoded.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// machineCode matches API "error" values that are codes for programs, like
// OAuth's "invalid_grant", rather than text for people.
var machineCode = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// templateCall matches {{t .lang "..."}} in an HTML page, and templateT any
// use of the t function there, so a call in another form is reported.
var (
	templateCall = regexp.MustCompile(`\{\{-?\s*t\s+\.lang\s+"([^"\\]*)"(\s+[^}]*)?\s*-?\}\}`)
	templateT    = regexp.MustCompile(`\{\{-?\s*t\s`)
)

// extractMessages collects every message the code passes for translation:
// t() and tPlural() literals in web/js, {{t .lang "..."}} in web/html, and in
// Go the literals passed to i18n.T, i18n.HTML and i18n.N plus the API's
// "error" and "message" texts written as gin.H literals. It also reports uses it can't
// read, since a message it misses would never be translated.
func extractMessages(root string) (map[string]bool, []string) {
	messages := map[string]bool{}
	var problems []string

	scripts, _ := filepath.Glob(filepath.Join(root, "web", "js", "*.js"))
	for _, file := range scripts {
		// i18n.js defines t() and documents it; it translates nothing itself.
		if filepath.Base(file) == "i18n.js" {
			continue
		}
		content, err := os.ReadFile(file)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		found, fileProblems := extractScriptMessages(string(content))
		for _, message := range found {
			messages[message] = true
		}
		for _, problem := range fileProblems {
			problems = append(problems, filepath.Base(file)+": "+problem)
		}
	}

	pages, _ := filepath.Glob(filepath.Join(root, "web", "html", "*.html"))
	for _, file := range pages {
		content, err := os.ReadFile(file)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		page := string(content)
		calls := templateCall.FindAllStringSubmatch(page, -1)
		for _, call := range calls {
			messages[call[1]] = true
		}
		if uses := len(templateT.FindAllString(page, -1)); uses != len(calls) {
			problems = append(problems, filepath.Base(file)+`: use {{t .lang "English text"}} with a plain literal for every translated text`)
		}
	}

	goMessages, goProblems := extractGoMessages(root)
	for _, message := range goMessages {
		messages[message] = true
	}
	problems = append(problems, goProblems...)

	for message := range messages {
		if message != strings.TrimSpace(message) || message == "" || strings.Contains(message, "\n") {
			problems = append(problems, "message "+quote(message)+" is empty, padded or spans lines")
		}
	}
	return messages, problems
}

// scriptCall finds a call of t or tPlural that isn't a method call, a
// longer name ending in t, or the function's definition.
var scriptCall = regexp.MustCompile(`(^|[^\w$.])(t|tPlural)\(`)

// extractScriptMessages reads the messages passed to t() and tPlural() in a
// script. Full-line comments are skipped, so a comment can mention t().
func extractScriptMessages(script string) ([]string, []string) {
	var messages, problems []string
	for number, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		for _, match := range scriptCall.FindAllStringSubmatchIndex(line, -1) {
			name := line[match[4]:match[5]]
			if strings.HasSuffix(strings.TrimSpace(line[:match[4]]), "function") {
				continue
			}
			rest := line[match[1]:]
			where := fmt.Sprintf("line %d: %s()", number+1, name)

			literals := 1
			if name == "tPlural" {
				literals = 2
				var ok bool
				rest, ok = skipArgument(rest)
				if !ok {
					problems = append(problems, where+" needs the count, then the two forms as literals")
					continue
				}
			}

			for i := 0; i < literals; i++ {
				message, after, ok := readLiteral(rest)
				if !ok {
					problems = append(problems, where+" must take its English text as one plain string literal, without escapes or concatenation")
					break
				}
				messages = append(messages, message)
				rest = after
				if i+1 < literals {
					rest = strings.TrimLeft(rest, " \t")
					if !strings.HasPrefix(rest, ",") {
						problems = append(problems, where+" needs both forms as literals")
						break
					}
					rest = rest[1:]
				}
			}
		}
	}
	return messages, problems
}

// readLiteral reads one quoted string literal at the start of s, after any
// spaces, and returns it with the rest of s. The literal must end the
// argument (a comma or closing parenthesis follows) and contain no backslash.
func readLiteral(s string) (string, string, bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		return "", "", false
	}
	quoteChar := s[0]
	end := strings.IndexByte(s[1:], quoteChar)
	if end < 0 {
		return "", "", false
	}
	literal := s[1 : end+1]
	if strings.ContainsRune(literal, '\\') {
		return "", "", false
	}
	rest := s[end+2:]
	next := strings.TrimLeft(rest, " \t")
	if next != "" && next[0] != ',' && next[0] != ')' {
		return "", "", false
	}
	return literal, rest, true
}

// skipArgument skips the first argument of a call, up to its comma, keeping
// track of nested brackets and strings, and returns what follows the comma.
func skipArgument(s string) (string, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return "", false
			}
			depth--
		case '"', '\'', '`':
			end := strings.IndexByte(s[i+1:], c)
			if end < 0 {
				return "", false
			}
			i += end + 1
		case ',':
			if depth == 0 {
				return s[i+1:], true
			}
		}
	}
	return "", false
}

// extractGoMessages reads the messages in the module's Go files, tests and
// directories starting with "." or "_" excepted, as the go command does.
func extractGoMessages(root string) ([]string, []string) {
	var messages, problems []string
	fileSet := token.NewFileSet()

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "web") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}

		file, err := parser.ParseFile(fileSet, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.CallExpr:
				switch {
				case (isSelector(node.Fun, "i18n", "T") || isSelector(node.Fun, "i18n", "HTML")) && len(node.Args) >= 2:
					// A variable is fine: it holds text marked where it is defined.
					if message, ok := stringLiteral(node.Args[1]); ok {
						messages = append(messages, message)
					}
				case isSelector(node.Fun, "i18n", "N") && len(node.Args) == 1:
					message, ok := stringLiteral(node.Args[0])
					if !ok {
						problems = append(problems, fileSet.Position(node.Pos()).String()+": i18n.N takes a string literal")
						break
					}
					messages = append(messages, message)
				}
			case *ast.CompositeLit:
				if !isSelector(node.Type, "gin", "H") {
					return true
				}
				for _, element := range node.Elts {
					pair, ok := element.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := stringLiteral(pair.Key)
					if !ok || (key != "error" && key != "message") {
						continue
					}
					if message, ok := stringLiteral(pair.Value); ok && !machineCode.MatchString(message) {
						messages = append(messages, message)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		problems = append(problems, err.Error())
	}
	return messages, problems
}

func isSelector(expression ast.Expr, pkg string, name string) bool {
	selector, ok := expression.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != name {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	return ok && ident.Name == pkg
}

func stringLiteral(expression ast.Expr) (string, bool) {
	literal, ok := expression.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		return "", false
	}
	return value, true
}
