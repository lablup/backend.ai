package contracttest

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// ReplicaGroupEnvironment is a ReplicaGroupRuntime and what the test needs to drive it.
type ReplicaGroupEnvironment struct {
	// Runtime has no group and has not received its state yet.
	Runtime      environment.ReplicaGroupRuntime
	Capabilities executionenvironment.Capabilities
	// Sync makes the environment receive its state.
	Sync func()
	// Settle makes the environment reach the state of the requests. The environment changes no
	// replica on its own outside it.
	Settle func()
	// HoldAutoScaling keeps the scaling of the environment of the group from being removed until
	// release is called. Needed with Capabilities.AutoScale.
	HoldAutoScaling func(group replicagroup.ReplicaGroupID) (release func())
	// ResourceGroup, Container and Agent are values the environment can run with. Agent takes the
	// slots when the environment does not choose the nodes.
	ResourceGroup entity.ResourceGroupID
	Container     container.ContainerSpec
	Agent         entity.AgentID
}

// ReplicaGroups checks the rules of environment.ReplicaGroupRuntime. newEnvironment returns an
// environment apart from the ones it returned before.
func ReplicaGroups(t *testing.T, newEnvironment func(t *testing.T) ReplicaGroupEnvironment) {
	t.Helper()
	checks := []struct {
		name string
		run  func(*replicaGroupCheck)
	}{
		{"observe before the sync is an error", observeBeforeSync},
		{"a group not applied is absent", observeAbsent},
		{"delete of an absent group succeeds", deleteAbsent},
		{"a first apply has no replica", firstApply},
		{"the same apply again changes no replica", applyAgain},
		{"a new target follows the placement", applyNewTarget},
		{"scale sets a fixed number", scaleFixed},
		{"a deleted group is absent", deleteApplied},
		{"auto scaling follows the capability", scaleAuto},
		{"an apply keeps auto scaling", applyKeepsAuto},
		{"auto scaling lowers a number above the range", autoFrom(5)},
		{"auto scaling raises a number below the range", autoFrom(0)},
		{"auto to fixed fails while the scaling remains", autoToFixed},
		{"replicas of several containers follow the capability", multiContainer},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			check := &replicaGroupCheck{
				t: t, env: newEnvironment(t), group: newID[replicagroup.ReplicaGroupKind](),
				deployment: newID[entity.DeploymentKind](),
				first:      newFieldID[deploymententity.RevisionKind](), second: newFieldID[deploymententity.RevisionKind](),
			}
			c.run(check)
		})
	}
}

type replicaGroupCheck struct {
	t             *testing.T
	env           ReplicaGroupEnvironment
	group         replicagroup.ReplicaGroupID
	deployment    entity.DeploymentID
	first, second deploymententity.RevisionID
}

func newID[K entity.Kind]() entity.ID[K] { return entity.NewID[K](uuid.Must(uuid.NewV7())) }

func newFieldID[F entity.FieldKind]() entity.FieldID[F] {
	return entity.NewFieldID[F](uuid.Must(uuid.NewV7()))
}

// spec is the group with the revisions, the first of them the target.
func (c *replicaGroupCheck) spec(revisions ...deploymententity.RevisionID) replicagroup.ReplicaGroupSpec {
	spec := replicagroup.ReplicaGroupSpec{
		Group: c.group, Deployment: c.deployment, Target: revisions[0],
		ResourceGroup: c.env.ResourceGroup, MaxSurge: 1,
	}
	for _, r := range revisions {
		spec.Revisions = append(spec.Revisions, replicagroup.RevisionSpec{
			Revision: r, Container: c.env.Container, Cluster: replicagroup.ReplicaCluster{Size: 1},
		})
	}
	return spec
}

func (c *replicaGroupCheck) apply(spec replicagroup.ReplicaGroupSpec) {
	c.t.Helper()
	reply, err := c.env.Runtime.Apply(c.t.Context(), spec)
	if err != nil || reply.Rejected {
		c.t.Fatalf("Apply = %+v, %v, want success", reply, err)
	}
}

