package utilities

import (
	"aunefyren/poenskelisten/config"
	_ "aunefyren/poenskelisten/i18n/i18ntest" // adds the test language en-GB
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/models"
	"bufio"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

func init() {
	if logger.Log == nil {
		logger.Log = logrus.New()
	}
}

// fakeSMTPServer speaks just enough SMTP to satisfy github.com/go-mail/mail's
// Dialer: greeting, EHLO, MAIL FROM, RCPT TO, DATA, QUIT. No STARTTLS/AUTH is
// advertised, so the dialer sends the message in plain text over the loopback
// connection - exactly what SendSMTP* needs to exercise their success path
// without reaching a real mail server.
type fakeSMTPServer struct {
	addr string
	host string
	port int

	mu       sync.Mutex
	messages []string // accumulated DATA bodies, one per accepted message
}

func startFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start fake SMTP listener: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("failed to parse listener address: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse listener port: %v", err)
	}

	srv := &fakeSMTPServer{addr: ln.Addr().String(), host: host, port: port}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // listener closed
			}
			go srv.handle(conn)
		}
	}()

	return srv
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	writeLine := func(line string) {
		conn.Write([]byte(line + "\r\n"))
	}

	writeLine("220 fake.smtp ESMTP ready")

	var body strings.Builder
	inData := false

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")

		if inData {
			if line == "." {
				inData = false
				s.mu.Lock()
				s.messages = append(s.messages, body.String())
				s.mu.Unlock()
				body.Reset()
				writeLine("250 OK: message queued")
				continue
			}
			body.WriteString(line + "\n")
			continue
		}

		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			writeLine("250 fake.smtp Hello")
		case strings.HasPrefix(upper, "MAIL FROM"):
			writeLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO"):
			writeLine("250 OK")
		case upper == "DATA":
			inData = true
			writeLine("354 Start mail input; end with <CRLF>.<CRLF>")
		case upper == "QUIT":
			writeLine("221 Bye")
			return
		case upper == "RSET":
			writeLine("250 OK")
		default:
			writeLine("500 unrecognized command")
		}
	}
}

func (s *fakeSMTPServer) lastMessage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) == 0 {
		return ""
	}
	return s.messages[len(s.messages)-1]
}

func (s *fakeSMTPServer) messageCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages)
}

// configureTestSMTP points config.ConfigFile at the fake server and restores
// the original SMTP settings afterward.
func configureTestSMTP(t *testing.T, srv *fakeSMTPServer) {
	t.Helper()

	orig := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = orig })

	config.ConfigFile.SMTPHost = srv.host
	config.ConfigFile.SMTPPort = srv.port
	config.ConfigFile.SMTPUsername = ""
	config.ConfigFile.SMTPPassword = ""
	config.ConfigFile.SMTPFrom = "noreply@example.com"
	config.ConfigFile.PoenskelistenName = "Test App"
	config.ConfigFile.PoenskelistenEnvironment = "production"
	config.ConfigFile.PoenskelistenExternalURL = "https://wishlist.example.com"
}

func testUserForSMTP() models.User {
	email := "recipient@example.com"
	verificationCode := "ABC123"
	resetCode := "RESET123"
	user := models.User{
		FirstName:        "Ada",
		Email:            &email,
		VerificationCode: &verificationCode,
		ResetCode:        &resetCode,
	}
	user.ID = uuid.New()
	return user
}

func TestSendSMTPVerificationEmail(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	user := testUserForSMTP()

	if err := SendSMTPVerificationEmail(user); err != nil {
		t.Fatalf("SendSMTPVerificationEmail returned error: %v", err)
	}
	if srv.messageCount() != 1 {
		t.Fatalf("messageCount = %d, want 1", srv.messageCount())
	}
	if _, body := decodeSentMail(t, srv.lastMessage()); !strings.Contains(body, "<b>ABC123</b>") {
		t.Error("expected the verification code in the e-mail body")
	}
}

func TestSendSMTPVerificationEmailUsesTestAddressInTestEnvironment(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	config.ConfigFile.PoenskelistenEnvironment = "test"
	config.ConfigFile.PoenskelistenTestEmail = "sink@example.com"
	user := testUserForSMTP()

	if err := SendSMTPVerificationEmail(user); err != nil {
		t.Fatalf("SendSMTPVerificationEmail returned error: %v", err)
	}
	if srv.messageCount() != 1 {
		t.Fatalf("messageCount = %d, want 1", srv.messageCount())
	}
	if !strings.Contains(srv.lastMessage(), "sink@example.com") {
		t.Error("expected the test e-mail address to be used as the recipient, not the user's real address")
	}
}

