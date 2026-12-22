package vfolder_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func tokenOf(alg, kid string, key []byte, claims vfolder.FileTokenClaims) string {
	enc := base64.RawURLEncoding
	body, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	signing := enc.EncodeToString([]byte(`{"alg":"`+alg+`","typ":"JWT","kid":"`+kid+`"}`)) + "." + enc.EncodeToString(body)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil))
}

func TestFileTokenKeysVerify(t *testing.T) {
	key := bytes.Repeat([]byte{'k'}, vfolder.MinFileTokenKeyBytes)
	other := bytes.Repeat([]byte{'o'}, vfolder.MinFileTokenKeyBytes)
	keys := vfolder.FileTokenKeys{Name: "proxy-a", Keys: map[string][]byte{"v1": key}}
	now := time.Unix(1_800_000_000, 0)
	claims := vfolder.FileTokenClaims{Aud: "proxy-a", Exp: now.Unix() + 60, PathPrefix: "a", Operations: []vfolder.FileOperation{vfolder.FileList}}
	signed, err := vfolder.SignFileToken("v1", key, claims)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := keys.Verify(signed, now); err != nil || got.PathPrefix != "a" || !got.Allows(vfolder.FileList) {
		t.Fatalf("a valid token: %+v %v", got, err)
	}
	with := func(edit func(*vfolder.FileTokenClaims)) vfolder.FileTokenClaims {
		c := claims
		edit(&c)
		return c
	}
	parts := strings.Split(signed, ".")
	cases := map[string]string{
		"expired":         tokenOf("HS256", "v1", key, with(func(c *vfolder.FileTokenClaims) { c.Exp = now.Unix() })),
		"another proxy":   tokenOf("HS256", "v1", key, with(func(c *vfolder.FileTokenClaims) { c.Aud = "proxy-b" })),
		"wrong key":       tokenOf("HS256", "v1", other, claims),
		"unknown kid":     tokenOf("HS256", "v2", key, claims),
		"alg none":        tokenOf("none", "v1", key, claims),
		"alg HS512":       tokenOf("HS512", "v1", key, claims),
		"no signature":    parts[0] + "." + parts[1] + ".",
		"two parts":       parts[0] + "." + parts[1],
		"changed claims":  parts[0] + "." + strings.Split(tokenOf("HS256", "v1", key, with(func(c *vfolder.FileTokenClaims) { c.PathPrefix = "." })), ".")[1] + "." + parts[2],
		"escaping prefix": tokenOf("HS256", "v1", key, with(func(c *vfolder.FileTokenClaims) { c.PathPrefix = "../x" })),
	}
	for name, token := range cases {
		if _, err := keys.Verify(token, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if s := fmt.Sprintf("%v %#v %v", keys, keys, keys.LogValue()); strings.Contains(s, "kkkk") || strings.Contains(s, "107 107") {
		t.Errorf("the keys are printed: %s", s)
	}
}

func TestFileTokenClaims(t *testing.T) {
	c := vfolder.FileTokenClaims{PathPrefix: "a/b", ReadOnly: true, Operations: []vfolder.FileOperation{vfolder.FileList, vfolder.FileDelete}}
	if c.Allows(vfolder.FileDelete) || c.Allows(vfolder.FileMkdir) || !c.Allows(vfolder.FileList) {
		t.Error("a read-only token allows a change or an operation it does not name")
	}
	for p, want := range map[string]bool{"a/b": true, "a/b/c": true, "a": false, "a/bc": false, ".": false} {
		if c.Covers(p) != want {
			t.Errorf("Covers(%q) = %v", p, !want)
		}
	}
	for p, want := range map[string]bool{".": true, "a/b": true, "": false, "/a": false, "..": false, "a/../b": false, "a//b": false, "a/": false, "a\x00": false} {
		if vfolder.ValidFilePath(p) != want {
			t.Errorf("ValidFilePath(%q) = %v", p, !want)
		}
	}
}
