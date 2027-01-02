package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
)

// KernelRuntime is the runtime of the kernels of one execution environment. Every request is
// idempotent and names a kernel by its id. The Kubernetes runtime implements it.
type KernelRuntime interface {
	PrepareKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error)
	CreateKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error)
	// TerminateKernel deletes a kernel that runs or ended on its own. An absent kernel is success.
	TerminateKernel(ctx context.Context, name string) error
	// ReleaseSession deletes what one run of a session left once all its kernels ended. It does not
	// affect a new run of a restarted session.
	ReleaseSession(ctx context.Context, run entity.SessionRun) error
	// Observe returns the report of each kernel of names; a kernel the runtime does not know has
	// the state absent.
	Observe(ctx context.Context, names []string) ([]session.KernelReport, error)
	// ConfirmAbsent reads each kernel of names from the environment itself and not from a
	// cache. A kernel it cannot read before ctx ends is left out; it fails when it read none.
	ConfirmAbsent(ctx context.Context, names []string) ([]session.KernelAbsence, error)
	// ObserveHealth returns the health of each kernel of names that has a health check; a kernel
	// with none, or that the runtime does not know, is left out.
	ObserveHealth(ctx context.Context, names []string) ([]session.KernelHealthReport, error)
	// StartApp starts an app in a running kernel; a running one is success. It returns once the
	// kernel answered, and has a limit of calls apart from the calls above.
	StartApp(ctx context.Context, r session.AppStartRequest) (session.AppReply, error)
	// StopApp stops an app of a running kernel; a stopped one is success. It is StartApp in its
	// limit and errors.
	StopApp(ctx context.Context, t session.AppTarget) (session.AppReply, error)
}

// NetworkRuntime is the runtime of the networks of one execution environment.
type NetworkRuntime interface {
	// Apply creates the network that is absent and makes the objects of one that exists what the
	// request says. Applying the same request again changes nothing.
	Apply(ctx context.Context, r network.Request) (network.Reply, error)
	// Delete deletes the network of the name. An absent one is success.
	Delete(ctx context.Context, name string) error
	// Observe returns the report of each network of names; a network the runtime does not know
	// has the state absent.
	Observe(ctx context.Context, names []string) ([]network.Report, error)
}

// AppAddressRuntime is the runtime of the labels the app addresses select replicas by (BEP-1092).
// Every request is idempotent. The addresses are written through AddressRuntime.
type AppAddressRuntime interface {
	// LabelReplica sets the replica group of a replica and whether it receives requests. An
	// absent kernel is success for a replica that does not receive, and an error to retry for
	// one that does.
	LabelReplica(ctx context.Context, replica appaddress.Replica) (appaddress.Reply, error)
}

// AddressRuntime is the runtime of the app addresses of one execution environment with the
// endpoint and the route apart (BEP-1110). Every request is idempotent.
type AddressRuntime interface {
	// ApplyEndpoint makes the point that reaches a session or a replica group and sets its ports.
	// Adding or removing a port does not change the connection of a port already open.
	ApplyEndpoint(ctx context.Context, e appaddress.Endpoint) (appaddress.Reply, error)
	// DeleteEndpoint deletes the endpoint of the target. An absent one is success.
	DeleteEndpoint(ctx context.Context, t appaddress.EndpointTarget) error
	// ApplyRoute sends one address to endpoints by their weights. It changes no endpoint, and
	// returns an error when an endpoint does not have the port yet.
	ApplyRoute(ctx context.Context, r appaddress.Route) (appaddress.Reply, error)
	// DeleteRoute deletes the route of the key. An absent one is success.
	DeleteRoute(ctx context.Context, route appaddress.RouteKey) error
	// ObserveRoutes returns a report for each route of routes; one the environment does not know
	// is absent. While the Watcher of the environment is not synced, it returns an error.
	ObserveRoutes(ctx context.Context, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error)
}

