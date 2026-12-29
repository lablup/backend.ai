package resolver

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/clientipmaskingapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/deploymentapi"
	"github.com/lablup/backend.ai/internal/api/deploymentrevisionpresetapi"
	"github.com/lablup/backend.ai/internal/api/entityshareapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/api/vfolderautomountapi"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

func TestEntityShareNodeHasTheRelayIDTheUpperCaseStatusAndThePermissions(t *testing.T) {
	id, target, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	rcp := entity.RuntimeID{Type: "user", UUID: user}
	c := rbac.PermissionRead | rbac.PermissionSoftDelete
	n := entityShareNode(entityshare.EntityShare{
		ID: entity.NewID[entity.EntityShareKind](id), Target: entity.RuntimeID{Type: "vfolder", UUID: target},
		Recipient: &rcp, Cap: &c, Status: entityshare.StatusAccepted, CreatedAt: time.Unix(1, 0),
	})
	if n.EntityID != id || n.TargetEntityID != target || n.Status != gen.EntityShareStatusAccepted {
		t.Fatalf("node = %+v", n)
	}
	if n.ID != compat.EncodeRelayID(entityShareTypeName, id) {
		t.Fatalf("id = %q, want the Relay id of the share", n.ID)
	}
	if len(n.Permissions) != 2 || n.Permissions[0] != gen.PermissionBitRead || n.Permissions[1] != gen.PermissionBitSoftDelete {
		t.Fatalf("permissions = %v", n.Permissions)
	}
	if n.RecipientEntityType == nil || *n.RecipientEntityType != "user" {
		t.Fatalf("recipient = %+v", n.RecipientEntityType)
	}
}

func TestEntityShareNodeKeepsTheTargetName(t *testing.T) {
	name := "folder"
	if n := entityShareNode(entityshare.EntityShare{TargetName: &name}); n.TargetName == nil || *n.TargetName != name {
		t.Fatalf("targetName = %v, want %q", n.TargetName, name)
	}
	if n := entityShareNode(entityshare.EntityShare{}); n.TargetName != nil {
		t.Fatalf("targetName = %v, want nil", n.TargetName)
	}
}

func TestEntityShareNodeWithNoCapHasNoPermissions(t *testing.T) {
	n := entityShareNode(entityshare.EntityShare{Status: entityshare.StatusPending})
	if n.Permissions == nil || len(n.Permissions) != 0 {
		t.Fatalf("permissions = %#v, want an empty list", n.Permissions)
	}
}

func TestEntityShareFilterLowersTheStatusAndKeepsTheNesting(t *testing.T) {
	pending := gen.EntityShareStatusPending
	f := entityShareFilter(gen.ScopedEntityShareFilter{
		Status: &gen.EntityShareStatusEnumFilter{Equals: &pending},
		Or:     []*gen.ScopedEntityShareFilter{{Status: &gen.EntityShareStatusEnumFilter{In: []gen.EntityShareStatus{gen.EntityShareStatusRevoked}}}},
	})
	if f.Status == nil || f.Status.Equals == nil || *f.Status.Equals != entityshare.StatusPending {
		t.Fatalf("status = %+v, want pending", f.Status)
	}
	if len(f.Or) != 1 || f.Or[0].Status == nil || f.Or[0].Status.In[0] != entityshare.StatusRevoked {
		t.Fatalf("nested = %+v", f.Or)
	}
}

func TestEntityShareCreateInputKeepsThePermissionsAndTheRecipient(t *testing.T) {
	user := uuid.Must(uuid.NewV7())
	in, err := entityShareCreateInput(gen.CreateEntityShareInput{
		TargetEntityType: "vfolder", TargetEntityID: uuid.Must(uuid.NewV7()),
		Recipient:   &gen.EntityShareRecipient{UserID: &user},
		Permissions: []gen.PermissionBit{gen.PermissionBitRead},
	})
	if err != nil || in.Cap == nil || *in.Cap != rbac.PermissionRead || in.Recipient.User == nil || in.Recipient.User.UUID() != user {
		t.Fatalf("input = %+v, %v", in, err)
	}
}

type vfolderBulkGet struct {
	vfolderapi.Ops
	folders []vfolder.VFolder
}

