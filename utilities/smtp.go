package utilities

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/models"
	"html"
	"strconv"
	"strings"

	"github.com/go-mail/mail"
)

func SendSMTPVerificationEmail(user models.User) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	lang := config.LanguageFor(user.Language)
	m.SetHeader("Subject", i18n.T(lang, "Please verify your {appName} account", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		i18n.HTML(lang, "Someone created a {appName} account using your e-mail. If this wasn't you, please ignore this e-mail.", "appName", htmlAppName()),
		i18n.HTML(lang, "To verify the new account, visit {appName} and verify the account using this code: {code}.", "appName", htmlAppName(), "code", "<b>"+html.EscapeString(*user.VerificationCode)+"</b>"),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)

	// Send the email
	err := d.DialAndSend(m)
	if err != nil {
		return err
	}

	return nil
}

func SendSMTPResetEmail(user models.User) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := PasswordResetLink(*user.ResetCode)

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	lang := config.LanguageFor(user.Language)
	m.SetHeader("Subject", i18n.T(lang, "{appName} password reset request", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		i18n.HTML(lang, "Someone attempted a password change on your {appName} account. If this wasn't you, please ignore this e-mail.", "appName", htmlAppName()),
		i18n.HTML(lang, "To reset your password, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)

	// Send the email
	err := d.DialAndSend(m)
	if err != nil {
		return err
	}

	return nil
}

// SendSMTPDeletedClaimedWish tells someone on a claim of a wish that it is
// gone from the wishlists they can see. claimReleased adds that their claim
// was released, which happens when the wish lives on elsewhere: it would
// otherwise go on holding units there.
func SendSMTPDeletedClaimedWish(user models.User, wish models.WishObject, wishlist models.WishlistUser, claimReleased bool) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := config.ConfigFile.PoenskelistenExternalURL + "/wishlists/" + wishlist.ID.String()
	lang := config.LanguageFor(user.Language)
	names := []string{"wishlist", html.EscapeString(wishlist.Name), "wish", html.EscapeString(wish.Name)}
	deleted := i18n.HTML(lang, "Someone who manages the wishlist '{wishlist}' has deleted the wish '{wish}'. We are telling you this because you claimed this gift. It is no longer visible on the wishlist.", names...)
	if claimReleased {
		deleted = i18n.HTML(lang, "Someone who manages the wishlist '{wishlist}' has deleted the wish '{wish}'. We are telling you this because you claimed this gift. It is no longer visible on the wishlist. Your claim on it has been released, so you are no longer down as buying it.", names...)
	}

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", i18n.T(lang, "The wish you claimed on {appName} has been deleted", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		deleted,
		i18n.HTML(lang, "To see the wishlist, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)

	// Send the email
	err := d.DialAndSend(m)
	if err != nil {
		return err
	}

	return nil
}

// SendSMTPOverclaimedWish tells someone on a claim of a wish that its owner
// now wants fewer than have been claimed. wish carries the new Quantity and
// the units claimed in ClaimedQuantity.
func SendSMTPOverclaimedWish(user models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := config.ConfigFile.PoenskelistenExternalURL + "/wishlists/" + wishlist.ID.String()

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	lang := config.LanguageFor(user.Language)
	m.SetHeader("Subject", i18n.T(lang, "A wish you claimed on {appName} now asks for fewer", "appName", config.ConfigFile.PoenskelistenName))
	// More have been claimed than the wish asks for, which is at least one:
	// the count of claimed units is always plural.
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		i18n.HTMLPlural(lang, wish.ClaimedQuantity, "The wish '{wish}' on the wishlist '{wishlist}' now asks for {quantity}, but {count} has been claimed. We are telling you this because you claimed some of them, so you may want to check with the other claimers before you buy yours.", "The wish '{wish}' on the wishlist '{wishlist}' now asks for {quantity}, but {count} have been claimed. We are telling you this because you claimed some of them, so you may want to check with the other claimers before you buy yours.", "wish", html.EscapeString(wish.Name), "wishlist", html.EscapeString(wishlist.Name), "quantity", strconv.Itoa(wish.Quantity)),
		i18n.HTML(lang, "To see the wishlist, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
}

// SendSMTPWishWantedAgain tells someone who was on a claim of a wish that it
// can be claimed again. Whoever manages the wish doesn't know it was claimed,
// so the e-mail doesn't read as if they missed the gift.
func SendSMTPWishWantedAgain(user models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	lang := config.LanguageFor(user.Language)
	return sendAboutClaim(user,
		i18n.T(lang, "A wish you claimed on {appName} can be claimed again", "appName", config.ConfigFile.PoenskelistenName),
		i18n.HTML(lang, "Someone who manages the wishlist '{wishlist}' has put the wish '{wish}' back on it, so it can be claimed again. They don't know that you had claimed it. If you are still giving it, choose “Still giving it” on My claims before someone else claims it. If you gave it already, say so there.", "wishlist", html.EscapeString(wishlist.Name), "wish", html.EscapeString(wish.Name)))
}

// SendSMTPWishReceivedEarly tells someone who was on a claim of a wish that it
// was marked as received before its occasion, so they don't buy it too.
func SendSMTPWishReceivedEarly(user models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	lang := config.LanguageFor(user.Language)
	return sendAboutClaim(user,
		i18n.T(lang, "A wish you claimed on {appName} has been received", "appName", config.ConfigFile.PoenskelistenName),
		i18n.HTML(lang, "Someone who manages the wishlist '{wishlist}' has marked the wish '{wish}' as received. They don't know that you had claimed it. If you haven't bought it yet, you no longer need to. If you gave it already, say so on My claims.", "wishlist", html.EscapeString(wishlist.Name), "wish", html.EscapeString(wish.Name)))
}

// SendSMTPWishClaimRestored tells someone that their claim of a wish is back,
// as the wish was marked as received by mistake.
func SendSMTPWishClaimRestored(user models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	lang := config.LanguageFor(user.Language)
	return sendAboutClaim(user,
		i18n.T(lang, "Your claim on {appName} is back", "appName", config.ConfigFile.PoenskelistenName),
		i18n.HTML(lang, "The wish '{wish}' on the wishlist '{wishlist}' had been marked as received by mistake. It is wanted after all, and your claim on it is back as it was. If you no longer plan to give it, release your claim so that someone else can.", "wishlist", html.EscapeString(wishlist.Name), "wish", html.EscapeString(wish.Name)))
}

// SendSMTPWishClaimResumed tells someone on a shared claim that it is live
// again, as someone else on it is still giving the gift. That person isn't
// named: the two may not be shown to each other.
func SendSMTPWishClaimResumed(user models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	lang := config.LanguageFor(user.Language)
	return sendAboutClaim(user,
		i18n.T(lang, "Your claim on {appName} is back", "appName", config.ConfigFile.PoenskelistenName),
		i18n.HTML(lang, "Someone you were buying the wish '{wish}' on the wishlist '{wishlist}' with is still giving it, so the claim you share is back as it was. If you no longer want to take part, leave the claim on My claims.", "wishlist", html.EscapeString(wishlist.Name), "wish", html.EscapeString(wish.Name)))
}

// SendSMTPBoughtWishRemoved tells someone who had bought a wish that it is
// gone from the wishlist, and that only they can say whether they gave it.
func SendSMTPBoughtWishRemoved(user models.User, wish models.WishObject, wishlist models.WishlistUser) error {
	lang := config.LanguageFor(user.Language)
	return sendAboutClaim(user,
		i18n.T(lang, "The wish you claimed on {appName} has been deleted", "appName", config.ConfigFile.PoenskelistenName),
		i18n.HTML(lang, "Someone who manages the wishlist '{wishlist}' has deleted the wish '{wish}'. They don't know that you had claimed and bought it. It is no longer visible on the wishlist. If you gave it already, say so on My claims.", "wishlist", html.EscapeString(wishlist.Name), "wish", html.EscapeString(wish.Name)))
}

// sendAboutClaim sends an e-mail of one paragraph, which is HTML, with a link
// to the "My claims" page.
func sendAboutClaim(user models.User, subject string, paragraph string) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}
	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	lang := config.LanguageFor(user.Language)
	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", subject)
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		paragraph,
		i18n.HTML(lang, "To see your claims, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, config.ConfigFile.PoenskelistenExternalURL+"/claims")),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
}

// SendSMTPJoinedClaim tells the organizer of a shared claim that someone
// joined it. joinerName is empty when the joiner mustn't be named to the
// organizer (they can't see the wishlist named here).
func SendSMTPJoinedClaim(user models.User, wish models.WishObject, wishlist models.WishlistUser, joinerName string) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := config.ConfigFile.PoenskelistenExternalURL + "/wishlists/" + wishlist.ID.String()
	lang := config.LanguageFor(user.Language)
	joined := i18n.HTML(lang, "Someone has joined your claim on the wish '{wish}' on the wishlist '{wishlist}', so you are buying it together.", "wish", html.EscapeString(wish.Name), "wishlist", html.EscapeString(wishlist.Name))
	if joinerName != "" {
		joined = i18n.HTML(lang, "{name} has joined your claim on the wish '{wish}' on the wishlist '{wishlist}', so you are buying it together.", "name", "<b>"+html.EscapeString(joinerName)+"</b>", "wish", html.EscapeString(wish.Name), "wishlist", html.EscapeString(wishlist.Name))
	}

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", i18n.T(lang, "Someone is chipping in on a wish you claimed on {appName}", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		joined,
		i18n.HTML(lang, "To see the wishlist, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
}

// SendSMTPAddedToClaim tells user that organizerName put them on their claim
// of the wish, so they are buying it together.
func SendSMTPAddedToClaim(user models.User, wish models.WishObject, wishlist models.WishlistUser, organizerName string) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := config.ConfigFile.PoenskelistenExternalURL + "/claims"
	lang := config.LanguageFor(user.Language)

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", i18n.T(lang, "You're buying a gift together with someone on {appName}", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		i18n.HTML(lang, "{name} has added you to their claim on the wish '{wish}' on the wishlist '{wishlist}', so you are buying it together.", "name", "<b>"+html.EscapeString(organizerName)+"</b>", "wish", html.EscapeString(wish.Name), "wishlist", html.EscapeString(wishlist.Name)),
		i18n.HTML(lang, "To see the gift and what each of you pays, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
}

// SendSMTPRemovedFromClaim tells user that organizerName took them off their
// claim of the wish, so they are no longer buying it together.
func SendSMTPRemovedFromClaim(user models.User, wish models.WishObject, wishlist models.WishlistUser, organizerName string) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := config.ConfigFile.PoenskelistenExternalURL + "/wishlists/" + wishlist.ID.String()
	lang := config.LanguageFor(user.Language)

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", i18n.T(lang, "You're no longer buying a gift together with someone on {appName}", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		i18n.HTML(lang, "{name} has taken you off their claim on the wish '{wish}' on the wishlist '{wishlist}', so you are no longer buying it together.", "name", "<b>"+html.EscapeString(organizerName)+"</b>", "wish", html.EscapeString(wish.Name), "wishlist", html.EscapeString(wishlist.Name)),
		i18n.HTML(lang, "To see the wishlist, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
}

// SendSMTPWishlistTransferred tells user that fromName handed them the
// wishlist, which is now theirs.
func SendSMTPWishlistTransferred(user models.User, wishlist models.Wishlist, fromName string) error {
	if strings.ToLower(config.ConfigFile.PoenskelistenEnvironment) == "test" {
		user.Email = &config.ConfigFile.PoenskelistenTestEmail
	}

	logger.Log.Debug("sending e-mail to: " + *user.Email + ".")

	link := config.ConfigFile.PoenskelistenExternalURL + "/wishlists/" + wishlist.ID.String()
	lang := config.LanguageFor(user.Language)

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", i18n.T(lang, "A wishlist on {appName} is now yours", "appName", config.ConfigFile.PoenskelistenName))
	m.SetBody("text/html", mailBody(lang,
		mailGreeting(lang, user),
		i18n.HTML(lang, "{name} has handed you the wishlist '{wishlist}'. You are now its owner, and they stay on as a collaborator.", "name", "<b>"+html.EscapeString(fromName)+"</b>", "wishlist", html.EscapeString(wishlist.Name)),
		i18n.HTML(lang, "To see the wishlist, visit {appName} using {link}.", "appName", htmlAppName(), "link", mailLink(lang, link)),
	))

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
}

// The e-mails are written in the recipient's language: the one saved in
// their account, or the server's default (config.LanguageFor).

// mailBody joins an e-mail's paragraphs, written in lang. A right-to-left
// language's are wrapped in a <div dir="rtl">, so mail clients lay them out
// right to left; others are left as they were.
func mailBody(lang string, paragraphs ...string) string {
	body := strings.Join(paragraphs, "<br><br>")
	if i18n.Direction(lang) == "rtl" {
		return `<div dir="rtl">` + body + `</div>`
	}
	return body
}

func mailGreeting(lang string, user models.User) string {
	return i18n.HTML(lang, "Hello {name}!", "name", "<b>"+html.EscapeString(user.FirstName)+"</b>")
}

// mailLink is the "this link" anchor the e-mails point to a page with.
func mailLink(lang string, url string) string {
	return "<a href='" + html.EscapeString(url) + "' target='_blank'>" + i18n.HTML(lang, "this link") + "</a>"
}

// htmlAppName is the configured app name, escaped for an HTML mail body. The
// name is set by the admin and isn't run through ValidateTextCharacters.
func htmlAppName() string {
	return html.EscapeString(config.ConfigFile.PoenskelistenName)
}

// PasswordResetLink is the page a user opens to choose a new password with a
// reset code, whether the code was e-mailed or issued with -resetpassword.
func PasswordResetLink(resetCode string) string {
	return config.ConfigFile.PoenskelistenExternalURL + "/login?reset_code=" + resetCode
}
