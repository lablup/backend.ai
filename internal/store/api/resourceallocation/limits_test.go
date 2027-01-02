package resourceallocationstore

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
)

const gib = 1 << 30

func ptr(s string) *string { return &s }

// limitsScenario adds to the env the rows the limits read: an agent of group A with 8 cpu and
// 4 GiB, a second running session of the user in group B asking 3 cpu, and a pending session in
// group A asking 100 cpu, which holds nothing.
func (e *env) limitsScenario(t *testing.T) {
	t.Helper()
	groupA := entity.NewID[entity.ResourceGroupKind](e.groupA)
	agent := e.f.Agent(groupA)
	e.f.Capacity(agent, "cpu", 8)
	e.f.Capacity(agent, "mem", 4*gib)
	for _, s := range []struct {
		group entity.ResourceGroupID
		state string
		cpu   int
	}{{entity.NewID[entity.ResourceGroupKind](e.groupB), "running", 3}, {groupA, "pending", 100}} {
		session := e.f.Session(sessionstoretest.SessionSpec{Project: e.project, User: e.userID, Group: s.group, State: s.state})
		kernel, _ := e.f.Kernel(sessionstoretest.KernelSpec{Session: session, State: s.state})
		e.f.Allocate(kernel, "cpu", s.cpu)
	}
}

func limitOf(limits []resourceallocation.Limit, slot string) *string {
	for _, l := range limits {
		if l.SlotName == slot {
			return l.Quantity
		}
	}
	return nil
}

func quantityOf(list []resourceallocation.SlotQuantity, slot string) string {
	for _, q := range list {
		if q.SlotName == slot {
			return q.Quantity
		}
	}
	return ""
}

func equalText(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// The effective limits take the smallest of the six policies of the user, the project and the
// domain, each with its policy for the resource group, and the resource group's free resources.
// A policy of the whole scope counts every session of the scope, and a policy of the resource
// group the sessions of the group; a session that is not in a holding state counts for none.
func TestEffectiveLimitsTakeTheSmallestOfTheSixPolicies(t *testing.T) {
	e := newEnv(t)
	e.limitsScenario(t)
	groupA := entity.NewID[entity.ResourceGroupKind](e.groupA)
	// The free of the group leaves out an agent with a node label value the group does not select.
	unselected := e.f.Agent(groupA)
	e.f.Capacity(unselected, "cpu", 100)
	if _, err := e.pool.Exec(t.Context(), `UPDATE agents SET node_label_value = 'unselected' WHERE id = $1`, unselected.UUID()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		scope entity.RuntimeID
		whole string
		group string
	}{
		{e.userID.Runtime(), "10", "6"}, {e.project.Runtime(), "20", "5"}, {e.domain.Runtime(), "30", "40"},
	} {
		whole, group := e.f.Policy("UNLIMITED"), e.f.Policy("UNLIMITED")
		e.f.Limit(whole, "cpu", ptr(p.whole))
		e.f.Limit(group, "cpu", ptr(p.group))
		e.f.SetPolicy(p.scope, whole)
		e.f.AssignPolicy(p.scope, groupA, group)
	}
	got, err := e.store.EffectiveLimits(e.user, resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: groupA})
	if err != nil {
		t.Fatal(err)
	}
	if q := limitOf(got.Assignable, "cpu"); !equalText(q, ptr("3")) {
		t.Errorf("assignable cpu = %v, want 3 (the project policy of the group: 5 less 2)", q)
	}
	if q := limitOf(got.Assignable, "mem"); !equalText(q, ptr("4294967296")) {
		t.Errorf("assignable mem = %v, want what the group has free", q)
	}
	for name, tc := range map[string]struct {
		usage                 resourceallocation.ScopeUsage
		limit, used, assigned string
	}{
		"user (the group policy binds)":    {got.User, "6", "2", "4"},
		"project (the group policy binds)": {*got.Project, "5", "2", "3"},
		"domain (the whole policy binds)":  {got.Domain, "30", "5", "25"},
	} {
		if l := limitOf(tc.usage.Limits, "cpu"); !equalText(l, ptr(tc.limit)) {
			t.Errorf("%s: limit = %v, want %s", name, l, tc.limit)
		}
		if u := quantityOf(tc.usage.Used, "cpu"); u != tc.used {
			t.Errorf("%s: used = %s, want %s", name, u, tc.used)
		}
		if a := limitOf(tc.usage.Assignable, "cpu"); !equalText(a, ptr(tc.assigned)) {
			t.Errorf("%s: assignable = %v, want %s", name, a, tc.assigned)
		}
	}
	if got.ResourceGroup == nil || quantityOf(got.ResourceGroup.Free, "cpu") != "8" {
		t.Errorf("resource group = %+v, want 8 cpu free", got.ResourceGroup)
	}
	admin, err := e.store.AdminEffectiveLimits(e.admin, resourceallocation.LimitsInput{UserID: &e.userID, ProjectID: e.project, ResourceGroupID: groupA})
	if err != nil || !equalText(limitOf(admin.Assignable, "cpu"), ptr("3")) || admin.Project == nil {
		t.Errorf("AdminEffectiveLimits = %+v, %v; want the same limits with the project", admin, err)
	}
}

