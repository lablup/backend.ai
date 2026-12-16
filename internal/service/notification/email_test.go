package notificationservice_test

import (
	"bufio"
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
)

// received is what the test SMTP server got from one connection.
type received struct {
	From     string
	To       []string
	Data     string
	User     string
	Password string
	TLS      bool
	Hello    string
}

// smtpServer is a minimal SMTP server on the loopback interface. It answers one message per
// connection and hands what it got to results.
type smtpServer struct {
	ln        net.Listener
	tlsConfig *tls.Config
	user      string
	password  string
	rejectTo  string
	mechanism string
	silent    bool
	results   chan received
}

func newSMTPServer(t *testing.T, configure func(*smtpServer)) *smtpServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &smtpServer{ln: ln, results: make(chan received, 4)}
	if configure != nil {
		configure(s)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(conn)
		}
	}()
	return s
}

func (s *smtpServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *smtpServer) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if s.silent {
		time.Sleep(10 * time.Second)
		return
	}
	var out io.Writer = conn
	r := bufio.NewReader(conn)
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\r\n", a...) }
	var got received
	say("220 localhost ready")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			got.Hello = strings.TrimSpace(line[len("EHLO"):])
			say("250-localhost")
			if s.tlsConfig != nil && !got.TLS {
				say("250-STARTTLS")
			}
			if s.user != "" {
				say("250-AUTH " + cmp.Or(s.mechanism, "PLAIN"))
			}
			say("250 OK")
		case upper == "STARTTLS" && s.tlsConfig == nil:
			say("502 5.5.1 STARTTLS is not offered")
		case upper == "STARTTLS":
			say("220 go ahead")
			tc := tls.Server(conn, s.tlsConfig)
			if tc.Handshake() != nil {
				return
			}
			out, r, got.TLS = tc, bufio.NewReader(tc), true
		case strings.HasPrefix(upper, "AUTH PLAIN "):
			raw, _ := base64.StdEncoding.DecodeString(line[len("AUTH PLAIN "):])
			parts := strings.Split(string(raw), "\x00")
			if len(parts) != 3 || parts[1] != s.user || parts[2] != s.password {
				say("535 5.7.8 authentication failed")
				continue
			}
			got.User, got.Password = parts[1], parts[2]
			say("235 2.7.0 ok")
		case upper == "AUTH LOGIN":
			say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
			user, _ := r.ReadString('\n')
			say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
			pass, _ := r.ReadString('\n')
			u, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(user))
			p, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(pass))
			if string(u) != s.user || string(p) != s.password {
				say("535 5.7.8 authentication failed")
				continue
			}
			got.User, got.Password = string(u), string(p)
			say("235 2.7.0 ok")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			got.From = strings.Trim(line[len("MAIL FROM:"):], "<> ")
			say("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			to := strings.Trim(line[len("RCPT TO:"):], "<> ")
			if to == s.rejectTo {
				say("550 5.1.1 no such user")
				continue
			}
			got.To = append(got.To, to)
			say("250 OK")
		case upper == "DATA":
			say("354 go on")
			var data strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(l, "."))
			}
			got.Data = data.String()
			say("250 queued")
		case upper == "QUIT":
			say("221 bye")
			s.results <- got
			return
		default:
			say("502 not implemented")
		}
	}
}

