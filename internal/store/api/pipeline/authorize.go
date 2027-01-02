package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Authorizer is the body of Authorize: a query of an outside store, whose rows this database does
// not hold.
type Authorizer[T any] interface {
	// Requirement is the READ that allows the whole query.
	Requirement() rbac.Requirement
	ReadTarget() db.ReadTarget
	// Read reads what the query needs, in the transaction of the decision. readable is what the
	// query is narrowed to; with no readable entity it is still called.
	Read(ctx context.Context, tx pgx.Tx, readable Readable) (T, error)
}

// CandidateAuthorizer is implemented by an Authorizer whose query may be narrowed to the entities
// the acting user may read one by one. Without it a refused Requirement refuses the query.
type CandidateAuthorizer interface {
	// Candidates is called once, after the Requirement is refused.
	Candidates() Candidates
}

// SecondAuthorizer is implemented by an Authorizer whose query reads entities of a second type
// too. They are decided in the same transaction, after those of the Requirement.
type SecondAuthorizer interface {
	// Second returns what to decide, nil when there is none.
	Second(ctx context.Context, tx pgx.Tx) (*Second, error)
}

// Second is the decision of the entities of the second type: the Requirement, and the Candidates
// when it is refused.
type Second struct {
	Requirement rbac.Requirement
	Candidates  Candidates
}

// Candidates are the entities to decide one by one. PageSize, MaxAllowed and MaxDecided are
// positive.
type Candidates struct {
	// Op is the READ of one candidate.
	Op    rbac.BulkOp
	Pages CandidatePager
	// PageSize is the most candidates of one page.
	PageSize int
	// MaxAllowed is the most allowed candidates a query takes. Over it the decision stops with
	// MaxAllowed+1 of them, by which the caller knows.
	MaxAllowed int
	// MaxDecided is the most candidates decided. Over it the query is InvalidInput.
	MaxDecided int
	// OverDecided is the InvalidInput of a query over MaxDecided, for a caller with its own
	// code and message. Nil means the one of Op.
	OverDecided error
}

// CandidatePager lists the candidates page by page. It keeps its own position.
type CandidatePager interface {
	// Next returns the next candidates, at most limit and each once over all the pages. Fewer
	// than limit means there are no more.
	Next(ctx context.Context, tx pgx.Tx, limit int) ([]entity.RuntimeID, error)
}

// Authorize decides a query of an outside store for the acting user and reads what it needs in
// the same transaction. The whole query is allowed by the Requirement. When that is refused, a
// CandidateAuthorizer gets the candidates Gate.Bulk allows, none included, and any other
// Authorizer gets the refusal. It records no audit entry.
func Authorize[T any](ctx context.Context, env Env, a Authorizer[T]) (T, error) {
	var zero T
	req := a.Requirement()
	op := req.Operation()
	c := &call{env: env, op: op}
	var g guard
	if op.Permission != rbac.PermissionRead {
		g.err = auditError("an authorized query is a READ")
	} else {
		g.err = validate(req)
	}
	body := &authorizedRead[T]{a: a, req: req}
	steps := chain{readCaller{}, g, readTx{target: a.ReadTarget()}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	return body.out, nil
}

type authorizedRead[T any] struct {
	a   Authorizer[T]
	req rbac.Requirement
	out T
}

func (s *authorizedRead[T]) around(ctx context.Context, c *call, _ chain) error {
	readable, err := s.decide(ctx, c)
	if err != nil {
		return err
	}
	if also, ok := s.a.(SecondAuthorizer); ok {
		if readable.Second, err = decideSecond(ctx, c, also); err != nil {
			return err
		}
	}
	s.out, err = s.a.Read(ctx, c.tx, readable)
	return err
}

func (s *authorizedRead[T]) decide(ctx context.Context, c *call) (Readable, error) {
	if checktx.IsTx(c.tx) {
		return Readable{All: true}, nil
	}
	_, err := c.decide(ctx, s.req)
	if err == nil {
		return Readable{All: true}, nil
	}
	narrowed, ok := s.a.(CandidateAuthorizer)
	if !ok || !errors.Is(err, errcode.Forbidden) {
		return Readable{}, err
	}
	ids, err := c.allowedCandidates(ctx, narrowed.Candidates())
	return Readable{IDs: ids}, err
}

// allowedCandidates decides the candidates page by page.
func (c *call) allowedCandidates(ctx context.Context, in Candidates) ([]entity.RuntimeID, error) {
	op := in.Op.Operation
	if op.Permission != rbac.PermissionRead || in.PageSize <= 0 || in.MaxAllowed <= 0 || in.MaxDecided <= 0 || in.Pages == nil {
		return nil, auditError("the candidates of " + op.ActionName + " are not a bounded READ")
	}
	var allowed []entity.RuntimeID
	for decided := 0; ; {
		limit := min(in.PageSize, in.MaxDecided+1-decided)
		page, err := in.Pages.Next(ctx, c.tx, limit)
		if err != nil {
			return nil, err
		}
		if len(page) > 0 {
			decision, err := c.env.Gate.Bulk(ctx, c.tx, in.Op, page)
			if err != nil {
				return nil, err
			}
			allowed = append(allowed, decision.Allowed...)
		}
		if len(allowed) > in.MaxAllowed {
			return allowed[:in.MaxAllowed+1], nil
		}
		if len(page) < limit {
			return allowed, nil
		}
		// Refused even for a user that reads none of them: an answer that leaves out the
		// candidates not decided must not be a success.
		if decided += len(page); decided > in.MaxDecided {
			if in.OverDecided != nil {
				return nil, in.OverDecided
			}
			return nil, invalidInput(op, fmt.Sprintf("over %d %s entities to decide: narrow the query", in.MaxDecided, op.EntityType))
		}
	}
}

// decideSecond is decide of the second type of a query.
func decideSecond(ctx context.Context, c *call, a SecondAuthorizer) (*Readable, error) {
	// A check-only read runs no statement, so Second is not asked either: all of it is allowed.
	if checktx.IsTx(c.tx) {
		return &Readable{All: true}, nil
	}
	second, err := a.Second(ctx, c.tx)
	if err != nil || second == nil {
		return nil, err
	}
	if second.Requirement.Operation().Permission != rbac.PermissionRead {
		return nil, auditError("an authorized query is a READ")
	}
	if err := validate(second.Requirement); err != nil {
		return nil, err
	}
	_, err = c.decide(ctx, second.Requirement)
	if err == nil {
		return &Readable{All: true}, nil
	}
	if !errors.Is(err, errcode.Forbidden) {
		return nil, err
	}
	ids, err := c.allowedCandidates(ctx, second.Candidates)
	return &Readable{IDs: ids}, err
}
