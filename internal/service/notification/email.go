package notificationservice

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
)

const (
	emailType = "email"
	// DefaultSubject is the subject of a message with no subject template and an empty body.
	DefaultSubject = "Notification from Backend.AI"
	// maxSubjectRunes keeps the subject header within the line length of a mail.
	maxSubjectRunes = 200
	authPlain       = "PLAIN"
	authLogin       = "LOGIN"
	authCRAMMD5     = "CRAM-MD5"
	maxPort         = 65535
)

// emailSettings is the `settings` of an email channel. A use_tls or timeout_seconds left out
// takes its default: TLS on, and the default timeout of the webhook.
type emailSettings struct {
	SMTPHost        string   `json:"smtp_host"`
	SMTPPort        int      `json:"smtp_port"`
	UseTLS          *bool    `json:"use_tls"`
	TimeoutSeconds  int      `json:"timeout_seconds"`
	FromEmail       string   `json:"from_email"`
	ToEmails        []string `json:"to_emails"`
	SubjectTemplate string   `json:"subject_template"`
	Username        string   `json:"username"`
}

// emailSecret is the `secret` of an email channel.
type emailSecret struct {
	Password string `json:"password"`
}

// Email sends a message as a mail to the addresses of an email channel through its SMTP server.
// With use_tls it upgrades the connection with STARTTLS before it logs in. The login is PLAIN,
// LOGIN or CRAM-MD5, in that order, as the server offers. It logs in when the settings have a
// username and the secret a password. PLAIN and LOGIN send the password in the clear, so a
// connection with no TLS to a host other than localhost is refused when it needs one of them;
// CRAM-MD5 is the only login it uses there. Build it with NewEmail.
type Email struct {
	tlsConfig *tls.Config
	hello     string
}

// EmailOptions tune the Email. A zero field takes the default.
type EmailOptions struct {
	// TLSConfig is the config of the TLS connections. The default is the system roots with TLS
	// 1.2 or later. The server name of the config is the SMTP host when it is empty.
	TLSConfig *tls.Config
	// Hello is the name the sender gives in EHLO. The default is the host name of the machine,
	// and localhost when it has none.
	Hello string
}

const fallbackHello = "localhost"

// NewEmail returns an Email.
func NewEmail(opts EmailOptions) *Email {
	hello := opts.Hello
	if hello == "" {
		if name, err := os.Hostname(); err == nil && name != "" {
			hello = name
		} else {
			hello = fallbackHello
		}
	}
	return &Email{tlsConfig: opts.TLSConfig, hello: hello}
}

// Types is the email channel type.
func (*Email) Types() []string { return []string{emailType} }

