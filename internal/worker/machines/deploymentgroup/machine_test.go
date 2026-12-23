package deploymentgroupmachine_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/reconcile"
	deploymentgroupmachine "github.com/lablup/backend.ai/internal/worker/machines/deploymentgroup"
)

// queries keeps the candidate queries of the Machine.
type queries struct {
	deploymentgroupmachine.Store
	got []deployment.GroupQuery
}

func (q *queries) GroupCandidates(_ context.Context, in deployment.GroupQuery) ([]deploymentgroup.DeploymentGroupID, error) {
	q.got = append(q.got, in)
	return nil, nil
}

// Every Action leaves the targets of skip out of its candidates, as reconcile asks.
func TestActionsPassTheSkippedGroupsToTheStore(t *testing.T) {
	store := &queries{}
	m, err := deploymentgroupmachine.New(store)
	if err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[deploymentgroup.Kind](uuid.Must(uuid.NewV7()))
	for _, a := range m.Actions() {
		if _, err := a.Candidates(t.Context(), reconcile.Backoff{}, []entity.RuntimeID{id.Runtime()}, 5); err != nil {
			t.Fatal(err)
		}
		last := store.got[len(store.got)-1]
		if last.Phase != a.Phase() || last.From != a.State() || !slices.Equal(last.Scan.Skip, []deploymentgroup.DeploymentGroupID{id}) || last.Scan.Limit != 5 {
			t.Errorf("%s from %s: query = %+v", a.Phase(), a.State(), last)
		}
	}
}
