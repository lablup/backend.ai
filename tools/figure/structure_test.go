package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/tools/internal/migration"
)

func structureFiles() []dataFile {
	name := text{EN: "a", KO: "가"}
	detail := &figure{Panels: []panel{{ID: "work", Group: groupWork, Boxes: []box{
		{ID: "session", Type: "Session", Label: name, State: stateExists},
		{ID: "kernel", Type: "Kernel", Kind: kindField, Owner: "session", Label: name, State: stateExists},
		{ID: "vfolder", Type: "VFolder", With: []string{"VFolderPolicy"}, Label: name, State: stateExists},
		{ID: "key", Type: "SSHKey", Kind: kindField, Label: name, State: stateExists, Tables: []string{"keys"}},
		{ID: "metric", Type: "Metric", Label: name, State: stateExists, Tables: []string{}},
		{ID: "egress", Label: name, State: statePlanned},
	}}}}
	summary := &figure{Panels: []panel{{ID: "all", Group: groupWork, Boxes: []box{
		{ID: "both", Type: "Session", With: []string{"Kernel"}, Label: name, State: stateExists},
		{ID: "session", Type: "Session", Label: name, State: stateExists},
	}}}}
	return []dataFile{{name: summaryFile, figure: summary}, {name: "work.yaml", figure: detail}}
}

func structureTables() migration.Tables {
	out := migration.Tables{}
	for _, t := range []string{"sessions", "kernels", "vfolders", "vfolder_policies", "keys", "leases"} {
		out[t] = map[string]string{}
	}
	return out
}

func structureConstraints() *migration.Constraints {
	return &migration.Constraints{
		ForeignKeys: []migration.ForeignKey{
			{Table: "kernels", Column: "session_id", RefTable: "sessions"},
			{Table: "sessions", Column: "parent_id", RefTable: "sessions"},
			{Table: "vfolder_policies", Column: "vfolder_id", RefTable: "vfolders"},
			{Table: "leases", Column: "session_id", RefTable: "sessions"},
		},
		NotNull: map[string]map[string]bool{"kernels": {"session_id": true}},
	}
}

func TestBuildStructure(t *testing.T) {
	got, err := buildStructure(structureFiles(), structureTables(), structureConstraints())
	if err != nil {
		t.Fatal(err)
	}
	entry := func(name, kind string, tables ...string) entityEntry {
		return entityEntry{Name: name, Group: groupWork, Kind: kind, NameKO: "가", NameEN: "a", Tables: append([]string{}, tables...)}
	}
	want := structure{
		FormatVersion: 1,
		Groups:        []string{groupWork},
		Entities: []entityEntry{
			entry("egress", kindEntity),
			entry("kernel", kindField, "kernels"),
			entry("key", kindField, "keys"),
			entry("metric", kindEntity),
			entry("session", kindEntity, "sessions"),
			entry("vfolder", kindEntity, "vfolder_policies", "vfolders"),
		},
		Relations: []relation{
			{From: "kernel", To: "session", Column: "session_id", Required: true},
			{From: "session", To: "session", Column: "parent_id"},
		},
		Operations:   []operation{},
		Roles:        []role{},
		Unclassified: []unclassified{{Source: "table", Name: "leases", Reason: "no box of the data files has the table"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildStructure() = %+v, want %+v", got, want)
	}
}

func TestBuildStructureFailsOnATableThatIsNotThere(t *testing.T) {
	for dropped, want := range map[string]string{
		"keys":             "key: the migrations have no table keys",
		"vfolder_policies": "vfolder: no table vfolder_policies for the type VFolderPolicy",
	} {
		tables := structureTables()
		delete(tables, dropped)
		_, err := buildStructure(structureFiles(), tables, structureConstraints())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("without %s: %v, want %q", dropped, err, want)
		}
	}
}

// TestStructureOfTheRepository fails when a data file names a table the migrations do not
// have, or when an entity type of a permission is no entity of the figures.
func TestStructureOfTheRepository(t *testing.T) {
	var first, second bytes.Buffer
	root := filepath.Join("..", "..")
	if err := runStructure([]string{"--root", root}, &first); err != nil {
		t.Fatal(err)
	}
	if err := runStructure([]string{"--root", root}, &second); err != nil {
		t.Fatal(err)
	}
	if first.String() != second.String() {
		t.Error("two runs on one commit differ")
	}
	if strings.Contains(first.String(), "null") {
		t.Error("the output has a null")
	}
	var s structure
	if err := json.Unmarshal(first.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range s.Entities {
		names = append(names, e.Name)
	}
	for _, typ := range permission.EntityTypes() {
		if !slices.Contains(names, typ) {
			t.Errorf("the permission type %s is no entity", typ)
		}
	}
}
