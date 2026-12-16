package resolver

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/entityshareapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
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

func TestCamelCaseOfAnEntityType(t *testing.T) {
	if got := camelCase("login_client_type"); got != "LoginClientType" {
		t.Fatalf("camelCase = %q", got)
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
