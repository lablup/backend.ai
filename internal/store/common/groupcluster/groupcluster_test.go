package groupcluster_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
)

func insert(t *testing.T, pool *pgxpool.Pool, query string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func group(t *testing.T, pool *pgxpool.Pool, name string) entity.ResourceGroupID {
	t.Helper()
	profile := insert(t, pool, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, name)
	return entity.NewID[entity.ResourceGroupKind](insert(t, pool,
		`INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, false, $2) RETURNING id`, name, profile))
}

// cluster inserts an environment with the node label key, none for nil. A group of its own
// satisfies the old column.
func cluster(t *testing.T, pool *pgxpool.Pool, name string, key *string) entity.ExecutionEnvironmentID {
	t.Helper()
	old := group(t, pool, "old-"+name)
	return entity.NewID[entity.ExecutionEnvironmentKind](insert(t, pool,
		`INSERT INTO execution_environments (name, kind, resource_group_id, node_label_key) VALUES ($1, 'fake', $2, $3) RETURNING id`, name, old.UUID(), key))
}

func set(t *testing.T, pool *pgxpool.Pool, s groupcluster.Selection) error {
	t.Helper()
	return dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		return groupcluster.New().Set(t.Context(), tx, s, errcode.Update)
	})
}

func values(t *testing.T, pool *pgxpool.Pool, g entity.ResourceGroupID) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT value FROM resource_group_node_label_values WHERE resource_group_id = $1 ORDER BY position`, g.UUID())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAValueOfAClusterBelongsToOneGroup(t *testing.T) {
	pool := dbtest.New(t)
	a, b, c := group(t, pool, "a"), group(t, pool, "b"), group(t, pool, "c")
	key := "pool"
	shared, other := cluster(t, pool, "shared", &key), cluster(t, pool, "other", &key)
	if err := set(t, pool, groupcluster.Selection{Group: a, Cluster: shared, Values: []string{"x", "y"}}); err != nil {
		t.Fatal(err)
	}
	if err := set(t, pool, groupcluster.Selection{Group: a, Cluster: shared, Values: []string{"y", "x"}}); err != nil {
		t.Fatal(err)
	}
	if got := values(t, pool, a); !slices.Equal(got, []string{"y", "x"}) {
		t.Fatalf("values = %q, want them in the new order", got)
	}
	if err := set(t, pool, groupcluster.Selection{Group: b, Cluster: shared, Values: []string{"z", "x"}}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a value of another group = %v, want Conflict", err)
	}
	if got := values(t, pool, b); len(got) != 0 {
		t.Fatalf("values of the refused group = %q", got)
	}
	if err := set(t, pool, groupcluster.Selection{Group: b, Cluster: shared, Values: []string{"z"}}); err != nil {
		t.Fatalf("another value of the cluster = %v", err)
	}
	if err := set(t, pool, groupcluster.Selection{Group: c, Cluster: other, Values: []string{"x"}}); err != nil {
		t.Fatalf("the value in another cluster = %v", err)
	}
	if err := set(t, pool, groupcluster.Selection{Group: a, Cluster: other, Values: []string{"w"}}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a second cluster of a group = %v, want Conflict", err)
	}
}

func TestAClusterWithoutNodeLabelsBelongsToOneGroup(t *testing.T) {
	pool := dbtest.New(t)
	a, b := group(t, pool, "a"), group(t, pool, "b")
	fake := cluster(t, pool, "fake", nil)
	if err := set(t, pool, groupcluster.Selection{Group: a, Cluster: fake, Values: []string{"x"}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("values without a node label key = %v, want InvalidInput", err)
	}
	if err := set(t, pool, groupcluster.Selection{Group: a, Cluster: fake}); err != nil {
		t.Fatal(err)
	}
	if err := set(t, pool, groupcluster.Selection{Group: b, Cluster: fake}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a second group = %v, want Conflict", err)
	}
}
