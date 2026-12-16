package idlecheckerstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/idlechecker/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Bindings is the answer of a partial bulk operation on bindings: the pairs it changed, with the
// binding as it stands, and the pairs it did not, each with the reason.
type Bindings = query.Partial[idlechecker.Pair, idlechecker.Binding]

// bindingChange is what a write does to the binding of a pair.
type bindingChange int

const (
	bindingLink bindingChange = iota
	bindingUnlink
	bindingEnable
	bindingDisable
)

// Link binds an idle checker to a scope and returns the binding. The gate is the CREATE on
// both ends, which a superadmin holds. The scope then governs the checker under READ, so its
// users see it. A pair that is bound already is a conflict, and a checker or a scope that does
// not exist is not found.
func (s *Store) Link(ctx context.Context, pair idlechecker.Pair, enabled bool) (idlechecker.Binding, error) {
	return pipeline.Write(ctx, s.std.Pipeline, linkWrite{s: s, pair: pair, enabled: enabled})
}

type linkWrite struct {
	s       *Store
	pair    idlechecker.Pair
	enabled bool
}

func (w linkWrite) Requirement() rbac.Requirement {
	ends := w.pair.Ends()
	return rbac.RelationRequirement{Op: idlechecker.LinkOperation(w.pair.ScopeType), Ends: ends[:]}
}

func (w linkWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (idlechecker.Binding, error) {
	return w.s.applyBinding(ctx, tx, bindingCall{code: w.Requirement().Operation().CodeOperation, pair: w.pair, change: bindingLink, enabled: w.enabled})
}

// Unlink removes the binding and returns it as it was. The gate is the SOFT_DELETE of the
// scope. A pair that is not bound is not found.
func (s *Store) Unlink(ctx context.Context, pair idlechecker.Pair) (idlechecker.Binding, error) {
	return pipeline.Write(ctx, s.std.Pipeline, changeWrite{s: s, pair: pair, change: bindingUnlink})
}

// Enable turns the binding on and returns it. The gate is that of Unlink.
func (s *Store) Enable(ctx context.Context, pair idlechecker.Pair) (idlechecker.Binding, error) {
	return pipeline.Write(ctx, s.std.Pipeline, changeWrite{s: s, pair: pair, change: bindingEnable})
}

// Disable turns the binding off and returns it. The gate is that of Unlink.
func (s *Store) Disable(ctx context.Context, pair idlechecker.Pair) (idlechecker.Binding, error) {
	return pipeline.Write(ctx, s.std.Pipeline, changeWrite{s: s, pair: pair, change: bindingDisable})
}

type changeWrite struct {
	s      *Store
	pair   idlechecker.Pair
	change bindingChange
}

func (w changeWrite) op() rbac.SingleOp {
	t := w.pair.ScopeType
	switch w.change {
	case bindingEnable:
		return idlechecker.EnableOperation(t)
	case bindingDisable:
		return idlechecker.DisableOperation(t)
	case bindingLink, bindingUnlink:
		return idlechecker.UnlinkOperation(t)
	}
	return idlechecker.UnlinkOperation(t)
}

func (w changeWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.op(), ID: w.pair.Scope()}
}

