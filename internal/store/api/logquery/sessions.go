package logquerystore

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/logquery/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/sessionpage"
)

// decision is the answer of a decision.
type decision = datasource.DecidedSources[sessionlog.Grant]

// AuthorizeSessionLogs decides the query of session logs of req for the acting user and returns
// what it allows with the log data sources.
func (s *Store) AuthorizeSessionLogs(ctx context.Context, req sessionlog.Request) (decision, error) {
	switch req.Scope.Kind {
	case sessionlog.ScopeSession, sessionlog.ScopeDeployment:
		return pipeline.Authorize(ctx, s.env, entityRead{s: s, req: req})
	case sessionlog.ScopeUser:
		return pipeline.Authorize(ctx, s.env, &scopeRead{s: s, req: req, kind: sessionpage.OfUser})
	case sessionlog.ScopeProject:
		return pipeline.Authorize(ctx, s.env, &scopeRead{s: s, req: req, kind: sessionpage.OfProject})
	case sessionlog.ScopeDomain:
		return pipeline.Authorize(ctx, s.env, &scopeRead{s: s, req: req, kind: sessionpage.OfDomain})
	case sessionlog.ScopeGlobal:
		return pipeline.Authorize(ctx, s.env, globalRead{s: s})
	}
	return decision{}, sessionlog.Invalid(fmt.Sprintf("%q is not a kind of scope", string(req.Scope.Kind)))
}

// sessionReadOp is the READ of each session.
func sessionReadOp() rbac.BulkOp {
	return rbac.BulkOp{Operation: sessionlog.NewReadOperation(sessionlog.ScopeSession)}
}

// decided adds the log data sources, read in tx, to the grant.
func (s *Store) decided(ctx context.Context, tx pgx.Tx, g sessionlog.Grant) (decision, error) {
	sources, err := s.logSources(ctx, tx)
	return decision{Grant: g, Sources: sources}, err
}

// entityRead is the decision of a session or a deployment scope: its READ.
type entityRead struct {
	s   *Store
	req sessionlog.Request
}

func (r entityRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: rbac.SingleOp{Operation: sessionlog.NewReadOperation(r.req.Scope.Kind)}, ID: r.req.Scope.Runtime()}
}

// ReadTarget is the primary: the kernels of a session that just started are read.
func (entityRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r entityRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Readable) (decision, error) {
	var grant sessionlog.Grant
	if r.req.Scope.Kind == sessionlog.ScopeSession {
		defaults, err := r.s.defaults(ctx, tx, entity.NewID[entity.SessionKind](r.req.Scope.ID))
		if err != nil {
			return decision{}, err
		}
		grant.Defaults = &defaults
		kernels := r.req.Kernels
		if len(kernels) == 0 {
			kernels = defaults.MainKernels
		}
		grant.Stored, err = r.s.stored(ctx, tx, storedRead{
			session: entity.NewID[entity.SessionKind](r.req.Scope.ID), kernels: kernels, maxBytes: r.req.MaxStoredBytes,
		})
		if err != nil {
			return decision{}, err
		}
		// A stored output answers the query alone: no log data source is read.
		if len(grant.Stored) > 0 {
			return decision{Grant: grant}, nil
		}
	}
	return r.s.decided(ctx, tx, grant)
}

// storedRead is what stored reads: the kernels of one session, and the limit of Request.
type storedRead struct {
	session  entity.SessionID
	kernels  []entity.KernelID
	maxBytes int64
}

// stored reads the stored output of those of the kernels that are of the session. The outputs of
// two or more kernels over the limit are refused before any is read.
func (s *Store) stored(ctx context.Context, tx pgx.Tx, r storedRead) ([]sessionlog.StoredLog, error) {
	ids := make([]uuid.UUID, len(r.kernels))
	for i, k := range r.kernels {
		ids[i] = k.UUID()
	}
	size, err := s.q.LogStoredSize(ctx, tx, sqlgen.LogStoredSizeParams{SessionID: r.session, KernelIds: ids})
	if err != nil {
		return nil, translate(err)
	}
	if r.maxBytes > 0 && size.Kernels > 1 && size.Bytes > r.maxBytes {
		return nil, sessionlog.Invalid(fmt.Sprintf(
			"the stored logs of the kernels are over %d bytes: query fewer kernel ids", r.maxBytes))
	}
	rows, err := s.q.LogStoredOutputs(ctx, tx, sqlgen.LogStoredOutputsParams{SessionID: r.session, KernelIds: ids})
	if err != nil {
		return nil, translate(err)
	}
	var out []sessionlog.StoredLog
	for _, row := range rows {
		out = append(out, sessionlog.StoredLog{Kernel: entity.NewFieldID[entity.KernelKind](row.ID), Content: row.ContainerLog})
	}
	return out, nil
}

