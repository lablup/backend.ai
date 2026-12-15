package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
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
	register(w *reconcile.Worker, pool *pgxpool.Pool, opts reconcile.Options) error
}

// unbuilt is the slot of a table whose Machine does not exist yet.
type unbuilt struct {
	tbl string
	typ entity.Type
}

func (u unbuilt) table() string { return u.tbl }

func (u unbuilt) entityType() entity.Type { return u.typ }

func (unbuilt) built() bool { return false }

func (unbuilt) register(*reconcile.Worker, *pgxpool.Pool, reconcile.Options) error { return nil }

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
		projectMachine(),
		userMachine(),
	}
}

// registerMachines registers on w the Machine of every slot that has one.
func registerMachines(w *reconcile.Worker, pool *pgxpool.Pool, opts reconcile.Options) error {
	for _, sl := range machineSlots() {
		if !sl.built() {
			continue
		}
		if err := sl.register(w, pool, opts); err != nil {
			return err
		}
	}
	return nil
}
