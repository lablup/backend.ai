package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/entityshareapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressgatewayentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// entityShareTypeName is the GraphQL type name of an entity share, the type name of its Relay id.
const entityShareTypeName = "EntityShare"

// entityShareResolvers is the part of the Resolver the EntityShare resolvers read: its Ops field
// and, in addNodeLoaders, its node loader.
type entityShareResolvers struct {
	// EntityShares runs the operations of the entity share.
	EntityShares entityshareapi.Ops
}

func (*entityShareResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[entityShareTypeName] = dataloadgen.NewLoader(r.entityShareNodes, opts...)
}

// UseEntityShares gives the resolver the Ops of the entity shares.
func (r *Resolver) UseEntityShares(ops entityshareapi.Ops) { r.EntityShares = ops }

func entityShareID(id uuid.UUID) entity.EntityShareID {
	return entity.NewID[entity.EntityShareKind](id)
}

func entityShareNode(v entityshare.EntityShare) (*gen.EntityShare, error) {
	out := &gen.EntityShare{
		ID: compat.EncodeID(entityShareTypeName, v.ID), EntityID: v.ID.UUID(),
		TargetEntityType: string(v.Target.Type), TargetEntityID: v.Target.UUID, TargetName: v.TargetName,
		RecipientEmail: v.RecipientEmail, Status: gen.EntityShareStatus(strings.ToUpper(string(v.Status))),
		ExpiresAt: v.ExpiresAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, Permissions: []gen.PermissionBit{},
	}
	if v.SharerUserID != nil {
		id := v.SharerUserID.UUID()
		out.SharerUserID = &id
	}
	if v.Recipient != nil {
		t, id := string(v.Recipient.Type), v.Recipient.UUID
		out.RecipientEntityType, out.RecipientEntityID = &t, &id
	}
	for _, b := range v.Permissions() {
		name, err := permissionBitName(int(b))
		if err != nil {
			return nil, err
		}
		out.Permissions = append(out.Permissions, name)
	}
	return out, nil
}

func entitySharePage(res query.Result[entityshare.EntityShare]) (*gen.EntitySharePage, error) {
	out := &gen.EntitySharePage{Items: make([]*gen.EntityShare, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		node, err := entityShareNode(v)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, node)
	}
	return out, nil
}

