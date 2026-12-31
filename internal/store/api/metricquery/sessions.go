package metricquerystore

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/metricquery/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// AuthorizeSessions decides the query of session metrics of req for the acting user and returns
// what it allows with the data source.
func (s *Store) AuthorizeSessions(ctx context.Context, req sessionmetric.Request) (sessionDecision, error) {
	switch req.Scope.Kind {
	case sessionmetric.ScopeSession, sessionmetric.ScopeDeployment:
		return pipeline.Read(ctx, s.env, entityRead{s: s, req: req})
	case sessionmetric.ScopeUser, sessionmetric.ScopeProject, sessionmetric.ScopeDomain:
		return s.authorizeScope(ctx, req)
	case sessionmetric.ScopeAgent, sessionmetric.ScopeResourceGroup, sessionmetric.ScopeGlobal:
		return pipeline.ReadReadable(ctx, s.env, sessionReadOp(), globalRead{s: s, req: req})
	}
	return sessionDecision{}, sessionmetric.Invalid(fmt.Sprintf("%q is not a kind of scope", string(req.Scope.Kind)))
}

// authorizeScope is the decision of a user, project or domain scope: the READ of sessions in the
// scope, else the sessions of the scope the acting user may read.
func (s *Store) authorizeScope(ctx context.Context, req sessionmetric.Request) (sessionDecision, error) {
	whole, err := pipeline.ReadScopeEach(ctx, s.env, scopeRead{s: s, req: req})
	if err != nil {
		return sessionDecision{}, err
	}
	if len(whole) == 1 && whole[0].allowed {
		return whole[0].decision, nil
	}
	return pipeline.ReadReadable(ctx, s.env, sessionReadOp(), partialRead{s: s, req: req})
}

// sessionReadOp is the READ of each session.
func sessionReadOp() rbac.BulkOp {
	return rbac.BulkOp{Operation: sessionmetric.NewReadOperation(sessionmetric.ScopeSession)}
}

// entityRead is the decision of a session or a deployment scope: its READ.
type entityRead struct {
	s   *Store
	req sessionmetric.Request
}

func (r entityRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: rbac.SingleOp{Operation: sessionmetric.NewReadOperation(r.req.Scope.Kind)}, ID: r.req.Scope.Runtime()}
}

// ReadTarget is the primary: the nodes of a session that just started are read.
func (entityRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r entityRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessionDecision, error) {
	var ids []uuid.UUID
	var err error
	if r.req.Scope.Kind == sessionmetric.ScopeSession {
		ids, err = r.s.q.SessionNodeSources(ctx, tx, entity.NewID[entity.SessionKind](r.req.Scope.ID))
	} else {
		ids, err = r.s.q.DeploymentNodeSources(ctx, tx, sqlgen.DeploymentNodeSourcesParams{
			DeploymentID: entity.NewID[entity.DeploymentKind](r.req.Scope.ID), Since: timestamp(r.req.From), Until: timestamp(r.req.To),
		})
	}
	if err != nil {
		return sessionDecision{}, translate(err, entity.SessionKind{}.Type())
	}
	linked := make([]datasourceentity.DataSourceID, len(ids))
	for i, id := range ids {
		linked[i] = entity.NewID[datasourceentity.Kind](id)
	}
	// A deployment with no node in the time of the query (no replica ran, or the kernel rows are
	// gone) reads the data source of the request.
	if r.req.Scope.Kind == sessionmetric.ScopeDeployment && len(linked) == 0 {
		source, err := r.s.chosen(ctx, tx, sessionChoice(r.req.DataSource))
		if err != nil {
			return sessionDecision{}, err
		}
		return r.s.sessionSource(ctx, tx, sessionmetric.Grant{DataSource: source})
	}
	source, err := r.s.ofNodes(ctx, tx, nodeSources{choice: sessionChoice(r.req.DataSource), linked: linked})
	if err != nil {
		return sessionDecision{}, err
	}
	return r.s.sessionSource(ctx, tx, sessionmetric.Grant{DataSource: source})
}

// scopeGrant is the answer of scopeRead: allowed is false for a scope the acting user lacks the
// READ of sessions in.
type scopeGrant struct {
	allowed  bool
	decision sessionDecision
}

type scopeParent struct{ id entity.RuntimeID }

func (p scopeParent) Runtime() entity.RuntimeID { return p.id }

type scopeRead struct {
	s   *Store
	req sessionmetric.Request
}

func (scopeRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: rbac.ScopeOp{Operation: sessionmetric.NewReadOperation(sessionmetric.ScopeSession)}}
}

func (scopeRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r scopeRead) Parents() []scopeParent { return []scopeParent{{id: r.req.Scope.Runtime()}} }

func (scopeRead) Empty(scopeParent) scopeGrant { return scopeGrant{} }

func (r scopeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]scopeGrant, error) {
	source, err := r.s.chosen(ctx, tx, sessionChoice(r.req.DataSource))
	if err != nil {
		return nil, err
	}
	decision, err := r.s.sessionSource(ctx, tx, sessionmetric.Grant{DataSource: source})
	if err != nil {
		return nil, err
	}
	return []scopeGrant{{allowed: true, decision: decision}}, nil
}

// partialRead is the read of the sessions of a scope the acting user may read one by one.
type partialRead struct {
	s   *Store
	req sessionmetric.Request
}

