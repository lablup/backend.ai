package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/tools/internal/codemap"
)

// helperEnv makes the test binary run as the lint command, so the test runs the real golangci-lint
// with the `.golangci.yml` of the repository on a fixture module.
const helperEnv = "BAI_LINT_AS_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// The pgx and Kubernetes modules are replaced with the stubs of fixtureFiles, so no module is downloaded.
const fixtureMod = `module github.com/lablup/backend.ai

go 1.27

require (
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.0.0
	k8s.io/stub v0.0.0
	sigs.k8s.io/stub v0.0.0
)

replace (
	github.com/jackc/pgx/v5 => ./stubs/pgx
	k8s.io/stub => ./stubs/k8s
	sigs.k8s.io/stub => ./stubs/sigs
)
`

// errorsSrc has the four calls of the error boundaries rule on lines 10 to 13.
const errorsSrc = `package p

import (
	"errors"
	"os"
	stderrors "errors"
)

func F(err error) {
	_ = errors.Is(err, nil)
	_ = errors.As(err, nil)
	_, _ = errors.AsType[*os.PathError](err)
	_ = stderrors.Is(err, nil)
	_ = errors.New("x")
	_ = errors.Join(err)
}
`

const kindSrc = `package p

import "github.com/lablup/backend.ai/internal/domain/errcode"

func K(err error) { _ = errcode.KindOf(err) }
`

const uuidSrc = "package p\n\nimport \"github.com/google/uuid\"\n\nfunc U() {\n\t_ = uuid.New()\n\t_, _ = uuid.NewV7()\n}\n"

// kubernetesSrc imports the two Kubernetes paths on lines 4 and 5.
const kubernetesSrc = `package p

import (
	"k8s.io/stub"
	sigs "sigs.k8s.io/stub"
)

func K8s() { stub.F(); sigs.F() }
`

// workerSrc imports a store, the DB driver and database/sql on lines 4, 5 and 6.
const workerSrc = `package p

import (
	"database/sql"
	"github.com/jackc/pgx/v5"
	graph "github.com/lablup/backend.ai/internal/store/common/graph"
)

func W(*sql.DB) { pgx.F(); graph.F(nil) }
`

// poolsSrc declares the pools of the database package.
const poolsSrc = `package db

type Pools struct{}

func (*Pools) Primary() int { return 0 }
func (*Pools) Standby() int { return 0 }
func (*Pools) Pick() int    { return 0 }
`

// poolUseSrc takes a pool on lines 6, 7 and 8.
const poolUseSrc = `package p

import "github.com/lablup/backend.ai/internal/store/common/db"

func P(p *db.Pools) {
	_ = p.Primary()
	_ = p.Standby()
	_ = p.Pick()
}
`

// poolHolderSrc holds a pool in a field on line 6 and takes one on line 9.
const poolHolderSrc = `package p

import "github.com/lablup/backend.ai/internal/store/common/db"

type Deps struct {
	Pools *db.Pools
}

func New(p *db.Pools) Deps { return Deps{Pools: p} }
`

// inPackageDB renames the package of src to db, the package of the directory of poolsSrc.
func inPackageDB(src string) string { return strings.Replace(src, "package p\n", "package db\n", 1) }

// releaseSrc releases on lines 10, 14, 18 and 19 without a defer; K releases as the rule asks.
const releaseSrc = `package p

import (
	"context"
	"sync"
)

func U(mu *sync.Mutex) {
	_ = mu
	mu.Unlock()
}

func L(mu *sync.Mutex) {
	mu.Lock()
}

func C(ctx context.Context) {
	_, cancel := context.WithCancel(ctx)
	cancel()
}

func K(ctx context.Context, mu *sync.Mutex) {
	mu.Lock()
	defer mu.Unlock()
	_, cancel := context.WithCancel(ctx)
	defer cancel()
}
`

// resultSrc has three results on line 3 and the lookup shape on line 5.
const resultSrc = `package p

func Three() (int, int, error) { return 0, 0, nil }

func Lookup() (int, bool, error) { return 0, false, nil }
`

const blankSrc = "package p\n\nimport _ \"strings\"\n"

// setenvSrc changes global state in a test, which only the disabled globalstate reports.
const setenvSrc = `package p

import "testing"

func TestSetenv(t *testing.T) { t.Setenv("A", "b") }
`