// fixed is a scale of n replicas of revision, with their slots when the environment does not
// choose the nodes.
func (c *replicaGroupCheck) fixed(n int32, revision deploymententity.RevisionID) replicagroup.Scale {
	scale := &replicagroup.FixedScale{Replicas: n}
	if !c.env.Capabilities.PlacesReplicas {
		for i := range n {
			scale.Slots = append(scale.Slots, replicagroup.ReplicaSlot{
				ID: fmt.Sprintf("%s-%d", revision, i), Revision: revision, Agent: c.env.Agent,
			})
		}
	}
	return replicagroup.Scale{Fixed: scale}
}

func (c *replicaGroupCheck) scale(scale replicagroup.Scale) {
	c.t.Helper()
	reply, err := c.env.Runtime.Scale(c.t.Context(), c.group, scale)
	if err != nil || reply.Rejected {
		c.t.Fatalf("Scale = %+v, %v, want success", reply, err)
	}
}

func (c *replicaGroupCheck) observe() replicagroup.ReplicaGroupReport {
	c.t.Helper()
	reports, err := c.env.Runtime.Observe(c.t.Context(), []replicagroup.ReplicaGroupID{c.group})
	if err != nil || len(reports) != 1 || reports[0].Group != c.group {
		c.t.Fatalf("Observe = %+v, %v, want one report of %s", reports, err, c.group)
	}
	return reports[0]
}

// running applies the first revision and runs n replicas of it.
func (c *replicaGroupCheck) running(n int32) replicagroup.ReplicaGroupReport {
	c.t.Helper()
	c.env.Sync()
	c.apply(c.spec(c.first))
	c.scale(c.fixed(n, c.first))
	c.env.Settle()
	report := c.observe()
	c.want(report, n, c.first)
	return report
}

// live are the replicas of report that have not ended.
func live(report replicagroup.ReplicaGroupReport) []replicagroup.ReplicaReport {
	return slices.DeleteFunc(slices.Clone(report.Replicas), func(r replicagroup.ReplicaReport) bool {
		return r.State == replicagroup.ReplicaTerminated
	})
}

// want checks that report has n live replicas, all of revision, and those of the slots of fixed
// when the environment does not choose the nodes.
func (c *replicaGroupCheck) want(report replicagroup.ReplicaGroupReport, n int32, revision deploymententity.RevisionID) {
	c.t.Helper()
	replicas := live(report)
	if report.Absent || report.Scale.Replicas != n || len(replicas) != int(n) {
		c.t.Fatalf("report = %+v, want %d replicas", report, n)
	}
	for _, r := range replicas {
		if r.Revision != revision {
			c.t.Errorf("replica = %+v, want revision %s", r, revision)
		}
	}
	if c.env.Capabilities.PlacesReplicas {
		return
	}
	for _, slot := range c.fixed(n, revision).Fixed.Slots {
		if !slices.ContainsFunc(replicas, func(r replicagroup.ReplicaReport) bool {
			return r.ID == slot.ID && r.Revision == slot.Revision && r.Agent == slot.Agent
		}) {
			c.t.Errorf("replicas = %+v, want one of the slot %+v", replicas, slot)
		}
	}
}

// kept checks that every live replica of before is in report as it was.
func (c *replicaGroupCheck) kept(before, report replicagroup.ReplicaGroupReport) {
	c.t.Helper()
	replicas := live(report)
	for _, old := range live(before) {
		if !slices.ContainsFunc(replicas, func(r replicagroup.ReplicaReport) bool { return reflect.DeepEqual(r, old) }) {
			c.t.Errorf("replicas = %+v, want %+v unchanged", replicas, old)
		}
	}
}

// unchanged checks that the replicas and the scale of the group are those of before.
func (c *replicaGroupCheck) unchanged(before replicagroup.ReplicaGroupReport) {
	c.t.Helper()
	now := c.observe()
	if !reflect.DeepEqual(now.Replicas, before.Replicas) || now.Scale != before.Scale {
		c.t.Errorf("report = %+v, want the replicas and the scale of %+v", now, before)
	}
}

