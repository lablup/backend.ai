package authrest_test

import (
	"net/http"
	"testing"
	"time"

	authrest "github.com/lablup/backend.ai/internal/api/rest/auth"
)

func TestTheSessionCookieHasTheFixedAttributes(t *testing.T) {
	exp := time.Date(2027, 1, 8, 0, 0, 0, 0, time.UTC)
	c := authrest.SessionCookie("tok", exp)
	if c.Name != "bai_session" || c.Value != "tok" || c.Path != "/" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || !c.Expires.Equal(exp) {
		t.Fatalf("cookie = %+v", c)
	}
	if err := c.Valid(); err != nil {
		t.Fatal(err)
	}
	gone := authrest.ExpiredSessionCookie()
	if gone.Name != c.Name || gone.Path != c.Path || gone.MaxAge >= 0 || gone.Value != "" || !gone.HttpOnly || !gone.Secure {
		t.Fatalf("expired cookie = %+v", gone)
	}
}

func TestTheStartCookieIsNarrowedToTheAuthAPI(t *testing.T) {
	exp := time.Date(2027, 1, 1, 0, 10, 0, 0, time.UTC)
	for _, crossSite := range []bool{false, true} {
		c := authrest.StartCookie("v", exp, crossSite)
		want := http.SameSiteLaxMode
		if crossSite {
			want = http.SameSiteNoneMode
		}
		if c.Name != "bai_login_start" || c.Path != "/api/v2/auth" || !c.HttpOnly || !c.Secure || c.SameSite != want {
			t.Fatalf("crossSite %v: cookie = %+v", crossSite, c)
		}
		gone := authrest.ExpiredStartCookie(crossSite)
		if gone.Name != c.Name || gone.Path != c.Path || gone.SameSite != want || !gone.Secure || gone.MaxAge >= 0 {
			t.Fatalf("crossSite %v: expired cookie = %+v", crossSite, gone)
		}
	}
}
