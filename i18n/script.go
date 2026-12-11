package i18n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
)

// scripts caches ScriptWithETag's answers by language and default language;
// use empties it whenever the catalogs change.
var scripts *sync.Map

func resetScripts() { scripts = &sync.Map{} }

// Script returns the JavaScript a page loads before web/js/i18n.js: the
// page's language, the server's default, the available languages and the
// i18next resources for lang (its catalog, plus the English plural forms as
// the fallback, English text being its own translation otherwise). Tags
// match exactly, since the URL serving it names one.
func Script(lang string, defaultLang string) ([]byte, bool) {
	c, ok := catalogs[lang]
	if !ok {
		return nil, false
	}
	englishPlurals := map[string]string{}
	for key, value := range catalogs[Fallback].messages {
		if key != value {
			englishPlurals[key] = value
		}
	}
	resources := map[string]map[string]map[string]string{Fallback: {"translation": englishPlurals}}
	if lang != Fallback {
		resources[lang] = map[string]map[string]string{"translation": c.messages}
	}

	var script bytes.Buffer
	script.WriteString("// Generated from the i18n catalogs; see web/js/i18n.js.\n")
	for _, v := range []struct {
		name  string
		value any
	}{
		{"I18N_LANGUAGE", lang},
		{"I18N_DEFAULT_LANGUAGE", defaultLang},
		{"I18N_LANGUAGES", languages},
		{"I18N_RESOURCES", resources},
	} {
		script.WriteString("var " + v.name + " = ")
		script.Write(marshalForScript(v.value))
		script.WriteString(";\n")
	}
	return script.Bytes(), true
}

type cachedScript struct {
	script []byte
	etag   string
}

// ScriptWithETag is Script with a strong ETag, both built once per language
// and default language, since every page load at least revalidates it.
func ScriptWithETag(lang string, defaultLang string) ([]byte, string, bool) {
	cache, key := scripts, lang+"\x00"+defaultLang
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

// marshalForScript encodes value as JSON, which is also JavaScript;
// encoding/json escapes <, > and &, so it can't close a script element.
func marshalForScript(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic("i18n: " + err.Error()) // only strings, maps and Languages go in
	}
	return encoded
}
