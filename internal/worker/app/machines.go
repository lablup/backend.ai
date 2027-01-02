package app

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	"github.com/lablup/backend.ai/internal/worker/environment"
	networkmachine "github.com/lablup/backend.ai/internal/worker/machines/network"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
	sessionmachine "github.com/lablup/backend.ai/internal/worker/machines/session"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
)

// machineSlot is the place of the Machine of one table that has state and desired_state. A
// table with a Machine registers it in register. A moved entity changes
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
	// holder names this server in the leases.
	holder string
	// sessionWait is the wait timeout of the session Machine; zero takes its default.
	sessionWait time.Duration
	// releaseGrace is how long the release of a kernel that ended on its own waits while a log
	// data source is registered; zero is no wait.
	releaseGrace time.Duration
	// networkCreate is the create timeout of the network Machine; zero takes its default.
	networkCreate time.Duration
	// secrets encrypts and decrypts the secret columns: a store with one takes it in its
	// constructor and builds its columns with secretcol.New(secrets, col).
	secrets *secret.Pool
	// metricStore queries the default metric data source for the auto scaling rules.
	metricStore metricpresetservice.MetricStore
	// registry reads the container registries.
	registry registryclient.Client
	// environments runs replica groups on the execution environments that place their replicas;
	// nil when the worker has none.
	environments *environment.Registry
	// storageProxy asks the Storage Proxies for the folders of the vfolder Machine. Nil is the fake
	// one.
	storageProxy vfoldermachine.StorageProxy
	// labels writes the traffic labels of the Pods of the replicas. Nil is a worker with no
	// execution environment.
	labels replicamachine.Labels
	// addresses writes the addresses of the apps of the deployments and the sessions. Nil is a worker with no
	// execution environment, whose ingress frontends stay pending.
	addresses appaddress.Writer
	// kernels and networks are the runtimes of the session and network Machines. Nil leaves
	// the Machine with no Actions.
	kernels  sessionmachine.Runtime
	networks networkmachine.Runtime
	// health reads the health of the kernels of replicas. Nil leaves the replica Machine with no
	// health Action.
	health replicamachine.Health
}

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
		deploymentGroupSlot{},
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