func observeBeforeSync(c *replicaGroupCheck) {
	reports, err := c.env.Runtime.Observe(c.t.Context(), []replicagroup.ReplicaGroupID{c.group})
	if err == nil {
		c.t.Errorf("Observe before the sync = %+v, want an error", reports)
	}
}

func observeAbsent(c *replicaGroupCheck) {
	c.env.Sync()
	if report := c.observe(); !report.Absent {
		c.t.Errorf("report = %+v, want absent", report)
	}
}

func deleteAbsent(c *replicaGroupCheck) {
	c.env.Sync()
	if err := c.env.Runtime.Delete(c.t.Context(), c.group); err != nil {
		c.t.Errorf("Delete = %v", err)
	}
}

func firstApply(c *replicaGroupCheck) {
	c.env.Sync()
	c.apply(c.spec(c.first))
	c.env.Settle()
	report := c.observe()
	c.want(report, 0, c.first)
	c.confirmed(report, c.first)
}

func applyAgain(c *replicaGroupCheck) {
	before := c.running(2)
	c.apply(c.spec(c.first))
	c.unchanged(before)
	c.env.Settle()
	c.unchanged(before)
}

func applyNewTarget(c *replicaGroupCheck) {
	before := c.running(2)
	c.apply(c.spec(c.second, c.first))
	applied := c.observe()
	if applied.Scale != before.Scale {
		c.t.Errorf("scale = %+v, want %+v", applied.Scale, before.Scale)
	}
	if !c.env.Capabilities.PlacesReplicas {
		c.unchanged(before)
		c.env.Settle()
		c.unchanged(before)
		c.confirmed(c.observe(), c.second)
		c.scale(c.fixed(2, c.second))
		c.env.Settle()
		c.want(c.observe(), 2, c.second)
		return
	}
	var earlier int
	for _, r := range live(applied) {
		if r.Revision == c.first {
			earlier++
		}
	}
	if earlier == 0 {
		c.t.Errorf("replicas = %+v, want those of the earlier revision too", applied.Replicas)
	}
	c.env.Settle()
	replaced := c.observe()
	c.confirmed(replaced, c.second)
	c.want(replaced, 2, c.second)
	if replaced.Ready != 2 {
		c.t.Errorf("ready = %d, want 2", replaced.Ready)
	}
}

// confirmed checks that the environment confirmed the apply of revision.
func (c *replicaGroupCheck) confirmed(report replicagroup.ReplicaGroupReport, revision deploymententity.RevisionID) {
	c.t.Helper()
	if report.Revision != revision {
		c.t.Errorf("revision = %s, want %s", report.Revision, revision)
	}
}

func scaleFixed(c *replicaGroupCheck) {
	before := c.running(2)
	for _, n := range []int32{3, 1, 0} {
		c.scale(c.fixed(n, c.first))
		c.env.Settle()
		report := c.observe()
		c.want(report, n, c.first)
		if !c.env.Capabilities.PlacesReplicas && int(n) > len(live(before)) {
			c.kept(before, report)
		}
		before = report
		if report.Scale.Auto || report.Ready != n {
			c.t.Errorf("report = %+v, want %d ready replicas of a fixed number", report, n)
		}
	}
}

func deleteApplied(c *replicaGroupCheck) {
	c.running(1)
	c.confirmAbsentGroup(false)
	if err := c.env.Runtime.Delete(c.t.Context(), c.group); err != nil {
		c.t.Fatalf("Delete = %v", err)
	}
	c.env.Settle()
	if report := c.observe(); !report.Absent {
		c.t.Errorf("report = %+v, want absent", report)
	}
	c.confirmAbsentGroup(true)
}

// confirmAbsentGroup checks what a read of the environment itself says of the group.
func (c *replicaGroupCheck) confirmAbsentGroup(want bool) {
	c.t.Helper()
	if got, err := c.env.Runtime.ConfirmAbsentGroup(c.t.Context(), c.group); err != nil || got != want {
		c.t.Errorf("ConfirmAbsentGroup = %v, %v, want %v", got, err, want)
	}
}

