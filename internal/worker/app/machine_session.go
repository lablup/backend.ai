package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
)

// sessionMachine is the slot of the Machine of `sessions`. It registers the Machine of the
// session and the one of its kernels, which have no Actions without a runtime
// (`machineDeps.kernels`).
func sessionMachine() machineSlot { return sessionMachineSlot{} }

type sessionMachineSlot struct{}

func (sessionMachineSlot) table() string { return "sessions" }

func (sessionMachineSlot) entityType() entity.Type { return entity.SessionKind{}.Type() }

func (sessionMachineSlot) built() bool { return true }

func (sessionMachineSlot) fieldTypes() []entity.Type {
	return []entity.Type{entity.KernelKind{}.FieldType()}
}

func (sessionMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	sessions, err := workersession.New(d.pool, d.wake, d.secrets, workersession.Options{ReleaseGrace: d.releaseGrace})
	if err != nil {
		return err
	}
	var actions sessionmachine.ActionSet
	if d.kernels != nil {
		if actions, err = sessionmachine.Actions(sessions, d.kernels); err != nil {
			return err
		}
	}
	if d.addresses != nil {
		writes, err := sessionmachine.AddressActions(sessions, d.addresses)
		if err != nil {
			return err
		}
		actions.Sessions = append(actions.Sessions, writes...)
	}
	ses, err := sessionmachine.New(sessions, sessionmachine.Options{WaitTimeout: d.sessionWait}, actions.Sessions...)
	if err != nil {
		return err
	}
	if err := reconcile.Register(w, ses, d.opts); err != nil {
		return err
	}
	ker, err := sessionmachine.NewKernel(sessions, actions.Kernels...)
	if err != nil {
		return err
	}
	return reconcile.Register(w, ker, d.opts)
}
