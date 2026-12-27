package workersession_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// captured keeps the statement and the arguments of a query and runs nothing.
type captured struct {
	sql  string
	args []any
}

func errCaptured() error { return errors.New("captured") }

func (c *captured) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.sql, c.args = sql, args
	return nil, errCaptured()
}

func (c *captured) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errCaptured()
}

func (c *captured) QueryRow(context.Context, string, ...any) pgx.Row { return nil }

type planNode struct {
	Relation string     `json:"Relation Name"`
	Loops    float64    `json:"Actual Loops"`
	Plans    []planNode `json:"Plans"`
}

// loops returns the number of times each step that reads the relation ran.
func (n planNode) loops(relation string) []float64 {
	var out []float64
	if n.Relation == relation {
		out = append(out, n.Loops)
	}
	for _, c := range n.Plans {
		out = append(out, c.loops(relation)...)
	}
	return out
}

// FindAgents reads runtime_objects once, not once for each agent.
func TestFindAgentsReadsTheRuntimeObjectsOnce(t *testing.T) {
	p := newParity(t)
	for i := range byte(3) {
		p.agent(parityAgent{id: agentID(i + 1), arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("64")}})
	}
	for name, limit := range map[string]pgtype.Int4{"without a GPU": {Int32: 1, Valid: true}, "with a GPU": {}} {
		t.Run(name, func(t *testing.T) {
			var c captured
			// The error is the one of captured: only the statement is wanted.
			_, _ = sqlgen.New().FindAgents(t.Context(), &c, sqlgen.FindAgentsParams{
				ResourceGroupID: entity.NewID[entity.ResourceGroupKind](p.e.GroupA), KernelIds: p.kernels, Strict: true, MaxAgents: limit,
			})
			var raw []byte
			if err := p.e.Pool.QueryRow(t.Context(), "EXPLAIN (ANALYZE, FORMAT JSON) "+c.sql, c.args...).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var plans []struct {
				Plan planNode `json:"Plan"`
			}
			if err := json.Unmarshal(raw, &plans); err != nil {
				t.Fatal(err)
			}
			loops := plans[0].Plan.loops("runtime_objects")
			if len(loops) != 1 || loops[0] != 1 {
				t.Errorf("runtime_objects was read with loops %v, want one step run once\n%s", loops, raw)
			}
		})
	}
}

// lose sets the runtime object of the agent to lost.
func (p *parity) lose(agent uuid.UUID) {
	p.e.T.Helper()
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_type = 'agent' AND target_id = @p1`, pgx.NamedArgs{"p1": agent})
	})
}

// FindAgents returns the alive agents only, a designated one first and the others by id.
func TestFindAgentsReturnsTheAliveAgentsDesignatedFirst(t *testing.T) {
	p := newParity(t)
	a, b, c, d := agentID(1), agentID(2), agentID(3), agentID(4)
	for _, id := range []uuid.UUID{d, c, b, a} {
		p.agent(parityAgent{id: id, arch: "x86_64", rooms: map[uuid.UUID]room{p.cpu: full("64")}})
	}
	p.lose(b)
	p.designate(c)
	for name, tc := range map[string]struct {
		limit pgtype.Int4
		want  []uuid.UUID
	}{
		"without a GPU": {limit: pgtype.Int4{Int32: 1, Valid: true}, want: []uuid.UUID{c}},
		"with a GPU":    {want: []uuid.UUID{c, a, d}},
	} {
		t.Run(name, func(t *testing.T) {
			p.e.Tx(func(tx pgx.Tx) {
				rows, err := sqlgen.New().FindAgents(t.Context(), tx, sqlgen.FindAgentsParams{
					ResourceGroupID: entity.NewID[entity.ResourceGroupKind](p.e.GroupA), SessionID: entity.NewID[entity.SessionKind](p.session),
					KernelIds: p.kernels, MaxAgents: tc.limit,
				})
				if err != nil {
					t.Fatal(err)
				}
				got := make([]uuid.UUID, len(rows))
				for i, r := range rows {
					got[i] = r.ID.UUID()
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("agents = %v, want %v", got, tc.want)
				}
			})
		})
	}
}