// goroutineSrc starts goroutines on lines 8 and 9.
const goroutineSrc = `package p

import "sync"

func work() {}

func G(wg *sync.WaitGroup) {
	go work()
	wg.Go(work)
}
`

// anySrc uses any on line 3 and interface{} on line 5.
const anySrc = `package p

func A(v any) {}

func I(v interface{}) {}
`

// anyAllowedSrc uses any in a generic constraint and a Scan method.
const anyAllowedSrc = `package p

type S struct{}

func G[T any](T) {}

func (S) Scan(any) error { return nil }
`

// varSrc declares an Err variable on line 5 and another variable on line 7.
const varSrc = `package p

import "errors"

var ErrX = errors.New("x")

var limit = 1
`

// constSrc is a package that the imports of layerSrc name.
const constSrc = "package p\n\nconst N = 1\n"

// storeSrc is constSrc as an entity store, which standardop asks for a Store type.
func storeSrc(src string) string { return src + "\ntype Store struct{}\n" }

// inTest renames the constants of layerSrc, so a test file declares its own.
func inTest(src string) string { return strings.ReplaceAll(src, "const N", "const X") }

// markDevflow appends `// want devflow` to the given lines of src.
func markDevflow(src string, lines ...int) string {
	parts := strings.Split(src, "\n")
	for _, n := range lines {
		parts[n-1] += " // want devflow"
	}
	return strings.Join(parts, "\n")
}

// migrationsSrc imports the migrations on line 3.
func migrationsSrc(rejected bool) string {
	src := "package p\n\nimport \"github.com/lablup/backend.ai/migrations\"\n\nfunc UsesFS() { _ = migrations.FS }\n"
	if rejected {
		return markDepguard(src, 3)
	}
	return src
}

// markDepguard appends `// want depguard` to the given lines of src.
func markDepguard(src string, lines ...int) string {
	parts := strings.Split(src, "\n")
	for _, n := range lines {
		parts[n-1] += " // want depguard"
	}
	return strings.Join(parts, "\n")
}

// markLines appends `// want forbidigo` to the given lines of src.
func markLines(src string, lines ...int) string {
	parts := strings.Split(src, "\n")
	for _, n := range lines {
		parts[n-1] += " // want forbidigo"
	}
	return strings.Join(parts, "\n")
}

// sharedTest is a test file of a package shared by the entity stores.
func sharedTest() string {
	return markDepguard(`package p

import (
	entitytype "github.com/lablup/backend.ai/internal/domain/widget"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitystore "github.com/lablup/backend.ai/internal/store/api/thing"
)

const N = entitytype.N + audit.N

func UseStore(entitystore.Store) {}
`, 4, 6)
}

// codemapSrc puts every package of the fixture in the box all, the packages of the layer cases
// excepted, so layerimport reports only those cases. The files below name their boxes after the
// ids of the real data.
const codemapSrc = `title: {en: a, ko: a}
layer: shared
boxes:
  - {id: all, label: {en: a, ko: a}, packages: ["**"]}
`

const codemapAssemblySrc = `title: {en: a, ko: a}
layer: assembly
boxes:
  - {id: app-api, label: {en: a, ko: a}, packages: [manager/app], servers: [api], imports: [all], test_imports: [store-api, store-worker]}
`

const codemapStoreSrc = `title: {en: a, ko: a}
layer: implementation
boxes:
  - {id: store-api, label: {en: a, ko: a}, packages: ["store/api/layered/**"]}
  - {id: store-worker, label: {en: a, ko: a}, packages: ["store/worker/layered/**"]}
`

const codemapTestToolSrc = `title: {en: a, ko: a}
layer: testtool
boxes:
  - {id: testtool, label: {en: a, ko: a}, packages: [layeredtest]}
`

// layerSrc is a file that imports the packages of internal/ named by dirs, the first on line 4.
func layerSrc(dirs ...string) string {
	src := "package p\n\nimport (\n"
	uses := ""
	for i, dir := range dirs {
		src += fmt.Sprintf("\tp%d \"github.com/lablup/backend.ai/internal/%s\"\n", i, dir)
		uses += fmt.Sprintf("const N%d = p%d.N\n", i, i)
	}
	return src + ")\n\n" + uses
}