// GatewayAuthRuntime is the runtime of the authentication of the Gateways of one execution
// environment (BEP-1092). Every request is idempotent. It takes the component token in plain text,
// and no result or error of it shows the token.
type GatewayAuthRuntime interface {
	// ApplyGatewayAuth writes the settings of the Gateway, or replaces them when they differ. With
	// an object of their name that Backend.AI did not make, it writes nothing and rejects.
	ApplyGatewayAuth(ctx context.Context, auth gatewayauth.Auth) (gatewayauth.Reply, error)
	// ObserveGatewayAuth returns whether the Gateway enforces the settings of want, whose Token is
	// not compared, and the hash of the token the cluster sets.
	ObserveGatewayAuth(ctx context.Context, want gatewayauth.Auth) (gatewayauth.Status, error)
	// DeleteGatewayAuth deletes the settings of the Gateway that Backend.AI made and names what
	// another maker has of them. While a route other than those of Deletion.PublicHosts may
	// send through the Gateway, it deletes nothing and names the routes.
	DeleteGatewayAuth(ctx context.Context, deletion gatewayauth.Deletion) (gatewayauth.Removal, error)
}

// ReplicaGroupRuntime runs and keeps the replica groups of deployments in one execution
// environment.
type ReplicaGroupRuntime interface {
	// Apply makes the content the same as spec. It does not change the number of replicas, and a
	// group applied for the first time has 0. An environment that chooses the nodes replaces the
	// replicas in turn with the revision of Target; another one only stores the content. An apply
	// with an unchanged Target does not replace a running replica.
	Apply(ctx context.Context, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error)
	// Scale sets the number directly, or gives a range and rules and leaves it to the
	// environment. It returns an error when Auto is changed to Fixed while the scaling of the
	// environment remains.
	Scale(ctx context.Context, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error)
	// Delete ends the replicas gracefully and removes the group. An absent group is success.
	Delete(ctx context.Context, group replicagroup.ReplicaGroupID) error
	// Observe returns a report for each group of groups; one the environment does not know has
	// Absent set. While the Watcher of the environment is not synced, it returns an error and
	// never answers absent.
	Observe(ctx context.Context, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error)
	// ConfirmAbsentReplicas returns the ids of the replicas of ids the group does not have, read
	// from the environment itself and not from a cache.
	ConfirmAbsentReplicas(ctx context.Context, group replicagroup.ReplicaGroupID, ids []string) ([]string, error)
	// ConfirmAbsentGroup reports whether the environment has nothing of the group, neither the
	// group nor a replica, read from the environment itself and not from a cache.
	ConfirmAbsentGroup(ctx context.Context, group replicagroup.ReplicaGroupID) (bool, error)
}

// Environment is the runtime of one execution environment: the runtimes of its kernels, of its
// replica groups, of its networks, of its app addresses and of its Gateway authentication, and
// the nodes it has.
type Environment interface {
	// Capabilities is what the environment can do.
	Capabilities() executionenvironment.Capabilities
	// Kernels is the runtime of the kernels.
	Kernels() KernelRuntime
	// ReplicaGroups is the runtime of the replica groups.
	ReplicaGroups() ReplicaGroupRuntime
	// Networks is the runtime of the networks.
	Networks() NetworkRuntime
	// AppAddresses is the runtime of the labels of the replicas.
	AppAddresses() AppAddressRuntime
	// Addresses is the runtime of the app addresses with the endpoint and the route apart.
	Addresses() AddressRuntime
	// GatewayAuths is the runtime of the authentication of its Gateways.
	GatewayAuths() GatewayAuthRuntime
	// Nodes returns what the environment knows of its nodes now, a report for each. The name of
	// a report is `executionenvironment.ClusterAgentName` of the environment and the node. The
	// reports name no resource group: the row of the resource group decides it.
	Nodes(ctx context.Context) ([]agent.Report, error)
	// LabelNode marks the node of the agent with the ids of the agent and of its resource group,
	// so that what is collected from the node can be told by them, and with whether the agent
	// takes new work, so that no new replica is placed on the node of one that does not. It
	// writes nothing when the node is marked so already.
	LabelNode(ctx context.Context, labels agent.NodeLabels) error
	// Close releases what the runtime holds, such as its watches and connections. The registry
	// calls it when the environment is replaced or removed, and no call is made on the runtime
	// afterwards.
	Close() error
}

// CollectorRuntime is implemented by an Environment whose cluster has a Collector that reads its
// config files from Secrets, such as the Kubernetes runtime.
type CollectorRuntime interface {
	// ApplyCollectorFile writes the content to the key of the Secret when it differs, and the hash
	// of the content to an annotation of the Pod template of the DaemonSet, which restarts its
	// Pods. It creates neither: a cluster without them, or one the worker may not write, is
	// CollectorWrite.Unavailable.
	ApplyCollectorFile(ctx context.Context, file datasource.CollectorFile) (datasource.CollectorWrite, error)
}

