package executionenvironmentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/patch"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/executionenvironment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toExecutionEnvironment(r sqlgen.ExecutionEnvironment) (executionenvironment.ExecutionEnvironment, error) {
	v := executionenvironment.ExecutionEnvironment{
		ID:           r.ID,
		Name:         r.Name,
		Kind:         executionenvironment.Kind(r.Kind),
		CredentialID: r.CredentialID,
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
	}
	v.APIAddress = textPtr(r.ApiAddress)
	v.CABundle = textPtr(r.CaBundle)
	v.Namespace = textPtr(r.Namespace)
	v.NodeLabelKey = textPtr(r.NodeLabelKey)
	if r.DataGid.Valid {
		gid := r.DataGid.Int32
		v.DataGID = &gid
	}
	v.GPUDriver = textPtr(r.GpuDriver)
	v.GPUDeviceClass = textPtr(r.GpuDeviceClass)
	v.GPUMemoryCapacity = textPtr(r.GpuMemoryCapacity)
	v.GPUModelAttribute = textPtr(r.GpuModelAttribute)
	v.GPUGenerationAttribute = textPtr(r.GpuGenerationAttribute)
	v.GPUUUIDAttribute = textPtr(r.GpuUuidAttribute)
	v.EntrypointImage = textPtr(r.EntrypointImage)
	v.KernelServiceAccount = textPtr(r.KernelServiceAccount)
	v.VolumePVCPrefix = textPtr(r.VolumePvcPrefix)
	v.ClusterDomain = textPtr(r.ClusterDomain)
	v.DisablePodGroups = r.DisablePodGroups
	v.NetworkIsolation = r.NetworkIsolation
	v.GatewayNamespace = textPtr(r.GatewayNamespace)
	var err error
	if v.GPUDeviceAttributes, err = executionenvironment.DecodeStringMap(r.GpuDeviceAttributes); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	return v, nil
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func credentialOf(id *entity.CredentialID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

func int4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

// createSpec is the row.EntityCreator of an execution environment: the row and the node
// created in the global scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     executionenvironment.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (executionenvironment.ExecutionEnvironment, error) {
	in := c.in
	attributes, err := executionenvironment.EncodeStringMap(in.GPUDeviceAttributes)
	if err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	key, labeled := in.Kind.LabelKey(in.NodeLabelKey)
	created, err := c.q.CreateExecutionEnvironment(ctx, tx, sqlgen.CreateExecutionEnvironmentParams{
		Name:         in.Name,
		Kind:         string(in.Kind),
		ApiAddress:   text(in.APIAddress),
		CaBundle:     text(in.CABundle),
		CredentialID: in.CredentialID,
		Namespace:    text(in.Namespace),
		DataGid:      int4(in.DataGID),

		GpuDriver:              text(in.GPUDriver),
		GpuDeviceClass:         text(in.GPUDeviceClass),
		GpuMemoryCapacity:      text(in.GPUMemoryCapacity),
		GpuDeviceAttributes:    attributes,
		GpuModelAttribute:      text(in.GPUModelAttribute),
		GpuGenerationAttribute: text(in.GPUGenerationAttribute),
		GpuUuidAttribute:       text(in.GPUUUIDAttribute),
		EntrypointImage:        text(in.EntrypointImage),
		KernelServiceAccount:   text(in.KernelServiceAccount),
		VolumePvcPrefix:        text(in.VolumePVCPrefix),
		ClusterDomain:          text(in.ClusterDomain),
		DisablePodGroups:       in.DisablePodGroups,
		NetworkIsolation:       in.NetworkIsolation,
		GatewayNamespace:       text(in.GatewayNamespace),
		NodeLabelKey:           pgtype.Text{String: key, Valid: labeled},
	})
	if err != nil {
		return executionenvironment.ExecutionEnvironment{}, db.TranslateError(err, executionenvironment.Type(), errcode.Create)
	}
	return toExecutionEnvironment(created)
}

func (createSpec) Target(v executionenvironment.ExecutionEnvironment) entity.RuntimeID {
	return v.ID.Runtime()
}