func TestSendSMTPResetEmail(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	user := testUserForSMTP()

	if err := SendSMTPResetEmail(user); err != nil {
		t.Fatalf("SendSMTPResetEmail returned error: %v", err)
	}
	if _, body := decodeSentMail(t, srv.lastMessage()); !strings.Contains(body, "reset_code=RESET123") {
		t.Error("expected the reset link/code in the e-mail body")
	}
}

func TestSendSMTPDeletedClaimedWish(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	user := testUserForSMTP()
	wish := models.WishObject{Name: "A nice gift"}
	wishlist := models.WishlistUser{Name: "Birthday list"}
	wishlist.ID = uuid.New()

	if err := SendSMTPDeletedClaimedWish(user, wish, wishlist, false); err != nil {
		t.Fatalf("SendSMTPDeletedClaimedWish returned error: %v", err)
	}
	// Decoded: quoted-printable may wrap the raw body inside the name.
	if _, body := decodeSentMail(t, srv.lastMessage()); !strings.Contains(body, "Birthday list") {
		t.Error("expected the wishlist name in the e-mail body")
	}
	if strings.Contains(srv.lastMessage(), "released") {
		t.Error("a deleted wish's e-mail says the claim was released")
	}

	if err := SendSMTPDeletedClaimedWish(user, wish, wishlist, true); err != nil {
		t.Fatalf("SendSMTPDeletedClaimedWish returned error: %v", err)
	}
	if _, body := decodeSentMail(t, srv.lastMessage()); !strings.Contains(body, "Your claim on it has been released") {
		t.Errorf("e-mail lacks the released claim:\n%s", body)
	}
}

func TestSendSMTPOverclaimedWish(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	user := testUserForSMTP()
	wish := models.WishObject{Name: "Set of socks", Quantity: 2, ClaimedQuantity: 3}
	wishlist := models.WishlistUser{Name: "Birthday list"}
	wishlist.ID = uuid.New()

	if err := SendSMTPOverclaimedWish(user, wish, wishlist); err != nil {
		t.Fatalf("SendSMTPOverclaimedWish returned error: %v", err)
	}
	_, body := decodeSentMail(t, srv.lastMessage())
	for _, want := range []string{"Set of socks", "Birthday list", "now asks for 2, but 3 have been claimed"} {
		if !strings.Contains(body, want) {
			t.Errorf("e-mail body lacks %q:\n%s", want, body)
		}
	}
}

func TestSendSMTPWishWantedAgain(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)

	if err := SendSMTPWishWantedAgain(testUserForSMTP(), models.WishObject{Name: "Set of <socks>"}, models.WishlistUser{Name: "Birthday list"}); err != nil {
		t.Fatalf("SendSMTPWishWantedAgain returned error: %v", err)
	}
	_, body := decodeSentMail(t, srv.lastMessage())
	for _, want := range []string{"Set of &lt;socks&gt;", "Birthday list", "If you gave it already", "/claims"} {
		if !strings.Contains(body, want) {
			t.Errorf("e-mail body lacks %q:\n%s", want, body)
		}
	}
}

func TestSendSMTPJoinedClaim(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	user := testUserForSMTP()
	wish := models.WishObject{Name: "Bicycle"}
	wishlist := models.WishlistUser{Name: "Birthday list"}
	wishlist.ID = uuid.New()

	if err := SendSMTPJoinedClaim(user, wish, wishlist, "Kari"); err != nil {
		t.Fatalf("SendSMTPJoinedClaim returned error: %v", err)
	}
	_, body := decodeSentMail(t, srv.lastMessage())
	for _, want := range []string{"<b>Kari</b> has joined your claim", "Bicycle", "Birthday list"} {
		if !strings.Contains(body, want) {
			t.Errorf("e-mail body lacks %q:\n%s", want, body)
		}
	}

	if err := SendSMTPJoinedClaim(user, wish, wishlist, ""); err != nil {
		t.Fatalf("SendSMTPJoinedClaim returned error: %v", err)
	}
	if _, body := decodeSentMail(t, srv.lastMessage()); !strings.Contains(body, "Someone has joined your claim") {
		t.Errorf("e-mail without a name doesn't say someone joined:\n%s", body)
	}
}

