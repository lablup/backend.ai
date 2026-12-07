package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lablup/backend.ai/migrations"
)

const entityImport = "github.com/lablup/backend.ai/internal/domain/entity"

// typedRoots are the columns that hold the id or the name of an entity that has a type in
// internal/domain/entity, with that type. Add the entity here when its type is added.
func typedRoots() typedColumns {
	return typedColumns{
		"container_registries.id": {Import: entityImport, Type: "ContainerRegistryID"},
		"domains.id":              {Import: entityImport, Type: "DomainID"},
		"domains.name":            {Import: entityImport, Type: "DomainName"},
		"users.uuid":              {Import: entityImport, Type: "UserID"},
	}
}

// missingTypes returns what sqlc.yaml lacks: a root column, a column that refers to a root
// column by a foreign key without the type of the root, and a type that is a pointer
// exactly when the column is nullable.
func missingTypes(c *constraints, typed typedColumns) []string {
	var out []string
	roots := typedRoots()
	for _, key := range slices.Sorted(maps.Keys(roots)) {
		if got, ok := typed[key]; !ok || got != roots[key] {
			out = append(out, fmt.Sprintf("%s is not typed %s", key, roots[key].Type))
		}
	}
	for _, fk := range c.foreignKeys {
		want, isRoot := roots[fk.RefTable+"."+fk.RefColumn]
		if !isRoot {
			continue
		}
		key := fk.Table + "." + fk.Column
		want.Pointer = !c.notNull[fk.Table][fk.Column]
		if got, ok := typed[key]; !ok || got != want {
			out = append(out, fmt.Sprintf("%s refers to %s.%s and must be typed %s (pointer %v)", key, fk.RefTable, fk.RefColumn, want.Type, want.Pointer))
		}
	}
	return out
}

func TestParseConstraints(t *testing.T) {
	fsys := fstest.MapFS{"0001_a.sql": {Data: []byte(`-- +goose Up
CREATE TABLE public.parents (
    id uuid NOT NULL,
    name character varying(64) NOT NULL,
    PRIMARY KEY (id)
);
CREATE TABLE public.kids (
    id uuid,
    parent_id uuid REFERENCES public.parents(id),
    parent_name character varying(64) NOT NULL,
    "owner" uuid,
    CONSTRAINT fk_name FOREIGN KEY (parent_name) REFERENCES public.parents(name),
    PRIMARY KEY (id)
);
ALTER TABLE ONLY public.kids
    ADD CONSTRAINT fk_owner FOREIGN KEY ("owner") REFERENCES public.parents(id) ON DELETE SET NULL,
    ADD COLUMN extra uuid NOT NULL;
ALTER TABLE public.kids ALTER COLUMN parent_id SET NOT NULL;
ALTER TABLE public.kids ALTER COLUMN parent_name DROP NOT NULL;
`)}}
	c, err := parseConstraints(fsys)
	if err != nil {
		t.Fatal(err)
	}
	want := []foreignKey{
		{"kids", "parent_id", "parents", "id"},
		{"kids", "parent_name", "parents", "name"},
		{"kids", "owner", "parents", "id"},
	}
	if !slices.Equal(c.foreignKeys, want) {
		t.Errorf("foreign keys = %v, want %v", c.foreignKeys, want)
	}
	wantNotNull := map[string]bool{"id": true, "parent_id": true, "parent_name": false, "owner": false, "extra": true}
	if !maps.Equal(c.notNull["kids"], wantNotNull) {
		t.Errorf("kids not null = %v, want %v", c.notNull["kids"], wantNotNull)
	}
	if !c.notNull["parents"]["id"] || !c.notNull["parents"]["name"] {
		t.Errorf("parents not null = %v", c.notNull["parents"])
	}
}

func TestParseTypedColumns(t *testing.T) {
	src := `
sql:
  - gen:
      go:
        overrides:
          - db_type: uuid
            go_type: github.com/google/uuid.UUID
          - {column: a.id, go_type: &id {import: example.com/e, type: AID}}
          - {column: b.a_id, go_type: *id}
          - {column: b.parent, go_type: {import: example.com/e, type: AID, pointer: true}}
`
	got, err := parseTypedColumns([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := typedColumns{
		"a.id":     {Import: "example.com/e", Type: "AID"},
		"b.a_id":   {Import: "example.com/e", Type: "AID"},
		"b.parent": {Import: "example.com/e", Type: "AID", Pointer: true},
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	conflict := src + "          - {column: a.id, go_type: {import: example.com/e, type: Other}}\n"
	if _, err := parseTypedColumns([]byte(conflict)); err == nil {
		t.Error("two types for one column: want an error")
	}
	if _, err := parseTypedColumns([]byte("sql:\n  - gen:\n      go:\n        overrides:\n          - {column: noTable, go_type: {import: x, type: Y}}\n")); err == nil {
		t.Error("column without a table: want an error")
	}
}

func TestRenderRejectsAnUnknownTypedColumn(t *testing.T) {
	_, err := render("schema", tables{"a": {"id": "uuid"}}, typedColumns{"a.nope": {Import: "example.com/e", Type: "T"}})
	if err == nil || !strings.Contains(err.Error(), "a.nope") {
		t.Fatalf("err = %v", err)
	}
}

// TestSqlcTypesTheColumnsOfTypedEntities fails when sqlc.yaml lacks the type of a column that
// refers to the id or the name of an entity that has one, or of that id and name themselves.
func TestSqlcTypesTheColumnsOfTypedEntities(t *testing.T) {
	c, err := parseConstraints(migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	typed, err := readTypedColumns("../../sqlc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range missingTypes(c, typed) {
		t.Error(msg)
	}

	// The check finds the columns of the migrations: take one foreign key out of the list.
	const dropped = "sessions.domain_id"
	if _, ok := typed[dropped]; !ok {
		t.Fatalf("%s is not typed", dropped)
	}
	without := maps.Clone(typed)
	delete(without, dropped)
	got := missingTypes(c, without)
	if len(got) != 1 || !strings.HasPrefix(got[0], dropped+" refers to domains.id") {
		t.Errorf("without %s: %v", dropped, got)
	}

	// A nullable column typed without the pointer fails too.
	wrong := maps.Clone(typed)
	wrong["sessions.user_uuid"] = typedRoots()["users.uuid"]
	if got := missingTypes(c, wrong); len(got) != 1 || !strings.HasPrefix(got[0], "sessions.user_uuid refers to users.uuid") {
		t.Errorf("a nullable column without the pointer: %v", got)
	}
}
