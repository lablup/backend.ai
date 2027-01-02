package fake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// ErrReplicaGroupsNotSynced is the error of an Observe before the runtime is synced.
var ErrReplicaGroupsNotSynced = errors.New("the replica groups of the fake environment are not synced yet")

// MemoryReplicaGroups is a runtime that runs replica groups in memory. With
// Capabilities.PlacesReplicas it chooses the nodes: it makes the replicas of a number and replaces
// them after a new target. Without it the replicas are the slots of Scale, and an Apply stores the
// content only. Requests take effect on the replicas at once, as pending ones, and Settle makes
// them ready. Build it with NewMemoryReplicaGroups.
type MemoryReplicaGroups struct {
	capabilities executionenvironment.Capabilities

	mu       sync.Mutex
	groups   map[replicagroup.ReplicaGroupID]*memoryGroup
	unsynced bool
	made     int
}

type memoryGroup struct {
	spec     replicagroup.ReplicaGroupSpec
	scale    replicagroup.ScaleReport
	replicas []replicagroup.ReplicaReport
	// held is the scaling of the environment that cannot be removed yet.
	held bool
}

// NewMemoryReplicaGroups returns a synced runtime with no group that supports capabilities.
func NewMemoryReplicaGroups(capabilities executionenvironment.Capabilities) *MemoryReplicaGroups {
	return &MemoryReplicaGroups{capabilities: capabilities, groups: map[replicagroup.ReplicaGroupID]*memoryGroup{}}
}

// Apply stores the content of spec. The number of replicas stays, 0 for a new group.
func (m *MemoryReplicaGroups) Apply(_ context.Context, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !hasRevision(spec, spec.Target) {
		return invalidReplicaGroup("the target is not among the revisions"), nil
	}
	for _, r := range spec.Revisions {
		if r.Cluster.Size > 1 && !m.capabilities.MultiContainerReplicas {
			return unsupportedMemoryReplicaGroup("replicas of several containers"), nil
		}
	}
	spec.Revisions = slices.Clone(spec.Revisions)
	if g, ok := m.groups[spec.Group]; ok {
		g.spec = spec
		return replicagroup.Reply{}, nil
	}
	m.groups[spec.Group] = &memoryGroup{spec: spec}
	return replicagroup.Reply{}, nil
}

// Scale sets the number of replicas or leaves it to the environment. A group not applied is an
// error to retry.
func (m *MemoryReplicaGroups) Scale(_ context.Context, id replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[id]
	if !ok {
		return replicagroup.Reply{}, fmt.Errorf("scale the replica group %s: not applied", id)
	}
	switch {
	case scale.Fixed != nil && scale.Auto == nil:
		return m.scaleFixed(g, *scale.Fixed)
	case scale.Auto != nil && scale.Fixed == nil:
		return m.scaleAuto(g, *scale.Auto), nil
	}
	return invalidReplicaGroup("the scale needs one of a fixed number and a range"), nil
}

func (m *MemoryReplicaGroups) scaleFixed(g *memoryGroup, fixed replicagroup.FixedScale) (replicagroup.Reply, error) {
	if g.scale.Auto && g.held {
		return replicagroup.Reply{}, fmt.Errorf("scale the replica group %s: the scaling of the environment remains", g.spec.Group)
	}
	if fixed.Replicas < 0 {
		return invalidReplicaGroup("the number of replicas is negative"), nil
	}
	if m.capabilities.PlacesReplicas {
		m.resize(g, int(fixed.Replicas))
	} else {
		if len(fixed.Slots) != int(fixed.Replicas) {
			return invalidReplicaGroup("each replica needs one slot"), nil
		}
		ids := make(map[string]bool, len(fixed.Slots))
		for _, slot := range fixed.Slots {
			if ids[slot.ID] {
				return invalidReplicaGroup("two slots have the same id"), nil
			}
			ids[slot.ID] = true
			if !hasRevision(g.spec, slot.Revision) {
				return invalidReplicaGroup("the revision of a slot is not among the revisions"), nil
			}
		}
		g.replicas = slotReplicas(g.replicas, fixed.Slots)
	}
	g.scale = replicagroup.ScaleReport{Replicas: fixed.Replicas}
	return replicagroup.Reply{}, nil
}

func (m *MemoryReplicaGroups) scaleAuto(g *memoryGroup, auto replicagroup.AutoScale) replicagroup.Reply {
	// Without placement there are no slots for the replicas the environment would add.
	if !m.capabilities.AutoScale || !m.capabilities.PlacesReplicas {
		return unsupportedMemoryReplicaGroup("auto scaling")
	}
	if auto.Min < 1 || auto.Max < auto.Min {
		return invalidReplicaGroup("the range needs a minimum of 1 or more and no smaller maximum")
	}
	m.resize(g, int(min(max(g.scale.Replicas, auto.Min), auto.Max)))
	g.scale = replicagroup.ScaleReport{Auto: true, Min: auto.Min, Max: auto.Max, Replicas: int32(len(g.replicas))}
	return replicagroup.Reply{}
}

