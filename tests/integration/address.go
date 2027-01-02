//go:build integration

package integration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
)

const (
	envAddressCA     = "INTEGRATION_ADDRESS_CA"
	envAddressPrefix = "INTEGRATION_ADDRESS_"
)

// AddressSet is a set of addresses, public ones or ones that check the access, the middle part of
// its variables INTEGRATION_ADDRESS_<set>_DOMAIN and INTEGRATION_ADDRESS_<set>_PORT.
type AddressSet string

const (
	AddressSetA AddressSet = "A"
	AddressSetB AddressSet = "B"
	// AddressSetAuth is the set of an authenticated ingress gateway group: its addresses take a
	// request with a token or a login alone.
	AddressSetAuth AddressSet = "AUTH"
)

// Address calls the HTTPS addresses of a set. They are not APIs of Backend.AI, so the
// scenario line does not hold these calls.
type Address struct {
	s      *Scenario
	domain string
	client *http.Client
}

// AddressResponse is the answer of an address, of any status.
type AddressResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

// Address returns the caller of the set. It skips the test without INTEGRATION_ADDRESS_CA or a
// variable of the set.
func (s *Scenario) Address(t *testing.T, set AddressSet) *Address {
	t.Helper()
	env := func(name string) string {
		t.Helper()
		value := os.Getenv(name)
		if value == "" {
			t.Skipf("%s is not set", name)
		}
		return value
	}
	caFile := env(envAddressCA)
	domain := env(envAddressPrefix + string(set) + "_DOMAIN")
	port := env(envAddressPrefix + string(set) + "_PORT")
	ca, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatalf("read %s: %v", envAddressCA, err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		t.Fatalf("%s holds no PEM certificate: %s", envAddressCA, caFile)
	}
	// As curl --connect-to: the URL, and so the Host and the SNI, keep the domain without a port,
	// and the connection goes to the port on this host.
	var dialer net.Dialer
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
		},
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}
	client := &http.Client{
		Timeout:       requestTimeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Address{s: s, domain: domain, client: client}
}

// Domain returns the domain of the set, the part of an address after its subdomain.
func (a *Address) Domain() string {
	return a.domain
}

// Get requests https://<subdomain>.<domain><path> with the header (nil adds none). A redirect is
// not followed. Only a request without a whole response is an error, and its message holds no
// secret of the scenario.
func (a *Address) Get(ctx context.Context, subdomain, path string, header http.Header) (AddressResponse, error) {
	target := "https://" + subdomain + "." + a.domain + "/" + strings.TrimPrefix(path, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return AddressResponse{}, a.fail(target, err)
	}
	if header != nil {
		req.Header = header.Clone()
	}
	res, err := a.client.Do(req)
	if err != nil {
		return AddressResponse{}, a.fail(target, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return AddressResponse{}, a.fail(target, err)
	}
	return AddressResponse{Status: res.StatusCode, Header: res.Header, Body: body}, nil
}

func (a *Address) fail(target string, cause error) error {
	return errors.New(a.s.redact(fmt.Sprintf("GET %s: %v", target, cause)))
}
