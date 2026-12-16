package agentstore

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// sessionIDScanner reads the id of a row of sessions. SearchSessions reads the rest by id.
type sessionIDScanner struct{}

func (sessionIDScanner) Scan(r search.Row) (entity.SessionID, error) {
	var id entity.SessionID
	err := r.Scan(&id)
	return id, err
}

// SearchSessions reads one page of the sessions that have a current kernel on any of the
// agents. The caller needs the READ of the sessions in the scope of every agent. It reads from
// the standby when the standby replayed the write positions of the request and records no
// audit entry.
func (s *Store) SearchSessions(ctx context.Context, agents []entity.AgentID, in session.SearchInput) (query.Result[session.Session], error) {
	if len(agents) == 0 {
		return query.Result[session.Session]{}, agent.Invalid(errcode.Search, "a search of sessions names at least one agent")
	}
	return pipeline.Read(ctx, s.std.Pipeline, sessionsRead{s: s, agents: agents, in: in})
}

type sessionsRead struct {
	s      *Store
	agents []entity.AgentID
	in     session.SearchInput
}

func (r sessionsRead) Requirement() rbac.Requirement {
	scopes := make([]entity.RuntimeID, len(r.agents))
	for i, id := range r.agents {
		scopes[i] = id.Runtime()
	}
	return rbac.ScopeRequirement{Op: agent.SearchSessionsOperation(), Scopes: scopes}
}