// fixtureFiles returns the files of the fixture module. A `// want <linter>` comment marks a line
// with an issue of the linter (`// want-below <linter>` on the line above); a file without one has none.
func fixtureFiles() map[string]string {
	rejected := markLines(errorsSrc, 10, 11, 12, 13)
	rejectedKind := markLines(kindSrc, 5)
	testSrc := strings.Replace(errorsSrc, "func F(", "func G(", 1)
	return map[string]string{
		// devflow: deferrelease, resultcount and blankimport; globalstate is disabled.
		"internal/service/devflow/release.go": markDevflow(releaseSrc, 10, 14, 18, 19),
		"internal/service/devflow/release_test.go": markDevflow(
			"package p\n\nimport \"sync\"\n\nfunc unlock(mu *sync.Mutex) {\n\tmu.Unlock()\n}\n", 6),
		"internal/service/devflow/result.go":      markDevflow(resultSrc, 3),
		"internal/service/devflow/blank.go":       markDevflow(blankSrc, 3),
		"internal/service/devflow/blank_test.go":  markDevflow(blankSrc, 3),
		"internal/service/devflow/setenv_test.go": setenvSrc,

		// devflow: goroutine. internal/routine and a test file may start goroutines.
		"internal/service/goroutine/go.go":      markDevflow(goroutineSrc, 8, 9),
		"internal/service/goroutine/go_test.go": strings.NewReplacer("work", "testWork", "func G(", "func H(").Replace(goroutineSrc),
		"internal/routine/go.go":                goroutineSrc,

		// devflow: anyuse. It checks internal/ and cmd/, and an allowed directory has no subdirectory.
		"internal/service/anyuse/a.go":       markDevflow(anySrc, 3, 5),
		"internal/service/anyuse/allowed.go": anyAllowedSrc,
		"internal/api/validate/a.go":         anySrc,
		"internal/api/validate/sub/a.go":     markDevflow(anySrc, 3, 5),
		"tools/anyuse/a.go":                  anySrc,
		"cmd/anyuse/a.go":                    markDevflow(anySrc, 3, 5),

		// devflow: packagevar, in a test file too; the embed cases are below.
		"internal/service/packagevar/v.go":      markDevflow(varSrc, 7),
		"internal/service/packagevar/v_test.go": markDevflow("package p\n\nvar sample = 1\n", 3),

		// devflow: siblingimport, one violation per group. A shared package and, from a test file,
		// a test-support package are allowed. depguard rejects a sibling import in a code file of
		// domain and worker/machines, so their violations are in test files.
		"internal/store/api/alpha/x.go": storeSrc(markDevflow(
			layerSrc("store/api/beta", "store/api/audit", "store/api/beta/betastoretest"), 4, 6)),
		"internal/store/api/alpha/x_test.go":         inTest(layerSrc("store/api/beta/betastoretest")),
		"internal/store/api/beta/x.go":               storeSrc(constSrc),
		"internal/store/api/beta/betastoretest/x.go": constSrc,
		"internal/store/worker/alpha/x.go":           markDevflow(layerSrc("store/worker/beta", "store/worker/lease"), 4),
		"internal/store/worker/beta/x.go":            constSrc,
		"internal/store/worker/lease/x.go":           constSrc,
		"internal/worker/machines/alpha/x.go":        constSrc,
		"internal/worker/machines/alpha/x_test.go":   markDevflow(inTest(layerSrc("worker/machines/beta")), 4),
		"internal/worker/machines/beta/x.go":         constSrc,
		"internal/domain/alpha/x.go":                 layerSrc("domain/entity"),
		"internal/domain/alpha/x_test.go":            markDevflow(inTest(layerSrc("domain/beta", "domain/beta/betatest")), 4),
		"internal/domain/beta/x.go":                  constSrc,
		"internal/domain/beta/betatest/x.go":         constSrc,
		"internal/domain/entity/x.go":                constSrc,

		"docs/architecture/code/all.yaml":        codemapSrc,
		"docs/architecture/code/assembly.yaml":   codemapAssemblySrc,
		"docs/architecture/code/store.yaml":      codemapStoreSrc,
		"docs/architecture/code/test-tools.yaml": codemapTestToolSrc,

		// layerimport: a test file of a store imports no store of the other server, a code file no
		// test tool, and a test file of an assembly the stores of both servers.
		"internal/layeredtest/x.go":                  "package p\n\nconst N = 1\n",
		"internal/store/api/layered/x.go":            "package p\n\nconst N = 1\n\ntype Store struct{}\n",
		"internal/store/worker/layered/x.go":         "package p\n\nconst N = 1\n",
		"internal/store/api/layered/x_test.go":       markDevflow(strings.Replace(layerSrc("store/worker/layered"), "N0", "X0", 1), 4),
		"internal/store/worker/layered/x_test.go":    markDevflow(strings.Replace(layerSrc("store/api/layered"), "N0", "X0", 1), 4),
		"internal/store/api/layered/tool.go":         markDevflow(strings.Replace(layerSrc("layeredtest"), "import (\n", "import (\n\t// want-below depguard\n", 1), 5),
		"internal/store/worker/layered/tool_test.go": strings.Replace(layerSrc("layeredtest"), "N0", "M0", 1),
		"internal/manager/app/layer_test.go":         layerSrc("store/api/layered", "store/worker/layered"),
		"internal/domain/errcode/errcode.go":         "package errcode\n\nfunc KindOf(err error) int { return 0 }\n",

		// errors.Is, errors.As, errors.AsType and errcode.KindOf
		"internal/service/x/x.go":               rejected,
		"internal/service/x/kind.go":            rejectedKind,
		"internal/store/common/graph/x.go":      rejected,
		"internal/store/common/graph/kind.go":   rejectedKind,
		"internal/store/common/db/x.go":         inPackageDB(errorsSrc),
		"internal/store/common/db/kind.go":      inPackageDB(kindSrc),
		"internal/store/api/pipeline/x.go":      errorsSrc,
		"internal/store/api/pipeline/kind.go":   kindSrc,
		"internal/store/api/thing/x.go":         rejected + "\ntype Store struct{}\n",
		"internal/api/rest/problem/x.go":        errorsSrc,
		"internal/api/rest/problem/kind.go":     kindSrc,
		"internal/api/middleware/x.go":          errorsSrc,
		"internal/api/middleware/kind.go":       kindSrc,
		"internal/api/graphql/resolver/x.go":    errorsSrc,
		"internal/api/graphql/resolver/kind.go": kindSrc,
		"internal/routine/x.go":                 errorsSrc,
		"internal/dbtest/x.go":                  errorsSrc,
		"internal/manager/app/x.go":             errorsSrc,
		"internal/worker/app/x.go":              errorsSrc,
		"tools/x/y/x.go":                        errorsSrc,
		"tools/x/y/kind.go":                     kindSrc,
		"internal/service/x/x_test.go":          testSrc,
		"internal/service/x/kind_test.go":       strings.Replace(kindSrc, "func K(", "func L(", 1),
		"internal/store/common/graph/x_test.go": testSrc,
		"internal/service/x/testdata/x.go":      errorsSrc,
		"internal/service/gen/x.go":             "// Code generated by tool. DO NOT EDIT.\n\n" + errorsSrc,

		// A boundary does not exempt the uuid rule.
		"internal/store/common/db/uuid.go": inPackageDB(markLines(uuidSrc, 6)),
		"internal/service/x/uuid.go":       markLines(uuidSrc, 6),

		// A pool of db.Pools is taken only in pipeline and outside the API server.
		"internal/store/common/db/pools.go":       poolsSrc,
		"internal/store/api/thing/pool.go":        markLines(poolUseSrc, 5, 6, 7, 8),
		"internal/store/api/pipeline/pool.go":     poolUseSrc,
		"internal/store/api/thing/pool_test.go":   strings.Replace(poolUseSrc, "func P(", "func Q(", 1),
		"internal/store/api/thing/thingtest/p.go": poolUseSrc,
		// A store holds no pool; pipeline does.
		"internal/store/api/thing/holder.go":    markLines(poolHolderSrc, 6, 9),
		"internal/store/api/pipeline/holder.go": poolHolderSrc,
		"internal/store/worker/thing/pool.go":   poolUseSrc,
		"internal/manager/app/pool.go":          strings.Replace(poolUseSrc, "func P(", "func R(", 1),

		// Kubernetes imports
		"stubs/k8s/go.mod":                     "module k8s.io/stub\n\ngo 1.27\n",
		"stubs/k8s/stub.go":                    "package stub\n\nfunc F() {}\n",
		"stubs/sigs/go.mod":                    "module sigs.k8s.io/stub\n\ngo 1.27\n",
		"stubs/sigs/stub.go":                   "package stub\n\nfunc F() {}\n",
		"internal/service/k/k.go":              markDepguard(kubernetesSrc, 4, 5),
		"internal/runtime/kubernetes/k.go":     kubernetesSrc,
		"internal/runtime/kubernetes/sub/k.go": kubernetesSrc,
		"internal/service/k/k_test.go":         strings.Replace(kubernetesSrc, "func K8s(", "func L(", 1),

		// A worker package imports no store and no DB driver; app, historyimport and a test file do.
		"stubs/pgx/go.mod":                         "module github.com/jackc/pgx/v5\n\ngo 1.27\n",
		"stubs/pgx/stub.go":                        "package pgx\n\nfunc F() {}\n",
		"internal/worker/newpackage/w.go":          markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/periodic/thing/w.go":      markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/routines/thing/w.go":      markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/machines/thing/w.go":      markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/storageproxyclient/w.go":  markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/environment/w.go":         markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/kubernetesenv/w.go":       markDepguard(workerSrc, 4, 5, 6),
		"internal/worker/app/w.go":                 workerSrc,
		"internal/worker/historyimport/w.go":       workerSrc,
		"internal/worker/periodic/thing/w_test.go": strings.Replace(workerSrc, "func W(", "func X(", 1),

		// The manager app and the worker app are imported only by the packages of the server-apps
		// rule; internal/worker/appwrite is not one of them. layerimport also reports the code map of
		// this fixture, which puts manager/app in an assembly box.
		"internal/manager/app/n.go":     constSrc,
		"internal/worker/app/n.go":      constSrc,
		"internal/worker/appwrite/x.go": constSrc,
		"internal/service/apps/x_test.go": strings.Replace(
			markDepguard(layerSrc("manager/app", "worker/app", "worker/appwrite"), 4, 5),
			"import (\n", "import (\n\t// want-below devflow\n", 1),
		"cmd/manager/apps.go":               layerSrc("manager/app"),
		"cmd/worker/apps.go":                layerSrc("worker/app"),
		"internal/manager/app/apps_test.go": strings.Replace(inTest(layerSrc("manager/app")), "package p", "package p_test", 1),
		"internal/worker/app/apps_test.go":  strings.Replace(inTest(layerSrc("worker/app")), "package p", "package p_test", 1),
		"internal/dbtest/migrationtest/apps_test.go": strings.Replace(
			inTest(layerSrc("manager/app", "worker/app")), "import (\n", "import (\n\t// want-below devflow\n", 1),
		"tools/v1db/apps_test.go":        inTest(layerSrc("manager/app", "worker/app")),
		"tests/integration/apps_test.go": layerSrc("manager/app", "worker/app"),

		// func init
		"internal/service/x/init.go":      "package p\n\nfunc init() {} // want gochecknoinits\n",
		"internal/service/x/init_test.go": "package p\n\nfunc init() {} // want gochecknoinits\n",
		"internal/service/x/method.go":    "package p\n\ntype T struct{}\n\nfunc (T) init() {}\n",

		// embed
		"internal/service/x/embed.go":      "package p\n\nimport \"embed\" // want depguard\n\nvar FS embed.FS // want devflow\n",
		"internal/service/x/embed_test.go": "package p\n\nimport \"embed\" // want depguard\n\nvar FS2 embed.FS // want devflow\n",
		"migrations/m.go":                  "package migrations\n\nimport \"embed\"\n\n//go:embed *.go\nvar FS embed.FS\n",
		// Only the excluded directories import the migrations.
		"internal/service/x/migrations.go":            migrationsSrc(true),
		"internal/service/x/migrations_test.go":       strings.Replace(migrationsSrc(true), "func UsesFS(", "func UsesFSInTest(", 1),
		"internal/dbtest/seed/migrations.go":          migrationsSrc(true),
		"internal/dbtest/migrationtest/migrations.go": migrationsSrc(false),
		"tools/v1db/migrations.go":                    migrationsSrc(false),
		// A `//nolint` needs a linter name and an explanation.
		"internal/service/x/nolint.go":       "package p\n\n// want-below nolintlint\nvar N = 1 //nolint\n",
		"internal/service/x/nolint_named.go": "package p\n\n// want-below nolintlint\nvar M = 1 //nolint:devflow\n",
		"internal/service/x/nolint_ok.go":    "package p\n\nvar Q = 1 //nolint:devflow // the analyzer reports a variable of a fixture\n",
		"migrations/sub/m.go":                "package sub\n\nimport \"embed\" // want depguard\n\nvar FS embed.FS // want devflow\n",

		// The shared stores import no entity package and their tests no entity store.
		"internal/domain/widget/x.go":           "package widget\n\nconst N = 1\n",
		"internal/store/api/audit/x.go":         "package audit\n\nconst N = 1\n",
		"internal/store/api/pipeline/x_test.go": sharedTest(),
		"internal/store/api/search/x_test.go":   sharedTest(),
		"internal/store/api/standard/x_test.go": sharedTest(),
		"internal/store/common/shared/x_test.go": markDepguard(`package p

import (
	"github.com/lablup/backend.ai/internal/domain/widget"
	apistore "github.com/lablup/backend.ai/internal/store/api/thing"
	workerstore "github.com/lablup/backend.ai/internal/store/worker/thing"
)

const W = widget.N

func UseStores(apistore.Store, workerstore.Store) {}
`, 4, 5, 6),
		"internal/store/worker/thing/x.go":      "package p\n\ntype Store struct{}\n",
		"internal/store/api/rbac/x_test.go":     sharedTest(),
		"internal/store/api/audit/x_test.go":    strings.Replace(sharedTest(), "package p", "package audit_test", 1),
		"internal/store/api/writepos/x_test.go": sharedTest(),
	}
}

