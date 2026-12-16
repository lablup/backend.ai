package vfolderfiletokenservice_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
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
	service "github.com/lablup/backend.ai/internal/service/vfolderfiletoken"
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

// fakeStore grants the operations in allowed and records the operations it was asked.
type fakeStore struct {
	allowed []rbac.Permission
	asked   []rbac.Permission
	volume  string
}

func (f *fakeStore) FileTarget(_ context.Context, id entity.VFolderID, op rbac.SingleOp) (vfolder.FileTarget, error) {
	f.asked = append(f.asked, op.Permission)
	if !slices.Contains(f.allowed, op.Permission) {
		return vfolder.FileTarget{}, errcode.NewEntity(vfolder.Type(), errcode.Create, errcode.Forbidden)
	}
	return vfolder.FileTarget{VFolderID: id, VolumeName: f.volume, QuotaScopeID: quotaScope}, nil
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
	st := &fakeStore{allowed: []rbac.Permission{rbac.PermissionRead}, volume: volume}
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
		Operations: []string{"download", "list"}, PathPrefix: "data", ReadOnly: true,
	}
	if !slices.Equal(c.Operations, want.Operations) {
		t.Errorf("operations = %v", c.Operations)
	}
	c.Operations, want.Operations = nil, nil
	if !reflect.DeepEqual(c, want) {
		t.Errorf("claims = %+v, want %+v", c, want)
	}
	if !slices.Equal(st.asked, []rbac.Permission{rbac.PermissionRead}) {
		t.Errorf("the store was asked %v, want the READ only", st.asked)
	}
}

func TestVerifierRejectsAForgedAnotherAudAndAnExpiredToken(t *testing.T) {
	st := &fakeStore{allowed: []rbac.Permission{rbac.PermissionRead}, volume: volume}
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
	denied := &fakeStore{allowed: []rbac.Permission{rbac.PermissionRead}, volume: volume}
	if _, err := newService(t, denied, config()).Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"upload"}}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a user without the UPDATE: %v, want forbidden", err)
	}
	if !slices.Equal(denied.asked, []rbac.Permission{rbac.PermissionUpdate}) {
		t.Errorf("asked %v, want the UPDATE", denied.asked)
	}

	st := &fakeStore{allowed: []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate}, volume: volume}
	tok, err := newService(t, st, config()).Issue(userCtx(user), id, vfolder.FileTokenInput{Operations: []string{"download", "delete"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.asked, []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate}) {
		t.Errorf("asked %v, want the READ then the UPDATE", st.asked)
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
	ok := &fakeStore{allowed: []rbac.Permission{rbac.PermissionRead}, volume: volume}
	cases := map[string]struct {
		s    *service.Service
		ctx  context.Context
		in   vfolder.FileTokenInput
		want errcode.Kind
	}{
		"invalid input":       {newService(t, ok, config()), userCtx(user), vfolder.FileTokenInput{}, errcode.InvalidInput},
		"no proxy configured": {newService(t, ok, service.Config{}), userCtx(user), vfolder.FileTokenInput{Operations: []string{"list"}}, errcode.NotImplemented},
		"no actor":            {newService(t, ok, config()), context.Background(), vfolder.FileTokenInput{Operations: []string{"list"}}, errcode.Unauthorized},
		"volume not served":   {newService(t, &fakeStore{allowed: ok.allowed, volume: "other"}, config()), userCtx(user), vfolder.FileTokenInput{Operations: []string{"list"}}, errcode.Internal},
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
