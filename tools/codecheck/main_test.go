package main

import (
	"os"
	"path/filepath"
	"slices"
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

const goHead = "package m\n\nimport (\n\t\"context\"\n\t\"sync\"\n)\n\ntype T struct{ wg sync.WaitGroup }\n\nfunc (t *T) run(ctx context.Context, n int) {}\n\nfunc (t *T) plain() {}\n\n"

func TestGoroutines(t *testing.T) {
	const allowedDir, otherDir = "internal/manager/app", "internal/store/x"
	tests := []struct {
		name string
		dir  string
		file string
		body string
		want []string
	}{
		{"go outside the base packages", otherDir, "m.go", "func (t *T) f(ctx context.Context) {\n\tgo t.run(ctx, 1)\n}\n",
			[]string{otherDir + "/m.go:15: go statement outside the base packages internal/manager/app, internal/worker/app"}},
		{"Go outside the base packages", otherDir, "m.go", "func (t *T) f(ctx context.Context) {\n\tt.wg.Go(func() { t.run(ctx, 1) })\n}\n",
			[]string{otherDir + "/m.go:15: Go call outside the base packages internal/manager/app, internal/worker/app"}},
		{"TryGo outside the base packages", otherDir, "m.go", "func f(g interface{ TryGo(func() error) bool }) {\n\tg.TryGo(func() error { return nil })\n}\n",
			[]string{otherDir + "/m.go:15: TryGo call outside the base packages internal/manager/app, internal/worker/app"}},
		{"go with a context call in a base package", allowedDir, "m.go", "func (t *T) f(ctx context.Context) {\n\tgo t.run(ctx, 1)\n}\n", nil},
		{"go with a literal of one context call", allowedDir, "m.go", "func (t *T) f(ctx context.Context) {\n\tgo func() { t.run(ctx, 1) }()\n}\n", nil},
		{"Go with a literal returning a context call", allowedDir, "m.go",
			"func f(g interface{ Go(func() error) }, ctx context.Context) {\n\tg.Go(func() error { return context.Cause(ctx) })\n}\n", nil},
		{"go with a derived context", allowedDir, "m.go", "func (t *T) f(ctx context.Context) {\n\tgo t.run(context.WithoutCancel(ctx), 1)\n}\n", nil},
		{"literal with extra statements", allowedDir, "m.go", "func (t *T) f(ctx context.Context) {\n\tgo func() {\n\t\tdefer t.wg.Done()\n\t\tt.run(ctx, 1)\n\t}()\n}\n",
			[]string{allowedDir + "/m.go:15: go statement does not start a call with a context first argument"}},
		{"call without a context", allowedDir, "m.go", "func (t *T) f() {\n\tgo t.plain()\n}\n",
			[]string{allowedDir + "/m.go:15: go statement does not start a call with a context first argument"}},
		{"Go with a method value", allowedDir, "m.go", "func (t *T) f() {\n\tt.wg.Go(t.plain)\n}\n",
			[]string{allowedDir + "/m.go:15: Go call does not start a call with a context first argument"}},
		{"Go with a literal calling without a context", allowedDir, "m.go", "func (t *T) f() {\n\tt.wg.Go(func() { t.plain() })\n}\n",
			[]string{allowedDir + "/m.go:15: Go call does not start a call with a context first argument"}},
		{"test file is not checked", otherDir, "m_test.go", "func (t *T) f() {\n\tgo t.plain()\n\tt.wg.Go(t.plain)\n}\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, map[string]string{tt.dir + "/" + tt.file: goHead + tt.body})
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
