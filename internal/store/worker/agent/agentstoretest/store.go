// Package agentstoretest gives a test the writes the worker makes to agents.
package agentstoretest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/agent"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
)

// Reporter stores the reports of the agents and marks the silent ones lost.
type Reporter interface {
	Report(ctx context.Context, r agent.Report) (agent.ReportResult, error)
	ReportFromEnvironment(ctx context.Context, w agent.EnvironmentWrite, r agent.Report) (agent.ReportResult, error)
	MarkLost(ctx context.Context, before time.Time, limit int32) (int, error)
}

// New returns the Reporter of the worker on the pool.
func New(t *testing.T, pool *pgxpool.Pool) Reporter {
	t.Helper()
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
