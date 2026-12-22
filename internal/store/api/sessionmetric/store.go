package sessionmetricstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessionmetric/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pipeline runs the reads; a read needs no Audit and no Positions.
	Pipeline pipeline.Env
	// Secrets decrypts the secret column of a data source.
	Secrets *secret.Pool
}

// Store decides the queries of session metrics. Build it with New.
type Store struct {
	env    pipeline.Env
	q      *sqlgen.Queries
	secret *secretcol.Column
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("session metric store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("session metric store: Gate is required")
	case d.Secrets == nil:
		return nil, errors.New("session metric store: Secrets is required")
	}
	col, err := secretcol.New(d.Secrets, schema.DataSourcesSecret)
	if err != nil {
		return nil, fmt.Errorf("session metric store: %w", err)
	}
	return &Store{env: d.Pipeline, q: sqlgen.New(), secret: col}, nil
}

// Authorize decides the query of req for the acting user and returns what it allows.
func (s *Store) Authorize(ctx context.Context, req sessionmetric.Request) (sessionmetric.Grant, error) {
	switch req.Scope.Kind {
	case sessionmetric.ScopeSession, sessionmetric.ScopeDeployment:
		return pipeline.Read(ctx, s.env, entityRead{s: s, req: req})
	case sessionmetric.ScopeUser, sessionmetric.ScopeProject, sessionmetric.ScopeDomain:
		return s.authorizeScope(ctx, req)
	case sessionmetric.ScopeAgent, sessionmetric.ScopeResourceGroup, sessionmetric.ScopeGlobal:
		return pipeline.ReadReadable(ctx, s.env, sessionReadOp(), globalRead{s: s, req: req})
	}
	return sessionmetric.Grant{}, sessionmetric.Invalid(fmt.Sprintf("%q is not a kind of scope", string(req.Scope.Kind)))
}

