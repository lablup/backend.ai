package notificationservice

import (
	"net/textproto"
	"strings"
	"testing"
)

// A login that sends the password in the clear is refused without TLS; CRAM-MD5 is used there.
func TestPickMechanism(t *testing.T) {
	for _, tt := range []struct {
		name    string
		offered []string
		secure  bool
		want    string
		wantErr string
	}{
		{"plain over TLS", []string{"PLAIN", "LOGIN"}, true, "PLAIN", ""},
		{"login over TLS", []string{"LOGIN"}, true, "LOGIN", ""},
		{"plain in the clear", []string{"PLAIN", "LOGIN"}, false, "", "in the clear"},
		{"cram-md5 in the clear", []string{"PLAIN", "CRAM-MD5"}, false, "CRAM-MD5", ""},
		{"nothing known", []string{"XOAUTH2"}, true, "", "no login the sender supports"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pickMechanism(tt.offered, tt.secure)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("pickMechanism() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("pickMechanism() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

// The host and the addresses are replaced as whole words: a short host does not break another
// word.
func TestRedactor(t *testing.T) {
	r := redactor{host: "mail", addrs: []string{"a@example.com"}}
	for in, want := range map[string]string{
		"550 a@example.com rejected by mail":       "550 the address rejected by the SMTP host",
		"mailbox mail.example.com <A@Example.com>": "mailbox mail.example.com <the address>",
		"mail": "the SMTP host",
	} {
		if got := r.apply(in); got != want {
			t.Errorf("apply(%q) = %q, want %q", in, got, want)
		}
	}
}

// A refused login holds the answer code and no text of the server.
func TestLoginFailureHoldsCodeOnly(t *testing.T) {
	err := loginFailure(&textproto.Error{Code: 535, Msg: "bad password for mailer"}, nil)
	if got := err.Error(); got != "the SMTP server refused to log in: 535" {
		t.Errorf("loginFailure() = %q", got)
	}
}
