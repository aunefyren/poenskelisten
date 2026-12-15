// Interface translations, done by i18next (web/js/vendor/i18next.min.js);
// the catalogs and their rules are described in the i18n package
// (i18n/i18n.go). Every page loads i18next, then /locales/<language>.js,
// then this file, before any other script. The catalog script defines:
//
//     I18N_LANGUAGE          the language the server rendered this page in
//     I18N_DEFAULT_LANGUAGE  the server's default language
//     I18N_LANGUAGES         every available language, [{tag, name}]
//     I18N_RESOURCES         i18next resources: this language's catalog, and
//                            the English plural forms as the fallback
//
// A message's key is its English text, so English needs no catalog and any
// message a catalog lacks shows in English.
//
// t() takes that English text as one plain string literal, double-quoted
// (single-quoted only if the text holds a double quote), with no escapes and
// no concatenation: TestCatalogsMatchTheCode in i18n/i18n_test.go finds the
// messages by reading the literals, and fails on a call it can't read.
// Dynamic parts go in {placeholders}:
//
//     error(t("Failed to remove {name}.", {name: escapeHTML(user.name)}));
//
// A text whose words depend on a number goes through tPlural, with the
// English forms for one and for any other count as literals; its catalog key
// is the second, with a suffix per plural category of the language (_one,
// _few, _many, _other...), and i18next picks the form:
//
//     tPlural(count, "{count} wishlist you can't see", "{count} wishlists you can't see")
//
// Where the same English text means different things, the call names the
// meaning, as a literal, and the key gets that suffix ("Open_verb"):
//
//     t("Open", {context: "verb"})
//
// t() does no HTML escaping. Translations can't contain markup, quotes or
// "&" (the catalog tests refuse them), so they are safe in text and in any
// attribute, but parameters are inserted as given: escape them as the call
// site did before.

var LANGUAGE_COOKIE = "poenskelisten_language";
// Says the language cookie was set from the signed-in user's account (see
// setLanguageCookie). The server reads it too: a new account ignores a
// cookie that came from another account (i18n.LanguageSourceCookie).
var LANGUAGE_SOURCE_COOKIE = "poenskelisten_language_from";

// Should the catalog script fail to load, the page still works, in English.
// A var declared again keeps the value an earlier script gave it.
var I18N_LANGUAGE = typeof I18N_LANGUAGE === "string" ? I18N_LANGUAGE : "en";
var I18N_DEFAULT_LANGUAGE = typeof I18N_DEFAULT_LANGUAGE === "string" ? I18N_DEFAULT_LANGUAGE : "en";
var I18N_LANGUAGES = Array.isArray(I18N_LANGUAGES) ? I18N_LANGUAGES : [{tag: "en", name: "English"}];
var I18N_RESOURCES = typeof I18N_RESOURCES === "object" && I18N_RESOURCES !== null ? I18N_RESOURCES : {};

// The i18next instance, or null where it didn't load: then t() shows the
// English text, its placeholders filled.
var I18N = null;
if(typeof i18next !== "undefined") {
    I18N = i18next.createInstance();
    I18N.init({
        lng: I18N_LANGUAGE,
        fallbackLng: "en",
        resources: I18N_RESOURCES,
        // Ready as soon as this script has run, like the page's own scripts
        // expect.
        initAsync: false,
        // English sentences are the keys, dots, colons and all.
        keySeparator: false,
        nsSeparator: false,
        returnNull: false,
        returnEmptyString: false,
        interpolation: {
            // {name}, as the catalogs and the Go side write placeholders;
            // i18next's default, doubled braces, is what the server's
            // templates take for their own.
            prefix: "{",
            suffix: "}",
            // Callers escape their parameters, as they did before.
            escapeValue: false,
            // No nesting: "$t(" is refused in the catalogs, and this
            // prefix never occurs in text.
            nestingPrefix: "\u0000$t(",
            nestingSuffix: ")\u0000",
            // No formats either: with { and } as markers, i18next would read
            // {a, number} as a placeholder with a format, which the Go side
            // (i18n.Fill) leaves as text. A separator that never occurs in
            // text keeps the browser and the server reading messages alike.
            formatSeparator: "\u0000,\u0000",
            // A placeholder without a value stays as it is, so a missing
            // parameter shows instead of vanishing.
            missingInterpolationHandler: function(text, value) {
                return value[0];
            }
        }
    });
}

