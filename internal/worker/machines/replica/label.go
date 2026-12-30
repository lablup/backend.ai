package replicamachine

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// labelTraffic labels the Pod of a replica with whether it receives requests, in one state.
type labelTraffic struct {
	store  Store
	labels Labels
	state  deployment.ReplicaState
}

func (labelTraffic) Phase() string { return deployment.PhaseLabelTraffic }

func (a labelTraffic) State() deployment.ReplicaState { return a.state }

func (a labelTraffic) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := replicaIDs(skip)
	if err != nil {
		return nil, err
	}
	found, err := a.store.LabelCandidates(ctx, a.state, deployment.Scan[deployment.ReplicaKind]{Backoff: backoff(b), Skip: ids, Limit: limit})
	return runtimeIDs(found), err
}

// Apply returns Applied for a replica whose label is recorded, Retry for one whose write
// failed (its failure row is written), Done for a receiving one with no kernel on an agent and
// Stale for any other. The labels are written outside a transaction.
func (a labelTraffic) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	targets, err := a.store.LabelTargets(ctx, a.state, ids)
	if err != nil {
		return nil, err
	}
	kinds := make(map[entity.RuntimeID]reconcile.ResultKind, len(targets))
	var written []deployment.TrafficLabel
	var failed []deployment.TrafficLabelFailure
	for _, t := range targets {
		if t.Kernel == "" && t.Receiving {
			kinds[t.ID.Runtime()] = reconcile.Done
			continue
		}
		if message := a.write(ctx, t); message != "" {
			failed = append(failed, deployment.TrafficLabelFailure{ID: t.ID, Message: message})
			kinds[t.ID.Runtime()] = reconcile.Retry
			continue
		}
		written = append(written, t)
		kinds[t.ID.Runtime()] = reconcile.Applied
	}
	recorded, err := a.store.RecordLabels(ctx, a.state, written, failed)
	if err != nil {
		return nil, err
	}
	saved := make(map[entity.RuntimeID]struct{}, len(recorded))
	for _, id := range recorded {
		saved[id.Runtime()] = struct{}{}
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind, ok := kinds[r.ID]
		if _, is := saved[r.ID]; !ok || (!is && kind != reconcile.Done) {
			kind = reconcile.Stale
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// write labels the Pod and returns why it could not, empty when it did. A target with no
// kernel has no Pod to label.
func (a labelTraffic) write(ctx context.Context, t deployment.TrafficLabel) string {
	if a.labels == nil || t.Kernel == "" {
		return ""
	}
	reply, err := a.labels.LabelReplica(ctx, t.EnvironmentID, appaddress.Replica{Kernel: t.Kernel, Group: t.GroupID, Receiving: t.Receiving})
	switch {
	case err != nil:
		return err.Error()
	case reply.Rejected:
		return reply.Code + ": " + reply.Message
	}
	return ""
}
