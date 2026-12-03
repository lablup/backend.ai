package main

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lablup/backend.ai/migrations"
)

func TestGoTypeOf(t *testing.T) {
	cases := map[string]string{
		"text":                     "string",
		"character varying":        "string",
		"character":                "string",
		"enum":                     "string",
		"boolean":                  "bool",
		"uuid":                     "uuid.UUID",
		"smallint":                 "int16",
		"integer":                  "int32",
		"bigint":                   "int64",
		"real":                     "float32",
		"double precision":         "float64",
		"timestamp with time zone": "time.Time",
		"timestamp":                "time.Time",
		"date":                     "time.Time",
		"bytea":                    "[]byte",
		"jsonb":                    "[]byte",
		"json":                     "[]byte",
		"numeric":                  "pgtype.Numeric",
		"interval":                 "pgtype.Interval",
		"inet":                     "netip.Addr",
		"cidr[]":                   "[]netip.Prefix",
		"character varying[]":      "[]string",
		"enum[]":                   "[]string",
		"uuid[]":                   "[]uuid.UUID",
		"integer[]":                "[]int32",
	}
	for sqlType, want := range cases {
		got, err := goTypeOf(sqlType)
		if err != nil || got.Type != want {
			t.Errorf("%s: got %q, %v, want %q", sqlType, got.Type, err, want)
		}
	}
	if _, err := goTypeOf("tsvector"); err == nil || !strings.Contains(err.Error(), "tsvector") {
		t.Errorf("an unknown type must be an error: %v", err)
	}
}

func TestParseColumnTypes(t *testing.T) {
	fsys := fstest.MapFS{"0001_a.sql": {Data: []byte(`-- +goose Up
CREATE TYPE public.kind AS ENUM (
    'a',
    'b'
);
CREATE TABLE public.items (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(64) NOT NULL,
    price numeric(10,2),
    at timestamp(6) with time zone DEFAULT now(),
    kind public.kind NOT NULL,
    kinds public.kind[],
    tags character varying[] DEFAULT '{}'::character varying[] NOT NULL,
    CONSTRAINT ck CHECK ((length(name) > 0))
);
ALTER TABLE public.items ADD COLUMN flag boolean DEFAULT false NOT NULL;
ALTER TABLE public.items ALTER COLUMN name TYPE text;
ALTER TABLE public.items ALTER COLUMN price SET DATA TYPE bigint USING price::bigint;
ALTER TABLE public.items RENAME COLUMN flag TO active;
`)}}
	got, err := parseDir(fsys)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"id": "uuid", "name": "text", "price": "bigint", "at": "timestamp with time zone",
		"kind": "enum", "kinds": "enum[]", "tags": "character varying[]", "active": "boolean",
	}
	for col, typ := range want {
		if got["items"][col] != typ {
			t.Errorf("items.%s = %q, want %q", col, got["items"][col], typ)
		}
	}
	if len(got["items"]) != len(want) {
		t.Errorf("columns = %v", got["items"])
	}

	bad := fstest.MapFS{"0001_a.sql": {Data: []byte("-- +goose Up\nCREATE TABLE public.t (id int);\nALTER TABLE public.t ALTER COLUMN nope TYPE text;\n")}}
	if _, err := parseDir(bad); err == nil {
		t.Error("ALTER COLUMN TYPE of an unknown column must be an error")
	}
}

func TestRenderColumnTypes(t *testing.T) {
	src, err := render("schema", tables{"items": {
		"id": "uuid", "name": "character varying", "at": "timestamp with time zone",
		"active": "boolean", "price": "numeric", "kind": "enum", "owner": "uuid", "doc": "jsonb", "tags": "text[]",
	}}, typedColumns{"items.owner": {Import: "example.com/entity", Type: "UserID"}, "items.kind": {Import: "example.com/entity", Type: "Kind"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Col[uuid.UUID]", `"items.id"`, "Col[string]", "Col[time.Time]", "Col[bool]", "Col[pgtype.Numeric]", "Col[[]byte]", "Col[[]string]",
		"Col[entity.UserID]", "Col[entity.Kind]", `"github.com/google/uuid"`, `"time"`, `"github.com/jackc/pgx/v5/pgtype"`,
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("output lacks %q:\n%s", want, src)
		}
	}
	if strings.Contains(string(src), "kind                Col[string]") {
		t.Errorf("an override must win over the SQL type:\n%s", src)
	}

	_, err = render("schema", tables{"items": {"doc": "tsvector"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "items.doc") || !strings.Contains(err.Error(), "tsvector") {
		t.Errorf("an unknown SQL type must fail the generation: %v", err)
	}
	// An override covers a type goTypeOf does not know.
	if _, err := render("schema", tables{"items": {"doc": "tsvector"}}, typedColumns{"items.doc": {Import: "example.com/e", Type: "Doc"}}); err != nil {
		t.Errorf("a typed column needs no known SQL type: %v", err)
	}
}

// TestGeneratedColumnsHaveNoAny fails when a column of the migrations gets Col[any]: the
// generation of the real migrations and sqlc.yaml must give every column a concrete type,
// and the committed tables.go must be that generation.
func TestGeneratedColumnsHaveNoAny(t *testing.T) {
	got, err := parseDir(migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	typed, err := readTypedColumns("../../sqlc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	src, err := render("schema", got, typed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "Col[any]") {
		t.Error("the generation has a Col[any] column")
	}
	committed, err := os.ReadFile("../../internal/store/postgres/schema/tables.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(committed), "Col[any]") {
		t.Error("schema/tables.go has a Col[any] column: run go generate ./internal/store/postgres/schema")
	}
}
