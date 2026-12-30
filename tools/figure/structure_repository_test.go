// Analyzing the whole repository with race instrumentation can pass the package time limit, and
// this package starts no goroutine; CI runs these checks in `test-db`, without -race.
//go:build !race

package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/permission"
)

// TestStructureOfTheRepository fails when a data file names a table the migrations do not
// have, or when an entity type of the code is no entity of the figures. It and its helpers
// check one output, because reading the repository takes most of the time of the package.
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
	for _, typ := range permission.DeclaredEntityTypes() {
		if !slices.Contains(names, typ) {
			t.Errorf("the entity type %s is no entity", typ)
		}
	}
	checkOperations(t, root, s)
	checkPermissions(t, s)
	checkRoles(t, root, s)
}

// checkOperations checks that each operation of the schemas is once in the output, and that the
// session template, whose operations follow the rules, has every action of its entity.
func checkOperations(t *testing.T, root string, s structure) {
	t.Helper()
	ops, err := readOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	listed := make(map[[2]string]int)
	actionsOf := make(map[string][]string)
	for _, o := range s.Operations {
		listed[[2]string{o.API, o.Name}]++
		if o.Entity == "session_template" && !slices.Contains(actionsOf[o.API], o.Action) {
			actionsOf[o.API] = append(actionsOf[o.API], o.Action)
		}
	}
	for _, u := range s.Unclassified {
		if u.Source == apiGraphQL || u.Source == apiREST {
			listed[[2]string{u.Source, u.Name}]++
		}
	}
	for _, o := range ops {
		if n := listed[[2]string{o.api, o.name}]; n != 1 {
			t.Errorf("%s %s is listed %d times", o.api, o.name, n)
		}
	}
	if len(listed) != len(ops) {
		t.Errorf("%d operations are listed, the schemas have %d", len(listed), len(ops))
	}
	for _, api := range []string{apiGraphQL, apiREST} {
		for _, a := range actions() {
			if a != actionLink && !slices.Contains(actionsOf[api], a) {
				t.Errorf("session_template has no %s in %s", a, api)
			}
		}
	}
}
