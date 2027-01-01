package sessionstore

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// The not operators of a column that may be NULL match its NULL rows, and the integer filters
// apply to the columns of a session.
func TestSearchFilterOfNullableColumns(t *testing.T) {
	pool := dbtest.New(t)
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: &db.Pools{}, Gate: &rbacstore.Gate{}, Audit: audit.Recorder(noAudit{}), Positions: &writepos.Recorder{}},
		Graph:    &graph.Writer{},
		History:  &history.Writer{},
		Wakeup:   noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		ctx := t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		project := uuid.Must(uuid.NewV7())
		started := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		bare, full := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		for _, r := range []struct {
			id    uuid.UUID
			extra string
			args  []any
		}{
			{bare, `NULL, NULL, NULL, NULL`, nil},
			{full, `'x', 5, $3, $4`, []any{started, uuid.Must(uuid.NewV7())}},
		} {
			args := append([]any{r.id, project}, r.args...)
			if _, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, tag, batch_timeout_sec, started_at, replica_id)
				VALUES ($1, gen_random_uuid()::text, 'interactive', 0, 0, 1, $2, $2, 'pending', 'strict', '{}', 'running', now(), now(), `+r.extra+`)`, args...); err != nil {
				t.Fatal(err)
			}
		}
		ids := func(f session.Filter) map[uuid.UUID]bool {
			q, err := s.searchQuery(session.SearchInput{Filter: f, Page: query.Page{}})
			if err != nil {
				t.Fatal(err)
			}
			res, err := s.searcher.Global(ctx, tx, q)
			if err != nil {
				t.Fatal(err)
			}
			out := map[uuid.UUID]bool{}
			for _, it := range res.Items {
				out[it.ID.UUID()] = true
			}
			return out
		}
		scope := &query.UUIDFilter{Equals: &project}
		five, other := int64(5), "other"
		cases := []struct {
			name string
			f    session.Filter
			want []uuid.UUID
		}{
			{"tag not equals", session.Filter{ProjectID: scope, Tag: &query.StringFilter{NotEquals: &other}}, []uuid.UUID{bare, full}},
			{"batch timeout not equals", session.Filter{ProjectID: scope, BatchTimeoutSec: &query.IntFilter{NotEquals: &five}}, []uuid.UUID{bare}},
			{"batch timeout not in", session.Filter{ProjectID: scope, BatchTimeoutSec: &query.IntFilter{NotIn: []int64{5}}}, []uuid.UUID{bare}},
			{"batch timeout greater than", session.Filter{ProjectID: scope, BatchTimeoutSec: &query.IntFilter{GreaterThan: &five}}, nil},
			{"started at not equals", session.Filter{ProjectID: scope, StartedAt: &query.TimeFilter{NotEquals: &started}}, []uuid.UUID{bare}},
			{"replica not in", session.Filter{ProjectID: scope, ReplicaID: &query.UUIDFilter{NotIn: []uuid.UUID{uuid.Must(uuid.NewV7())}}}, []uuid.UUID{bare, full}},
		}
		for _, c := range cases {
			got := ids(c.f)
			if len(got) != len(c.want) {
				t.Errorf("%s = %d sessions, want %d", c.name, len(got), len(c.want))
				continue
			}
			for _, w := range c.want {
				if !got[w] {
					t.Errorf("%s misses %s", c.name, w)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
