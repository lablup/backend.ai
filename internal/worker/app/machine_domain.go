package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerdomain "github.com/lablup/backend.ai/internal/store/worker/domain"
	domainmachine "github.com/lablup/backend.ai/internal/worker/machines/domain"
)

// domainMachine is the slot of the Machine of `domains`.
type domainMachine struct{}

func (domainMachine) table() string { return "domains" }

func (domainMachine) entityType() entity.Type { return entity.DomainKind{}.Type() }

func (domainMachine) built() bool { return true }

func (domainMachine) register(w *reconcile.Worker, d machineDeps) error {
	domains, err := workerdomain.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	domain, err := domainmachine.New(domains)
	if err != nil {
		return err
	}
	return reconcile.Register(w, domain, d.opts)
}
