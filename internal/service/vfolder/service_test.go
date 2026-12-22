package vfolderservice_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	service "github.com/lablup/backend.ai/internal/service/vfolder"
)

const (
	volume     = "vol1"
	proxyName  = "proxy1"
	activeKID  = "k2"
	oldKID     = "k1"
	proxyURL   = "https://proxy1.example.com:6021"
	quotaScope = "project:00000000-0000-0000-0000-000000000001"
)

func activeKey() []byte { return []byte("0123456789abcdef0123456789abcdef") }

func oldKey() []byte { return []byte("fedcba9876543210fedcba9876543210") }

func issuedAt() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

func config() service.Config {
	enc := base64.StdEncoding.EncodeToString
	return service.Config{Proxies: map[string]service.Proxy{proxyName: {
		ClientAPI: proxyURL, Volumes: []string{volume}, ActiveKID: activeKID,
		Keys: map[string]string{oldKID: enc(oldKey()), activeKID: enc(activeKey())},
	}}}
}

// fakeStore decides a grant: it refuses a grant that changes files unless write is set, and
// records the grants it was asked.
type fakeStore struct {
	write  bool
	asked  []vfolder.FileGrant
	volume string
	folder string
}

func (f *fakeStore) FileTarget(_ context.Context, id entity.VFolderID, g vfolder.FileGrant) (vfolder.FileTarget, error) {
	f.asked = append(f.asked, g)
	if g.Writes() && !f.write {
		return vfolder.FileTarget{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.Forbidden)
	}
	return vfolder.FileTarget{VFolderID: id, VolumeName: f.volume, QuotaScopeID: quotaScope, RelativePath: f.folder}, nil
}

func newService(t *testing.T, st *fakeStore, c service.Config) *service.Service {
	t.Helper()
	reg, err := service.NewRegistry(c)
	if err != nil {
		t.Fatal(err)
	}
	s, err := service.New(service.Deps{Store: st, Proxies: reg, Now: func() time.Time { return issuedAt() }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func userCtx(id entity.UserID) context.Context {
	u := requestctx.ActorUser{ID: id, Role: rbac.User}
	return requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
}

func ids() (entity.VFolderID, entity.UserID) {
	return entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
}

// claims are the claims of a token as the Storage Proxy reads them.
type claims struct {
	Aud          string   `json:"aud"`
	Sub          string   `json:"sub"`
	Iat          int64    `json:"iat"`
	Exp          int64    `json:"exp"`
	VFolderID    string   `json:"vfolder_id"`
	QuotaScopeID string   `json:"quota_scope_id"`
	Volume       string   `json:"volume"`
	Operations   []string `json:"operations"`
	PathPrefix   string   `json:"path_prefix"`
	ReadOnly     bool     `json:"read_only"`
	RelativePath string   `json:"relative_path"`
}

// verify is the check of the Storage Proxy of BEP-1086 and BEP-1093: the algorithm is fixed
// per key and not taken from the header, the key is picked by kid, the signature is HMAC-SHA256,
// the aud is the proxy itself and the token has not expired.
func verify(token, aud string, keys map[string][]byte, now time.Time) (claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return claims{}, errors.New("not a compact JWT")
	}
	enc := base64.RawURLEncoding
	rawHeader, err := enc.DecodeString(parts[0])
	if err != nil {
		return claims{}, err
	}
	var h struct{ Alg, Typ, KID string }
	if err := json.Unmarshal(rawHeader, &h); err != nil {
		return claims{}, err
	}
	if h.Alg != "HS256" {
		return claims{}, errors.New("unexpected alg " + h.Alg)
	}
	key, ok := keys[h.KID]
	if !ok {
		return claims{}, errors.New("unknown kid")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	sig, err := enc.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return claims{}, errors.New("bad signature")
	}
	raw, err := enc.DecodeString(parts[1])
	if err != nil {
		return claims{}, err
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return claims{}, err
	}
	if c.Aud != aud {
		return claims{}, errors.New("another aud")
	}
	if !now.Before(time.Unix(c.Exp, 0)) {
		return claims{}, errors.New("expired")
	}
	return c, nil
}

func TestIssueSignsADownloadTokenTheStorageProxyVerifies(t *testing.T) {
	st := &fakeStore{volume: volume, folder: "ab/cd/y"}
	s := newService(t, st, config())
	id, user := ids()
	prefix := "data"

	tok, err := s.Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"download", "list"}, PathPrefix: &prefix})
	if err != nil {
		t.Fatal(err)
	}
	if tok.URL != proxyURL || !tok.ExpiresAt.Equal(issuedAt().Add(vfolder.FileTokenReadTTL)) {
		t.Errorf("token = url %q, expires %v", tok.URL, tok.ExpiresAt)
	}
	c, err := verify(tok.Token, proxyName, map[string][]byte{oldKID: oldKey(), activeKID: activeKey()}, issuedAt().Add(time.Minute))
	if err != nil {
		t.Fatalf("the Storage Proxy rejects the token: %v", err)
	}
	want := claims{
		Aud: proxyName, Sub: user.String(), Iat: issuedAt().Unix(), Exp: issuedAt().Add(vfolder.FileTokenReadTTL).Unix(),
		VFolderID: id.String(), QuotaScopeID: quotaScope, Volume: volume,
		Operations: []string{"download", "list"}, PathPrefix: "data", ReadOnly: true, RelativePath: "ab/cd/y",
	}
	if !slices.Equal(c.Operations, want.Operations) {
		t.Errorf("operations = %v", c.Operations)
	}
	c.Operations, want.Operations = nil, nil
	if !reflect.DeepEqual(c, want) {
		t.Errorf("claims = %+v, want %+v", c, want)
	}
	if len(st.asked) != 1 || st.asked[0].Writes() {
		t.Errorf("the store was asked %+v, want one read grant", st.asked)
	}
}

