//go:build integration

// Command gatewayauthserver is the server of gateway_auth_test.go. With MODE=app it answers the
// headers it received, with the component token replaced by a mark. With MODE=authz it is the
// ext_authz server: it denies a request whose token header is not exactly TOKEN, so an allowed
// request proves that Envoy set it. The token is never printed.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	header      = "x-backendai-component-token"
	removeNames = "x-envoy-auth-headers-to-remove"
)

type server struct{ token string }

func (s server) app(w http.ResponseWriter, r *http.Request) {
	seen := map[string][]string{}
	for name, values := range r.Header {
		name = strings.ToLower(name)
		for _, value := range values {
			if name == header || strings.Contains(value, s.token) {
				value = "<token>"
			}
			seen[name] = append(seen[name], value)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(seen); err != nil {
		log.Print(err)
	}
}

func (s server) authz(w http.ResponseWriter, r *http.Request) {
	if !slices.Equal(r.Header.Values(header), []string{s.token}) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/deny"):
		w.WriteHeader(http.StatusUnauthorized)
		return
	case strings.HasSuffix(r.URL.Path, "/rewrite"):
		w.Header().Set(removeNames, header+",authorization")
		w.Header().Set("Cookie", "b=2")
	default:
		w.Header().Set(removeNames, header)
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	s := server{token: os.Getenv("TOKEN")}
	if s.token == "" {
		log.Fatal("TOKEN is not set")
	}
	handler := s.authz
	if os.Getenv("MODE") == "app" {
		handler = s.app
	}
	srv := &http.Server{Addr: ":8000", Handler: http.HandlerFunc(handler), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
