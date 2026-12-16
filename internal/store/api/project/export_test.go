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

// NetworkSpecOf exposes the search Spec and the order map of the networks of a project.
func NetworkSpecOf(s *Store) (*search.Spec, search.OrderMap[project.NetworkOrderField]) {
	return s.networks.spec, s.networks.orders
}
