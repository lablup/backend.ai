package workerdeployment_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
)

// unread is the environments before they are read. It is never asked for its other members.
type unread struct {
	workerdeployment.Sessions
	workerdeployment.ReplicaContents
}

func (unread) PlacingEnvironments() ([]entity.ExecutionEnvironmentID, bool) { return nil, false }

func (unread) UnbuiltEnvironments() []entity.ExecutionEnvironmentID { return nil }

func TestNoReplicaGroupIsACandidateBeforeTheEnvironmentsAreRead(t *testing.T) {
	t.Parallel()
	// The pool connects on its first query, which none of the calls may make.
	pool, err := pgxpool.New(t.Context(), "postgres://127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := workerdeployment.New(pool, wake, workerdeployment.Collaborators{Sessions: unread{}, Contents: unread{}, Environments: unread{}}, workerdeployment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var in deployment.Scan[deployment.ReplicaGroupKind]
	in.Limit = 10
	for name, candidates := range map[string]func() ([]deployment.ReplicaGroupID, error){
		"apply": func() ([]deployment.ReplicaGroupID, error) {
			return store.ApplyCandidates(t.Context(), deployment.GroupDeploying, in)
		},
		"scale": func() ([]deployment.ReplicaGroupID, error) {
			return store.ScaleCandidates(t.Context(), deployment.GroupDeploying, in)
		},
		"step": func() ([]deployment.ReplicaGroupID, error) { return store.StepCandidates(t.Context(), in) },
	} {
		if ids, err := candidates(); err != nil || len(ids) != 0 {
			t.Errorf("%s candidates = %v, %v, want none", name, ids, err)
		}
	}
}
