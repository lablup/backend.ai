package app_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

func testPostgres() db.Options { return db.Options{URL: "postgres://localhost/secrets_test"} }

func testKey(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, secret.KeySize))
}

func TestSecretEncryptionRoundTrips(t *testing.T) {
	c, err := app.Options{Postgres: testPostgres(), SecretEncryption: secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider:    &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": testKey(1)}},
	}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pool := app.SecretPool(c)
	v, err := pool.Encrypt(t.Context(), "s3cret", "keypairs.secret_key")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(v.String(), "s3cret") {
		t.Fatal("the stored form holds the plaintext")
	}
	got, err := pool.Decrypt(t.Context(), v, "keypairs.secret_key")
	if err != nil || got != "s3cret" {
		t.Fatalf("Decrypt = %q, %v, want s3cret", got, err)
	}
}

func TestSecretEncryptionDefaultsToPlaintext(t *testing.T) {
	c, err := app.Options{Postgres: testPostgres()}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pool := app.SecretPool(c)
	if pool == nil || pool.WriteProvider() != secret.ProviderPlain {
		t.Fatalf("the default pool = %v, want a plain pool", pool)
	}
}

func TestSecretEncryptionRejectsMisconfiguration(t *testing.T) {
	good := map[string]string{"v1": testKey(1)}
	tests := []struct {
		name string
		in   secretcol.Config
		want error
	}{
		{"write provider without keys", secretcol.Config{WriteProviderType: secret.ProviderConfig}, secret.ErrMisconfigured},
		{"active key missing", secretcol.Config{ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v2", Keys: good}}, secret.ErrUnknownKeyID},
		{"short key", secretcol.Config{ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": "AAAA"}}}, secret.ErrInvalidKeyMaterial},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := app.Options{Postgres: testPostgres(), SecretEncryption: tt.in}.Complete()
			if !errors.Is(err, tt.want) {
				t.Fatalf("Complete error = %v, want %v", err, tt.want)
			}
			if err != nil && strings.Contains(err.Error(), testKey(1)) {
				t.Fatal("the error holds the key material")
			}
		})
	}
}

func TestSecretEncryptionFileFlag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.json")
	body := `{"write-provider-type":"config","config-provider":{"active-key-id":"v1","keys":{"v1":"` + testKey(2) + `"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := app.ParseOptions([]string{"-secret-encryption-file", path})
	if err != nil {
		t.Fatal(err)
	}
	o.Postgres = testPostgres()
	c, err := o.Complete()
	if err != nil {
		t.Fatal(err)
	}
	if got := app.SecretPool(c).WriteProvider(); got != secret.ProviderConfig {
		t.Fatalf("write provider = %q, want config", got)
	}
	if err := os.WriteFile(path, []byte(`{"write-provider":"config"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ParseOptions([]string{"-secret-encryption-file", path}); err == nil {
		t.Fatal("an unknown key was accepted")
	}
}

func TestEverySlotIsDistinctAndEmptySlotsDoNothing(t *testing.T) {
	types := app.SlotTypes()
	sorted := slices.Clone(types)
	slices.Sort(sorted)
	if len(slices.Compact(sorted)) != len(types) {
		t.Fatalf("two slots share a type: %v", types)
	}
	if err := app.ConnectEmptySlots(&resolver.Resolver{}); err != nil {
		t.Fatal(err)
	}
}
