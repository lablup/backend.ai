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

// ScopeRequirement needs the bit in every scope: one scope that does not pass it refuses all,
// and no scope is invalid input.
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

// FieldRequirement reads the field rows of the owners named by the request. It passes when the
// acting user may read every owner, or else when it passes Global, the read of the field rows
// as a whole, which rows that outlive their owner need. A zero Global is no such read. No owner
// is invalid input.
type FieldRequirement struct {
	Owners []SingleRequirement
	Global GlobalOp
}

// SuperadminRequirement needs the role superadmin. It does not read the permission graph: a
// role that holds every bit on the global singleton is still refused. It is the gate of a
// field of an operation that only a superadmin may set.
type SuperadminRequirement struct {
	Op SuperadminOp
}

// MonitorReadRequirement needs the role superadmin or monitor, for a READ. It does not read the
// permission graph: a role that holds every bit on the global singleton is still refused. An
// operation of another permission is rejected.
type MonitorReadRequirement struct {
	Op MonitorReadOp
}

// AnyOfRequirement passes when any option passes, tried in order. An option is a Single,
// Global, Scope, Relation or Superadmin requirement: a refusal of an option moves on to the
// next, and any other error stops. When every option refuses, the error is the refusal of the
// first. Op is the operation of the call, which the audit entry and the error of an invalid
// input name; the audit entry of a write has the shape and the targets of the option that passed, or of the first when none passes. No option is invalid input.
type AnyOfRequirement struct {
	Op      Operation
	Options []Requirement
}

// FieldOwnerRequirement needs the bit on the owner of every field row the request names by id
// alone. The owners are not part of the request: the Writer or Reader implements
// pipeline.FieldOwnerResolver and the pipeline reads the owners in the transaction before the
// gate. A row that does not exist and an owner that is refused are the same InvalidInput for
// a caller that is not a superadmin, so the answer does not tell whether the row exists.
type FieldOwnerRequirement struct {
	Op SingleOp
	// Read is the read of the owner. It is the exception to the answer above: a caller that holds
	// it on every refused owner gets Forbidden, which tells that the row exists. Set it only when
	// that read shows the rows anyway. The zero value is not decided.
	Read SingleOp
}

// FieldOwnerCandidatesRequirement reads the field rows named by id alone whose owner is not
// fixed: a row has several candidate owners. It passes when the acting user may read any one
// candidate, or else when it passes Global, the read of the field rows as a whole. The
// candidates are not part of the request: the Writer or Reader implements
// pipeline.FieldOwnerResolver, and the pipeline reads them in the transaction before the gate.
// A row with no candidate passes through Global only. A caller that passes neither gets
// InvalidInput; one that passes Global gets the NotFound of a row that does not exist.
type FieldOwnerCandidatesRequirement struct {
	Op     SingleOp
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

func (r SuperadminRequirement) Operation() Operation  { return r.Op.Operation }
func (r MonitorReadRequirement) Operation() Operation { return r.Op.Operation }
func (r AnyOfRequirement) Operation() Operation       { return r.Op }
func (r FieldOwnerRequirement) Operation() Operation  { return r.Op.Operation }

// Operation is the read of one candidate, the operation an error of the requirement names.
func (r FieldOwnerCandidatesRequirement) Operation() Operation { return r.Op.Operation }

func (SuperadminRequirement) requirement()           {}
func (MonitorReadRequirement) requirement()          {}
func (AnyOfRequirement) requirement()                {}
func (FieldOwnerRequirement) requirement()           {}
func (FieldOwnerCandidatesRequirement) requirement() {}
func (SingleRequirement) requirement()               {}
func (GlobalRequirement) requirement()               {}
func (ScopeRequirement) requirement()                {}
func (RelationRequirement) requirement()             {}
func (FieldRequirement) requirement()                {}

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
	// BulkFieldOwners: an item is a field row named by its id alone, and its owner needs the
	// bit. The bulk writer or reader implements pipeline.BulkFieldOwnerResolver; Targets is
	// not called. A row that does not exist fails as a refused item does.
	BulkFieldOwners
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
// one scope does not pass.
type ScopeEachRequirement struct {
	Op ScopeOp
}