// Watcher is implemented by an Environment that keeps a cache a routine fills, such as the
// Kubernetes runtime. Every server runs the routine (Watches), for as long as the environment
// stays registered.
type Watcher interface {
	// Routine returns the routine that fills the cache. It only reads the environment. It
	// returns when its context ends and may run again afterwards.
	Routine() routine.Routine
	// Synced reports whether the cache has been filled, so that the environment can answer. Until
	// then the router leaves the kernels and networks of the environment out of an Observe, and
	// the node report waits.
	Synced() bool
}

// Maintainer is implemented by an Environment that keeps objects of its own there, such as the
// Kubernetes runtime. The server that holds the lease of the environment runs the routine next to
// the node report, for as long as it holds the lease and the environment stays registered.
type Maintainer interface {
	// Maintenance returns the routine that writes those objects. It returns when its context
	// ends and may run again afterwards.
	Maintenance() routine.Routine
}

// Factory builds the Environment of the registered environments of one kind. The Kubernetes
// factory of `internal/runtime/kubernetes` and the fake one implement it.
type Factory interface {
	// Kind is the kind of environment the factory builds.
	Kind() executionenvironment.Kind
	// Build builds the Environment of a registered environment. It makes no call that waits for
	// the cluster. The registry drops the credential material of the registration after Build,
	// so the Environment keeps what it needs.
	Build(ctx context.Context, reg executionenvironment.Registration) (Environment, error)
}

// Options tunes the Registry.
type Options struct {
	// Concurrency is the number of calls one environment takes at the same time.
	Concurrency int
	// UnsyncedWarnAfter is how long an environment may stay unsynced before an Observe that
	// leaves its kernels out logs a warning, as when the cluster does not answer. Zero turns the
	// warning off.
	UnsyncedWarnAfter time.Duration
	// ConfirmTimeout is how long a router waits for the reads that confirm an absence, so that
	// an environment that does not answer holds up no other. Zero sets no limit.
	ConfirmTimeout time.Duration
}

// Validate checks the options.
func (o Options) Validate() error {
	if o.Concurrency <= 0 {
		return fmt.Errorf("environment concurrency must be positive: %d", o.Concurrency)
	}
	if o.UnsyncedWarnAfter < 0 {
		return fmt.Errorf("environment unsynced warning time must not be negative: %s", o.UnsyncedWarnAfter)
	}
	if o.ConfirmTimeout < 0 {
		return fmt.Errorf("environment confirm timeout must not be negative: %s", o.ConfirmTimeout)
	}
	return nil
}

// entry is a runtime built from a registration.
type entry struct {
	reg executionenvironment.Registration
	// env is nil for a placeholder: a registered environment that is unavailable or failed to
	// build, kept so that the router knows it exists. It answers nothing.
	env Environment
	// unbuilt is the reason a placeholder has no runtime.
	unbuilt string
	// recorded is set once the capabilities of env are recorded.
	recorded atomic.Bool
	slots    chan struct{}
	// unsyncedSince is the time of the first Observe that found the environment not synced, in
	// Unix nanoseconds, zero while it is synced.
	unsyncedSince atomic.Int64
	// warnedAt is the time of the last unsynced warning, in Unix nanoseconds.
	warnedAt atomic.Int64
}

// built reports whether the entry has a runtime.
func (e *entry) built() bool { return e.env != nil }

// label names the environment in a log and an error.
func (e *entry) label() string {
	if e.reg.Name == "" {
		return "default"
	}
	return e.reg.Name
}

// Registry holds the Environment of every registered execution environment and the default
// one. Build it with NewRegistry and keep it up to date with Sync.
type Registry struct {
	opts      Options
	factories map[executionenvironment.Kind]Factory
	def       *entry

	mu      sync.RWMutex
	entries map[entity.ExecutionEnvironmentID]*entry
	// loaded is set by the first Sync, which follows the first successful read of the registered
	// environments. Until then the registry does not know what is built, so it answers nothing.
	loaded atomic.Bool
	// read is closed once loaded is set.
	read chan struct{}
}

// Loaded reports whether the registered environments were read at least once.
func (r *Registry) Loaded() bool { return r.loaded.Load() }

