package ldap_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/ldap"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	ldapclientservice "github.com/lablup/backend.ai/internal/service/ldapclient"
)

const (
	serviceDN  = "cn=admin,dc=example,dc=org"
	servicePW  = "service-pass"
	baseDN     = "ou=people,dc=example,dc=org"
	laraEntry  = "uid=lara,ou=people,dc=example,dc=org"
	laraUUID   = "6f0a4a52-0d6b-4d28-a6f4-6c8d9d1a0001"
	liamUUID   = "6f0a4a52-0d6b-4d28-a6f4-6c8d9d1a0002"
	blockedUID = "uid=blocked,ou=people,dc=example,dc=org"
)

func people() []dirEntry {
	return []dirEntry{
		{dn: laraEntry, password: "lara-pass", attrs: map[string][][]byte{
			"uid": {[]byte("lara")}, "mail": {[]byte("lara@example.org")}, "cn": {[]byte("Lara Tester")},
			"entryUUID": {[]byte(laraUUID)}, "memberOf": {[]byte("cn=ml,ou=groups"), []byte("cn=dev,ou=groups")},
		}},
		{dn: "uid=liam,ou=people,dc=example,dc=org", password: "liam-pass", attrs: map[string][][]byte{
			"uid": {[]byte("liam")}, "mail": {[]byte("liam@example.org")}, "entryUUID": {[]byte(liamUUID)},
		}},
		{dn: blockedUID, password: "blocked-pass", attrs: map[string][][]byte{
			"uid": {[]byte("blocked")}, "entryUUID": {[]byte("6f0a4a52-0d6b-4d28-a6f4-6c8d9d1a0003")}, "locked": {[]byte("yes")},
		}},
	}
}

type netDialer struct{}