func (partialRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Candidates returns the sessions of the scope that lived in the time of the query and the acting
// user may read, page by page from the newest. It stops one over Request.MaxSessions, and rejects
// a scope with more than Request.MaxScanned sessions to decide.
func (r partialRead) Candidates(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	var allowed []entity.RuntimeID
	cursor := sessionCursor{at: r.req.To, id: uuid.Max}
	for scanned := 0; ; {
		size := min(r.s.page, r.req.MaxScanned+1-scanned)
		got, err := r.page(ctx, tx, cursor, size)
		if err != nil {
			return nil, translate(err, entity.SessionKind{}.Type())
		}
		if len(got.ids) > 0 {
			decision, err := r.s.env.Gate.Bulk(ctx, tx, sessionReadOp(), got.ids)
			if err != nil {
				return nil, err
			}
			allowed = append(allowed, decision.Allowed...)
		}
		if len(allowed) > r.req.MaxSessions {
			return allowed[:r.req.MaxSessions+1], nil
		}
		if len(got.ids) < size {
			return allowed, nil
		}
		// Refused even for a user that reads none of the sessions: an answer that leaves out the
		// sessions not decided must not be a success.
		if scanned += len(got.ids); scanned > r.req.MaxScanned {
			return nil, sessionmetric.Invalid(fmt.Sprintf(
				"the scope has over %d sessions in the time of the query: query a shorter time or a smaller scope", r.req.MaxScanned))
		}
		cursor = got.next
	}
}

// sessionCursor is the session a page starts below.
type sessionCursor struct {
	at time.Time
	id uuid.UUID
}

// sessionPage are the sessions of one page and the cursor of the next one.
type sessionPage struct {
	ids  []entity.RuntimeID
	next sessionCursor
}

// page reads the sessions of the scope below from.
func (r partialRead) page(ctx context.Context, tx pgx.Tx, from sessionCursor, size int) (sessionPage, error) {
	out := sessionPage{next: from}
	add := func(id entity.SessionID, at time.Time) {
		out.ids = append(out.ids, id.Runtime())
		out.next = sessionCursor{at: at, id: id.UUID()}
	}
	switch r.req.Scope.Kind {
	case sessionmetric.ScopeUser:
		rows, err := r.s.q.SessionsOfUser(ctx, tx, sqlgen.SessionsOfUserParams{
			UserID: r.req.Scope.ID, BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(r.req.From), PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt.Time)
		}
		return out, err
	case sessionmetric.ScopeProject:
		rows, err := r.s.q.SessionsOfProject(ctx, tx, sqlgen.SessionsOfProjectParams{
			ProjectID: r.req.Scope.ID, BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(r.req.From), PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt.Time)
		}
		return out, err
	case sessionmetric.ScopeDomain:
		rows, err := r.s.q.SessionsOfDomain(ctx, tx, sqlgen.SessionsOfDomainParams{
			DomainID: r.req.Scope.ID, BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(r.req.From), PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt.Time)
		}
		return out, err
	case sessionmetric.ScopeSession, sessionmetric.ScopeDeployment, sessionmetric.ScopeAgent,
		sessionmetric.ScopeResourceGroup, sessionmetric.ScopeGlobal:
	}
	return out, nil
}

func (r partialRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (sessionDecision, error) {
	// No readable session is not a refusal, so a scope that does not exist is not told from one
	// the user reads nothing of. The exception is a scope with more than MaxScanned sessions to
	// decide, which Candidates refuses.
	grant := sessionmetric.Grant{Partial: true, Sessions: make([]entity.SessionID, len(readable.IDs))}
	for i, rt := range readable.IDs {
		id, err := entity.As[entity.SessionKind](rt)
		if err != nil {
			return sessionDecision{}, err
		}
		grant.Sessions[i] = id
	}
	var err error
	if grant.DataSource, err = r.s.chosen(ctx, tx, sessionChoice(r.req.DataSource)); err != nil {
		return sessionDecision{}, err
	}
	return r.s.sessionSource(ctx, tx, grant)
}

func sessionChoice(asked *datasourceentity.DataSourceID) choice {
	return choice{kind: entity.SessionKind{}.Type(), asked: asked}
}

// globalRead is the read of the agent, resource group and global scopes. Only an acting user
// that reads every session (a superadmin, a monitor) passes.
type globalRead struct {
	s   *Store
	req sessionmetric.Request
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (globalRead) Candidates(context.Context, pgx.Tx) ([]entity.RuntimeID, error) { return nil, nil }

func (r globalRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (sessionDecision, error) {
	if !readable.All {
		return sessionDecision{}, sessionmetric.Forbidden()
	}
	if r.req.Scope.Kind != sessionmetric.ScopeAgent {
		source, err := r.s.chosen(ctx, tx, sessionChoice(r.req.DataSource))
		if err != nil {
			return sessionDecision{}, err
		}
		return r.s.sessionSource(ctx, tx, sessionmetric.Grant{DataSource: source})
	}
	linked, err := r.s.q.AgentSource(ctx, tx, entity.NewID[entity.AgentKind](r.req.Scope.ID))
	if err != nil {
		return sessionDecision{}, translate(err, entity.SessionKind{}.Type())
	}
	source, err := r.s.ofNodes(ctx, tx, nodeSources{choice: sessionChoice(r.req.DataSource), linked: linked})
	if err != nil {
		return sessionDecision{}, err
	}
	return r.s.sessionSource(ctx, tx, sessionmetric.Grant{DataSource: source})
}

func timestamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
