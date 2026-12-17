package usagebucketstore

import (
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec to the tests.
func SpecOf(s *Store) *search.Spec { return s.spec }

// OrderOf returns the order map to the tests.
func OrderOf(s *Store) search.OrderMap[usagebucket.OrderField] { return s.order }