func TestSendSMTPVerificationEmailDialFailure(t *testing.T) {
	orig := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = orig })

	// Nothing is listening on this port, so dialing must fail.
	config.ConfigFile.SMTPHost = "127.0.0.1"
	config.ConfigFile.SMTPPort = 1
	config.ConfigFile.SMTPFrom = "noreply@example.com"
	config.ConfigFile.PoenskelistenEnvironment = "production"
	user := testUserForSMTP()

	if err := SendSMTPVerificationEmail(user); err == nil {
		t.Error("expected an error when the SMTP server is unreachable")
	}
}

// TestSMTPSendersDialFailure covers the error return of every sender when the
// SMTP server can't be reached.
func TestSMTPSendersDialFailure(t *testing.T) {
	orig := config.ConfigFile
	t.Cleanup(func() { config.ConfigFile = orig })

	// Bind then close a listener so the port is known to have nothing on it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	config.ConfigFile.SMTPHost = "127.0.0.1"
	config.ConfigFile.SMTPPort = port
	config.ConfigFile.SMTPFrom = "noreply@example.com"
	config.ConfigFile.PoenskelistenEnvironment = "production"
	user := testUserForSMTP()

	if err := SendSMTPResetEmail(user); err == nil {
		t.Error("SendSMTPResetEmail: expected an error when the SMTP server is unreachable")
	}
	wishlist := models.WishlistUser{Name: "List"}
	if err := SendSMTPDeletedClaimedWish(user, models.WishObject{Name: "Gift"}, wishlist, false); err == nil {
		t.Error("SendSMTPDeletedClaimedWish: expected an error when the SMTP server is unreachable")
	}
	if err := SendSMTPOverclaimedWish(user, models.WishObject{Name: "Gift"}, wishlist); err == nil {
		t.Error("SendSMTPOverclaimedWish: expected an error when the SMTP server is unreachable")
	}
	if err := SendSMTPJoinedClaim(user, models.WishObject{Name: "Gift"}, wishlist, ""); err == nil {
		t.Error("SendSMTPJoinedClaim: expected an error when the SMTP server is unreachable")
	}
}

// TestSMTPSendersUseTestAddressInTestEnvironment makes sure the reset and
// deleted-claim mails, like the verification mail, never reach a real user
// address in the test environment.
func TestSMTPSendersUseTestAddressInTestEnvironment(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	config.ConfigFile.PoenskelistenEnvironment = "TEST"
	config.ConfigFile.PoenskelistenTestEmail = "sink@example.com"
	user := testUserForSMTP()

	if err := SendSMTPResetEmail(user); err != nil {
		t.Fatalf("SendSMTPResetEmail returned error: %v", err)
	}
	if msg := srv.lastMessage(); !strings.Contains(msg, "sink@example.com") || strings.Contains(msg, "recipient@example.com") {
		t.Errorf("reset mail not redirected to the test address:\n%s", msg)
	}

	wishlist := models.WishlistUser{Name: "List"}
	wishlist.ID = uuid.New()
	if err := SendSMTPDeletedClaimedWish(user, models.WishObject{Name: "Gift"}, wishlist, false); err != nil {
		t.Fatalf("SendSMTPDeletedClaimedWish returned error: %v", err)
	}
	if msg := srv.lastMessage(); !strings.Contains(msg, "sink@example.com") || strings.Contains(msg, "recipient@example.com") {
		t.Errorf("deleted-claim mail not redirected to the test address:\n%s", msg)
	}
	if err := SendSMTPOverclaimedWish(user, models.WishObject{Name: "Gift"}, wishlist); err != nil {
		t.Fatalf("SendSMTPOverclaimedWish returned error: %v", err)
	}
	if msg := srv.lastMessage(); !strings.Contains(msg, "sink@example.com") || strings.Contains(msg, "recipient@example.com") {
		t.Errorf("over-claimed mail not redirected to the test address:\n%s", msg)
	}
}

// decodeSentMail parses a raw DATA body into its decoded subject and body, so
// assertions aren't thrown off by RFC 2047 header encoding or quoted-printable
// line wrapping.
func decodeSentMail(t *testing.T, raw string) (subject string, body string) {
	t.Helper()

	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("failed to parse sent mail: %v\n%s", err, raw)
	}
	subject, err = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatalf("failed to decode subject: %v", err)
	}

	var reader io.Reader = msg.Body
	if strings.EqualFold(msg.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
		reader = quotedprintable.NewReader(msg.Body)
	}
	bodyBytes, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("failed to decode body: %v", err)
	}
	return subject, string(bodyBytes)
}

