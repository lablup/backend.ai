package sessionstore

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/common/vfoldermount"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	Graph    *graph.Writer
	History  *history.Writer
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the session entity. Build it with New.
type Store struct {
	std  standard.Env
	gate *rbacstore.Gate
	// reader reads the permissions of a user of a session who is not the acting user.
	reader  *rbacstore.Reader
	rows    sessionRows
	graph   *graph.Writer
	history *history.Writer
	objects *runtimeobject.Writer
	// mounts reads what decides how a user mounts a vfolder.
	mounts   *vfoldermount.Reader
	profiles *sessionprofile.Reader
	claim    *ingressclaim.Writer
	devices  *devicecount.Store
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[session.Session]
	orders   search.OrderMap[session.OrderField]

	appRequestSpec     *search.Spec
	appRequestSearcher *search.Searcher[session.AppRequest]
	appRequestOrders   search.OrderMap[session.AppRequestOrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("session store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("session store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("session store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("session store: Graph is required")
	case d.History == nil:
		return nil, errors.New("session store: History is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("session store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("session store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Sessions,
		Entity:    session.Type(),
		ID:        schema.SessionsID,
		CreatedAt: schema.SessionsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.ProjectKind{}.Type(): schema.SessionsProjectID,
			entity.UserKind{}.Type():    schema.SessionsUserID,
		},
	})
	if err != nil {
		return nil, err
	}
	appRequestSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SessionAppRequests,
		Entity:    session.Type(),
		ID:        schema.SessionAppRequestsID,
		CreatedAt: schema.SessionAppRequestsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{session.Type(): schema.SessionAppRequestsSessionID},
	})
	if err != nil {
		return nil, err
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	s := &Store{
		gate:               d.Pipeline.Gate,
		reader:             rbacstore.NewReader(),
		std:                standard.Env{Pipeline: d.Pipeline, History: d.History, Wakeup: d.Wakeup},
		graph:              d.Graph,
		history:            d.History,
		objects:            runtimeobject.New(),
		claim:              claim,
		devices:            devicecount.New(),
		q:                  sqlgen.New(),
		mounts:             vfoldermount.New(),
		profiles:           sessionprofile.New(),
		spec:               spec,
		searcher:           search.New(spec, sessionScanner{}),
		appRequestSpec:     appRequestSpec,
		appRequestSearcher: search.New(appRequestSpec, appRequestScanner{}),
		appRequestOrders: search.OrderMap[session.AppRequestOrderField]{
			session.AppRequestOrderCreatedAt: search.Col(schema.SessionAppRequestsCreatedAt),
		},
		orders: search.OrderMap[session.OrderField]{
			session.OrderCreatedAt:         search.Col(schema.SessionsCreatedAt),
			session.OrderUpdatedAt:         search.Col(schema.SessionsUpdatedAt),
			session.OrderName:              search.Col(schema.SessionsName),
			session.OrderTier:              search.Col(schema.SessionsTier),
			session.OrderPriority:          search.Col(schema.SessionsPriority),
			session.OrderState:             search.Col(schema.SessionsState),
			session.OrderStartedAt:         search.NullableCol(schema.SessionsStartedAt),
			session.OrderTerminatedAt:      search.NullableCol(schema.SessionsTerminatedAt),
			session.OrderRequestedStartsAt: search.NullableCol(schema.SessionsRequestedStartsAt),
		},
	}
	s.rows = sessionRows{s: s}
	return s, nil
}

// toSession converts a row of a query. The row types of the queries have the same fields.
func toSession(r sqlgen.GetSessionRow) (session.Session, error) {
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

// searchColumns are the columns sessionScanner reads, in order.
func searchColumns() []schema.AnyCol {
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

// sessionScanner reads a row of sessions.
type sessionScanner struct{}

func (sessionScanner) Scan(r search.Row) (session.Session, error) {
	var (
		row     sqlgen.GetSessionRow
		replica *uuid.UUID
	)
	if err := r.Scan(&row.ID, &row.Name, &row.SessionType, &row.Tier, &row.Priority, &row.IsPreemptible,
		&row.ClusterMode, &row.ClusterSize, &row.Tag, &row.CallbackUrl, &row.UseSudo, &row.AgentSelectionPolicy,
		&row.Interpolation, &row.BatchTimeoutSec, &row.RequestedStartsAt, &row.NetworkType, &row.NetworkID,
		&row.DesiredState, &row.State, &row.Result, &row.StartedAt, &row.TerminatedAt, &row.CreatedAt,
		&row.UpdatedAt, &row.ProjectID, &row.UserID, &row.ResourceGroupID, &row.SessionGroupID, &replica); err != nil {
		return session.Session{}, err
	}
	if replica != nil {
		row.ReplicaID = uuid.NullUUID{UUID: *replica, Valid: true}
	}
	return toSession(row)
}
