package secretreencryptstore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
	secretreencryptstore "github.com/lablup/backend.ai/internal/store/api/secretreencrypt"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name     string
		stored   string
		provider string
		keyID    string
	}{
		{"plaintext", "legacy", secretreencrypt.ProviderPlain, ""},
		{"empty", "", secretreencrypt.ProviderPlain, ""},
		{"encrypted", "bai-enc:1:config:v1:AAAA:BBBB:CCCC", "config", "v1"},
		{"key id with the delimiter", "bai-enc:1:config:kms:prod:v1:AAAA:BBBB:CCCC", "config", "kms:prod:v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := secretreencryptstore.Classify(tt.stored)
			if err != nil || got != [2]string{tt.provider, tt.keyID} {
				t.Fatalf("Classify = %q, %v, want %q, %q", got, err, tt.provider, tt.keyID)
			}
		})
	}
}

func TestClassifyRejectsAValueThatDoesNotParseWithoutShowingIt(t *testing.T) {
	_, err := secretreencryptstore.Classify("bai-enc:9:secret-looking-text")
	if !errors.Is(err, secret.ErrUnsupportedVersion) {
		t.Fatalf("Classify error = %v, want an unsupported version", err)
	}
	if strings.Contains(err.Error(), "secret-looking-text") {
		t.Fatalf("the error shows the value: %v", err)
	}
}
