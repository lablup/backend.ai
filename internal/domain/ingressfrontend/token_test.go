package ingressfrontend_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
)

func TestTokenExpiry(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	limits := ingressfrontend.TokenLifetime{Default: ingressfrontend.DefaultTokenLifetime, Max: 365 * 24 * time.Hour}
	got, err := limits.Expiry(now, nil)
	if err != nil || !got.Equal(now.AddDate(0, 0, 90)) {
		t.Errorf("default = %v, %v", got, err)
	}
	for name, c := range map[string]struct {
		at time.Time
		ok bool
	}{
		"past":          {now.Add(-time.Second), false},
		"now":           {now, false},
		"next second":   {now.Add(time.Second), true},
		"365 days":      {now.AddDate(0, 0, 365), true},
		"over 365 days": {now.AddDate(0, 0, 365).Add(time.Microsecond), false},
	} {
		got, err := limits.Expiry(now, &c.at)
		if c.ok && (err != nil || !got.Equal(c.at)) {
			t.Errorf("%s = %v, %v", name, got, err)
		}
		if !c.ok && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestTokenExpiryWithAShortOrLongMaximum(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct{ days, withoutExpiry int }{
		"1 day":     {1, 1},
		"89 days":   {89, 89},
		"90 days":   {90, 90},
		"3650 days": {3650, 90},
	} {
		limits := ingressfrontend.TokenLifetime{Default: ingressfrontend.DefaultTokenLifetime, Max: time.Duration(c.days) * 24 * time.Hour}
		got, err := limits.Expiry(now, nil)
		if err != nil || !got.Equal(now.AddDate(0, 0, c.withoutExpiry)) {
			t.Errorf("%s without an expiry = %v, %v", name, got, err)
		}
		at := now.AddDate(0, 0, c.days)
		if got, err := limits.Expiry(now, &at); err != nil || !got.Equal(at) {
			t.Errorf("%s, the maximum = %v, %v", name, got, err)
		}
		over := at.Add(time.Second)
		if _, err := limits.Expiry(now, &over); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s, over the maximum: %v, want invalid input", name, err)
		}
	}
}

func TestTokenTextIsNotPrinted(t *testing.T) {
	t.Parallel()
	secret, err := ingressfrontend.NewTokenSecret()
	if err != nil {
		t.Fatal(err)
	}
	id := entity.NewFieldID[ingressfrontendid.AccessTokenKind](uuid.Must(uuid.NewV7()))
	token := ingressfrontend.NewToken(id, secret)
	row, part, ok := strings.Cut(string(token), ".")
	if !ok || row != id.String() || len(part) < 43 {
		t.Fatalf("token has the row id %v, a secret of %d characters", row == id.String(), len(part))
	}
	if sum := sha256.Sum256([]byte(part)); !bytes.Equal(sum[:], secret.Hash) {
		t.Error("the hash is not the SHA-256 of the secret part")
	}
	issued := ingressfrontend.IssuedToken{Token: token}
	encoded, err := json.Marshal(issued)
	if err != nil {
		t.Fatal(err)
	}
	encodedSecret, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	// The forms fmt and JSON give a byte slice.
	raw := []byte(secret.Hash)
	hashes := []string{strings.Trim(fmt.Sprintf("%d", raw), "[]"), hex.EncodeToString(raw), base64.StdEncoding.EncodeToString(raw), strings.TrimPrefix(fmt.Sprintf("%#v", raw), "[]byte")}
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("issued", "token", token, "issued", issued, "secret", secret)
	for name, out := range map[string]string{
		"format": fmt.Sprintf("%v %+v %#v %s %v %#v %x", issued, issued, issued, token, secret, secret, secret.Hash),
		"json":   string(encoded) + string(encodedSecret),
		"log":    logged.String(),
	} {
		if strings.Contains(out, part) {
			t.Errorf("%s output has the secret", name)
		}
		for _, hash := range hashes {
			if strings.Contains(out, hash) {
				t.Errorf("%s output has the hash", name)
			}
		}
	}
}
