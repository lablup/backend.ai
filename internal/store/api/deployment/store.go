package deploymentstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools   *db.Pools
	Gate    *rbacstore.Gate
	Audit   audit.Recorder
	History *history.Writer
	// Positions records the write positions after the commit of a write.
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
	// Graph writes the permission graph node of a deployment.
	Graph *graph.Writer
}

// Store runs the operations of the deployment entity. Build it with New.
type Store struct {
	std     standard.Env
	rows    deploymentRows
	q       *sqlgen.Queries
	history *history.Writer
	// claim writes the ingress frontends of a deployment and defaults reads the default groups.
	claim    *ingressclaim.Writer
	defaults *ingressuse.Writer
	// addresses reads the ingress frontends a deployment shows its address from.
	addresses *ingressaddress.Reader
	spec      *search.Spec
	searcher  *search.Searcher[deployment.Deployment]
	orders    search.OrderMap[deployment.OrderField]

	agentSpec     *search.Spec
	agentSearcher *search.Searcher[deployment.Agent]
	agentOrders   search.OrderMap[deployment.AgentOrder]

	revisionSpec   *search.Spec
	revisionSearch searchOf[deployment.Revision]
	revisionOrders search.OrderMap[deployment.RevisionOrder]

	modelRevisionSearch searchOf[deployment.ModelRevision]

	modelSpec     *search.Spec
	modelSearcher *search.Searcher[deployment.ModelDeployment]
	modelOrders   search.OrderMap[deployment.OrderField]

	tokenSpec   *search.Spec
	tokenSearch searchOf[deployment.AccessToken]
	tokenOrders search.OrderMap[deployment.AccessTokenOrder]

	ruleSpec   *search.Spec
	ruleSearch searchOf[deployment.AutoScalingRule]
	ruleOrders search.OrderMap[deployment.RuleOrder]

	groupSpec     *search.Spec
	groupSearch   searchOf[deployment.Group]
	groupOrders   search.OrderMap[deployment.GroupOrder]
	replicaSpec   *search.Spec
	replicaSearch searchOf[deployment.Replica]
	replicaOrders search.OrderMap[deployment.ReplicaOrder]

	deploymentGroupSpec     *search.Spec
	deploymentGroupSearcher *search.Searcher[deployment.DeploymentGroup]
	deploymentGroupOrders   search.OrderMap[deployment.DeploymentGroupOrder]

	sessionSpec     *search.Spec
	sessionSearcher *search.Searcher[session.Session]
	sessionOrders   search.OrderMap[session.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("deployment store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("deployment store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("deployment store: Audit is required")
	case d.History == nil:
		return nil, errors.New("deployment store: History is required")
	case d.Positions == nil:
		return nil, errors.New("deployment store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("deployment store: Wakeup is required")
	case d.Graph == nil:
		return nil, errors.New("deployment store: Graph is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Deployments,
		Entity:    deployment.Type(),
		ID:        schema.DeploymentsID,
		CreatedAt: schema.DeploymentsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.DomainKind{}.Type():  schema.DeploymentsDomainID,
			entity.ProjectKind{}.Type(): schema.DeploymentsProjectID,
			entity.UserKind{}.Type():    schema.DeploymentsOwnerID,
		},
	})
	if err != nil {
		return nil, err
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:       standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		q:         sqlgen.New(),
		history:   d.History,
		claim:     claim,
		defaults:  ingressuse.New(),
		addresses: ingressaddress.New(),
		spec:      spec,
		searcher:  search.New(spec, deploymentScanner{}),
		orders: search.OrderMap[deployment.OrderField]{
			deployment.OrderCreatedAt:    search.Col(schema.DeploymentsCreatedAt),
			deployment.OrderUpdatedAt:    search.Col(schema.DeploymentsUpdatedAt),
			deployment.OrderName:         search.Col(schema.DeploymentsName),
			deployment.OrderState:        search.Col(schema.DeploymentsState),
			deployment.OrderTerminatedAt: search.NullableCol(schema.DeploymentsTerminatedAt),
		},
	}
	s.rows = deploymentRows{s: s}
	if err := s.initAgents(); err != nil {
		return nil, err
	}
	if err := s.initModelRevisions(); err != nil {
		return nil, err
	}
	if err := s.initModels(); err != nil {
		return nil, err
	}
	if err := s.initRevisions(); err != nil {
		return nil, err
	}
	if err := s.initTokens(); err != nil {
		return nil, err
	}
	if err := s.initRules(); err != nil {
		return nil, err
	}
	if err := s.initGroups(); err != nil {
		return nil, err
	}
	if err := s.initDeploymentGroups(); err != nil {
		return nil, err
	}
	sessionSpec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Sessions, Entity: session.Type(), ID: schema.SessionsID, CreatedAt: schema.SessionsCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s.sessionSpec, s.sessionSearcher, s.sessionOrders = sessionSpec, search.New(sessionSpec, sessionScanner{}), sessionOrderMap()
	return s, nil
}

// toDeployment converts a row of a query.
func toDeployment(r sqlgen.GetDeploymentRow) deployment.Deployment {
	d := deployment.Deployment{
		ID:                   r.ID,
		Name:                 r.Name,
		DomainID:             r.DomainID,
		ProjectID:            r.ProjectID,
		ResourceGroupID:      r.ResourceGroupID,
		CreatorID:            r.CreatorID,
		OwnerID:              r.OwnerID,
		Tags:                 r.Tags,
		DesiredState:         deployment.DesiredState(r.DesiredState),
		State:                deployment.State(r.State),
		ReplicaCount:         r.ReplicaCount,
		OpenToPublic:         r.OpenToPublic,
		Strategy:             r.Strategy,
		StrategySettings:     r.StrategySettings,
		RevisionHistoryLimit: r.RevisionHistoryLimit,
		DeployingTimeoutSecs: r.DeployingTimeoutSeconds,
		AgentSelectionPolicy: deployment.AgentSelectionPolicy(r.AgentSelectionPolicy),
		CreatedAt:            r.CreatedAt.Time,
		UpdatedAt:            r.UpdatedAt.Time,
	}
	if r.ManagedBy.Valid {
		d.ManagedBy = managerOf(&r.ManagedBy.String)
	}
	if r.RoutePort.Valid {
		d.RoutePort = &r.RoutePort.Int32
	}
	if r.TargetRevisionID.Valid {
		d.TargetRevisionID = &r.TargetRevisionID.UUID
	}
	if r.CurrentRevisionID.Valid {
		d.CurrentRevisionID = &r.CurrentRevisionID.UUID
	}
	if r.PrimaryReplicaGroupID.Valid {
		d.PrimaryReplicaGroup = &r.PrimaryReplicaGroupID.UUID
	}
	if r.TargetReplicaGroupID.Valid {
		d.TargetReplicaGroup = &r.TargetReplicaGroupID.UUID
	}
	if r.DesiredReplicaCount.Valid {
		d.DesiredReplicaCount = &r.DesiredReplicaCount.Int32
	}
	if r.TerminatedAt.Valid {
		d.TerminatedAt = &r.TerminatedAt.Time
	}
	return d
}

func managerOf(s *string) *deployment.Manager {
	if s == nil {
		return nil
	}
	m := deployment.Manager(*s)
	return &m
}

// searchColumns are the columns deploymentScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentsID, schema.DeploymentsName, schema.DeploymentsDomainID, schema.DeploymentsProjectID,
		schema.DeploymentsResourceGroupID, schema.DeploymentsCreatorID, schema.DeploymentsOwnerID, schema.DeploymentsTags,
		schema.DeploymentsDesiredState, schema.DeploymentsState, schema.DeploymentsTargetRevisionID,
		schema.DeploymentsPrimaryReplicaGroupID, schema.DeploymentsTargetReplicaGroupID, schema.DeploymentsReplicaCount,
		schema.DeploymentsDesiredReplicaCount,
		schema.DeploymentsStrategy, schema.DeploymentsStrategySettings, schema.DeploymentsRevisionHistoryLimit,
		schema.DeploymentsDeployingTimeoutSeconds, schema.DeploymentsAgentSelectionPolicy, schema.DeploymentsManagedBy,
		schema.DeploymentsCreatedAt,
		schema.DeploymentsUpdatedAt, schema.DeploymentsTerminatedAt,
	}
}

// deploymentScanner reads a row of deployments.
type deploymentScanner struct{}

func (deploymentScanner) Scan(r search.Row) (deployment.Deployment, error) {
	var d deployment.Deployment
	var desired, state, policy string
	var creator *entity.UserID
	var managedBy *string
	if err := r.Scan(
		&d.ID, &d.Name, &d.DomainID, &d.ProjectID, &d.ResourceGroupID, &creator, &d.OwnerID, &d.Tags,
		&desired, &state, &d.TargetRevisionID, &d.PrimaryReplicaGroup, &d.TargetReplicaGroup, &d.ReplicaCount,
		&d.DesiredReplicaCount, &d.Strategy, &d.StrategySettings, &d.RevisionHistoryLimit,
		&d.DeployingTimeoutSecs, &policy, &managedBy, &d.CreatedAt, &d.UpdatedAt, &d.TerminatedAt,
	); err != nil {
		return deployment.Deployment{}, err
	}
	d.CreatorID, d.ManagedBy = creator, managerOf(managedBy)
	d.DesiredState, d.State = deployment.DesiredState(desired), deployment.State(state)
	d.AgentSelectionPolicy = deployment.AgentSelectionPolicy(policy)
	return d, nil
}