// certificate makes a self-signed certificate for 127.0.0.1 and a pool that trusts it.
func certificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "smtp.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func emailMessage(t *testing.T, settings map[string]any, secret, body string) notificationdispatch.Message {
	t.Helper()
	raw := "{"
	first := true
	for k, v := range settings {
		if !first {
			raw += ","
		}
		first = false
		switch x := v.(type) {
		case string:
			raw += strconv.Quote(k) + ":" + strconv.Quote(x)
		case []string:
			quoted := make([]string, len(x))
			for i, s := range x {
				quoted[i] = strconv.Quote(s)
			}
			raw += strconv.Quote(k) + ":[" + strings.Join(quoted, ",") + "]"
		default:
			raw += strconv.Quote(k) + ":" + fmt.Sprint(x)
		}
	}
	raw += "}"
	s, err := entityext.NewSettings([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return notificationdispatch.Message{
		HistoryID: uuid.Must(uuid.NewV7()), Body: body,
		Channel: notificationdispatch.Channel{Type: "email", Settings: s, Secret: secret},
	}
}

func plainSettings(port int) map[string]any {
	return map[string]any{
		"smtp_host": "127.0.0.1", "smtp_port": port, "use_tls": false,
		"from_email": "Backend.AI <bai@example.com>", "to_emails": []string{"a@example.com", "Bee <b@example.com>"},
	}
}

// parsed is a received message: its headers, its decoded subject and its body.
type parsed struct {
	header  mail.Header
	subject string
	body    string
}

func (r received) parse(t *testing.T) parsed {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(r.Data))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	return parsed{header: msg.Header, subject: subject, body: strings.ReplaceAll(string(body), "\r\n", "\n")}
}

func (s *smtpServer) wait(t *testing.T) received {
	t.Helper()
	select {
	case got := <-s.results:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("the SMTP server got no message")
		return received{}
	}
}

// The message arrives with the subject of its first line, the body and every recipient.
func TestEmailSend(t *testing.T) {
	srv := newSMTPServer(t, nil)
	m := emailMessage(t, plainSettings(srv.port()), "", "Session train terminated\nat 2026-01-02\n.dot line")
	if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	got := srv.wait(t)
	msg := got.parse(t)
	header, subject, body := msg.header, msg.subject, msg.body
	if got.From != "bai@example.com" || strings.Join(got.To, ",") != "a@example.com,b@example.com" {
		t.Errorf("envelope = %q to %v, want bai@example.com to a@example.com and b@example.com", got.From, got.To)
	}
	if subject != "Session train terminated" {
		t.Errorf("subject = %q, want the first line of the message", subject)
	}
	if want := "Session train terminated\nat 2026-01-02\n.dot line"; strings.TrimSpace(body) != want {
		t.Errorf("body = %q, want %q", body, want)
	}
	if h := header.Get("From"); !strings.Contains(h, "bai@example.com") {
		t.Errorf("From = %q", h)
	}
	if h := header.Get("To"); !strings.Contains(h, "a@example.com") || !strings.Contains(h, "b@example.com") {
		t.Errorf("To = %q, want both recipients", h)
	}
	if h := header.Get("Content-Type"); !strings.Contains(h, "utf-8") {
		t.Errorf("Content-Type = %q, want utf-8", h)
	}
}

// A subject template is the subject as it is, and a message with no text takes the default
// subject. A subject and a body with non-ASCII text arrive intact.
func TestEmailSubject(t *testing.T) {
	for _, tt := range []struct {
		name, template, body, wantSubject string
	}{
		{"template", "Alert from Backend.AI", "first line\nsecond", "Alert from Backend.AI"},
		{"default", "", "", notificationservice.DefaultSubject},
		{"non-ascii", "", "세션 종료\n본문 한글", "세션 종료"},
		{"long first line", "", strings.Repeat("x", 500), strings.Repeat("x", 200)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := newSMTPServer(t, nil)
			s := plainSettings(srv.port())
			if tt.template != "" {
				s["subject_template"] = tt.template
			}
			if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, "", tt.body)); err != nil {
				t.Fatal(err)
			}
			msg := srv.wait(t).parse(t)
			subject, body := msg.subject, msg.body
			if subject != tt.wantSubject {
				t.Errorf("subject = %q, want %q", subject, tt.wantSubject)
			}
			if strings.TrimSpace(body) != strings.TrimSpace(tt.body) {
				t.Errorf("body = %q, want %q", body, tt.body)
			}
		})
	}
}

