package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// sessionMachine is the slot of the Machine of `sessions`. It registers the Machine of the
// session and the one of its kernels, which have no Actions until a runtime is configured.
func sessionMachine() machineSlot { return sessionMachineSlot{} }

type sessionMachineSlot struct{}

func (sessionMachineSlot) table() string { return "sessions" }

func (sessionMachineSlot) entityType() entity.Type { return entity.SessionKind{}.Type() }

func (sessionMachineSlot) built() bool { return true }

func (sessionMachineSlot) fieldTypes() []entity.Type {
	return []entity.Type{entity.KernelKind{}.FieldType()}
}

func (sessionMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	sessions, err := workersession.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	ses, err := sessionmachine.New(sessions, sessionmachine.Options{WaitTimeout: d.sessionWait})
	if err != nil {
		return err
	}
	if err := reconcile.Register(w, ses, d.opts); err != nil {
		return err
	}
	ker, err := sessionmachine.NewKernel(sessions)
	if err != nil {
		return err
	}
	return reconcile.Register(w, ker, d.opts)
}
