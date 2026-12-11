package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/i18n"
	"bytes"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// LanguageCookie is the cookie holding the language a browser chose; see
// i18n.LanguageCookie.
const LanguageCookie = i18n.LanguageCookie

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
// browser picked, or "" (the server's default). A cookie that came from
// another account, the previous user's on a shared computer, isn't a choice
// made by whoever is signing up, so it doesn't count.
func newAccountLanguage(ctx *gin.Context) string {
	if source, err := ctx.Cookie(i18n.LanguageSourceCookie); err == nil && source == "account" {
		return ""
	}
	return cookieLanguage(ctx)
}

// RequestLanguage is the language to answer a browser in: the one its
// language cookie names, or the default.
func RequestLanguage(ctx *gin.Context) string {
	if tag := cookieLanguage(ctx); tag != "" {
		return tag
	}
	return config.DefaultLanguage()
}

// APIGetLocaleScript serves /locales/<tag>.js, the catalog a page in that
// language loads before web/js/i18n.js. The URL names the language rather
// than the response varying with the cookie, so a cached copy is never
// served in the wrong language; no-cache plus the ETag keeps a translation
// update from waiting on a cache.
func APIGetLocaleScript(ctx *gin.Context) {
	file := ctx.Param("file")
	tag, isScript := strings.CutSuffix(file, ".js")
	if !isScript {
		ctx.String(http.StatusNotFound, "404 page not found")
		return
	}
	script, etag, found := i18n.ScriptWithETag(tag, config.DefaultLanguage())
	if !found {
		ctx.String(http.StatusNotFound, "404 page not found")
		return
	}

	ctx.Header("ETag", etag)
	ctx.Header("Cache-Control", "no-cache")
	ctx.Header("Content-Type", "application/javascript; charset=utf-8")
	http.ServeContent(ctx.Writer, ctx.Request, file, time.Time{}, bytes.NewReader(script))
}
