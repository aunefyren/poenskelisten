package i18n

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"net/http/httptest"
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
// with the name languages.json gives its language. A catalog languages.json
// doesn't name still loads, under its tag, so this test is what demands the
// name: a pull request adding a language without one fails here.
func TestEmbeddedCatalogsLoad(t *testing.T) {
	content, err := os.ReadFile(namesFile)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	if err := json.Unmarshal(content, &want); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join("locales", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		tag := strings.TrimSuffix(filepath.Base(file), ".json")
		if strings.TrimSpace(want[tag]) == "" {
			t.Errorf("%s has no name in i18n/%s: add the language's name in itself there, e.g. %q: \"Deutsch\"", file, namesFile, tag)
		}
	}
	if len(files) != len(want) {
		t.Errorf("locales/ holds %d catalogs, %s names %d languages", len(files), namesFile, len(want))
	}
	if want[Fallback] != "English" {
		t.Errorf("%s names %s %q, want English", namesFile, Fallback, want[Fallback])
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
	names := func(json string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(json)} }
	english := &fstest.MapFile{Data: []byte(`{"Hi": "Hi"}`)}

	cases := []struct {
		name    string
		files   fstest.MapFS
		wantErr string
	}{
		{
			name: "valid",
			files: fstest.MapFS{
				"languages.json":     names(`{"en": "English", "pt-BR": " Português ", "en-GB": "English (UK)"}`),
				"locales/en.json":    english,
				"locales/pt-BR.json": {Data: []byte(`{"Hi": "Oi"}`)},
				"locales/en-GB.json": {Data: []byte(`null`)},
			},
		},
		{
			name:    "no names",
			files:   fstest.MapFS{"locales/en.json": english},
			wantErr: "languages.json",
		},
		{
			name: "malformed names",
			files: fstest.MapFS{
				"languages.json":  names(`{"en": 1}`),
				"locales/en.json": english,
			},
			wantErr: "languages.json",
		},
		{
			name: "no fallback catalog",
			files: fstest.MapFS{
				"languages.json":     names(`{"en-GB": "English (UK)"}`),
				"locales/en-GB.json": {Data: []byte(`{}`)},
			},
			wantErr: "no catalog for the fallback language",
		},
		{
			name: "file name is not a tag",
			files: fstest.MapFS{
				"languages.json":          names(`{"en": "English", "English-UK": "English (UK)"}`),
				"locales/en.json":         english,
				"locales/English-UK.json": {Data: []byte(`{}`)},
			},
			wantErr: "is not a language tag",
		},
		{
			name: "tags differ only in case",
			files: fstest.MapFS{
				"languages.json":     names(`{"en": "English", "pt-BR": "Português", "pt-br": "Português"}`),
				"locales/en.json":    english,
				"locales/pt-BR.json": {Data: []byte(`{}`)},
				"locales/pt-br.json": {Data: []byte(`{}`)},
			},
			wantErr: "differ only in case",
		},
		{
			name: "malformed JSON",
			files: fstest.MapFS{
				"languages.json":     names(`{"en": "English", "en-GB": "English (UK)"}`),
				"locales/en.json":    english,
				"locales/en-GB.json": {Data: []byte(`{"Hi": `)},
			},
			wantErr: "en-GB.json",
		},
		{
			name: "message that isn't a string",
			files: fstest.MapFS{
				"languages.json":     names(`{"en": "English", "en-GB": "English (UK)"}`),
				"locales/en.json":    english,
				"locales/en-GB.json": {Data: []byte(`{"Hi": {"one": "x"}}`)},
			},
			wantErr: "en-GB.json",
		},
		{
			name: "named language without a catalog",
			files: fstest.MapFS{
				"languages.json":  names(`{"en": "English", "de": "Deutsch"}`),
				"locales/en.json": english,
			},
			wantErr: `"de", which has no catalog`,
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
				names[tag] = c.name
			}
			wantNames := map[string]string{"en": "English", "en-GB": "English (UK)", "pt-BR": "Português"}
			if !reflect.DeepEqual(names, wantNames) {
				t.Errorf("languages = %v, want %v", names, wantNames)
			}
			if loaded["en-GB"].messages == nil {
				t.Error("a catalog without messages loaded with a nil map")
			}
			if got := loaded["pt-BR"].messages["Hi"]; got != "Oi" {
				t.Errorf("pt-BR message = %q, want %q", got, "Oi")
			}
		})
	}
}

