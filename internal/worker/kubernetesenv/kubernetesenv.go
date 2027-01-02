package kubernetesenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// Agents maps the agents of an execution environment to its nodes. The worker store implements it
// (`store/worker/agent`).
type Agents interface {
	NodeName(ctx context.Context, environment entity.ExecutionEnvironmentID, id entity.AgentID) (string, bool, error)
	AgentID(ctx context.Context, environment entity.ExecutionEnvironmentID, node string) (entity.AgentID, bool, error)
}

// Factory builds the Environment of an environment of the kind kubernetes.
type Factory struct {
	// Agents finds the agent of a node and the node of an agent.
	Agents Agents
	// Registries gives the registry credentials a Pod pulls images with. It may be nil.
	Registries kubernetes.RegistryCredentials
}

// Kind is the kind kubernetes.
func (Factory) Kind() executionenvironment.Kind { return executionenvironment.KindKubernetes }

// Build builds the runtime of the environment. It makes no request to the cluster.
func (f Factory) Build(ctx context.Context, reg executionenvironment.Registration) (environment.Environment, error) {
	o, err := f.options(reg)
	if err != nil {
		return nil, err
	}
	rt, err := kubernetes.New(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("build the runtime of the execution environment %s: %w", reg.Name, err)
	}
	return newEnv(rt), nil
}

// options makes the Options of the runtime of the registration.
func (f Factory) options(reg executionenvironment.Registration) (kubernetes.Options, error) {
	if f.Agents == nil {
		return kubernetes.Options{}, errors.New("kubernetes environment: the agent directory is required")
	}
	token, err := tokenOf(reg)
	if err != nil {
		return kubernetes.Options{}, err
	}
	o := kubernetes.Options{
		Token:           staticToken(token),
		EnvironmentName: reg.Name,
		Directory:       directory{agents: f.Agents, environment: reg.ID},
		Registries:      f.Registries,
	}
	if reg.APIAddress != nil {
		o.Address = *reg.APIAddress
	}
	if reg.CABundle != nil {
		o.CAData = []byte(*reg.CABundle)
	}
	if reg.Namespace != nil {
		o.Namespace = *reg.Namespace
	}
	if reg.DataGID != nil {
		o.DataGID = *reg.DataGID
	}
	o.NodePoolLabel = deref(reg.NodeLabelKey)
	applySettings(&o, reg)
	return o, nil
}