func (netDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (netDialer) DialTLSContext(ctx context.Context, network, address string, cfg *tls.Config) (net.Conn, error) {
	d := tls.Dialer{Config: cfg}
	return d.DialContext(ctx, network, address)
}

type rig struct {
	dir *fakeDirectory
	env authplugintest.Env
}

func newRig(t *testing.T, tlsOnConn bool) rig {
	t.Helper()
	d := newFakeDirectory(t, tlsOnConn)
	d.set(people(), serviceDN, servicePW)
	env := authplugintest.NewEnv()
	env.Dialer = netDialer{}
	return rig{dir: d, env: env}
}

func (r rig) settings(t *testing.T, mutate func(map[string]any)) json.RawMessage {
	t.Helper()
	scheme := "ldap"
	if r.dir.tlsOnConn {
		scheme = "ldaps"
	}
	s := map[string]any{
		"url":     fmt.Sprintf("%s://localhost:%s", scheme, r.dir.port()),
		"ca_cert": r.dir.CAPEM, "bind_dn": serviceDN, "base_dn": baseDN,
		"active_filter": "(!(locked=*))",
	}
	if mutate != nil {
		mutate(s)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func secret() json.RawMessage { return json.RawMessage(`{"bind_password":"` + servicePW + `"}`) }

func (r rig) method(t *testing.T, settings json.RawMessage, sec json.RawMessage) authplugin.Method {
	t.Helper()
	st, err := entityext.NewSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	m, err := ldap.Provider{Directory: ldapclientservice.New()}.Configure(r.env.Env, authplugin.Config{Slug: "ldap", Settings: st, Secret: sec})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	return m
}

func TestContract(t *testing.T) {
	t.Parallel()
	for _, tlsOnConn := range []bool{false, true} {
		t.Run(fmt.Sprintf("ldaps=%v", tlsOnConn), func(t *testing.T) {
			t.Parallel()
			r := newRig(t, tlsOnConn)
			authplugintest.RunCredential(t, authplugintest.CredentialCase{
				Instance: authplugintest.Instance{Provider: ldap.Provider{Directory: ldapclientservice.New()}, Settings: r.settings(t, nil), Secret: secret(), Env: &r.env},
				Valid:    authplugin.Credential{Username: "lara", Password: "lara-pass"},
				Invalid:  authplugin.Credential{Username: "lara", Password: "wrong"},
				Unknown:  authplugin.Credential{Username: "nobody", Password: "lara-pass"},
			})
		})
	}
}

func TestAuthenticateAssertion(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	m := r.method(t, r.settings(t, nil), secret()).(authplugin.CredentialMethod)
	got, err := m.Authenticate(t.Context(), authplugin.Credential{Username: "lara", Password: "lara-pass"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != laraUUID || got.Issuer != ldap.Issuer {
		t.Errorf("issuer, subject = %q, %q", got.Issuer, got.Subject)
	}
	if p := got.Profile; p.Username != "lara" || p.Email != "lara@example.org" || p.FullName != "Lara Tester" || p.EmailVerified {
		t.Errorf("profile = %+v, want the email unverified by default", p)
	}
	trusted := r.method(t, r.settings(t, func(s map[string]any) { s["email_verified"] = true }), secret()).(authplugin.CredentialMethod)
	if got, err := trusted.Authenticate(t.Context(), authplugin.Credential{Username: "lara", Password: "lara-pass"}); err != nil || !got.Profile.EmailVerified {
		t.Errorf("with email_verified: %+v, %v; want the email verified", got.Profile, err)
	}
	var groups []string
	if err := json.Unmarshal(got.Claims["groups"], &groups); err != nil || len(groups) != 2 {
		t.Errorf("groups = %s, %v", got.Claims["groups"], err)
	}
}

func TestAuthenticateRefusals(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	m := r.method(t, r.settings(t, nil), secret()).(authplugin.CredentialMethod)
	tests := map[string]struct {
		cred authplugin.Credential
		want classify.Class
	}{
		"an empty password is an unauthenticated bind": {authplugin.Credential{Username: "lara", Password: ""}, classify.ClassInvalidCredentials},
		"an empty name":                                   {authplugin.Credential{Username: "", Password: "x"}, classify.ClassInvalidCredentials},
		"a name that is a filter":                         {authplugin.Credential{Username: "*)(uid=*", Password: "lara-pass"}, classify.ClassInvalidCredentials},
		"an entry the active filter excludes":             {authplugin.Credential{Username: "blocked", Password: "blocked-pass"}, classify.ClassInvalidCredentials},
		"the password of another user":                    {authplugin.Credential{Username: "lara", Password: "liam-pass"}, classify.ClassInvalidCredentials},
		"a wildcard that would match more than one entry": {authplugin.Credential{Username: "*", Password: "lara-pass"}, classify.ClassInvalidCredentials},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := m.Authenticate(t.Context(), tt.cred)
			if got := classify.Classify(err); got != tt.want {
				t.Errorf("class = %s (%v), want %s", got, err, tt.want)
			}
		})
	}
	if n := len(r.dir.userBindDNs()); n != 1 {
		t.Errorf("user binds = %v, want only the one of the wrong password of lara", r.dir.userBindDNs())
	}
}

func TestStartTLSRefusedNeverSendsAPassword(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	r.dir.refuseStartTLS()
	m := r.method(t, r.settings(t, nil), secret()).(authplugin.CredentialMethod)
	_, err := m.Authenticate(t.Context(), authplugin.Credential{Username: "lara", Password: "lara-pass"})
	if got := classify.Classify(err); got != classify.ClassUnavailable {
		t.Fatalf("class = %s (%v), want unavailable", got, err)
	}
	if binds := r.dir.userBindDNs(); len(binds) != 0 {
		t.Errorf("binds without TLS: %v", binds)
	}
	if strings.Contains(err.Error(), "lara-pass") || strings.Contains(r.env.Log.Text(), "lara-pass") {
		t.Error("a password is in the error or the log")
	}
}

func TestUnreachableAndServiceBind(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	wrong := r.method(t, r.settings(t, nil), json.RawMessage(`{"bind_password":"wrong"}`)).(authplugin.CredentialMethod)
	_, err := wrong.Authenticate(t.Context(), authplugin.Credential{Username: "lara", Password: "lara-pass"})
	if got := classify.Classify(err); got != classify.ClassUnavailable {
		t.Errorf("a service account that does not bind is %s (%v), want unavailable: it is the configuration", got, err)
	}
	if err := wrong.Check(t.Context()); classify.Classify(err) != classify.ClassUnavailable {
		t.Errorf("Check = %v, want unavailable", err)
	}
	if err := r.method(t, r.settings(t, nil), secret()).Check(t.Context()); err != nil {
		t.Errorf("Check of a working instance: %v", err)
	}

	down := newRig(t, false)
	m := down.method(t, down.settings(t, nil), secret())
	shutDown(t, down.dir)
	_, err = m.(authplugin.CredentialMethod).Authenticate(t.Context(), authplugin.Credential{Username: "lara", Password: "lara-pass"})
	if got := classify.Classify(err); got != classify.ClassUnavailable {
		t.Errorf("a directory that is down is %s (%v), want unavailable", got, err)
	}
}

func TestRefresh(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	m := r.method(t, r.settings(t, nil), secret()).(authplugin.Refresher)
	session := func(subject string) authplugin.Session {
		return authplugin.Session{Issuer: ldap.Issuer, Subject: subject}
	}
	if _, err := m.Refresh(t.Context(), session(laraUUID)); err != nil {
		t.Errorf("Refresh of an active entry: %v", err)
	}
	if _, err := m.Refresh(t.Context(), session("6f0a4a52-0d6b-4d28-a6f4-6c8d9d1a0003")); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("Refresh of an entry the active filter excludes = %v, want revoked", err)
	}
	if _, err := m.Refresh(t.Context(), session("6f0a4a52-0d6b-4d28-a6f4-6c8d9d1a0099")); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("Refresh of a deleted entry = %v, want revoked", err)
	}
	if _, err := m.Refresh(t.Context(), session("*")); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("Refresh of a subject that is a wildcard = %v, want revoked", err)
	}
	r.dir.setEntries(nil)
	if _, err := m.Refresh(t.Context(), session(laraUUID)); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("Refresh after the entry is deleted = %v, want revoked", err)
	}
	shutDown(t, r.dir)
	if _, err := m.Refresh(t.Context(), session(laraUUID)); classify.Classify(err) != classify.ClassUnavailable {
		t.Errorf("Refresh with the directory down = %v, want unavailable, never revoked", err)
	}
}

