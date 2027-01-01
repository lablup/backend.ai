package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	module        = "github.com/lablup/backend.ai/"
	migrationsDir = "migrations"
	listFile      = "tools/migrationdeps/allowed.go"
)

// graph maps a package of `go list -test` to its imports. A package recompiled for a test is a
// separate key, `<path> [<path>.test]`.
type graph map[string][]string

// entry allows one package of the module to depend on the migrations.
type entry struct {
	// pkg is the directory of the package in the module.
	pkg    string
	reason string
	// direct is true when the package imports the migrations itself. `.golangci.yml` excludes
	// these packages, and no others, from the depguard rule `migrations`.
	direct bool
	// through makes the entry also allow every package that depends on the migrations only
	// through pkg.
	through bool
}

// importPath is a path of the graph without the test binary it was recompiled for.
func importPath(key string) string {
	path, _, _ := strings.Cut(key, " ")
	return path
}

// owner is the directory of the package a key of the graph belongs to: a test package
// (`_test`) and a test binary (`.test`) belong to the package they test. ok is false for a
// package of another module.
func owner(key string) (string, bool) {
	dir, ok := strings.CutPrefix(importPath(key), module)
	dir = strings.TrimSuffix(strings.TrimSuffix(dir, ".test"), "_test")
	return dir, ok
}

// borrowed reports whether key is a package recompiled for the test of another one, `z
// [y.test]`: it is a part of the dependencies of y, not of z.
func borrowed(key string) bool {
	path, variant, ok := strings.Cut(key, " ")
	if !ok {
		return false
	}
	return strings.TrimSuffix(path, "_test") != strings.TrimSuffix(strings.Trim(variant, "[]"), ".test")
}

// path is the shortest import path from key to the migrations that enters no package of
// blocked, or nil.
func (g graph) path(key string, blocked map[string]bool) []string {
	queue := []string{key}
	from := map[string]string{key: ""}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if importPath(cur) == module+migrationsDir {
			var path []string
			for ; cur != ""; cur = from[cur] {
				path = append(path, strings.TrimPrefix(importPath(cur), module))
			}
			slices.Reverse(path)
			return path
		}
		for _, next := range g[cur] {
			if _, seen := from[next]; seen || blocked[importPath(next)] {
				continue
			}
			from[next] = cur
			queue = append(queue, next)
		}
	}
	return nil
}

// dependency is how the package of a directory, its tests included, depends on the migrations.
type dependency struct {
	// direct is true when a file of the package imports them.
	direct bool
	// path is the shortest import path that passes no `through` entry, or nil.
	path []string
}

// dependencies returns the packages of the module that depend on the migrations.
func dependencies(g graph, blocked map[string]bool) map[string]dependency {
	found := map[string]dependency{}
	for _, key := range slices.Sorted(maps.Keys(g)) {
		dir, ok := owner(key)
		if !ok || dir == migrationsDir || borrowed(key) || g.path(key, nil) == nil {
			continue
		}
		d := found[dir]
		d.direct = d.direct || slices.ContainsFunc(g[key], func(p string) bool {
			return importPath(p) == module+migrationsDir
		})
		if path := g.path(key, blocked); path != nil && (d.path == nil || len(path) < len(d.path)) {
			d.path = path
		}
		found[dir] = d
	}
	return found
}

// index returns the entries by package, and the packages of the `through` entries.
func index(entries []entry) (listed map[string]entry, blocked map[string]bool) {
	listed, blocked = map[string]entry{}, map[string]bool{}
	for _, e := range entries {
		listed[e.pkg] = e
		if e.through {
			blocked[module+e.pkg] = true
		}
	}
	return listed, blocked
}

// unlisted returns the packages that depend on the migrations and that no entry allows.
func unlisted(g graph, entries []entry) []string {
	listed, blocked := index(entries)
	var dirs []string
	for dir, d := range dependencies(g, blocked) {
		if _, ok := listed[dir]; !ok && d.path != nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// allows reports whether a package would have no entry without target.
func allows(g graph, entries []entry, target entry) bool {
	before := unlisted(g, entries)
	without := slices.DeleteFunc(slices.Clone(entries), func(e entry) bool { return e.pkg == target.pkg })
	return slices.ContainsFunc(unlisted(g, without), func(dir string) bool {
		return !slices.Contains(before, dir)
	})
}

// check returns one line per difference between the dependencies of g and the entries.
func check(g graph, entries []entry) []string {
	listed, blocked := index(entries)
	found := dependencies(g, blocked)

	var problems []string
	for _, dir := range slices.Sorted(maps.Keys(found)) {
		d := found[dir]
		e, ok := listed[dir]
		switch {
		case !ok && d.path != nil:
			problems = append(problems, fmt.Sprintf(
				"%s depends on the migrations: %s. Remove the dependency, or add an entry with the reason to %s",
				dir, strings.Join(d.path, " -> "), listFile))
		case ok && d.direct != e.direct:
			problems = append(problems, fmt.Sprintf(
				"%s imports the migrations: %t. Set `direct` of its entry in %s and the exclusions of the depguard rule `migrations` in .golangci.yml to match",
				dir, d.direct, listFile))
		}
	}
	for _, e := range entries {
		d, ok := found[e.pkg]
		switch {
		case e.through && !allows(g, entries, e):
			problems = append(problems, fmt.Sprintf(
				"delete the entry of %s from %s: no package needs it", e.pkg, listFile))
		case !e.through && !ok:
			problems = append(problems, fmt.Sprintf(
				"delete the entry of %s from %s: it does not depend on the migrations", e.pkg, listFile))
		case !e.through && d.path == nil:
			problems = append(problems, fmt.Sprintf(
				"delete the entry of %s from %s: it depends on the migrations only through an entry that already allows it", e.pkg, listFile))
		}
	}
	return problems
}