type issue struct {
	FromLinter string
	Pos        struct {
		Filename string
		Line     int
	}
}

func TestFixture(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for src, dst := range map[string]string{"../../go.sum": "go.sum", "../../.golangci.yml": ".golangci.yml", "../../" + codemap.Config: codemap.Config} {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		write(dst, string(data))
	}
	write("go.mod", fixtureMod)

	wantComment := regexp.MustCompile(`// want(-below)? (\w+)`)
	var want []string
	for name, content := range fixtureFiles() {
		write(name, content)
		for i, line := range strings.Split(content, "\n") {
			if m := wantComment.FindStringSubmatch(line); m != nil {
				n := i + 1
				if m[1] != "" {
					n++
				}
				want = append(want, fmt.Sprintf("%s:%d:%s", name, n, m[2]))
			}
		}
	}
	got := lint(t, root)
	slices.Sort(want)
	slices.Sort(got)
	got = slices.Compact(got) // nolintlint reports a missing name and a missing explanation separately
	if !slices.Equal(got, want) {
		t.Fatalf("issues differ\ngot:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestCodeStructureChangeInvalidatesCache: a run does not reuse the result cached under other code
// structure data, which golangci-lint does not see by itself.
func TestCodeStructureChangeInvalidatesCache(t *testing.T) {
	t.Setenv("GOLANGCI_LINT_CACHE", t.TempDir())
	root := t.TempDir()
	rules, err := os.ReadFile("../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, ".golangci.yml", string(rules))
	config, err := os.ReadFile("../../" + codemap.Config)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, codemap.Config, string(config))
	writeFile(t, root, "go.mod", "module github.com/lablup/backend.ai\n\ngo 1.27\n")
	writeFile(t, root, "internal/a/x.go", useSrc(internalPath+"b", "A"))
	writeFile(t, root, "internal/b/x.go", "package p\n\nconst N = 1\n")

	const data = `title: {en: a, ko: a}
layer: shared
boxes:
  - {id: a, label: {en: a, ko: a}, packages: [a]%s}
  - {id: b, label: {en: a, ko: a}, packages: [b]}
`
	writeFile(t, root, "docs/architecture/code/all.yaml", fmt.Sprintf(data, ""))
	if got, want := lint(t, root), []string{"internal/a/x.go:3:devflow"}; !slices.Equal(got, want) {
		t.Fatalf("without the line: got %v, want %v", got, want)
	}
	writeFile(t, root, "docs/architecture/code/all.yaml", fmt.Sprintf(data, ", imports: [b]"))
	if got := lint(t, root); len(got) != 0 {
		t.Fatalf("with the line: got %v, want no issue", got)
	}
}

// lint runs `run` in dir and returns "<file>:<line>:<linter>" per issue.
func lint(t *testing.T, dir string) []string {
	t.Helper()
	out := filepath.Join(dir, "issues.json")
	cmd := exec.Command(os.Args[0], "run", "--enable-only=forbidigo,depguard,gochecknoinits,nolintlint,bai,devflow", "--output.text.path=/dev/null", "--output.json.path="+out, "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), helperEnv+"=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("lint failed: %v\n%s", err, stderr.String())
		}
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Issues []issue }
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, i := range result.Issues {
		found = append(found, fmt.Sprintf("%s:%d:%s", i.Pos.Filename, i.Pos.Line, i.FromLinter))
	}
	return found
}