func (f vfolderBulkGet) BulkGet(context.Context, []entity.VFolderID) (query.Partial[entity.VFolderID, vfolder.VFolder], error) {
	return query.Partial[entity.VFolderID, vfolder.VFolder]{Successes: f.folders}, nil
}

type autoMountBulkGet struct {
	vfolderautomountapi.Ops
	rows []vfolderautomount.AutoMount
}

func (f autoMountBulkGet) BulkGet(context.Context, []entity.VFolderAutoMountID) (query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount], error) {
	return query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount]{Successes: f.rows}, nil
}

type maskingBulkGet struct {
	clientipmaskingapi.Ops
	rows []clientipmasking.Policy
}

func (f maskingBulkGet) BulkGet(context.Context, []entity.ClientIPMaskingPolicyID) (query.Partial[entity.ClientIPMaskingPolicyID, clientipmasking.Policy], error) {
	return query.Partial[entity.ClientIPMaskingPolicyID, clientipmasking.Policy]{Successes: f.rows}, nil
}

type allowListBulkGet struct {
	appconfigapi.AllowListItemOps
	rows []appconfig.AllowListItem
}

func (f allowListBulkGet) BulkGet(context.Context, []entity.AppConfigAllowListItemID) (query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem], error) {
	return query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem]{Successes: f.rows}, nil
}

type presetBulkGet struct {
	deploymentrevisionpresetapi.Ops
	rows []deploymentrevisionpreset.Preset
}

func (f presetBulkGet) BulkGet(context.Context, []entity.DeploymentPresetID) (query.Partial[entity.DeploymentPresetID, deploymentrevisionpreset.Preset], error) {
	return query.Partial[entity.DeploymentPresetID, deploymentrevisionpreset.Preset]{Successes: f.rows}, nil
}

type modelBulkGet struct {
	deploymentapi.Ops
	rows []deployment.ModelDeployment
}

func (f modelBulkGet) BulkGetModel(context.Context, []modeldeployment.ModelDeploymentID) (query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment], error) {
	return query.Partial[modeldeployment.ModelDeploymentID, deployment.ModelDeployment]{Successes: f.rows}, nil
}

// entityNodeCases are the entity types whose node was not found under the CamelCase of the
// type: the resolver of each is set with a read that answers a row (found) or none.
func entityNodeCases(id uuid.UUID) []struct {
	typ  entity.Type
	want gen.Node
	set  func(r *Resolver, found bool)
} {
	type c = struct {
		typ  entity.Type
		want gen.Node
		set  func(r *Resolver, found bool)
	}
	return []c{
		{entity.VFolderKind{}.Type(), (*gen.VFolder)(nil), func(r *Resolver, found bool) {
			f := vfolderBulkGet{}
			if found {
				f.folders = []vfolder.VFolder{{ID: entity.NewID[entity.VFolderKind](id), Name: "data"}}
			}
			r.UseVFolders(f)
		}},
		{entity.VFolderAutoMountKind{}.Type(), (*gen.VFolderAutoMount)(nil), func(r *Resolver, found bool) {
			f := autoMountBulkGet{}
			if found {
				f.rows = []vfolderautomount.AutoMount{{ID: entity.NewID[entity.VFolderAutoMountKind](id)}}
			}
			r.UseVFolderAutoMounts(f)
		}},
		{entity.ClientIPMaskingPolicyKind{}.Type(), (*gen.ClientIPMaskingPolicy)(nil), func(r *Resolver, found bool) {
			f := maskingBulkGet{}
			if found {
				f.rows = []clientipmasking.Policy{{ID: entity.NewID[entity.ClientIPMaskingPolicyKind](id)}}
			}
			r.UseClientIPMaskingPolicies(f)
		}},
		{entity.AppConfigAllowListItemKind{}.Type(), (*gen.AppConfigAllowListItem)(nil), func(r *Resolver, found bool) {
			f := allowListBulkGet{}
			if found {
				f.rows = []appconfig.AllowListItem{{ID: entity.NewID[entity.AppConfigAllowListItemKind](id)}}
			}
			r.UseAppConfigAllowListItems(f)
		}},
		{entity.DeploymentPresetKind{}.Type(), (*gen.DeploymentRevisionPreset)(nil), func(r *Resolver, found bool) {
			f := presetBulkGet{}
			if found {
				f.rows = []deploymentrevisionpreset.Preset{{ID: entity.NewID[entity.DeploymentPresetKind](id)}}
			}
			r.UseDeploymentRevisionPresets(f)
		}},
		{modeldeployment.Kind{}.Type(), (*gen.ModelDeployment)(nil), func(r *Resolver, found bool) {
			f := modelBulkGet{}
			if found {
				f.rows = []deployment.ModelDeployment{{ID: entity.NewID[modeldeployment.Kind](id)}}
			}
			r.UseDeployments(f)
		}},
	}
}