// TestSMTPSendersUseConfiguredAppName makes sure no mail falls back to the
// default "Pønskelisten" branding when the admin has renamed the app.
func TestSMTPSendersUseConfiguredAppName(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	config.ConfigFile.PoenskelistenName = "Ønskeløs & Co"
	user := testUserForSMTP()
	wishlist := models.WishlistUser{Name: "List"}
	wishlist.ID = uuid.New()

	senders := map[string]func() error{
		"verification": func() error { return SendSMTPVerificationEmail(user) },
		"reset":        func() error { return SendSMTPResetEmail(user) },
		"deleted claim": func() error {
			return SendSMTPDeletedClaimedWish(user, models.WishObject{Name: "Gift"}, wishlist, false)
		},
	}
	for name, send := range senders {
		if err := send(); err != nil {
			t.Fatalf("%s: send returned error: %v", name, err)
		}
		subject, body := decodeSentMail(t, srv.lastMessage())
		if !strings.Contains(subject, "Ønskeløs & Co") {
			t.Errorf("%s: subject %q doesn't contain the app name", name, subject)
		}
		if !strings.Contains(body, "Ønskeløs &amp; Co") {
			t.Errorf("%s: body doesn't contain the HTML-escaped app name:\n%s", name, body)
		}
		if strings.Contains(subject+body, "Pønske") {
			t.Errorf("%s: mail still mentions the default app name:\n%s\n%s", name, subject, body)
		}
	}
}

func TestSendSMTPWishlistTransferred(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	user := testUserForSMTP()
	wishlist := models.Wishlist{Name: "Birthday list"}
	wishlist.ID = uuid.New()

	if err := SendSMTPWishlistTransferred(user, wishlist, "Kari Nordmann"); err != nil {
		t.Fatalf("SendSMTPWishlistTransferred returned error: %v", err)
	}
	_, body := decodeSentMail(t, srv.lastMessage())
	for _, want := range []string{"<b>Kari Nordmann</b> has handed you the wishlist &#39;Birthday list&#39;", "they stay on as a collaborator", "/wishlists/" + wishlist.ID.String()} {
		if !strings.Contains(body, want) {
			t.Errorf("e-mail body lacks %q:\n%s", want, body)
		}
	}
}

