package sessionsrest

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestFilterConvertsIntegerLabelAndListFilters(t *testing.T) {
	tier := 2
	in := []string{"a"}
	some := &gen.EntityLabelFilter{Key: &gen.StringFilter{Equals: new(string)}}
	out, err := filter(gen.AdminSessionFilter{
		Tier: &gen.IntFilter{GreaterThan: &tier}, Tag: &gen.StringFilter{In: &in},
		Labels: &gen.EntityLabelRelationFilter{Some: some},
	})
	if err != nil || out.Tier == nil || *out.Tier.GreaterThan != 2 {
		t.Errorf("tier = %+v, %v", out.Tier, err)
	}
	if out.Tag == nil || len(out.Tag.In) != 1 {
		t.Errorf("tag list operator = %+v", out.Tag)
	}
	if out.Labels == nil || out.Labels.Some == nil || out.Labels.Some.Key == nil {
		t.Errorf("labels = %+v", out.Labels)
	}
	key := gen.StringFilter{Equals: new("LANG")}
	out, err = filter(gen.AdminSessionFilter{KernelGroupEnviron: &gen.KernelGroupEnvironRelationFilter{Some: &gen.KernelGroupEnvironFilter{Key: &key}}})
	if err != nil || out.KernelGroupEnviron == nil || out.KernelGroupEnviron.Some == nil || *out.KernelGroupEnviron.Some.Key.Equals != "LANG" {
		t.Errorf("kernel group environ = %+v, %v", out.KernelGroupEnviron, err)
	}
	out, err = filter(gen.AdminSessionFilter{KernelGroupResourceSlots: &gen.KernelGroupResourceSlotRelationFilter{Exists: new(false)}})
	if err != nil || out.KernelGroupResourceSlots == nil || *out.KernelGroupResourceSlots.Exists {
		t.Errorf("kernel group resource slots = %+v, %v", out.KernelGroupResourceSlots, err)
	}
	state := gen.SessionStatePending
	out, err = scopedFilter(gen.ScopedSessionFilter{State: &gen.SessionStateEnumFilter{Equals: &state}})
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

func TestCreateInputPassesTheDeviceModels(t *testing.T) {
	project, top, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	in, err := createInput(gen.CreateSessionInput{
		ProjectId: project, DeviceModelId: &top,
		KernelGroups: &[]gen.CreateSessionKernelGroupInput{{Role: "main", DeviceModelId: &group}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := in.KernelGroup.DeviceModelID; got == nil || got.UUID() != top {
		t.Errorf("top level device model = %v, want %v", got, top)
	}
	if got := in.KernelGroups[0].DeviceModelID; got == nil || got.UUID() != group {
		t.Errorf("group device model = %v, want %v", got, group)
	}
}

func TestCreateInputRejectsValuesOutsideTheEnums(t *testing.T) {
	project := uuid.Must(uuid.NewV7())
	mode, policy, kind := gen.ClusterMode("x"), gen.AgentSelectionPolicy("x"), gen.SessionType("x")
	perm := gen.VFolderMountPermission("x")
	for name, in := range map[string]gen.CreateSessionInput{
		"cluster mode":           {ProjectId: project, ClusterMode: &mode},
		"agent selection policy": {ProjectId: project, AgentSelectionPolicy: &policy},
		"session type":           {ProjectId: project, SessionType: &kind},
		"mount permission":       {ProjectId: project, Mounts: &[]gen.KernelGroupVFolderMountInput{{VfolderId: project, MountPermission: &perm}}},
	} {
		if _, err := createInput(in); err == nil {
			t.Errorf("%s outside the enum was accepted", name)
		}
	}
}

func TestScopesAcceptDomainsAndAggregateScopeNeedsOne(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	ids := []uuid.UUID{id}
	got, err := scopes(gen.SessionScope{DomainIds: &ids})
	if err != nil || len(got) != 1 || got[0].Kind != session.ScopeDomain {
		t.Errorf("domain scope = %+v, %v", got, err)
	}
	if _, err := aggregateScope(gen.SessionAggregateScope{DomainId: &id, UserId: &id}); err == nil {
		t.Error("two ids in one scope are invalid")
	}
	if s, err := aggregateScope(gen.SessionAggregateScope{ProjectId: &id}); err != nil || s.Kind != session.ScopeProject {
		t.Errorf("project scope = %+v, %v", s, err)
	}
}

func TestSessionResponseNamesTheAgentsAndDependenciesByIDInOrder(t *testing.T) {
	agents := []entity.AgentID{entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))}
	deps := []entity.SessionID{entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))}
	got := sessionResponse(session.Session{}, session.Detail{DesignatedAgents: agents, Dependencies: deps})
	if len(got.DesignatedAgentIds) != 2 || got.DesignatedAgentIds[0] != agents[0].UUID() || got.DesignatedAgentIds[1] != agents[1].UUID() {
		t.Fatalf("designated agent ids = %v, want %v in order", got.DesignatedAgentIds, agents)
	}
	if len(got.DependencyIds) != 1 || got.DependencyIds[0] != deps[0].UUID() {
		t.Fatalf("dependency ids = %v, want %v", got.DependencyIds, deps)
	}
}

func TestSessionResponseAnswersEmptyIDListsNotNull(t *testing.T) {
	got := sessionResponse(session.Session{}, session.Detail{})
	if got.DesignatedAgentIds == nil || len(got.DesignatedAgentIds) != 0 || got.DependencyIds == nil || len(got.DependencyIds) != 0 {
		t.Fatalf("ids = %#v and %#v, want empty non-nil lists", got.DesignatedAgentIds, got.DependencyIds)
	}
}