// Send mails the message. The subject is the subject template of the channel, else the first
// line of the message, else DefaultSubject. The error names no address of the server or the
// channel and no password; a login that fails holds the answer code only.
func (e *Email) Send(ctx context.Context, m notificationdispatch.Message) error {
	settings, err := entityext.DecodeSettings[emailSettings](m.Channel.Settings)
	if err != nil {
		return errors.New("the email settings do not decode")
	}
	var secret emailSecret
	if m.Channel.Secret != "" {
		if err := json.Unmarshal([]byte(m.Channel.Secret), &secret); err != nil {
			return errors.New("the email secret does not decode")
		}
	}
	if strings.ContainsRune(settings.Username, 0) || strings.ContainsRune(secret.Password, 0) {
		return errors.New("the email login has a NUL character")
	}
	from, err := mail.ParseAddress(settings.FromEmail)
	if err != nil {
		return errors.New("the email from address is not an address")
	}
	to, err := parseAddresses(settings.ToEmails)
	if err != nil {
		return err
	}
	if settings.SMTPHost == "" || settings.SMTPPort < 1 || settings.SMTPPort > maxPort {
		return errors.New("the email SMTP host or port is not valid")
	}
	timeout := defaultTimeout
	if settings.TimeoutSeconds > 0 {
		timeout = time.Duration(settings.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return e.deliver(ctx, exchange{
		settings: settings, secret: secret, from: from, to: to,
		message: mailBody(from, to, subjectOf(settings.SubjectTemplate, m.Body), m),
	})
}

// exchange is what one SMTP session sends.
type exchange struct {
	settings emailSettings
	secret   emailSecret
	from     *mail.Address
	to       []*mail.Address
	message  []byte
}

// deliver runs the SMTP session of one message. The end of the context ends a read or a write
// of the connection.
func (e *Email) deliver(ctx context.Context, x exchange) error {
	s := x.settings
	hide := redactor{host: s.SMTPHost, addrs: append([]string{x.from.Address}, addressesOf(x.to)...)}
	fail := func(step string, err error) error { return failure(ctx, step, err, hide) }
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.SMTPHost, strconv.Itoa(s.SMTPPort)))
	if err != nil {
		return fail("connect to the SMTP server", err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, s.SMTPHost)
	if err != nil {
		return fail("start the SMTP session", err)
	}
	if err := c.Hello(e.hello); err != nil {
		return fail("greet the SMTP server", err)
	}
	if s.UseTLS == nil || *s.UseTLS {
		if err := c.StartTLS(e.config(s.SMTPHost)); err != nil {
			return fail("start TLS", err)
		}
	}
	if s.Username != "" && x.secret.Password != "" {
		_, withTLS := c.TLSConnectionState()
		secure := withTLS || isLocalhost(s.SMTPHost)
		if err := authenticate(c, s.Username, x.secret.Password, secure); err != nil {
			return loginFailure(err, fail)
		}
	}
	if err := c.Mail(x.from.Address); err != nil {
		return fail("set the sender", err)
	}
	for _, a := range x.to {
		if err := c.Rcpt(a.Address); err != nil {
			return fail("add a recipient", err)
		}
	}
	if err := sendData(c, x.message); err != nil {
		return fail("send the message", err)
	}
	if err := c.Quit(); err != nil {
		return fail("end the SMTP session", err)
	}
	return nil
}

// loginFailure is the error of a login that failed: the code of the answer of the server, with
// no text of it.
func loginFailure(err error, fail func(string, error) error) error {
	if _, ok := err.(loginUnavailable); ok {
		return err
	}
	if answer, ok := err.(*textproto.Error); ok {
		return fmt.Errorf("the SMTP server refused to log in: %d", answer.Code)
	}
	return fail("log in", err)
}

func addressesOf(list []*mail.Address) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.Address
	}
	return out
}

// sendData writes the message as the data of the session; the server answers when it is closed.
func sendData(c *smtp.Client, msg []byte) (err error) {
	w, err := c.Data()
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := w.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = w.Write(msg)
	return err
}

func (e *Email) config(host string) *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if e.tlsConfig != nil {
		cfg = e.tlsConfig.Clone()
	}
	if cfg.ServerName == "" {
		cfg.ServerName = host
	}
	return cfg
}

// authenticate logs in with the first login of PLAIN, LOGIN and CRAM-MD5 the server offers. A
// login that sends the password in the clear needs secure, a connection with TLS or to
// localhost; with no secure connection only CRAM-MD5 is used.
func authenticate(c *smtp.Client, username, password string, secure bool) error {
	ok, offered := c.Extension("AUTH")
	if !ok {
		return loginUnavailable("the SMTP server offers no login")
	}
	mechanism, err := pickMechanism(strings.Fields(strings.ToUpper(offered)), secure)
	if err != nil {
		return err
	}
	switch mechanism {
	case authPlain:
		token := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + password))
		return command(c, codeAuthenticated, "AUTH PLAIN "+token)
	case authLogin:
		if err := command(c, codeChallenge, "AUTH LOGIN"); err != nil {
			return err
		}
		if err := command(c, codeChallenge, base64.StdEncoding.EncodeToString([]byte(username))); err != nil {
			return err
		}
		return command(c, codeAuthenticated, base64.StdEncoding.EncodeToString([]byte(password)))
	}
	return c.Auth(smtp.CRAMMD5Auth(username, password))
}

// loginUnavailable is a login the sender cannot make with this server; its text names no address.
type loginUnavailable string

