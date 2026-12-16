package notificationservice

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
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
	authCRAMMD5     = "CRAM-MD5"
	maxPort         = 65535
)

// emailSettings is the `settings` of an email channel. A field left out of use_tls and
// timeout_seconds takes the default the settings document.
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
// or CRAM-MD5 when the server offers no PLAIN; PLAIN is not sent over a connection with no TLS
// to a host other than localhost. Build it with NewEmail.
type Email struct {
	tlsConfig *tls.Config
}

// NewEmail returns an Email whose TLS connections use tlsConfig, nil for the defaults. The
// server name of the config is the SMTP host when it is empty.
func NewEmail(tlsConfig *tls.Config) *Email {
	return &Email{tlsConfig: tlsConfig}
}

// Types is the email channel type.
func (*Email) Types() []string { return []string{emailType} }

// Send mails the message. The subject is the subject template of the channel, else the first
// line of the message, else DefaultSubject. The error never holds the address of the server,
// the addresses of the channel or the password.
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
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.SMTPHost, strconv.Itoa(s.SMTPPort)))
	if err != nil {
		return failure(ctx, "connect to the SMTP server", err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, s.SMTPHost)
	if err != nil {
		return failure(ctx, "start the SMTP session", err)
	}
	if s.UseTLS == nil || *s.UseTLS {
		if err := c.StartTLS(e.config(s.SMTPHost)); err != nil {
			return failure(ctx, "start TLS", err)
		}
	}
	if s.Username != "" {
		auth, err := authOf(c, s.Username, x.secret.Password, s.SMTPHost)
		if err != nil {
			return err
		}
		if err := c.Auth(auth); err != nil {
			return failure(ctx, "log in", err)
		}
	}
	if err := c.Mail(x.from.Address); err != nil {
		return failure(ctx, "set the sender", err)
	}
	for _, a := range x.to {
		if err := c.Rcpt(a.Address); err != nil {
			return failure(ctx, "add a recipient", err)
		}
	}
	if err := sendData(c, x.message); err != nil {
		return failure(ctx, "send the message", err)
	}
	if err := c.Quit(); err != nil {
		return failure(ctx, "end the SMTP session", err)
	}
	return nil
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

// authOf picks the login the server offers.
func authOf(c *smtp.Client, username, password, host string) (smtp.Auth, error) {
	ok, offered := c.Extension("AUTH")
	if !ok {
		return nil, errors.New("the SMTP server offers no login")
	}
	mechanisms := strings.Fields(strings.ToUpper(offered))
	switch {
	case slices.Contains(mechanisms, authPlain):
		return smtp.PlainAuth("", username, password, host), nil
	case slices.Contains(mechanisms, authCRAMMD5):
		return smtp.CRAMMD5Auth(username, password), nil
	}
	return nil, errors.New("the SMTP server offers no login the sender supports (PLAIN, CRAM-MD5)")
}

// failure describes a failed step. The answer of the SMTP server is kept; any other error is
// named by its step only, as it holds the address of the server.
func failure(ctx context.Context, step string, err error) error {
	if ctx.Err() != nil || isTimeout(err) {
		return fmt.Errorf("the SMTP exchange timed out or was cancelled at: %s", step)
	}
	if answer, ok := err.(*textproto.Error); ok {
		return fmt.Errorf("the SMTP server refused to %s: %d %s", step, answer.Code, storable(answer.Msg))
	}
	if verify, ok := err.(*tls.CertificateVerificationError); ok {
		return fmt.Errorf("the SMTP server certificate is not valid: %s", storable(verify.Err.Error()))
	}
	return fmt.Errorf("failed to %s", step)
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
	subject = strings.Join(strings.Fields(subject), " ")
	if subject == "" {
		return DefaultSubject
	}
	if utf8.RuneCountInString(subject) > maxSubjectRunes {
		subject = string([]rune(subject)[:maxSubjectRunes])
	}
	return subject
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
	header("To", strings.Join(addrs, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", time.Now().UTC().Format(time.RFC1123Z))
	header("Message-ID", "<"+m.HistoryID.String()+"@"+messageIDHost(from)+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	buf.WriteString("\r\n")
	buf.Write(quotedPrintable(m.Body))
	return buf.Bytes()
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
