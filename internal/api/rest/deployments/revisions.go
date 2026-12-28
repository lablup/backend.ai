package deploymentsrest

import (
	openapi_types "github.com/oapi-codegen/runtime/types"

	"context"
	"encoding/json"

	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AddDeploymentRevision adds a revision to a deployment; with activate it becomes the target
// revision.
func (h *Handler) AddDeploymentRevision(ctx context.Context, req gen.AddDeploymentRevisionRequestObject) (gen.AddDeploymentRevisionResponseObject, error) {
	b := req.Body
	rev, err := revisionInput(errcode.Update, gen.InitialDeploymentRevisionInput{
		BootstrapScript: b.BootstrapScript, CallbackUrl: b.CallbackUrl, ClusterMode: b.ClusterMode, ClusterSize: b.ClusterSize,
		DeviceModelId: b.DeviceModelId, Environ: b.Environ, ImageId: b.ImageId, ModelDefinition: b.ModelDefinition, ModelMountConfig: b.ModelMountConfig,
		Mounts: b.Mounts, PresetValues: b.PresetValues, ResourceOpts: b.ResourceOpts, ResourceSlots: b.ResourceSlots,
		RevisionPresetId: b.RevisionPresetId, RuntimeVariantId: b.RuntimeVariantId, StartupCommand: b.StartupCommand,
		TerminationGracePeriod: b.TerminationGracePeriod,
		Ports:                  b.Ports, HealthCheck: b.HealthCheck, MetricsEndpoint: b.MetricsEndpoint,
	})
	if err != nil {
		return nil, err
	}
	rev.Activate = b.Activate != nil && *b.Activate
	in := deployment.AddRevisionInput{DeploymentID: deploymentID(req.DeploymentId), Revision: rev}
	if b.Recipe != nil {
		if in.Recipe, err = recipeRequest(*b.Recipe, errcode.Update); err != nil {
			return nil, err
		}
		in.RecipeDeviceModelID = deviceModelID(b.Recipe.DeviceModelId)
	}
	v, err := h.ops.AddRevision(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.revisionResponses(ctx, []deployment.Revision{v})
	if err != nil {
		return nil, err
	}
	return gen.AddDeploymentRevision201JSONResponse(out[0]), nil
}

// GetDeploymentRevision reads a revision by id.
func (h *Handler) GetDeploymentRevision(ctx context.Context, req gen.GetDeploymentRevisionRequestObject) (gen.GetDeploymentRevisionResponseObject, error) {
	v, err := h.ops.GetRevision(ctx, entity.NewFieldID[deployment.RevisionKind](req.DeploymentRevisionId))
	if err != nil {
		return nil, err
	}
	out, err := h.revisionResponses(ctx, []deployment.Revision{v})
	if err != nil {
		return nil, err
	}
	return gen.GetDeploymentRevision200JSONResponse(out[0]), nil
}

// SearchDeploymentRevisionsOfDeployment reads one page of the revisions of a deployment.
func (h *Handler) SearchDeploymentRevisionsOfDeployment(ctx context.Context, req gen.SearchDeploymentRevisionsOfDeploymentRequestObject) (gen.SearchDeploymentRevisionsOfDeploymentResponseObject, error) {
	var in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]
	var err error
	if b := req.Body; b != nil {
		if in, err = revisionSearch(adminRevisionFilterOf(b.Filter), b.OrderBy, b.Limit, b.Offset); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.SearchRevisions(ctx, deploymentID(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	out, err := h.revisionPage(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.SearchDeploymentRevisionsOfDeployment200JSONResponse(out), nil
}

// AdminSearchDeploymentRevisions reads one page of the revisions of the whole table.
func (h *Handler) AdminSearchDeploymentRevisions(ctx context.Context, req gen.AdminSearchDeploymentRevisionsRequestObject) (gen.AdminSearchDeploymentRevisionsResponseObject, error) {
	var in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]
	var err error
	if b := req.Body; b != nil {
		if in, err = revisionSearch(b.Filter, b.OrderBy, b.Limit, b.Offset); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.AdminSearchRevisions(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := h.revisionPage(ctx, res)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchDeploymentRevisions200JSONResponse(out), nil
}

func adminRevisionFilterOf(f *gen.DeploymentRevisionFilter) *gen.AdminDeploymentRevisionFilter {
	if f == nil {
		return nil
	}
	return &gen.AdminDeploymentRevisionFilter{
		ClusterMode: f.ClusterMode, ClusterSize: f.ClusterSize, CreatedAt: f.CreatedAt, DeploymentId: f.DeploymentId, Id: f.Id,
		ImageId: f.ImageId, ModelVfolderId: f.ModelVfolderId, ResourceGroupId: f.ResourceGroupId, RevisionNumber: f.RevisionNumber,
		RevisionPresetId: f.RevisionPresetId, RuntimeVariantId: f.RuntimeVariantId,
	}
}

func revisionSearch(f *gen.AdminDeploymentRevisionFilter, o *[]gen.DeploymentRevisionOrderBy, limit, offset *int) (deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder], error) {
	var in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]
	p, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if f != nil {
		if in.Filter, err = revisionFilter(*f); err != nil {
			return in, err
		}
	}
	if o != nil {
		for _, k := range *o {
			for _, e := range []struct {
				field deployment.RevisionOrder
				dir   *gen.OrderDirection
			}{{deployment.OrderRevisionNumber, k.RevisionNumber}, {deployment.OrderRevisionCreatedAt, k.CreatedAt}} {
				if e.dir == nil {
					continue
				}
				d, err := restfilter.Direction(deploymentapi.InvalidFilter, *e.dir)
				if err != nil {
					return in, err
				}
				in.Order = append(in.Order, query.Order[deployment.RevisionOrder]{Field: e.field, Direction: d})
			}
		}
	}
	return in, nil
}

func uuidIn(f *gen.UUIDFilter) *query.UUIDFilter { return restfilter.UUID((*restfilter.UUIDInput)(f)) }

// clusterModeFilter converts the cluster mode filter: the names of the API have an underscore
// where the stored ones have a hyphen.
func clusterModeFilter(f *gen.ClusterModeEnumFilter) (*query.EnumFilter[deployment.ClusterMode], error) {
	if f == nil {
		return nil, nil
	}
	one := func(m *gen.ClusterMode) (*deployment.ClusterMode, error) {
		if m == nil {
			return nil, nil
		}
		v, ok := deployment.ClusterModeOf(string(*m))
		if !ok {
			return nil, deploymentapi.InvalidFilter("cluster_mode is single_node or multi_node")
		}
		return &v, nil
	}
	many := func(l *[]gen.ClusterMode) ([]deployment.ClusterMode, error) {
		if l == nil {
			return nil, nil
		}
		out := make([]deployment.ClusterMode, 0, len(*l))
		for i := range *l {
			v, err := one(&(*l)[i])
			if err != nil {
				return nil, err
			}
			out = append(out, *v)
		}
		return out, nil
	}
	var out query.EnumFilter[deployment.ClusterMode]
	var err error
	if out.Equals, err = one(f.Equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(f.NotEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(f.In); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(f.NotIn); err != nil {
		return nil, err
	}
	return &out, nil
}

// revisionResponses converts revisions with one read of the recipes they started from.
func (h *Handler) revisionResponses(ctx context.Context, vs []deployment.Revision) ([]gen.DeploymentRevision, error) {
	sources := make([]recipeentity.Source, len(vs))
	for i, v := range vs {
		sources[i] = v.Recipe
	}
	refs, err := recipeapi.ReadRefs(ctx, h.recipes, sources)
	if err != nil {
		return nil, err
	}
	out := make([]gen.DeploymentRevision, len(vs))
	for i, v := range vs {
		out[i] = revisionResponse(v)
		ref := refs.Of(v.Recipe)
		out[i].RecipeId, out[i].RecipeRevisionId, out[i].RecipeConfigurationId = ref.RecipeID, ref.RevisionID, ref.ConfigurationID
	}
	return out, nil
}

func (h *Handler) revisionPage(ctx context.Context, res query.Result[deployment.Revision]) (gen.DeploymentRevisionPage, error) {
	items, err := h.revisionResponses(ctx, res.Items)
	return gen.DeploymentRevisionPage{Items: items, TotalCount: res.Total}, err
}

func jsonAny(raw json.RawMessage) gen.JSON {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func revisionResponse(v deployment.Revision) gen.DeploymentRevision {
	out := gen.DeploymentRevision{
		Id: v.ID.UUID(), DeploymentId: v.DeploymentID.UUID(), RevisionNumber: int(v.RevisionNumber), ClusterMode: gen.ClusterMode(deployment.ClusterModeName(v.ClusterMode)),
		ClusterSize: int(v.ClusterSize), CudaDevices: int(v.CudaDevices), ResourceOpts: jsonAny(v.ResourceOpts), Environ: jsonAny(v.Environ), RuntimeVariantId: idPtr(v.RuntimeVariantID),
		StartupCommand: v.StartupCommand, BootstrapScript: v.BootstrapScript, CallbackUrl: v.CallbackURL,
		TerminationGracePeriod: float32(v.TerminationGracePeriod), CreatedAt: v.CreatedAt, RecipeChangedFields: recipeapi.ChangedFields(v.Recipe),
		ResourceSlots: make([]gen.ResourceSlotQuantity, 0, len(v.Slots)), Mounts: make([]gen.DeploymentRevisionMount, 0, len(v.Mounts)),
		PresetValues: make([]gen.DeploymentRevisionPresetValue, 0, len(v.PresetValues)),
	}
	if len(v.ModelDefinition) > 0 {
		var m gen.JSON = v.ModelDefinition
		out.ModelDefinition = &m
	}
	out.ImageId, out.ResourceGroupId = idPtr(v.ImageID), idPtr(v.ResourceGroupID)
	if m := v.ModelMount; m != nil {
		out.ModelMountConfig = &gen.ModelMountConfig{
			MountDestination: m.Destination, Subpath: m.Subpath, DefinitionPath: m.DefinitionPath,
			Permission: gen.VFolderMountPermission(deployment.MountPermissionName(m.Permission)), VfolderId: idPtr(m.VFolderID),
		}
	}
	setRevisionServing(&out, v)
	out.DeviceModelId = idPtr(v.DeviceModelID)
	if v.RevisionPresetID != nil {
		id := v.RevisionPresetID.UUID()
		out.RevisionPresetId = &id
	}
	for _, s := range v.Slots {
		out.ResourceSlots = append(out.ResourceSlots, gen.ResourceSlotQuantity{SlotName: s.SlotName, Quantity: s.Quantity})
	}
	for _, m := range v.Mounts {
		out.Mounts = append(out.Mounts, gen.DeploymentRevisionMount{
			MountDestination: m.Destination, MountPermission: gen.VFolderMountPermission(deployment.MountPermissionName(m.Permission)),
			Subpath: m.Subpath, VfolderId: idPtr(m.VFolderID),
		})
	}
	for _, p := range v.PresetValues {
		pv := gen.DeploymentRevisionPresetValue{Key: p.Key, PresetTarget: gen.PresetTarget(p.PresetTarget), Value: p.Value, ValueType: gen.PresetValueType(p.ValueType)}
		if p.RuntimeVariantPresetID != nil {
			id := p.RuntimeVariantPresetID.UUID()
			pv.RuntimeVariantPresetId = &id
		}
		out.PresetValues = append(out.PresetValues, pv)
	}
	return out
}

// setRevisionServing sets the ports, the health check and the metrics endpoint of a
// revision.
func setRevisionServing(out *gen.DeploymentRevision, v deployment.Revision) {
	out.Ports = make([]gen.DeploymentRevisionPort, 0, len(v.Ports))
	for _, p := range v.Ports {
		out.Ports = append(out.Ports, gen.DeploymentRevisionPort{Port: int(p.Port), Protocol: gen.DeploymentPortProtocol(p.Protocol)})
	}
	if h := v.HealthCheck; h != nil {
		out.HealthCheck = &gen.DeploymentHealthCheck{
			Port: int(h.Port), Path: h.Path, Interval: h.Interval, MaxRetries: int(h.MaxRetries), InitialDelay: h.InitialDelay,
			MaxWaitTime: h.MaxWaitTime, ExpectedStatusCode: int(h.ExpectedStatusCode),
		}
	}
	if m := v.MetricsEndpoint; m != nil {
		out.MetricsEndpoint = &gen.DeploymentMetricsEndpoint{Port: int(m.Port), Path: m.Path}
	}
}

// idPtr is the uuid of an optional id.
func idPtr[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	u := id.UUID()
	return &u
}

// revisionFilter converts a filter of the revisions with its AND, OR and NOT.
func revisionFilter(f gen.AdminDeploymentRevisionFilter) (deployment.RevisionFilter, error) {
	out := deployment.RevisionFilter{
		ID: uuidIn(f.Id), DeploymentID: uuidIn(f.DeploymentId), RevisionNumber: restfilter.Int((*restfilter.IntInput)(f.RevisionNumber)),
		ImageID: uuidIn(f.ImageId), ModelVFolderID: uuidIn(f.ModelVfolderId), ResourceGroupID: uuidIn(f.ResourceGroupId),
		RuntimeVariantID: uuidIn(f.RuntimeVariantId), RevisionPresetID: uuidIn(f.RevisionPresetId),
		ClusterSize: restfilter.Int((*restfilter.IntInput)(f.ClusterSize)), CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	var err error
	if out.ClusterMode, err = clusterModeFilter(f.ClusterMode); err != nil {
		return out, err
	}
	if out.And, err = nestedList(f.AND, revisionFilter); err != nil {
		return out, err
	}
	if out.Or, err = nestedList(f.OR, revisionFilter); err != nil {
		return out, err
	}
	out.Not, err = nestedList(f.NOT, revisionFilter)
	return out, err
}

// nestedList converts the AND, OR or NOT list of a filter.
func nestedList[I, O any](list *[]I, conv func(I) (O, error)) ([]O, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]O, len(*list))
	for i, f := range *list {
		c, err := conv(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// revisionRelation converts a filter on the revisions of a deployment.
func revisionRelation(f *gen.DeploymentRevisionRelationFilter) (*query.Relation[deployment.RevisionFilter], error) {
	if f == nil {
		return nil, nil
	}
	out := &query.Relation[deployment.RevisionFilter]{Exists: f.Exists}
	for _, e := range []struct {
		in  *gen.DeploymentRevisionFilter
		out **deployment.RevisionFilter
	}{{f.Some, &out.Some}, {f.Every, &out.Every}, {f.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c, err := revisionFilter(*adminRevisionFilterOf(e.in))
		if err != nil {
			return nil, err
		}
		*e.out = &c
	}
	return out, nil
}
