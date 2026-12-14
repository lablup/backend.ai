package migrate

import (
	"context"
	"database/sql"
	"io/fs"
)

// UpFS applies the migrations of another file system.
func UpFS(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	return up(ctx, db, fsys)
}
