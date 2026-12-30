package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/reconcile"
	workeraccesslogin "github.com/lablup/backend.ai/internal/store/worker/accesslogin"
	accessloginjob "github.com/lablup/backend.ai/internal/worker/periodic/accesslogin"
)

// registerAccessLogins registers the routine that deletes the access logins that can no longer be
// used.
func registerAccessLogins(w *reconcile.Worker, pool *pgxpool.Pool, o accessloginjob.Options) error {
	store, err := workeraccesslogin.New(pool)
	if err != nil {
		return err
	}
	job, err := accessloginjob.New(accessloginjob.Deps{Store: store, Clock: reconcile.SystemClock{}}, o)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(accessloginjob.Name, job)
}
