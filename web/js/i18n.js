// Interface translations; the catalogs and their rules are described in the
// i18n package (i18n/i18n.go). Every page loads /locales/<language>.js right
// before this file, which defines:
//
//     I18N_LANGUAGE          the language the server rendered this page in
//     I18N_DEFAULT_LANGUAGE  the server's default language
//     I18N_LANGUAGES         every available language, [{tag, name}]
//     I18N_MESSAGES          this language's catalog, English text -> translation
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
// t() does no HTML escaping. Translations can't contain markup, quotes or
// "&" (the catalog tests refuse them), so they are safe in text and in any
// attribute, but parameters are inserted as given: escape them as the call
// site did before.

var LANGUAGE_COOKIE = "poenskelisten_language";
// Says the language cookie was set from the signed-in user's account (see
// setLanguageCookie). Only this script reads it.
var LANGUAGE_SOURCE_COOKIE = "poenskelisten_language_from";

// Should the catalog script fail to load, the page still works, in English.
// A var declared again keeps the value an earlier script gave it.
var I18N_LANGUAGE = typeof I18N_LANGUAGE === "string" ? I18N_LANGUAGE : "en";
var I18N_DEFAULT_LANGUAGE = typeof I18N_DEFAULT_LANGUAGE === "string" ? I18N_DEFAULT_LANGUAGE : "en";
var I18N_LANGUAGES = Array.isArray(I18N_LANGUAGES) ? I18N_LANGUAGES : [{tag: "en", name: "English"}];
var I18N_MESSAGES = typeof I18N_MESSAGES === "object" && I18N_MESSAGES !== null ? I18N_MESSAGES : {};

// Translate message, English text, into the page's language and fill its
// {placeholders} from params.
function t(message, params) {
    return fillPlaceholders(lookupMessage(message), params);
}

// Translate a message that depends on a count: one is the English text for
// a count of one, other for every other count. The language's plural rules
// pick the form, and {count} is filled in. Languages with more than these
// two forms get the "other" form for all of them.
function tPlural(count, one, other, params) {
    var form = "other";
    try {
        form = new Intl.PluralRules(I18N_LANGUAGE).select(count);
    } catch(e) {
        form = count === 1 ? "one" : "other";
    }
    var values = {count: count};
    for(var name in params) {
        if(Object.prototype.hasOwnProperty.call(params, name)) {
            values[name] = params[name];
        }
    }
    return fillPlaceholders(lookupMessage(form === "one" ? one : other), values);
}

// Translate an error or message the API sent. They are English text like the
// interface's own, but some are built from several parts; text the catalog
// doesn't know is returned unchanged, as is anything that isn't a string.
function translateAPIMessage(message) {
    if(typeof message !== "string") {
        return message;
    }
    return lookupMessage(message);
}

function lookupMessage(message) {
    if(Object.prototype.hasOwnProperty.call(I18N_MESSAGES, message)) {
        return I18N_MESSAGES[message];
    }
    return message;
}

// Replace each {name} in text with params[name]. A placeholder without a
// value stays as it is, so a missing parameter shows instead of vanishing.
function fillPlaceholders(text, params) {
    if(!params) {
        return text;
    }
    return text.replace(/\{([A-Za-z][A-Za-z0-9_]*)\}/g, function(placeholder, name) {
        if(Object.prototype.hasOwnProperty.call(params, name)) {
            return String(params[name]);
        }
        return placeholder;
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
        try {
            sessionStorage.removeItem(guard);
        } catch(e) {
            // Nothing to forget where session storage is unavailable.
        }
        return false;
    }
    if(!userLanguage) {
        if(!languageCookie() || cookieValue(LANGUAGE_SOURCE_COOKIE) !== "account") {
            return false;
        }
        if(I18N_LANGUAGE === I18N_DEFAULT_LANGUAGE) {
            setLanguageCookie("");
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
