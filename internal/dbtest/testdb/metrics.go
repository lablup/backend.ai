// Temporary instrumentation of BAI-3846. Not for merge.
package testdb

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

const metricsEnv = "TESTDB_METRICS"

// Metric is one line of the file of TESTDB_METRICS. Times are in milliseconds, At in unix
// milliseconds.
type Metric struct {
	Kind     string  `json:"kind"`
	Binary   string  `json:"binary"`
	Test     string  `json:"test"`
	Template string  `json:"template"`
	At       int64   `json:"at"`
	Lock     float64 `json:"lock"`
	Ensure   float64 `json:"ensure"`
	Create   float64 `json:"create"`
	CreateAt int64   `json:"create_at"`
	Drop     float64 `json:"drop"`
	DropAt   int64   `json:"drop_at"`
	Builder  float64 `json:"builder"`
	// UserWrites and CatalogWrites are the rows inserted, updated and deleted since the copy, -1
	// when they are not read.
	UserWrites    int64 `json:"user_writes"`
	CatalogWrites int64 `json:"catalog_writes"`
}

// Millis is the time since start in milliseconds.
func Millis(start time.Time) float64 { return float64(time.Since(start).Microseconds()) / 1000 }

// Emit appends m to the file of TESTDB_METRICS, and does nothing without it.
func Emit(m Metric) {
	path := os.Getenv(metricsEnv)
	if path == "" {
		return
	}
	m.Binary = os.Args[0]
	line, err := json.Marshal(m)
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.Write(append(line, '\n'))
}

// countWrites fills the write counters of m from the statistics of the database name, once no
// other session is on it.
func countWrites(adminURL, name string, m *Metric) {
	m.UserWrites, m.CatalogWrites = -1, -1
	if os.Getenv(metricsEnv) == "" {
		return
	}
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return
	}
	defer func() { _ = admin.Close(ctx) }()
	sessions := 1
	for range 200 {
		err = admin.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = $1", name).Scan(&sessions)
		if err != nil || sessions == 0 {
			break
		}
		<-time.After(5 * time.Millisecond)
	}
	if err != nil || sessions != 0 {
		return
	}
	cfg = cfg.Copy()
	cfg.Database = name
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(ctx) }()
	var user, catalog int64
	err = conn.QueryRow(ctx, `SELECT
		coalesce(sum(n_tup_ins + n_tup_upd + n_tup_del) FILTER (WHERE schemaname NOT IN ('pg_catalog', 'pg_toast', 'information_schema')), 0)::bigint,
		coalesce(sum(n_tup_ins + n_tup_upd + n_tup_del) FILTER (WHERE schemaname = 'pg_catalog'), 0)::bigint
		FROM pg_stat_all_tables`).Scan(&user, &catalog)
	if err != nil {
		return
	}
	m.UserWrites, m.CatalogWrites = user, catalog
}
