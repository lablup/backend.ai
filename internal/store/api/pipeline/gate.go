package pipeline

import (
	"context"
	"errors"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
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
		if len(r.Also) > 0 {
			return c.decideEither(ctx, r)
		}
		if err := g.Scope(ctx, c.tx, r.Op, r.Scopes); err != nil {
			return Granted{}, err
		}
		return Granted{Scopes: r.Scopes}, nil
	case rbac.RelationRequirement:
		return Granted{}, g.Relation(ctx, c.tx, r.Op, sortedUnique(r.Ends))
	case rbac.FieldRequirement:
		return Granted{}, c.decideField(ctx, r)
	case rbac.SuperadminRequirement:
		return Granted{}, g.Superadmin(ctx, r.Op)
	case rbac.AnyOfRequirement:
		return c.decideAnyOf(ctx, r)
	case rbac.FieldOwnerRequirement:
		return Granted{}, c.decideFieldOwner(ctx, r)
	case rbac.FieldOwnerCandidatesRequirement:
		return Granted{}, c.decideFieldOwnerCandidates(ctx, r)
	}
	return Granted{}, unknownRequirement(req)
}

// decideEither passes when every scope is passed by one of the operations of r.
func (c *call) decideEither(ctx context.Context, r rbac.ScopeRequirement) (Granted, error) {
	granted, err := c.scopesHeld(ctx, append([]rbac.ScopeOp{r.Op}, r.Also...), r.Scopes)
	if err != nil {
		return Granted{}, err
	}
	for _, scope := range r.Scopes {
		if !slices.Contains(granted.Scopes, scope) {
			return Granted{}, forbidden(r.Op.Operation)
		}
	}
	return granted, nil
}

// scopesHeld decides each operation in each scope on its own. Scopes of the answer are the
// scopes any operation passed, in input order.
func (c *call) scopesHeld(ctx context.Context, ops []rbac.ScopeOp, scopes []entity.RuntimeID) (Granted, error) {
	out := Granted{Held: make(map[entity.Type][]entity.RuntimeID, len(ops))}
	for _, op := range ops {
		decision, err := c.env.Gate.ScopeEach(ctx, c.tx, op, scopes)
		if err != nil {
			return Granted{}, err
		}
		out.Held[op.EntityType] = decision.Allowed
	}
	for _, scope := range scopes {
		for _, held := range out.Held {
			if slices.Contains(held, scope) {
				out.Scopes = append(out.Scopes, scope)
				break
			}
		}
	}
	return out, nil
}

// decideAnyOf passes with the first option that passes. A refusal moves on to the next option
// and any other error stops; when every option refuses, the refusal of the first is returned.
func (c *call) decideAnyOf(ctx context.Context, r rbac.AnyOfRequirement) (Granted, error) {
	var first error
	for _, option := range r.Options {
		granted, err := c.decide(ctx, option)
		if err == nil {
			if !c.reference {
				c.adopt(option)
			}
			return granted, nil
		}
		if !errors.Is(err, errcode.Forbidden) {
			return Granted{}, err
		}
		if first == nil {
			first = err
		}
	}
	return Granted{}, first
}

// adopt makes the audit shape of the entry the one of the option that passed. When no option
// passes the shape stays the one of the first. A reference never adopts.
func (c *call) adopt(option rbac.Requirement) {
	shape, err := shapeOf(option)
	if err != nil {
		return
	}
	c.kind, c.run.kind, c.targets, c.scopes = shape.kind, shape.kind, shape.targets, shape.scopes
}