func TestVerifierRejectsAForgedAnotherAudAndAnExpiredToken(t *testing.T) {
	st := &fakeStore{volume: volume}
	s := newService(t, st, config())
	id, user := ids()
	tok, err := s.Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"download"}})
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string][]byte{oldKID: oldKey(), activeKID: activeKey()}
	if _, err := verify(tok.Token, "proxy2", keys, issuedAt()); err == nil {
		t.Error("a token of another aud verified")
	}
	if _, err := verify(tok.Token, proxyName, keys, tok.ExpiresAt); err == nil {
		t.Error("an expired token verified")
	}
	if _, err := verify(tok.Token, proxyName, map[string][]byte{activeKID: oldKey()}, issuedAt()); err == nil {
		t.Error("a token verified with another key")
	}
	forged := tok.Token[:len(tok.Token)-2] + "AA"
	if _, err := verify(forged, proxyName, keys, issuedAt()); err == nil {
		t.Error("a token with a changed signature verified")
	}
}

func TestIssueForAWriteNeedsTheUpdateAndIsShortLived(t *testing.T) {
	id, user := ids()
	denied := &fakeStore{volume: volume}
	if _, err := newService(t, denied, config()).Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"upload"}}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a user without the UPDATE: %v, want forbidden", err)
	}

	st := &fakeStore{write: true, volume: volume}
	tok, err := newService(t, st, config()).Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"download", "delete"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.asked) != 1 || !st.asked[0].Reads() || !st.asked[0].Writes() {
		t.Errorf("asked %+v, want one grant that reads and writes", st.asked)
	}
	c, err := verify(tok.Token, proxyName, map[string][]byte{activeKID: activeKey()}, issuedAt())
	if err != nil {
		t.Fatal(err)
	}
	if c.ReadOnly || c.Exp != issuedAt().Add(vfolder.FileTokenDestructiveTTL).Unix() {
		t.Errorf("claims = %+v", c)
	}
}

