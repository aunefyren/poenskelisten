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
`config.json`.

Each user can choose their own language on their account page, or go back
to the server's default. The choice is saved with their account
(`POST /api/auth/users/language`) and applies on every device they sign in on.
Before signing in, the login and registration pages offer a picker that only
switches that browser; a new account keeps the language it registered in.

The language is carried by the browser cookie `poenskelisten_language`, so the
server can render each page, and pick its catalog, before it knows who is
visiting. Without the cookie, pages use the configured language. Once a
signed-in user is known, the page brings the cookie in line with the language
saved in their account, reloading once if they differ. The pages the server
builds itself (the OAuth consent screen, "can't log in here") follow the
cookie too.

E-mails are written in their recipient's language: the one saved in their
account, or the configured one.

## How translations work

Each language is one file in [`i18n/locales/`](../i18n/locales), named after its
[BCP 47 tag](https://www.w3.org/International/articles/language-tags/) (`de.json`,
`es.json`, `pt-BR.json`) and embedded in the binary:

```json
{
  "language": "Deutsch",
  "messages": {
    "Log in": "Anmelden",
    "Remove {name} from the group?": "{name} aus der Gruppe entfernen?"
  }
}
```

- **The key is the English text.** The code is written with its English strings,
  so English needs no lookup, and any message a catalog lacks is shown in
  English. A catalog can therefore be partial.
- **`en.json` lists every message the code uses**, each mapped to itself. It is
  generated from the code, never edited by hand, and is the file to start a
  translation from.
- **`language`** is the language's name in that language, as shown in the
  language picker.
- The API's error and success messages are English text too, and the frontend
  translates them with the same catalogs.

## Adding or improving a language

1. Copy `i18n/locales/en.json` to `i18n/locales/<tag>.json` (or open the
   existing file) and set `language` to the language's own name.
2. Translate the values. Leave the keys alone. Remove an entry rather than
   leaving it empty: a missing entry is shown in English.
3. Keep every `{placeholder}` exactly as written; you can move it within the
   sentence. `{appName}` is the instance's name and `{count}` a number.
4. Translations must not contain `<`, `>`, `"`, `'`, `` ` `` or `&`. They are
   inserted into the page as they are, so these characters could break it. Use
   the typographic apostrophe `’` and your language's quotation marks (`«»`,
   `„“`, `“”`).
5. Run the checks (see [`CONTRIBUTING.md`](../CONTRIBUTING.md) for the Go toolchain):

   ```
   go test ./i18n
   ```

   They fail on a translation of a message the code no longer uses, a changed
   placeholder, or a forbidden character.
6. Start Pønskelisten with `-language <tag>` (or set the
   `poenskelisten_language` cookie) and read through the pages.

The new language appears as soon as its file exists; nothing else needs
registering.

## Writing translatable text

Every message shown to people goes through a translation function, with its
English text as a **plain string literal**: double-quoted (single-quoted only if
the text contains a double quote), with no escapes and no concatenation.
`TestCatalogsMatchTheCode` (in `i18n/i18n_test.go`) reads these literals to
build `en.json`, and fails on a call it can't read.

| Where | How |
|---|---|
| Frontend script (`web/js`) | `t("Wish claimed.")`, with values in placeholders: `t("Remove {name}?", {name: escapeHTML(user.first_name)})` |
| A count | `tPlural(count, "{count} wish", "{count} wishes")`: the language's plural rules pick the form |
| An API `error` or `message` | `error(translateAPIMessage(result.error))`: unknown text passes through unchanged |
| Dates, durations | `formatDate(date, {month: "long", day: "numeric"})`, `x.toLocaleDateString(dateLocale())` (English pages keep the browser's conventions), `formatDuration(15, "minute")` |
| Page template (`web/html`) | `{{t .lang "My wishlists"}}`, escaped by `html/template` |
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

- Plurals have two forms, "one" and "other". Languages with more forms (Polish,
  Russian, ...) use "other" for all of them.
- API messages built from several parts, such as "Password login is disabled.
  Log in with …", stay in English.
- Numbers and prices keep their current format; the MCP server's texts for AI
  clients, and the logs, stay in English.