func autoScale() replicagroup.Scale {
	return replicagroup.Scale{Auto: &replicagroup.AutoScale{
		Min: 1, Max: 3, Rules: []deploymententity.AutoScalingRuleID{newFieldID[deploymententity.AutoScalingRuleKind]()},
	}}
}

func scaleAuto(c *replicaGroupCheck) {
	before := c.running(2)
	if !c.env.Capabilities.AutoScale {
		reply, err := c.env.Runtime.Scale(c.t.Context(), c.group, autoScale())
		if err != nil || !reply.Rejected || reply.Code == "" {
			c.t.Errorf("Scale = %+v, %v, want a rejection with a code", reply, err)
		}
		c.unchanged(before)
		return
	}
	c.scale(autoScale())
	c.env.Settle()
	if s := c.observe().Scale; !s.Auto || s.Min != 1 || s.Max != 3 {
		c.t.Errorf("scale = %+v, want auto from 1 to 3", s)
	}
}

func applyKeepsAuto(c *replicaGroupCheck) {
	if !c.env.Capabilities.AutoScale {
		c.t.Skip("the environment does not scale on its own")
	}
	c.running(2)
	c.scale(autoScale())
	c.env.Settle()
	before := c.observe().Scale
	for _, spec := range []replicagroup.ReplicaGroupSpec{c.spec(c.first), c.spec(c.second, c.first)} {
		c.apply(spec)
		if s := c.observe().Scale; s != before {
			c.t.Errorf("scale after an apply = %+v, want %+v", s, before)
		}
		c.env.Settle()
		if s := c.observe().Scale; s != before {
			c.t.Errorf("scale after an apply and a settle = %+v, want %+v", s, before)
		}
	}
}

// autoFrom checks that auto scaling brings n replicas, out of its range, into it.
func autoFrom(n int32) func(*replicaGroupCheck) {
	return func(c *replicaGroupCheck) {
		if !c.env.Capabilities.AutoScale {
			c.t.Skip("the environment does not scale on its own")
		}
		c.running(n)
		auto := autoScale()
		c.scale(auto)
		c.env.Settle()
		report := c.observe()
		s := report.Scale
		if s.Replicas < auto.Auto.Min || s.Replicas > auto.Auto.Max || len(live(report)) != int(s.Replicas) {
			c.t.Errorf("report = %+v, want a number from %d to %d", report, auto.Auto.Min, auto.Auto.Max)
		}
	}
}

func autoToFixed(c *replicaGroupCheck) {
	if !c.env.Capabilities.AutoScale {
		c.t.Skip("the environment does not scale on its own")
	}
	c.running(2)
	c.scale(autoScale())
	c.env.Settle()
	release := c.env.HoldAutoScaling(c.group)
	reply, err := c.env.Runtime.Scale(c.t.Context(), c.group, c.fixed(1, c.first))
	if err == nil {
		c.t.Errorf("Scale while the scaling remains = %+v, want an error", reply)
	}
	release()
	c.env.Settle()
	c.scale(c.fixed(1, c.first))
	c.env.Settle()
	report := c.observe()
	c.want(report, 1, c.first)
	if report.Scale.Auto {
		c.t.Errorf("scale = %+v, want a fixed number", report.Scale)
	}
}

func multiContainer(c *replicaGroupCheck) {
	c.env.Sync()
	spec := c.spec(c.first)
	spec.Revisions[0].Cluster.Size = 2
	if c.env.Capabilities.MultiContainerReplicas {
		c.apply(spec)
		return
	}
	reply, err := c.env.Runtime.Apply(c.t.Context(), spec)
	if err != nil || !reply.Rejected || reply.Code == "" {
		c.t.Errorf("Apply = %+v, %v, want a rejection with a code", reply, err)
	}
	c.env.Settle()
	if report := c.observe(); !report.Absent {
		c.t.Errorf("report = %+v, want absent", report)
	}
}
