package resourcegroupstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcegroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a resource group: the row and its node, created in
// the global scope. It also gives the group its cluster and node label values.
type createSpec struct {
	q      *sqlgen.Queries
	groups *groupcluster.Writer
	in     resourcegroup.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (resourcegroup.ResourceGroup, error) {
	p := sqlgen.CreateResourceGroupParams{
		Name:                c.in.Name,
		Description:         text(c.in.Description),
		IsActive:            boolean(c.in.IsActive),
		IsPublic:            boolean(c.in.IsPublic),
		IsDefault:           boolean(c.in.IsDefault),
		UseHostNetwork:      boolean(c.in.UseHostNetwork),
		NetworkDriver:       text(c.in.NetworkDriver),
		SessionProfileID:    c.in.SessionProfileID,
		AllowedSessionTypes: sessionTypeNames(c.in.AllowedSessionTypes),
	}
	if c.in.SchedulingProfileID != nil {
		p.SchedulingProfileID = uuid.NullUUID{UUID: c.in.SchedulingProfileID.UUID(), Valid: true}
	}
	created, err := c.q.CreateResourceGroup(ctx, tx, p)
	if err != nil {
		return resourcegroup.ResourceGroup{}, db.TranslateError(err, resourcegroup.Type(), errcode.Create)
	}
	rg := toResourceGroup(sqlgen.GetResourceGroupRow(created))
	if cluster := c.in.ExecutionEnvironmentID; cluster != nil {
		selection := groupcluster.Selection{Group: rg.ID, Cluster: *cluster, Values: c.in.NodeLabelValues}
		if err := c.groups.Set(ctx, tx, selection, errcode.Create); err != nil {
			return resourcegroup.ResourceGroup{}, err
		}
		rg.ExecutionEnvironmentID = cluster
		rg.NodeLabelValues = append(rg.NodeLabelValues, c.in.NodeLabelValues...)
	}
	return rg, nil
}

func (createSpec) Target(rg resourcegroup.ResourceGroup) entity.RuntimeID { return rg.ID.Runtime() }

func (c createSpec) CreatedIn(resourcegroup.ResourceGroup) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (c createSpec) Preconditions() []row.Precondition {
	if c.in.SchedulingProfileID != nil {
		return nil
	}
	return []row.Precondition{noDefaultProfile{q: c.q}}
}

// noDefaultProfile is violated when a create takes the default scheduling profile and there
// is none.
type noDefaultProfile struct {
	q *sqlgen.Queries
}

func (p noDefaultProfile) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	exists, err := p.q.DefaultSchedulingProfileExists(ctx, tx)
	if err != nil {
		return false, db.TranslateError(err, resourcegroup.Type(), errcode.Create)
	}
	return !exists, nil
}

