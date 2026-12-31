package sessiontemplatesrest

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/rest/sessiontemplates/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

func templateIDs(ids []openapi_types.UUID) []entity.SessionTemplateID {
	out := make([]entity.SessionTemplateID, len(ids))
	for i, id := range ids {
		out[i] = templateID(id)
	}
	return out
}

func idOf[K entity.Kind](p *openapi_types.UUID) *entity.ID[K] {
	if p == nil {
		return nil
	}
	id := entity.NewID[K](*p)
	return &id
}

func optID[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func agentIDs(ids *[]openapi_types.UUID) []entity.AgentID {
	if ids == nil {
		return nil
	}
	out := make([]entity.AgentID, len(*ids))
	for i, id := range *ids {
		out[i] = entity.NewID[entity.AgentKind](id)
	}
	return out
}

// dashed converts a stored value (single-node) to the enum value of the API (single_node).
func dashed(v string) string { return strings.ReplaceAll(v, "-", "_") }

// stored converts an enum value of the API (single_node) to the stored value (single-node).
func stored(v string) string { return strings.ReplaceAll(v, "_", "-") }

func createInput(b gen.CreateSessionTemplateInput) (sessiontemplate.CreateInput, error) {
	groups, err := groupInputs(errcode.Create, b.KernelGroups)
	if err != nil {
		return sessiontemplate.CreateInput{}, err
	}
	return sessiontemplate.CreateInput{
		Name: b.Name, UserID: idOf[entity.UserKind](b.UserId), ProjectID: idOf[entity.ProjectKind](b.ProjectId),
		SessionType: string(b.SessionType), ClusterMode: stored(string(b.ClusterMode)), Tag: b.Tag,
		ResourceGroupID: idOf[entity.ResourceGroupKind](b.ResourceGroupId), AgentIDs: agentIDs(b.AgentIds), KernelGroups: groups,
		IngressFrontends: frontendInputs(b.IngressFrontends),
	}, nil
}

// updateInput converts an update body. A field left out is omitted and one sent as null is
// cleared.
func updateInput(b gen.UpdateSessionTemplateInput) (sessiontemplate.UpdateInput, error) {
	in := sessiontemplate.UpdateInput{Name: b.Name, Tag: b.Tag, AgentIDs: agentIDs(b.AgentIds), SetAgents: b.AgentIds != nil}
	if b.SessionType != nil {
		v := string(*b.SessionType)
		in.SessionType = &v
	}
	if b.ClusterMode != nil {
		v := stored(string(*b.ClusterMode))
		in.ClusterMode = &v
	}
	var err error
	if in.ResourceGroupID, err = nullableID[entity.ResourceGroupKind](b.ResourceGroupId); err != nil {
		return in, err
	}
	if list, ok := b.IngressFrontends.Get(); ok {
		in.IngressFrontends = patch.Set(frontendInputs(&list))
	} else if b.IngressFrontends.IsNull() {
		in.IngressFrontends = patch.Null[[]sessiontemplate.IngressFrontend]()
	}
	if b.KernelGroups != nil {
		in.KernelGroups, err = groupInputs(errcode.Update, *b.KernelGroups)
	}
	return in, err
}

// frontendInputs converts the ingress frontends of a request. A list left out stays nil, apart
// from an empty one.
func frontendInputs(in *[]gen.SessionTemplateIngressFrontendInput) []sessiontemplate.IngressFrontend {
	if in == nil {
		return nil
	}
	out := make([]sessiontemplate.IngressFrontend, len(*in))
	for i, f := range *in {
		id := entity.NewID[ingressgatewaygroupentity.Kind](f.IngressGatewayGroupID)
		out[i] = sessiontemplate.IngressFrontend{AppName: f.AppName, GroupID: &id}
	}
	return out
}

// nullableID converts an id sent as a string: left out is omitted, null clears it.
func nullableID[K entity.Kind](v patch.Value[string]) (patch.Value[entity.ID[K]], error) {
	switch {
	case v.IsOmitted():
		return patch.Value[entity.ID[K]]{}, nil
	case v.IsNull():
		return patch.Null[entity.ID[K]](), nil
	}
	s, _ := v.Get()
	id, err := uuid.Parse(s)
	if err != nil {
		return patch.Value[entity.ID[K]]{}, sessiontemplateapi.InvalidInput(errcode.Update, fmt.Sprintf("%q is not a UUID", s))
	}
	return patch.Set(entity.NewID[K](id)), nil
}

func groupInputs(op errcode.Operation, in []gen.SessionTemplateKernelGroupInput) ([]sessiontemplate.KernelGroup, error) {
	out := make([]sessiontemplate.KernelGroup, len(in))
	for i, g := range in {
		kg := sessiontemplate.KernelGroup{
			Role: g.Role, ReplicaCount: int32(g.ReplicaCount), ImageID: idOf[entity.ImageKind](g.ImageId),
			StartupCommand: g.StartupCommand, BootstrapScript: g.BootstrapScript,
		}
		if g.Shmem != nil {
			n, err := session.ParseSize(op, g.Shmem.Expr)
			if err != nil {
				return nil, err
			}
			kg.Shmem = &n
		}
		if g.Environ != nil {
			for _, e := range *g.Environ {
				kg.Environ = append(kg.Environ, sessiontemplate.Environ{Key: e.Key, Value: e.Value})
			}
		}
		if g.ResourceSlots != nil {
			for _, s := range *g.ResourceSlots {
				kg.ResourceSlots = append(kg.ResourceSlots, sessiontemplate.Slot{SlotName: s.SlotName, Quantity: s.Quantity})
			}
		}
		if g.VfolderMounts != nil {
			for _, m := range *g.VfolderMounts {
				mount, err := mountInput(op, m)
				if err != nil {
					return nil, err
				}
				kg.Mounts = append(kg.Mounts, mount)
			}
		}
		out[i] = kg
	}
	return out, nil
}

// mountInput converts a mount of a template. A mount stores its destination, so the request
// names it; none mounts nothing and is refused.
func mountInput(op errcode.Operation, m gen.SessionTemplateVFolderMountInput) (sessiontemplate.Mount, error) {
	if m.MountDestination == nil {
		return sessiontemplate.Mount{}, sessiontemplateapi.InvalidInput(op, "a mount of a template names its mount_destination")
	}
	out := sessiontemplate.Mount{VFolderID: entity.NewID[entity.VFolderKind](m.VfolderId), MountDestination: *m.MountDestination}
	if m.Subpath != nil {
		out.Subpath = *m.Subpath
	}
	if p := m.MountPermission; p != nil {
		switch *p {
		case gen.ReadOnly:
			v := "ro"
			out.Permission = &v
		case gen.ReadWrite:
			v := "rw"
			out.Permission = &v
		case gen.None:
			return out, sessiontemplateapi.InvalidInput(op, "a mount permission none mounts nothing")
		}
	}
	return out, nil
}

// response converts one template. The designated agents carry the id: the agent reader is not
// part of the session template API.
func response(t sessiontemplate.SessionTemplate) gen.SessionTemplate {
	out := gen.SessionTemplate{
		Id: t.ID.UUID(), Name: t.Name, DomainId: t.DomainID.UUID(), ProjectId: optID(t.ProjectID), UserId: t.UserID.UUID(),
		SessionType: gen.SessionType(t.SessionType), ClusterMode: gen.ClusterMode(dashed(t.ClusterMode)), Tag: t.Tag,
		ResourceGroupId: optID(t.ResourceGroupID), State: gen.SessionTemplateState(t.State),
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, DeletedAt: t.DeletedAt,
		DesignatedAgentIds: make([]openapi_types.UUID, len(t.AgentIDs)), KernelGroups: make([]gen.SessionTemplateKernelGroup, len(t.KernelGroups)),
	}
	for i, a := range t.AgentIDs {
		out.DesignatedAgentIds[i] = a.UUID()
	}
	for i, g := range t.KernelGroups {
		out.KernelGroups[i] = groupResponse(g)
	}
	if t.IngressFrontends != nil {
		list := make([]gen.SessionTemplateIngressFrontend, len(t.IngressFrontends))
		for i, f := range t.IngressFrontends {
			list[i] = gen.SessionTemplateIngressFrontend{AppName: f.AppName, IngressGatewayGroupId: optID(f.GroupID)}
		}
		out.IngressFrontends = &list
	}
	return out
}

func groupResponse(g sessiontemplate.KernelGroup) gen.SessionTemplateKernelGroup {
	out := gen.SessionTemplateKernelGroup{
		Id: g.ID, Role: g.Role, ReplicaCount: int(g.ReplicaCount), ImageId: optID(g.ImageID),
		StartupCommand: g.StartupCommand, BootstrapScript: g.BootstrapScript,
		Environ:       make([]gen.SessionTemplateEnviron, len(g.Environ)),
		ResourceSlots: make([]gen.SessionTemplateResourceSlot, len(g.ResourceSlots)),
		VfolderMounts: make([]gen.SessionTemplateVFolderMount, len(g.Mounts)),
	}
	if g.Shmem != nil {
		out.Shmem = &gen.BinarySizeInfo{Expr: session.SizeBytes(*g.Shmem), Display: session.FormatSize(*g.Shmem)}
	}
	for i, e := range g.Environ {
		out.Environ[i] = gen.SessionTemplateEnviron{Key: e.Key, Value: e.Value}
	}
	for i, s := range g.ResourceSlots {
		out.ResourceSlots[i] = gen.SessionTemplateResourceSlot{SlotName: s.SlotName, Quantity: s.Quantity}
	}
	for i, m := range g.Mounts {
		v := gen.SessionTemplateVFolderMount{VfolderId: m.VFolderID.UUID(), Subpath: m.Subpath, MountDestination: m.MountDestination}
		if m.Permission != nil {
			p := gen.ReadOnly
			if *m.Permission == "rw" {
				p = gen.ReadWrite
			}
			v.MountPermission = &p
		}
		out.VfolderMounts[i] = v
	}
	return out
}

func payload(res query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]) gen.PartialBulkSessionTemplatePayload {
	out := gen.PartialBulkSessionTemplatePayload{
		Successes: make([]gen.SessionTemplate, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, t := range res.Successes {
		out.Successes = append(out.Successes, response(t))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: sessiontemplateapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.SessionTemplateOrderBy) ([]query.Order[sessiontemplate.OrderField], error) {
	out := make([]query.Order[sessiontemplate.OrderField], 0, len(keys))
	for _, k := range keys {
		var field sessiontemplate.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = sessiontemplate.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = sessiontemplate.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = sessiontemplate.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(sessiontemplateapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[sessiontemplate.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func scopes(s gen.SessionTemplateScope) []sessiontemplate.Scope {
	var out []sessiontemplate.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, sessiontemplate.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, sessiontemplate.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, sessiontemplate.UserScope(entity.NewID[entity.UserKind](id)))
		}
	}
	return out
}

// fields are the fields of the filters of the admin and the scoped search.
type fields struct {
	Id          *gen.UUIDFilter
	Name        *gen.StringFilter
	SessionType *gen.SessionTypeEnumFilter
	ProjectId   *gen.UUIDFilter
	UserId      *gen.UUIDFilter
	State       *gen.SessionTemplateStateEnumFilter
	CreatedAt   *gen.DateTimeFilter
	UpdatedAt   *gen.DateTimeFilter

	Labels       *gen.EntityLabelRelationFilter
	KernelGroups *gen.SessionTemplateKernelGroupRelationFilter
}

func (f fields) filter() (sessiontemplate.Filter, error) {
	out := sessiontemplate.Filter{
		EntityID:  restfilter.UUID((*restfilter.UUIDInput)(f.Id)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		ProjectID: restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId)),
		UserID:    restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Labels:    labels(f.Labels),
	}
	if k := f.KernelGroups; k != nil {
		out.KernelGroups = kernelGroupRelation(k)
	}
	if s := f.SessionType; s != nil {
		e, err := restfilter.EnumFilter[gen.SessionType, string](sessiontemplateapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionType])(s))
		if err != nil {
			return out, err
		}
		out.SessionType = &query.StringFilter{Equals: e.Equals, NotEquals: e.NotEquals, In: e.In, NotIn: e.NotIn}
	}
	var err error
	if s := f.State; s != nil {
		out.State, err = restfilter.EnumFilter[gen.SessionTemplateState, lifecycle.State](sessiontemplateapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionTemplateState])(s))
	}
	return out, err
}

