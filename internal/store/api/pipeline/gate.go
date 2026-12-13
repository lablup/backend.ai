package pipeline

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// decide runs the gate method of the requirement in the transaction of c.
func (c *call) decide(ctx context.Context, req rbac.Requirement) (Granted, error) {
	g := c.env.Gate
	switch r := req.(type) {
	case rbac.SingleRequirement:
		return Granted{}, g.Single(ctx, c.tx, r.Op, r.ID)
	case rbac.GlobalRequirement:
		return Granted{}, g.Global(ctx, c.tx, r.Op)
	case rbac.ScopeRequirement:
		if err := g.Scope(ctx, c.tx, r.Op, r.Scopes); err != nil {
			return Granted{}, err
		}
		return Granted{Scopes: r.Scopes}, nil
	case rbac.RelationRequirement:
		return Granted{}, g.Relation(ctx, c.tx, r.Op, sortedUnique(r.Ends))
	case rbac.FieldRequirement:
		return Granted{}, c.decideField(ctx, r)
	}
	return Granted{}, unknownRequirement(req)
}

// decideField passes when the acting user may read every owner, or else passes the global
// read of the field rows, so the rows of a purged owner, which has no node left, are read
// through the global read only. A user that passes neither gets the same InvalidInput
// whether the owner exists or not.
func (c *call) decideField(ctx context.Context, r rbac.FieldRequirement) error {
	var refused error
	var refusedOp rbac.Operation
	for _, owner := range r.Owners {
		err := c.env.Gate.Single(ctx, c.tx, owner.Op, owner.ID)
		if err == nil {
			continue
		}
		if !errors.Is(err, errcode.Forbidden) {
			return err
		}
		refused, refusedOp = err, owner.Op.Operation
		break
	}
	if refused == nil {
		return nil
	}
	switch gerr := c.env.Gate.Global(ctx, c.tx, r.Global); {
	case gerr == nil:
		return nil
	case !errors.Is(gerr, errcode.Forbidden):
		return gerr
	}
	a, err := userActor(ctx, refusedOp)
	if err != nil {
		return err
	}
	return unresolvable(a.ActedAs, refusedOp, refused)
}

// validate rejects a requirement that names nothing, before the transaction.
func validate(req rbac.Requirement) error {
	switch r := req.(type) {
	case rbac.SingleRequirement, rbac.GlobalRequirement:
		return nil
	case rbac.ScopeRequirement:
		if len(r.Scopes) == 0 {
			return invalidInput(r.Op.Operation, "no scope is named")
		}
		return nil
	case rbac.RelationRequirement:
		if len(r.Ends) == 0 {
			return invalidInput(r.Op.Operation, "no entity is named")
		}
		return nil
	case rbac.FieldRequirement:
		if len(r.Owners) == 0 {
			return invalidInput(r.Operation(), "no entity is named")
		}
		return nil
	}
	return unknownRequirement(req)
}

// auditShape is the action kind of the entry of a write and the entities it names before
// the body runs.
type auditShape struct {
	kind            audit.ActionKind
	targets, scopes []entity.RuntimeID
}

// shapeOf returns the audit shape of a write requirement. A field requirement is a read
// and has none.
func shapeOf(req rbac.Requirement) (auditShape, error) {
	switch r := req.(type) {
	case rbac.SingleRequirement:
		return auditShape{kind: audit.KindSingleEntity, targets: []entity.RuntimeID{r.ID}}, nil
	case rbac.GlobalRequirement:
		return auditShape{kind: audit.KindGlobal}, nil
	case rbac.ScopeRequirement:
		return auditShape{kind: audit.KindScope, scopes: r.Scopes}, nil
	case rbac.RelationRequirement:
		return auditShape{kind: audit.KindRelation, scopes: sortedUnique(r.Ends)}, nil
	case rbac.FieldRequirement:
		return auditShape{}, auditError("a field requirement is a read")
	}
	return auditShape{}, unknownRequirement(req)
}

// itemShape is the audit shape of one item of a bulk write.
func itemShape(kind rbac.BulkKind, targets []entity.RuntimeID) auditShape {
	switch kind {
	case rbac.BulkEntities:
		return auditShape{kind: audit.KindBulk, targets: targets}
	case rbac.BulkRelations:
		return auditShape{kind: audit.KindRelation, scopes: sortedUnique(targets)}
	}
	return auditShape{}
}

// bulkActionKind is the action kind of the entries of a bulk write.
func bulkActionKind(kind rbac.BulkKind) audit.ActionKind {
	switch kind {
	case rbac.BulkEntities:
		return audit.KindBulk
	case rbac.BulkRelations:
		return audit.KindRelation
	}
	return audit.KindBulk
}

// bulkKeys is the entities Gate.Bulk decides for the targets of every item: in item order for
// entities, sorted and each once for relations.
func bulkKeys(kind rbac.BulkKind, targets [][]entity.RuntimeID) []entity.RuntimeID {
	var keys []entity.RuntimeID
	for _, e := range targets {
		keys = append(keys, e...)
	}
	if kind == rbac.BulkRelations {
		return sortedUnique(keys)
	}
	return keys
}

// denied decides the entities with Gate.Bulk and returns the denied ones.
func (c *call) denied(ctx context.Context, op rbac.BulkOp, ids []entity.RuntimeID) (map[entity.RuntimeID]struct{}, error) {
	decision, err := c.env.Gate.Bulk(ctx, c.tx, op, ids)
	if err != nil {
		return nil, err
	}
	denied := make(map[entity.RuntimeID]struct{}, len(decision.Denied))
	for _, id := range decision.Denied {
		denied[id] = struct{}{}
	}
	return denied, nil
}

// anyDenied reports whether one of the targets is denied.
func anyDenied(denied map[entity.RuntimeID]struct{}, targets []entity.RuntimeID) bool {
	for _, e := range targets {
		if _, no := denied[e]; no {
			return true
		}
	}
	return false
}

func unknownRequirement(req rbac.Requirement) error {
	return auditError("unknown requirement of " + string(req.Operation().EntityType))
}
