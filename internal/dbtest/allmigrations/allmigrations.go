// Package allmigrations puts every migration file into a test binary of queries, so the go
// command drops its stored result when any of them changes. `go generate ./tools/dbuses` adds the
// call for a package whose registered tables do not decide that alone yet.
package allmigrations

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"

	"github.com/lablup/backend.ai/migrations"
)

// Line is the line of `dbtest.Uses` for all migration files.
func Line() string {
	sum := sha256.New()
	err := fs.WalkDir(migrations.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		sql, err := fs.ReadFile(migrations.Files, path)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(sum, "%s\x00%s\x00", path, sql)
		return err
	})
	if err != nil {
		// The files are embedded in the binary, so a read does not fail.
		panic(err)
	}
	return "migrations " + hex.EncodeToString(sum.Sum(nil))
}
