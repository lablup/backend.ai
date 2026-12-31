package sessiontemplatestore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/sessiontemplate/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	History   *history.Writer
	Positions *writepos.Recorder
	// Wakeup is passed to the standard operations; the session template has no reconciler.
	Wakeup standard.Waker
}

// Store runs the operations of the session template entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     sessionTemplateRows
	q        *sqlgen.Queries
	graph    *graph.Writer
	spec     *search.Spec
	searcher *search.Searcher[sessiontemplate.SessionTemplate]
	orders   search.OrderMap[sessiontemplate.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("session template store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("session template store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("session template store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("session template store: Graph is required")
	case d.History == nil:
		return nil, errors.New("session template store: History is required")
	case d.Positions == nil:
		return nil, errors.New("session template store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("session template store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SessionTemplates,
		Entity:    sessiontemplate.Type(),
		ID:        schema.SessionTemplatesID,
		CreatedAt: schema.SessionTemplatesCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.DomainKind{}.Type():  schema.SessionTemplatesDomainID,
			entity.ProjectKind{}.Type(): schema.SessionTemplatesProjectID,
			entity.UserKind{}.Type():    schema.SessionTemplatesUserID,
		},
	})
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:      standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup, Graph: d.Graph},
		q:        sqlgen.New(),
		graph:    d.Graph,
		spec:     spec,
		searcher: search.New(spec, templateScanner{}),
		orders: search.OrderMap[sessiontemplate.OrderField]{
			sessiontemplate.OrderCreatedAt: search.Col(schema.SessionTemplatesCreatedAt),
			sessiontemplate.OrderUpdatedAt: search.Col(schema.SessionTemplatesUpdatedAt),
			sessiontemplate.OrderName:      search.Col(schema.SessionTemplatesName),
		},
	}
	s.rows = sessionTemplateRows{s: s}
	return s, nil
}

// tplRow is the columns every statement of a template returns.
type tplRow = sqlgen.GetSessionTemplateRow

func toTemplate(r tplRow) sessiontemplate.SessionTemplate {
	t := sessiontemplate.SessionTemplate{
		ID: r.ID, Name: r.Name, DomainID: r.DomainID, ProjectID: r.ProjectID, UserID: r.UserID,
		SessionType: r.SessionType, ClusterMode: r.ClusterMode, ResourceGroupID: r.ResourceGroupID,
		State: lifecycle.State(r.State), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.Tag.Valid {
		t.Tag = &r.Tag.String
	}
	if r.DeletedAt.Valid {
		t.DeletedAt = &r.DeletedAt.Time
	}
	if r.IngressFrontendsSpecified {
		t.IngressFrontends = []sessiontemplate.IngressFrontend{}
	}
	return t
}

// searchColumns are the columns templateScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SessionTemplatesID, schema.SessionTemplatesName, schema.SessionTemplatesDomainID,
		schema.SessionTemplatesProjectID, schema.SessionTemplatesUserID, schema.SessionTemplatesSessionType,
		schema.SessionTemplatesClusterMode, schema.SessionTemplatesTag, schema.SessionTemplatesResourceGroupID,
		schema.SessionTemplatesIngressFrontendsSpecified, schema.SessionTemplatesState, schema.SessionTemplatesDeletedAt, schema.SessionTemplatesCreatedAt,
		schema.SessionTemplatesUpdatedAt,
	}
}

// templateScanner reads a row of session_templates. The children are read by Fill.
type templateScanner struct{}

func (templateScanner) Scan(r search.Row) (sessiontemplate.SessionTemplate, error) {
	var t sessiontemplate.SessionTemplate
	var state string
	var listsFrontends bool
	if err := r.Scan(&t.ID, &t.Name, &t.DomainID, &t.ProjectID, &t.UserID, &t.SessionType, &t.ClusterMode, &t.Tag,
		&t.ResourceGroupID, &listsFrontends, &state, &t.DeletedAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return sessiontemplate.SessionTemplate{}, err
	}
	t.State = lifecycle.State(state)
	if listsFrontends {
		t.IngressFrontends = []sessiontemplate.IngressFrontend{}
	}
	return t, nil
}

