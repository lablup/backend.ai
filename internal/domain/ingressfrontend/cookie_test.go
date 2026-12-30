package ingressfrontend_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
)

func TestSplitAppCookies(t *testing.T) {
	const app, state = ingressfrontend.AppCookieName, ingressfrontend.StateCookieName
	for name, tc := range map[string]struct {
		values  []string
		app     []string
		rest    string
		removed bool
		state   []string
	}{
		"no header":            {},
		"cookies of the app":   {values: []string{`a="x y"; a=2;b=%3D`}, rest: `a="x y"; a=2;b=%3D`},
		"only the app cookie":  {values: []string{app + "=v"}, app: []string{"v"}, removed: true},
		"both and a semicolon": {values: []string{app + "=v; " + state + "=s;"}, app: []string{"v"}, removed: true, state: []string{"s"}},
		"first":                {values: []string{app + "=v; a=1; b=\"q,r\""}, app: []string{"v"}, rest: `a=1; b="q,r"`, removed: true},
		"twice":                {values: []string{app + "=v; a=1; " + app + "=w"}, app: []string{"v", "w"}, rest: "a=1", removed: true},
		"joined with a comma":  {values: []string{"a=1," + app + "=v; b=2"}, rest: "a=1; b=2", removed: true},
		"before a comma":       {values: []string{app + "=v,a=1"}, app: []string{"v"}, rest: "a=1", removed: true},
		"a Unicode space":      {values: []string{"\u2000" + app + "=w; " + app + "=v"}, app: []string{"v"}, removed: true},
		"in a quoted value":    {values: []string{`a="x,` + app + `=w"; ` + app + "=v"}, app: []string{"v"}, rest: `a="x`, removed: true},
		"spaces and tabs":      {values: []string{" \t" + app + " = v "}, app: []string{"v"}, removed: true},
		"two header values":    {values: []string{"a=1", state + "=s"}, rest: "a=1", removed: true},
		"two state cookies":    {values: []string{state + "=s; " + state + " = t "}, removed: true, state: []string{"s", "t"}},
		"a longer state name":  {values: []string{state + "x=s"}, rest: state + "x=s"},
		"a longer name":        {values: []string{app + "x=v"}, rest: app + "x=v"},
	} {
		got := ingressfrontend.SplitAppCookies(tc.values)
		if !slices.Equal(got.App, tc.app) || got.Rest != tc.rest || got.Removed != tc.removed || !slices.Equal(got.State, tc.state) {
			t.Errorf("%s: rest %q, removed %v, %d app cookies", name, got.Rest, got.Removed, len(got.App))
		}
	}
}

func TestAllowsSource(t *testing.T) {
	address := ingressfrontend.AppAddress{Subdomain: "a", Domain: "web.example.com", Port: 443}
	const own, other = "https://a.web.example.com", "https://b.web.example.com"
	for name, tc := range map[string]struct {
		method, site, mode string
		origins            []string
		want               bool
	}{
		"same origin":                     {method: "POST", site: "same-origin", origins: []string{own}, want: true},
		"none":                            {method: "GET", site: "none", want: true},
		"same origin with another Origin": {method: "POST", site: "same-origin", origins: []string{other}},
		"navigation with another Origin":  {method: "GET", site: "same-origin", mode: "navigate", origins: []string{other}, want: true},
		"cross-site navigation":           {method: "GET", site: "cross-site", mode: "navigate", want: true},
		"same-site navigation":            {method: "GET", site: "same-site", mode: "navigate", want: true},
		"cross-site HEAD":                 {method: "HEAD", site: "cross-site", mode: "navigate"},
		"cross-site navigating POST":      {method: "POST", site: "cross-site", mode: "navigate"},
		"cross-site WebSocket":            {method: "GET", site: "cross-site", mode: "websocket", origins: []string{other}},
		"Origin only":                     {method: "POST", origins: []string{own}, want: true},
		"another Origin only":             {method: "GET", mode: "navigate", origins: []string{other}},
		"the default port written":        {method: "GET", origins: []string{own + ":443"}},
		"null Origin":                     {method: "POST", origins: []string{"null"}},
		"two Origins":                     {method: "GET", origins: []string{own, own}},
		"nothing":                         {method: "GET"},
		"unknown site":                    {method: "GET", site: "same-origin,cross-site"},
	} {
		got := address.AllowsSource(ingressfrontend.BrowserSource{Method: tc.method, FetchSite: tc.site, FetchMode: tc.mode, Origins: tc.origins})
		if got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