// adminFilter converts the filter of the admin search.
func adminFilter(f gen.AdminSessionTemplateFilter) (sessiontemplate.Filter, error) {
	out, err := fields{
		Id: f.Id, Name: f.Name, SessionType: f.SessionType, ProjectId: f.ProjectId, UserId: f.UserId,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Labels: f.Labels, KernelGroups: f.KernelGroups,
	}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, adminFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, adminFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, adminFilter)
	return out, err
}

func scopedFilter(f gen.ScopedSessionTemplateFilter) (sessiontemplate.Filter, error) {
	out, err := fields{
		Id: f.Id, Name: f.Name, SessionType: f.SessionType, ProjectId: f.ProjectId, UserId: f.UserId,
		State: f.State, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Labels: f.Labels, KernelGroups: f.KernelGroups,
	}.filter()
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND, scopedFilter); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR, scopedFilter); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT, scopedFilter)
	return out, err
}

func nested[F any](list *[]F, convert func(F) (sessiontemplate.Filter, error)) ([]sessiontemplate.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]sessiontemplate.Filter, len(*list))
	for i, f := range *list {
		c, err := convert(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// labels converts the labels filter of the generated type to the filter of the search.
func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	one := func(l *gen.EntityLabelFilter) *restfilter.LabelInput {
		if l == nil {
			return nil
		}
		return &restfilter.LabelInput{
			CreatedAt:  (*restfilter.DateTimeInput)(l.CreatedAt),
			EntityID:   (*restfilter.UUIDInput)(l.EntityId),
			EntityType: (*restfilter.StringInput)(l.EntityType),
			ID:         (*restfilter.UUIDInput)(l.Id),
			Key:        (*restfilter.StringInput)(l.Key),
			UpdatedAt:  (*restfilter.DateTimeInput)(l.UpdatedAt),
			Value:      (*restfilter.StringInput)(l.Value),
		}
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{Every: one(f.Every), Exists: f.Exists, None: one(f.None), Some: one(f.Some)})
}

// kernelGroupRelation converts the filter on the kernel groups of a template.
func kernelGroupRelation(f *gen.SessionTemplateKernelGroupRelationFilter) *query.Relation[sessiontemplate.KernelGroupFilter] {
	one := func(k *gen.SessionTemplateKernelGroupFilter) *sessiontemplate.KernelGroupFilter {
		if k == nil {
			return nil
		}
		return &sessiontemplate.KernelGroupFilter{
			FieldID: restfilter.UUID((*restfilter.UUIDInput)(k.Id)), Role: restfilter.String((*restfilter.StringInput)(k.Role)),
		}
	}
	return &query.Relation[sessiontemplate.KernelGroupFilter]{Some: one(f.Some), Every: one(f.Every), None: one(f.None), Exists: f.Exists}
}
