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

// Candidates does not leave out the skipped replicas: the record of a label has no report to
// wait for, the store leaves out a replica whose record matches its traffic, and a traffic
// that changes again soon after a write is written at once.
func (a labelTraffic) Candidates(ctx context.Context, b reconcile.Backoff, _ []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	found, err := a.store.LabelCandidates(ctx, a.state, deployment.Scan[deployment.ReplicaKind]{Backoff: backoff(b), Limit: limit})
	return runtimeIDs(found), err
}

// Apply returns Applied for a replica whose label is recorded, Retry for one whose write
// failed (its failure row is written), Wait for a receiving one with no kernel on an agent and
// Stale for any other. Each replica is read right before its write and recorded right after
// it, and the write is outside a transaction. An environment whose write timed out is not
// asked again for the rest of the rows, so it delays the others by one timeout.
func (a labelTraffic) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	timedOut := map[entity.ExecutionEnvironmentID]string{}
	out := make([]reconcile.Result, 0, len(rows))
	for _, id := range ids {
		kind, err := a.label(ctx, id, timedOut)
		if err != nil {
			return nil, err
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out, nil
}

// label writes and records the label of one replica. timedOut holds the failure of each
// environment whose write timed out, the zero id for the default one.
func (a labelTraffic) label(ctx context.Context, id deployment.ReplicaID, timedOut map[entity.ExecutionEnvironmentID]string) (reconcile.ResultKind, error) {
	t, ok, err := a.store.BeginLabel(ctx, a.state, id)
	switch {
	case err != nil:
		return "", err
	case !ok:
		return reconcile.Stale, nil
	case t.Kernel == "" && t.Receiving:
		return reconcile.Wait, nil
	}
	var env entity.ExecutionEnvironmentID
	if t.EnvironmentID != nil {
		env = *t.EnvironmentID
	}
	message, down := timedOut[env]
	if !down || t.Kernel == "" {
		message, down = a.write(ctx, t)
		if down {
			timedOut[env] = message
		}
	}
	recorded, err := a.store.RecordLabel(ctx, a.state, t, message)
	switch {
	case err != nil:
		return "", err
	case !recorded:
		return reconcile.Stale, nil
	case message != "":
		return reconcile.Retry, nil
	}
	return reconcile.Applied, nil
}

// write labels the Pod within the timeout of the target. It returns why it could not, empty
// when it did, and whether the time ran out. A target with no kernel has no Pod to label.
func (a labelTraffic) write(ctx context.Context, t deployment.TrafficLabel) (string, bool) {
	if a.labels == nil || t.Kernel == "" {
		return "", false
	}
	call, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	reply, err := a.labels.LabelReplica(call, t.EnvironmentID, appaddress.Replica{Kernel: t.Kernel, Group: t.GroupID, Receiving: t.Receiving})
	switch {
	case err != nil:
		return err.Error(), call.Err() != nil
	case reply.Rejected:
		return reply.Code + ": " + reply.Message, false
	}
	return "", false
}