// Translate message, English text, into the page's language and fill its
// {placeholders} from params. params.context, a literal, names the meaning
// of an English text that has more than one.
function t(message, params) {
    if(!I18N) {
        return fillPlaceholders(message, params);
    }
    var options = {replace: params || {}};
    if(params && typeof params.context === "string") {
        options.context = params.context;
    }
    return I18N.t(message, options);
}

// Translate a message that depends on a count: one is the English text for
// a count of one, other for every other count, and the key is other. The
// language's plural rules pick the form, and {count} is filled in.
function tPlural(count, one, other, params) {
    // i18next picks a plural form only for a number; "2" would fall back to
    // English.
    count = Number(count);
    var values = {};
    for(var name in params) {
        if(Object.prototype.hasOwnProperty.call(params, name)) {
            values[name] = params[name];
        }
    }
    // The count picks the form; {count} shows it as the language writes
    // numbers.
    values.count = formatNumber(count);
    if(!I18N || !I18N.exists(other, {count: count})) {
        // No catalog has it, not even English's (its script didn't load):
        // the English forms the call gives.
        return fillPlaceholders(count === 1 ? one : other, values);
    }
    return I18N.t(other, {count: count, replace: values});
}

// Translate an error or message the API sent. They are English text like the
// interface's own, but some are built from several parts; text the catalog
// doesn't know is returned unchanged, as is anything that isn't a string.
function translateAPIMessage(message) {
    if(typeof message !== "string" || !I18N) {
        return message;
    }
    return I18N.t(message, {replace: {}});
}

// Replace each {name} in text with params[name], where i18next is missing,
// as i18next does: a placeholder without a value (or an undefined one) stays
// as it is, and null gives "".
function fillPlaceholders(text, params) {
    if(!params) {
        return text;
    }
    return text.replace(/\{([A-Za-z][A-Za-z0-9_]*)\}/g, function(placeholder, name) {
        if(!Object.prototype.hasOwnProperty.call(params, name) || params[name] === undefined) {
            return placeholder;
        }
        return params[name] === null ? "" : String(params[name]);
    });
}

// Format a date in the page's language; options are Intl.DateTimeFormat's.
// Something that isn't a valid date comes back as text rather than throwing.
function formatDate(date, options) {
    try {
        return new Intl.DateTimeFormat(I18N_LANGUAGE, options).format(date);
    } catch(e) {
        return String(date);
    }
}

// A number as the page's language writes it: "1 234,5" in French. English
// pages keep writing numbers as before translation ("1234.5"), without
// digit grouping. Something that isn't a finite number comes back as text.
function formatNumber(number) {
    if(typeof number !== "number" || !isFinite(number)) {
        return String(number);
    }
    try {
        return new Intl.NumberFormat(I18N_LANGUAGE, {maximumFractionDigits: 2, useGrouping: I18N_LANGUAGE !== "en"}).format(number);
    } catch(e) {
        return String(number);
    }
}

// The locale numeric dates are written in (toLocaleDateString(dateLocale())):
// the page's language, except on English pages, which keep following the
// browser's own conventions as they always have.
function dateLocale() {
    return I18N_LANGUAGE === "en" ? undefined : I18N_LANGUAGE;
}

// "15 minutes", "1 day" in the page's language. unit is one Intl knows,
// such as "minute", "hour" or "day". Digits aren't grouped ("1440 minutes"),
// as before translation.
function formatDuration(count, unit) {
    try {
        return new Intl.NumberFormat(I18N_LANGUAGE, {style: "unit", unit: unit, unitDisplay: "long", useGrouping: false}).format(count);
    } catch(e) {
        return count + " " + unit + (count === 1 ? "" : "s");
    }
}

function isAvailableLanguage(tag) {
    for(var i = 0; i < I18N_LANGUAGES.length; i++) {
        if(I18N_LANGUAGES[i].tag === tag) {
            return true;
        }
    }
    return false;
}