// A policy slot with no quantity is no limit, and a slot the policy does not list takes the
// default of the policy.
func TestAPolicyQuantityOfNULLIsNoLimit(t *testing.T) {
	e := newEnv(t)
	e.limitsScenario(t)
	user := e.f.User(e.domain)
	e.f.Member(user, e.project)
	e.f.Grant(user, e.domain.Runtime(), entity.ProjectKind{}.Type(), rbac.PermissionRead)
	policy := e.f.Policy("LIMITED")
	e.f.Limit(policy, "mem", nil)
	e.f.SetPolicy(user.Runtime(), policy)
	got, err := e.store.EffectiveLimits(sessionstoretest.Actor(user, rbac.User), resourceallocation.LimitsInput{
		ProjectID: e.project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.groupA),
	})
	if err != nil {
		t.Fatal(err)
	}
	if l := limitOf(got.User.Limits, "mem"); l != nil {
		t.Errorf("mem limit = %v, want none for a quantity of NULL", *l)
	}
	if l := limitOf(got.User.Limits, "cpu"); !equalText(l, ptr("0")) {
		t.Errorf("cpu limit = %v, want 0 from the LIMITED default", l)
	}
}

// The breakdown of the project is for a superadmin and for a user with the READ of the sessions
// in the project.
func TestTheProjectBreakdownNeedsTheReadOfItsSessions(t *testing.T) {
	e := newEnv(t)
	viewer := e.f.User(e.domain)
	e.f.Member(viewer, e.project)
	e.f.Grant(viewer, e.domain.Runtime(), entity.ProjectKind{}.Type(), rbac.PermissionRead)
	in := resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.groupA)}
	got, err := e.store.EffectiveLimits(sessionstoretest.Actor(viewer, rbac.User), in)
	if err != nil || got.Project != nil {
		t.Fatalf("a viewer without the READ of the sessions = %+v, %v; want no project breakdown", got, err)
	}
	e.f.Grant(viewer, e.project.Runtime(), entity.SessionKind{}.Type(), rbac.PermissionRead)
	got, err = e.store.EffectiveLimits(sessionstoretest.Actor(viewer, rbac.User), in)
	if err != nil || got.Project == nil {
		t.Fatalf("a viewer with the READ of the sessions = %+v, %v; want the project breakdown", got, err)
	}
}

// A resource group is usable when it is active and assigned to the project and its domain, and
// the user is a member of the project; no assignment to the user is needed. A group that exists
// and is not usable gives an empty result from EffectiveLimits and AdminEffectiveLimits and not
// found from PresetAvailabilities. A resource group, a user (AdminEffectiveLimits) and a project
// that do not exist are not found.
func TestEffectiveLimitsOfAMemberWithNoUserResourceGroupLinkAndNeedAUsableResourceGroup(t *testing.T) {
	e := newEnv(t)
	empty := func(what string, got resourceallocation.EffectiveLimits, err error) {
		t.Helper()
		if err != nil {
			t.Errorf("%s = %v, want an empty result", what, err)
			return
		}
		if !reflect.DeepEqual(got, resourceallocation.EffectiveLimits{}) {
			t.Errorf("%s = %+v, want an empty result", what, got)
		}
	}
	presetsNotFound := func(what string, actor context.Context, in resourceallocation.LimitsInput) {
		t.Helper()
		if _, err := e.store.PresetAvailabilities(actor, in); !errors.Is(err, errcode.NotFound) {
			t.Errorf("presets of %s = %v, want not found", what, err)
		}
	}
	assign := []struct {
		name  string
		scope entity.RuntimeID
	}{{"project", e.project.Runtime()}, {"domain", e.domain.Runtime()}}
	for skip := range assign {
		group := e.f.Group("partial")
		for i, a := range assign {
			if i != skip {
				e.f.Relate(a.scope, group)
			}
		}
		in := resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: group}
		what := "a group not assigned to the " + assign[skip].name
		got, err := e.store.EffectiveLimits(e.user, in)
		empty(what, got, err)
		presetsNotFound(what, e.user, in)
	}
	group := e.f.Group("usable")
	for _, a := range assign {
		e.f.Relate(a.scope, group)
	}
	in := resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: group}
	got, err := e.store.EffectiveLimits(e.user, in)
	if err != nil || got.ResourceGroup == nil {
		t.Fatalf("a group assigned to the project and the domain only: %+v, %v", got, err)
	}

	outsider := e.f.User(e.domain)
	e.f.Grant(outsider, e.domain.Runtime(), entity.ProjectKind{}.Type(), rbac.PermissionRead)
	got, err = e.store.AdminEffectiveLimits(e.admin, resourceallocation.LimitsInput{UserID: &outsider, ProjectID: e.project, ResourceGroupID: group})
	empty("a user that is not a member of the project", got, err)
	got, err = e.store.EffectiveLimits(sessionstoretest.Actor(outsider, rbac.User), in)
	empty("the acting user that is not a member of the project", got, err)
	presetsNotFound("a user that is not a member of the project", sessionstoretest.Actor(outsider, rbac.User), in)

	e.f.Deactivate(group)
	got, err = e.store.EffectiveLimits(e.user, in)
	empty("an inactive group", got, err)
	presetsNotFound("an inactive group", e.user, in)

	missing := resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	if _, err := e.store.EffectiveLimits(e.user, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a group that does not exist = %v, want not found", err)
	}
	presetsNotFound("a group that does not exist", e.user, missing)
	unknown := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	noUser := resourceallocation.LimitsInput{UserID: &unknown, ProjectID: e.project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.groupA)}
	if _, err := e.store.AdminEffectiveLimits(e.admin, noUser); !errors.Is(err, errcode.NotFound) {
		t.Errorf("AdminEffectiveLimits of a user that does not exist = %v, want not found", err)
	}
	noProject := resourceallocation.LimitsInput{UserID: &outsider, ProjectID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())), ResourceGroupID: group}
	if _, err := e.store.AdminEffectiveLimits(e.admin, noProject); !errors.Is(err, errcode.NotFound) {
		t.Errorf("AdminEffectiveLimits of a project that does not exist = %v, want not found", err)
	}
	noProject.UserID = nil
	if _, err := e.store.EffectiveLimits(e.user, noProject); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("EffectiveLimits of a project that does not exist = %v, want forbidden", err)
	}

	stranger := sessionstoretest.Actor(e.f.User(e.domain), rbac.User)
	forbidden := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, errcode.Forbidden) {
			t.Errorf("%s = %v, want forbidden", what, err)
		}
	}
	_, err = e.store.EffectiveLimits(stranger, in)
	forbidden("EffectiveLimits of an unusable group without the READ of the project", err)
	_, err = e.store.PresetAvailabilities(stranger, in)
	forbidden("PresetAvailabilities of an unusable group without the READ of the project", err)
	_, err = e.store.AdminEffectiveLimits(e.user, resourceallocation.LimitsInput{UserID: &outsider, ProjectID: e.project, ResourceGroupID: group})
	forbidden("AdminEffectiveLimits by a plain user", err)
}

