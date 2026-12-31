package deploymentstore_test

import (
	"context"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Every creation of a deployment needs the CREATE of an ingress in the project unless its list
// of ingress frontends is empty, one that makes no ingress included.
func TestCreateNeedsTheCreateOfAnIngress(t *testing.T) {
	e := newEnv(t)
	project := entity.NewID[entity.ProjectKind](e.project)
	image := e.image(t)
	plain := deployment.CreateInput{
		ProjectID: project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: revisionOfPorts(image),
	}
	model := e.modelInput(t)
	for _, id := range []entity.RuntimeID{image.Runtime(), model.Revision.ImageID.Runtime(), model.Revision.ModelMount.VFolderID.Runtime()} {
		e.provisionIn(t, id, project.Runtime())
	}
	without := map[entity.Type]rbac.Permission{
		deployment.Type(): rbac.PermissionCreate, deploymentgroup.Kind{}.Type(): rbac.PermissionCreate,
		entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead,
	}
	user := e.grantedUser(t, without)
	with := map[entity.Type]rbac.Permission{ingress.Kind{}.Type(): rbac.PermissionCreate}
	for k, v := range without {
		with[k] = v
	}
	permitted := e.grantedUser(t, with)

	creates := map[string]func(context.Context, []deployment.FrontendInput, string) error{
		"plain": func(ctx context.Context, list []deployment.FrontendInput, name string) error {
			in := plain
			in.Name, in.Frontends = name, list
			_, err := e.store.Create(ctx, in)
			return err
		},
		"model": func(ctx context.Context, list []deployment.FrontendInput, name string) error {
			in := model
			in.Name, in.Frontends = name, list
			_, err := e.store.CreateModel(ctx, in, noFile())
			return err
		},
		"component": func(ctx context.Context, list []deployment.FrontendInput, name string) error {
			c := e.plainComponent(t, "web", []int32{8000})
			c.Create.Frontends = list
			e.provisionIn(t, c.Create.Revision.ImageID.Runtime(), project.Runtime())
			_, err := e.store.CreateDeploymentGroup(ctx, e.groupOf(t, name, c), nil)
			return err
		},
	}
	for what, create := range creates {
		for range 2 {
			wantKind(t, create(user, nil, what+"-none"), errcode.Forbidden)
		}
		if err := create(user, []deployment.FrontendInput{}, what+"-empty"); err != nil {
			t.Errorf("%s with an empty list: %v", what, err)
		}
		if err := create(permitted, nil, what+"-permitted"); err != nil {
			t.Errorf("%s with the CREATE: %v", what, err)
		}
	}
}
