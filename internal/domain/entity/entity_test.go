package entity_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

var sample = uuid.MustParse("7a3f5b1e-0c2d-4e8a-9b6f-1d2c3e4f5a6b")

func TestIDMethods(t *testing.T) {
	id := entity.NewID[entity.DomainKind](sample)
	if id.UUID() != sample {
		t.Fatalf("UUID() = %v", id.UUID())
	}
	if id.Type() != "domain" {
		t.Fatalf("Type() = %q", id.Type())
	}
	if id.String() != sample.String() {
		t.Fatalf("String() = %q", id.String())
	}
	if want := (entity.RuntimeID{Type: "domain", UUID: sample}); id.Runtime() != want {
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
	id, err := entity.ParseID[entity.UserKind](sample.String())
	if err != nil {
		t.Fatal(err)
	}
	if id.UUID() != sample {
		t.Fatalf("UUID() = %v", id.UUID())
	}
	if _, err := entity.ParseID[entity.UserKind]("not-a-uuid"); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestAs(t *testing.T) {
	r := entity.NewID[entity.DomainKind](sample).Runtime()

	id, err := entity.As[entity.DomainKind](r)
	if err != nil {
		t.Fatal(err)
	}
	if id.UUID() != sample {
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
		DomainID: entity.NewID[entity.DomainKind](sample),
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
	in := entity.NewID[entity.UserKind](sample)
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

func TestScanValueRoundTrip(t *testing.T) {
	in := entity.NewID[entity.DomainKind](sample)
	v, err := in.Value()
	if err != nil {
		t.Fatal(err)
	}
	var out entity.DomainID
	if err := out.Scan(v); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("out = %v", out)
	}
	if err := out.Scan(sample[:]); err != nil || out.UUID() != sample {
		t.Fatalf("scan of 16 bytes: %v %v", out, err)
	}
	if err := out.Scan(nil); err != nil && out.UUID() != uuid.Nil {
		t.Fatalf("scan of nil kept a value: %v", out)
	}
	if err := out.Scan(42); err == nil {
		t.Fatal("expected an error for an int source")
	}
}

// The pgx type map encodes and decodes the ID through the database/sql interfaces.
func TestPgxRoundTrip(t *testing.T) {
	m := pgtype.NewMap()
	in := entity.NewID[entity.DomainKind](sample)
	for _, format := range []int16{pgtype.TextFormatCode, pgtype.BinaryFormatCode} {
		buf, err := m.Encode(pgtype.UUIDOID, format, in, nil)
		if err != nil {
			t.Fatalf("format %d encode: %v", format, err)
		}
		var out entity.DomainID
		if err := m.Scan(pgtype.UUIDOID, format, buf, &out); err != nil {
			t.Fatalf("format %d scan: %v", format, err)
		}
		if out != in {
			t.Fatalf("format %d: out = %v", format, out)
		}
	}
}

type testField struct{}

func (testField) FieldType() entity.Type { return "test_field" }

func TestFieldID(t *testing.T) {
	in := entity.NewFieldID[testField](sample)
	if in.FieldType() != "test_field" || in.UUID() != sample {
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
	v, _ := in.Value()
	var scanned entity.FieldID[testField]
	if err := scanned.Scan(v); err != nil || scanned != in {
		t.Fatalf("scanned = %v, err = %v", scanned, err)
	}
}

func TestDomainName(t *testing.T) {
	if got := entity.DomainName("default").KeyName(); got != "domain_name" {
		t.Fatalf("KeyName() = %q", got)
	}
}
