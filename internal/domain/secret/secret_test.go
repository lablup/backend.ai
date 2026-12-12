package secret_test

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/secret"
)

// The keys and the stored values below were produced by the Python implementation of main
// (ai.backend.manager.secret, ConfigKeyProvider and SecretValue.serialize): key v1 is the
// bytes 0..31 and key v2 the bytes 100..131, both url-safe base64.
const (
	keyV1 = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	keyV2 = "ZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXp7fH1-f4CBgoM="

	ctxKeypair  = "keypairs.secret_key"
	ctxRegistry = "container_registries.secret"

	pyV2Keypair = "bai-enc:1:config:v2:3ajYiTvYRqnM5jootQwjKcPuYciQsBidSOBEvdvrIHnWldyWrLiwad9U-4l_fSUjkGGPS6QpR4dC23gV:xTFaBjM_2ccfwt-X:cQIydh2H81tekDecpqDQlB7mAikbiH9Jg8rj3QgRJQ=="
	pyV2JSON    = "bai-enc:1:config:v2:G9RoRMX_oRm3t9YUsiwH-VpRLHH_LVAIU0nzQAywOOefFS1lzJOlQucGHHKWvV4Ah1RnPMB_ijSu6qEU:subSxpRugE2tgFdT:Wsn9pFfr9dvA3bSOG89gySdajhF-mTe-IZ67yBJN7bA="
	pyV1Keypair = "bai-enc:1:config:v1:TFLn7lXisAGP08vmpxihIcFGyyrruPCm0cnndXkQyPoAs7GPKSk7Sv3n683fojU2tE4PPX0Qdh_Nu2QV:RjlhBAgerbdgJRf5:RqncYTIX0C7UkzOzaApyifksvhSs7wH6eqvuiUM="
)

