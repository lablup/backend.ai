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
	// App holds the values that may authenticate: those of the cookies named exactly
	// AppCookieName at the start of a pair.
	App []string
	// State holds the values of the cookies named exactly StateCookieName, by the rule of App.
	State []string
	// Rest is the header without the cookies of the login, empty when no other cookie is left. The
	// other cookies keep their order and their text.
	Rest string
	// Removed reports that a cookie was taken off the header.
	Removed bool
}

// SplitAppCookies splits the values of the Cookie header by two rules.
//
// Removal is wide: a cookie of the login is taken off after a `;` or a comma, with any white space
// around its name, since Envoy joins several Cookie headers of an HTTP/1.1 client with a comma. A
// cookie of the app whose value holds such a name after a comma is cut there.
//
// Authentication is narrow: only the name that starts a `;` pair counts, with no more than spaces
// and tabs around it. A browser applies the rules of the __Host- prefix to that name only, so
// another app of the group can put the text anywhere else with a cookie of the shared domain.
// The HTTP/2 codec of Envoy joins the Cookie fields of a browser with "; "
// (reconstituteCrumbledCookies of source/common/http/http2/codec_impl.cc).
func SplitAppCookies(values []string) AppCookies {
	var out AppCookies
	var kept []string
	for _, pair := range strings.Split(strings.Join(values, ","), ";") {
		var parts []string
		for i, part := range strings.Split(pair, ",") {
			name, value, _ := strings.Cut(part, "=")
			if i == 0 {
				switch strings.Trim(name, " \t") {
				case AppCookieName:
					out.App = append(out.App, strings.Trim(value, " \t"))
				case StateCookieName:
					out.State = append(out.State, strings.Trim(value, " \t"))
				}
			}
			switch strings.TrimSpace(name) {
			case AppCookieName, StateCookieName:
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

// OpensPage reports whether a request of a browser with the method and Sec-Fetch-Mode opens a
// page: a GET of a navigation.
func OpensPage(method, fetchMode string) bool {
	return method == methodGet && fetchMode == "navigate"
}

// AllowsSource reports whether the app cookie authenticates a request from the source. It does for
// a request of the origin of the app, and for a GET that opens a page from another origin. A
// request that tells neither Sec-Fetch-Site nor Origin is refused.
func (a AppAddress) AllowsSource(s BrowserSource) bool {
	sameOrigin := len(s.Origins) == 1 && s.Origins[0] == a.Origin()
	opensPage := OpensPage(s.Method, s.FetchMode)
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