func (c createSpec) CreatedIn(executionenvironment.ExecutionEnvironment) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. A change of the node label key whose
// values resource groups select is a conflict, and so is a change of the namespace while their
// sessions or deployments have ingress frontends.
type updateSpec struct {
	q      *sqlgen.Queries
	groups *groupcluster.Writer
	id     entity.ExecutionEnvironmentID
	in     executionenvironment.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[executionenvironment.ExecutionEnvironment], error) {
	in := u.in
	ca, _ := in.CABundle.Get()
	gid, _ := in.DataGID.Get()
	p := sqlgen.UpdateExecutionEnvironmentParams{
		ID:            u.id,
		ApiAddress:    text(in.APIAddress),
		CredentialID:  credentialOf(in.CredentialID),
		Namespace:     text(in.Namespace),
		ClearDataGid:  in.DataGID.IsNull(),
		ClearCaBundle: in.CABundle.IsNull(),
	}
	if in.DataGID.IsSet() {
		p.DataGid = pgtype.Int4{Int32: gid, Valid: true}
	}
	if in.CABundle.IsSet() {
		p.CaBundle = pgtype.Text{String: ca, Valid: true}
	}
	if err := setSettings(&p, in.SettingsUpdate); err != nil {
		return row.Updated[executionenvironment.ExecutionEnvironment]{}, err
	}
	if in.Namespace != nil {
		if err := u.checkNamespace(ctx, tx, *in.Namespace); err != nil {
			return row.Updated[executionenvironment.ExecutionEnvironment]{}, err
		}
	}
	if !in.NodeLabelKey.IsOmitted() {
		if err := u.setNodeLabelKey(ctx, tx, &p); err != nil {
			return row.Updated[executionenvironment.ExecutionEnvironment]{}, err
		}
	}
	r, found, err := db.Optional(u.q.UpdateExecutionEnvironment(ctx, tx, p))
	if err != nil {
		return row.Updated[executionenvironment.ExecutionEnvironment]{}, db.TranslateError(err, executionenvironment.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[executionenvironment.ExecutionEnvironment]{}, nil
	}
	v, err := toExecutionEnvironment(r)
	if err != nil {
		return row.Updated[executionenvironment.ExecutionEnvironment]{}, err
	}
	return row.Updated[executionenvironment.ExecutionEnvironment]{Value: v, Change: row.Changed}, nil
}

// checkNamespace refuses another namespace while a session or a deployment of the environment has
// an ingress frontend: its routes are looked for in the current namespace alone. It locks the
// environment, so that no group joins it, and then its groups, so that no address is claimed in
// one. An environment that does not exist is left to the update.
func (u updateSpec) checkNamespace(ctx context.Context, tx pgx.Tx, namespace string) error {
	current, found, err := db.Optional(u.q.LockExecutionEnvironmentCluster(ctx, tx, u.id))
	if err != nil {
		return db.TranslateError(err, executionenvironment.Type(), errcode.Update)
	}
	if !found || current.Namespace.Valid && current.Namespace.String == namespace {
		return nil
	}
	groups, err := u.groups.LockGroups(ctx, tx, u.id, errcode.Update)
	if err != nil {
		return err
	}
	addressed, err := u.groups.HaveIngressFrontends(ctx, tx, groups, errcode.Update)
	if err != nil {
		return err
	}
	if addressed {
		return errcode.NewEntity(executionenvironment.Type(), errcode.Update, errcode.Conflict).
			WithMsg("the namespace of an execution environment whose sessions or deployments have ingress frontends cannot change")
	}
	return nil
}

// setNodeLabelKey locks the environment, as a write of the values of a resource group does, and
// puts the new node label key in p. An environment that does not exist is left to the update.
func (u updateSpec) setNodeLabelKey(ctx context.Context, tx pgx.Tx, p *sqlgen.UpdateExecutionEnvironmentParams) error {
	current, found, err := db.Optional(u.q.LockExecutionEnvironmentCluster(ctx, tx, u.id))
	if err != nil {
		return db.TranslateError(err, executionenvironment.Type(), errcode.Update)
	}
	if !found {
		return nil
	}
	var named *string
	if key, set := u.in.NodeLabelKey.Get(); set {
		named = &key
	}
	key, labeled := executionenvironment.Kind(current.Kind).LabelKey(named)
	if !labeled {
		return nil
	}
	if current.NodeLabelKey.String != key {
		selected, err := u.q.ExecutionEnvironmentHasLabelValues(ctx, tx, u.id)
		if err != nil {
			return db.TranslateError(err, executionenvironment.Type(), errcode.Update)
		}
		if selected {
			return executionenvironment.NodeLabelKeySelected()
		}
	}
	p.SetNodeLabelKey, p.NodeLabelKey = true, pgtype.Text{String: key, Valid: true}
	return nil
}

// setSettings puts the settings of the update in the parameters of the query: a value that is
// set binds the value, null raises the clear flag.
func setSettings(p *sqlgen.UpdateExecutionEnvironmentParams, in executionenvironment.SettingsUpdate) error {
	p.ClearGpuDriver, p.GpuDriver = textPatch(in.GPUDriver)
	p.ClearGpuDeviceClass, p.GpuDeviceClass = textPatch(in.GPUDeviceClass)
	p.ClearGpuMemoryCapacity, p.GpuMemoryCapacity = textPatch(in.GPUMemoryCapacity)
	p.ClearGpuModelAttribute, p.GpuModelAttribute = textPatch(in.GPUModelAttribute)
	p.ClearGpuGenerationAttribute, p.GpuGenerationAttribute = textPatch(in.GPUGenerationAttribute)
	p.ClearGpuUuidAttribute, p.GpuUuidAttribute = textPatch(in.GPUUUIDAttribute)
	p.ClearEntrypointImage, p.EntrypointImage = textPatch(in.EntrypointImage)
	p.ClearKernelServiceAccount, p.KernelServiceAccount = textPatch(in.KernelServiceAccount)
	p.ClearVolumePvcPrefix, p.VolumePvcPrefix = textPatch(in.VolumePVCPrefix)
	p.ClearClusterDomain, p.ClusterDomain = textPatch(in.ClusterDomain)
	p.ClearGatewayNamespace, p.GatewayNamespace = textPatch(in.GatewayNamespace)
	if in.DisablePodGroups != nil {
		p.DisablePodGroups = pgtype.Bool{Bool: *in.DisablePodGroups, Valid: true}
	}
	if in.NetworkIsolation != nil {
		p.NetworkIsolation = pgtype.Bool{Bool: *in.NetworkIsolation, Valid: true}
	}
	attributes, err := mapPatch(in.GPUDeviceAttributes)
	if err != nil {
		return err
	}
	p.ClearGpuDeviceAttributes, p.GpuDeviceAttributes = attributes.clear, attributes.value
	return nil
}

// textPatch returns the clear flag and the value of a patch of a text column.
func textPatch(v patch.Value[string]) (bool, pgtype.Text) {
	if s, ok := v.Get(); ok {
		return false, pgtype.Text{String: s, Valid: true}
	}
	return v.IsNull(), pgtype.Text{}
}

// jsonbPatch is the clear flag and the jsonb value of a patch of a map column.
type jsonbPatch struct {
	clear bool
	value []byte
}

func mapPatch(v patch.Value[map[string]string]) (jsonbPatch, error) {
	m, ok := v.Get()
	if !ok {
		return jsonbPatch{clear: v.IsNull()}, nil
	}
	if m == nil {
		m = map[string]string{}
	}
	raw, err := executionenvironment.EncodeStringMap(m)
	return jsonbPatch{value: raw}, err
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of an execution environment. An environment that agents name or a
// resource group has is a conflict. The lease row is the worker's: it deletes it once the
// environment is gone.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ExecutionEnvironmentID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeExecutionEnvironment(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, executionenvironment.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{inUse(p), selected(p)}
}

// inUse holds while an agent names the environment.
type inUse struct {
	q  *sqlgen.Queries
	id entity.ExecutionEnvironmentID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.ExecutionEnvironmentInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, executionenvironment.Type(), errcode.Purge)
	}
	return used, nil
}

func (inUse) Err() error { return executionenvironment.PurgeBlocked() }

// selected holds while a resource group has the environment.
type selected struct {
	q  *sqlgen.Queries
	id entity.ExecutionEnvironmentID
}

func (c selected) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	has, err := c.q.ExecutionEnvironmentHasResourceGroup(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, executionenvironment.Type(), errcode.Purge)
	}
	return has, nil
}

func (selected) Err() error { return executionenvironment.PurgeSelected() }