// resize ends the oldest replicas above n, or adds pending ones of the target up to n.
func (m *MemoryReplicaGroups) resize(g *memoryGroup, n int) {
	if len(g.replicas) > n {
		g.replicas = slices.Clone(g.replicas[len(g.replicas)-n:])
	}
	for len(g.replicas) < n {
		g.replicas = append(g.replicas, m.newReplica(g.spec.Target))
	}
}

func (m *MemoryReplicaGroups) newReplica(revision deploymententity.RevisionID) replicagroup.ReplicaReport {
	m.made++
	return replicagroup.ReplicaReport{
		ID: fmt.Sprintf("replica-%d", m.made), Revision: revision, State: replicagroup.ReplicaPending,
	}
}

// slotReplicas returns a replica for each slot. A slot that did not change keeps its replica.
func slotReplicas(current []replicagroup.ReplicaReport, slots []replicagroup.ReplicaSlot) []replicagroup.ReplicaReport {
	out := make([]replicagroup.ReplicaReport, 0, len(slots))
	for _, slot := range slots {
		i := slices.IndexFunc(current, func(r replicagroup.ReplicaReport) bool {
			return r.ID == slot.ID && r.Revision == slot.Revision && r.Agent == slot.Agent
		})
		if i >= 0 {
			out = append(out, current[i])
			continue
		}
		out = append(out, replicagroup.ReplicaReport{
			ID: slot.ID, Revision: slot.Revision, Agent: slot.Agent, State: replicagroup.ReplicaPending,
		})
	}
	return out
}

func hasRevision(spec replicagroup.ReplicaGroupSpec, id deploymententity.RevisionID) bool {
	return slices.ContainsFunc(spec.Revisions, func(r replicagroup.RevisionSpec) bool { return r.Revision == id })
}

// Delete removes the group and its replicas. An absent group is success.
func (m *MemoryReplicaGroups) Delete(_ context.Context, id replicagroup.ReplicaGroupID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.groups, id)
	return nil
}

// Observe reports each group of groups, and fails with ErrReplicaGroupsNotSynced while the
// runtime is not synced.
func (m *MemoryReplicaGroups) Observe(_ context.Context, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unsynced {
		return nil, ErrReplicaGroupsNotSynced
	}
	out := make([]replicagroup.ReplicaGroupReport, 0, len(groups))
	for _, id := range groups {
		g, ok := m.groups[id]
		if !ok {
			out = append(out, replicagroup.ReplicaGroupReport{Group: id, Absent: true})
			continue
		}
		var ready int32
		for _, r := range g.replicas {
			if r.Revision == g.spec.Target && r.State == replicagroup.ReplicaReady {
				ready++
			}
		}
		out = append(out, replicagroup.ReplicaGroupReport{
			Group: id, Revision: g.spec.Target, Scale: g.scale, Ready: ready, Replicas: slices.Clone(g.replicas),
		})
	}
	return out, nil
}

// ConfirmAbsentReplicas returns the ids the group has no replica of.
func (m *MemoryReplicaGroups) ConfirmAbsentReplicas(_ context.Context, group replicagroup.ReplicaGroupID, ids []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	have := map[string]bool{}
	if g, ok := m.groups[group]; ok {
		for _, r := range g.replicas {
			have[r.ID] = true
		}
	}
	var out []string
	for _, id := range ids {
		if !have[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// ConfirmAbsentGroup reports whether the group was not applied or is deleted.
func (m *MemoryReplicaGroups) ConfirmAbsentGroup(_ context.Context, group replicagroup.ReplicaGroupID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.groups[group]
	return !ok, nil
}

// SetSynced sets whether the runtime is synced; false is the phase before the environment has
// received its state.
func (m *MemoryReplicaGroups) SetSynced(synced bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unsynced = !synced
}

// Settle makes the pending replicas ready. With Capabilities.PlacesReplicas it first replaces the
// replicas of earlier revisions with ones of the target.
func (m *MemoryReplicaGroups) Settle() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, g := range m.groups {
		for i, r := range g.replicas {
			if m.capabilities.PlacesReplicas && r.Revision != g.spec.Target {
				r = m.newReplica(g.spec.Target)
			}
			if r.State == replicagroup.ReplicaPending {
				r.State, r.StartedAt = replicagroup.ReplicaReady, &now
			}
			g.replicas[i] = r
		}
	}
}

// HoldAutoScaling keeps the scaling of the environment of the group from being removed, so that a
// change to a fixed number fails, until ReleaseAutoScaling.
func (m *MemoryReplicaGroups) HoldAutoScaling(id replicagroup.ReplicaGroupID) {
	m.setHeld(id, true)
}

// ReleaseAutoScaling ends HoldAutoScaling.
func (m *MemoryReplicaGroups) ReleaseAutoScaling(id replicagroup.ReplicaGroupID) {
	m.setHeld(id, false)
}

func (m *MemoryReplicaGroups) setHeld(id replicagroup.ReplicaGroupID, held bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if g, ok := m.groups[id]; ok {
		g.held = held
	}
}

func invalidReplicaGroup(message string) replicagroup.Reply {
	return replicagroup.Reply{Rejected: true, Code: "replica_group_invalid", Message: message}
}

func unsupportedMemoryReplicaGroup(what string) replicagroup.Reply {
	return replicagroup.Reply{
		Rejected: true, Code: "replica_group_unsupported", Message: "the environment does not support " + what,
	}
}
