package metricquerystore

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
		return pipeline.Authorize(ctx, s.env, entityRead{s: s, req: req})
	case sessionmetric.ScopeUser, sessionmetric.ScopeProject, sessionmetric.ScopeDomain:
		return pipeline.Authorize(ctx, s.env, scopeRead{s: s, req: req})
	case sessionmetric.ScopeAgent, sessionmetric.ScopeResourceGroup, sessionmetric.ScopeGlobal:
		return pipeline.Authorize(ctx, s.env, globalRead{s: s, req: req})
	}
	return sessionDecision{}, sessionmetric.Invalid(fmt.Sprintf("%q is not a kind of scope", string(req.Scope.Kind)))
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

func (r entityRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Readable) (sessionDecision, error) {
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

// scopeRead is the decision of a user, project or domain scope: the READ of sessions in the
// scope, else the sessions of the scope the acting user may read.
type scopeRead struct {
	s   *Store
	req sessionmetric.Request
}

func (r scopeRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: rbac.ScopeOp(sessionReadOp()), Scopes: []entity.RuntimeID{r.req.Scope.Runtime()}}
}

func (scopeRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Candidates are the sessions of the scope that lived in the time of the query, from the newest.
// A scope with more than Request.MaxScanned sessions to decide is refused.
func (r scopeRead) Candidates() pipeline.Candidates {
	return pipeline.Candidates{
		Op:       sessionReadOp(),
		Pages:    &sessionPages{s: r.s, req: r.req, next: sessionCursor{at: r.req.To, id: uuid.Max}},
		PageSize: r.s.page, MaxAllowed: r.req.MaxSessions, MaxDecided: r.req.MaxScanned,
		OverDecided: sessionmetric.Invalid(fmt.Sprintf(
			"the scope has over %d sessions in the time of the query: query a shorter time or a smaller scope", r.req.MaxScanned)),
	}
}

func (r scopeRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (sessionDecision, error) {
	// No readable session is not a refusal, so a scope that does not exist is not told from one
	// the user reads nothing of. The exception is a scope with more than MaxScanned sessions to
	// decide, which is refused.
	grant := sessionmetric.Grant{Partial: !readable.All}
	for _, rt := range readable.IDs {
		id, err := entity.As[entity.SessionKind](rt)
		if err != nil {
			return sessionDecision{}, err
		}
		grant.Sessions = append(grant.Sessions, id)
	}
	// The order of the ids in the query does not depend on the pages.
	slices.SortFunc(grant.Sessions, func(a, b entity.SessionID) int {
		x, y := a.UUID(), b.UUID()
		return bytes.Compare(x[:], y[:])
	})
	var err error
	if grant.DataSource, err = r.s.chosen(ctx, tx, sessionChoice(r.req.DataSource)); err != nil {
		return sessionDecision{}, err
	}
	return r.s.sessionSource(ctx, tx, grant)
}

// sessionPages lists the sessions of a user, project or domain scope page by page.
type sessionPages struct {
	s    *Store
	req  sessionmetric.Request
	next sessionCursor
}

func (p *sessionPages) Next(ctx context.Context, tx pgx.Tx, limit int) ([]entity.RuntimeID, error) {
	got, err := p.page(ctx, tx, limit)
	if err != nil {
		return nil, translate(err, entity.SessionKind{}.Type())
	}
	p.next = got.next
	return got.ids, nil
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

// page reads the sessions of the scope below p.next.
func (p *sessionPages) page(ctx context.Context, tx pgx.Tx, size int) (sessionPage, error) {
	from := p.next
	out := sessionPage{next: from}
	add := func(id entity.SessionID, at time.Time) {
		out.ids = append(out.ids, id.Runtime())
		out.next = sessionCursor{at: at, id: id.UUID()}
	}
	switch p.req.Scope.Kind {
	case sessionmetric.ScopeUser:
		rows, err := p.s.q.SessionsOfUser(ctx, tx, sqlgen.SessionsOfUserParams{
			UserID: p.req.Scope.ID, BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(p.req.From), PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt.Time)
		}
		return out, err
	case sessionmetric.ScopeProject:
		rows, err := p.s.q.SessionsOfProject(ctx, tx, sqlgen.SessionsOfProjectParams{
			ProjectID: p.req.Scope.ID, BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(p.req.From), PageSize: int32(size),
		})
		for _, row := range rows {
			add(row.ID, row.CreatedAt.Time)
		}
		return out, err
	case sessionmetric.ScopeDomain:
		rows, err := p.s.q.SessionsOfDomain(ctx, tx, sqlgen.SessionsOfDomainParams{
			DomainID: p.req.Scope.ID, BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(p.req.From), PageSize: int32(size),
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

func sessionChoice(asked *datasourceentity.DataSourceID) choice {
	return choice{kind: entity.SessionKind{}.Type(), asked: asked}
}

// globalRead is the decision of the agent, resource group and global scopes: a superadmin or a
// monitor.
type globalRead struct {
	s   *Store
	req sessionmetric.Request
}

func (globalRead) Requirement() rbac.Requirement {
	return rbac.MonitorReadRequirement{Op: rbac.MonitorReadOp(sessionReadOp())}
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Candidates are none, so that Read answers a refusal with the error of the metric query.
func (globalRead) Candidates() pipeline.Candidates { return noCandidates(sessionReadOp()) }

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