// With use_tls left out the connection is upgraded with STARTTLS, and the login of the settings
// and the password of the secret reach the server over it.
func TestEmailStartTLSAndLogin(t *testing.T) {
	cert, pool := certificate(t)
	srv := newSMTPServer(t, func(s *smtpServer) {
		s.tlsConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		s.user, s.password = "mailer", "s3cret"
	})
	s := plainSettings(srv.port())
	delete(s, "use_tls")
	s["username"] = "mailer"
	m := emailMessage(t, s, `{"password":"s3cret"}`, "hello")
	if err := notificationservice.NewEmail(notificationservice.EmailOptions{TLSConfig: &tls.Config{RootCAs: pool}, Hello: "sender.test"}).Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	got := srv.wait(t)
	if got.Hello != "sender.test" {
		t.Errorf("EHLO = %q, want the name of the options", got.Hello)
	}
	if !got.TLS || got.User != "mailer" || got.Password != "s3cret" || len(got.To) != 2 {
		t.Errorf("server got %+v, want a TLS session with the login and both recipients", got)
	}
}

// unusedPort returns a loopback port that nothing listens on.
func unusedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

// The LOGIN login reaches a server that offers no PLAIN, and a login is made only when the
// settings have a username and the secret a password.
func TestEmailLoginMechanisms(t *testing.T) {
	srv := newSMTPServer(t, func(s *smtpServer) { s.user, s.password, s.mechanism = "mailer", "pw", "LOGIN" })
	s := plainSettings(srv.port())
	s["username"] = "mailer"
	if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, `{"password":"pw"}`, "hi")); err != nil {
		t.Fatal(err)
	}
	if got := srv.wait(t); got.User != "mailer" || got.Password != "pw" {
		t.Errorf("server got %+v, want the LOGIN credentials", got)
	}

	open := newSMTPServer(t, nil)
	s = plainSettings(open.port())
	s["username"] = "mailer"
	if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, "", "hi")); err != nil {
		t.Fatalf("a username with no password logs in no one: %v", err)
	}
	if got := open.wait(t); got.User != "" {
		t.Errorf("server got a login %+v, want none", got)
	}
}

// A long non-ASCII subject and a long list of recipients are folded: no line of the message is
// longer than 998 characters, and both read back whole.
func TestEmailFoldsLongHeaders(t *testing.T) {
	srv := newSMTPServer(t, nil)
	s := plainSettings(srv.port())
	var to []string
	for i := range 50 {
		to = append(to, fmt.Sprintf("Recipient Number %d <recipient-with-a-long-name-%d@example.com>", i, i))
	}
	s["to_emails"] = to
	subject := strings.Repeat("세션이 종료되었습니다 ", 10)
	if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, "", subject+"\nbody")); err != nil {
		t.Fatal(err)
	}
	got := srv.wait(t)
	for _, line := range strings.Split(got.Data, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("a line is %d characters long", len(line))
		}
	}
	assertSubjectLines(t, got.Data)
	msg := got.parse(t)
	if want := strings.Join(strings.Fields(subject), " "); msg.subject != want {
		t.Errorf("subject = %q, want %q", msg.subject, want)
	}
	if list, err := msg.header.AddressList("To"); err != nil || len(list) != 50 || len(got.To) != 50 {
		t.Errorf("To = %d addresses (%v), envelope %d, want 50", len(list), err, len(got.To))
	}
}

// assertSubjectLines fails when a line of the Subject header, with its name, is longer than 76
// characters.
func assertSubjectLines(t *testing.T, data string) {
	t.Helper()
	header, _, _ := strings.Cut(data, "\r\n\r\n")
	in := false
	for _, line := range strings.Split(header, "\r\n") {
		switch {
		case strings.HasPrefix(line, "Subject:"):
			in = true
		case !strings.HasPrefix(line, " "):
			in = false
		}
		if in && len(line) > 76 {
			t.Errorf("the Subject line %q is %d characters long, want at most 76", line, len(line))
		}
	}
}

