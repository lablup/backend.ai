package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/executionenvironmentapi"
)

// executionEnvironmentResolvers is the part of the Resolver the ExecutionEnvironment resolvers
// read: its Ops field and, in addNodeLoaders, its node loaders.
type executionEnvironmentResolvers struct {
	// ExecutionEnvironments runs the operations of the ExecutionEnvironment.
	ExecutionEnvironments executionenvironmentapi.Ops
}

func (*executionEnvironmentResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[executionEnvironmentTypeName] = dataloadgen.NewLoader(r.executionEnvironmentNodes, opts...)
}

// UseExecutionEnvironments gives the resolver the Ops of the ExecutionEnvironments.
func (r *Resolver) UseExecutionEnvironments(ops executionenvironmentapi.Ops) {
	r.ExecutionEnvironments = ops
}

// executionEnvironmentCredentialNodeType is the GraphQL type name of the credential an execution
// environment refers to.
const executionEnvironmentCredentialNodeType = "Credential"
