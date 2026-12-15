package migrate

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

// Open opens the database of cfg for Up and Status. A NOTICE a migration raises (a row it left out,
// a value it did not carry over) is logged at info with the text in the field `detail`.
func Open(cfg *pgx.ConnConfig) *sql.DB {
	cfg = cfg.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) {
		slog.LogAttrs(context.Background(), slog.LevelInfo, "migration notice",
			slog.String("severity", n.Severity), slog.String("detail", n.Message))
	}
	return stdlib.OpenDB(*cfg)
}