// A catalog languages.json doesn't name loads under its tag instead of
// stopping the server; TestEmbeddedCatalogsLoad demands the name.
func TestLoadNamesAnUnnamedCatalogByItsTag(t *testing.T) {
	loaded, err := load(fstest.MapFS{
		"languages.json":     {Data: []byte(`{"en": "English", "en-GB": "  "}`)},
		"locales/en.json":    {Data: []byte(`{}`)},
		"locales/en-GB.json": {Data: []byte(`{}`)},
		"locales/de.json":    {Data: []byte(`{}`)},
	})
	if err != nil {
		t.Fatalf("load() error = %v", err)
	}
	if loaded["en-GB"].name != "en-GB" || loaded["de"].name != "de" {
		t.Errorf("names = %q, %q; want the tags", loaded["en-GB"].name, loaded["de"].name)
	}
}

func TestLoadGlobError(t *testing.T) {
	// A pattern only fails on a malformed glob, which the package never
	// passes; an empty FS just finds no catalog, English included.
	if _, err := load(fstest.MapFS{"languages.json": {Data: []byte(`{}`)}}); err == nil || !strings.Contains(err.Error(), "fallback") {
		t.Fatalf("load(empty) error = %v, want the missing fallback catalog", err)
	}
}

func TestMatch(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{}},
		"en-US": {name: "English (US)", messages: map[string]string{}},
		"en-GB": {name: "English (UK)", messages: map[string]string{}},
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
	originalCatalogs, originalLanguages, originalScripts := catalogs, languages, scripts
	originalMatcher, originalAcceptTags := acceptMatcher, acceptTags
	t.Cleanup(func() {
		catalogs, languages, scripts = originalCatalogs, originalLanguages, originalScripts
		acceptMatcher, acceptTags = originalMatcher, originalAcceptTags
	})
	use(replacement)
}

func TestTAndlookup(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en": {name: "English", messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {name: "English (UK)", messages: map[string]string{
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

	if got := lookup("en-GB", "Hello {name}!"); got != "Hi {name}!" {
		t.Errorf("Lookup left %q, want the placeholder unfilled", got)
	}
}

func TestHTML(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{}},
		"en-US": {name: "English (US)", messages: map[string]string{"Hello {name}!": "Howdy y’all, {name} & co"}},
	})

	got := HTML("en-US", "Hello {name}!", "name", "<b>Ada &amp; Bob</b>")
	if want := "Howdy y’all, <b>Ada &amp; Bob</b> &amp; co"; got != want {
		t.Errorf("HTML = %q, want %q", got, want)
	}
	if got := HTML("en", "It's {name}", "name", "<i>x</i>"); got != "It&#39;s <i>x</i>" {
		t.Errorf("HTML(en) = %q", got)
	}
}

func TestTPluralAndHTMLPlural(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en": {name: "English", messages: map[string]string{
			"{count} wishes_one":   "{count} wish",
			"{count} wishes_other": "{count} wishes",
		}},
		"pl": {name: "Polski", messages: map[string]string{
			"{count} wishes_one":   "{count} życzenie",
			"{count} wishes_few":   "{count} życzenia",
			"{count} wishes_many":  "{count} życzeń",
			"{count} wishes_other": "{count} życzenia (other)",
		}},
		"fr": {name: "Français", messages: map[string]string{
			"{count} wishes_other": "{count} souhaits",
		}},
	})

	cases := []struct {
		name  string
		lang  string
		count int
		want  string
	}{
		{"English one", "en", 1, "1 wish"},
		{"English other", "en", 0, "0 wishes"},
		{"Polish one", "pl", 1, "1 życzenie"},
		{"Polish few", "pl", 3, "3 życzenia"},
		{"Polish many", "pl", 5, "5 życzeń"},
		{"Polish few again", "pl", 22, "22 życzenia"},
		{"a missing form falls back to the language's other", "fr", 1, "1 souhaits"},
		{"unknown language falls back to English", "de", 1, "1 wish"},
		{"unknown language, other", "de", 7, "7 wishes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := TPlural(c.lang, c.count, "{count} wish", "{count} wishes"); got != c.want {
				t.Errorf("TPlural(%q, %d) = %q, want %q", c.lang, c.count, got, c.want)
			}
		})
	}

	if got := TPlural("en", 2, "{count} wish for {name}", "{count} wishes for {name}", "name", "Ada", "count", "99"); got != "2 wishes for Ada" {
		t.Errorf("TPlural with a count parameter = %q, want the count to win", got)
	}
	if got := TPlural("en", 1, "{count} wish for {name}", "{count} wishes for {name}", "name", "A&B"); got != "1 wish for A&B" {
		t.Errorf("TPlural = %q, want parameters inserted as given", got)
	}
	if got := HTMLPlural("en", 2, "{count} <wish> for {name}", "{count} <wishes> for {name}", "name", "<b>Ada</b>"); got != "2 &lt;wishes&gt; for <b>Ada</b>" {
		t.Errorf("HTMLPlural = %q, want the translation escaped and the parameters not", got)
	}
}