// A long ASCII subject is folded at spaces and a control character is dropped from it.
func TestEmailFoldsAndCleansASCIISubject(t *testing.T) {
	srv := newSMTPServer(t, nil)
	words := strings.TrimSpace(strings.Repeat("session ", 20))
	s := plainSettings(srv.port())
	body := "\x01" + words + "\x1b\nbody"
	if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, "", body)); err != nil {
		t.Fatal(err)
	}
	got := srv.wait(t)
	assertSubjectLines(t, got.Data)
	if msg := got.parse(t); msg.subject != words {
		t.Errorf("subject = %q, want %q", msg.subject, words)
	}
}

// A password with a NUL character is rejected before any connection.
func TestEmailRejectsNULPassword(t *testing.T) {
	s := plainSettings(1)
	s["username"] = "mailer"
	err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, `{"password":"p\u0000w"}`, "hi"))
	if err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Errorf("Send() error = %v, want a NUL error", err)
	}
}

// A refused login, a refused recipient, a server with no STARTTLS, a certificate that is not
// trusted and a server that cannot be reached are errors that name the step and never hold the
// password, the address of the server or the recipients.
func TestEmailFailures(t *testing.T) {
	cert, _ := certificate(t)
	closedPort := unusedPort(t)
	tlsServer := func(s *smtpServer) {
		s.tlsConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	for _, tt := range []struct {
		name      string
		configure func(*smtpServer)
		settings  func(port int) map[string]any
		secret    string
		want      string
	}{
		{"wrong password", func(s *smtpServer) { s.user, s.password = "mailer", "right" },
			func(p int) map[string]any { s := plainSettings(p); s["username"] = "mailer"; return s },
			`{"password":"wrong-pw"}`, "535"},
		{"recipient refused", func(s *smtpServer) { s.rejectTo = "a@example.com" }, plainSettings, "", "550"},
		{"no STARTTLS", nil, func(p int) map[string]any { s := plainSettings(p); s["use_tls"] = true; return s }, "", "start TLS"},
		{"certificate not trusted", tlsServer, func(p int) map[string]any { s := plainSettings(p); s["use_tls"] = true; return s }, "", "certificate"},
		{"no server", nil, func(int) map[string]any { return plainSettings(closedPort) }, "", "connect to the SMTP server"},
		{"no login offered", nil, func(p int) map[string]any { s := plainSettings(p); s["username"] = "mailer"; return s }, `{"password":"pw"}`, "offers no login"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := newSMTPServer(t, tt.configure)
			err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, tt.settings(srv.port()), tt.secret, "hi"))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Send() error = %v, want it to contain %q", err, tt.want)
			}
			for _, leak := range []string{"wrong-pw", "127.0.0.1", "example.com"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error %q holds %q", err, leak)
				}
			}
		})
	}
}

// A server that does not answer ends at the timeout of the settings.
func TestEmailTimeout(t *testing.T) {
	srv := newSMTPServer(t, func(s *smtpServer) { s.silent = true })
	s := plainSettings(srv.port())
	s["timeout_seconds"] = 1
	start := time.Now()
	err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, "", "hi"))
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Send() error = %v, want a timeout", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Send() took %s, want about the 1 second timeout", took)
	}
}

// Settings that do not decode, an address that is not one and an empty recipient list are
// errors before any connection.
func TestEmailRejectsBadSettings(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"from":        func(s map[string]any) { s["from_email"] = "not an address" },
		"to":          func(s map[string]any) { s["to_emails"] = []string{"nope"} },
		"no to":       func(s map[string]any) { s["to_emails"] = []string{} },
		"port":        func(s map[string]any) { s["smtp_port"] = 0 },
		"unknown key": func(s map[string]any) { s["extra"] = "x" },
	} {
		t.Run(name, func(t *testing.T) {
			s := plainSettings(1)
			mutate(s)
			if err := notificationservice.NewEmail(notificationservice.EmailOptions{}).Send(t.Context(), emailMessage(t, s, "", "hi")); err == nil {
				t.Error("Send() error = nil, want an error")
			}
		})
	}
}

func TestEmailTypes(t *testing.T) {
	if got := notificationservice.NewEmail(notificationservice.EmailOptions{}).Types(); len(got) != 1 || got[0] != "email" {
		t.Errorf("Types() = %v, want [email]", got)
	}
}
