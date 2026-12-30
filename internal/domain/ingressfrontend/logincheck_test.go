package ingressfrontend_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
)

func TestReturnPathStaysOnTheAddress(t *testing.T) {
	for path, want := range map[string]bool{
		"/": true, "/a": true, "/a?b=//c#d": true, "/%2F%2Fevil": true,
		"": false, "a": false, "//evil": false, `/\evil`: false, "https://evil": false,
		"/\t/evil": false, "/a\r\nb": false, "/\x00": false, "/\u0085": false, "/\xff": false,
		"/" + strings.Repeat("a", ingressfrontend.MaxLoginCheckURL): false,
	} {
		require.Equal(t, want, ingressfrontend.IsReturnPath(path), "%q", path)
	}
}

func TestLoginCheckReadsItsOwnAddress(t *testing.T) {
	check := ingressfrontend.LoginCheck{
		Address: ingressfrontend.AppAddress{Subdomain: "a", Domain: "web.example.com", Port: 8443},
		State:   strings.Repeat("ab", 32), ReturnPath: "/x?y=1&z=%2F",
	}
	u, err := url.Parse(check.URL("https://api.example.com/api/v2/auth/app-login"))
	require.NoError(t, err)
	got, ok := ingressfrontend.ParseLoginCheck(u.Query())
	require.True(t, ok)
	require.Equal(t, check, got)
	require.Equal(t, "a.web.example.com:8443", got.Address.Host())
	require.Equal(t, "https://a.web.example.com:8443/.backendai/callback?code=c%26d&state=s", got.Address.CallbackURL("c&d", "s"))
}