func TestMatchAcceptLanguage(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{}},
		"fr":    {name: "Français", messages: map[string]string{}},
		"pt-BR": {name: "Português (Brasil)", messages: map[string]string{}},
	})

	cases := []struct {
		header string
		want   string
	}{
		{"fr", "fr"},
		{"fr-CA,fr;q=0.9,en;q=0.5", "fr"},
		{"FR-be", "fr"},
		{"de,fr;q=0.5", "fr"},
		{"en-US,en;q=0.9,fr;q=0.8", "en"},
		{"pt-BR", "pt-BR"},
		{"de", ""},
		{"*", ""},
		{"", ""},
		{"fr;q=0", ""},
		{"not a header;;;", ""},
	}
	for _, c := range cases {
		t.Run(c.header, func(t *testing.T) {
			got, ok := MatchAcceptLanguage(c.header)
			if got != c.want || ok != (c.want != "") {
				t.Errorf("MatchAcceptLanguage(%q) = %q, %v, want %q", c.header, got, ok, c.want)
			}
		})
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

func TestPluralCategory(t *testing.T) {
	cases := []struct {
		lang  string
		count int
		want  string
	}{
		{"en", 1, "one"},
		{"en", 0, "other"},
		{"fr", 0, "one"},
		{"fr", 1, "one"},
		{"fr", 2, "other"},
		{"pl", 22, "few"},
		{"pl", 25, "many"},
		{"ru", 21, "one"},
		{"ar", 0, "zero"},
		{"ar", 2, "two"},
		{"en", -1, "one"},
		{"not a tag!", 1, "one"},
	}
	for _, c := range cases {
		if got := PluralCategory(c.lang, c.count); got != c.want {
			t.Errorf("PluralCategory(%s, %d) = %q, want %q", c.lang, c.count, got, c.want)
		}
	}
}

func TestDirection(t *testing.T) {
	cases := []struct {
		lang string
		want string
	}{
		{"en", "ltr"},
		{"fr", "ltr"},
		{"nb", "ltr"},
		{"en-GB", "ltr"},
		{"ar", "rtl"},
		{"ar-OM", "rtl"},
		{"AR", "rtl"},
		{"he", "rtl"},
		{"fa", "rtl"},
		{"ur", "rtl"},
		{"dv", "rtl"},
		{"ckb", "rtl"},
		{"az", "ltr"},
		{"az-Arab", "rtl"},
		{"ku", "ltr"},
		{"sr-Cyrl", "ltr"},
		{"", "ltr"},
		{"not a tag!", "ltr"},
	}
	for _, c := range cases {
		if got := Direction(c.lang); got != c.want {
			t.Errorf("Direction(%q) = %q, want %q", c.lang, got, c.want)
		}
	}
}

// Every page gets English's plural forms, the fallback for a message its
// own catalog lacks; English's other messages are their own keys.
func TestScriptCarriesTheEnglishPluralForms(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en": {name: "English", messages: map[string]string{
			"Log in":               "Log in",
			"{count} wishes_one":   "{count} wish",
			"{count} wishes_other": "{count} wishes",
		}},
		"fr": {name: "Français", messages: map[string]string{"Log in": "Se connecter"}},
	})
	want := `var I18N_RESOURCES = {"en":{"translation":{"{count} wishes_one":"{count} wish","{count} wishes_other":"{count} wishes"}},"fr":{"translation":{"Log in":"Se connecter"}}};`
	if script, _ := Script("fr", "en"); !strings.Contains(string(script), want) {
		t.Errorf("Script(fr) =\n%s\nwant it to contain\n%s", script, want)
	}
}

func TestMessages(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {name: "English (UK)", messages: map[string]string{"Log in": "Sign in"}},
	})

	messages, ok := Messages("en-GB")
	if !ok || messages["Log in"] != "Sign in" {
		t.Fatalf("Messages(en-GB) = %v, %v", messages, ok)
	}
	messages["Log in"] = "changed"
	if catalogs["en-GB"].messages["Log in"] != "Sign in" {
		t.Error("changing the map Messages returned changed the catalog")
	}

	if _, ok := Messages("de"); ok {
		t.Error("Messages(de) reported a catalog that doesn't exist")
	}
}

