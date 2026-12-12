// Package implementationapi is the operation behind the implementation list API of BEP-1096:
// for an entity kind, the registered implementations with their names, whether each is built
// in, the JSON Schemas of `settings` and `secret`, the names of the secret fields and the
// query keys. The WebUI builds its input forms from it.
//
// The REST and GraphQL transports call List; the schema sources and the generated code are
// added with the first entity that has implementations. A plugin registry is another Lister.
package implementationapi

import (
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/implementation"
)

// Lister is a registry of one entity kind. implementation.Registry implements it.
type Lister interface {
	Kind() implementation.Kind
	Describe() []implementation.Description
}

// Service lists the implementations of the entity kinds.
type Service struct {
	listers map[implementation.Kind]Lister
}

// New returns the service of the registries, one per entity kind.
func New(listers ...Lister) (*Service, error) {
	m := make(map[implementation.Kind]Lister, len(listers))
	for _, l := range listers {
		if _, dup := m[l.Kind()]; dup {
			return nil, fmt.Errorf("two registries of the entity kind %q", l.Kind())
		}
		m[l.Kind()] = l
	}
	return &Service{listers: m}, nil
}

// Kinds lists the entity kinds that have implementations.
func (s *Service) Kinds() []implementation.Kind {
	out := make([]implementation.Kind, 0, len(s.listers))
	for k := range s.listers {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// List returns the implementations of an entity kind in name order. An unknown kind is not
// found.
func (s *Service) List(kind string) ([]implementation.Description, error) {
	l, ok := s.listers[implementation.Kind(kind)]
	if !ok {
		return nil, errcode.NewSystem(implementation.ErrorDomain, errcode.Read, errcode.NotFound).
			WithMsg(fmt.Sprintf("no implementations of the entity kind %q", kind))
	}
	return l.Describe(), nil
}
