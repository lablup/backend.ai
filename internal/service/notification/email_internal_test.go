package notificationservice

import (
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
