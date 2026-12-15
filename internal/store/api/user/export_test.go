package userstore

import (
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// HashWithSalt exposes the hash of a fixed salt to the tests.
func HashWithSalt(plain string, salt []byte) (string, error) { return hashWithSalt(plain, salt) }

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[user.OrderField]) { return s.spec, s.orders }
