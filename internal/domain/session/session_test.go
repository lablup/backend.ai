package session_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func wantInvalid(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error")
	}
	var e *errcode.Error
	if !errors.As(err, &e) {
		t.Fatalf("not an errcode error: %v", err)
	}
}

func TestParseSize(t *testing.T) {
	good := map[string]int64{"536870912": 536870912, "512m": 512 << 20, "1g": 1 << 30, "1GiB": 1 << 30, "0.5g": 1 << 29, "2k": 2048}
	for expr, want := range good {
		got, err := session.ParseSize(errcode.Create, expr)
		if err != nil || got != want {
			t.Errorf("%s: got %d, %v; want %d", expr, got, err, want)
		}
	}
	for _, expr := range []string{"", "0", "-1g", "abc", "1.0000001k"} {
		if _, err := session.ParseSize(errcode.Create, expr); err == nil {
			t.Errorf("%q: want an error", expr)
		}
	}
}

func TestCheckUpdatable(t *testing.T) {
	tier := int32(5)
	pending := session.Session{State: session.StatePending}
	if err := session.CheckUpdatable(pending, session.UpdateInput{Tier: &tier}); err != nil {
		t.Errorf("a pending session takes a tier: %v", err)
	}
	running := session.Session{State: session.StateRunning}
	wantInvalid(t, session.CheckUpdatable(running, session.UpdateInput{Tier: &tier}))
	name := "n"
	if err := session.CheckUpdatable(running, session.UpdateInput{Name: &name}); err != nil {
		t.Errorf("a running session takes a name: %v", err)
	}
	wantInvalid(t, session.CheckUpdatable(session.Session{State: session.StateTerminated}, session.UpdateInput{Name: &name}))
}

func TestCheckTerminable(t *testing.T) {
	if !session.CheckTerminable(session.Session{State: session.StatePending}, false) {
		t.Error("a pending session is terminable")
	}
	if session.CheckTerminable(session.Session{State: session.StateCancelled}, true) {
		t.Error("a finished session is not terminable")
	}
}

func TestCreateInputGroups(t *testing.T) {
	in := session.CreateInput{ClusterSize: ptr(int32(3))}
	groups, err := in.Groups()
	if err != nil || len(groups) != 2 || groups[0].Role != "main" || *groups[1].ReplicaCount != 2 {
		t.Fatalf("a cluster of 3 is main(1) and sub(2): %v %v", groups, err)
	}
	in = session.CreateInput{KernelGroups: []session.KernelGroupInput{{Role: "sub"}}}
	if _, err := in.Groups(); err == nil {
		t.Error("a request without the main group is refused")
	}
}

func TestCreateInputValidate(t *testing.T) {
	wantInvalid(t, session.CreateInput{Tier: ptr(int32(101))}.Validate())
	batch := session.KindBatch
	wantInvalid(t, session.CreateInput{Kind: &batch}.Validate())
}

func TestCheckPolicies(t *testing.T) {
	plan := session.Plan{
		ClusterSize: 2, Tier: 10,
		Groups: []session.PlannedGroup{{Role: "main", ReplicaCount: 2, Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "2"}}}},
	}
	one := int32(1)
	wantInvalid(t, session.CheckPolicies(plan, []session.Policy{{MaxContainersPerSession: &one}}))
	wantInvalid(t, session.CheckPolicies(plan, []session.Policy{{MaxTier: &one}}))
	wantInvalid(t, session.CheckPolicies(plan, []session.Policy{{MaxPendingSessionCount: &one, Pending: session.PendingUsage{Count: 1}}}))
	if err := session.CheckPolicies(plan, []session.Policy{{MaxPendingSessionCount: &one}}); err != nil {
		t.Errorf("the first pending session fits: %v", err)
	}
	limit := map[string]*big.Rat{"cpu": big.NewRat(5, 1)}
	pending := session.PendingUsage{Slots: map[string]*big.Rat{"cpu": big.NewRat(2, 1)}}
	wantInvalid(t, session.CheckPolicies(plan, []session.Policy{{PendingLimits: limit, Pending: pending}}))
	if err := session.CheckPolicies(plan, []session.Policy{{PendingLimits: limit}}); err != nil {
		t.Errorf("4 of 5 fits: %v", err)
	}
	sudo := false
	use := plan
	use.UseSudo = true
	wantInvalid(t, session.CheckPolicies(use, []session.Policy{{AllowSudo: &sudo}}))
}

func ptr[T any](v T) *T { return &v }