func TestTheTargetOfAShareIsTheNodeOfTheGraphQLTypeOfItsEntityType(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	for _, c := range entityNodeCases(id) {
		r := &Resolver{}
		c.set(r, true)
		ctx := context.WithValue(t.Context(), loadersKey{}, r.newLoaders())
		n, err := r.entityNode(ctx, string(c.typ), id)
		if err != nil || n == nil || reflect.TypeOf(n) != reflect.TypeOf(c.want) {
			t.Errorf("%s: node = %#v, %v; want a %T", c.typ, n, err, c.want)
		}
	}
}

func TestTheTargetOfAShareIsNilWhenTheReadAnswersNoRow(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	for _, c := range entityNodeCases(id) {
		r := &Resolver{}
		c.set(r, false)
		ctx := context.WithValue(t.Context(), loadersKey{}, r.newLoaders())
		n, err := r.entityNode(ctx, string(c.typ), id)
		if err != nil || n != nil {
			t.Errorf("%s: node = %#v, %v; want nil", c.typ, n, err)
		}
	}
}

// unmappedEntityTypes are the entity types of permission.EntityTypes that have no node: an
// auth_provider is a login method with no GraphQL type, so a share of one has no target to
// read, and a deployment_group, an ingress_group and an ingress have no GraphQL type.
func unmappedEntityTypes() []entity.Type {
	return []entity.Type{
		entity.AuthProviderKind{}.Type(), deploymentgroup.Kind{}.Type(), ingressgroup.Kind{}.Type(), ingress.Kind{}.Type(),
	}
}

func TestEveryEntityTypeAShareMayNameHasANodeLoaderOrIsExcluded(t *testing.T) {
	loaders := (&Resolver{}).newLoaders().nodes
	mapped := entityNodeTypes()
	for _, name := range permission.EntityTypes() {
		typ := entity.Type(name)
		if slices.Contains(unmappedEntityTypes(), typ) {
			if _, ok := mapped[typ]; ok {
				t.Errorf("%s is excluded and mapped", typ)
			}
			continue
		}
		gqlType, ok := mapped[typ]
		if !ok {
			t.Errorf("entity type %s has no GraphQL type in entityNodeTypes", typ)
			continue
		}
		if _, ok := loaders[gqlType]; !ok {
			t.Errorf("entity type %s maps to %s, which has no node loader", typ, gqlType)
		}
	}
	for typ := range mapped {
		if !slices.Contains(permission.EntityTypes(), string(typ)) {
			t.Errorf("entityNodeTypes names %s, which a share may not name", typ)
		}
	}
}

type failingGet struct {
	entityshareapi.Ops
	err error
}

func (f failingGet) Get(context.Context, entity.EntityShareID) (entityshare.EntityShare, error) {
	return entityshare.EntityShare{}, f.err
}

func TestEntityShareNodesAnswerNilForARefusalAndReturnOtherErrors(t *testing.T) {
	key := []nodeKey{{First: uuid.Must(uuid.NewV7())}}
	for _, kind := range []errcode.Kind{errcode.NotFound, errcode.Forbidden, errcode.InvalidInput} {
		r := &Resolver{}
		r.EntityShares = failingGet{err: errcode.NewEntity(entityshare.Type(), errcode.Read, kind)}
		out, errs := r.entityShareNodes(t.Context(), key)
		if errs != nil || len(out) != 1 || out[0] != nil {
			t.Errorf("%s: nodes = %v, %v; want a nil node", kind, out, errs)
		}
	}
	r := &Resolver{}
	r.EntityShares = failingGet{err: errors.New("database is down")}
	if _, errs := r.entityShareNodes(t.Context(), key); len(errs) != 1 {
		t.Fatalf("errs = %v, want the error returned", errs)
	}
}