// authorizeScope is the decision of a user, project or domain scope: the READ of sessions in the
// scope, else the sessions of the scope the acting user may read.
func (s *Store) authorizeScope(ctx context.Context, req sessionmetric.Request) (sessionmetric.Grant, error) {
	whole, err := pipeline.ReadScopeEach(ctx, s.env, scopeRead{s: s, req: req})
	if err != nil {
		return sessionmetric.Grant{}, err
	}
	if len(whole) == 1 && whole[0].allowed {
		return whole[0].grant, nil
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

func (r entityRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessionmetric.Grant, error) {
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
		return sessionmetric.Grant{}, translate(err)
	}
	linked := make([]datasourceentity.DataSourceID, len(ids))
	for i, id := range ids {
		linked[i] = entity.NewID[datasourceentity.Kind](id)
	}
	source, err := r.s.ofNodes(ctx, tx, nodeSources{linked: linked, asked: r.req.DataSource})
	return sessionmetric.Grant{DataSource: source}, err
}

// scopeGrant is the answer of scopeRead: allowed is false for a scope the acting user lacks the
// READ of sessions in.
type scopeGrant struct {
	allowed bool
	grant   sessionmetric.Grant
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
	source, err := r.s.chosen(ctx, tx, r.req.DataSource)
	if err != nil {
		return nil, err
	}
	return []scopeGrant{{allowed: true, grant: sessionmetric.Grant{DataSource: source}}}, nil
}

// partialRead is the read of the sessions of a scope the acting user may read one by one.
type partialRead struct {
	s   *Store
	req sessionmetric.Request
}

func (partialRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// candidatePage is the number of sessions one statement reads and one decision takes.
const candidatePage = 1000

// Candidates returns the sessions of the scope that lived in the time of the query and the acting
// user may read, page by page from the newest. It stops one over Request.MaxSessions, and rejects
// a scope with more than Request.MaxScanned sessions to decide.
func (r partialRead) Candidates(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	var allowed []entity.RuntimeID
	cursor := sessionCursor{at: r.req.To, id: uuid.Max}
	for scanned := 0; ; {
		size := min(candidatePage, r.req.MaxScanned+1-scanned)
		got, err := r.page(ctx, tx, cursor, size)
		if err != nil {
			return nil, translate(err)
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
			ProjectID: entity.NewID[entity.ProjectKind](r.req.Scope.ID), BeforeAt: timestamp(from.at), BeforeID: from.id, Since: timestamp(r.req.From), PageSize: int32(size),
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

func (r partialRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (sessionmetric.Grant, error) {
	if len(readable.IDs) == 0 {
		return sessionmetric.Grant{}, sessionmetric.Forbidden()
	}
	grant := sessionmetric.Grant{Partial: true, Sessions: make([]entity.SessionID, len(readable.IDs))}
	for i, rt := range readable.IDs {
		id, err := entity.As[entity.SessionKind](rt)
		if err != nil {
			return sessionmetric.Grant{}, err
		}
		grant.Sessions[i] = id
	}
	var err error
	grant.DataSource, err = r.s.chosen(ctx, tx, r.req.DataSource)
	return grant, err
}

// globalRead is the read of the agent, resource group and global scopes. Only an acting user
// that reads every session (a superadmin, a monitor) passes.
type globalRead struct {
	s   *Store
	req sessionmetric.Request
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (globalRead) Candidates(context.Context, pgx.Tx) ([]entity.RuntimeID, error) { return nil, nil }

func (r globalRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (sessionmetric.Grant, error) {
	if !readable.All {
		return sessionmetric.Grant{}, sessionmetric.Forbidden()
	}
	if r.req.Scope.Kind != sessionmetric.ScopeAgent {
		source, err := r.s.chosen(ctx, tx, r.req.DataSource)
		return sessionmetric.Grant{DataSource: source}, err
	}
	linked, err := r.s.q.AgentSource(ctx, tx, entity.NewID[entity.AgentKind](r.req.Scope.ID))
	if err != nil {
		return sessionmetric.Grant{}, translate(err)
	}
	source, err := r.s.ofNodes(ctx, tx, nodeSources{linked: linked, asked: r.req.DataSource})
	return sessionmetric.Grant{DataSource: source}, err
}

// nodeSources are the data sources the nodes of a scope are linked to, the nil id for a node
// with none, and the one the request names.
type nodeSources struct {
	linked []datasourceentity.DataSourceID
	asked  *datasourceentity.DataSourceID
}

// ofNodes returns the one data source of the nodes of a scope. A scope with no node has the
// default one.
func (s *Store) ofNodes(ctx context.Context, tx pgx.Tx, n nodeSources) (datasourceentity.DataSourceID, error) {
	var none datasourceentity.DataSourceID
	var found []datasourceentity.DataSourceID
	unlinked := len(n.linked) == 0
	for _, id := range n.linked {
		if id == none {
			unlinked = true
			continue
		}
		found = append(found, id)
	}
	if unlinked {
		def, err := s.defaultSource(ctx, tx)
		if err != nil {
			return none, err
		}
		found = append(found, def)
	}
	for _, id := range found[1:] {
		if id != found[0] {
			return none, sessionmetric.Invalid("the nodes of the scope send to more than one data source: query one node at a time")
		}
	}
	if n.asked != nil && *n.asked != found[0] {
		return none, sessionmetric.Invalid("the nodes of the scope send to another data source: leave the data source out")
	}
	return found[0], nil
}

// chosen returns the data source of the request, or the default one.
func (s *Store) chosen(ctx context.Context, tx pgx.Tx, asked *datasourceentity.DataSourceID) (datasourceentity.DataSourceID, error) {
	if asked == nil {
		return s.defaultSource(ctx, tx)
	}
	ok, err := s.q.MetricSourceExists(ctx, tx, *asked)
	if err != nil {
		return *asked, translate(err)
	}
	if !ok {
		return *asked, sessionmetric.DataSourceNotFound()
	}
	return *asked, nil
}

func (s *Store) defaultSource(ctx context.Context, tx pgx.Tx) (datasourceentity.DataSourceID, error) {
	var none datasourceentity.DataSourceID
	ids, err := s.q.DefaultSource(ctx, tx)
	if err != nil {
		return none, translate(err)
	}
	if len(ids) == 0 {
		return none, metric.NoStore(nil)
	}
	return ids[0], nil
}

// Source returns the data source of id with its secret decrypted. A secret that cannot be read,
// and a data source removed since Authorize, leave no usable store.
func (s *Store) Source(ctx context.Context, id datasourceentity.DataSourceID) (datasource.Connection, error) {
	var none datasource.Connection
	rows, err := pipeline.ReadPublic(ctx, s.env, sourceRead{s: s, id: id})
	if err != nil {
		return none, err
	}
	if len(rows) == 0 {
		return none, metric.NoStore(nil)
	}
	r := rows[0]
	conn := datasource.Connection{ID: r.ID, Name: r.Name, Kind: r.Kind, Config: r.Config}
	if r.Secret.Valid {
		plain, err := s.secret.Decrypt(ctx, r.Secret.String)
		if err != nil {
			return none, metric.NoStore(&datasource.SecretError{Name: r.Name, Err: err})
		}
		conn.Secret = json.RawMessage(plain)
	}
	return conn, nil
}

// sourceRead is the read of Source.
type sourceRead struct {
	s  *Store
	id datasourceentity.DataSourceID
}

func (sourceRead) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: datasourceentity.Kind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_metric_data_source", CodeOperation: errcode.Read,
	}
}

func (sourceRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r sourceRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]sqlgen.GetSourceRow, error) {
	got, found, err := db.Optional(r.s.q.GetSource(ctx, tx, r.id))
	if err != nil {
		return nil, translate(err)
	}
	if !found {
		return nil, nil
	}
	return []sqlgen.GetSourceRow{got}, nil
}

func timestamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func translate(err error) error {
	return db.TranslateError(err, entity.SessionKind{}.Type(), errcode.Read)
}
