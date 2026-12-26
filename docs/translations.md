# Translations

Pønskelisten's interface can be shown in several languages. This page is for
admins choosing one, translators adding or improving one, and developers
writing text that has to be translated.

## Choosing the language

`poenskelisten_language` (flag and environment variable `language`) sets the
language of the interface and of the e-mails. Its value is a language's tag,
the name of its catalog in `i18n/locales` without `.json`; it defaults to
English (`en`). A tag Pønskelisten has no translation for stops startup when
given as a flag, and falls back to English with a warning when it comes from
`config.json`. The admin page lists the default language in effect under
server info.

Each user can choose their own language on their account page, or go back
to the server's default. The choice is saved with their account
(`POST /api/auth/users/language`) and applies on every device they sign in on.
Following the server's default means its default language once signed in,
whatever language the browser asks for, and it follows a later change of the
default.
Before signing in, the login and registration pages offer a picker that only
switches that browser; a new account keeps the language it registered in
(the picked one, or the one the browser asked for when that isn't the
default).

The language is carried by the browser cookie `poenskelisten_language`, so the
server can render each page, and pick its catalog, before it knows who is
visiting. Without the cookie, pages use the language the browser asks for
(its `Accept-Language` header) if there is a translation for it, and the
configured language otherwise. Signing in sets the cookie to the language
saved in the account, or to the configured one for an account that follows
the server's default; should the account's language, or the default, change
later, the page brings the cookie in line once it knows the user, reloading
once. The pages the server builds itself (the OAuth consent screen, "can't
log in here") follow the cookie and the header too.

E-mails are written in their recipient's language: the one saved in their
account, or the configured one.

## How translations work

The browser translates with [i18next](https://www.i18next.com/), loaded from
`web/js/vendor/i18next.min.js` and wrapped by `web/js/i18n.js`; Go reads the
same files for what the server writes itself (e-mails, the consent page,
translated API messages).

Each language is one file in [`i18n/locales/`](../i18n/locales), named after its
[BCP 47 tag](https://www.w3.org/International/articles/language-tags/) (`de.json`,
`es.json`, `pt-BR.json`) and embedded in the binary. It is flat i18next JSON
(format v4), which translation platforms such as Weblate import as it is:

```json
{
  "Log in": "Anmelden",
  "Remove {name} from the group?": "{name} aus der Gruppe entfernen?",
  "This wish is on {count} wishlists._one": "Dieser Wunsch steht auf {count} Wunschliste.",
  "This wish is on {count} wishlists._other": "Dieser Wunsch steht auf {count} Wunschlisten."
}
```

- **The key is the English text.** The code is written with its English strings,
  so English needs no lookup, and any message a catalog lacks is shown in
  English. A catalog can therefore be partial.
- **A message that depends on a number** has one entry per plural category of
  the language, its key the English plural form with the category as suffix:
  `_one` and `_other` in English and French, `_one`, `_few`, `_many` and
  `_other` in Polish, and so on, as
  [CLDR](https://cldr.unicode.org/index/cldr-spec/plural-rules) defines them.
  A missing category falls back to `_other`.
- **A message whose English text has several meanings** (a verb and an
  adjective, say) gets a key per meaning, suffixed with its context:
  `"Open_verb"`.
- **`en.json` lists every message the code uses**, each mapped to its English
  text (to itself, except the plural forms). It is generated from the code,
  never edited by hand, and is the file to start a translation from.
- **[`i18n/languages.json`](../i18n/languages.json)** gives each language's
  name in that language, as shown in the language picker. It sits outside
  `locales/`, so a translation platform's `i18n/locales/*.json` file mask only
  sees catalogs.
- The API's error and success messages are English text too, and the frontend
  translates them with the same catalogs.

## Adding or improving a language

1. Copy `i18n/locales/en.json` to `i18n/locales/<tag>.json` (or open the
   existing file), and add the language's own name to `i18n/languages.json`.
2. Translate the values. Leave the keys alone. Remove an entry rather than
   leaving it empty: a missing entry is shown in English. For a plural
   message, give every category your language needs (`go test ./i18n` lists
   any that are missing).
3. Keep every `{placeholder}` exactly as written; you can move it within the
   sentence. `{appName}` is the instance's name and `{count}` a number.
4. Translations must not contain `<`, `>`, `"`, `'`, `` ` ``, `&` or `$t(`.
   They are inserted into the page as they are, so these characters could
   break it. Use the typographic apostrophe `’` and your language's quotation
   marks (`«»`, `„“`, `“”`).
   A language written right to left (Arabic, Hebrew, Persian and others) is
   laid out right to left on its own, from its tag; nothing else to set.
5. Run the checks (see [`CONTRIBUTING.md`](../CONTRIBUTING.md) for the Go toolchain):

   ```
   go test ./i18n
   ```

   They fail on a translation of a message the code no longer uses, a changed
   placeholder, a forbidden character, a plural message missing a form, or a
   catalog `i18n/languages.json` doesn't name.
6. Start Pønskelisten with `-language <tag>` (or set the
   `poenskelisten_language` cookie) and read through the pages.

The new language appears as soon as its file exists; nothing else needs
registering. Until `i18n/languages.json` names it, the picker shows its tag,
and the tests fail.

## Writing translatable text

Every message shown to people goes through a translation function, with its
English text as a **plain string literal**: double-quoted (single-quoted only if
the text contains a double quote), with no escapes and no concatenation.
`TestCatalogsMatchTheCode` (in `i18n/i18n_test.go`) reads these literals to
build `en.json`, and fails on a call it can't read.

| Where | How |
|---|---|
| Frontend script (`web/js`) | `t("Wish claimed.")`, with values in placeholders: `t("Remove {name}?", {name: isolate(escapeHTML(user.first_name))})` |
| A name or other user-written text in a sentence | `t("Remove {name}?", {name: isolate(name)})`, so its punctuation stays in place on a page in the other direction; `isolateLTR()` for a price (`formatPrice` and `plainPrice` do it). They add invisible characters: not for codes, links or e-mail addresses, which people copy, nor for values that are sent or compared. Text in an element of its own goes through `userText()` instead |
| A count | `tPlural(count, "{count} wish", "{count} wishes")`: the English forms for one and for any other count, both literals; the key is the second, and the language's plural rules pick the form. In Go, `i18n.TPlural(lang, count, "{count} wish", "{count} wishes")` (or `i18n.HTMLPlural`). Every message with a `{count}` goes through these, even when its English doesn't change (`tPlural(n, "{count} wanted", "{count} wanted")`): the words around a number change with it in many languages. `{count}` is the number that picks the form; other numbers get other names. `TestCatalogsMatchTheCode` refuses a `{count}` anywhere else |
| A number | `formatNumber(1234.5)`: "1 234,5" on a French page; English pages write numbers as before translation, "1234.5". `tPlural` formats its `{count}` this way |
| One English text, several meanings | `t("Open", {context: "verb"})`, the context a literal: the key is `"Open_verb"` |
| An API `error` or `message` | `error(translateAPIMessage(result.error))`: unknown text passes through unchanged |
| Dates, durations | `formatDate(date, {month: "long", day: "numeric"})`, `x.toLocaleDateString(dateLocale())` (English pages keep the browser's conventions), `formatDuration(15, "minute")` |
| Page template (`web/html`, `web/partials`) | `{{t .lang "My wishlists"}}`, escaped by `html/template` |
| Go, text rendered on the server | `i18n.T(lang, "Hello {name}!", "name", user.FirstName)` for plain text, escaped by the caller where needed; `i18n.HTML(lang, "Hello {name}!", "name", "<b>"+html.EscapeString(name)+"</b>")` for HTML built in Go (e-mails, the consent page): it escapes the translation and inserts parameters that are already HTML |
| Go, text translated later | Wrap it in `i18n.N("...")` where it is defined. A `gin.H{"error": "..."}` or `{"message": "..."}` literal needs nothing |

Then regenerate `en.json` and commit it with the change:

```
go test ./i18n -update
```

- **Whole sentences.** Translate a sentence as one message with placeholders,
  never as fragments glued together: word order differs between languages.
- **No markup in messages.** Keep tags out of the text. If part of a sentence is
  a link or bold, pass it as a placeholder built from its own message.
- **Escaping is unchanged.** `t()` and `i18n.T` don't escape (`i18n.HTML`
  escapes the translation, not its parameters). Translations
  contain no markup or quotes, so they are safe in text and attributes, but a
  placeholder's value is inserted as given: escape it as before.
- **Changing English text** makes it a new message: the old entry in each
  catalog becomes an orphan and `go test ./i18n` fails until it is renamed there
  too (or dropped, if the meaning changed).
- **Tests** that need a language other than English import
  `aunefyren/poenskelisten/i18n/i18ntest`. It adds British English (`en-GB`)
  with every message in upper case and its placeholders left alone, so a test
  can tell it from the fallback and doesn't depend on the languages a build
  ships.

## Limitations

- Go picks plural forms with `golang.org/x/text`, whose plural data is a
  little older than browsers': for some languages, browsers know an extra
  form for counts of a million and more (French "many"), where Go uses
  "other".
- API messages built from several parts, such as "Password login is disabled.
  Log in with …", stay in English.
- Numbers the server writes (e-mails, API messages) aren't formatted for the
  language.
- The MCP server's texts for AI clients, and the logs, stay in English.