// Each e-mail is written in its recipient's language: the one saved in their
// account, or the server's default when they have none (or one that is no
// longer available).
func TestSMTPSendersUseTheRecipientsLanguage(t *testing.T) {
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	wishlist := models.WishlistUser{Name: "Birthday list"}
	wishlist.ID = uuid.New()

	cases := []struct {
		name        string
		configured  string
		language    string
		send        func(models.User) error
		subject     string
		bodyContent []string
	}{
		{
			name:        "verification in the account's language",
			configured:  "",
			language:    "en-GB",
			send:        SendSMTPVerificationEmail,
			subject:     "PLEASE VERIFY YOUR Test App ACCOUNT",
			bodyContent: []string{"HELLO <b>Ada</b>!", "USING THIS CODE: <b>ABC123</b>"},
		},
		{
			name:        "verification in the default language",
			configured:  "en-GB",
			language:    "",
			send:        SendSMTPVerificationEmail,
			subject:     "PLEASE VERIFY YOUR Test App ACCOUNT",
			bodyContent: []string{"HELLO <b>Ada</b>!", "USING THIS CODE: <b>ABC123</b>"},
		},
		{
			name:        "language no longer available",
			configured:  "en-GB",
			language:    "klingon",
			send:        SendSMTPResetEmail,
			subject:     "Test App PASSWORD RESET REQUEST",
			bodyContent: []string{">THIS LINK</a>", "reset_code=RESET123"},
		},
		{
			name:       "deleted claim in the account's language",
			configured: "en-GB",
			language:   "en",
			send: func(user models.User) error {
				return SendSMTPDeletedClaimedWish(user, models.WishObject{Name: "A nice gift"}, wishlist, false)
			},
			subject:     "The wish you claimed on Test App has been deleted",
			bodyContent: []string{"Hello <b>Ada</b>!", "&#39;Birthday list&#39;", "&#39;A nice gift&#39;", ">this link</a>"},
		},
		{
			name:       "released claim",
			configured: "",
			language:   "en-GB",
			send: func(user models.User) error {
				return SendSMTPDeletedClaimedWish(user, models.WishObject{Name: "A nice gift"}, wishlist, true)
			},
			subject:     "THE WISH YOU CLAIMED ON Test App HAS BEEN DELETED",
			bodyContent: []string{"IT IS NO LONGER VISIBLE ON THE WISHLIST. YOUR CLAIM ON IT HAS BEEN RELEASED"},
		},
		{
			name:       "overclaimed wish",
			configured: "",
			language:   "en-GB",
			send: func(user models.User) error {
				return SendSMTPOverclaimedWish(user, models.WishObject{Name: "Socks", Quantity: 2, ClaimedQuantity: 3}, wishlist)
			},
			subject:     "A WISH YOU CLAIMED ON Test App NOW ASKS FOR FEWER",
			bodyContent: []string{"HELLO <b>Ada</b>!", "&#39;Socks&#39;", "NOW ASKS FOR 2, BUT 3 HAVE BEEN CLAIMED", ">THIS LINK</a>"},
		},
		{
			name:       "joined claim, joiner named",
			configured: "",
			language:   "en-GB",
			send: func(user models.User) error {
				return SendSMTPJoinedClaim(user, models.WishObject{Name: "Bicycle"}, wishlist, "Bob & Co")
			},
			subject:     "SOMEONE IS CHIPPING IN ON A WISH YOU CLAIMED ON Test App",
			bodyContent: []string{"<b>Bob &amp; Co</b> HAS JOINED YOUR CLAIM", "&#39;Bicycle&#39;"},
		},
		{
			name:       "joined claim, joiner hidden",
			configured: "",
			language:   "en-GB",
			send: func(user models.User) error {
				return SendSMTPJoinedClaim(user, models.WishObject{Name: "Bicycle"}, wishlist, "")
			},
			subject:     "SOMEONE IS CHIPPING IN ON A WISH YOU CLAIMED ON Test App",
			bodyContent: []string{"SOMEONE HAS JOINED YOUR CLAIM"},
		},
		{
			name:       "transferred wishlist",
			configured: "",
			language:   "en-GB",
			send: func(user models.User) error {
				transferred := models.Wishlist{Name: "Birthday list"}
				transferred.ID = wishlist.ID
				return SendSMTPWishlistTransferred(user, transferred, "Kari & Co")
			},
			subject:     "A WISHLIST ON Test App IS NOW YOURS",
			bodyContent: []string{"HELLO <b>Ada</b>!", "<b>Kari &amp; Co</b> HAS HANDED YOU THE WISHLIST &#39;Birthday list&#39;", "THEY STAY ON AS A COLLABORATOR", ">THIS LINK</a>"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config.ConfigFile.PoenskelistenLanguage = c.configured
			user := testUserForSMTP()
			user.Language = c.language
			if err := c.send(user); err != nil {
				t.Fatalf("send returned error: %v", err)
			}
			subject, body := decodeSentMail(t, srv.lastMessage())
			if subject != c.subject {
				t.Errorf("subject = %q, want %q", subject, c.subject)
			}
			for _, want := range c.bodyContent {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %q:\n%s", want, body)
				}
			}
		})
	}
}

func TestMailBody(t *testing.T) {
	cases := []struct {
		lang string
		want string
	}{
		{"en", "Hello<br><br>Bye"},
		{"en-GB", "Hello<br><br>Bye"},
		{"ar", `<div dir="rtl">Hello<br><br>Bye</div>`},
	}
	for _, c := range cases {
		if got := mailBody(c.lang, "Hello", "Bye"); got != c.want {
			t.Errorf("mailBody(%q) = %q, want %q", c.lang, got, c.want)
		}
	}
}

// The e-mails about a claim that came back, and about a bought gift whose wish
// is gone, link to "My claims", where there is something to do.
func TestSendSMTPAboutClaims(t *testing.T) {
	cases := map[string]struct {
		send func(models.User, models.WishObject, models.WishlistUser) error
		want string
	}{
		"resumed": {SendSMTPWishClaimResumed, "leave the claim on My claims"},
		"bought":  {SendSMTPBoughtWishRemoved, "If you gave it already"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			srv := startFakeSMTPServer(t)
			configureTestSMTP(t, srv)
			if err := c.send(testUserForSMTP(), models.WishObject{Name: "Set of <socks>"}, models.WishlistUser{Name: "Birthday list"}); err != nil {
				t.Fatal(err)
			}
			_, body := decodeSentMail(t, srv.lastMessage())
			for _, want := range []string{"Set of &lt;socks&gt;", "Birthday list", c.want, "/claims"} {
				if !strings.Contains(body, want) {
					t.Errorf("e-mail body lacks %q:\n%s", want, body)
				}
			}
		})
	}
}
