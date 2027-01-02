//go:build integration

package integration

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeCA writes the certificate as a PEM file and returns its path.
func writeCA(t *testing.T, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// otherCA returns a CA that signed no certificate of the fake server.
func otherCA(t *testing.T) []byte {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// TestScenario_Address calls a fake TLS server by a domain and a port: the Host and the SNI are
// the address without a port, a redirect and a refusal are answers, a CA that did not sign the
// certificate is an error without the secrets, and no call is in the scenario line.
func TestScenario_Address(t *testing.T) {
	const secret = "fake-address-secret"
	fake := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/other", http.StatusFound)
			return
		}
		w.Header().Set("X-Seen", r.Host+" "+r.TLS.ServerName+" "+r.Header.Get("X-Sent"))
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, r.URL.RequestURI())
	}))
	fake.Config.ErrorLog = log.New(io.Discard, "", 0)
	fake.StartTLS()
	defer fake.Close()
	_, port, err := net.SplitHostPort(fake.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	// The certificate of httptest holds *.example.com.
	t.Setenv(envAddressPrefix+"A_DOMAIN", "example.com")
	t.Setenv(envAddressPrefix+"A_PORT", port)
	t.Setenv(envAddressCA, writeCA(t, fake.Certificate().Raw))
	var out strings.Builder
	s := newScenario(ScenarioOptions{Name: "session.address", Protocol: ProtocolREST, Test: t.Name(), Output: &out})
	s.Secret(secret)
	address := s.Address(t, AddressSetA)

	res, err := address.Get(t.Context(), "app", "/path?q=1", http.Header{"X-Sent": {"value"}})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := address.Get(t.Context(), "app", "/moved", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envAddressCA, writeCA(t, otherCA(t)))
	_, caErr := s.Address(t, AddressSetA).Get(t.Context(), "app", "/?token="+secret, nil)

	if address.Domain() != "example.com" {
		t.Errorf("domain = %q", address.Domain())
	}
	if want := "app.example.com app.example.com value"; res.Status != http.StatusUnauthorized || res.Header.Get("X-Seen") != want || string(res.Body) != "/path?q=1" {
		t.Errorf("response = %d %q %q", res.Status, res.Header.Get("X-Seen"), res.Body)
	}
	if moved.Status != http.StatusFound || moved.Header.Get("Location") != "/other" {
		t.Errorf("redirect = %d %q", moved.Status, moved.Header.Get("Location"))
	}
	if caErr == nil || !strings.Contains(caErr.Error(), "certificate") || strings.Contains(caErr.Error(), secret) {
		t.Errorf("error with another CA = %v", caErr)
	}
	if err := s.write("pass"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"calls":[]`) {
		t.Errorf("line = %s, want no call", out.String())
	}
}

// TestScenario_MissingVariables: a test skips without a variable it uses, and only then.
func TestScenario_MissingVariables(t *testing.T) {
	ca := writeCA(t, otherCA(t))
	s := newScenario(ScenarioOptions{Output: io.Discard})
	variables := map[string]string{
		envUserToken: "fake-user-token", envAddressCA: ca,
		envAddressPrefix + "A_DOMAIN": "a.example.com", envAddressPrefix + "A_PORT": "1",
		envAddressPrefix + "B_DOMAIN": "b.example.com", envAddressPrefix + "B_PORT": "2",
	}
	uses := map[string]func(*testing.T){
		"user": func(t *testing.T) { s.CallAsUser(t, PhaseScenario) },
		"a":    func(t *testing.T) { s.Address(t, AddressSetA) },
		"b":    func(t *testing.T) { s.Address(t, AddressSetB) },
	}
	users := map[string][]string{
		envUserToken: {"user"}, envAddressCA: {"a", "b"},
		envAddressPrefix + "A_DOMAIN": {"a"}, envAddressPrefix + "A_PORT": {"a"},
		envAddressPrefix + "B_DOMAIN": {"b"}, envAddressPrefix + "B_PORT": {"b"},
	}
	for missing, skipping := range users {
		t.Run(missing, func(t *testing.T) {
			for name, value := range variables {
				t.Setenv(name, value)
			}
			t.Setenv(missing, "")
			for name, use := range uses {
				var skipped bool
				t.Run(name, func(t *testing.T) {
					t.Cleanup(func() { skipped = t.Skipped() })
					use(t)
				})
				if want := slices.Contains(skipping, name); skipped != want {
					t.Errorf("%s skipped = %t, want %t", name, skipped, want)
				}
			}
		})
	}
}
