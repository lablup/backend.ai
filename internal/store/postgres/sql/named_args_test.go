package sql_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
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

// TestQueriesUseNamedArgs checks that no query uses a positional parameter: write @name,
// or sqlc.arg(name) and sqlc.narg(name) where a cast or nullability needs it.
func TestQueriesUseNamedArgs(t *testing.T) {
	var files []string
	for _, pattern := range []string{"queries/*.sql", "testdata/queries/*.sql"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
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
