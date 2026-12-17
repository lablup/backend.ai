package projectstore

import (
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[project.OrderField]) { return s.spec, s.orders }

// DeploymentSpecOf exposes the search Spec and the order map of the deployments of a project.
func DeploymentSpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.OrderField]) {
	return s.deployments.spec, s.deployments.orders
}

// FilterCond exposes the condition of a project filter to the tests.
func FilterCond(f project.Filter) search.Cond { return (&Store{}).filterCond(f) }

// DeploymentCond exposes the condition of a filter of the deployments of a project.
func DeploymentCond(f deployment.Filter) search.Cond { return deploymentCond(f) }

// UsersOfScopeCond exposes the condition that lists the users of the projects in scope.
func UsersOfScopeCond(scope search.Cond) search.Cond {
	return search.Reach(usersOfScope(scope), search.Cond{})
}