func TestIssueFailures(t *testing.T) {
	id, user := ids()
	ok := &fakeStore{volume: volume}
	cases := map[string]struct {
		s    *service.Service
		ctx  context.Context
		in   vfolder.FileTokenInput
		want errcode.Kind
	}{
		"invalid input":       {newService(t, ok, config()), userCtx(user), vfolder.FileTokenInput{}, errcode.InvalidInput},
		"no proxy configured": {newService(t, ok, service.Config{}), userCtx(user), vfolder.FileTokenInput{Operations: []string{"list"}}, errcode.NotImplemented},
		"no actor":            {newService(t, ok, config()), context.Background(), vfolder.FileTokenInput{Operations: []string{"list"}}, errcode.Unauthorized},
		"volume not served":   {newService(t, &fakeStore{volume: "other"}, config()), userCtx(user), vfolder.FileTokenInput{Operations: []string{"list"}}, errcode.Internal},
	}
	for name, c := range cases {
		if _, err := c.s.Issue(c.ctx, id, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestNewRegistryRejectsABadConfig(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString
	good := func() service.Proxy {
		return service.Proxy{ClientAPI: proxyURL, Volumes: []string{"a"}, ActiveKID: "k", Keys: map[string]string{"k": enc(activeKey())}}
	}
	mut := func(f func(*service.Proxy)) service.Config {
		p := good()
		f(&p)
		return service.Config{Proxies: map[string]service.Proxy{"p": p}}
	}
	for name, c := range map[string]service.Config{
		"relative address": mut(func(p *service.Proxy) { p.ClientAPI = "proxy:6021" }),
		"no active key":    mut(func(p *service.Proxy) { p.ActiveKID = "other" }),
		"short key":        mut(func(p *service.Proxy) { p.Keys["k"] = enc([]byte("short")) }),
		"not base64":       mut(func(p *service.Proxy) { p.Keys["k"] = "***" }),
		"volume twice":     {Proxies: map[string]service.Proxy{"p": good(), "q": good()}},
	} {
		_, err := service.NewRegistry(c)
		if err == nil {
			t.Errorf("%s: want an error", name)
			continue
		}
		if strings.Contains(err.Error(), enc(activeKey())) {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
	if _, err := service.NewRegistry(service.Config{}); err != nil {
		t.Errorf("no proxy: %v", err)
	}
}

func TestIssueTruncatesTheTimeToTheSecond(t *testing.T) {
	fractional := issuedAt().Add(987654321 * time.Nanosecond)
	reg, err := service.NewRegistry(config())
	if err != nil {
		t.Fatal(err)
	}
	s, err := service.New(service.Deps{Store: &fakeStore{volume: volume}, Proxies: reg, Now: func() time.Time { return fractional }})
	if err != nil {
		t.Fatal(err)
	}
	id, user := ids()
	tok, err := s.Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"list"}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := verify(tok.Token, proxyName, map[string][]byte{activeKID: activeKey()}, issuedAt())
	if err != nil {
		t.Fatal(err)
	}
	if tok.ExpiresAt.Nanosecond() != 0 || tok.ExpiresAt.Unix() != c.Exp || c.Iat != issuedAt().Unix() {
		t.Errorf("expires_at %v, exp %d, iat %d", tok.ExpiresAt, c.Exp, c.Iat)
	}
}

func TestConfigRejectsWhatTheFileGetsWrong(t *testing.T) {
	enc := base64.StdEncoding.EncodeToString
	key := enc(activeKey())
	write := func(body string) string {
		path := filepath.Join(t.TempDir(), "proxies.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := `{"proxies":{"p":{"client_api":"https://p.example.com","volumes":["v"],"active_kid":"k","keys":{"k":"` + key + `"}}}}`
	c, err := service.ReadConfig(write(good))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.NewRegistry(c); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("config", "proxies", c)
	if got := logged.String(); strings.Contains(got, key) || !strings.Contains(got, "kids") {
		t.Errorf("log value = %s", got)
	}
	for _, shown := range []string{fmt.Sprint(c), fmt.Sprintf("%v", c.Proxies["p"]), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprintf("%#v", c.Proxies["p"])} {
		if strings.Contains(shown, key) {
			t.Errorf("a formatted value shows the key: %s", shown)
		}
	}
	for name, body := range map[string]string{
		"unknown key": strings.Replace(good, `"volumes"`, `"volume":["v"],"volumes"`, 1),
		"trailing":    good + `{}`,
		"not json":    `proxies`,
	} {
		if _, err := service.ReadConfig(write(body)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := service.ReadConfig(filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Error("a missing file: want an error")
	}
	bad := map[string]service.Proxy{
		"no volumes":   {ClientAPI: proxyURL, ActiveKID: "k", Keys: map[string]string{"k": key}},
		"empty volume": {ClientAPI: proxyURL, Volumes: []string{""}, ActiveKID: "k", Keys: map[string]string{"k": key}},
		"empty kid":    {ClientAPI: proxyURL, Volumes: []string{"v"}, ActiveKID: "", Keys: map[string]string{"": key}},
	}
	for name, p := range bad {
		if _, err := service.NewRegistry(service.Config{Proxies: map[string]service.Proxy{"p": p}}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