func TestSelectKernels(t *testing.T) {
	g1 := entity.NewFieldID[entity.KernelGroupKind](mustV7(t))
	g2 := entity.NewFieldID[entity.KernelGroupKind](mustV7(t))
	kernels := []session.Kernel{
		{ID: entity.NewFieldID[entity.KernelKind](mustV7(t)), KernelGroupID: g1, ClusterIdx: 0, State: "pending"},
		{ID: entity.NewFieldID[entity.KernelKind](mustV7(t)), KernelGroupID: g2, ClusterIdx: 1, State: "running"},
		{ID: entity.NewFieldID[entity.KernelKind](mustV7(t)), KernelGroupID: g2, ClusterIdx: 2, State: "running"},
	}
	running := "running"
	res := session.SelectKernels(kernels, session.KernelQuery{
		Filter: session.KernelFilter{State: &query.EnumFilter[string]{Equals: &running}},
		Order:  []query.Order[session.KernelOrderField]{{Field: session.KernelOrderClusterIdx, Direction: query.Desc}},
	})
	if res.Total != 2 || res.Items[0].ClusterIdx != 2 {
		t.Errorf("running kernels, last index first: %+v", res)
	}
	if got := session.KernelsOfGroup(kernels, g1); len(got) != 1 {
		t.Errorf("kernels of the first group: %d", len(got))
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{1 << 30: "1g", 512 << 20: "512m", 1000: "1000", 3 << 10: "3k"} {
		if got := session.FormatSize(n); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
}

func mustV7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCheckTerminableRepeatedRequest(t *testing.T) {
	requested := session.Session{State: session.StateRunning, DesiredState: session.DesiredTerminated}
	if session.CheckTerminable(requested, false) {
		t.Error("a repeated request changes nothing")
	}
	if !session.CheckTerminable(requested, true) {
		t.Error("a force changes a requested termination")
	}
}

func TestKernelFilterMatchesSessionID(t *testing.T) {
	a, b := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	kernels := []session.Kernel{{SessionID: a, IsCurrent: true}, {SessionID: a, IsCurrent: true}}
	other := b.UUID()
	got := session.SelectKernels(kernels, session.KernelQuery{Filter: session.KernelFilter{SessionID: &query.UUIDFilter{Equals: &other}}})
	if len(got.Items) != 0 {
		t.Errorf("kernels of another session = %d, want 0", len(got.Items))
	}
	same := a.UUID()
	got = session.SelectKernels(kernels, session.KernelQuery{Filter: session.KernelFilter{SessionID: &query.UUIDFilter{Equals: &same}}})
	if len(got.Items) != len(kernels) {
		t.Errorf("kernels of the same session = %d, want %d", len(got.Items), len(kernels))
	}
}

func TestMountDefaultDestinationIsTheFolderName(t *testing.T) {
	m := session.MountInput{VFolderID: entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))}
	if got := m.WithDefaultDestination("data").Destination(); got != "/home/work/data" {
		t.Errorf("destination = %q, want /home/work/data", got)
	}
	own := "/mnt/x"
	m.MountDestination = &own
	if got := m.WithDefaultDestination("data").Destination(); got != own {
		t.Errorf("destination = %q, want %q", got, own)
	}
	a, b := m.WithDefaultDestination("data"), m.WithDefaultDestination("data")
	if err := session.CheckMountDestinations([]session.MountInput{a, b}); err == nil {
		t.Error("two mounts of one destination were accepted")
	}
}

func TestSelectKernelsKeepsOnlyCurrentWithoutAStateCondition(t *testing.T) {
	kernels := []session.Kernel{{State: "running", IsCurrent: true}, {State: "terminated"}}
	if got := session.SelectKernels(kernels, session.KernelQuery{}); len(got.Items) != 1 || !got.Items[0].IsCurrent {
		t.Errorf("default = %+v, want the current kernel", got.Items)
	}
	state := "terminated"
	got := session.SelectKernels(kernels, session.KernelQuery{Filter: session.KernelFilter{State: &query.EnumFilter[string]{Equals: &state}}})
	if len(got.Items) != 1 || got.Items[0].IsCurrent {
		t.Errorf("state condition = %+v, want the ended kernel", got.Items)
	}
}

