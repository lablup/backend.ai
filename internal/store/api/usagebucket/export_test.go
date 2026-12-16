package usagebucketstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec to the tests.
func SpecOf(s *Store) *search.Spec { return s.spec }

// CreatedAtOrder is the order map without the period_start order, which has no index of its own.
func CreatedAtOrder(s *Store) search.OrderMap[usagebucket.OrderField] {
	m := maps.Clone(s.order)
	delete(m, usagebucket.OrderPeriodStart)
	return m
}