func entityShareOrders(keys []*gen.EntityShareOrderBy) []query.Order[entityshare.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[entityshare.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[entityshare.OrderField]{Field: entityshare.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[entityshare.OrderField]{Field: entityshare.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

func entityShareFilter(f gen.ScopedEntityShareFilter) entityshare.Filter {
	out := entityshare.Filter{
		EntityID: uuidFilter(f.EntityID), TargetType: stringFilter(f.TargetEntityType), TargetID: uuidFilter(f.TargetEntityID),
		SharerUserID: uuidFilter(f.SharerUserID), RecipientType: stringFilter(f.RecipientEntityType),
		RecipientID: uuidFilter(f.RecipientEntityID), RecipientEmail: stringFilter(f.RecipientEmail),
		ExpiresAt: timeFilter(f.ExpiresAt), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		Labels: entityLabelRelationFilter(f.Labels),
	}
	if s := f.Status; s != nil {
		out.Status = enumFilter[gen.EntityShareStatus, entityshare.Status](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	out.And, out.Or, out.Not = nestedEntityShareFilters(f.And), nestedEntityShareFilters(f.Or), nestedEntityShareFilters(f.Not)
	return out
}

func nestedEntityShareFilters(list []*gen.ScopedEntityShareFilter) []entityshare.Filter {
	if len(list) == 0 {
		return nil
	}
	out := make([]entityshare.Filter, len(list))
	for i, f := range list {
		out[i] = entityShareFilter(*f)
	}
	return out
}

func entityShareSearchInput(ctx context.Context, filter *gen.ScopedEntityShareFilter, orderBy []*gen.EntityShareOrderBy, limit, offset *int) (entityshare.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return entityshare.SearchInput{}, err
	}
	in := entityshare.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = entityShareFilter(*filter)
	}
	if orderBy != nil {
		in.Order = entityShareOrders(orderBy)
	}
	return in, nil
}

func entityShareScope(s gen.EntityShareScope) entityshare.Scope {
	var out entityshare.Scope
	for _, id := range s.RecipientUserIds {
		out.RecipientUsers = append(out.RecipientUsers, entity.NewID[entity.UserKind](id))
	}
	for _, id := range s.RecipientProjectIds {
		out.RecipientProjects = append(out.RecipientProjects, entity.NewID[entity.ProjectKind](id))
	}
	for _, id := range s.SharerUserIds {
		out.Sharers = append(out.Sharers, entity.NewID[entity.UserKind](id))
	}
	for _, t := range s.Targets {
		out.Targets = append(out.Targets, entity.RuntimeID{Type: entity.Type(t.EntityType), UUID: t.EntityID})
	}
	return out
}

func entityShareCreateInput(in gen.CreateEntityShareInput) (entityshare.CreateInput, error) {
	names := make([]string, len(in.Permissions))
	for i, p := range in.Permissions {
		names[i] = string(p)
	}
	mask, err := entityshare.CapOf(names)
	if err != nil {
		return entityshare.CreateInput{}, err
	}
	out := entityshare.CreateInput{
		Target: entity.RuntimeID{Type: entity.Type(in.TargetEntityType), UUID: in.TargetEntityID}, Cap: mask, ExpiresAt: in.ExpiresAt,
	}
	if r := in.Recipient; r != nil {
		if r.UserID != nil {
			id := entity.NewID[entity.UserKind](*r.UserID)
			out.Recipient.User = &id
		}
		if r.ProjectID != nil {
			id := entity.NewID[entity.ProjectKind](*r.ProjectID)
			out.Recipient.Project = &id
		}
		out.Recipient.Email = r.Email
	}
	return out, nil
}

// entityShareNodes is the batch function of the EntityShare loader: it reads each share and
// answers one node per key, in the order of keys. A share that is missing or unreadable, and a
// key that is not of a row, is a nil node. The store has no bulk get yet, so each key is a read.
func (r *Resolver) entityShareNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	for i, k := range keys {
		if !k.isRow() {
			continue
		}
		v, err := r.EntityShares.Get(ctx, entityShareID(k.First))
		switch kind, _ := errcode.KindOf(err); {
		case err == nil:
			node, err := entityShareNode(v)
			if err != nil {
				return nil, []error{err}
			}
			out[i] = node
		case kind == errcode.NotFound, kind == errcode.Forbidden, kind == errcode.InvalidInput:
		default:
			return nil, []error{err}
		}
	}
	return out, nil
}

// entityNode loads the node of an entity of a type that entityNodeTypes names; any other type
// is nil.
func (r *Resolver) entityNode(ctx context.Context, typ string, id uuid.UUID) (gen.Node, error) {
	name, ok := entityNodeTypes()[entity.Type(typ)]
	if !ok {
		return nil, nil
	}
	l, ok := r.loadersOf(ctx).nodes[name]
	if !ok {
		return nil, nil
	}
	return l.Load(ctx, nodeKey{First: id})
}

// entityNodeTypes maps each entity type a share may name to the GraphQL type of its node.
func entityNodeTypes() map[entity.Type]string {
	return map[entity.Type]string{
		entity.AgentKind{}.Type():                      agentTypeName,
		recipeentity.Kind{}.Type():                     recipeTypeName,
		entity.AppConfigAllowListItemKind{}.Type():     appConfigAllowListItemTypeName,
		entity.AppConfigDefinitionKind{}.Type():        appConfigDefinitionTypeName,
		entity.AppConfigFragmentKind{}.Type():          appConfigFragmentTypeName,
		entity.ArtifactRegistryKind{}.Type():           artifactRegistryTypeName,
		entity.ArtifactStorageKind{}.Type():            artifactStorageTypeName,
		entity.ArtifactKind{}.Type():                   artifactTypeName,
		entity.AutoGeneratedFileKind{}.Type():          autoGeneratedFileTypeName,
		entity.ClientIPMaskingPolicyKind{}.Type():      clientIPMaskingPolicyTypeName,
		entity.ContainerRegistryNamespaceKind{}.Type(): containerRegistryNamespaceTypeName,
		entity.ContainerRegistryKind{}.Type():          containerRegistryTypeName,
		entity.CredentialKind{}.Type():                 credentialTypeName,
		entity.DeploymentPresetKind{}.Type():           deploymentRevisionPresetTypeName,
		entity.DeploymentKind{}.Type():                 deploymentTypeName,
		deploymentgroup.Kind{}.Type():                  deploymentGroupTypeName,
		entity.DomainKind{}.Type():                     domainTypeName,
		entity.EntityShareKind{}.Type():                entityShareTypeName,
		entity.ExecutionEnvironmentKind{}.Type():       executionEnvironmentTypeName,
		entity.IdleCheckerKind{}.Type():                idleCheckerTypeName,
		entity.ImageKind{}.Type():                      imageTypeName,
		ingress.Kind{}.Type():                          ingressTypeName,
		ingressgatewaygroupentity.Kind{}.Type():        ingressGatewayGroupTypeName,
		ingressgatewayentity.Kind{}.Type():             ingressGatewayTypeName,
		entity.LoginClientTypeKind{}.Type():            loginClientTypeTypeName,
		entity.ModelCardKind{}.Type():                  modelCardTypeName,
		entity.NetworkKind{}.Type():                    networkTypeName,
		entity.NotificationChannelKind{}.Type():        notificationChannelTypeName,
		entity.NotificationRuleKind{}.Type():           notificationRuleTypeName,
		entity.ProjectKind{}.Type():                    projectTypeName,
		entity.ResourceGroupKind{}.Type():              resourceGroupTypeName,
		entity.ResourcePolicyKind{}.Type():             resourcePolicyTypeName,
		entity.ResourcePresetKind{}.Type():             resourcePresetTypeName,
		entity.ResourceSlotTypeKind{}.Type():           resourceSlotTypeTypeName,
		devicemodelentity.Kind{}.Type():                deviceModelTypeName,
		entity.RetentionPolicyKind{}.Type():            retentionPolicyTypeName,
		entity.RolePresetKind{}.Type():                 rolePresetTypeName,
		entity.RoleKind{}.Type():                       roleTypeName,
		entity.RuntimeVariantPresetKind{}.Type():       runtimeVariantPresetTypeName,
		entity.RuntimeVariantKind{}.Type():             runtimeVariantTypeName,
		entity.SchedulingProfileKind{}.Type():          schedulingProfileTypeName,
		entity.SessionGroupKind{}.Type():               sessionGroupTypeName,
		entity.SessionProfileKind{}.Type():             sessionProfileTypeName,
		entity.SessionTemplateKind{}.Type():            sessionTemplateTypeName,
		entity.SessionKind{}.Type():                    sessionTypeName,
		entity.StorageBackendKind{}.Type():             storageBackendTypeName,
		entity.StorageGroupKind{}.Type():               storageGroupTypeName,
		entity.StorageNamespaceKind{}.Type():           storageNamespaceTypeName,
		entity.StoragePolicyKind{}.Type():              storagePolicyTypeName,
		entity.StorageProfileKind{}.Type():             storageProfileTypeName,
		entity.StorageVolumeKind{}.Type():              storageVolumeTypeName,
		entity.SystemSessionEnvironKind{}.Type():       systemSessionEnvironTypeName,
		entity.UserKind{}.Type():                       userTypeName,
		entity.VFolderAutoMountKind{}.Type():           vfolderAutoMountTypeName,
		entity.VFolderKind{}.Type():                    vfolderTypeName,
	}
}