func TestSelectKernelGroupsRoleListOperators(t *testing.T) {
	groups := []session.KernelGroup{{Role: "main"}, {Role: "Sub"}}
	roles := func(f query.StringFilter) int {
		return len(session.SelectKernelGroups(groups, session.KernelGroupQuery{Filter: session.KernelGroupFilter{Role: &f}}).Items)
	}
	cases := []struct {
		name string
		f    query.StringFilter
		want int
	}{
		{"in", query.StringFilter{In: []string{"main"}}, 1},
		{"in is case sensitive", query.StringFilter{In: []string{"sub"}}, 0},
		{"empty in", query.StringFilter{In: []string{}}, 0},
		{"not in", query.StringFilter{NotIn: []string{"main"}}, 1},
		{"empty not in", query.StringFilter{NotIn: []string{}}, 2},
		{"i in", query.StringFilter{IIn: []string{"sub"}}, 1},
		{"empty i in", query.StringFilter{IIn: []string{}}, 0},
		{"i not in", query.StringFilter{INotIn: []string{"SUB"}}, 1},
		{"empty i not in", query.StringFilter{INotIn: []string{}}, 2},
	}
	for _, c := range cases {
		if got := roles(c.f); got != c.want {
			t.Errorf("%s = %d, want %d", c.name, got, c.want)
		}
	}
}

func interactive(state session.State, desired session.DesiredState) session.Session {
	return session.Session{Kind: session.KindInteractive, State: state, DesiredState: desired}
}

func TestCheckStop(t *testing.T) {
	cases := []struct {
		name    string
		cur     session.Session
		changes bool
		fails   bool
	}{
		{"running", interactive(session.StateRunning, session.DesiredRunning), true, false},
		{"pending", interactive(session.StatePending, session.DesiredRunning), true, false},
		{"stop requested", interactive(session.StateRunning, session.DesiredStopped), false, false},
		{"stopped", interactive(session.StateStopped, session.DesiredStopped), false, false},
		{"terminating", interactive(session.StateTerminating, session.DesiredTerminated), false, true},
		{"terminated", interactive(session.StateTerminated, session.DesiredTerminated), false, true},
		{"termination requested", interactive(session.StateRunning, session.DesiredTerminated), false, true},
		{"batch", session.Session{Kind: session.KindBatch, State: session.StateRunning, DesiredState: session.DesiredRunning}, false, true},
	}
	for _, c := range cases {
		changes, err := session.CheckStop(c.cur)
		if (err != nil) != c.fails || changes != c.changes {
			t.Errorf("%s: changes %v, err %v; want %v, fails %v", c.name, changes, err, c.changes, c.fails)
		}
	}
}

func TestCheckStart(t *testing.T) {
	cases := []struct {
		name    string
		cur     session.Session
		changes bool
		fails   bool
	}{
		{"stopped", interactive(session.StateStopped, session.DesiredStopped), true, false},
		{"stopping", interactive(session.StateStopping, session.DesiredStopped), true, false},
		{"running", interactive(session.StateRunning, session.DesiredRunning), false, false},
		{"running with a stop requested", interactive(session.StateRunning, session.DesiredStopped), false, true},
		{"terminated", interactive(session.StateTerminated, session.DesiredTerminated), false, true},
		{"batch", session.Session{Kind: session.KindBatch, State: session.StateStopped, DesiredState: session.DesiredStopped}, false, true},
	}
	for _, c := range cases {
		changes, err := session.CheckStart(c.cur)
		if (err != nil) != c.fails || changes != c.changes {
			t.Errorf("%s: changes %v, err %v; want %v, fails %v", c.name, changes, err, c.changes, c.fails)
		}
	}
}

func TestCheckAddressable(t *testing.T) {
	t.Parallel()
	cur := func(state session.State, desired session.DesiredState) session.Session {
		return session.Session{State: state, DesiredState: desired}
	}
	replica := cur(session.StateRunning, session.DesiredRunning)
	replica.ReplicaID = new(uuid.Must(uuid.NewV7()))
	for what, c := range map[string]struct {
		cur  session.Session
		want error
	}{
		"running":               {cur(session.StateRunning, session.DesiredRunning), nil},
		"stop requested":        {cur(session.StateRunning, session.DesiredStopped), nil},
		"stopping":              {cur(session.StateStopping, session.DesiredStopped), nil},
		"stopped":               {cur(session.StateStopped, session.DesiredStopped), nil},
		"termination requested": {cur(session.StateRunning, session.DesiredTerminated), errcode.Conflict},
		"terminating":           {cur(session.StateTerminating, session.DesiredTerminated), errcode.Conflict},
		"terminated":            {cur(session.StateTerminated, session.DesiredTerminated), errcode.Conflict},
		"cancelled":             {cur(session.StateCancelled, session.DesiredRunning), errcode.Conflict},
		"a replica":             {replica, errcode.InvalidInput},
	} {
		if err := session.CheckAddressable(errcode.Create, c.cur); !errors.Is(err, c.want) {
			t.Errorf("CheckAddressable of %s = %v, want %v", what, err, c.want)
		}
	}
}