func (e loginUnavailable) Error() string { return string(e) }

// The answers of an SMTP login: a challenge, and a login that is accepted.
const (
	codeChallenge     = 334
	codeAuthenticated = 235
)

// command sends a line and reads the answer, which must have the code.
func command(c *smtp.Client, code int, line string) error {
	id, err := c.Text.Cmd("%s", line)
	if err != nil {
		return err
	}
	c.Text.StartResponse(id)
	defer c.Text.EndResponse(id)
	_, _, err = c.Text.ReadResponse(code)
	return err
}

func pickMechanism(offered []string, secure bool) (string, error) {
	switch {
	case secure && slices.Contains(offered, authPlain):
		return authPlain, nil
	case secure && slices.Contains(offered, authLogin):
		return authLogin, nil
	case slices.Contains(offered, authCRAMMD5):
		return authCRAMMD5, nil
	case !secure && (slices.Contains(offered, authPlain) || slices.Contains(offered, authLogin)):
		return "", loginUnavailable("the SMTP login would send the password in the clear: turn use_tls on, or use a server that offers CRAM-MD5")
	}
	return "", loginUnavailable("the SMTP server offers no login the sender supports (PLAIN, LOGIN, CRAM-MD5)")
}

// isLocalhost reports whether host is the loopback name or address.
func isLocalhost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// redactor names the host and the addresses of an exchange, which a text must not hold.
type redactor struct {
	host  string
	addrs []string
}

// apply replaces each address, then the host, where it stands as a whole word.
func (r redactor) apply(text string) string {
	for _, a := range r.addrs {
		text = replaceWord(text, a, "the address")
	}
	return replaceWord(text, r.host, "the SMTP host")
}

// replaceWord replaces word where no letter, digit, dot, at sign or hyphen stands before it
// and no letter, digit, at sign or hyphen stands after it, except a dot that ends the text or
// a sentence.
func replaceWord(text, word, with string) string {
	if word == "" {
		return text
	}
	pattern := regexp.MustCompile(`(?i)(^|[^\w.@-])` + regexp.QuoteMeta(word) + `($|[^\w.@-]|\.(?:$|[^\w@-]))`)
	for {
		next := pattern.ReplaceAllString(text, "${1}"+with+"${2}")
		if next == text {
			return text
		}
		text = next
	}
}

// failure describes a failed step. A timeout and the answer of the SMTP server are described;
// the reason of a certificate that does not verify is kept. The host and the addresses are taken
// out of the text, as a server answer or a certificate may name them; any other error is named
// by its step.
func failure(ctx context.Context, step string, err error, hide redactor) error {
	return errors.New(hide.apply(describe(ctx, step, err)))
}

func describe(ctx context.Context, step string, err error) string {
	if ctx.Err() != nil || isTimeout(err) {
		return "the SMTP exchange timed out or was cancelled at: " + step
	}
	if answer, ok := err.(*textproto.Error); ok {
		return fmt.Sprintf("the SMTP server refused to %s: %d %s", step, answer.Code, storable(answer.Msg))
	}
	if verify, ok := err.(*tls.CertificateVerificationError); ok {
		return "the SMTP server certificate is not valid: " + storable(verify.Err.Error())
	}
	return "failed to " + step
}

// isTimeout reports whether err is the expiry of a deadline of the connection.
func isTimeout(err error) bool {
	timeout, ok := err.(interface{ Timeout() bool })
	return ok && timeout.Timeout()
}

func parseAddresses(list []string) ([]*mail.Address, error) {
	if len(list) == 0 {
		return nil, errors.New("the email channel has no recipient")
	}
	out := make([]*mail.Address, len(list))
	for i, s := range list {
		a, err := mail.ParseAddress(s)
		if err != nil {
			return nil, errors.New("an email to address is not an address")
		}
		out[i] = a
	}
	return out, nil
}