// fill reads the agents, the kernel groups and the ingress frontends of the templates and sets
// them in place.
func (s *Store) fill(ctx context.Context, conn sqlgen.DBTX, items []sessiontemplate.SessionTemplate) error {
	ids := make([]uuid.UUID, len(items))
	for i, t := range items {
		ids[i] = t.ID.UUID()
	}
	agents, err := s.q.ListTemplateAgents(ctx, conn, ids)
	if err != nil {
		return err
	}
	groups, err := s.q.ListKernelGroups(ctx, conn, ids)
	if err != nil {
		return err
	}
	gids := make([]uuid.UUID, len(groups))
	for i, g := range groups {
		gids[i] = g.ID
	}
	environ, err := s.q.ListGroupEnviron(ctx, conn, gids)
	if err != nil {
		return err
	}
	slots, err := s.q.ListGroupSlots(ctx, conn, gids)
	if err != nil {
		return err
	}
	mounts, err := s.q.ListGroupMounts(ctx, conn, gids)
	if err != nil {
		return err
	}
	byGroup := make(map[uuid.UUID]*sessiontemplate.KernelGroup, len(groups))
	byTemplate := make(map[uuid.UUID][]sessiontemplate.KernelGroup, len(items))
	for _, g := range groups {
		kg := sessiontemplate.KernelGroup{ID: g.ID, Role: g.Role, ReplicaCount: g.ReplicaCount, ImageID: g.ImageID}
		if g.Shmem.Valid {
			kg.Shmem = &g.Shmem.Int64
		}
		if g.StartupCommand.Valid {
			kg.StartupCommand = &g.StartupCommand.String
		}
		if g.BootstrapScript.Valid {
			kg.BootstrapScript = &g.BootstrapScript.String
		}
		byTemplate[g.SessionTemplateID.UUID()] = append(byTemplate[g.SessionTemplateID.UUID()], kg)
	}
	for _, list := range byTemplate {
		for i := range list {
			byGroup[list[i].ID] = &list[i]
		}
	}
	for _, e := range environ {
		g := byGroup[e.KernelGroupID]
		g.Environ = append(g.Environ, sessiontemplate.Environ{Key: e.Key, Value: e.Value})
	}
	for _, sl := range slots {
		g := byGroup[sl.KernelGroupID]
		g.ResourceSlots = append(g.ResourceSlots, sessiontemplate.Slot{SlotName: sl.SlotName, Quantity: sl.Quantity})
	}
	for _, m := range mounts {
		g := byGroup[m.KernelGroupID]
		mount := sessiontemplate.Mount{VFolderID: m.VfolderID, Subpath: m.Subpath, MountDestination: m.MountDestination}
		if m.MountPerm.Valid {
			mount.Permission = &m.MountPerm.String
		}
		g.Mounts = append(g.Mounts, mount)
	}
	for i := range items {
		items[i].KernelGroups = byTemplate[items[i].ID.UUID()]
		items[i].AgentIDs = nil
	}
	index := make(map[uuid.UUID]int, len(items))
	for i, t := range items {
		index[t.ID.UUID()] = i
	}
	for _, a := range agents {
		i := index[a.SessionTemplateID.UUID()]
		items[i].AgentIDs = append(items[i].AgentIDs, a.AgentID)
	}
	frontends, err := s.q.ListTemplateFrontends(ctx, conn, ids)
	if err != nil {
		return err
	}
	for _, f := range frontends {
		i := index[f.SessionTemplateID.UUID()]
		items[i].IngressFrontends = append(items[i].IngressFrontends,
			sessiontemplate.IngressFrontend{AppName: f.AppName, GroupID: f.IngressGatewayGroupID})
	}
	return nil
}

// children are the agents, the kernel groups and the ingress frontends a template row gets.
type children struct {
	s         *Store
	op        errcode.Operation
	id        entity.SessionTemplateID
	agents    []entity.AgentID
	groups    []sessiontemplate.KernelGroup
	frontends []sessiontemplate.IngressFrontend
}