// defaults reads the SessionDefaults of the session, empty for one that does not exist.
func (s *Store) defaults(ctx context.Context, tx pgx.Tx, id entity.SessionID) (sessionlog.SessionDefaults, error) {
	var out sessionlog.SessionDefaults
	times, err := s.q.LogSessionTimes(ctx, tx, id)
	if err != nil {
		return out, translate(err)
	}
	for _, row := range times {
		out.CreatedAt, out.EndedAt = row.CreatedAt.Time, timeOf(row.TerminatedAt)
	}
	kernels, err := s.q.LogMainKernels(ctx, tx, id)
	if err != nil {
		return out, translate(err)
	}
	for _, k := range kernels {
		out.MainKernels = append(out.MainKernels, entity.NewFieldID[entity.KernelKind](k))
	}
	return out, nil
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// scopeRead is the decision of a user, project or domain scope: the READ of sessions in the
// scope, else the sessions of the scope the acting user may read.
type scopeRead struct {
	s    *Store
	req  sessionlog.Request
	kind sessionpage.Kind
	// sessionless are the deployments Second listed.
	sessionless []entity.DeploymentID
}

func (r *scopeRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: rbac.ScopeOp(sessionReadOp()), Scopes: []entity.RuntimeID{r.req.Scope.Runtime()}}
}

func (*scopeRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Candidates are the sessions of the scope that lived in the time of the query, from the newest.
// A scope with more than Request.MaxScanned sessions to decide is refused.
func (r *scopeRead) Candidates() pipeline.Candidates {
	return pipeline.Candidates{
		Op:       sessionReadOp(),
		Pages:    r.s.sessions.Pages(sessionpage.Scope{Kind: r.kind, ID: r.req.Scope.ID, Since: r.req.Since, Until: r.req.Until}),
		PageSize: r.s.page, MaxAllowed: r.req.MaxSessions, MaxDecided: r.req.MaxScanned,
		OverDecided: sessionlog.Invalid(fmt.Sprintf(
			"the scope has over %d sessions in the time of the query: query a shorter time or a smaller scope", r.req.MaxScanned)),
	}
}

// Second decides the deployments of the scope whose replicas run without a session.
func (r *scopeRead) Second(ctx context.Context, tx pgx.Tx) (*pipeline.Second, error) {
	scope := sessionpage.Scope{Kind: r.kind, ID: r.req.Scope.ID, Since: r.req.Since, Until: r.req.Until}
	ids, err := r.s.sessions.SessionlessDeployments(ctx, tx, scope, r.req.MaxScanned+1)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	if len(ids) > r.req.MaxScanned {
		return nil, sessionlog.Invalid(fmt.Sprintf(
			"the scope has over %d deployments: query a smaller scope", r.req.MaxScanned))
	}
	r.sessionless = ids
	op := sessionlog.NewReadOperation(sessionlog.ScopeDeployment)
	return &pipeline.Second{
		Requirement: rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: op}, Scopes: []entity.RuntimeID{r.req.Scope.Runtime()}},
		Candidates: pipeline.Candidates{
			Op: rbac.BulkOp{Operation: op}, Pages: &sessionpage.List{IDs: ids},
			PageSize: r.s.page, MaxAllowed: len(ids), MaxDecided: r.req.MaxScanned,
		},
	}, nil
}

func (r *scopeRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (decision, error) {
	if len(readable.IDs) > r.req.MaxSessions {
		return decision{}, sessionlog.Invalid(fmt.Sprintf(
			"you read only some sessions of the scope and they are over %d: query a smaller scope", r.req.MaxSessions))
	}
	sessions, err := sessionpage.IDs(readable.IDs)
	if err != nil {
		return decision{}, err
	}
	grant := sessionlog.Grant{Partial: !readable.All, Sessions: sessions}
	switch second := readable.Second; {
	case second == nil:
	case !second.All:
		grant.Deployments, grant.Hidden = sessionpage.Split(r.sessionless, second.IDs)
	case grant.Partial:
		grant.Deployments = r.sessionless
	}
	return r.s.decided(ctx, tx, grant)
}

// globalRead is the decision of the global scope: a superadmin or a monitor.
type globalRead struct{ s *Store }

func (globalRead) Requirement() rbac.Requirement {
	return rbac.MonitorReadRequirement{Op: rbac.MonitorReadOp(sessionReadOp())}
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Candidates are none, so that Read answers a refusal with the error of the log query.
func (globalRead) Candidates() pipeline.Candidates {
	return pipeline.Candidates{Op: sessionReadOp(), Pages: sessionpage.Empty{}, PageSize: 1, MaxAllowed: 1, MaxDecided: 1}
}

func (r globalRead) Read(ctx context.Context, tx pgx.Tx, readable pipeline.Readable) (decision, error) {
	if !readable.All {
		return decision{}, sessionlog.Forbidden()
	}
	return r.s.decided(ctx, tx, sessionlog.Grant{})
}