// subjectOf is the subject template, else the first line of the body, else DefaultSubject.
func subjectOf(template, body string) string {
	subject := strings.TrimSpace(template)
	if subject == "" {
		first, _, _ := strings.Cut(body, "\n")
		subject = strings.TrimSpace(first)
	}
	subject = strings.Join(strings.Fields(strings.Map(dropControl, subject)), " ")
	if subject == "" {
		return DefaultSubject
	}
	if utf8.RuneCountInString(subject) > maxSubjectRunes {
		subject = string([]rune(subject)[:maxSubjectRunes])
	}
	return subject
}

// dropControl removes the C0 control characters and DEL, and turns tab and line breaks into a
// space.
func dropControl(r rune) rune {
	switch {
	case r == '\t' || r == '\n' || r == '\r':
		return ' '
	case r < ' ' || r == 0x7f:
		return -1
	}
	return r
}

// mailBody makes the message: the headers and the text body in UTF-8.
func mailBody(from *mail.Address, to []*mail.Address, subject string, m notificationdispatch.Message) []byte {
	addrs := make([]string, len(to))
	for i, a := range to {
		addrs[i] = a.String()
	}
	var buf bytes.Buffer
	header := func(k, v string) { buf.WriteString(k + ": " + v + "\r\n") }
	header("From", from.String())
	header("To", strings.Join(addrs, ",\r\n "))
	header("Subject", encodeSubject(subject))
	header("Date", time.Now().UTC().Format(time.RFC1123Z))
	header("Message-ID", "<"+m.HistoryID.String()+"@"+messageIDHost(from)+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	buf.WriteString("\r\n")
	buf.Write(quotedPrintable(m.Body))
	return buf.Bytes()
}

const (
	// maxLine is the length a line of a header stays within, with its folding space (RFC 5322).
	maxLine       = 76
	subjectHeader = "Subject: "
)

// encodeSubject returns the subject as a header value folded with CRLF and a space so that no
// line of the header, with its name, is longer than maxLine: ASCII text as it is, any other text
// as Q-encoded words (RFC 2047).
func encodeSubject(subject string) string {
	if isASCII(subject) {
		return foldWords(subject)
	}
	var words []string
	var chunk strings.Builder
	limit := maxLine - len(subjectHeader)
	for _, r := range subject {
		next := qEncode(string(r))
		if chunk.Len() > 0 && encodedWordLen(chunk.String()+next) > limit {
			words = append(words, "=?utf-8?q?"+chunk.String()+"?=")
			chunk.Reset()
			limit = maxLine - 1
		}
		chunk.WriteString(next)
	}
	words = append(words, "=?utf-8?q?"+chunk.String()+"?=")
	return strings.Join(words, "\r\n ")
}

// foldWords folds an ASCII subject at spaces; a word longer than a line stays whole.
func foldWords(subject string) string {
	var b strings.Builder
	width := len(subjectHeader)
	for i, w := range strings.Fields(subject) {
		switch {
		case i == 0:
		case width+1+len(w) > maxLine:
			b.WriteString("\r\n ")
			width = 1
		default:
			b.WriteByte(' ')
			width++
		}
		b.WriteString(w)
		width += len(w)
	}
	return b.String()
}

// encodedWordLen is the length of an encoded word with the Q-encoded text.
func encodedWordLen(text string) int { return len("=?utf-8?q?") + len(text) + len("?=") }

// qEncode is the Q encoding of RFC 2047: letters and digits stay, a space is `_` and any other
// byte is `=` and its hex value.
func qEncode(text string) string {
	var b strings.Builder
	for i := range len(text) {
		c := text[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('_')
		default:
			fmt.Fprintf(&b, "=%02X", c)
		}
	}
	return b.String()
}

func isASCII(text string) bool {
	for i := range len(text) {
		if text[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// quotedPrintable encodes text for the body of a mail.
func quotedPrintable(text string) (out []byte) {
	var buf bytes.Buffer
	w := quotedprintable.NewWriter(&buf)
	defer func() {
		_ = w.Close()
		out = buf.Bytes()
	}()
	_, _ = w.Write([]byte(text))
	return nil
}

// messageIDHost is the domain of the from address.
func messageIDHost(from *mail.Address) string {
	if _, host, ok := strings.Cut(from.Address, "@"); ok && host != "" {
		return host
	}
	return "localhost"
}
