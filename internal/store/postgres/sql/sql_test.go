package sql_test

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/dbtest"
)

const repoRoot = "../../../.."

// project is a copy of the root sqlc.yaml whose schema, queries and output paths point
// at the real migrations, a queries directory and a temp output directory.
type project struct {
	t       *testing.T
	dir     string
	queries string
	gen     string
	config  string
	dbURL   string
}

func newProject(t *testing.T, queriesDir string) *project {
	t.Helper()
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(root, "sqlc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(src, &cfg); err != nil {
		t.Fatal(err)
	}

	p := &project{t: t, dir: t.TempDir()}
	p.queries = filepath.Join(p.dir, "queries")
	p.gen = filepath.Join(p.dir, "gen")
	p.config = filepath.Join(p.dir, "sqlc.yaml")

	entry := cfg["sql"].([]any)[0].(map[string]any)
	// sqlc resolves every path against the directory of the config file.
	rel := func(target string) string {
		r, err := filepath.Rel(p.dir, target)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	entry["schema"] = rel(filepath.Join(root, "migrations"))
	entry["queries"] = rel(p.queries)
	entry["gen"].(map[string]any)["go"].(map[string]any)["out"] = rel(p.gen)

	out, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.config, out, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p.queries, 0o755); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(queriesDir, "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.queries, filepath.Base(f)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// sqlc runs `go tool sqlc <sub> -f <config>` from the repository root.
func (p *project) sqlc(sub string) (string, error) {
	cmd := exec.CommandContext(p.t.Context(), "go", "tool", "sqlc", sub, "-f", p.config)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "SQLC_VET_DATABASE_URL="+p.dbURL)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// migratedDatabaseURL returns the URL of a database with the migrations applied.
func migratedDatabaseURL(t *testing.T) string {
	t.Helper()
	pool := dbtest.New(t)
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	return u.String()
}

// TestFrame runs sqlc on a query of the standard shape (testdata/queries): it generates the
// Go code and `sqlc vet` passes with sqlc/db-prepare and the EXPLAIN rule of sqlc.yaml.
func TestFrame(t *testing.T) {
	p := newProject(t, "testdata/queries")
	p.dbURL = migratedDatabaseURL(t)

	if out, err := p.sqlc("generate"); err != nil {
		t.Fatalf("sqlc generate: %v\n%s", err, out)
	}
	code, err := os.ReadFile(filepath.Join(p.gen, "domain_service.sql.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func (q *Queries) GetDomain(ctx context.Context, db DBTX, id uuid.UUID)", "type GetDomainRow struct"} {
		if !strings.Contains(string(code), want) {
			t.Errorf("generated code lacks %q", want)
		}
	}
	models, err := os.ReadFile(filepath.Join(p.gen, "models.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(models), "type Agent") {
		t.Error("models.go holds a model no query uses (omit_unused_structs)")
	}

	if out, err := p.sqlc("vet"); err != nil {
		t.Fatalf("sqlc vet: %v\n%s", err, out)
	}
}

// TestFrameVetRejectsSeqScan checks that the EXPLAIN rule fails a query that scans a table.
func TestFrameVetRejectsSeqScan(t *testing.T) {
	p := newProject(t, "testdata/queries")
	p.dbURL = migratedDatabaseURL(t)
	scan := "-- name: ListActiveDomains :many\nSELECT id FROM domains WHERE is_active = $1;\n"
	if err := os.WriteFile(filepath.Join(p.queries, "scan_service.sql"), []byte(scan), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := p.sqlc("vet")
	if err == nil {
		t.Fatalf("sqlc vet passed a sequential scan:\n%s", out)
	}
	if !strings.Contains(out, "no-seq-scan") {
		t.Errorf("sqlc vet failed without the no-seq-scan rule:\n%s", out)
	}
}

// TestVetQueries runs `sqlc vet` on the queries of the store. It is skipped while there is none.
func TestVetQueries(t *testing.T) {
	dir := filepath.Join(repoRoot, "internal/store/postgres/sql/queries")
	files, _ := filepath.Glob(filepath.Join(dir, "*.sql"))
	if len(files) == 0 {
		t.Skip("no query yet")
	}
	cmd := exec.CommandContext(t.Context(), "go", "tool", "sqlc", "vet", "-f", "sqlc.yaml")
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "SQLC_VET_DATABASE_URL="+migratedDatabaseURL(t))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlc vet: %v\n%s", err, out)
	}
}
