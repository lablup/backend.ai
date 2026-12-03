package entity_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

func sample() uuid.UUID {
	return uuid.MustParse("7a3f5b1e-0c2d-4e8a-9b6f-1d2c3e4f5a6b")
}

func TestIDMethods(t *testing.T) {
	id := entity.NewID[entity.DomainKind](sample())
	if id.UUID() != sample() {
		t.Fatalf("UUID() = %v", id.UUID())
	}
	if id.Type() != "domain" {
		t.Fatalf("Type() = %q", id.Type())
	}
	if id.String() != sample().String() {
		t.Fatalf("String() = %q", id.String())
	}
	if want := (entity.RuntimeID{Type: "domain", UUID: sample()}); id.Runtime() != want {
		t.Fatalf("Runtime() = %+v", id.Runtime())
	}
	if id.IsZero() || !(entity.DomainID{}).IsZero() {
		t.Fatal("IsZero mismatch")
	}
}

// Assigning an ID of one kind to another does not compile:
//
//	var _ entity.DomainID = entity.UserID{}
//
// The two types are distinct at runtime too.
func TestKindsAreDistinctTypes(t *testing.T) {
	if reflect.TypeOf(entity.DomainID{}) == reflect.TypeOf(entity.UserID{}) {
		t.Fatal("DomainID and UserID are the same type")
	}
}

func TestParseID(t *testing.T) {
	id, err := entity.ParseID[entity.UserKind](sample().String())
	if err != nil {
		t.Fatal(err)
	}
	if id.UUID() != sample() {
		t.Fatalf("UUID() = %v", id.UUID())
	}
	if _, err := entity.ParseID[entity.UserKind]("not-a-uuid"); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestAs(t *testing.T) {
	r := entity.NewID[entity.DomainKind](sample()).Runtime()

	id, err := entity.As[entity.DomainKind](r)
	if err != nil {
		t.Fatal(err)
	}
	if id.UUID() != sample() {
		t.Fatalf("UUID() = %v", id.UUID())
	}

	_, err = entity.As[entity.UserKind](r)
	var mismatch *entity.KindMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("err = %v, want KindMismatchError", err)
	}
	if mismatch.Want != "user" || mismatch.Got != "domain" {
		t.Fatalf("mismatch = %+v", mismatch)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	type body struct {
		DomainID entity.DomainID `json:"domain_id"`
		UserID   entity.UserID   `json:"user_id"`
	}
	in := body{
		DomainID: entity.NewID[entity.DomainKind](sample()),
		UserID:   entity.NewID[entity.UserKind](uuid.MustParse("11111111-2222-4333-8444-555555555555")),
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"domain_id":"7a3f5b1e-0c2d-4e8a-9b6f-1d2c3e4f5a6b","user_id":"11111111-2222-4333-8444-555555555555"}`
	if string(raw) != want {
		t.Fatalf("json = %s", raw)
	}
	var out body
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("out = %+v", out)
	}
	if err := json.Unmarshal([]byte(`{"domain_id":"bad"}`), &out); err == nil {
		t.Fatal("expected an error for a malformed id")
	}
}

func TestTextRoundTrip(t *testing.T) {
	in := entity.NewID[entity.UserKind](sample())
	text, err := in.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	var out entity.UserID
	if err := out.UnmarshalText(text); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("out = %v", out)
	}
}

type testField struct{}

func (testField) FieldType() entity.Type { return "test_field" }

func TestFieldID(t *testing.T) {
	in := entity.NewFieldID[testField](sample())
	if in.FieldType() != "test_field" || in.UUID() != sample() {
		t.Fatalf("field id = %v", in)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out entity.FieldID[testField]
	if err := json.Unmarshal(raw, &out); err != nil || out != in {
		t.Fatalf("out = %v, err = %v", out, err)
	}
	if _, err := entity.ParseFieldID[testField]("x"); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestDomainName(t *testing.T) {
	if got := entity.DomainName("default").KeyName(); got != "domain_name" {
		t.Fatalf("KeyName() = %q", got)
	}
}

func TestScan(t *testing.T) {
	var id entity.DomainID
	if err := id.Scan(sample().String()); err != nil || id.UUID() != sample() {
		t.Fatalf("scan text: %v, %v", id, err)
	}
	raw := sample()
	var fromBytes entity.DomainID
	if err := fromBytes.Scan(raw[:]); err != nil || fromBytes != id {
		t.Fatalf("scan bytes: %v, %v", fromBytes, err)
	}
	var fid entity.FieldID[testField]
	if err := fid.Scan(sample().String()); err != nil || fid.UUID() != sample() {
		t.Fatalf("scan field id: %v, %v", fid, err)
	}
	if err := id.Scan(12); err == nil {
		t.Fatal("expected an error for an int")
	}
	if err := id.Scan("not-a-uuid"); err == nil {
		t.Fatal("expected an error for a malformed text")
	}
}

func TestScanNullIsAnError(t *testing.T) {
	var id entity.DomainID
	if err := id.Scan(nil); !errors.Is(err, entity.ErrNullID) {
		t.Fatalf("id: err = %v", err)
	}
	var fid entity.FieldID[testField]
	if err := fid.Scan(nil); !errors.Is(err, entity.ErrNullID) {
		t.Fatalf("field id: err = %v", err)
	}
}

func TestParseDomainName(t *testing.T) {
	ok := map[string]string{
		"default":        "default",
		"one character":  "a",
		"with a space":   "my domain",
		"hangul":         "도메인",
		"64 characters":  strings.Repeat("a", 64),
		"64 hangul":      strings.Repeat("가", 64),
		"symbols":        "a.b-c_d@e",
		"leading spaces": " a ",
	}
	for name, s := range ok {
		t.Run(name, func(t *testing.T) {
			got, err := entity.ParseDomainName(s)
			if err != nil || string(got) != s {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	bad := map[string]string{
		"empty":                "",
		"65 characters":        strings.Repeat("a", 65),
		"65 hangul":            strings.Repeat("가", 65),
		"NUL":                  "a\x00b",
		"invalid UTF-8":        "a\xffb",
		"64 bytes then more":   strings.Repeat("a", 63) + "가가",
		"over in characters":   strings.Repeat("가", 64) + "a",
		"only invalid UTF-8":   "\xff",
		"truncated multi byte": "\xea\xb0",
	}
	for name, s := range bad {
		t.Run(name, func(t *testing.T) {
			if got, err := entity.ParseDomainName(s); err == nil {
				t.Fatalf("accepted %q", got)
			}
		})
	}
}
