package app

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
	workersessionapp "github.com/lablup/backend.ai/internal/store/worker/sessionapp"
	sessionappjob "github.com/lablup/backend.ai/internal/worker/periodic/sessionapp"
)

// registerSessionApps registers the routine that passes the app requests of the sessions to
// their kernels.
func registerSessionApps(w *reconcile.Worker, pool *pgxpool.Pool, apps sessionappjob.Apps, o sessionappjob.Options) error {
	store, err := workersessionapp.New(pool)
	if err != nil {
		return err
	}
	job, err := sessionappjob.New(sessionappjob.Deps{Store: store, Apps: apps, Clock: reconcile.SystemClock{}}, o)
	if err != nil {
		return err
	}
	if err := w.RegisterWake(session.AppRequestKind{}.FieldType(), job); err != nil {
		return err
	}
	return w.RegisterRoutine(sessionappjob.Name, sessionApps{job: job})
}

// sessionApps runs the parts of the job as one routine under its lease.
type sessionApps struct{ job *sessionappjob.Job }

func (sessionApps) Name() string { return sessionappjob.Name }

func (s sessionApps) Run(ctx context.Context) error {
	g, _ := routine.NewGroup(ctx)
	for _, p := range s.job.Parts() {
		g.Go(p)
	}
	return g.Wait()
}
