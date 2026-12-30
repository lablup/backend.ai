package entitysharesrest

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/entityshareapi"
	"github.com/lablup/backend.ai/internal/api/rest/entityshares/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

type captureOps struct {
	entityshareapi.Ops
	create entityshare.CreateInput
	scoped entityshare.ScopedSearchInput
	my     entityshare.MySearchInput
}

func (c *captureOps) Create(_ context.Context, in entityshare.CreateInput) (entityshare.EntityShare, error) {
	c.create = in
	cap := rbac.PermissionRead
	return entityshare.EntityShare{Status: entityshare.StatusPending, Cap: &cap}, nil
}

func (c *captureOps) ScopedSearch(_ context.Context, in entityshare.ScopedSearchInput) (query.Result[entityshare.EntityShare], error) {
	c.scoped = in
	return query.Result[entityshare.EntityShare]{}, nil
}

func (c *captureOps) MySearch(_ context.Context, in entityshare.MySearchInput) (query.Result[entityshare.EntityShare], error) {
	c.my = in
	return query.Result[entityshare.EntityShare]{}, nil
}

func TestCreateKeepsTheTargetTheRecipientAndTheCap(t *testing.T) {
	ops := &captureOps{}
	target, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	perms := []gen.PermissionBit{gen.Read, gen.Update}
	res, err := (&Handler{ops: ops}).CreateEntityShare(t.Context(), gen.CreateEntityShareRequestObject{Body: &gen.CreateEntityShareInput{
		TargetEntityType: "vfolder", TargetEntityId: target, Recipient: gen.EntityShareRecipient{UserId: &user}, Permissions: &perms,
	}})
	if err != nil {
		t.Fatal(err)
	}
	in := ops.create
	want := rbac.PermissionRead | rbac.PermissionUpdate
	if in.Target != (entity.RuntimeID{Type: "vfolder", UUID: target}) || in.Recipient.User == nil || in.Recipient.User.UUID() != user || in.Cap == nil || *in.Cap != want {
		t.Fatalf("create input = %+v", in)
	}
	got := res.(gen.CreateEntityShare201JSONResponse)
	if got.Status != gen.Pending || len(got.Permissions) != 1 || got.Permissions[0] != gen.Read {
		t.Fatalf("response = %+v", got)
	}
}

func TestCreateWithNoPermissionsIsEveryOperation(t *testing.T) {
	ops := &captureOps{}
	email := "a@example.com"
	_, err := (&Handler{ops: ops}).CreateEntityShare(t.Context(), gen.CreateEntityShareRequestObject{Body: &gen.CreateEntityShareInput{
		TargetEntityType: "vfolder", TargetEntityId: uuid.Must(uuid.NewV7()), Recipient: gen.EntityShareRecipient{Email: &email},
	}})
	if err != nil || ops.create.Cap != nil || ops.create.Recipient.Email == nil {
		t.Fatalf("create input = %+v, %v", ops.create, err)
	}
}

func TestScopedSearchKeepsEveryList(t *testing.T) {
	ops := &captureOps{}
	u, p, s, tg := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	_, err := (&Handler{ops: ops}).ScopedSearchEntityShares(t.Context(), gen.ScopedSearchEntitySharesRequestObject{
		Body: &gen.ScopedSearchEntitySharesInput{Scope: gen.EntityShareScope{
			RecipientUserIds:    &[]uuid.UUID{u},
			RecipientProjectIds: &[]uuid.UUID{p},
			SharerUserIds:       &[]uuid.UUID{s},
			Targets:             &[]gen.EntityShareTargetInput{{EntityType: "vfolder", EntityId: tg}},
		}},
	})
	sc := ops.scoped.Scope
	if err != nil || len(sc.RecipientUsers) != 1 || len(sc.RecipientProjects) != 1 || len(sc.Sharers) != 1 || len(sc.Targets) != 1 || sc.Targets[0].UUID != tg {
		t.Fatalf("scope = %+v, %v", sc, err)
	}
}

func TestMySearchKeepsTheSidesAndTheStatusFilter(t *testing.T) {
	ops := &captureOps{}
	sides := []gen.EntityShareSide{gen.Sharer}
	pending := gen.Pending
	_, err := (&Handler{ops: ops}).MySearchEntityShares(t.Context(), gen.MySearchEntitySharesRequestObject{
		Body: &gen.MySearchEntitySharesInput{Sides: &sides, Filter: &gen.ScopedEntityShareFilter{Status: &gen.EntityShareStatusEnumFilter{Equals: &pending}}},
	})
	if err != nil || len(ops.my.Sides) != 1 || ops.my.Sides[0] != entityshare.SideSharer {
		t.Fatalf("sides = %+v, %v", ops.my.Sides, err)
	}
	if f := ops.my.Filter.Status; f == nil || f.Equals == nil || *f.Equals != entityshare.StatusPending {
		t.Fatalf("status filter = %+v", f)
	}
}

func TestResponseKeepsTheTargetName(t *testing.T) {
	name := "folder"
	if got, err := response(entityshare.EntityShare{TargetName: &name}); err != nil || got.TargetName == nil || *got.TargetName != name {
		t.Fatalf("target_name = %v, want %q", got.TargetName, name)
	}
	if got, err := response(entityshare.EntityShare{}); err != nil || got.TargetName != nil {
		t.Fatalf("target_name = %v, want nil", got.TargetName)
	}
}

// 32 is the removed USE: a cap of it alone would otherwise be answered as every operation.
func TestAStoredBitThatIsNoOperationIsAnError(t *testing.T) {
	c := rbac.Permission(32)
	if _, err := response(entityshare.EntityShare{Cap: &c}); !errors.Is(err, errcode.Internal) {
		t.Fatalf("response = %v, want an internal error", err)
	}
}
