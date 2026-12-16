package imagestore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListSessions reads one page of the sessions that run the image: a session with a kernel
// group of the image. The permission is the READ of the image, and a session the acting user
// may not read is left out before the page is cut. It reads from the standby when the standby
// replayed the write positions of the request and records no audit entry.
func (s *Store) ListSessions(ctx context.Context, id entity.ImageID, in session.SearchInput) (query.Result[session.Session], error) {
	res, err := pipeline.ReadNested(ctx, s.std.Pipeline, sessionListRead{s: s, id: id, in: in})
	if err != nil {
		return query.Result[session.Session]{}, err
	}
	if len(res.Failed) > 0 {
		return query.Result[session.Session]{}, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return query.Result[session.Session]{}, errcode.NewEntity(image.EntityType(), errcode.Search, errcode.NotFound)
	}
	return res.Successes[0], nil
}

type sessionListRead struct {
	s  *Store
	id entity.ImageID
	in session.SearchInput
}

func (sessionListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: image.ListSessionsOperation()}
}

func (sessionListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r sessionListRead) Parents() []entity.ImageID { return []entity.ImageID{r.id} }

// Targets are the sessions of the image; the gate decides the READ of each. It is not called for
// a user that reads every session.
func (r sessionListRead) Targets(ctx context.Context, tx pgx.Tx, _ []entity.ImageID) ([]entity.RuntimeID, error) {
	ids, err := r.s.sessionIDsOf(ctx, tx, r.id)
	if err != nil {
		return nil, err
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r sessionListRead) Read(ctx context.Context, tx pgx.Tx, _ []entity.ImageID, readable pipeline.Readable) ([]query.Result[session.Session], error) {
	order, err := search.Resolve(r.s.sessionSpec, r.s.sessionOrders, r.in.Order)
	if err != nil {
		return nil, err
	}
	// The sessions of the image are a condition of the statement. A user that does not read every
	// session also has the sessions it may read.
	where := search.And(sessionFilterCond(r.in.Filter), search.Exists(schema.KernelGroupsSessionID, search.Eq(schema.KernelGroupsImageID, r.id)))
	if !readable.All {
		ids := make([]entity.SessionID, 0, len(readable.IDs))
		for _, rt := range readable.IDs {
			id, err := entity.As[entity.SessionKind](rt)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		where = search.And(where, search.In(schema.SessionsID, ids))
	}
	res, err := r.s.sessionSearcher.Global(ctx, tx, search.Query{
		Where: where, Order: order, Page: r.in.Page, Columns: sessionColumns(), Skip: r.in.Skip,
	})
	if err != nil {
		return nil, err
	}
	return []query.Result[session.Session]{res}, nil
}

// sessionIDsOf reads the ids of the sessions that have a kernel group of the image.
func (s *Store) sessionIDsOf(ctx context.Context, tx pgx.Tx, id entity.ImageID) ([]entity.SessionID, error) {
	ids, err := s.q.ListImageSessionIDs(ctx, tx, &id)
	if err != nil {
		return nil, db.TranslateError(err, image.EntityType(), errcode.Search)
	}
	return ids, nil
}

// sessionScanner reads the columns of sessionColumns.
type sessionScanner struct{}

func (sessionScanner) Scan(r search.Row) (session.Session, error) {
	var (
		s                                                session.Session
		kind, mode, policy, desired, state, result       string
		tag, callback, networkType                       pgtype.Text
		interpolation                                    []byte
		timeout                                          pgtype.Int4
		requested, started, terminated, created, updated pgtype.Timestamptz
		replica                                          *uuid.UUID
	)
	if err := r.Scan(&s.ID, &s.Name, &kind, &s.Tier, &s.Priority, &s.IsPreemptible, &mode, &s.ClusterSize,
		&tag, &callback, &s.UseSudo, &policy, &interpolation, &timeout, &requested, &networkType, &s.NetworkID,
		&desired, &state, &result, &started, &terminated, &created, &updated, &s.ProjectID, &s.UserID,
		&s.ResourceGroupID, &s.SessionGroupID, &replica); err != nil {
		return session.Session{}, err
	}
	s.Kind, s.ClusterMode, s.AgentSelectionPolicy = session.Kind(kind), session.ClusterMode(mode), session.AgentSelectionPolicy(policy)
	s.DesiredState, s.State, s.Result = session.DesiredState(desired), session.State(state), session.Result(result)
	s.CreatedAt, s.UpdatedAt, s.ReplicaID = created.Time, updated.Time, replica
	if tag.Valid {
		s.Tag = &tag.String
	}
	if callback.Valid {
		s.CallbackURL = &callback.String
	}
	if networkType.Valid {
		t := session.NetworkType(networkType.String)
		s.NetworkType = &t
	}
	if started.Valid {
		s.StartedAt = &started.Time
	}
	if terminated.Valid {
		s.TerminatedAt = &terminated.Time
	}
	if interpolation != nil {
		var in session.Interpolation
		if err := json.Unmarshal(interpolation, &in); err != nil {
			return session.Session{}, err
		}
		s.Interpolation = &in
	}
	if requested.Valid || timeout.Valid {
		b := &session.Batch{}
		if requested.Valid {
			b.RequestedStartsAt = &requested.Time
		}
		if timeout.Valid {
			b.TimeoutSec = &timeout.Int32
		}
		s.Batch = b
	}
	return s, nil
}

func sessionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SessionsID, schema.SessionsName, schema.SessionsSessionType, schema.SessionsTier,
		schema.SessionsPriority, schema.SessionsIsPreemptible, schema.SessionsClusterMode,
		schema.SessionsClusterSize, schema.SessionsTag, schema.SessionsCallbackURL, schema.SessionsUseSudo,
		schema.SessionsAgentSelectionPolicy, schema.SessionsInterpolation, schema.SessionsBatchTimeoutSec,
		schema.SessionsRequestedStartsAt, schema.SessionsNetworkType, schema.SessionsNetworkID,
		schema.SessionsDesiredState, schema.SessionsState, schema.SessionsResult, schema.SessionsStartedAt,
		schema.SessionsTerminatedAt, schema.SessionsCreatedAt, schema.SessionsUpdatedAt,
		schema.SessionsProjectID, schema.SessionsUserID, schema.SessionsResourceGroupID,
		schema.SessionsSessionGroupID, schema.SessionsReplicaID,
	}
}

func sessionOrderMap() search.OrderMap[session.OrderField] {
	return search.OrderMap[session.OrderField]{
		session.OrderCreatedAt:         search.Col(schema.SessionsCreatedAt),
		session.OrderUpdatedAt:         search.Col(schema.SessionsUpdatedAt),
		session.OrderName:              search.Col(schema.SessionsName),
		session.OrderTier:              search.Col(schema.SessionsTier),
		session.OrderPriority:          search.Col(schema.SessionsPriority),
		session.OrderState:             search.Col(schema.SessionsState),
		session.OrderStartedAt:         search.NullableCol(schema.SessionsStartedAt),
		session.OrderTerminatedAt:      search.NullableCol(schema.SessionsTerminatedAt),
		session.OrderRequestedStartsAt: search.NullableCol(schema.SessionsRequestedStartsAt),
	}
}
