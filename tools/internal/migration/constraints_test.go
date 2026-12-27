package migration

import (
	"maps"
	"slices"
	"testing"
	"testing/fstest"
)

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
	c, err := ParseConstraints(fsys)
	if err != nil {
		t.Fatal(err)
	}
	want := []ForeignKey{
		{"kids", "parent_id", "parents", "id", ""},
		{"kids", "parent_name", "parents", "name", "fk_name"},
		{"kids", "owner", "parents", "id", "fk_owner"},
	}
	if !slices.Equal(c.ForeignKeys, want) {
		t.Errorf("foreign keys = %v, want %v", c.ForeignKeys, want)
	}
	wantNotNull := map[string]bool{"id": true, "parent_id": true, "parent_name": false, "owner": false, "extra": true}
	if !maps.Equal(c.NotNull["kids"], wantNotNull) {
		t.Errorf("kids not null = %v, want %v", c.NotNull["kids"], wantNotNull)
	}
	if !c.NotNull["parents"]["id"] || !c.NotNull["parents"]["name"] {
		t.Errorf("parents not null = %v", c.NotNull["parents"])
	}
}

func TestParseConstraintsFollowsRenamesAndDrops(t *testing.T) {
	fsys := fstest.MapFS{"0001_a.sql": {Data: []byte(`-- +goose Up
CREATE TABLE public.parents (id uuid PRIMARY KEY, name text NOT NULL UNIQUE, old_id uuid);
CREATE TABLE public.kids (
    id uuid PRIMARY KEY,
    parent_id uuid,
    parent_name text,
    gone text,
    CONSTRAINT fk_by_id FOREIGN KEY (parent_id) REFERENCES public.parents(id),
    CONSTRAINT fk_by_name FOREIGN KEY (parent_name) REFERENCES public.parents(name),
    CONSTRAINT fk_gone FOREIGN KEY (gone) REFERENCES public.parents(name)
);
`)}, "0002_b.sql": {Data: []byte(`-- +goose Up
ALTER TABLE public.kids DROP CONSTRAINT fk_gone;
ALTER TABLE public.parents RENAME COLUMN name TO label;
ALTER TABLE public.parents RENAME TO adults;
ALTER TABLE public.kids RENAME CONSTRAINT fk_by_id TO fk_adult_id;
ALTER TABLE public.kids RENAME COLUMN parent_id TO adult_id;
ALTER TABLE public.kids DROP CONSTRAINT fk_by_name;
ALTER TABLE public.kids ADD CONSTRAINT fk_by_label FOREIGN KEY (parent_name) REFERENCES public.adults(label) ON DELETE CASCADE;
ALTER TABLE public.kids DROP COLUMN gone;
`)}}
	c, err := ParseConstraints(fsys)
	if err != nil {
		t.Fatal(err)
	}
	want := []ForeignKey{
		{"kids", "adult_id", "adults", "id", "fk_adult_id"},
		{"kids", "parent_name", "adults", "label", "fk_by_label"},
	}
	if !slices.Equal(c.ForeignKeys, want) {
		t.Errorf("foreign keys = %v, want %v", c.ForeignKeys, want)
	}
	if _, ok := c.NotNull["parents"]; ok || !c.NotNull["adults"]["label"] || !c.NotNull["kids"]["id"] {
		t.Errorf("not null = %v", c.NotNull)
	}
	if _, ok := c.NotNull["kids"]["gone"]; ok {
		t.Errorf("a dropped column is still listed: %v", c.NotNull["kids"])
	}
}
