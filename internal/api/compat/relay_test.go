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
	got, err := compat.DecodeRelayID(s)
	if err != nil || got.TypeName != "Domain" || got.ID != id {
		t.Fatalf("DecodeRelayID = %v, %v", got, err)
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
			if _, err := compat.DecodeRelayID(in); !errors.Is(err, compat.ErrRelayID) {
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

func TestDecodeNode(t *testing.T) {
	one, two := uuid.MustParse("0192a1b2-0000-7000-8000-000000000001"), uuid.MustParse("0192a1b2-0000-7000-8000-000000000002")
	got, err := compat.DecodeNode(compat.EncodeRelayID("Domain", one))
	if err != nil || got.TypeName != "Domain" || len(got.UUIDs) != 1 || got.UUIDs[0] != one {
		t.Fatalf("a row id = %+v, %v", got, err)
	}
	pair := compat.EncodePairID("DomainContainerRegistry", one, two)
	got, err = compat.DecodeNode(pair)
	if err != nil || got.TypeName != "DomainContainerRegistry" || len(got.UUIDs) != 2 || got.UUIDs[0] != one || got.UUIDs[1] != two {
		t.Fatalf("a pair id = %+v, %v", got, err)
	}
	ends, err := compat.DecodePairID("DomainContainerRegistry", pair)
	if err != nil || ends != [2]uuid.UUID{one, two} {
		t.Fatalf("DecodePairID = %v, %v", ends, err)
	}

	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	bad := map[string]string{
		"not base64":      "!",
		"no colon":        encode("Domain"),
		"empty type":      encode(":" + one.String()),
		"not a uuid":      encode("Domain:x"),
		"three uuids":     encode("Domain:" + one.String() + ":" + two.String() + ":" + one.String()),
		"second not uuid": encode("Domain:" + one.String() + ":x"),
	}
	for name, s := range bad {
		if _, err := compat.DecodeNode(s); !errors.Is(err, compat.ErrRelayID) {
			t.Errorf("%s: err = %v, want ErrRelayID", name, err)
		}
	}
	if _, err := compat.DecodePairID("DomainContainerRegistry", compat.EncodeRelayID("DomainContainerRegistry", one)); !errors.Is(err, compat.ErrRelayID) {
		t.Errorf("a row id as a pair: err = %v", err)
	}
	if _, err := compat.DecodePairID("Other", pair); !errors.Is(err, compat.ErrRelayID) {
		t.Errorf("another type: err = %v", err)
	}
}
