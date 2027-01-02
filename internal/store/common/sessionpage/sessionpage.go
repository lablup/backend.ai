package sessionpage

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/sessionpage/internal/sqlgen"
)

// Kind is the kind of the entity whose sessions are listed.
type Kind int

// The kinds.
const (
	OfUser Kind = iota + 1
	OfProject
	OfDomain
)

// Scope is what is listed: the sessions of the entity of ID that lived between Since and Until,
// open when nil.
type Scope struct {
	Kind         Kind
	ID           uuid.UUID
	Since, Until *time.Time
}

// Lister lists the sessions of scopes. Build it with NewLister.
type Lister struct{ q *sqlgen.Queries }

// NewLister returns the Lister.
func NewLister() Lister { return Lister{q: sqlgen.New()} }

// Pages returns the pages of scope, from the newest session.
func (l Lister) Pages(scope Scope) *Pages {
	return &Pages{q: l.q, scope: scope, next: cursor{at: bound(scope.Until, pgtype.Infinity), id: uuid.Max}}
}

// Pages are the pages of one scope. It is a pipeline.CandidatePager.
type Pages struct {
	q     *sqlgen.Queries
	scope Scope
	next  cursor
}

// Next returns at most limit sessions older than those returned before, none at the end.
func (p *Pages) Next(ctx context.Context, tx pgx.Tx, limit int) ([]entity.RuntimeID, error) {
	got, err := p.page(ctx, tx, limit)
	if err != nil {
		return nil, db.TranslateError(err, entity.SessionKind{}.Type(), errcode.Read)
	}
	p.next = got.next
	return got.ids, nil
}

// cursor is the session a page starts below.
type cursor struct {
	at pgtype.Timestamptz
	id uuid.UUID
}

// page are the sessions of one page and the cursor of the next one.
type page struct {
	ids  []entity.RuntimeID
	next cursor
}

// page reads the sessions of the scope below p.next.
func (p *Pages) page(ctx context.Context, tx pgx.Tx, size int) (page, error) {
	from := p.next
	since := bound(p.scope.Since, pgtype.NegativeInfinity)
	out := page{next: from}
	add := func(id entity.SessionID, at pgtype.Timestamptz) {
		out.ids = append(out.ids, id.Runtime())
		out.next = cursor{at: at, id: id.UUID()}
	}
	switch p.scope.Kind {
	case OfUser:
		rows, err := p.q.SessionsOfUser(ctx, tx, sqlgen.SessionsOfUserParams{
			UserID: p.scope.ID, BeforeAt: from.at, BeforeID: from.id, Since: since, PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt)
		}
		return out, err
	case OfProject:
		rows, err := p.q.SessionsOfProject(ctx, tx, sqlgen.SessionsOfProjectParams{
			ProjectID: p.scope.ID, BeforeAt: from.at, BeforeID: from.id, Since: since, PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt)
		}
		return out, err
	case OfDomain:
		rows, err := p.q.SessionsOfDomain(ctx, tx, sqlgen.SessionsOfDomainParams{
			DomainID: p.scope.ID, BeforeAt: from.at, BeforeID: from.id, Since: since, PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt)
		}
		return out, err
	}
	return out, fmt.Errorf("%d is not a kind of session scope", p.scope.Kind)
}

// bound is t, or the open end when nil.
func bound(t *time.Time, open pgtype.InfinityModifier) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{InfinityModifier: open, Valid: true}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

// Empty lists no session: the candidates of a query that is not narrowed, so that a refusal
// reaches the query, which answers its own error. It is a pipeline.CandidatePager.
type Empty struct{}

// Next returns none.
func (Empty) Next(context.Context, pgx.Tx, int) ([]entity.RuntimeID, error) { return nil, nil }

// IDs returns the session ids of ids in the order of their bytes, which does not depend on the
// pages they were read in.
func IDs(ids []entity.RuntimeID) ([]entity.SessionID, error) {
	var out []entity.SessionID
	for _, rt := range ids {
		id, err := entity.As[entity.SessionKind](rt)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b entity.SessionID) int {
		x, y := a.UUID(), b.UUID()
		return bytes.Compare(x[:], y[:])
	})
	return out, nil
}

// SessionlessDeployments returns at most limit deployments of scope that ran a replica without a
// session between Since and Until, or are approved to run such replicas.
func (l Lister) SessionlessDeployments(ctx context.Context, tx pgx.Tx, scope Scope, limit int) ([]entity.DeploymentID, error) {
	since, until := bound(scope.Since, pgtype.NegativeInfinity), bound(scope.Until, pgtype.Infinity)
	var ids []entity.DeploymentID
	var err error
	switch scope.Kind {
	case OfUser:
		ids, err = l.q.SessionlessDeploymentsOfUser(ctx, tx, sqlgen.SessionlessDeploymentsOfUserParams{
			UserID: scope.ID, Since: since, Until: until, PageSize: int32(limit),
		})
	case OfProject:
		ids, err = l.q.SessionlessDeploymentsOfProject(ctx, tx, sqlgen.SessionlessDeploymentsOfProjectParams{
			ProjectID: scope.ID, Since: since, Until: until, PageSize: int32(limit),
		})
	case OfDomain:
		ids, err = l.q.SessionlessDeploymentsOfDomain(ctx, tx, sqlgen.SessionlessDeploymentsOfDomainParams{
			DomainID: scope.ID, Since: since, Until: until, PageSize: int32(limit),
		})
	default:
		err = fmt.Errorf("%d is not a kind of session scope", scope.Kind)
	}
	if err != nil {
		return nil, db.TranslateError(err, entity.DeploymentKind{}.Type(), errcode.Read)
	}
	return ids, nil
}

// DeploymentPages are the pages of SessionlessDeployments of one scope. The list is read at the
// first page, at most most of it. It is a pipeline.CandidatePager.
type DeploymentPages struct {
	l      Lister
	scope  Scope
	most   int
	listed bool
	rest   []entity.DeploymentID
}

// DeploymentPages returns the pages of at most most SessionlessDeployments of scope.
func (l Lister) DeploymentPages(scope Scope, most int) *DeploymentPages {
	return &DeploymentPages{l: l, scope: scope, most: most}
}

// Next returns at most limit ids after those returned before.
func (p *DeploymentPages) Next(ctx context.Context, tx pgx.Tx, limit int) ([]entity.RuntimeID, error) {
	if !p.listed {
		ids, err := p.l.SessionlessDeployments(ctx, tx, p.scope, p.most)
		if err != nil {
			return nil, err
		}
		p.rest, p.listed = ids, true
	}
	n := min(limit, len(p.rest))
	var out []entity.RuntimeID
	for _, id := range p.rest[:n] {
		out = append(out, id.Runtime())
	}
	p.rest = p.rest[n:]
	return out, nil
}

// DeploymentIDs returns the deployment ids of ids in the order of their bytes.
func DeploymentIDs(ids []entity.RuntimeID) ([]entity.DeploymentID, error) {
	var out []entity.DeploymentID
	for _, rt := range ids {
		id, err := entity.As[entity.DeploymentKind](rt)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b entity.DeploymentID) int {
		x, y := a.UUID(), b.UUID()
		return bytes.Compare(x[:], y[:])
	})
	return out, nil
}
