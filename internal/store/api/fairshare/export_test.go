package fairsharestore

import (
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// DomainSpecOf exposes the search Spec and the order map of the domain fair shares to the tests.
func DomainSpecOf(s *Store) (*search.Spec, search.OrderMap[fairshare.OrderField]) {
	k := s.domains.k.(*domainKind)
	return k.spec, k.orders
}

// ProjectSpecOf exposes the search Spec and the order map of the project fair shares to the tests.
func ProjectSpecOf(s *Store) (*search.Spec, search.OrderMap[fairshare.OrderField]) {
	k := s.projects.k.(*projectKind)
	return k.spec, k.orders
}

// UserSpecOf exposes the search Spec and the order map of the user fair shares to the tests.
func UserSpecOf(s *Store) (*search.Spec, search.OrderMap[fairshare.OrderField]) {
	k := s.users.k.(*userKind)
	return k.spec, k.orders
}