func newConfig(t *testing.T, active string, keys map[string]string) *secret.ConfigProvider {
	t.Helper()
	p, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: active, Keys: keys})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newPool(t *testing.T) *secret.Pool {
	t.Helper()
	p := newConfig(t, "v2", map[string]string{"v1": keyV1, "v2": keyV2})
	pool, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestDecryptsValuesFromPython(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	cases := []struct {
		name, stored, context, want string
	}{
		{"active key, non-ASCII", pyV2Keypair, ctxKeypair, "s3cr3t-é-value"},
		{"active key, JSON", pyV2JSON, ctxRegistry, `{"password":"p"}`},
		{"retired key", pyV1Keypair, ctxKeypair, "old-key-value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := pool.DecryptStored(t.Context(), c.stored, c.context)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestGoOutputFollowsTheFormat(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	v, err := pool.Encrypt(t.Context(), "hello", ctxKeypair)
	if err != nil {
		t.Fatal(err)
	}
	stored := v.Serialize()
	// The prefix and the field layout main parses: marker, version, provider, key id, then three
	// base64url fields (padded, 12-byte nonce).
	parts := strings.Split(stored, ":")
	if len(parts) != 7 || parts[0] != "bai-enc" || parts[1] != "1" || parts[2] != "config" || parts[3] != "v2" {
		t.Fatalf("stored form %q", stored)
	}
	for _, f := range parts[4:] {
		if strings.ContainsAny(f, "+/") || len(f)%4 != 0 {
			t.Fatalf("field %q is not padded base64url", f)
		}
	}
	back, err := pool.DecryptStored(t.Context(), stored, ctxKeypair)
	if err != nil || back != "hello" {
		t.Fatalf("round trip: %q, %v", back, err)
	}
	// Each encryption draws a new data key and nonce.
	v2, err := pool.Encrypt(t.Context(), "hello", ctxKeypair)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Serialize() == stored {
		t.Fatal("two encryptions of the same value are equal")
	}
}

func TestParseSerializeRoundTrip(t *testing.T) {
	t.Parallel()
	for _, stored := range []string{pyV2Keypair, pyV2JSON, pyV1Keypair} {
		v, err := secret.ParseValue(stored)
		if err != nil {
			t.Fatal(err)
		}
		if v.Serialize() != stored {
			t.Fatalf("serialized %q, want %q", v.Serialize(), stored)
		}
	}
}

func TestUnmarkedValueIsPlaintext(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	got, err := pool.DecryptStored(t.Context(), "legacy-token_value", ctxKeypair)
	if err != nil || got != "legacy-token_value" {
		t.Fatalf("got %q, %v", got, err)
	}
	v, err := secret.ParseValue("")
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := v.Plaintext(); !ok || s != "" {
		t.Fatalf("empty value: %q %v", s, ok)
	}
}

func TestPlainWriteProviderStoresPlaintext(t *testing.T) {
	t.Parallel()
	pool, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	v, err := pool.Encrypt(t.Context(), "abc", ctxKeypair)
	if err != nil {
		t.Fatal(err)
	}
	if v.Serialize() != "abc" || pool.WriteProvider() != secret.ProviderPlain {
		t.Fatalf("stored %q provider %q", v.Serialize(), pool.WriteProvider())
	}
	if _, err := pool.Encrypt(t.Context(), "bai-enc:1:x", ctxKeypair); !errors.Is(err, secret.ErrInvalidFormat) {
		t.Fatalf("a plaintext with the marker: %v", err)
	}
}

func TestDecryptFailures(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	onlyV2 := func() *secret.Pool {
		p := newConfig(t, "v2", map[string]string{"v2": keyV2})
		pl, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}()
	otherKey := func() *secret.Pool {
		p := newConfig(t, "v2", map[string]string{"v2": keyV1})
		pl, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}()
	tampered := strings.Replace(pyV2Keypair, ":xTFaBjM_", ":xTFaBjN_", 1)
	cases := []struct {
		name    string
		pool    *secret.Pool
		stored  string
		context string
		want    error
	}{
		{"wrong context", pool, pyV2Keypair, ctxRegistry, secret.ErrDecryptionFailed},
		{"wrong key material", otherKey, pyV2Keypair, ctxKeypair, secret.ErrDecryptionFailed},
		{"key id not configured", onlyV2, pyV1Keypair, ctxKeypair, secret.ErrUnknownKeyID},
		{"tampered nonce", pool, tampered, ctxKeypair, secret.ErrDecryptionFailed},
		{"unknown provider", pool, "bai-enc:1:kms:v1:AAAA:BBBB:CCCC", ctxKeypair, secret.ErrUnknownProvider},
		{"unsupported version", pool, "bai-enc:2:config:v1:AAAA:BBBB:CCCC", ctxKeypair, secret.ErrUnsupportedVersion},
		{"too few fields", pool, "bai-enc:1:config:v1:AAAA:BBBB", ctxKeypair, secret.ErrInvalidFormat},
		{"no body", pool, "bai-enc:1", ctxKeypair, secret.ErrInvalidFormat},
		{"bad base64", pool, "bai-enc:1:config:v1:A!AA:BBBB:CCCC", ctxKeypair, secret.ErrInvalidFormat},
		{"empty ciphertext", pool, "bai-enc:1:config:v1:AAAA:BBBB:", ctxKeypair, secret.ErrInvalidFormat},
		{"plain provider named", pool, "bai-enc:1:plain:v1:AAAA:BBBB:CCCC", ctxKeypair, secret.ErrInvalidFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, err := c.pool.DecryptStored(t.Context(), c.stored, c.context)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestKeyIDMayHoldTheDelimiter(t *testing.T) {
	t.Parallel()
	p := newConfig(t, "org:2026:a", map[string]string{"org:2026:a": keyV1})
	pool, err := secret.NewPool([]secret.KeyProvider{p}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	v, err := pool.Encrypt(t.Context(), "x", ctxKeypair)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := secret.ParseValue(v.Serialize())
	if err != nil {
		t.Fatal(err)
	}
	e, _ := parsed.Encrypted()
	if e.WrappedKey.KeyID != "org:2026:a" {
		t.Fatalf("key id %q", e.WrappedKey.KeyID)
	}
	if got, err := pool.Decrypt(t.Context(), parsed, ctxKeypair); err != nil || got != "x" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestConfigProviderOptions(t *testing.T) {
	t.Parallel()
	short := "AAECAwQFBgc="
	cases := []struct {
		name string
		o    secret.ConfigProviderOptions
		want error
	}{
		{"active key missing", secret.ConfigProviderOptions{ActiveKeyID: "v9", Keys: map[string]string{"v1": keyV1}}, secret.ErrUnknownKeyID},
		{"no keys", secret.ConfigProviderOptions{ActiveKeyID: "v1"}, secret.ErrUnknownKeyID},
		{"not base64", secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": "%%%"}}, secret.ErrInvalidKeyMaterial},
		{"wrong size", secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": short}}, secret.ErrInvalidKeyMaterial},
		{"empty id", secret.ConfigProviderOptions{ActiveKeyID: "", Keys: map[string]string{"": keyV1}}, secret.ErrInvalidKeyMaterial},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if _, err := secret.NewConfigProvider(c.o); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
	// The standard alphabet is read too.
	std := strings.NewReplacer("-", "+", "_", "/").Replace(keyV2)
	if _, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: "v2", Keys: map[string]string{"v2": std}}); err != nil {
		t.Fatal(err)
	}
}

func TestPoolMisconfigured(t *testing.T) {
	t.Parallel()
	p := newConfig(t, "v1", map[string]string{"v1": keyV1})
	if _, err := secret.NewPool([]secret.KeyProvider{p, p}, secret.ProviderConfig); !errors.Is(err, secret.ErrMisconfigured) {
		t.Fatalf("two providers of one type: %v", err)
	}
	if _, err := secret.NewPool(nil, secret.ProviderConfig); !errors.Is(err, secret.ErrMisconfigured) {
		t.Fatalf("write provider not configured: %v", err)
	}
	pool, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.DecryptStored(t.Context(), pyV2Keypair, ctxKeypair); !errors.Is(err, secret.ErrUnknownProvider) {
		t.Fatalf("a value of an unconfigured provider: %v", err)
	}
}

// goV2Keypair was written by this package and decrypted by the Python implementation of main
// (ConfigKeyProvider.decrypt) with the same keys and context.
const goV2Keypair = "bai-enc:1:config:v2:HF8gCxmprWLKnM2ZAMJSTy2dpaNRqB9MP3kz2syLrE2FGQUlaOjx9z39U4FUH6l_DdENC4Xf4l9ZMyVQ:FZulrBkwz-xOzFqe:ez_8fp5M7NWVQg_xU5mvNIFDZVyokR_3J065"

func TestEmptyWriteProviderIsPlain(t *testing.T) {
	t.Parallel()
	pool, err := secret.NewPool(nil, "")
	if err != nil || pool.WriteProvider() != secret.ProviderPlain {
		t.Fatalf("pool %v, %v", pool, err)
	}
}

func TestValueWrittenByGoDecryptsInPython(t *testing.T) {
	t.Parallel()
	got, err := newPool(t).DecryptStored(t.Context(), goV2Keypair, ctxKeypair)
	if err != nil || got != "go-wrote-é" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestNonceOfAnotherLengthFailsWithoutPanic(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	parts := strings.Split(pyV2Keypair, ":")
	// parts: marker, version, provider, key id, wrapped key, nonce, ciphertext.
	short := append([]string(nil), parts...)
	short[5] = "xTFa"
	long := append([]string(nil), parts...)
	long[5] = parts[5] + "AAAA"
	badWrap := append([]string(nil), parts...)
	badWrap[4] = parts[4][:len(parts[4])-8]
	for name, fields := range map[string][]string{"short nonce": short, "long nonce": long, "short wrapped key": badWrap} {
		_, err := pool.DecryptStored(t.Context(), strings.Join(fields, ":"), ctxKeypair)
		if !errors.Is(err, secret.ErrDecryptionFailed) && !errors.Is(err, secret.ErrInvalidFormat) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestSecretTypesHideTheirContent(t *testing.T) {
	t.Parallel()
	plain, err := secret.Plain("hunter2-plaintext")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := secret.ParseValue(pyV2Keypair)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := enc.Encrypted()
	opts := secret.ConfigProviderOptions{ActiveKeyID: "v2", Keys: map[string]string{"v2": keyV2}}
	provider := newConfig(t, "v2", map[string]string{"v2": keyV2})
	var logs strings.Builder
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	logger.Info("x", "plain", plain, "enc", enc, "opts", opts)
	for name, v := range map[string]any{"plain": plain, "enc": enc, "encrypted": e, "opts": opts, "provider": provider} {
		for _, text := range []string{fmt.Sprintf("%v", v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v), fmt.Sprintf("%s", v)} {
			for _, leak := range []string{"hunter2-plaintext", keyV2, "3ajYiTvY", "xTFaBjM", "cQIydh2H"} {
				if strings.Contains(text, leak) {
					t.Errorf("%s prints %q: %s", name, leak, text)
				}
			}
		}
	}
	if strings.Contains(logs.String(), "hunter2-plaintext") || strings.Contains(logs.String(), keyV2) || strings.Contains(logs.String(), "3ajYiTvY") {
		t.Errorf("slog prints a secret: %s", logs.String())
	}
	if plain.Serialize() != "hunter2-plaintext" {
		t.Fatal("Serialize of a plaintext value")
	}
}
