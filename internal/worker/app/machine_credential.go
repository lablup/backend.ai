package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workercredential "github.com/lablup/backend.ai/internal/store/worker/credential"
	credentialmachine "github.com/lablup/backend.ai/internal/worker/machines/credential"
)

// credentialMachine is the slot of the Machine of `credentials`.
func credentialMachine() machineSlot { return credentialMachineSlot{} }

type credentialMachineSlot struct{}

func (credentialMachineSlot) table() string { return "credentials" }

func (credentialMachineSlot) entityType() entity.Type { return entity.CredentialKind{}.Type() }

func (credentialMachineSlot) built() bool { return true }

func (credentialMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	store, err := workercredential.New(d.pool)
	if err != nil {
		return err
	}
	m, err := credentialmachine.New(store)
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
