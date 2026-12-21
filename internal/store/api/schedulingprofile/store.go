package schedulingprofilestore

import (
	"context"
	"errors"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/schedulingprofile/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ExtensionLists tells whether the list of the acting user shows the disabled entity
// extensions. The store of the enabled states (internal/store/api/entityext) is one.
type ExtensionLists interface {
	ListsAll(ctx context.Context) (bool, error)
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	Wakeup    standard.Waker
	// Kinds are the registries of the schedulers and the agent selectors.
	Kinds schedulingprofile.Kinds
	Lists ExtensionLists
}

// Store runs the operations of the scheduling profile. Build it with New.
type Store struct {
	std      standard.Env
	rows     profileRows
	global   entity.RuntimeID
	kinds    schedulingprofile.Kinds
	lists    ExtensionLists
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[schedulingprofile.Profile]
	orders   search.OrderMap[schedulingprofile.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("scheduling profile store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("scheduling profile store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("scheduling profile store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("scheduling profile store: Graph is required")
	case d.History == nil:
		return nil, errors.New("scheduling profile store: History is required")
	case d.Positions == nil:
		return nil, errors.New("scheduling profile store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("scheduling profile store: Wakeup is required")
	case d.Kinds.Schedulers == nil || d.Kinds.AgentSelectors == nil:
		return nil, errors.New("scheduling profile store: Kinds is required")
	case d.Lists == nil:
		return nil, errors.New("scheduling profile store: Lists is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SchedulingProfiles,
		Entity:    schedulingprofile.Type(),
		ID:        schema.SchedulingProfilesID,
		CreatedAt: schema.SchedulingProfilesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		global:   d.Gate.GlobalID(),
		kinds:    d.Kinds,
		lists:    d.Lists,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, profileScanner{}),
		orders: search.OrderMap[schedulingprofile.OrderField]{
			schedulingprofile.OrderCreatedAt: search.Col(schema.SchedulingProfilesCreatedAt),
			schedulingprofile.OrderName:      search.Col(schema.SchedulingProfilesName),
		},
	}
	s.rows = profileRows{s: s}
	return s, nil
}

// ListSchedulers describes the schedulers a profile may name. The list of a superadmin shows
// the disabled ones too.
func (s *Store) ListSchedulers(ctx context.Context) ([]entityext.Description, error) {
	all, err := s.lists.ListsAll(ctx)
	if err != nil {
		return nil, err
	}
	return s.kinds.Schedulers.List(all), nil
}

// ListAgentSelectors describes the agent selectors a profile may name.
func (s *Store) ListAgentSelectors(ctx context.Context) ([]entityext.Description, error) {
	all, err := s.lists.ListsAll(ctx)
	if err != nil {
		return nil, err
	}
	return s.kinds.AgentSelectors.List(all), nil
}

// profileColumns are the columns profileScanner reads, in order.
func profileColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SchedulingProfilesID, schema.SchedulingProfilesName, schema.SchedulingProfilesScheduler,
		schema.SchedulingProfilesSchedulerSettings, schema.SchedulingProfilesAgentSelector,
		schema.SchedulingProfilesAgentSelectorSettings, schema.SchedulingProfilesPendingTimeoutSeconds,
		schema.SchedulingProfilesAllowFractionalResourceFragmentation, schema.SchedulingProfilesDefaultTier,
		schema.SchedulingProfilesDefaultPriority, schema.SchedulingProfilesDefaultIsPreemptible,
		schema.SchedulingProfilesDefaultAgentSelectionPolicy, schema.SchedulingProfilesCudaShareUnitMemory,
		schema.SchedulingProfilesHandlerOptions,
		schema.SchedulingProfilesDeploymentDefaultAgentSelectionPolicy,
		schema.SchedulingProfilesDeploymentDefaultDeployingTimeoutSeconds,
		schema.SchedulingProfilesDeploymentRouteCleanupTargetStatuses, schema.SchedulingProfilesPreemptionEnabled,
		schema.SchedulingProfilesPreemptionOrder, schema.SchedulingProfilesPreemptionMode,
		schema.SchedulingProfilesPreemptionMinRuntimeSeconds, schema.SchedulingProfilesPreemptionVictimScope,
		schema.SchedulingProfilesFairShareHalfLifeDays, schema.SchedulingProfilesFairShareLookbackDays,
		schema.SchedulingProfilesFairShareDefaultWeight, schema.SchedulingProfilesCreatedAt,
		schema.SchedulingProfilesUpdatedAt,
	}
}

// profileScanner reads a row of scheduling_profiles. The weights of the slots are read by
// profileRows.Fill.
type profileScanner struct{}

func (profileScanner) Scan(r search.Row) (schedulingprofile.Profile, error) {
	var (
		p                                 schedulingprofile.Profile
		schedulerSettings, selectorConfig []byte
		handler                           []byte
		tier, priority, timeout           int32
		halfLife, lookback                int32
		statuses                          []string
		weight                            pgtype.Numeric
		agentPolicy, depPolicy            string
		order, mode, victim               string
	)
	if err := r.Scan(&p.ID, &p.Name, &p.Scheduler, &schedulerSettings, &p.AgentSelector, &selectorConfig,
		&p.PendingTimeoutSeconds, &p.AllowFractionalResourceFragmentation, &tier, &priority, &p.DefaultIsPreemptible,
		&agentPolicy, &p.CudaShareUnitMemory, &handler, &depPolicy, &timeout, &statuses, &p.Preemption.Enabled, &order, &mode,
		&p.Preemption.MinRuntimeSeconds, &victim, &halfLife, &lookback, &weight, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return schedulingprofile.Profile{}, err
	}
	var err error
	if p.SchedulerSettings, err = entityext.NewSettings(schedulerSettings); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if p.AgentSelectorSettings, err = entityext.NewSettings(selectorConfig); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if p.HandlerOptions, err = entityext.NewSettings(handler); err != nil {
		return schedulingprofile.Profile{}, err
	}
	p.DefaultTier, p.DefaultPriority = int(tier), int(priority)
	p.DefaultAgentSelectionPolicy = schedulingprofile.AgentSelectionPolicy(agentPolicy)
	p.Preemption.Order = schedulingprofile.PreemptionOrder(order)
	p.Preemption.Mode = schedulingprofile.PreemptionMode(mode)
	p.Preemption.VictimScope = schedulingprofile.VictimScope(victim)
	p.FairShare = schedulingprofile.FairShare{HalfLifeDays: int(halfLife), LookbackDays: int(lookback), DefaultWeight: numericText(weight)}
	p.Deployment = schedulingprofile.Deployment{
		DefaultAgentSelectionPolicy:    schedulingprofile.AgentSelectionPolicy(depPolicy),
		DefaultDeployingTimeoutSeconds: int(timeout),
		RouteCleanupTargetStatuses:     routeStatuses(statuses),
	}
	return p, nil
}

// toProfile converts a row of GetSchedulingProfile. The weights are read apart.
func toProfile(r sqlgen.GetSchedulingProfileRow) (schedulingprofile.Profile, error) {
	var err error
	p := schedulingprofile.Profile{
		ID: r.ID, Name: r.Name, Scheduler: r.Scheduler, AgentSelector: r.AgentSelector,
		PendingTimeoutSeconds:                r.PendingTimeoutSeconds,
		AllowFractionalResourceFragmentation: r.AllowFractionalResourceFragmentation,
		DefaultTier:                          int(r.DefaultTier),
		DefaultPriority:                      int(r.DefaultPriority),
		DefaultIsPreemptible:                 r.DefaultIsPreemptible,
		DefaultAgentSelectionPolicy:          schedulingprofile.AgentSelectionPolicy(r.DefaultAgentSelectionPolicy),
		CudaShareUnitMemory:                  r.CudaShareUnitMemory,
		Preemption: schedulingprofile.Preemption{
			Enabled:           r.PreemptionEnabled,
			Order:             schedulingprofile.PreemptionOrder(r.PreemptionOrder),
			Mode:              schedulingprofile.PreemptionMode(r.PreemptionMode),
			MinRuntimeSeconds: r.PreemptionMinRuntimeSeconds,
			VictimScope:       schedulingprofile.VictimScope(r.PreemptionVictimScope),
		},
		FairShare: schedulingprofile.FairShare{
			HalfLifeDays: int(r.FairShareHalfLifeDays), LookbackDays: int(r.FairShareLookbackDays),
			DefaultWeight: r.FairShareDefaultWeight,
		},
		Deployment: schedulingprofile.Deployment{
			DefaultAgentSelectionPolicy:    schedulingprofile.AgentSelectionPolicy(r.DeploymentDefaultAgentSelectionPolicy),
			DefaultDeployingTimeoutSeconds: int(r.DeploymentDefaultDeployingTimeoutSeconds),
			RouteCleanupTargetStatuses:     routeStatuses(r.DeploymentRouteCleanupTargetStatuses),
		},
		CreatedAt: r.CreatedAt.Time,
		UpdatedAt: r.UpdatedAt.Time,
	}
	if p.SchedulerSettings, err = entityext.NewSettings(r.SchedulerSettings); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if p.AgentSelectorSettings, err = entityext.NewSettings(r.AgentSelectorSettings); err != nil {
		return schedulingprofile.Profile{}, err
	}
	if p.HandlerOptions, err = entityext.NewSettings(r.HandlerOptions); err != nil {
		return schedulingprofile.Profile{}, err
	}
	return p, nil
}

func routeStatuses(in []string) []schedulingprofile.RouteHealthStatus {
	out := make([]schedulingprofile.RouteHealthStatus, len(in))
	for i, s := range in {
		out[i] = schedulingprofile.RouteHealthStatus(s)
	}
	return out
}

// numericText writes a numeric as the text of PostgreSQL: the digits with the scale the
// value was stored with.
func numericText(n pgtype.Numeric) string {
	if !n.Valid || n.Int == nil {
		return "0"
	}
	digits := new(big.Int).Abs(n.Int).String()
	sign := ""
	if n.Int.Sign() < 0 {
		sign = "-"
	}
	if n.Exp >= 0 {
		return sign + digits + strings.Repeat("0", int(n.Exp))
	}
	scale := int(-n.Exp)
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale-len(digits)+1) + digits
	}
	return sign + digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
}
