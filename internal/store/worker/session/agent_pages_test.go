package workersession_test

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// deviceReads keeps the agents whose devices were read and the number of agents of each read.
type deviceReads struct {
	agents map[uuid.UUID]bool
	pages  []int
}

func (r *deviceReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(q.SQL, "-- name: ListAgentDevices ") {
		ids := q.Args[0].([]uuid.UUID)
		r.pages = append(r.pages, len(ids))
		for _, id := range ids {
			r.agents[id] = true
		}
	}
	return ctx
}

func (*deviceReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// read returns the agents whose devices were read since the last call, by id.
func (r *deviceReads) read() []uuid.UUID {
	out := slices.SortedFunc(maps.Keys(r.agents), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	clear(r.agents)
	return out
}

// sizes returns the number of agents of each read since the last call.
func (r *deviceReads) sizes() []int {
	out := r.pages
	r.pages = nil
	return out
}

// pagedStore returns a store whose first page of agents is two.
func pagedStore(t *testing.T, e *sessiontest.Env) (*workersession.Store, *deviceReads) {
	t.Helper()
	reads := &deviceReads{agents: map[uuid.UUID]bool{}}
	config := e.Pool.Config()
	dbtest.Trace(config, reads)
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workersession.New(pool, wake, secrets, workersession.Options{AgentPage: 2})
	if err != nil {
		t.Fatal(err)
	}
	return s, reads
}

// gpuAgents returns five agents of one device of the model each.
func (p *parity) gpuAgents(model *uuid.UUID) []uuid.UUID {
	p.e.T.Helper()
	ids := []uuid.UUID{agentID(1), agentID(2), agentID(3), agentID(4), agentID(5)}
	for _, id := range ids {
		p.gpuAgent(id, gpuDevice{model: model, gib: 40})
	}
	return ids
}

func TestThePlacementStopsAtThePageThatFits(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	ids := p.gpuAgents(nil)
	store, reads := pagedStore(t, p.e)
	s, k := p.wholeSession("s", 1, nil)
	if got := page(t, store, 10); !slices.Equal(got, []entity.SessionID{sid(s)}) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if got := reads.read(); !slices.Equal(got, ids[:2]) {
		t.Errorf("the candidates read the devices of %v, want %v", got, ids[:2])
	}
	if out := schedule(t, store, s); !moved(out, s) || p.recorded(k).agent != ids[0] {
		t.Fatalf("outcome = %+v, kernel %+v, want the first agent", out, p.recorded(k))
	}
	if got := reads.read(); !slices.Equal(got, ids[:2]) {
		t.Errorf("the placement read the devices of %v, want %v", got, ids[:2])
	}
}

func TestADesignatedAgentIsInTheFirstPage(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	ids := p.gpuAgents(nil)
	store, reads := pagedStore(t, p.e)
	s, k := p.wholeSession("s", 1, nil)
	p.e.Tx(func(tx pgx.Tx) {
		p.e.Exec(tx, `UPDATE sessions SET agent_selection_policy = 'preferred' WHERE id = @p1`, pgx.NamedArgs{"p1": s})
		p.e.Exec(tx, `INSERT INTO session_agent_relations (session_id, agent_id) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": s, "p2": ids[4]})
	})
	if out := schedule(t, store, s); !moved(out, s) || p.recorded(k).agent != ids[4] {
		t.Fatalf("outcome = %+v, kernel %+v, want the designated agent", out, p.recorded(k))
	}
	if got, want := reads.read(), []uuid.UUID{ids[0], ids[4]}; !slices.Equal(got, want) {
		t.Errorf("the placement read the devices of %v, want %v", got, want)
	}
}

// Only agents of later pages have room, for one kernel and for the kernels of a multi-node session.
func TestAnAgentOfALaterPageTakesTheSession(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	h100, a100 := p.model("H100", gibibytes(40)), p.model("A100", gibibytes(40))
	ids := p.gpuAgents(&a100)
	b, c := agentID(6), agentID(7)
	p.gpuAgent(b, gpuDevice{model: &h100, gib: 40})
	p.gpuAgent(c, gpuDevice{model: &h100, gib: 40})
	store, reads := pagedStore(t, p.e)
	s, k1 := p.wholeSession("two", 1, &h100)
	p.e.SetClusterMode(s, "multi-node")
	k2 := p.e.AddKernel(s, 2)
	p.ask(k2, p.cuda, "0")
	if got := page(t, store, 10); !slices.Equal(got, []entity.SessionID{sid(s)}) {
		t.Fatalf("candidates = %v, want the session", got)
	}
	if got, want := reads.read(), append(ids, b, c); !slices.Equal(got, want) {
		t.Errorf("the candidates read the devices of %v, want %v", got, want)
	}
	if out := schedule(t, store, s); !moved(out, s) {
		t.Fatalf("outcome = %+v, want the session placed", out)
	}
	if x, y := p.recorded(k1).agent, p.recorded(k2).agent; x != b || y != c {
		t.Errorf("kernels on %s and %s, want %s and %s", x, y, b, c)
	}
}

func TestASessionNoPageFitsWaitsAndTheNextIsPlaced(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	h100, a100 := p.model("H100", gibibytes(40)), p.model("A100", gibibytes(40))
	ids := p.gpuAgents(&a100)
	store, reads := pagedStore(t, p.e)
	s, k := p.wholeSession("h100", 1, &h100)
	cpu, _ := p.e.AddSession(p.e.GroupA, "cpu")
	if got := page(t, store, 1); !slices.Equal(got, []entity.SessionID{sid(cpu)}) {
		t.Fatalf("candidates = %v, want the cpu session", got)
	}
	if got := reads.read(); !slices.Equal(got, ids) {
		t.Errorf("the candidates read the devices of %v, want %v", got, ids)
	}
	out := schedule(t, store, s, cpu)
	if len(out.Moved) != 1 || out.Moved[0] != sid(cpu) || p.recorded(k) != untouched() || p.e.State(s) != "pending" {
		t.Fatalf("outcome = %+v, kernel %+v, want the cpu session placed and the other pending", out, p.recorded(k))
	}
}

// The pages double, so their number grows with the logarithm of the number of agents.
func TestEachPageOfAgentsIsTwiceTheOneBefore(t *testing.T) {
	p := newParity(t)
	p.dropParity()
	h100, a100 := p.model("H100", gibibytes(40)), p.model("A100", gibibytes(40))
	p.gpuAgents(&a100)
	for n := byte(6); n <= 15; n++ {
		p.gpuAgent(agentID(n), gpuDevice{model: &a100, gib: 40})
	}
	store, reads := pagedStore(t, p.e)
	s, _ := p.wholeSession("h100", 1, &h100)
	want := []int{2, 4, 8, 1}
	if got := page(t, store, 10); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	if got := reads.sizes(); !slices.Equal(got, want) {
		t.Errorf("the candidates read pages of %v, want %v", got, want)
	}
	if out := schedule(t, store, s); len(out.Moved) != 0 {
		t.Fatalf("outcome = %+v, want the session to wait", out)
	}
	if got := reads.sizes(); !slices.Equal(got, want) {
		t.Errorf("the placement read pages of %v, want %v", got, want)
	}
}