// insert writes the children of a template. An agent or an ingress gateway group that does not
// exist, a resource slot that is not known, or a required one asked as 0, is invalid input.
func (c children) insert(ctx context.Context, tx pgx.Tx) error {
	s, op, id, agents := c.s, c.op, c.id, c.agents
	if len(agents) > 0 {
		ids := make([]uuid.UUID, len(agents))
		for i, a := range agents {
			ids[i] = a.UUID()
		}
		n, err := s.q.InsertTemplateAgents(ctx, tx, sqlgen.InsertTemplateAgentsParams{SessionTemplateID: id.UUID(), AgentIds: ids})
		if err != nil {
			return err
		}
		if int(n) != len(uniqueIDs(ids)) {
			return invalid(op, "a designated agent does not exist")
		}
	}
	if err := c.insertFrontends(ctx, tx); err != nil {
		return err
	}
	if len(c.groups) == 0 {
		return nil
	}
	required, err := s.q.ListRequiredSlotNames(ctx, tx)
	if err != nil {
		return err
	}
	for _, g := range c.groups {
		slots := make([]resourceopts.Slot, len(g.ResourceSlots))
		for i, sl := range g.ResourceSlots {
			slots[i] = resourceopts.Slot{SlotName: sl.SlotName, Quantity: sl.Quantity}
		}
		if why := resourceopts.RequiredSlotRefusal(required, slots, 0); why != "" {
			return invalid(op, "kernel group "+g.Role+": "+why)
		}
		if err := c.insertGroup(ctx, tx, g); err != nil {
			return err
		}
	}
	return nil
}

// insertFrontends writes the ingress frontends in their order. The inputs name a group each.
func (c children) insertFrontends(ctx context.Context, tx pgx.Tx) error {
	if len(c.frontends) == 0 {
		return nil
	}
	p := sqlgen.InsertTemplateFrontendsParams{SessionTemplateID: c.id.UUID()}
	for i, f := range c.frontends {
		p.Positions, p.AppNames = append(p.Positions, int32(i+1)), append(p.AppNames, f.AppName)
		p.GroupIds = append(p.GroupIds, f.GroupID.UUID())
	}
	n, err := c.s.q.InsertTemplateFrontends(ctx, tx, p)
	if err != nil {
		return err
	}
	if int(n) != len(c.frontends) {
		return invalid(c.op, "an ingress gateway group does not exist")
	}
	return nil
}

func (c children) insertGroup(ctx context.Context, tx pgx.Tx, g sessiontemplate.KernelGroup) error {
	s, op, id := c.s, c.op, c.id
	gid, err := s.q.InsertKernelGroup(ctx, tx, sqlgen.InsertKernelGroupParams{
		SessionTemplateID: id, Role: g.Role, ReplicaCount: g.ReplicaCount, ImageID: g.ImageID,
		Shmem: int8Of(g.Shmem), StartupCommand: textOf(g.StartupCommand), BootstrapScript: textOf(g.BootstrapScript),
	})
	if err != nil {
		return err
	}
	if len(g.Environ) > 0 {
		var keys, values []string
		for _, e := range g.Environ {
			keys, values = append(keys, e.Key), append(values, e.Value)
		}
		if err := s.q.InsertGroupEnviron(ctx, tx, sqlgen.InsertGroupEnvironParams{KernelGroupID: gid, Keys: keys, Values: values}); err != nil {
			return err
		}
	}
	if len(g.ResourceSlots) > 0 {
		p := sqlgen.InsertGroupSlotsParams{KernelGroupID: gid}
		for _, sl := range g.ResourceSlots {
			var n pgtype.Numeric
			if err := n.Scan(sl.Quantity); err != nil {
				return invalid(op, "the quantity of "+sl.SlotName+" is not a number")
			}
			p.SlotNames, p.Quantities = append(p.SlotNames, sl.SlotName), append(p.Quantities, n)
		}
		n, err := s.q.InsertGroupSlots(ctx, tx, p)
		if err != nil {
			return err
		}
		if int(n) != len(g.ResourceSlots) {
			return invalid(op, "a resource slot of the group "+g.Role+" is not known")
		}
	}
	if len(g.Mounts) > 0 {
		p := sqlgen.InsertGroupMountsParams{KernelGroupID: gid}
		for _, m := range g.Mounts {
			perm := ""
			if m.Permission != nil {
				perm = *m.Permission
			}
			p.VfolderIds = append(p.VfolderIds, m.VFolderID.UUID())
			p.Subpaths, p.Destinations, p.Perms = append(p.Subpaths, m.Subpath), append(p.Destinations, m.MountDestination), append(p.Perms, perm)
		}
		return s.q.InsertGroupMounts(ctx, tx, p)
	}
	return nil
}

func textOf(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func int8Of(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(sessiontemplate.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func uniqueIDs(ids []uuid.UUID) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}