// decideFieldOwner reads the owners of the field rows and decides the bit on all of them with
// Gate.Bulk. A row that does not exist and a refused owner are the same InvalidInput, except
// for a superadmin, who gets the miss as it is, and for a caller that holds r.Read on the refused
// owners, who gets Forbidden. The audit entry of a write names the owners.
func (c *call) decideFieldOwner(ctx context.Context, r rbac.FieldOwnerRequirement) error {
	op := r.Op.Operation
	if c.owners == nil {
		return auditError("the " + string(op.EntityType) + " operation does not resolve the owners of its field rows")
	}
	a, err := userActor(ctx, op)
	if err != nil {
		return err
	}
	owners, err := c.owners.FieldOwners(ctx, c.tx)
	if err != nil {
		return unresolvable(a.ActedAs, op, err)
	}
	if len(owners) == 0 {
		return invalidInput(op, "no entity is named")
	}
	c.targets = slices.Clone(owners)
	decision, err := c.env.Gate.Bulk(ctx, c.tx, rbac.BulkOp(r.Op), owners)
	if err != nil {
		return err
	}
	if len(decision.Denied) == 0 {
		return nil
	}
	if r.Read != (rbac.SingleOp{}) {
		readable, err := c.env.Gate.Bulk(ctx, c.tx, rbac.BulkOp(r.Read), decision.Denied)
		if err != nil {
			return err
		}
		if len(readable.Denied) == 0 {
			return forbidden(op)
		}
	}
	return refusal{unresolvable(a.ActedAs, op, forbidden(op))}
}

// decideFieldOwnerCandidates reads the candidate owners of the field rows and passes when the
// bit is held on any one of them (Gate.Bulk with one allowed id), or else when the global read
// passes. A refusal and a missing row are the same InvalidInput, except for a caller that
// passes the global read, who gets the miss as it is.
func (c *call) decideFieldOwnerCandidates(ctx context.Context, r rbac.FieldOwnerCandidatesRequirement) error {
	op := r.Op.Operation
	if c.owners == nil {
		return auditError("the " + string(op.EntityType) + " operation does not resolve the owner candidates of its field rows")
	}
	a, err := userActor(ctx, op)
	if err != nil {
		return err
	}
	candidates, err := c.owners.FieldOwners(ctx, c.tx)
	switch {
	case err == nil:
		if len(candidates) > 0 {
			decision, derr := c.env.Gate.Bulk(ctx, c.tx, rbac.BulkOp(r.Op), candidates)
			if derr != nil {
				return derr
			}
			if len(decision.Allowed) > 0 {
				return nil
			}
		}
		err = forbidden(op)
	case !errors.Is(err, errcode.NotFound):
		return err
	}
	switch gerr := c.env.Gate.Global(ctx, c.tx, r.Global); {
	case gerr == nil:
		if errors.Is(err, errcode.NotFound) {
			return err
		}
		return nil
	case !errors.Is(gerr, errcode.Forbidden):
		return gerr
	}
	return unresolvable(a.ActedAs, op, err)
}

// refusal is an error that answers as the error it wraps but is recorded as a refusal: the
// answer of a refused owner is the one of a missing row, and the audit entry still says it was
// refused.
type refusal struct{ error }

func (r refusal) Unwrap() error { return r.error }

// decideField passes when the acting user may read every owner, or else passes the global
// read of the field rows, so the rows of a purged owner, which has no node left, are read
// through the global read only. A zero Global is not decided. A user that does not pass gets the
// same InvalidInput whether the owner exists or not.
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
	if r.Global != (rbac.GlobalOp{}) {
		switch gerr := c.env.Gate.Global(ctx, c.tx, r.Global); {
		case gerr == nil:
			return nil
		case !errors.Is(gerr, errcode.Forbidden):
			return gerr
		}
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
	case rbac.SuperadminRequirement, rbac.FieldOwnerRequirement, rbac.FieldOwnerCandidatesRequirement:
		return nil
	case rbac.AnyOfRequirement:
		if len(r.Options) == 0 {
			return invalidInput(r.Op, "no requirement is named")
		}
		for _, option := range r.Options {
			switch option.(type) {
			case rbac.FieldRequirement, rbac.FieldOwnerRequirement, rbac.FieldOwnerCandidatesRequirement, rbac.AnyOfRequirement:
				return auditError("an option of an any-of requirement is not a field or any-of requirement")
			}
			if err := validate(option); err != nil {
				return err
			}
		}
		return nil
	}
	return unknownRequirement(req)
}