// ErrNotLoaded is the error of a call made before the registered environments were read for the
// first time. The call is retried; nothing is read as absent or deleted.
var ErrNotLoaded = errors.New("the registered execution environments are not loaded yet")

// NewRegistry returns a Registry with no registered environment. def is the Environment of a
// request that names none; the registry does not close it. It may be nil: a worker with no
// default environment leaves such a request to fail with an error to retry, and out of Observe.
func NewRegistry(opts Options, def Environment, factories ...Factory) (*Registry, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	byKind := make(map[executionenvironment.Kind]Factory, len(factories))
	for _, f := range factories {
		if _, ok := byKind[f.Kind()]; ok {
			return nil, fmt.Errorf("environment registry: two factories build the kind %q", f.Kind())
		}
		byKind[f.Kind()] = f
	}
	r := &Registry{read: make(chan struct{}), opts: opts, factories: byKind, entries: map[entity.ExecutionEnvironmentID]*entry{}}
	if def != nil {
		r.def = newEntry(opts, executionenvironment.Registration{}, def)
	}
	return r, nil
}

func placeholder(o Options, reg executionenvironment.Registration, reason string) *entry {
	reg.Credential = nil
	return &entry{reg: reg, unbuilt: reason, slots: make(chan struct{}, o.Concurrency)}
}

func newEntry(o Options, reg executionenvironment.Registration, env Environment) *entry {
	return &entry{reg: reg, env: env, slots: make(chan struct{}, o.Concurrency)}
}

// unchanged reports whether the environment was built from the registration as it is now: the
// row and the credential have not been updated since and the same resource group belongs to it,
// which is read from the row of the group.
func (e *entry) unchanged(reg executionenvironment.Registration) bool {
	return e.reg.UpdatedAt.Equal(reg.UpdatedAt) && e.reg.CredentialUpdatedAt.Equal(reg.CredentialUpdatedAt) &&
		sameGroup(e.reg.ClusterGroupID, reg.ClusterGroupID)
}

func sameGroup(a, b *entity.ResourceGroupID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Sync makes the registry hold the environments of regs: it builds the runtime of one that is
// new, whose row or credential changed since it was built (`updated_at`) or whose resource group
// changed, and drops one that is
// not listed. Only the removal of the row from the database closes a runtime, and one that a new
// build replaces. An environment that cannot be loaded or built keeps the runtime it has, with
// the others built, and the error names it; one with no runtime is kept as a placeholder that
// answers nothing, so that the network router knows it exists. The registry keeps no credential
// material.
func (r *Registry) Sync(ctx context.Context, regs []executionenvironment.Registration) error {
	var errs []error
	next := make(map[entity.ExecutionEnvironmentID]*entry, len(regs))
	current := r.snapshot()
	for _, reg := range regs {
		cur, found := current[reg.ID]
		built := found && cur.built()
		keep := func(failure error) {
			next[reg.ID] = cur
			if !built {
				next[reg.ID] = placeholder(r.opts, reg, failure.Error())
			}
			errs = append(errs, fmt.Errorf("execution environment %s: %w", reg.Name, failure))
		}
		if built && cur.unchanged(reg) {
			next[reg.ID] = cur
			continue
		}
		if reg.Unavailable != "" {
			keep(errors.New(reg.Unavailable))
			continue
		}
		f, ok := r.factories[reg.Kind]
		if !ok {
			keep(fmt.Errorf("no factory builds the kind %q", reg.Kind))
			continue
		}
		env, err := f.Build(ctx, reg)
		reg.Credential = nil
		if err != nil {
			keep(err)
			continue
		}
		next[reg.ID] = newEntry(r.opts, reg, env)
	}
	r.replace(next)
	if r.loaded.CompareAndSwap(false, true) {
		close(r.read)
	}
	for id, old := range current {
		if now, ok := next[id]; !ok || now != old {
			old.shutdown(ctx)
		}
	}
	return errors.Join(errs...)
}

// Close closes the runtime of every registered environment and forgets them.
func (r *Registry) Close(ctx context.Context) {
	old := r.snapshot()
	r.replace(map[entity.ExecutionEnvironmentID]*entry{})
	for _, e := range old {
		e.shutdown(ctx)
	}
}

// shutdown closes the runtime of the entry.
func (e *entry) shutdown(ctx context.Context) {
	if !e.built() {
		return
	}
	defer func() {
		if err := e.env.Close(); err != nil {
			slog.WarnContext(ctx, "close the execution environment failed", "environment", e.reg.Name, "error", err)
		}
	}()
}

func (r *Registry) snapshot() map[entity.ExecutionEnvironmentID]*entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.entries
}