function languageName(tag) {
    for(var i = 0; i < I18N_LANGUAGES.length; i++) {
        if(I18N_LANGUAGES[i].tag === tag) {
            return I18N_LANGUAGES[i].name;
        }
    }
    return tag;
}

// Remember the language this browser uses; an empty tag forgets it, so pages
// follow the server's default again. SameSite=Lax, unlike the session
// cookies, so the language also applies when following a link to a public
// wishlist from another site. fromAccount marks a language set from the
// signed-in user's account rather than picked in this browser before signing
// in; only such a cookie follows the account back to the server's default.
function setLanguageCookie(tag, fromAccount) {
    if(tag) {
        document.cookie = LANGUAGE_COOKIE + "=" + encodeURIComponent(tag) + "; max-age=31536000; path=/; samesite=lax";
    } else {
        document.cookie = LANGUAGE_COOKIE + "=; max-age=0; path=/; samesite=lax";
    }
    if(tag && fromAccount) {
        document.cookie = LANGUAGE_SOURCE_COOKIE + "=account; max-age=31536000; path=/; samesite=lax";
    } else {
        document.cookie = LANGUAGE_SOURCE_COOKIE + "=; max-age=0; path=/; samesite=lax";
    }
}

// Switch this browser to another language and reload the page in it;
// fromAccount as for setLanguageCookie.
function switchLanguage(tag, fromAccount) {
    setLanguageCookie(tag, fromAccount);
    window.location.reload();
}

// Bring the page in line with the language saved in the signed-in user's
// account. Pages render in the browser's cookie language before the user is
// known, so on a device where the cookie says otherwise this sets it and
// reloads once. An account without a language keeps a language picked in
// this browser, but drops one an earlier account language set, so going
// back to the server's default reaches every device. Returns true when it
// reloads. The session flag stops a loop in a browser that won't keep the
// cookie.
function applyUserLanguage(userLanguage) {
    var guard = "language_reload";
    if(userLanguage && !isAvailableLanguage(userLanguage)) {
        // No catalog for it any more: the account follows the default.
        userLanguage = "";
    }
    if(userLanguage === I18N_LANGUAGE) {
        // In step again: a later change of language may reload once more.
        forgetReload(guard);
        return false;
    }
    if(!userLanguage) {
        if(!languageCookie() || cookieValue(LANGUAGE_SOURCE_COOKIE) !== "account") {
            return false;
        }
        if(I18N_LANGUAGE === I18N_DEFAULT_LANGUAGE) {
            setLanguageCookie("");
            forgetReload(guard);
            return false;
        }
        if(!reloadOnce(guard, I18N_DEFAULT_LANGUAGE)) {
            return false;
        }
        switchLanguage("");
        return true;
    }
    if(!reloadOnce(guard, userLanguage)) {
        return false;
    }
    switchLanguage(userLanguage, true);
    return true;
}

// Forget an earlier reload, now that the page is in step with the account.
function forgetReload(guard) {
    try {
        sessionStorage.removeItem(guard);
    } catch(e) {
        // Nothing to forget where session storage is unavailable.
    }
}

// Whether the page may reload into language: false when it already tried in
// this session, or where session storage is unavailable.
function reloadOnce(guard, language) {
    try {
        if(sessionStorage.getItem(guard) === language) {
            return false;
        }
        sessionStorage.setItem(guard, language);
    } catch(e) {
        return false;
    }
    return true;
}

// The language this browser's cookie names, or "" without one.
function languageCookie() {
    return cookieValue(LANGUAGE_COOKIE);
}

// The value of this page's cookie name, or "" without one.
function cookieValue(name) {
    var cookies = document.cookie ? document.cookie.split("; ") : [];
    for(var i = 0; i < cookies.length; i++) {
        var separator = cookies[i].indexOf("=");
        if(separator > 0 && cookies[i].substring(0, separator) === name) {
            try {
                return decodeURIComponent(cookies[i].substring(separator + 1));
            } catch(e) {
                return "";
            }
        }
    }
    return "";
}