func (noDefaultProfile) Err() error {
	return errcode.NewEntity(resourcegroup.Type(), errcode.Create, errcode.InvalidInput).
		WithMsg("no default scheduling profile exists: name one in schedulingProfileId")
}

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q      *sqlgen.Queries
	groups *groupcluster.Writer
	claim  *ingressclaim.Writer
	id     entity.ResourceGroupID
	in     resourcegroup.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[resourcegroup.ResourceGroup], error) {
	in := u.in
	p := sqlgen.UpdateResourceGroupParams{
		ID:                  u.id,
		IsActive:            boolean(in.IsActive),
		IsPublic:            boolean(in.IsPublic),
		IsDefault:           boolean(in.IsDefault),
		UseHostNetwork:      boolean(in.UseHostNetwork),
		ClearNetworkDriver:  in.NetworkDriver.IsNull(),
		AllowedSessionTypes: sessionTypeNames(in.AllowedSessionTypes),
		ClearDescription:    in.Description.IsNull(),
		ClearSessionProfile: in.SessionProfileID.IsNull(),
	}
	if d, ok := in.Description.Get(); ok {
		p.Description = pgtype.Text{String: d, Valid: true}
	}
	if d, ok := in.NetworkDriver.Get(); ok {
		p.NetworkDriver = pgtype.Text{String: d, Valid: true}
	}
	if id, ok := in.SessionProfileID.Get(); ok {
		p.SessionProfileID = uuid.NullUUID{UUID: id.UUID(), Valid: true}
	}
	if in.SchedulingProfileID != nil {
		p.SchedulingProfileID = uuid.NullUUID{UUID: in.SchedulingProfileID.UUID(), Valid: true}
	}
	// Before the update of the row: the cluster is locked before the group.
	if in.SetsCluster() {
		if err := u.setCluster(ctx, tx); err != nil {
			return row.Updated[resourcegroup.ResourceGroup]{}, err
		}
	}
	n, err := u.q.UpdateResourceGroup(ctx, tx, p)
	if err != nil {
		return row.Updated[resourcegroup.ResourceGroup]{}, db.TranslateError(err, resourcegroup.Type(), errcode.Update)
	}
	if n == 0 {
		return row.Updated[resourcegroup.ResourceGroup]{}, nil
	}
	// A statement of its own: after a wait for the row lock, the values the update itself
	// returns would be those before the wait.
	r, err := u.q.GetResourceGroup(ctx, tx, u.id)
	if err != nil {
		return row.Updated[resourcegroup.ResourceGroup]{}, db.TranslateError(err, resourcegroup.Type(), errcode.Update)
	}
	return row.Updated[resourcegroup.ResourceGroup]{Value: toResourceGroup(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// setCluster writes the cluster and the node label values of the input. A group that does not
// exist is not changed. A group with an agent takes no change of its cluster, the first one included.
// A cluster that is set stays while the group has ingress frontends. A group with none takes its
// first one with them, and they are made pending for the worker to write there.
func (u updateSpec) setCluster(ctx context.Context, tx pgx.Tx) error {
	current, found, err := db.Optional(u.q.GetResourceGroupCluster(ctx, tx, u.id))
	if err != nil {
		return db.TranslateError(err, resourcegroup.Type(), errcode.Update)
	}
	if !found {
		return nil
	}
	var none, previous entity.ExecutionEnvironmentID
	if current != nil {
		previous = *current
	}
	target := previous
	if !u.in.ExecutionEnvironmentID.IsOmitted() {
		// The zero id for a cluster that is cleared.
		target, _ = u.in.ExecutionEnvironmentID.Get()
	}
	if err := u.groups.LockClusters(ctx, tx, []entity.ExecutionEnvironmentID{previous, target}, errcode.Update); err != nil {
		return err
	}
	held, found, err := u.groups.Lock(ctx, tx, groupcluster.Selection{Group: u.id, Cluster: target}, errcode.Update)
	if err != nil || !found {
		return err
	}
	// The locks and the values are those of the cluster read before them.
	if held != previous {
		return errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.Conflict).
			WithMsg("the execution environment of the resource group changed, try again")
	}
	if held != target {
		used, err := u.q.ResourceGroupHasAgents(ctx, tx, u.id)
		if err != nil {
			return db.TranslateError(err, resourcegroup.Type(), errcode.Update)
		}
		if used {
			return errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.Conflict).
				WithMsg("the execution environment of a resource group with agents cannot change")
		}
		// The routes of the addresses are in the cluster the group has. A group with none has no
		// route to leave behind.
		if held != none {
			if err := u.leaveCluster(ctx, tx, held); err != nil {
				return err
			}
		}
	}
	switch {
	case target == none && len(u.in.NodeLabelValues) > 0:
		return errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.InvalidInput).
			WithMsg("node label values need an execution environment")
	case target == none, held == target && u.in.NodeLabelValues == nil:
		return nil
	}
	selection := groupcluster.Selection{Group: u.id, Cluster: target, Values: u.in.NodeLabelValues}
	if err := u.groups.Set(ctx, tx, selection, errcode.Update); err != nil {
		return err
	}
	if held != none {
		return nil
	}
	return u.claim.PendResourceGroup(ctx, tx, u.id.UUID())
}

// leaveCluster takes the group out of the cluster it holds, unless it has ingress frontends.
func (u updateSpec) leaveCluster(ctx context.Context, tx pgx.Tx, held entity.ExecutionEnvironmentID) error {
	addressed, err := u.groups.HaveIngressFrontends(ctx, tx, []entity.ResourceGroupID{u.id}, errcode.Update)
	if err != nil {
		return err
	}
	if addressed {
		return errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.Conflict).
			WithMsg("the execution environment of a resource group whose sessions or deployments have ingress frontends cannot be changed or cleared")
	}
	return u.groups.Leave(ctx, tx, groupcluster.Selection{Group: u.id, Cluster: held}, errcode.Update)
}

// purgeSpec is the row.Purger of a resource group.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ResourceGroupID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteResourceGroup(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, resourcegroup.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while an agent, a session, a deployment, a deployment revision, an execution
// environment or a session template names the resource group.
type inUse struct {
	q  *sqlgen.Queries
	id entity.ResourceGroupID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.ResourceGroupInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, resourcegroup.Type(), errcode.Purge)
	}
	if used.Valid && used.Bool {
		return true, nil
	}
	template, err := c.q.ResourceGroupUsedBySessionTemplate(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, resourcegroup.Type(), errcode.Purge)
	}
	return template, nil
}

func (inUse) Err() error { return resourcegroup.PurgeBlocked() }

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func boolean(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}