// A preset is available when the effective limits and the largest agent allow it; a slot that is
// not active is ignored.
func TestPresetAvailabilities(t *testing.T) {
	e := newEnv(t)
	e.limitsScenario(t)
	groupA := entity.NewID[entity.ResourceGroupKind](e.groupA)
	policy := e.f.Policy("UNLIMITED")
	e.f.Limit(policy, "cpu", ptr("10"))
	e.f.SetPolicy(e.userID.Runtime(), policy)
	e.f.Slot("gpu")
	e.f.Disable("gpu")
	e.f.Preset("small", groupA, map[string]int{"cpu": 2})
	e.f.Preset("big", groupA, map[string]int{"cpu": 100})
	e.f.Preset("inactive-slot", groupA, map[string]int{"gpu": 1})
	got, err := e.store.PresetAvailabilities(e.user, resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: groupA})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"small": true, "big": false, "inactive-slot": true}
	for _, p := range got {
		if w, ok := want[p.Name]; !ok || p.Available != w {
			t.Errorf("preset %s available = %v, want %v", p.Name, p.Available, w)
		}
		delete(want, p.Name)
	}
	if len(want) != 0 {
		t.Errorf("presets missing from the answer: %v", want)
	}
}

// A replica group without sessions is used by what it was approved for: with no policy the used
// quantities are those of the whole scope, 5 cpu of sessions and 2 replicas of 3 cpu.
func TestTheUsedQuantitiesCountTheApprovedReplicas(t *testing.T) {
	e := newEnv(t)
	e.limitsScenario(t)
	dep, revision, replicas := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, st := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO deployments (id, name, project_id, domain_id, resource_group_id, owner_id, creator_id, state, desired_state, replica_count, state_changed_at, updated_at)
			VALUES ($1::uuid, $1::uuid::text, $2, $3, $4, $5, $5, 'ready', 'ready', 2, now(), now())`, []any{dep, e.project.UUID(), e.domain.UUID(), e.groupA, e.userID.UUID()}},
		{`INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period) VALUES ($1, $2, 1, 0)`, []any{revision, dep}},
		{`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES ($1, $2, 3)`, []any{revision, e.f.Slots["cpu"]}},
		{`INSERT INTO replica_groups (id, deployment_id, current_revision_id, state, state_changed_at, approved_replica_count) VALUES ($1, $2, $3, 'ready', now(), 2)`, []any{replicas, dep, revision}},
	} {
		if _, err := e.pool.Exec(t.Context(), st.sql, st.args...); err != nil {
			t.Fatalf("%s: %v", st.sql, err)
		}
	}
	got, err := e.store.EffectiveLimits(e.user, resourceallocation.LimitsInput{ProjectID: e.project, ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.groupA)})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ got, want string }{
		"user":   {quantityOf(got.User.Used, "cpu"), "11"},
		"domain": {quantityOf(got.Domain.Used, "cpu"), "11"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: used cpu = %s, want %s", name, tc.got, tc.want)
		}
	}
}
