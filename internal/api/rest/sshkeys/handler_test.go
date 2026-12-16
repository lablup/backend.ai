package sshkeysrest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/sshkeys/gen"
	"github.com/lablup/backend.ai/internal/api/sshkeyapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

// captureOps records the calls of the handler.
type captureOps struct {
	sshkeyapi.Ops
	created sshkey.CreateInput
	my      string
	scoped  sshkey.ScopedSearchInput
	mine    sshkey.SearchInput
	updated entity.SSHKeyID
}

func (c *captureOps) Create(_ context.Context, in sshkey.CreateInput) (sshkey.SSHKey, error) {
	c.created = in
	return sshkey.SSHKey{ID: entity.NewFieldID[entity.SSHKeyKind](uuid.Must(uuid.NewV7())), UserID: in.UserID, PublicKey: in.PublicKey}, nil
}

func (c *captureOps) CreateMy(_ context.Context, publicKey string) (sshkey.SSHKey, error) {
	c.my = publicKey
	return sshkey.SSHKey{PublicKey: publicKey, IsDefault: true}, nil
}

func (c *captureOps) Update(_ context.Context, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	c.updated = id
	return sshkey.SSHKey{ID: id, IsDefault: true}, nil
}

func (c *captureOps) ScopedSearch(_ context.Context, in sshkey.ScopedSearchInput) (query.Result[sshkey.SSHKey], error) {
	c.scoped = in
	return query.Result[sshkey.SSHKey]{Total: 1, Items: []sshkey.SSHKey{{PublicKey: "k"}}}, nil
}

func (c *captureOps) MySearch(_ context.Context, in sshkey.SearchInput) (query.Result[sshkey.SSHKey], error) {
	c.mine = in
	return query.Result[sshkey.SSHKey]{}, nil
}

func TestCreateKeepsTheUserAndTheKey(t *testing.T) {
	ops := &captureOps{}
	user := uuid.Must(uuid.NewV7())
	res, err := (&Handler{ops: ops}).CreateSshKey(t.Context(), gen.CreateSshKeyRequestObject{Body: &gen.CreateSSHKeyInput{UserId: user, PublicKey: "ssh-ed25519 AAAA"}})
	if err != nil {
		t.Fatal(err)
	}
	if ops.created.UserID.UUID() != user || ops.created.PublicKey != "ssh-ed25519 AAAA" {
		t.Fatalf("Create got %+v", ops.created)
	}
	if got, ok := res.(gen.CreateSshKey201JSONResponse); !ok || got.UserId != user {
		t.Fatalf("response = %#v", res)
	}
}

func TestCreateMyTakesTheKeyOnly(t *testing.T) {
	ops := &captureOps{}
	if _, err := (&Handler{ops: ops}).CreateMySshKey(t.Context(), gen.CreateMySshKeyRequestObject{Body: &gen.CreateMySSHKeyInput{PublicKey: "ssh-ed25519 AAAA"}}); err != nil {
		t.Fatal(err)
	}
	if ops.my != "ssh-ed25519 AAAA" {
		t.Fatalf("CreateMy got %q", ops.my)
	}
}

func TestUpdateNamesTheKey(t *testing.T) {
	ops := &captureOps{}
	id := uuid.Must(uuid.NewV7())
	if _, err := (&Handler{ops: ops}).UpdateSshKey(t.Context(), gen.UpdateSshKeyRequestObject{SshKeyId: id, Body: &gen.UpdateSSHKeyInput{IsDefault: true}}); err != nil {
		t.Fatal(err)
	}
	if ops.updated.UUID() != id {
		t.Fatalf("Update got %v, want %v", ops.updated, id)
	}
}

func TestScopedSearchKeepsTheUsersAndTheFilter(t *testing.T) {
	ops := &captureOps{}
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	def := true
	limit := 5
	desc := gen.OrderDirection("desc")
	res, err := (&Handler{ops: ops}).ScopedSearchSSHKeys(t.Context(), gen.ScopedSearchSSHKeysRequestObject{Body: &gen.ScopedSearchSSHKeysInput{
		Scope:   gen.SSHKeyScope{UserIds: []uuid.UUID{a, b}},
		Filter:  &gen.ScopedSSHKeyFilter{IsDefault: &def},
		Limit:   &limit,
		OrderBy: &[]gen.SSHKeyOrderBy{{CreatedAt: &desc}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	in := ops.scoped
	if len(in.UserIDs) != 2 || in.UserIDs[0].UUID() != a || in.UserIDs[1].UUID() != b {
		t.Fatalf("users = %v", in.UserIDs)
	}
	if in.Filter.IsDefault == nil || !*in.Filter.IsDefault || len(in.Order) != 1 || in.Order[0].Direction != query.Desc {
		t.Fatalf("input = %+v", in)
	}
	if got := res.(gen.ScopedSearchSSHKeys200JSONResponse); got.TotalCount != 1 || len(got.Items) != 1 {
		t.Fatalf("response = %+v", got)
	}
}

func TestMySearchReachesTheOwnOperation(t *testing.T) {
	ops := &captureOps{}
	if _, err := (&Handler{ops: ops}).MySearchSSHKeys(t.Context(), gen.MySearchSSHKeysRequestObject{Body: &gen.MySearchSSHKeysInput{}}); err != nil {
		t.Fatal(err)
	}
}