// validateReferences rejects a reference that the pipeline cannot decide beside the main
// requirement.
func validateReferences(refs []rbac.Requirement) error {
	for _, ref := range refs {
		switch ref.(type) {
		case rbac.FieldRequirement, rbac.FieldOwnerRequirement, rbac.FieldOwnerCandidatesRequirement:
			return auditError("a reference is not a field requirement")
		}
		if err := validate(ref); err != nil {
			return err
		}
	}
	return nil
}

// auditShape is the action kind of the entry of a write and the entities it names before
// the body runs.
type auditShape struct {
	kind            audit.ActionKind
	targets, scopes []entity.RuntimeID
}

// shapeOf returns the audit shape of a write requirement. A field requirement is a read
// and has none. A field owner requirement names its owners once the gate read them, and an
// any-of requirement takes the shape of its first option.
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
	case rbac.FieldRequirement, rbac.FieldOwnerCandidatesRequirement:
		return auditShape{}, auditError("a field requirement is a read")
	case rbac.SuperadminRequirement:
		return auditShape{kind: audit.KindGlobal}, nil
	case rbac.FieldOwnerRequirement:
		return auditShape{kind: audit.KindSingleEntity}, nil
	case rbac.AnyOfRequirement:
		if len(r.Options) == 0 {
			return auditShape{}, nil
		}
		return shapeOf(r.Options[0])
	}
	return auditShape{}, unknownRequirement(req)
}

// itemShape is the audit shape of one item of a bulk write.
func itemShape(kind rbac.BulkKind, targets []entity.RuntimeID) auditShape {
	switch kind {
	case rbac.BulkEntities:
		return auditShape{kind: audit.KindBulk, targets: targets}
	case rbac.BulkFieldOwners:
		// A row that does not exist has no owner to name.
		return auditShape{kind: audit.KindBulk, targets: slices.DeleteFunc(slices.Clone(targets), func(e entity.RuntimeID) bool { return e == entity.RuntimeID{} })}
	case rbac.BulkRelations:
		return auditShape{kind: audit.KindRelation, scopes: sortedUnique(targets)}
	}
	return auditShape{}
}

// bulkActionKind is the action kind of the entries of a bulk write.
func bulkActionKind(kind rbac.BulkKind) audit.ActionKind {
	switch kind {
	case rbac.BulkEntities, rbac.BulkFieldOwners:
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
// The zero entity.RuntimeID names a row that does not exist: it is not given to the gate and
// is denied, except for a user that passes every decision, whose body gets the miss.
func (c *call) denied(ctx context.Context, op rbac.BulkOp, ids []entity.RuntimeID) (map[entity.RuntimeID]struct{}, error) {
	named := slices.DeleteFunc(slices.Clone(ids), func(e entity.RuntimeID) bool { return e == entity.RuntimeID{} })
	decision, err := c.env.Gate.Bulk(ctx, c.tx, op, named)
	if err != nil {
		return nil, err
	}
	denied := make(map[entity.RuntimeID]struct{}, len(decision.Denied)+1)
	for _, id := range decision.Denied {
		denied[id] = struct{}{}
	}
	if len(named) < len(ids) {
		all, err := c.env.Gate.Unrestricted(ctx, op.Operation)
		if err != nil {
			return nil, err
		}
		if !all {
			denied[entity.RuntimeID{}] = struct{}{}
		}
	}
	return denied, nil
}

// readableSessions is the condition of the sessions the acting user may read for op: none for
// a user that passes every decision. Only a READ that is not SelfOnly is a condition.
func (c *call) readableSessions(ctx context.Context, op rbac.Operation) (search.Cond, error) {
	all, err := c.env.Gate.Unrestricted(ctx, op)
	if err != nil || all {
		return search.Cond{}, err
	}
	u, ok := requestctx.ActingUser(ctx)
	if !ok || op.Permission != rbac.PermissionRead || op.SelfOnly {
		return search.Cond{}, auditError("the sessions of " + op.ActionName + " are not decided by a condition")
	}
	return search.ReadableSession(schema.SessionsID, u.ID), nil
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
