package entitysharestore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// useCaps counts the USE caps of the edges to the target.
func (f *fixture) useCaps(t *testing.T, target entity.RuntimeID) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_membership_caps c
		JOIN entity_memberships m ON m.id = c.membership_id JOIN virtual_entities v ON v.id = m.member_entity_id
		WHERE v.entity_id = $1 AND c.permission = $2`, target.UUID, int16(rbac.PermissionUse)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAShareGivesUseOnASessionAndIsReadBack(t *testing.T) {
	f := newFixture(t)
	session := entity.RuntimeID{Type: entity.SessionKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	addNode(t, f.pool, session)
	cap := rbac.PermissionRead | rbac.PermissionUse
	share, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: session, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &cap,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []rbac.Permission{rbac.PermissionRead, rbac.PermissionUse}
	got, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID)
	if err != nil || !slices.Equal(got.Permissions(), want) || f.useCaps(t, session) != 1 {
		t.Fatalf("Accept = %+v, %v; want READ and USE", got, err)
	}
}

// USE is no operation of a vfolder: an offer that names it is refused, and a share with no cap
// gives none.
func TestAShareGivesNoUseOnAVFolder(t *testing.T) {
	f := newFixture(t)
	cap := rbac.PermissionUse
	_, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: f.vfolder, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &cap,
	})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Create = %v, want InvalidInput", err)
	}
	share := f.offer(t, nil)
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), share.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.useCaps(t, f.vfolder); n != 0 {
		t.Fatalf("USE caps of the vfolder = %d, want 0", n)
	}
}