// applySettings sets the GPU and Pod settings the row holds. A setting the row leaves empty keeps the default of the runtime.
func applySettings(o *kubernetes.Options, reg executionenvironment.Registration) {
	o.GPUDriver = deref(reg.GPUDriver)
	o.GPUDeviceClass = deref(reg.GPUDeviceClass)
	o.GPUMemoryCapacity = deref(reg.GPUMemoryCapacity)
	o.GPUModelAttribute = deref(reg.GPUModelAttribute)
	o.GPUGenerationAttribute = deref(reg.GPUGenerationAttribute)
	o.GPUUUIDAttribute = deref(reg.GPUUUIDAttribute)
	o.GPUDeviceAttributes = reg.GPUDeviceAttributes
	o.EntrypointImage = deref(reg.EntrypointImage)
	o.KernelServiceAccount = deref(reg.KernelServiceAccount)
	o.VolumePVCPrefix = deref(reg.VolumePVCPrefix)
	o.ClusterDomain = deref(reg.ClusterDomain)
	o.DisablePodGroups = reg.DisablePodGroups
	o.DisableNetworkIsolation = !reg.NetworkIsolation
	o.GatewayNamespace = deref(reg.GatewayNamespace)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// tokenOf reads the token of the credential of the registration.
func tokenOf(reg executionenvironment.Registration) (string, error) {
	c := reg.Credential
	if c == nil {
		return "", fmt.Errorf("the execution environment %s has no credential", reg.Name)
	}
	if c.Kind != executionenvironment.CredentialKindToken {
		return "", fmt.Errorf("the credential of the execution environment %s is of the kind %q, not a token", reg.Name, c.Kind)
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(c.Secret, &body); err != nil || body.Token == "" {
		return "", fmt.Errorf("the credential of the execution environment %s holds no token", reg.Name)
	}
	return body.Token, nil
}

// staticToken is the token source of a token that does not change: a rotated credential builds
// a new Environment.
type staticToken string

func (t staticToken) Token(context.Context) (string, error) { return string(t), nil }

// directory is the AgentDirectory of one environment.
type directory struct {
	agents      Agents
	environment entity.ExecutionEnvironmentID
}

func (d directory) NodeName(ctx context.Context, id entity.AgentID) (string, bool, error) {
	return d.agents.NodeName(ctx, d.environment, id)
}

func (d directory) AgentID(ctx context.Context, node string) (entity.AgentID, bool, error) {
	return d.agents.AgentID(ctx, d.environment, node)
}

// env is the Environment of a Kubernetes runtime.
type env struct {
	rt *kubernetes.Runtime

	mu     sync.Mutex
	closed bool
	groups map[*routine.Group]struct{}
}

func newEnv(rt *kubernetes.Runtime) *env {
	return &env{rt: rt, groups: map[*routine.Group]struct{}{}}
}

func (e *env) Kernels() environment.KernelRuntime   { return e.rt.Kernels() }
func (e *env) Networks() environment.NetworkRuntime { return e.rt.Networks() }

func (e *env) ReplicaGroups() environment.ReplicaGroupRuntime { return e.rt.ReplicaGroups() }

// Capabilities reports that the runtime places the replicas of a replica group, and supports none
// of the others: it runs no replica of several containers and no auto scaling, puts no Pod on the
// host network and purges no image.
func (e *env) Capabilities() executionenvironment.Capabilities {
	return executionenvironment.Capabilities{PlacesReplicas: true}
}

func (e *env) AppAddresses() environment.AppAddressRuntime { return e.rt }

func (e *env) Addresses() environment.AddressRuntime { return e.rt.Addresses() }

func (e *env) GatewayAuths() environment.GatewayAuthRuntime { return e.rt }

func (e *env) Nodes(ctx context.Context) ([]agent.Report, error) { return e.rt.Nodes(ctx) }

func (e *env) LabelNode(ctx context.Context, labels agent.NodeLabels) error {
	return e.rt.LabelNode(ctx, labels)
}

// ApplyCollectorFile implements environment.CollectorRuntime.
func (e *env) ApplyCollectorFile(ctx context.Context, file datasource.CollectorFile) (datasource.CollectorWrite, error) {
	return e.rt.ApplyCollectorFile(ctx, file)
}

// Notify implements environment.ChangeSource.
func (e *env) Notify(changed func(entity.RuntimeID), resynced func()) {
	e.rt.Notify(changed, resynced)
}

// Synced reports whether the cache of the runtime has listed the cluster.
func (e *env) Synced() bool { return e.rt.Synced() }

// Routine is the watch routine that fills the cache the runtime answers Observe from. Close
// stops it.
func (e *env) Routine() routine.Routine { return closable{e: e, r: e.rt.Routine()} }

// Maintenance implements environment.Maintainer. Close stops it.
func (e *env) Maintenance() routine.Routine { return closable{e: e, r: e.rt.Maintenance()} }

// Close stops the routines that run and waits for them, so the informers of the runtime end
// before the environment is replaced. A routine that starts after Close returns at once.
func (e *env) Close() error {
	for g := range e.detach() {
		g.Stop()
		_ = g.Wait()
	}
	return nil
}

// detach marks the environment closed and returns the groups that run.
func (e *env) detach() map[*routine.Group]struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	groups := e.groups
	e.groups = map[*routine.Group]struct{}{}
	return groups
}

// begin starts r in a group, nil when the environment is closed.
func (e *env) begin(ctx context.Context, r routine.Routine) *routine.Group {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	g, _ := routine.NewGroup(ctx)
	g.Go(r)
	e.groups[g] = struct{}{}
	return g
}

func (e *env) end(g *routine.Group) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.groups, g)
}

// closable runs a routine of the runtime in a group that Close stops.
type closable struct {
	e *env
	r routine.Routine
}

func (c closable) Name() string { return c.r.Name() }

func (c closable) Run(ctx context.Context) error {
	g := c.e.begin(ctx, c.r)
	if g == nil {
		return nil
	}
	defer c.e.end(g)
	return g.Wait()
}
