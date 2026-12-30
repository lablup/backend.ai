package ingressgatewaygroup

import "github.com/lablup/backend.ai/internal/domain/entity"

// Scope is the domain or project whose allowed ingress gateway groups are searched. Make it with
// DomainScope or ProjectScope.
type Scope struct {
	id entity.RuntimeID
}

// Runtime returns the scope as an entity id.
func (s Scope) Runtime() entity.RuntimeID { return s.id }

// DomainScope is the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{id: id.Runtime()} }

// ProjectScope is the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{id: id.Runtime()} }
