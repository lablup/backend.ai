package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, files map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		write(t, root, name, content)
	}
	got, err := find(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

func TestRejected(t *testing.T) {
	tests := []struct {
		name string
		file string
		src  string
		want []string
	}{
		{"blank import", "b/blank.go", "package b\n\nimport _ \"embed\"\n", []string{"b/blank.go:3: blank import \"embed\""}},
		{"blank import with a comment in a main package", "c/main.go",
			"package main\n\nimport (\n\t// register the driver\n\t_ \"net/http/pprof\"\n)\n\nfunc main() {}\n",
			[]string{"c/main.go:5: blank import \"net/http/pprof\""}},
		{"blank import in a test file", "d/blank_test.go", "package d\n\nimport _ \"embed\"\n", []string{"d/blank_test.go:3: blank import \"embed\""}},
		{"func init", "e/init.go", "package e\n\nfunc init() {}\n", []string{"e/init.go:3: func init"}},
		{"package variable", "f/var.go", "package f\n\nvar limit = 3\n", []string{"f/var.go:3: package variable limit"}},
		{"package variable in a group", "f/group.go", "package f\n\nvar (\n\ta = 1\n\tb, c = 2, 3\n)\n",
			[]string{"f/group.go:4: package variable a", "f/group.go:5: package variable b, c"}},
		{"package variable in a test file", "f/var_test.go", "package f\n\nvar sample = 1\n", []string{"f/var_test.go:3: package variable sample"}},
		{"interface assertion", "g/assert.go", "package g\n\ntype I interface{}\ntype T struct{}\n\nvar _ I = (*T)(nil)\n",
			[]string{"g/assert.go:6: package variable _"}},
		{"Err variable made with something else", "h/err.go", "package h\n\nimport \"errors\"\n\nvar ErrNone = wrap(errors.New(\"x\"))\n\nfunc wrap(err error) error { return err }\n",
			[]string{"h/err.go:5: package variable ErrNone"}},
		{"non-Err variable made with errors.New", "h/other.go", "package h\n\nimport \"errors\"\n\nvar notFound = errors.New(\"x\")\n",
			[]string{"h/other.go:5: package variable notFound"}},
		{"embed outside migrations", "i/embed.go", "package i\n\nimport \"embed\"\n\n//go:embed *.sql\nvar sqlFS embed.FS\n",
			[]string{"i/embed.go:5: go:embed outside migrations", "i/embed.go:6: package variable sqlFS"}},
		{"embed in a nested directory of migrations", "migrations/sub/embed.go", "package sub\n\nimport \"embed\"\n\n//go:embed *.sql\nvar FS embed.FS\n",
			[]string{"migrations/sub/embed.go:5: go:embed outside migrations", "migrations/sub/embed.go:6: package variable FS"}},
		{"non-embed variable in migrations", "migrations/var.go", "package migrations\n\nvar limit = 3\n",
			[]string{"migrations/var.go:3: package variable limit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := run(t, map[string]string{tt.file: tt.src}); !slices.Equal(got, tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

const releaseHead = "package m\n\nimport (\n\t\"context\"\n\t\"sync\"\n)\n\ntype T struct {\n\tmu, other sync.Mutex\n\trw        sync.RWMutex\n\tc         interface{ Close() error }\n\tcancel    context.CancelFunc\n}\n\n"

func TestReleaseDefer(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"good lock", "func (t *T) f() {\n\tt.mu.Lock()\n\tdefer t.mu.Unlock()\n}\n", nil},
		{"good rlock", "func (t *T) f() {\n\tt.rw.RLock()\n\tdefer t.rw.RUnlock()\n}\n", nil},
		{"good lock in a branch", "func (t *T) f(b bool) {\n\tif b {\n\t\tt.mu.Lock()\n\t\tdefer t.mu.Unlock()\n\t}\n}\n", nil},
		{"good deferred func literal", "func (t *T) f() (err error) {\n\tdefer func() { err = t.c.Close() }()\n\treturn nil\n}\n", nil},
		{"good deferred close", "func f(c interface{ Close() error }) {\n\tdefer c.Close()\n}\n", nil},
		{"good deferred cancel", "func f(ctx context.Context) {\n\tctx, cancel := context.WithCancel(ctx)\n\tdefer cancel()\n\t_ = ctx\n}\n", nil},
		{"good returned cancel", "func f(ctx context.Context) (context.Context, context.CancelFunc) {\n\tctx, cancel := context.WithTimeout(ctx, 1)\n\treturn ctx, cancel\n}\n", nil},
		{"good cancel put in a composite literal", "func f(ctx context.Context) T {\n\t_, cancel := context.WithCancel(ctx)\n\treturn T{cancel: cancel}\n}\n", nil},
		{"good cancel stored in a field", "func (t *T) f(ctx context.Context) {\n\t_, cancel := context.WithCancel(ctx)\n\tt.cancel = cancel\n}\n", nil},
		{"good owner Close", "func (t *T) Close() error {\n\treturn t.c.Close()\n}\n", nil},
		{"good owner Stop", "func (t *T) Stop() {\n\tt.mu.Lock()\n\tdefer t.mu.Unlock()\n\t_ = t.c.Close()\n}\n", nil},
		{"good Cleanup literal", "func f(t interface{ Cleanup(func()) }, c interface{ Close() error }) {\n\tt.Cleanup(func() { _ = c.Close() })\n}\n", nil},
		{"early unlock", "func (t *T) f() {\n\tt.mu.Lock()\n\tdefer t.mu.Unlock()\n\tt.mu.Unlock()\n}\n",
			[]string{"m/m.go:18: Unlock of t.mu outside defer"}},
		{"missing defer", "func (t *T) f() {\n\tt.mu.Lock()\n\tt.mu.Unlock()\n}\n",
			[]string{"m/m.go:16: Lock of t.mu is not followed by defer Unlock", "m/m.go:17: Unlock of t.mu outside defer"}},
		{"statement between", "func (t *T) f() {\n\tt.mu.Lock()\n\t_ = t\n\tdefer t.mu.Unlock()\n}\n",
			[]string{"m/m.go:16: Lock of t.mu is not followed by defer Unlock"}},
		{"defer of another receiver", "func (t *T) f() {\n\tt.mu.Lock()\n\tdefer t.other.Unlock()\n}\n",
			[]string{"m/m.go:16: Lock of t.mu is not followed by defer Unlock"}},
		{"rlock with unlock", "func (t *T) f() {\n\tt.rw.RLock()\n\tdefer t.rw.Unlock()\n}\n",
			[]string{"m/m.go:16: RLock of t.rw is not followed by defer RUnlock"}},
		{"unlock in a closure", "func (t *T) f() {\n\tt.mu.Lock()\n\tdefer t.mu.Unlock()\n\tfunc() {\n\t\tt.mu.Unlock()\n\t}()\n}\n",
			[]string{"m/m.go:19: Unlock of t.mu outside defer"}},
		{"close outside defer", "func f(c interface{ Close() error }) {\n\t_ = c.Close()\n}\n",
			[]string{"m/m.go:16: Close of c outside defer"}},
		{"rollback outside defer", "func f(tx interface{ Rollback(context.Context) error }) {\n\t_ = tx.Rollback(context.Background())\n}\n",
			[]string{"m/m.go:16: Rollback of tx outside defer"}},
		{"release outside defer", "func f(r interface{ Release() }) {\n\tr.Release()\n}\n",
			[]string{"m/m.go:16: Release of r outside defer"}},
		{"close in a closure that is not deferred", "func f(c interface{ Close() error }) {\n\tfunc() { _ = c.Close() }()\n}\n",
			[]string{"m/m.go:16: Close of c outside defer"}},
		{"close of a field in a method other than Close", "func (t *T) f() {\n\t_ = t.c.Close()\n}\n",
			[]string{"m/m.go:16: Close of t.c outside defer"}},
		{"close of a parameter in Close", "func (t *T) Close(c interface{ Close() error }) {\n\t_ = c.Close()\n}\n",
			[]string{"m/m.go:16: Close of c outside defer"}},
		{"cancel not deferred", "func f(ctx context.Context) {\n\tctx, cancel := context.WithCancel(ctx)\n\t_ = ctx\n\tdefer cancel()\n}\n",
			[]string{"m/m.go:16: cancel function cancel is not followed by defer cancel()"}},
		{"cancel called outside defer", "func f(ctx context.Context) {\n\tctx, cancel := context.WithCancel(ctx)\n\tdefer cancel()\n\t_ = ctx\n\tcancel()\n}\n",
			[]string{"m/m.go:19: cancel function cancel called outside defer"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, map[string]string{"m/m.go": releaseHead + tt.body})
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

const goHead = "package m\n\nimport \"sync\"\n\ntype T struct{ wg sync.WaitGroup }\n\nfunc (t *T) work() {}\n\n"

func TestGoroutines(t *testing.T) {
	tests := []struct {
		name string
		file string
		body string
		want []string
	}{
		{"go outside routine", "internal/store/x/m.go", "func (t *T) f() {\n\tgo t.work()\n}\n",
			[]string{"internal/store/x/m.go:10: go statement outside internal/routine"}},
		{"WaitGroup Go outside routine", "internal/store/x/m.go", "func (t *T) f() {\n\tt.wg.Go(t.work)\n}\n",
			[]string{"internal/store/x/m.go:10: Go call outside internal/routine"}},
		{"errgroup Go outside routine", "internal/store/x/m.go", "func f(g interface{ Go(func() error) }) {\n\tg.Go(func() error { return nil })\n}\n",
			[]string{"internal/store/x/m.go:10: Go call outside internal/routine"}},
		{"errgroup TryGo outside routine", "internal/store/x/m.go", "func f(g interface{ TryGo(func() error) bool }) {\n\tg.TryGo(func() error { return nil })\n}\n",
			[]string{"internal/store/x/m.go:10: TryGo call outside internal/routine"}},
		{"go inside routine", "internal/routine/m.go", "func (t *T) f() {\n\tgo t.work()\n\tt.wg.Go(t.work)\n}\n", nil},
		{"routine Group Go with a name", "internal/manager/app/m.go", "func f(g interface{ Go(string, func(int) error) }) {\n\tg.Go(\"name\", func(int) error { return nil })\n}\n", nil},
		{"test file is not checked", "internal/store/x/m_test.go", "func (t *T) f() {\n\tgo t.work()\n\tt.wg.Go(t.work)\n}\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, map[string]string{tt.file: goHead + tt.body})
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAllowed(t *testing.T) {
	tests := []struct {
		name string
		file string
		src  string
	}{
		{"const", "a/const.go", "package a\n\nconst limit = 3\n\nconst (\n\ta = 1\n\tb = 2\n)\n"},
		{"Err sentinel by errors.New", "a/err.go", "package a\n\nimport \"errors\"\n\nvar ErrNotFound = errors.New(\"not found\")\n"},
		{"Err sentinel by fmt.Errorf", "a/errf.go", "package a\n\nimport \"fmt\"\n\nvar ErrBad = fmt.Errorf(\"bad: %d\", 1)\n"},
		{"Err sentinels in a group", "a/errs.go", "package a\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\nvar (\n\tErrA = errors.New(\"a\")\n\tErrB = fmt.Errorf(\"b\")\n)\n"},
		{"embed in migrations", "migrations/migrations.go", "package migrations\n\nimport \"embed\"\n\n//go:embed *.sql\nvar FS embed.FS\n"},
		{"embed in a group in migrations", "migrations/group.go", "package migrations\n\nimport \"embed\"\n\nvar (\n\t//go:embed *.sql\n\tFS embed.FS\n)\n"},
		{"methods and variables inside functions", "a/plain.go",
			"package a\n\ntype T struct{}\n\nfunc (T) init() {}\n\nfunc initial() { var x = 1; _ = x }\n"},
		{"a mention of go:embed in prose", "a/prose.go", "package a\n\n// Use //go:embed in migrations only.\nfunc f() {}\n"},
		{"generated file", "a/gen.go", "// Code generated by tool. DO NOT EDIT.\n\npackage a\n\nimport _ \"embed\"\n\nvar x = 1\n\nfunc init() {}\n"},
		{"testdata", "a/testdata/skipped.go", "package a\n\nimport _ \"embed\"\n\nvar x = 1\n\nfunc init() {}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := run(t, map[string]string{tt.file: tt.src}); len(got) != 0 {
				t.Fatalf("got %q, want none", got)
			}
		})
	}
}

func TestGeneratedMentionIsNotSkipped(t *testing.T) {
	got := run(t, map[string]string{
		"g/mention.go": "package g\n\nimport _ \"embed\"\n\n// Code generated by tool. DO NOT EDIT.\nfunc x() {}\n",
	})
	want := []string{"g/mention.go:3: blank import \"embed\""}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestResultCount(t *testing.T) {
	const head = "package r\n\n"
	tests := []struct {
		name string
		file string
		body string
		want []string
	}{
		{"two results", "r/r.go", "func f() (int, error) { return 0, nil }\n", nil},
		{"lookup shape", "r/r.go", "func f() (string, bool, error) { return \"\", false, nil }\n", nil},
		{"lookup shape with names", "r/r.go", "func f() (v string, ok bool, err error) { return }\n", nil},
		{"lookup shape in an interface", "r/r.go", "type I interface{ Find() ([]int, bool, error) }\n", nil},
		{"three results", "r/r.go", "func f() (int, int, error) { return 0, 0, nil }\n",
			[]string{"r/r.go:3: 3 results, want at most 2 or (T, bool, error)"}},
		{"bool first", "r/r.go", "func f() (bool, string, error) { return }\n",
			[]string{"r/r.go:3: 3 results, want at most 2 or (T, bool, error)"}},
		{"bool then not error", "r/r.go", "func f() (string, bool, int) { return }\n",
			[]string{"r/r.go:3: 3 results, want at most 2 or (T, bool, error)"}},
		{"grouped names", "r/r.go", "func f() (a, b int, err error) { return }\n",
			[]string{"r/r.go:3: 3 results, want at most 2 or (T, bool, error)"}},
		{"four results of the lookup shape", "r/r.go", "func f() (int, string, bool, error) { return }\n",
			[]string{"r/r.go:3: 4 results, want at most 2 or (T, bool, error)"}},
		{"method", "r/r.go", "type T struct{}\n\nfunc (T) f() (int, int, int) { return }\n",
			[]string{"r/r.go:5: 3 results, want at most 2 or (T, bool, error)"}},
		{"function literal", "r/r.go", "var _ = func() (int, int, int) { return }\n",
			[]string{"r/r.go:3: 3 results, want at most 2 or (T, bool, error)", "r/r.go:3: package variable _"}},
		{"interface method", "r/r.go", "type I interface{ F() (int, int, int) }\n",
			[]string{"r/r.go:3: 3 results, want at most 2 or (T, bool, error)"}},
		{"test file", "r/r_test.go", "func f() (int, int, int) { return }\n",
			[]string{"r/r_test.go:3: 3 results, want at most 2 or (T, bool, error)"}},
		{"generated file", "r/r.go", "// Code generated by tool. DO NOT EDIT.\n\npackage r\n\nfunc f() (int, int, int) { return }\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := head + tt.body
			if tt.name == "generated file" {
				src = tt.body
			}
			got := run(t, map[string]string{tt.file: src})
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestErrorInspection(t *testing.T) {
	const body = "package e\n\nimport \"errors\"\n\nfunc f(err error) bool { return errors.%s(err, nil) }\n"
	violation := func(file, fn string) []string {
		return []string{file + ":5: errors." + fn + " outside the error boundaries"}
	}
	tests := []struct {
		name string
		file string
		src  string
		want []string
	}{
		{"Is in service", "internal/service/x/x.go", fmtBody(body, "Is"), violation("internal/service/x/x.go", "Is")},
		{"As in api", "internal/api/rest/x/x.go", fmtBody(body, "As"), violation("internal/api/rest/x/x.go", "As")},
		{"subpackage of a boundary", "internal/store/postgres/graph/x.go", fmtBody(body, "Is"), violation("internal/store/postgres/graph/x.go", "Is")},
		{"aliased import", "internal/service/x/x.go", "package e\n\nimport stderrors \"errors\"\n\nfunc f(err error) bool { return stderrors.Is(err, nil) }\n",
			[]string{"internal/service/x/x.go:5: stderrors.Is outside the error boundaries"}},
		{"errcode.KindOf in service", "internal/service/x/x.go", "package e\n\nimport \"github.com/lablup/backend.ai/internal/domain/errcode\"\n\nfunc f(err error) { errcode.KindOf(err) }\n",
			[]string{"internal/service/x/x.go:5: errcode.KindOf outside the error boundaries"}},
		{"errcode.KindOf in middleware", "internal/api/middleware/x.go", "package e\n\nimport \"github.com/lablup/backend.ai/internal/domain/errcode\"\n\nfunc f(err error) { errcode.KindOf(err) }\n", nil},
		{"errcode.NewSystem is not inspection", "internal/service/x/x.go", "package e\n\nimport \"github.com/lablup/backend.ai/internal/domain/errcode\"\n\nfunc f() { errcode.NewSystem(\"a\", \"b\", \"c\") }\n", nil},
		{"store boundary", "internal/store/postgres/x.go", fmtBody(body, "Is"), nil},
		{"problem boundary", "internal/api/rest/problem/x.go", fmtBody(body, "As"), nil},
		{"resolver boundary", "internal/api/graphql/resolver/x.go", fmtBody(body, "As"), nil},
		{"routine boundary", "internal/routine/x.go", fmtBody(body, "Is"), nil},
		{"tools tree", "tools/x/y/x.go", fmtBody(body, "Is"), nil},
		{"test file", "internal/service/x/x_test.go", fmtBody(body, "Is"), nil},
		{"errors.New is not inspection", "internal/service/x/x.go", "package e\n\nimport \"errors\"\n\nvar ErrX = errors.New(\"x\")\n", nil},
		{"another package named errors", "internal/service/x/x.go", "package e\n\nfunc f(errors interface{ Is() }) { errors.Is() }\n", nil},
		{"generated file", "internal/service/x/x.go", "// Code generated by tool. DO NOT EDIT.\n\n" + fmtBody(body, "Is"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, map[string]string{tt.file: tt.src})
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func fmtBody(format, fn string) string {
	return strings.Replace(format, "%s", fn, 1)
}

func TestSiblingImports(t *testing.T) {
	imp := func(path string) string {
		return "package p\n\nimport _x \"github.com/lablup/backend.ai/" + path + "\"\n\nvar _ = _x.V\n"
	}
	const mod = "github.com/lablup/backend.ai/"
	tests := []struct {
		name string
		file string
		src  string
		want []string
	}{
		{"service store sibling", "internal/store/postgres/service/domain/d.go", imp("internal/store/postgres/service/project"),
			[]string{"internal/store/postgres/service/domain/d.go:3: import of the sibling entity package " + mod + "internal/store/postgres/service/project"}},
		{"reconcile store sibling in a test file", "internal/store/postgres/reconcile/agent/a_test.go", imp("internal/store/postgres/reconcile/kernel/sub"),
			[]string{"internal/store/postgres/reconcile/agent/a_test.go:3: import of the sibling entity package " + mod + "internal/store/postgres/reconcile/kernel/sub"}},
		{"domain sibling", "internal/domain/user/u.go", imp("internal/domain/project"),
			[]string{"internal/domain/user/u.go:3: import of the sibling entity package " + mod + "internal/domain/project"}},
		{"shared domain package", "internal/domain/user/u.go", imp("internal/domain/errcode"), nil},
		{"own subpackage", "internal/store/postgres/service/domain/d.go", imp("internal/store/postgres/service/domain/internal/x"), nil},
		{"other group", "internal/store/postgres/service/domain/d.go", imp("internal/store/postgres/reconcile/agent"), nil},
		{"outside a group", "internal/store/postgres/graph/g.go", imp("internal/store/postgres/service/domain"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var filtered []string
			for _, g := range run(t, map[string]string{tt.file: tt.src}) {
				if strings.Contains(g, "sibling") {
					filtered = append(filtered, g)
				}
			}
			if !slices.Equal(filtered, tt.want) {
				t.Fatalf("got %q, want %q", filtered, tt.want)
			}
		})
	}
}

const entitySrc = `package entity

type Type string

type DomainName string

func (DomainName) KeyName() string { return "domain_name" }

func ParseDomainName(s string) (DomainName, error) { return DomainName(s), nil }

func fromText(s string) DomainName { return DomainName(s) }

func literal() DomainName { return DomainName("default") }

func plain(s string) Type { return Type(s) }
`

const (
	entityFile = "internal/domain/entity/domain.go"
	entityHit  = entityFile + ":11: conversion to DomainName of a value that is not a constant; use ParseDomainName"
	userHead   = "package x\n\nimport entity \"github.com/lablup/backend.ai/internal/domain/entity\"\n\nconst fixed = \"root\"\n\n"
)

// The entity package of every case is entitySrc, which converts a string once, in fromText.
func TestNameConversions(t *testing.T) {
	hit := func(file string, line int) string {
		return fmt.Sprintf("%s:%d: conversion to DomainName of a value that is not a constant; use ParseDomainName", file, line)
	}
	tests := []struct {
		name string
		file string
		src  string
		want []string
	}{
		{"variable", "x/a.go", userHead + "func f(s string) entity.DomainName { return entity.DomainName(s) }\n",
			[]string{entityHit, hit("x/a.go", 7)}},
		{"result of a call", "x/a.go", userHead + "func f(s string) entity.DomainName { return entity.DomainName(trim(s)) }\n\nfunc trim(s string) string { return s }\n",
			[]string{entityHit, hit("x/a.go", 7)}},
		{"in a test file", "x/a_test.go", userHead + "func f(s string) entity.DomainName { return entity.DomainName(s) }\n",
			[]string{entityHit, hit("x/a_test.go", 7)}},
		{"under another import name", "x/a.go", "package x\n\nimport ent \"github.com/lablup/backend.ai/internal/domain/entity\"\n\nfunc f(s string) ent.DomainName { return ent.DomainName(s) }\n",
			[]string{entityHit, hit("x/a.go", 5)}},
		{"in a closure", "x/a.go", userHead + "func f(s string) func() entity.DomainName {\n\treturn func() entity.DomainName { return entity.DomainName(s) }\n}\n",
			[]string{entityHit, hit("x/a.go", 8)}},
		{"string literal", "x/a.go", userHead + "func f() entity.DomainName { return entity.DomainName(\"default\") }\n", []string{entityHit}},
		{"constant", "x/a.go", userHead + "func f() entity.DomainName { return entity.DomainName(fixed) }\n", []string{entityHit}},
		{"constant in a function", "x/a.go", userHead + "func f() entity.DomainName {\n\tconst local = \"a\"\n\treturn entity.DomainName(local + fixed + \"b\")\n}\n", []string{entityHit}},
		{"type without KeyName", "x/a.go", userHead + "func f(s string) entity.Type { return entity.Type(s) }\n", []string{entityHit}},
		{"call of ParseDomainName", "x/a.go", userHead + "func f(s string) (entity.DomainName, error) { return entity.ParseDomainName(s) }\n", []string{entityHit}},
		{"same name outside the entity package", "x/a.go", "package x\n\ntype DomainName string\n\nfunc f(s string) DomainName { return DomainName(s) }\n", []string{entityHit}},
		{"generated file", "x/gen.go", "// Code generated by tool. DO NOT EDIT.\n\n" + userHead + "func f(s string) entity.DomainName { return entity.DomainName(s) }\n", []string{entityHit}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, g := range run(t, map[string]string{tt.file: tt.src, entityFile: entitySrc}) {
				if strings.Contains(g, "conversion to") {
					got = append(got, g)
				}
			}
			want := slices.Clone(tt.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
