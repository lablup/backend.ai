package app

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/routine"
	workerhistoryimport "github.com/lablup/backend.ai/internal/store/worker/historyimport"
	"github.com/lablup/backend.ai/internal/worker/historyimport"
)

// importRoutine runs the copy of the old scheduling histories once and then waits for the stop,
// as every loop of the worker does: a routine that returned would close Done of the group. A
// failure of the copy is logged and does not end the worker: the batches committed stay, and
// the next start goes on.
type importRoutine struct {
	imp *historyimport.Importer
	log *slog.Logger
}

func newHistoryImport(pool *pgxpool.Pool, opts historyimport.Options) (routine.Routine, error) {
	store, err := workerhistoryimport.New(pool)
	if err != nil {
		return nil, err
	}
	log := slog.Default()
	imp, err := historyimport.New(store, opts, log, nil)
	if err != nil {
		return nil, err
	}
	return importRoutine{imp: imp, log: log}, nil
}

func (importRoutine) Name() string { return "history-import" }

func (r importRoutine) Run(ctx context.Context) error {
	if err := r.imp.Run(ctx); err != nil {
		r.log.ErrorContext(ctx, "history import failed", "error", err)
	}
	<-ctx.Done()
	return nil
}