func (w changeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (idlechecker.Binding, error) {
	return w.s.applyBinding(ctx, tx, bindingCall{code: w.op().CodeOperation, pair: w.pair, change: w.change})
}

// PartialBulkUnlink unbinds each pair. The gate is the SOFT_DELETE of the scope of each pair; a
// refused pair is in Failed with Forbidden and the others run. At least one pair and at most
// MaxBulkItems, each pair once.
func (s *Store) PartialBulkUnlink(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair) (Bindings, error) {
	return s.bulkChange(ctx, t, pairs, bindingUnlink)
}

// PartialBulkEnable turns each binding on. The gate and the failures are those of
// PartialBulkUnlink.
func (s *Store) PartialBulkEnable(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair) (Bindings, error) {
	return s.bulkChange(ctx, t, pairs, bindingEnable)
}

// PartialBulkDisable turns each binding off. The gate and the failures are those of
// PartialBulkUnlink.
func (s *Store) PartialBulkDisable(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair) (Bindings, error) {
	return s.bulkChange(ctx, t, pairs, bindingDisable)
}

func (s *Store) bulkChange(ctx context.Context, t idlechecker.ScopeType, pairs []idlechecker.Pair, c bindingChange) (Bindings, error) {
	w := bulkChangeWrite{s: s, scope: t, pairs: pairs, change: c}
	if err := idlechecker.ValidatePairs(w.op().CodeOperation, pairs); err != nil {
		return Bindings{}, err
	}
	for _, p := range pairs {
		if p.ScopeType != t {
			return Bindings{}, idlechecker.InvalidInput(w.op().CodeOperation, fmt.Sprintf("a pair is of scope type %s, not %s", p.ScopeType, t))
		}
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

type bulkChangeWrite struct {
	s      *Store
	scope  idlechecker.ScopeType
	pairs  []idlechecker.Pair
	change bindingChange
}

func (w bulkChangeWrite) op() rbac.BulkOp {
	switch w.change {
	case bindingEnable:
		return idlechecker.PartialBulkEnableOperation(w.scope)
	case bindingDisable:
		return idlechecker.PartialBulkDisableOperation(w.scope)
	case bindingLink, bindingUnlink:
		return idlechecker.PartialBulkUnlinkOperation(w.scope)
	}
	return idlechecker.PartialBulkUnlinkOperation(w.scope)
}

func (w bulkChangeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.op(), Kind: rbac.BulkEntities}
}

func (w bulkChangeWrite) Items() []idlechecker.Pair { return w.pairs }

func (bulkChangeWrite) Targets(p idlechecker.Pair) []entity.RuntimeID {
	return []entity.RuntimeID{p.Scope()}
}

func (w bulkChangeWrite) Write(ctx context.Context, tx pgx.Tx, p idlechecker.Pair) (idlechecker.Binding, error) {
	return w.s.applyBinding(ctx, tx, bindingCall{code: w.op().CodeOperation, pair: p, change: w.change})
}

// bindingCall is one change of one pair, with the operation an error names. Enabled is the
// state a link sets.
type bindingCall struct {
	code    errcode.Operation
	pair    idlechecker.Pair
	change  bindingChange
	enabled bool
}

// applyBinding runs one change of one pair in the transaction.
func (s *Store) applyBinding(ctx context.Context, tx pgx.Tx, c bindingCall) (idlechecker.Binding, error) {
	code, p := c.code, c.pair
	scopeType, scopeID := string(p.ScopeType), p.ScopeID
	switch c.change {
	case bindingLink:
		if err := s.checkEnds(ctx, tx, code, p); err != nil {
			return idlechecker.Binding{}, err
		}
		inserted, err := row.CreateRelation(ctx, s.graph, tx, bindingCreate{s: s, code: code, pair: p, enabled: c.enabled})
		if err != nil {
			return idlechecker.Binding{}, err
		}
		if !inserted {
			return idlechecker.Binding{}, errcode.NewEntity(idlechecker.Type(), code, errcode.Conflict).WithMsg("the idle checker is bound to the scope already")
		}
		return s.readBinding(ctx, tx, code, p)
	case bindingUnlink:
		cur, err := s.readBinding(ctx, tx, code, p)
		if err != nil {
			return idlechecker.Binding{}, err
		}
		deleted, err := row.PurgeRelation(ctx, s.graph, tx, bindingPurge{s: s, code: code, pair: p})
		if err != nil {
			return idlechecker.Binding{}, err
		}
		if !deleted {
			return idlechecker.Binding{}, notBound(code)
		}
		return cur, nil
	case bindingEnable, bindingDisable:
	}
	r, found, err := db.Optional(s.q.SetIdleCheckerBindingEnabled(ctx, tx, sqlgen.SetIdleCheckerBindingEnabledParams{
		Enabled: c.change == bindingEnable, IdleCheckerID: p.IdleCheckerID, ScopeType: scopeType, ScopeID: scopeID,
	}))
	if err != nil {
		return idlechecker.Binding{}, db.TranslateError(err, idlechecker.Type(), code)
	}
	if !found {
		return idlechecker.Binding{}, notBound(code)
	}
	return toBinding(sqlgen.GetIdleCheckerBindingRow(r)), nil
}

func notBound(code errcode.Operation) error {
	return errcode.NewEntity(idlechecker.Type(), code, errcode.NotFound).WithMsg("the idle checker is not bound to the scope")
}

func (s *Store) readBinding(ctx context.Context, tx pgx.Tx, code errcode.Operation, p idlechecker.Pair) (idlechecker.Binding, error) {
	r, found, err := db.Optional(s.q.GetIdleCheckerBinding(ctx, tx, sqlgen.GetIdleCheckerBindingParams{
		IdleCheckerID: p.IdleCheckerID, ScopeType: string(p.ScopeType), ScopeID: p.ScopeID,
	}))
	if err != nil {
		return idlechecker.Binding{}, db.TranslateError(err, idlechecker.Type(), code)
	}
	if !found {
		return idlechecker.Binding{}, notBound(code)
	}
	return toBinding(r), nil
}

// checkEnds returns NotFound for a checker or a scope that does not exist: a foreign key would
// refuse it as invalid input without saying which.
func (s *Store) checkEnds(ctx context.Context, tx pgx.Tx, code errcode.Operation, p idlechecker.Pair) error {
	ok, err := s.q.IdleCheckerExists(ctx, tx, p.IdleCheckerID)
	if err != nil {
		return db.TranslateError(err, idlechecker.Type(), code)
	}
	if !ok {
		return errcode.NewEntity(idlechecker.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("idle checker %s does not exist", p.IdleCheckerID))
	}
	ok, err = s.q.ScopeNodeExists(ctx, tx, sqlgen.ScopeNodeExistsParams{ScopeType: string(p.ScopeType), ScopeID: p.ScopeID})
	if err != nil {
		return db.TranslateError(err, idlechecker.Type(), code)
	}
	if !ok {
		return errcode.NewEntity(p.ScopeType.EntityType(), code, errcode.NotFound).WithMsg(fmt.Sprintf("%s %s does not exist", p.ScopeType, p.ScopeID))
	}
	return nil
}

func toBinding(r sqlgen.GetIdleCheckerBindingRow) idlechecker.Binding {
	return idlechecker.Binding{
		IdleCheckerID: r.IdleCheckerID,
		ScopeType:     idlechecker.ScopeType(r.ScopeType),
		ScopeID:       r.ScopeID,
		Enabled:       r.Enabled,
		CreatedAt:     r.CreatedAt.Time,
		UpdatedAt:     r.UpdatedAt.Time,
	}
}

// bindingCreate is the row.RelationCreator of a row of idle_checker_bindings. The scope is
// the scope end and the checker the target.
type bindingCreate struct {
	s       *Store
	code    errcode.Operation
	pair    idlechecker.Pair
	enabled bool
}

func (c bindingCreate) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.s.q.InsertIdleCheckerBinding(ctx, tx, sqlgen.InsertIdleCheckerBindingParams{
		IdleCheckerID: c.pair.IdleCheckerID, ScopeType: string(c.pair.ScopeType), ScopeID: c.pair.ScopeID, Enabled: c.enabled,
	})
	if err != nil {
		return false, db.TranslateError(err, idlechecker.Type(), c.code)
	}
	return n == 1, nil
}

func (c bindingCreate) Pair() row.Pair {
	return row.Pair{Scope: c.pair.Scope(), Target: c.pair.IdleCheckerID.Runtime()}
}

func (bindingCreate) Preconditions() []row.Precondition { return nil }

// bindingPurge is the row.RelationPurger of the same row.
type bindingPurge struct {
	s    *Store
	code errcode.Operation
	pair idlechecker.Pair
}

func (p bindingPurge) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteIdleCheckerBinding(ctx, tx, sqlgen.DeleteIdleCheckerBindingParams{
		IdleCheckerID: p.pair.IdleCheckerID, ScopeType: string(p.pair.ScopeType), ScopeID: p.pair.ScopeID,
	})
	if err != nil {
		return false, db.TranslateError(err, idlechecker.Type(), p.code)
	}
	return n == 1, nil
}

func (p bindingPurge) Pair() row.Pair {
	return row.Pair{Scope: p.pair.Scope(), Target: p.pair.IdleCheckerID.Runtime()}
}

func (bindingPurge) Conflicts() []row.Conflict { return nil }
