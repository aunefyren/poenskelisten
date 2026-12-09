package utilities

import (
	"aunefyren/poenskelisten/config"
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
	m.SetHeader("Subject", "Please verify your "+config.ConfigFile.PoenskelistenName+" account")
	m.SetBody("text/html", "Hello <b>"+user.FirstName+"</b>!<br><br>Someone created a "+htmlAppName()+" account using your e-mail. If this wasn't you, please ignore this e-mail.<br><br>To verify the new account, visit "+htmlAppName()+" and verify the account using this code: <b>"+*user.VerificationCode+"</b>.")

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
	m.SetHeader("Subject", config.ConfigFile.PoenskelistenName+" password reset request")
	m.SetBody("text/html", "Hello <b>"+user.FirstName+"</b>!<br><br>Someone attempted a password change on your "+htmlAppName()+" account. If this wasn't you, please ignore this e-mail.<br><br>To reset your password, visit "+htmlAppName()+" using <a href='"+link+"' target='_blank'>this link</a>.")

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
	released := ""
	if claimReleased {
		released = " Your claim on it has been released, so you are no longer down as buying it."
	}

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", "The wish you claimed on "+config.ConfigFile.PoenskelistenName+" has been deleted")
	m.SetBody("text/html", "Hello <b>"+user.FirstName+"</b>!<br><br>Someone who manages the wishlist '"+wishlist.Name+"' has deleted the wish '"+wish.Name+"'. We are telling you this because you claimed this gift. It is no longer visible on the wishlist."+released+"<br><br>To see the wishlist, visit "+htmlAppName()+" using <a href='"+link+"' target='_blank'>this link</a>.")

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
	m.SetHeader("Subject", "A wish you claimed on "+config.ConfigFile.PoenskelistenName+" now asks for fewer")
	m.SetBody("text/html", "Hello <b>"+user.FirstName+"</b>!<br><br>The wish '"+wish.Name+"' on the wishlist '"+wishlist.Name+"' now asks for "+strconv.Itoa(wish.Quantity)+", but "+strconv.Itoa(wish.ClaimedQuantity)+" have been claimed. We are telling you this because you claimed some of them, so you may want to check with the other claimers before you buy yours.<br><br>To see the wishlist, visit "+htmlAppName()+" using <a href='"+link+"' target='_blank'>this link</a>.")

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
	who := "Someone"
	if joinerName != "" {
		who = "<b>" + html.EscapeString(joinerName) + "</b>"
	}

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", "Someone is chipping in on a wish you claimed on "+config.ConfigFile.PoenskelistenName)
	m.SetBody("text/html", "Hello <b>"+user.FirstName+"</b>!<br><br>"+who+" has joined your claim on the wish '"+wish.Name+"' on the wishlist '"+wishlist.Name+"', so you are buying it together.<br><br>To see the wishlist, visit "+htmlAppName()+" using <a href='"+link+"' target='_blank'>this link</a>.")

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

	m := mail.NewMessage()
	m.SetAddressHeader("From", config.ConfigFile.SMTPFrom, config.ConfigFile.PoenskelistenName)
	m.SetHeader("To", *user.Email)
	m.SetHeader("Subject", "A wishlist on "+config.ConfigFile.PoenskelistenName+" is now yours")
	m.SetBody("text/html", "Hello <b>"+html.EscapeString(user.FirstName)+"</b>!<br><br><b>"+html.EscapeString(fromName)+"</b> has handed you the wishlist '"+html.EscapeString(wishlist.Name)+"'. You are now its owner, and they stay on as a collaborator.<br><br>To see the wishlist, visit "+htmlAppName()+" using <a href='"+html.EscapeString(link)+"' target='_blank'>this link</a>.")

	d := mail.NewDialer(config.ConfigFile.SMTPHost, config.ConfigFile.SMTPPort, config.ConfigFile.SMTPUsername, config.ConfigFile.SMTPPassword)
	return d.DialAndSend(m)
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
