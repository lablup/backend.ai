package deploymentstore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.OrderField]) { return s.spec, s.orders }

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

func GroupSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.GroupOrder]) {
	return s.groupSpec, s.groupOrders
}

func ReplicaSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.ReplicaOrder]) {
	return s.replicaSpec, s.replicaOrders
}
