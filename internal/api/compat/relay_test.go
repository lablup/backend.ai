package compat_test

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

func TestRelayIDRoundTrip(t *testing.T) {
	id := uuid.MustParse("0192a1b2-0000-7000-8000-000000000001")
	s := compat.EncodeRelayID("Domain", id)
	if want := base64.StdEncoding.EncodeToString([]byte("Domain:" + id.String())); s != want {
		t.Fatalf("EncodeRelayID = %q, want %q", s, want)
	}
	typeName, got, err := compat.DecodeRelayID(s)
	if err != nil || typeName != "Domain" || got != id {
		t.Fatalf("DecodeRelayID = %q, %v, %v", typeName, got, err)
	}
}

func TestDecodeRelayIDErrors(t *testing.T) {
	cases := map[string]string{
		"not base64":  "!!!",
		"no colon":    base64.StdEncoding.EncodeToString([]byte("Domain")),
		"empty type":  base64.StdEncoding.EncodeToString([]byte(":0192a1b2-0000-7000-8000-000000000001")),
		"bad uuid":    base64.StdEncoding.EncodeToString([]byte("Domain:nope")),
		"empty input": "",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := compat.DecodeRelayID(in); !errors.Is(err, compat.ErrRelayID) {
				t.Fatalf("err = %v, want ErrRelayID", err)
			}
		})
	}
}

func TestTypedRelayID(t *testing.T) {
	id := entity.NewID[entity.DomainKind](uuid.MustParse("0192a1b2-0000-7000-8000-000000000002"))
	s := compat.EncodeID("Domain", id)
	got, err := compat.DecodeID[entity.DomainKind]("Domain", s)
	if err != nil || got != id {
		t.Fatalf("DecodeID = %v, %v", got, err)
	}
	if _, err := compat.DecodeID[entity.DomainKind]("User", s); !errors.Is(err, compat.ErrRelayID) {
		t.Fatalf("a wrong type name: err = %v, want ErrRelayID", err)
	}
}
