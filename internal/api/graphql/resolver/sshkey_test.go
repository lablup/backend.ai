package resolver

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

func TestSSHKeyNodeHasNoPrivateKeyAndTheRelayID(t *testing.T) {
	id, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	k := sshkey.SSHKey{
		ID: entity.NewFieldID[entity.SSHKeyKind](id), UserID: entity.NewID[entity.UserKind](user),
		PublicKey: "ssh-ed25519 AAAA", IsDefault: true, CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(2, 0),
	}
	n := sshKeyNode(k)
	if n.FieldID != id || n.UserID != user || !n.IsDefault || n.PublicKey != k.PublicKey {
		t.Fatalf("node = %+v", n)
	}
	if n.ID != compat.EncodeRelayID(sshKeyTypeName, id) {
		t.Fatalf("id = %q, want the Relay id of the key", n.ID)
	}
}

func TestSSHKeyScopedFilterKeepsTheNesting(t *testing.T) {
	def := true
	f := sshKeyScopedFilter(gen.ScopedSSHKeyFilter{
		IsDefault: &def,
		Or:        []*gen.ScopedSSHKeyFilter{{IsDefault: &def}},
	})
	if f.IsDefault == nil || !*f.IsDefault || len(f.Or) != 1 || f.Or[0].IsDefault == nil {
		t.Fatalf("filter = %+v", f)
	}
}

func TestSSHKeyOrdersKeepTheDirection(t *testing.T) {
	asc, desc := gen.OrderDirectionAsc, gen.OrderDirectionDesc
	got := sshKeyOrders([]*gen.SSHKeyOrderBy{{UpdatedAt: &asc}, {CreatedAt: &desc}})
	want := []query.Order[sshkey.OrderField]{
		{Field: sshkey.OrderUpdatedAt, Direction: query.Asc},
		{Field: sshkey.OrderCreatedAt, Direction: query.Desc},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("orders = %+v, want %+v", got, want)
	}
}
