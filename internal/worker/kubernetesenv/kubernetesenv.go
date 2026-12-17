package kubernetesenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/agent"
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
	if f.Agents == nil {
		return nil, errors.New("kubernetes environment: the agent directory is required")
	}
	token, err := tokenOf(reg)
	if err != nil {
		return nil, err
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
	if reg.NodePoolLabel != nil {
		o.NodePoolLabel, o.NodePoolValue, _ = strings.Cut(*reg.NodePoolLabel, "=")
	}
	rt, err := kubernetes.New(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("build the runtime of the execution environment %s: %w", reg.Name, err)
	}
	return &env{rt: rt}, nil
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
}

func (e *env) Kernels() environment.KernelRuntime   { return e.rt.Kernels() }
func (e *env) Networks() environment.NetworkRuntime { return e.rt.Networks() }

func (e *env) Nodes(ctx context.Context) ([]agent.Report, error) { return e.rt.Nodes(ctx) }

// Routine is the watch routine that fills the cache the runtime answers Observe from.
func (e *env) Routine() routine.Routine { return e.rt.Routine() }

// Close releases nothing: the watch routine ends with the job that runs it and the client holds
// no connection that needs closing.
func (*env) Close() error { return nil }
