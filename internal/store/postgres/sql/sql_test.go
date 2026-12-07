package sql_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/dbtest"
)

const repoRoot = "../../../.."

// sqlcConfig is the root sqlc.yaml read for a copy in a temp directory. sqlc resolves
// every path of a config against the directory of the file, so rel turns a path into
// one relative to that directory.
type sqlcConfig struct {
	t    *testing.T
	root string
	dir  string
	cfg  map[string]any
}

func loadSqlcConfig(t *testing.T) *sqlcConfig {
	t.Helper()
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(root, "sqlc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c := &sqlcConfig{t: t, root: root, dir: t.TempDir()}
	if err := yaml.Unmarshal(src, &c.cfg); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *sqlcConfig) rel(target string) string {
	c.t.Helper()
	r, err := filepath.Rel(c.dir, target)
	if err != nil {
		c.t.Fatal(err)
	}
	return r
}

// migrations is the path of the real migrations, relative to the config copy.
func (c *sqlcConfig) migrations() string { return c.rel(filepath.Join(c.root, "migrations")) }

// write saves the config as sqlc.yaml of the temp directory and returns its path.
func (c *sqlcConfig) write() string {
	c.t.Helper()
	out, err := yaml.Marshal(c.cfg)
	if err != nil {
		c.t.Fatal(err)
	}
	path := filepath.Join(c.dir, "sqlc.yaml")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		c.t.Fatal(err)
	}
	return path
}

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
	c := loadSqlcConfig(t)
	p := &project{t: t, dir: c.dir}
	p.queries = filepath.Join(p.dir, "queries")
	p.gen = filepath.Join(p.dir, "gen")

	// The copy holds the settings of the first entry only: the other entries name their own
	// queries and output, which the copy does not have.
	entries := c.cfg["sql"].([]any)[:1]
	c.cfg["sql"] = entries
	entry := entries[0].(map[string]any)
	entry["schema"] = c.migrations()
	entry["queries"] = c.rel(p.queries)
	entry["gen"].(map[string]any)["go"].(map[string]any)["out"] = c.rel(p.gen)
	p.config = c.write()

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
	return dbtest.URL(t, dbtest.New(t))
}

// TestFrame runs sqlc on a query of the standard shape (testdata/queries): it generates the
// Go code and `sqlc vet` passes with sqlc/db-prepare.
func TestFrame(t *testing.T) {
	p := newProject(t, "testdata/queries")
	p.dbURL = migratedDatabaseURL(t)

	if out, err := p.sqlc("generate"); err != nil {
		t.Fatalf("sqlc generate: %v\n%s", err, out)
	}
	code, err := os.ReadFile(filepath.Join(p.gen, "domain.sql.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func (q *Queries) GetDomain(ctx context.Context, db DBTX, id entity.DomainID)", "type GetDomainRow struct"} {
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

// TestVetQueries runs `sqlc vet` (sqlc/db-prepare) on the queries of the store. It is skipped
// while there is none. The Seq Scan check is TestVetQueriesNoSeqScan.
func TestVetQueries(t *testing.T) {
	files := storeQueries(t)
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
