package deploymentstore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.OrderField]) { return s.spec, s.orders }

// ModelSpecOf exposes the search Spec and the order map of the model deployments to the tests.
func ModelSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.OrderField]) {
	return s.modelSpec, s.modelOrders
}

// The rows of the table fill the current revision of a search page.
func TestRowsAreAFiller(*testing.T) {
	var _ standard.Filler[deployment.Deployment] = deploymentRows{}
}

// RevisionSpecOf, TokenSpecOf, RuleSpecOf, GroupSpecOf and ReplicaSpecOf expose the search Spec
// and the order map of the child rows to the tests.
func RevisionSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.RevisionOrder]) {
	return s.revisionSpec, s.revisionOrders
}

func TokenSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.AccessTokenOrder]) {
	return s.tokenSpec, s.tokenOrders
}

func RuleSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.RuleOrder]) {
	return s.ruleSpec, s.ruleOrders
}

// AgentSpecOf exposes the search Spec and the order map of the agents to the tests.
func AgentSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.AgentOrder]) {
	return s.agentSpec, s.agentOrders
}

func GroupSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.GroupOrder]) {
	return s.groupSpec, s.groupOrders
}

func ReplicaSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.ReplicaOrder]) {
	return s.replicaSpec, s.replicaOrders
}

// SessionSpecOf exposes the search Spec and the order map of the sessions the store lists under
// a deployment.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	return s.sessionSpec, s.sessionOrders
}

// DeploymentSessionsCond exposes the condition of the sessions of a deployment.
func DeploymentSessionsCond(id entity.DeploymentID) search.Cond { return deploymentSessionsCond(id) }
