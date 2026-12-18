package secretcol_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

const (
	keyV1 = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

	registrySecret schema.Col[string] = "container_registries.secret"
	otherSecret    schema.Col[string] = "notification_channels.secret"
)

func newPool(t *testing.T, write secret.ProviderType) *secret.Pool {
	t.Helper()
	p, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": keyV1}})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := secret.NewPool([]secret.KeyProvider{p}, write)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestColumnEncryptsUnderTheAADOfTheColumn(t *testing.T) {
	t.Parallel()
	pool := newPool(t, secret.ProviderConfig)
	reg, err := secretcol.New(pool, registrySecret)
	if err != nil {
		t.Fatal(err)
	}
	other, err := secretcol.New(pool, otherSecret)
	if err != nil {
		t.Fatal(err)
	}
	if reg.AAD() != "container_registries.secret" {
		t.Fatalf("aad = %q", reg.AAD())
	}
	stored, err := reg.Encrypt(t.Context(), `{"password":"s3cret-password-value"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "bai-enc:1:config:v1:") || strings.Contains(stored, "s3cret-password-value") {
		t.Fatalf("stored = %q", stored)
	}
	got, err := reg.Decrypt(t.Context(), stored)
	if err != nil || got != `{"password":"s3cret-password-value"}` {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
	if _, err := other.Decrypt(t.Context(), stored); err == nil {
		t.Fatal("a value copied to another column decrypts")
	}
}

func TestColumnWithoutAWriteProviderStoresPlaintext(t *testing.T) {
	t.Parallel()
	pool := newPool(t, secret.ProviderPlain)
	c, err := secretcol.New(pool, registrySecret)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := c.Encrypt(t.Context(), "pw")
	if err != nil || strings.HasPrefix(stored, "bai-enc:") {
		t.Fatalf("Encrypt = %q, %v", stored, err)
	}
	// A legacy plaintext value reads as it is.
	if got, err := c.Decrypt(t.Context(), "legacy"); err != nil || got != "legacy" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
}

func TestNewRejectsMissingInput(t *testing.T) {
	t.Parallel()
	if _, err := secretcol.New(nil, registrySecret); err == nil {
		t.Error("a nil pool is accepted")
	}
	if _, err := secretcol.New(newPool(t, secret.ProviderPlain), ""); err == nil {
		t.Error("an empty column is accepted")
	}
}

func TestARowBoundColumnDoesNotDecryptInAnotherRow(t *testing.T) {
	t.Parallel()
	pool := newPool(t, secret.ProviderConfig)
	c, err := secretcol.NewRowBound(pool, "user_identities.refresh_token")
	if err != nil {
		t.Fatal(err)
	}
	rowA, rowB := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	stored, err := c.EncryptFor(t.Context(), rowA, "refresh-1")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.DecryptFor(t.Context(), rowA, stored); err != nil || got != "refresh-1" {
		t.Fatalf("DecryptFor of the row = %q, %v", got, err)
	}
	if _, err := c.DecryptFor(t.Context(), rowB, stored); err == nil {
		t.Fatal("a value copied to another row decrypts")
	}
	if _, err := c.Encrypt(t.Context(), "x"); err == nil {
		t.Fatal("Encrypt of a row bound column succeeded without a row id")
	}
	if _, err := c.Decrypt(t.Context(), stored); err == nil {
		t.Fatal("Decrypt of a row bound column succeeded without a row id")
	}
}

func TestAColumnThatIsNotRowBoundIgnoresTheRowID(t *testing.T) {
	t.Parallel()
	pool := newPool(t, secret.ProviderConfig)
	c, err := secretcol.New(pool, registrySecret)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := c.EncryptFor(t.Context(), uuid.Must(uuid.NewV7()), "pw")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Decrypt(t.Context(), stored); err != nil || got != "pw" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
}
