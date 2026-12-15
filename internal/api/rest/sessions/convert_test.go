package sessionsrest

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestFilterRejectsIntegerFilters(t *testing.T) {
	if _, err := filter(gen.AdminSessionFilter{Tier: &gen.IntFilter{}}); err == nil {
		t.Error("an integer filter is not supported")
	}
	state := gen.SessionStatePending
	out, err := scopedFilter(gen.ScopedSessionFilter{State: &gen.SessionStateEnumFilter{Equals: &state}})
	if err != nil || out.State == nil || *out.State.Equals != session.StatePending {
		t.Errorf("state filter: %+v, %v", out.State, err)
	}
	bad := gen.SessionState("nope")
	if _, err := filter(gen.AdminSessionFilter{State: &gen.SessionStateEnumFilter{Equals: &bad}}); err == nil {
		t.Error("a value outside the enum is invalid")
	}
}

func TestCreateInputConvertsTheSizeAndTheMountPermission(t *testing.T) {
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	perm := gen.ReadWrite
	in, err := createInput(gen.CreateSessionInput{
		ProjectId: id, Shmem: &gen.BinarySizeInput{Expr: "1g"},
		Mounts: &[]gen.KernelGroupVFolderMountInput{{VfolderId: id, MountPermission: &perm}},
	})
	if err != nil || *in.KernelGroup.Shmem != 1<<30 || *in.KernelGroup.Mounts[0].Permission != "rw" {
		t.Fatalf("convert: %+v, %v", in.KernelGroup, err)
	}
	none := gen.None
	if _, err := createInput(gen.CreateSessionInput{ProjectId: id, Mounts: &[]gen.KernelGroupVFolderMountInput{{VfolderId: id, MountPermission: &none}}}); err == nil {
		t.Error("a mount permission none is refused")
	}
}

func TestCreateInputPassesTheTierAndTheUser(t *testing.T) {
	project, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	tier := 3
	in, err := createInput(gen.CreateSessionInput{ProjectId: project, Tier: &tier, UserId: &user})
	if err != nil {
		t.Fatal(err)
	}
	if in.Tier == nil || *in.Tier != 3 {
		t.Errorf("tier = %v, want 3", in.Tier)
	}
	if in.UserID == nil || in.UserID.UUID() != user {
		t.Errorf("user id = %v, want %v", in.UserID, user)
	}
}
