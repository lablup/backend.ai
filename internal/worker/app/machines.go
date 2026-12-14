package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/reconcile"
	workerdomain "github.com/lablup/backend.ai/internal/store/worker/domain"
	domainmachine "github.com/lablup/backend.ai/internal/worker/machines/domain"
)

// registerMachines registers on w the Machine of every entity whose table has state and
// desired_state. A test checks reconcile.Worker.Types against the tables.
func registerMachines(w *reconcile.Worker, pool *pgxpool.Pool, opts reconcile.Options) error {
	domains, err := workerdomain.New(pool)
	if err != nil {
		return err
	}
	domain, err := domainmachine.New(domains)
	if err != nil {
		return err
	}
	return reconcile.Register(w, domain, opts)
}