func (r *Registry) replace(next map[entity.ExecutionEnvironmentID]*entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = next
}

// IDs returns the ids of the registered environments in order.
func (r *Registry) IDs() []entity.ExecutionEnvironmentID {
	entries := r.snapshot()
	out := make([]entity.ExecutionEnvironmentID, 0, len(entries))
	for id, e := range entries {
		if e.built() {
			out = append(out, id)
		}
	}
	sortIDs(out)
	return out
}

func sortIDs(ids []entity.ExecutionEnvironmentID) {
	slices.SortFunc(ids, func(a, b entity.ExecutionEnvironmentID) int { return strings.Compare(a.String(), b.String()) })
}

// Registered is a registered environment and the Environment built from it.
type Registered struct {
	Registration executionenvironment.Registration
	Env          Environment
}

// Lookup returns the registered environment, and false when it is not registered.
func (r *Registry) Lookup(id entity.ExecutionEnvironmentID) (Registered, bool) {
	e, ok := r.snapshot()[id]
	if !ok || !e.built() {
		return Registered{}, false
	}
	return Registered{Registration: e.reg, Env: e.env}, true
}

// ErrNoDefault is the error of a request that names no environment in a worker with no default
// one. It is retried: the environment is known once a kernel has an agent that an environment
// reported, or the worker has a default.
var ErrNoDefault = errors.New("no default execution environment is configured in this worker")

// all returns the registered environments, the unbuilt ones included, in the order of their names, and the default runtime last.
func (r *Registry) all() []*entry {
	entries := r.snapshot()
	out := make([]*entry, 0, len(entries)+1)
	for _, e := range entries {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b *entry) int { return strings.Compare(a.reg.Name, b.reg.Name) })
	if r.def != nil {
		out = append(out, r.def)
	}
	return out
}

// answers reports whether the environment can answer an Observe: it is not a Watcher, or its
// cache is filled. It logs a warning once the environment has stayed unsynced longer than
// Options.UnsyncedWarnAfter.
func (r *Registry) answers(ctx context.Context, e *entry) bool {
	if !e.built() {
		return false
	}
	if synced(e.env) {
		e.unsyncedSince.Store(0)
		return true
	}
	now := time.Now().UnixNano()
	if !e.unsyncedSince.CompareAndSwap(0, now) {
		since := time.Duration(now - e.unsyncedSince.Load())
		last := e.warnedAt.Load()
		if r.opts.UnsyncedWarnAfter > 0 && since > r.opts.UnsyncedWarnAfter &&
			time.Duration(now-last) >= r.opts.UnsyncedWarnAfter && e.warnedAt.CompareAndSwap(last, now) {
			slog.WarnContext(ctx, "the execution environment has stayed unsynced; its kernels and networks are left out of the observation (check that this worker can list and watch the cluster)",
				"environment", e.label(), "unsynced_for", since.Round(time.Second))
		}
	}
	return false
}

// target returns the entry a request names, the default one for nil. An environment that is not
// registered, or not built yet, is an error to retry.
func (r *Registry) target(id *entity.ExecutionEnvironmentID) (*entry, error) {
	if !r.loaded.Load() {
		return nil, ErrNotLoaded
	}
	if id == nil {
		if r.def == nil {
			return nil, ErrNoDefault
		}
		return r.def, nil
	}
	e, ok := r.snapshot()[*id]
	if !ok {
		return nil, fmt.Errorf("the execution environment %s is not registered in this worker", id)
	}
	if !e.built() {
		return nil, fmt.Errorf("the execution environment %s is not built: %s", id, e.unbuilt)
	}
	return e, nil
}

// do runs call once the environment has a free slot. It waits for the slot until ctx ends.
func (e *entry) do(ctx context.Context, call func() error) error {
	select {
	case e.slots <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("wait for a call slot of the execution environment: %w", ctx.Err())
	}
	defer func() { <-e.slots }()
	return call()
}

// confirming is the context of the reads that confirm an absence, ended after
// Options.ConfirmTimeout.
func (r *Registry) confirming(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.opts.ConfirmTimeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, r.opts.ConfirmTimeout)
}
