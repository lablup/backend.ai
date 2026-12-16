package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
	workernotification "github.com/lablup/backend.ai/internal/store/worker/notification"
	workerretention "github.com/lablup/backend.ai/internal/store/worker/retention"
	notificationjob "github.com/lablup/backend.ai/internal/worker/notification"
	retentionjob "github.com/lablup/backend.ai/internal/worker/retention"
)

// jobDeps are the shared objects and the options the periodic jobs are built from.
type jobDeps struct {
	pool         *pgxpool.Pool
	secrets      *secret.Pool
	retention    retentionjob.Options
	notification notificationjob.Options
}

// registerJobs registers on w the periodic jobs that have no Machine. Each runs on the server
// that holds the lease of its name.
func registerJobs(w *reconcile.Worker, d jobDeps) error {
	clock := reconcile.SystemClock{}
	retentionStore, err := workerretention.New(d.pool)
	if err != nil {
		return err
	}
	retention, err := retentionjob.New(retentionStore, d.retention, clock)
	if err != nil {
		return err
	}
	if err := w.RegisterRoutine(retentionjob.Name, retention); err != nil {
		return err
	}
	notificationStore, err := workernotification.New(d.pool, d.secrets)
	if err != nil {
		return err
	}
	notification, err := notificationjob.New(notificationjob.Deps{
		Store: notificationStore, Sender: notificationservice.NewRouter(notificationservice.NewWebhook(nil), notificationservice.NewEmail(notificationservice.EmailOptions{})), Renderer: notificationdispatch.NewRenderer(), Clock: clock,
	}, d.notification)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(notificationjob.Name, notification)
}
