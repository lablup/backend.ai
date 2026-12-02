package sql_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// positionalParams returns the positional parameters ($1, $2, ...) of a query file,
// leaving out comments and string literals.
func positionalParams(src string) []string {
	var code strings.Builder
	for i := 0; i < len(src); {
		switch {
		case strings.HasPrefix(src[i:], "--"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				i = len(src)
			} else {
				i += end + 4
			}
		case src[i] == '\'':
			i++
			for i < len(src) {
				if src[i] == '\'' {
					if i+1 < len(src) && src[i+1] == '\'' {
						i += 2
						continue
					}
					break
				}
				i++
			}
			i++
		default:
			code.WriteByte(src[i])
			i++
		}
	}
	return regexp.MustCompile(`\$[0-9]+`).FindAllString(code.String(), -1)
}

func TestPositionalParams(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"positional", "SELECT id FROM t WHERE a = $1 AND b = $2;", []string{"$1", "$2"}},
		{"named", "SELECT id FROM t WHERE a = @a AND b = sqlc.arg(b);", nil},
		{"line comment", "-- name: X :one\n-- uses $1\nSELECT 1;", nil},
		{"block comment", "/* $1 */ SELECT 1;", nil},
		{"string literal", "SELECT '$1', 'it''s $2';", nil},
		{"after string", "SELECT 'a' || $3;", []string{"$3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := positionalParams(tt.src); !slices.Equal(got, tt.want) {
				t.Errorf("positionalParams = %v, want %v", got, tt.want)
			}
		})
	}
}

// storeQueries returns the queries.sql files under internal/store/postgres, relative to
// the repository root, and the testdata file of the frame test.
func storeQueries(t *testing.T) []string {
	t.Helper()
	var files []string
	root := filepath.Join(repoRoot, "internal/store/postgres")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "queries.sql" {
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

// listedQueries returns the `queries` path of each `sql` entry of sqlc.yaml.
func listedQueries(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(repoRoot, "sqlc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		SQL []struct {
			Queries string `yaml:"queries"`
		} `yaml:"sql"`
	}
	if err := yaml.Unmarshal(src, &cfg); err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, e := range cfg.SQL {
		listed = append(listed, e.Queries)
	}
	slices.Sort(listed)
	return listed
}

// listingProblems returns one line per queries.sql missing from the sqlc.yaml entries
// and per entry naming a file that does not exist.
func listingProblems(files, listed []string) []string {
	var problems []string
	for _, f := range files {
		if !slices.Contains(listed, f) {
			problems = append(problems, f+" is not listed in sqlc.yaml")
		}
	}
	for _, l := range listed {
		if !slices.Contains(files, l) {
			problems = append(problems, "sqlc.yaml lists "+l+", which does not exist")
		}
	}
	return problems
}

func TestListingProblems(t *testing.T) {
	files := []string{"internal/store/postgres/graph/queries.sql", "internal/store/postgres/service/domain/queries.sql"}
	if got := listingProblems(files, files); len(got) != 0 {
		t.Errorf("listed files: %v, want none", got)
	}
	got := listingProblems(files, files[:1])
	want := []string{"internal/store/postgres/service/domain/queries.sql is not listed in sqlc.yaml"}
	if !slices.Equal(got, want) {
		t.Errorf("unlisted queries.sql: %v, want %v", got, want)
	}
	got = listingProblems(files[:1], files)
	want = []string{"sqlc.yaml lists internal/store/postgres/service/domain/queries.sql, which does not exist"}
	if !slices.Equal(got, want) {
		t.Errorf("missing queries.sql: %v, want %v", got, want)
	}
}

// TestQueriesAreListed checks that every queries.sql under internal/store/postgres has
// an entry in sqlc.yaml and the other way around.
func TestQueriesAreListed(t *testing.T) {
	for _, p := range listingProblems(storeQueries(t), listedQueries(t)) {
		t.Error(p)
	}
}

// TestQueriesUseNamedArgs checks that no query uses a positional parameter: write @name,
// or sqlc.arg(name) and sqlc.narg(name) where a cast or nullability needs it.
func TestQueriesUseNamedArgs(t *testing.T) {
	var files []string
	for _, f := range storeQueries(t) {
		files = append(files, filepath.Join(repoRoot, f))
	}
	matches, err := filepath.Glob("testdata/queries/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, matches...)
	if len(files) == 0 {
		t.Fatal("no query file found")
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if params := positionalParams(string(src)); len(params) > 0 {
			t.Errorf("%s uses positional parameters %v; use named arguments", f, params)
		}
	}
}