func TestObjectGUIDSubject(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	// objectGUID is stored with the first three groups little-endian.
	raw := string([]byte{0x78, 0x56, 0x34, 0x12, 0xab, 0x90, 0xef, 0xcd, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef})
	entries := people()
	entries[0].attrs["objectGUID"] = [][]byte{[]byte(raw)}
	r.dir.setEntries(entries)
	settings := r.settings(t, func(s map[string]any) { s["subject_attribute"] = "objectGUID" })
	m := r.method(t, settings, secret())
	got, err := m.(authplugin.CredentialMethod).Authenticate(t.Context(), authplugin.Credential{Username: "lara", Password: "lara-pass"})
	if err != nil {
		t.Fatal(err)
	}
	const want = "12345678-90ab-cdef-0123-456789abcdef"
	if got.Subject != want {
		t.Fatalf("Subject = %q, want %q", got.Subject, want)
	}
	if _, err := m.(authplugin.Refresher).Refresh(t.Context(), authplugin.Session{Issuer: got.Issuer, Subject: got.Subject}); err != nil {
		t.Errorf("Refresh by objectGUID: %v", err)
	}
	if _, err := m.(authplugin.Refresher).Refresh(t.Context(), authplugin.Session{Issuer: got.Issuer, Subject: "12345678-90ab-cdef-0123-456789abcd00"}); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("Refresh of another objectGUID = %v, want revoked", err)
	}
	if _, err := m.(authplugin.Refresher).Refresh(t.Context(), authplugin.Session{Issuer: got.Issuer, Subject: "not-a-guid"}); classify.Classify(err) != classify.ClassRevoked {
		t.Errorf("Refresh of a subject that is no GUID = %v, want revoked", err)
	}
}

func TestSettingsRules(t *testing.T) {
	t.Parallel()
	shape := ldap.Provider{}.Descriptor().Settings
	ok := `{"url":"ldap://dir.example:389","base_dn":"dc=example,dc=org"}`
	if err := shape.Validate(json.RawMessage(ok)); err != nil {
		t.Fatalf("a valid setting: %v", err)
	}
	bad := map[string]string{
		"a plain http url":       `{"url":"http://dir.example","base_dn":"dc=x"}`,
		"a url with a path":      `{"url":"ldap://dir.example/dc=x","base_dn":"dc=x"}`,
		"no base dn":             `{"url":"ldap://dir.example","base_dn":" "}`,
		"a filter with no token": `{"url":"ldap://dir.example","base_dn":"dc=x","user_filter":"(uid=*)"}`,
		"a CA that is no PEM":    `{"url":"ldap://dir.example","base_dn":"dc=x","ca_cert":"nope"}`,
		"another subject":        `{"url":"ldap://dir.example","base_dn":"dc=x","subject_attribute":"dn"}`,
	}
	for name, raw := range bad {
		if err := shape.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// shutDown stops the listener of the directory, so the next connection is refused.
func shutDown(t *testing.T, d *fakeDirectory) {
	t.Helper()
	defer func() {
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}()
}

func TestTheServiceAccountIsWholeOrAbsent(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	st, err := entityext.NewSettings(r.settings(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	anon, err := entityext.NewSettings(r.settings(t, func(s map[string]any) { delete(s, "bind_dn") }))
	if err != nil {
		t.Fatal(err)
	}
	p := ldap.Provider{Directory: ldapclientservice.New()}
	for name, c := range map[string]authplugin.Config{
		"a bind dn with no password":  {Slug: "ldap", Settings: st},
		"a bind dn with an empty one": {Slug: "ldap", Settings: st, Secret: json.RawMessage(`{"bind_password":""}`)},
		"a password with no bind dn":  {Slug: "ldap", Settings: anon, Secret: secret()},
	} {
		if _, err := p.Configure(r.env.Env, c); err == nil {
			t.Errorf("%s: Configure accepted the instance", name)
		}
	}
	if len(r.dir.bindAttempts()) != 0 {
		t.Errorf("the directory got binds: %q", r.dir.bindAttempts())
	}
	m, err := p.Configure(r.env.Env, authplugin.Config{Slug: "ldap", Settings: anon})
	if err != nil {
		t.Fatalf("an anonymous instance: %v", err)
	}
	if err := m.Check(t.Context()); err != nil {
		t.Errorf("Check of an anonymous instance: %v", err)
	}
	for _, b := range r.dir.bindAttempts() {
		if strings.HasSuffix(b, "\x00") {
			t.Errorf("a bind with an empty password was sent: %q", b)
		}
	}
}

func TestTheProviderNeedsAClient(t *testing.T) {
	t.Parallel()
	r := newRig(t, false)
	st, err := entityext.NewSettings(r.settings(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (ldap.Provider{}).Configure(r.env.Env, authplugin.Config{Slug: "ldap", Settings: st, Secret: secret()}); err == nil {
		t.Error("Configure accepted a provider with no directory client")
	}
}
