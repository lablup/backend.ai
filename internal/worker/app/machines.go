package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// machineSlot is the place of the Machine of one table that has state and desired_state. A
// table with a Machine registers it in register; the others are unbuilt. A moved entity changes
// its file (machine_<entity>.go) and no other.
type machineSlot interface {
	// table is the table of the entity.
	table() string
	// entityType is the entity type of its rows.
	entityType() entity.Type
	// built tells whether register registers a Machine.
	built() bool
	// register registers the Machine on w. It is called only when built is true.
	register(w *reconcile.Worker, d machineDeps) error
}

// fieldMachines is implemented by a slot that registers the Machines of fields of its entity
// beside the Machine of its table: the fields have a state but no desired_state, so no table of
// the check names them.
type fieldMachines interface {
	// fieldTypes are the entity types of the fields the slot registers.
	fieldTypes() []entity.Type
}

// machineDeps are the shared objects a slot builds its store and Machine from.
type machineDeps struct {
	pool *pgxpool.Pool
	// wake marks the Machine of another type to run after the commit of a write.
	wake *wakeup.Notifier
	opts reconcile.Options
	// secrets encrypts and decrypts the secret columns: a store with one takes it in its
	// constructor and builds its columns with secretcol.New(secrets, col).
	secrets *secret.Pool
}

// unbuilt is the slot of a table whose Machine does not exist yet.
type unbuilt struct {
	tbl string
	typ entity.Type
}

func (u unbuilt) table() string { return u.tbl }

func (u unbuilt) entityType() entity.Type { return u.typ }

func (unbuilt) built() bool { return false }

func (unbuilt) register(*reconcile.Worker, machineDeps) error { return nil }

// machineSlots returns the slot of every table that has state and desired_state. The list is
// fixed: a moved entity does not add a line here. A test checks it against the tables.
func machineSlots() []machineSlot {
	return []machineSlot{
		domainMachine{},
		artifactRegistryScanMachine(),
		artifactRevisionMachine(),
		containerRegistryMachine(),
		containerRegistryNamespaceScanMachine(),
		containerRegistryNamespaceMachine(),
		credentialMachine(),
		deploymentMachine(),
		imageMachine(),
		networkMachine(),
		sessionMachine(),
		vFolderMachine(),
		projectSlot{},
		userSlot{},
	}
}

// registerMachines registers on w the Machine of every slot that has one.
func registerMachines(w *reconcile.Worker, d machineDeps) error {
	for _, sl := range machineSlots() {
		if !sl.built() {
			continue
		}
		if err := sl.register(w, d); err != nil {
			return err
		}
	}
	return nil
}
