package ingressfrontend

// The judgement of an app request that carries the app cookie of a login (BEP-1092).

import (
	"strconv"
	"strings"
)

// The cookies of the login to an app. Neither reaches the app.
const (
	// AppCookieName names the cookie that authenticates the requests of a browser to an app.
	AppCookieName = "__Host-bai_app"
	// StateCookieName names the cookie that ties a login check to the browser that started it.
	StateCookieName = "__Host-bai_app_state"
)

// methodGet is the GET method; the domain does not import net/http.
const methodGet = "GET"

// AppCookies is the Cookie header of an app request split into the cookies of the login and the
// cookies of the app.
type AppCookies struct {
	// App holds the value of every cookie named AppCookieName.
	App []string
	// Rest is the header without the cookies of the login, empty when no other cookie is left. The
	// other cookies keep their order and their text.
	Rest string
	// Removed reports that the header had a cookie of the login.
	Removed bool
}

// SplitAppCookies splits the values of the Cookie header. Envoy joins several Cookie headers of
// a client with a comma, so a comma starts a cookie name too; a comma inside a value of the app
// stays as it is.
func SplitAppCookies(values []string) AppCookies {
	var out AppCookies
	var kept []string
	for _, pair := range strings.Split(strings.Join(values, ","), ";") {
		var parts []string
		for _, part := range strings.Split(pair, ",") {
			name, value, _ := strings.Cut(part, "=")
			switch strings.TrimSpace(name) {
			case AppCookieName:
				out.App = append(out.App, strings.TrimSpace(value))
				out.Removed = true
			case StateCookieName:
				out.Removed = true
			default:
				parts = append(parts, part)
			}
		}
		if len(parts) > 0 {
			kept = append(kept, strings.Join(parts, ","))
		}
	}
	if rest := strings.Join(kept, ";"); strings.Trim(rest, " ;,") != "" {
		out.Rest = strings.TrimLeft(rest, " ")
	}
	return out
}

// Origin is the origin of the app at the address, as a browser writes it in the Origin header.
func (a AppAddress) Origin() string {
	origin := "https://" + a.Subdomain + "." + a.Domain
	if a.Port != DefaultHTTPSPort {
		origin += ":" + strconv.Itoa(a.Port)
	}
	return origin
}

// BrowserSource is what tells where a browser sent a request from.
type BrowserSource struct {
	Method string
	// FetchSite and FetchMode are the Sec-Fetch-Site and Sec-Fetch-Mode headers.
	FetchSite, FetchMode string
	// Origins are the values of the Origin header.
	Origins []string
}

// AllowsSource reports whether the app cookie authenticates a request from the source. It does for
// a request of the origin of the app, and for a GET that opens a page from another origin. A
// request that tells neither Sec-Fetch-Site nor Origin is refused.
func (a AppAddress) AllowsSource(s BrowserSource) bool {
	sameOrigin := len(s.Origins) == 1 && s.Origins[0] == a.Origin()
	opensPage := s.Method == methodGet && s.FetchMode == "navigate"
	switch s.FetchSite {
	case "same-origin", "none":
		return len(s.Origins) == 0 || sameOrigin || opensPage
	case "same-site", "cross-site":
		return opensPage
	case "":
		return sameOrigin
	default:
		return false
	}
}
