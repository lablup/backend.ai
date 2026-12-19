package login_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/login"
)

func TestReturnAddress(t *testing.T) {
	o := login.RedirectOptions{ReturnOrigins: []string{"https://webui.example", "http://localhost:3000"}, DefaultReturn: "https://webui.example/"}
	for name, tc := range map[string]struct {
		in   string
		want string
		ok   bool
	}{
		"empty is the default":      {"", "https://webui.example/", true},
		"a path":                    {"/projects?x=1#a", "/projects?x=1#a", true},
		"a trusted origin":          {"https://webui.example/home", "https://webui.example/home", true},
		"a trusted origin and port": {"http://localhost:3000/x", "http://localhost:3000/x", true},
		"another origin":            {"https://evil.example/", "", false},
		"a prefix of an origin":     {"https://webui.example.evil.example/", "", false},
		"scheme-relative":           {"//evil.example/", "", false},
		"backslash":                 {`/\evil.example`, "", false},
		"a user in the address":     {"https://webui.example@evil.example/", "", false},
		"a control character":       {"/a\nb", "", false},
		"a script address":          {"javascript:alert(1)", "", false},
		"a relative address":        {"projects", "", false},
	} {
		got, ok := o.ReturnAddress(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s: ReturnAddress(%q) = %q, %v; want %q, %v", name, tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if got := (login.RedirectOptions{}).DefaultReturnAddress(); got != "/" {
		t.Errorf("the default of empty options = %q", got)
	}
}
