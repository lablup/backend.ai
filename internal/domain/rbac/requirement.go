package rbac

import "github.com/lablup/backend.ai/internal/domain/entity"

// Requirement is what one operation asks the gate: the operation, with its permission bit,
// and the entities it needs the bit on. The implementations below are the only ones.
type Requirement interface {
	Operation() Operation
	requirement()
}

// SingleRequirement needs the bit on one entity.
type SingleRequirement struct {
	Op SingleOp
	ID entity.RuntimeID
}

// GlobalRequirement needs the bit outside the permission graph, on the global singleton of
// the entity type.
type GlobalRequirement struct {
	Op GlobalOp
}

// ScopeRequirement needs the bit in every scope. One refused scope refuses all, and no
// scope is invalid input.
type ScopeRequirement struct {
	Op     ScopeOp
	Scopes []entity.RuntimeID
}

// RelationRequirement needs the bit on every end of the relations. A repeated end counts
// once, and no end is invalid input.
type RelationRequirement struct {
	Op   RelationOp
	Ends []entity.RuntimeID
}

// FieldRequirement reads the dangling field rows of the owners: rows that outlive their
// owner. It passes when the acting user may read every owner, or else when it passes Global,
// the read of the field rows as a whole. No owner is invalid input.
type FieldRequirement struct {
	Owners []SingleRequirement
	Global GlobalOp
}

func (r SingleRequirement) Operation() Operation   { return r.Op.Operation }
func (r GlobalRequirement) Operation() Operation   { return r.Op.Operation }
func (r ScopeRequirement) Operation() Operation    { return r.Op.Operation }
func (r RelationRequirement) Operation() Operation { return r.Op.Operation }

// Operation is the read of the first owner, the operation an error of the requirement names.
func (r FieldRequirement) Operation() Operation {
	if len(r.Owners) == 0 {
		return r.Global.Operation
	}
	return r.Owners[0].Op.Operation
}

func (SingleRequirement) requirement()   {}
func (GlobalRequirement) requirement()   {}
func (ScopeRequirement) requirement()    {}
func (RelationRequirement) requirement() {}
func (FieldRequirement) requirement()    {}

// MembershipRequirement puts users on a project or takes them off. It needs the bit of
// Op for the user entity type in the project; Op of another entity type is invalid input.
// Role is the role a join grants beside the auto_assign roles of the project; a leave
// names none. It is not a Requirement: only pipeline.Join and pipeline.Leave decide it.
type MembershipRequirement struct {
	Op      MembershipOp
	Project entity.ProjectID
	Members []entity.UserID
	Role    *entity.RoleID
}

// Operation returns the operation of the requirement.
func (r MembershipRequirement) Operation() Operation { return r.Op.Operation }

// BulkKind is what one item of a bulk operation names.
type BulkKind int

const (
	// BulkEntities: an item is one entity, which needs the bit.
	BulkEntities BulkKind = iota
	// BulkRelations: an item is a relation, and both of its ends need the bit.
	BulkRelations
)

// BulkRequirement is what a bulk operation asks the gate: the bit on the ends of each item.
// An item with a refused end fails alone.
type BulkRequirement struct {
	Op   BulkOp
	Kind BulkKind
}

// NestedRequirement reads the rows under several parents: the bit on each parent, then on
// the end of each row under the allowed parents. A row whose end is refused is left out.
type NestedRequirement struct {
	Op BulkOp
}

// ScopeEachRequirement reads a list under each of several parents, and each parent is a
// scope: the bit of Op for the entity type of Op in that scope. A parent in which the bit is
// refused is not an error; its list is empty, and the lists of the other parents are read.
// The decision is made for each parent alone, unlike ScopeRequirement, which refuses all when
// one scope is refused.
type ScopeEachRequirement struct {
	Op ScopeOp
}