func TestScript(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {name: "English (UK)", messages: map[string]string{"Log in": "Sign in"}},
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
		`var I18N_RESOURCES = {"en":{"translation":{}},"en-GB":{"translation":{"Log in":"Sign in"}}};`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("script lacks %s; got:\n%s", want, text)
		}
	}

	english, ok := Script("en", "en")
	if !ok || !strings.Contains(string(english), `var I18N_RESOURCES = {"en":{"translation":{}}};`) {
		t.Errorf("Script(en) should carry no messages, English being its own, got:\n%s", english)
	}

	for _, tag := range []string{"de", "EN-GB", "", "en-GB.js"} {
		if _, ok := Script(tag, "en"); ok {
			t.Errorf("Script(%q) served a catalog; tags must match exactly", tag)
		}
	}
}

// ScriptFile answers from its cache until the catalogs change, and a changed
// script gets a new URL.
func TestScriptFile(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{"Log in": "Log in"}},
		"en-GB": {name: "English (UK)", messages: map[string]string{"Log in": "Sign in"}},
	})

	script, ok := ScriptFile("en-GB", "en")
	if !ok {
		t.Fatal("ScriptFile(en-GB) found no script")
	}
	plain, _ := Script("en-GB", "en")
	w := httptest.NewRecorder()
	script.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if !bytes.Equal(w.Body.Bytes(), plain) {
		t.Errorf("served %q, want Script's text %q", w.Body.String(), plain)
	}

	if again, _ := ScriptFile("en-GB", "en"); again != script {
		t.Error("a second call built the script again instead of using the cache")
	}
	if other, _ := ScriptFile("en-GB", "en-GB"); other.URL("") == script.URL("") {
		t.Error("another default language got the same script")
	}
	if _, ok := ScriptFile("de", "en"); ok {
		t.Error("ScriptFile(de) served a catalog that doesn't exist")
	}

	if err := AddLanguage("de", "Deutsch", map[string]string{"Log in": "Anmelden"}); err != nil {
		t.Fatal(err)
	}
	if changed, _ := ScriptFile("en-GB", "en"); changed.URL("") == script.URL("") {
		t.Error("after AddLanguage the cached script was served")
	}
}