func (sessionsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r sessionsRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[session.Session], error) {
	s := r.s
	order, err := search.Resolve(s.sessionSpec, s.sessionOrders, r.in.Order)
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	ids, err := s.sessionSearcher.Scoped(ctx, tx, g.Scopes, search.Query{
		Where: sessionCond(r.in.Filter), Order: order, Page: r.in.Page, Skip: r.in.Skip,
		Columns: []schema.AnyCol{schema.SessionsID},
	})
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	out := query.Result[session.Session]{Total: ids.Total, HasNext: ids.HasNext, HasPrevious: ids.HasPrevious}
	if len(ids.Items) == 0 {
		return out, nil
	}
	raw := make([]uuid.UUID, len(ids.Items))
	for i, id := range ids.Items {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListSessionsByID(ctx, tx, raw)
	if err != nil {
		return out, db.TranslateError(err, session.Type(), errcode.Search)
	}
	byID := make(map[entity.SessionID]session.Session, len(rows))
	for _, row := range rows {
		v, err := toSession(row)
		if err != nil {
			return out, err
		}
		byID[v.ID] = v
	}
	out.Items = make([]session.Session, 0, len(ids.Items))
	for _, id := range ids.Items {
		if v, ok := byID[id]; ok {
			out.Items = append(out.Items, v)
		}
	}
	return out, nil
}

func toSession(r sqlgen.ListSessionsByIDRow) (session.Session, error) {
	s := session.Session{
		ID:                   r.ID,
		Name:                 r.Name,
		Kind:                 session.Kind(r.SessionType),
		Tier:                 r.Tier,
		Priority:             r.Priority,
		IsPreemptible:        r.IsPreemptible,
		ClusterMode:          session.ClusterMode(r.ClusterMode),
		ClusterSize:          r.ClusterSize,
		UseSudo:              r.UseSudo,
		AgentSelectionPolicy: session.AgentSelectionPolicy(r.AgentSelectionPolicy),
		NetworkID:            r.NetworkID,
		DesiredState:         session.DesiredState(r.DesiredState),
		State:                session.State(r.State),
		Result:               session.Result(r.Result),
		CreatedAt:            r.CreatedAt.Time,
		UpdatedAt:            r.UpdatedAt.Time,
		ProjectID:            r.ProjectID,
		UserID:               r.UserID,
		ResourceGroupID:      r.ResourceGroupID,
		SessionGroupID:       r.SessionGroupID,
	}
	if r.Tag.Valid {
		s.Tag = &r.Tag.String
	}
	if r.CallbackUrl.Valid {
		s.CallbackURL = &r.CallbackUrl.String
	}
	if r.NetworkType.Valid {
		t := session.NetworkType(r.NetworkType.String)
		s.NetworkType = &t
	}
	if r.StartedAt.Valid {
		s.StartedAt = &r.StartedAt.Time
	}
	if r.TerminatedAt.Valid {
		s.TerminatedAt = &r.TerminatedAt.Time
	}
	if r.ReplicaID.Valid {
		id := r.ReplicaID.UUID
		s.ReplicaID = &id
	}
	if r.Interpolation != nil {
		var in session.Interpolation
		if err := json.Unmarshal(r.Interpolation, &in); err != nil {
			return session.Session{}, err
		}
		s.Interpolation = &in
	}
	if r.RequestedStartsAt.Valid || r.BatchTimeoutSec.Valid {
		b := &session.Batch{}
		if r.RequestedStartsAt.Valid {
			b.RequestedStartsAt = &r.RequestedStartsAt.Time
		}
		if r.BatchTimeoutSec.Valid {
			b.TimeoutSec = &r.BatchTimeoutSec.Int32
		}
		s.Batch = b
	}
	return s, nil
}

// sessionCond turns a session filter into a condition: the conditions that are set apply
// together.
func sessionCond(f session.Filter) search.Cond {
	var cs []search.Cond
	add := func(c search.Cond) { cs = append(cs, c) }
	if f.EntityID != nil {
		add(sessionUUIDCond(schema.SessionsID, *f.EntityID, false))
	}
	if f.Name != nil {
		add(search.Match(schema.SessionsName, *f.Name))
	}
	if f.Kind != nil {
		add(enumCond(schema.SessionsSessionType, f.Kind, false))
	}
	if f.IsPreemptible != nil {
		add(search.Eq(schema.SessionsIsPreemptible, *f.IsPreemptible))
	}
	if f.Tag != nil {
		add(search.MatchNullable(schema.SessionsTag, *f.Tag))
	}
	if f.State != nil {
		add(enumCond(schema.SessionsState, f.State, false))
	}
	if f.DesiredState != nil {
		add(enumCond(schema.SessionsDesiredState, f.DesiredState, false))
	}
	if f.Result != nil {
		add(enumCond(schema.SessionsResult, f.Result, false))
	}
	if f.NetworkType != nil {
		add(enumCond(schema.SessionsNetworkType, f.NetworkType, true))
	}
	if f.NetworkID != nil {
		add(sessionUUIDCond(schema.SessionsNetworkID, *f.NetworkID, true))
	}
	if f.ProjectID != nil {
		add(sessionUUIDCond(schema.SessionsProjectID, *f.ProjectID, false))
	}
	if f.UserID != nil {
		add(sessionUUIDCond(schema.SessionsUserID, *f.UserID, true))
	}
	if f.ResourceGroupID != nil {
		add(sessionUUIDCond(schema.SessionsResourceGroupID, *f.ResourceGroupID, false))
	}
	if f.SessionGroupID != nil {
		add(sessionUUIDCond(schema.SessionsSessionGroupID, *f.SessionGroupID, true))
	}
	if f.ReplicaID != nil {
		add(plainUUIDCond(schema.SessionsReplicaID, *f.ReplicaID, true))
	}
	for _, t := range []struct {
		col      schema.Col[time.Time]
		f        *query.TimeFilter
		nullable bool
	}{
		{schema.SessionsRequestedStartsAt, f.RequestedStartsAt, true}, {schema.SessionsStartedAt, f.StartedAt, true},
		{schema.SessionsTerminatedAt, f.TerminatedAt, true}, {schema.SessionsCreatedAt, f.CreatedAt, false},
		{schema.SessionsUpdatedAt, f.UpdatedAt, false},
	} {
		if t.f != nil {
			add(timeCond(t.col, *t.f, t.nullable))
		}
	}
	for _, n := range []struct {
		col      schema.Col[int32]
		f        *query.IntFilter
		nullable bool
	}{
		{schema.SessionsTier, f.Tier, false}, {schema.SessionsPriority, f.Priority, false},
		{schema.SessionsClusterSize, f.ClusterSize, false}, {schema.SessionsBatchTimeoutSec, f.BatchTimeoutSec, true},
	} {
		if n.f != nil {
			add(intCond(n.col, *n.f, n.nullable))
		}
	}
	if f.Labels != nil {
		add(search.Labels(session.Type(), *f.Labels))
	}
	if f.And != nil {
		add(search.And(sessionConds(f.And)...))
	}
	if f.Or != nil {
		add(search.Or(sessionConds(f.Or)...))
	}
	if f.Not != nil {
		add(search.Not(search.Or(sessionConds(f.Not)...)))
	}
	return search.And(cs...)
}

func sessionConds(fs []session.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = sessionCond(f)
	}
	return out
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL matches a
// not condition on its NULL rows too.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, notCond(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, enumAnyOf(col, f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// notCond is the not of c on col: a column that may be NULL matches its NULL rows too.
func notCond[T comparable](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// timeCond turns a time filter on col into a condition. The NotEquals of a column that may be
// NULL matches its NULL rows too.
func timeCond(col schema.Col[time.Time], f query.TimeFilter, nullable bool) search.Cond {
	if !nullable || f.NotEquals == nil {
		return search.Time(col, f)
	}
	not := notCond(col, search.Time(col, query.TimeFilter{Equals: f.NotEquals}), true)
	f.NotEquals = nil
	if f == (query.TimeFilter{}) {
		return not
	}
	return search.And(search.Time(col, f), not)
}

// intCond turns an integer filter on col into a condition. The not operators of a column that
// may be NULL match its NULL rows too.
func intCond(col schema.Col[int32], f query.IntFilter, nullable bool) search.Cond {
	if !nullable || (f.NotEquals == nil && f.NotIn == nil) {
		return search.Int(col, f)
	}
	var cs []search.Cond
	if f.NotEquals != nil {
		cs = append(cs, notCond(col, search.Int(col, query.IntFilter{Equals: f.NotEquals}), true))
		f.NotEquals = nil
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, search.Int(col, query.IntFilter{In: f.NotIn}), true))
		f.NotIn = nil
	}
	if !f.IsEmpty() {
		cs = append(cs, search.Int(col, f))
	}
	return search.And(cs...)
}

// sessionUUIDCond turns a UUID filter on a typed id column into a condition.
func sessionUUIDCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	return uuidCondOf(col, f, entity.NewID[K], nullable)
}

// plainUUIDCond turns a UUID filter on a uuid column into a condition.
func plainUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter, nullable bool) search.Cond {
	return uuidCondOf(col, f, func(id uuid.UUID) uuid.UUID { return id }, nullable)
}

func uuidCondOf[T comparable](col schema.Col[T], f query.UUIDFilter, wrap func(uuid.UUID) T, nullable bool) search.Cond {
	anyOf := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, wrap(id))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, wrap(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, notCond(col, search.Eq(col, wrap(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(anyOf(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, search.Or(anyOf(f.NotIn)...), nullable))
	}
	return search.And(cs...)
}
