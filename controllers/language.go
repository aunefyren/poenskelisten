package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/models"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// LanguageCookie is the cookie holding the language a browser chose; see
// i18n.LanguageCookie.
const LanguageCookie = i18n.LanguageCookie

// LanguageVary is the Vary header of a response in the request's language,
// which RequestLanguage reads from these request headers.
const LanguageVary = "Cookie, Accept-Language"

// cookieLanguage returns the language the request's cookie names, if there
// is a catalog for it, and "" otherwise.
func cookieLanguage(ctx *gin.Context) string {
	value, err := ctx.Cookie(LanguageCookie)
	if err != nil {
		return ""
	}
	tag, _ := i18n.Match(value)
	return tag
}

// newAccountLanguage is the language a new account starts in: the one this
// browser picked, else the one its Accept-Language header asks for when that
// isn't the server's default, else "" (the default), so the account's
// e-mails come in the language its pages were shown in. A cookie that came
// from another account, the previous user's on a shared computer, isn't a
// choice made by whoever is signing up, so it doesn't count.
func newAccountLanguage(ctx *gin.Context) string {
	if source, err := ctx.Cookie(i18n.LanguageSourceCookie); err != nil || source != "account" {
		if tag := cookieLanguage(ctx); tag != "" {
			return tag
		}
	}
	if tag, ok := i18n.MatchAcceptLanguage(ctx.GetHeader("Accept-Language")); ok && tag != config.DefaultLanguage() {
		return tag
	}
	return ""
}

// languageCookieMaxAge keeps the language cookies a year, as web/js/i18n.js
// does.
const languageCookieMaxAge = 365 * 24 * 60 * 60

// syncLanguageCookie brings the browser's language cookie in line with the
// account signing in, as applyUserLanguage in web/js/i18n.js does after a
// page loads, so the first page after signing in is already in the
// account's language instead of reloading into it: the one saved in the
// account, else the server's default, marked as the account's either way. An
// account without a language means "the server's default", not "whatever
// this browser asks for", so a language picked here before signing in gives
// way too.
func syncLanguageCookie(ctx *gin.Context, user models.User) {
	setLanguageCookies(ctx, config.LanguageFor(user.Language), "account", languageCookieMaxAge)
}

// setLanguageCookies sets the language cookie and its source marker, or
// with a negative maxAge removes both. Not HttpOnly: web/js/i18n.js reads
// and sets them too.
func setLanguageCookies(ctx *gin.Context, tag string, source string, maxAge int) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	secure := cookieSecure(ctx)
	ctx.SetCookie(LanguageCookie, tag, maxAge, "/", "", secure, false)
	ctx.SetCookie(i18n.LanguageSourceCookie, source, maxAge, "/", "", secure, false)
}

// RequestLanguage is the language to answer a browser in: the one its
// language cookie names, else the best match for its Accept-Language
// header, else the default.
func RequestLanguage(ctx *gin.Context) string {
	cookie, _ := ctx.Cookie(LanguageCookie)
	return config.RequestLanguage(cookie, ctx.GetHeader("Accept-Language"))
}

// APIGetLocaleScript serves /locales/<tag>.js, the catalog a page in that
// language loads before web/js/i18n.js. The URL names the language rather
// than the response varying with the cookie, so a cached copy is never
// served in the wrong language; pages link to LocaleScriptURL, whose version
// keeps a translation update from waiting on a cache.
func APIGetLocaleScript(ctx *gin.Context) {
	tag, isScript := strings.CutSuffix(ctx.Param("file"), ".js")
	if !isScript {
		ctx.String(http.StatusNotFound, "404 page not found")
		return
	}
	script, found := i18n.ScriptFile(tag, config.DefaultLanguage())
	if !found {
		ctx.String(http.StatusNotFound, "404 page not found")
		return
	}
	script.ServeHTTP(ctx.Writer, ctx.Request)
}

// LocaleScriptURL is the versioned address of a language's catalog.
func LocaleScriptURL(lang string) string {
	path := "/locales/" + lang + ".js"
	script, found := i18n.ScriptFile(lang, config.DefaultLanguage())
	if !found {
		return path
	}
	return script.URL(path)
}
