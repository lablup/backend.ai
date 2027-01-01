package app_test

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/worker/app"
)

func TestSecretEncryptionFileFlagBuildsThePool(t *testing.T) {
	t.Parallel()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, secret.KeySize))
	path := filepath.Join(t.TempDir(), "secret.json")
	body := `{"write-provider-type":"config","config-provider":{"active-key-id":"v1","keys":{"v1":"` + key + `"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := app.ParseOptions([]string{"-secret-encryption-file", path})
	if err != nil {
		t.Fatal(err)
	}
	o.Postgres = db.Options{URL: "postgres://localhost/secrets_test"}
	c, err := o.Complete()
	if err != nil {
		t.Fatal(err)
	}
	if got := app.SecretPool(c).WriteProvider(); got != secret.ProviderConfig {
		t.Fatalf("write provider = %q, want config", got)
	}
	if err := os.WriteFile(path, []byte(body+"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ParseOptions([]string{"-secret-encryption-file", path}); err == nil {
		t.Fatal("a second JSON value was accepted")
	}
}