func TestAddLanguage(t *testing.T) {
	withCatalogs(t, map[string]catalog{
		"en":    {name: "English", messages: map[string]string{"Log in": "Log in"}},
		"pt-BR": {name: "Português", messages: map[string]string{"Log in": "Entrar"}},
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
	if script, ok := Script("de", "en"); !ok || !strings.Contains(string(script), `"de":{"translation":{}}`) {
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
// start of a tag, comment or declaration, a backtick, a template action, or
// an i18next nesting ("$t("), which the catalogs don't use. A message may
// still name the characters, as in "Text must not contain <, >, or \"."; its
// translations then have to put them in words.
var markupInMessage = regexp.MustCompile("<[A-Za-z/!?]|`|\\{\\{|\\$t\\(")

// pluralSuffix matches the suffix i18next gives a key for one plural
// category, as CLDR names them.
var pluralSuffix = regexp.MustCompile(`_(zero|one|two|few|many|other)$`)

// pluralForm splits key into its English plural form and category when it
// is one form of a plural message of english: the message's key with
// "_one", "_other" or another category's suffix.
func pluralForm(key string, english map[string]string) (string, string, bool) {
	match := pluralSuffix.FindStringSubmatchIndex(key)
	if match == nil {
		return "", "", false
	}
	base := key[:match[0]]
	if _, ok := english[base+"_other"]; !ok {
		return "", "", false
	}
	if _, ok := english[base+"_one"]; !ok {
		return "", "", false
	}
	return base, key[match[2]:match[3]], true
}

// requiredCategories are the plural categories a catalog for lang must give
// each plural message it translates: those x/text's rules (as PluralCategory
// applies them) reach for some count, and "other". Browsers may know more
// for some languages (French "many" for a million); i18next falls back to
// "other" for those.
func requiredCategories(lang string) []string {
	seen := map[string]bool{"other": true}
	for n := 0; n <= 1000; n++ {
		seen[PluralCategory(lang, n)] = true
	}
	for _, n := range []int{100000, 1000000, 2000000} {
		seen[PluralCategory(lang, n)] = true
	}
	categories := make([]string, 0, len(seen))
	for category := range seen {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	return categories
}

// checkCatalog returns every way c breaks the translation rules, given the
// English catalog. English's own catalog must map each message to itself,
// except the forms of a plural message, keep markup out of the messages and
// give each plural message its "_one" and "_other" forms; every other
// catalog may translate any subset of them, giving a plural message it
// translates every form its language's rules need.
func checkCatalog(tag string, c catalog, english catalog) []string {
	var problems []string
	pluralsTranslated := map[string]bool{}
	for key, translated := range c.messages {
		if tag == Fallback {
			base, _, plural := pluralForm(key, english.messages)
			if !plural && translated != key {
				problems = append(problems, "en.json must map "+quote(key)+" to itself, not "+quote(translated))
			}
			if plural && !reflect.DeepEqual(Placeholders(translated), Placeholders(base)) {
				problems = append(problems, "en.json plural form "+quote(key)+" has placeholders "+strings.Join(Placeholders(translated), ",")+", want "+strings.Join(Placeholders(base), ","))
			}
			for _, text := range []string{key, translated} {
				if markupInMessage.MatchString(text) {
					problems = append(problems, "message "+quote(text)+" contains markup, a template action or a nesting; keep it out of the text")
				}
				if strings.TrimSpace(text) != text || strings.ContainsAny(text, "\n\t") || text == "" {
					problems = append(problems, "message "+quote(text)+" is empty, padded or spans lines")
				}
			}
			continue
		}

		reference, known := english.messages[key]
		base, _, plural := pluralForm(key, english.messages)
		if !known {
			if !plural {
				problems = append(problems, tag+".json translates "+quote(key)+", which the code no longer uses")
				continue
			}
			reference = english.messages[base+"_other"]
		}
		if plural {
			pluralsTranslated[base] = true
		}
		if strings.TrimSpace(translated) == "" {
			problems = append(problems, tag+".json has an empty translation of "+quote(key)+"; remove it to fall back to English")
			continue
		}
		if strings.ContainsAny(translated, forbiddenInTranslations) || strings.Contains(translated, "$t(") {
			problems = append(problems, tag+".json translation of "+quote(key)+" contains one of "+forbiddenInTranslations+" or $t( (use ’ for an apostrophe)")
		}
		if !reflect.DeepEqual(Placeholders(translated), Placeholders(reference)) {
			problems = append(problems, tag+".json translation of "+quote(key)+" has placeholders "+strings.Join(Placeholders(translated), ",")+", want "+strings.Join(Placeholders(reference), ","))
		}
	}

	if tag == Fallback {
		return problems
	}
	bases := make([]string, 0, len(pluralsTranslated))
	for base := range pluralsTranslated {
		bases = append(bases, base)
	}
	sort.Strings(bases)
	for _, base := range bases {
		for _, category := range requiredCategories(tag) {
			if _, ok := c.messages[base+"_"+category]; !ok {
				problems = append(problems, tag+".json translates the plural "+quote(base)+" but lacks its "+quote(base+"_"+category)+" form")
			}
		}
	}
	return problems
}

func quote(s string) string {
	encoded, _ := json.Marshal(s)
	return string(encoded)
}

func TestCheckCatalogFindsEachProblem(t *testing.T) {
	english := catalog{name: "English", messages: map[string]string{
		"Log in":                 "Log in",
		"Hello {name}!":          "Hello {name}!",
		"It's a wish.":           "It's a wish.",
		"Groups and more":        "Groups and more",
		"{count} wishes_one":     "{count} wish",
		"{count} wishes_other":   "{count} wishes",
		"Open_verb":              "Open",
		"Open":                   "Open",
		"{count} for {name}_one": "{count} for {name}",
	}}
	plural := func(forms map[string]string) catalog { return catalog{messages: forms} }

	cases := []struct {
		name    string
		tag     string
		c       catalog
		problem string
	}{
		{"fine", "en-GB", catalog{messages: map[string]string{"Log in": "Sign in", "It's a wish.": "It’s a present."}}, ""},
		{"orphan", "en-GB", catalog{messages: map[string]string{"Sign in": "Log on"}}, "no longer uses"},
		{"empty", "en-GB", catalog{messages: map[string]string{"Log in": " "}}, "empty translation"},
		{"apostrophe", "en-US", catalog{messages: map[string]string{"It's a wish.": "It's a present."}}, "use ’"},
		{"markup", "en-GB", catalog{messages: map[string]string{"Log in": "<b>Sign in</b>"}}, "contains one of"},
		{"ampersand", "en-GB", catalog{messages: map[string]string{"Groups and more": "Groups &amp; more"}}, "contains one of"},
		{"nesting", "en-GB", catalog{messages: map[string]string{"Log in": "$t(Log in)"}}, "contains one of"},
		{"lost placeholder", "en-GB", catalog{messages: map[string]string{"Hello {name}!": "Hi!"}}, "has placeholders"},
		{"renamed placeholder", "en-GB", catalog{messages: map[string]string{"Hello {name}!": "Hi {username}!"}}, "has placeholders"},
		{"context", "en-GB", catalog{messages: map[string]string{"Open_verb": "Unlock"}}, ""},
		{"plural, every form", "fr", plural(map[string]string{"{count} wishes_one": "{count} souhait", "{count} wishes_other": "{count} souhaits"}), ""},
		{"plural, a form the browser also knows", "fr", plural(map[string]string{"{count} wishes_one": "{count} souhait", "{count} wishes_many": "{count} de souhaits", "{count} wishes_other": "{count} souhaits"}), ""},
		{"plural, a missing form", "pl", plural(map[string]string{"{count} wishes_one": "{count} życzenie", "{count} wishes_other": "{count} życzenia"}), "_few"},
		{"plural, lost placeholder", "fr", plural(map[string]string{"{count} wishes_one": "un souhait", "{count} wishes_other": "{count} souhaits"}), "has placeholders"},
		{"plural, not a category", "fr", plural(map[string]string{"{count} wishes_some": "x"}), "no longer uses"},
		{"English not identity", "en", catalog{messages: map[string]string{"Log in": "Sign in"}}, "to itself"},
		{"English plural forms", "en", plural(map[string]string{"{count} wishes_one": "{count} wish", "{count} wishes_other": "{count} wishes"}), ""},
		{"English plural, lost placeholder", "en", plural(map[string]string{"{count} wishes_one": "one wish", "{count} wishes_other": "{count} wishes"}), "has placeholders"},
		{"English lone plural form", "en", catalog{messages: map[string]string{"{count} for {name}_one": "{count} for {name}"}}, "to itself"},
		{"English markup", "en", catalog{messages: map[string]string{"<b>Hi</b>": "<b>Hi</b>"}}, "markup"},
		{"English comment", "en", catalog{messages: map[string]string{"Hi <!-- there -->": "Hi <!-- there -->"}}, "markup"},
		{"English naming characters", "en", catalog{messages: map[string]string{`Text must not contain <, >, or ".`: `Text must not contain <, >, or ".`}}, ""},
		{"English template action", "en", catalog{messages: map[string]string{"{{.appName}}": "{{.appName}}"}}, "markup"},
		{"English nesting", "en", catalog{messages: map[string]string{"See $t(Log in)": "See $t(Log in)"}}, "nesting"},
		{"English padded", "en", catalog{messages: map[string]string{" Hi": " Hi"}}, "padded"},
		{"English multi-line", "en", catalog{messages: map[string]string{"Hi\nthere": "Hi\nthere"}}, "spans lines"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reference := english
			if c.tag == "en" {
				reference = c.c
			}
			problems := checkCatalog(c.tag, c.c, reference)
			if c.problem == "" {
				if len(problems) != 0 {
					t.Fatalf("unexpected problems: %v", problems)
				}
				return
			}
			if len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), c.problem) {
				t.Fatalf("problems = %v, want one containing %q", problems, c.problem)
			}
		})
	}
}

// x/text's plural rules give French "one" and "other", Polish also "few"
// and "many"; the catalogs need those forms.
func TestRequiredCategories(t *testing.T) {
	cases := map[string][]string{
		"en": {"one", "other"},
		"fr": {"one", "other"},
		"pl": {"few", "many", "one", "other"},
	}
	for lang, want := range cases {
		if got := requiredCategories(lang); !reflect.DeepEqual(got, want) {
			t.Errorf("requiredCategories(%s) = %v, want %v", lang, got, want)
		}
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
// code uses, each plural message with its English forms, so a message added
// to the code can't miss its catalog entry and translators never translate
// dead text. With -update it rewrites en.json instead.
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

	english := catalogs[Fallback].messages
	var missing, unused []string
	for key, message := range used {
		if english[key] != message {
			missing = append(missing, key)
		}
	}
	for key := range english {
		if _, ok := used[key]; !ok {
			unused = append(unused, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(unused)
	for _, key := range missing {
		t.Errorf("en.json lacks %s as %s, which the code uses; run go test ./i18n -update", quote(key), quote(used[key]))
	}
	for _, key := range unused {
		t.Errorf("en.json lists %s, which the code no longer uses; run go test ./i18n -update", quote(key))
	}
}

// writeCatalogs rewrites en.json to hold messages, and every other catalog
// in the same layout: flat i18next JSON, keys sorted.
func writeCatalogs(t *testing.T, messages map[string]string) {
	t.Helper()
	for _, language := range Languages() {
		content := catalogs[language.Tag].messages
		if language.Tag == Fallback {
			content = messages
		}

		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(content); err != nil {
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

// extractMessages collects every message the code passes for translation,
// as en.json lists them, key to English text: t() and tPlural() literals in
// web/js, {{t .lang "..."}} in web/html and web/partials, and in Go the literals passed to
// i18n.T, i18n.HTML, i18n.TPlural, i18n.HTMLPlural and i18n.N plus the API's "error" and
// "message" texts written as gin.H literals. It also reports uses it can't
// read, since a message it misses would never be translated.
func extractMessages(root string) (map[string]string, []string) {
	messages := map[string]string{}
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
		maps.Copy(messages, found)
		for _, problem := range fileProblems {
			problems = append(problems, filepath.Base(file)+": "+problem)
		}
	}

	pages, _ := filepath.Glob(filepath.Join(root, "web", "html", "*.html"))
	partials, _ := filepath.Glob(filepath.Join(root, "web", "partials", "*.html"))
	pages = append(pages, partials...)
	for _, file := range pages {
		content, err := os.ReadFile(file)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		page := string(content)
		calls := templateCall.FindAllStringSubmatch(page, -1)
		for _, call := range calls {
			messages[call[1]] = call[1]
		}
		if uses := len(templateT.FindAllString(page, -1)); uses != len(calls) {
			problems = append(problems, filepath.Base(file)+`: use {{t .lang "English text"}} with a plain literal for every translated text`)
		}
	}

	goMessages, goProblems := extractGoMessages(root)
	maps.Copy(messages, goMessages)
	problems = append(problems, goProblems...)

	for key, message := range messages {
		for _, text := range []string{key, message} {
			if text != strings.TrimSpace(text) || text == "" || strings.Contains(text, "\n") {
				problems = append(problems, "message "+quote(text)+" is empty, padded or spans lines")
			}
		}
		_, _, plural := pluralForm(key, messages)
		if key == message && plural {
			problems = append(problems, "message "+quote(key)+" ends like a plural form; reword it")
		}
		// Words around a number agree with it in many languages, even
		// where English doesn't change, so {count} is for plural messages.
		if !plural && strings.Contains(message, "{count}") {
			problems = append(problems, "message "+quote(message)+" has a {count}; use tPlural or i18n.TPlural, with both English forms, even when they are the same")
		}
	}
	return messages, problems
}

// scriptCall finds a call of t or tPlural that isn't a method call, a
// longer name ending in t, or the function's definition.
var scriptCall = regexp.MustCompile(`(^|[^\w$.])(t|tPlural)\(`)

// contextOption finds the context a t() call names, as a literal.
var contextOption = regexp.MustCompile(`(^|[^\w$])context\s*:\s*(["'])([^"'\\]*)(["'])`)

// extractScriptMessages reads the messages passed to t() and tPlural() in a
// script, key to English text: a t() literal is its own key, or with a
// context the key gets that suffix; tPlural's other form is its key, with
// "_one" for the first form and "_other" for the second. Full-line comments
// are skipped, so a comment can mention t().
func extractScriptMessages(script string) (map[string]string, []string) {
	messages := map[string]string{}
	var problems []string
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

			if name == "tPlural" {
				var ok bool
				rest, ok = skipArgument(rest)
				if !ok {
					problems = append(problems, where+" needs the count, then the two forms as literals")
					continue
				}
				one, after, ok := readLiteral(rest)
				if ok {
					after = strings.TrimLeft(after, " \t")
					ok = strings.HasPrefix(after, ",")
				}
				var other string
				if ok {
					other, _, ok = readLiteral(after[1:])
				}
				if !ok {
					problems = append(problems, where+" needs both forms as plain string literals")
					continue
				}
				messages[other+"_one"] = one
				messages[other+"_other"] = other
				continue
			}

			message, after, ok := readLiteral(rest)
			if !ok {
				problems = append(problems, where+" must take its English text as one plain string literal, without escapes or concatenation")
				continue
			}
			key := message
			after = strings.TrimLeft(after, " \t")
			if strings.HasPrefix(after, ",") {
				if params, ok := argumentText(after[1:]); ok && strings.Contains(params, "context") {
					found := contextOption.FindStringSubmatch(params)
					if found == nil || found[2] != found[4] || found[3] == "" {
						problems = append(problems, where+" must name its context as a plain string literal")
						continue
					}
					key = message + "_" + found[3]
				}
			}
			messages[key] = message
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
	text, ok := argumentText(s)
	if !ok || len(text) >= len(s) || s[len(text)] != ',' {
		return "", false
	}
	return s[len(text)+1:], true
}

// argumentText returns the first argument of a call, up to the comma or
// closing parenthesis that ends it, keeping track of nested brackets and
// strings.
func argumentText(s string) (string, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return s[:i], c == ')'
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
				return s[:i], true
			}
		}
	}
	return "", false
}

// The extraction reads plural and context calls into the keys i18next
// looks up, and refuses calls it can't read.
func TestExtractScriptMessages(t *testing.T) {
	script := `
var a = t("Log in");
var b = tPlural(list.length, "{count} wish", "{count} wishes", {name: x});
var c = t("Open", {context: "verb"});
var d = t("Hello {name}!", {name: escapeHTML(user.name)});
// t(notALiteral) in a comment
var e = t("Bad " + x);
var f = t("Open", {context: kind});
var g = tPlural(n, "{count} item", other);
`
	got, problems := extractScriptMessages(script)
	want := map[string]string{
		"Log in":               "Log in",
		"{count} wishes_one":   "{count} wish",
		"{count} wishes_other": "{count} wishes",
		"Open_verb":            "Open",
		"Hello {name}!":        "Hello {name}!",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("messages = %v, want %v", got, want)
	}
	for i, problem := range []string{"line 7: t() must take", "line 8: t() must name its context", "line 9: tPlural() needs both forms"} {
		if i >= len(problems) || !strings.Contains(problems[i], problem) {
			t.Errorf("problems = %v, want one containing %q", problems, problem)
		}
	}
	if len(problems) != 3 {
		t.Errorf("problems = %v, want 3", problems)
	}
}

// The extraction reads the Go plural helpers into the keys i18next looks
// up, and refuses a {count} outside a plural message, in Go and in scripts.
func TestExtractMessagesPluralsAndCounts(t *testing.T) {
	root := t.TempDir()
	write := func(name string, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("web/js/page.js", `
var a = tPlural(n, "{count} wanted", "{count} wanted");
var b = t("{count} people", {count: n});
var c = t("Users ({number})", {number: n});
`)
	write("server/server.go", `package server

func f(lang string, n int, other string) {
	_ = i18n.TPlural(lang, n, "Only {count} left.", "Only {count} left.")
	_ = i18n.HTMLPlural(lang, n, "{count} has been claimed.", "{count} have been claimed.")
	_ = i18n.T(lang, "{count} claimed.")
	_ = i18n.TPlural(lang, n, "{count} thing", other)
}
`)

	messages, problems := extractMessages(root)
	for key, want := range map[string]string{
		"{count} wanted_one":               "{count} wanted",
		"{count} wanted_other":             "{count} wanted",
		"Users ({number})":                 "Users ({number})",
		"Only {count} left._one":           "Only {count} left.",
		"Only {count} left._other":         "Only {count} left.",
		"{count} have been claimed._one":   "{count} has been claimed.",
		"{count} have been claimed._other": "{count} have been claimed.",
	} {
		if messages[key] != want {
			t.Errorf("messages[%q] = %q, want %q", key, messages[key], want)
		}
	}
	joined := strings.Join(problems, "\n")
	for _, want := range []string{
		`"{count} people" has a {count}`,
		`"{count} claimed." has a {count}`,
		"i18n plural calls take both English forms as string literals",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems = %v, want one containing %q", problems, want)
		}
	}
	if len(problems) != 3 {
		t.Errorf("problems = %v, want 3", problems)
	}
}

// extractGoMessages reads the messages in the module's Go files, key to
// English text, tests and directories starting with "." or "_" excepted, as
// the go command does.
func extractGoMessages(root string) (map[string]string, []string) {
	messages := map[string]string{}
	var problems []string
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
						messages[message] = message
					}
				case (isSelector(node.Fun, "i18n", "TPlural") || isSelector(node.Fun, "i18n", "HTMLPlural")) && len(node.Args) >= 4:
					one, okOne := stringLiteral(node.Args[2])
					other, okOther := stringLiteral(node.Args[3])
					if !okOne || !okOther {
						problems = append(problems, fileSet.Position(node.Pos()).String()+": i18n plural calls take both English forms as string literals")
						break
					}
					messages[other+"_one"] = one
					messages[other+"_other"] = other
				case isSelector(node.Fun, "i18n", "N") && len(node.Args) == 1:
					message, ok := stringLiteral(node.Args[0])
					if !ok {
						problems = append(problems, fileSet.Position(node.Pos()).String()+": i18n.N takes a string literal")
						break
					}
					messages[message] = message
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
						messages[message] = message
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
