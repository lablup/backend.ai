package storageproxy_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

func TestVerifyUsage(t *testing.T) {
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	v, err := storageproxy.NewVerifier([]storageproxy.Key{key}, storageproxy.Options{})
	if err != nil {
		t.Fatal(err)
	}
	proxy := uuid.Must(uuid.NewV7())
	scope := "project:" + uuid.Must(uuid.NewV7()).String()
	signed, err := storageproxy.SignUsage(key, storageproxy.Usage{
		Volume: "vol1", StorageProxyID: proxy, UpdatedAt: time.Unix(1_800_000_000, 5).UTC(), Scopes: map[string]int64{scope: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := signed.Encode()
	if err != nil {
		t.Fatal(err)
	}
	want := storageproxy.ExpectedUsage{StorageProxyID: proxy, Volume: "vol1"}
	got, err := v.VerifyUsage(data, want)
	if err != nil || got.Scopes[scope] != 10 {
		t.Fatalf("VerifyUsage() = %+v, %v", got, err)
	}
	other := want
	other.Volume = "vol2"
	otherProxy := want
	otherProxy.StorageProxyID = uuid.Must(uuid.NewV7())
	edit := func(old, new string) []byte { return []byte(strings.Replace(string(data), old, new, 1)) }
	unsigned := []byte(`{"volume":"vol1","updated_at":"2027-01-15T08:00:00Z","scopes":{"` + scope + `":10}}`)
	for name, c := range map[string]struct {
		data []byte
		want storageproxy.ExpectedUsage
	}{
		"changed bytes":   {edit(`":10`, `":11`), want},
		"other volume":    {data, other},
		"other proxy":     {data, otherProxy},
		"unsigned":        {unsigned, want},
		"not a scope":     {edit(scope, "nobody"), want},
		"negative":        {edit(`":10`, `":-1`), want},
		"unknown field":   {edit(`{`, `{"x":1,`), want},
		"not JSON":        {[]byte("usage"), want},
		"over size":       {append(data, bytes.Repeat([]byte(" "), storageproxy.MaxUsageSize)...), want},
		"wrong signature": {edit(signed.HMAC, strings.Repeat("0", 64)), want},
	} {
		if _, err := v.VerifyUsage(c.data, c.want); err == nil {
			t.Errorf("%s: VerifyUsage() succeeded", name)
		}
	}
}

func TestSignUsageRefusesTooManyScopes(t *testing.T) {
	key, err := storageproxy.NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	scopes := make(map[string]int64, storageproxy.MaxUsageScopes+1)
	for range storageproxy.MaxUsageScopes + 1 {
		scopes["user:"+uuid.Must(uuid.NewV7()).String()] = 1
	}
	if _, err := storageproxy.SignUsage(key, storageproxy.Usage{
		Volume: "vol1", StorageProxyID: uuid.Must(uuid.NewV7()), UpdatedAt: time.Unix(1_800_000_000, 0), Scopes: scopes,
	}); err == nil {
		t.Error("SignUsage() succeeded over the limit of scopes")
	}
}
