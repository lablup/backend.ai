package workergatewayauth_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	workergatewayauth "github.com/lablup/backend.ai/internal/store/worker/gatewayauth"
)

type env struct {
	t       *testing.T
	pool    *pgxpool.Pool
	store   *workergatewayauth.Store
	cluster uuid.UUID
}

// newEnv builds the store on a test database with one cluster; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	store, err := workergatewayauth.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, store: store}
	e.cluster = e.id(`INSERT INTO execution_environments (name, kind) VALUES ('e1', 'fake') RETURNING id`)
	return e
}

func (e *env) id(query string, args ...any) (id uuid.UUID) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), query, args...).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// ingress gateway adds an ingress gateway of the default group of purpose on the Gateway.
func (e *env) ingressGateway(purpose, gateway string) ingressgateway.IngressGatewayID {
	e.t.Helper()
	group := e.id(`SELECT id FROM ingress_gateway_groups WHERE purpose = $1 AND is_default`, purpose)
	return e.ingressGatewayOf(group, gateway)
}

// otherIngressGateway adds an authenticated ingress gateway of another group on the Gateway.
func (e *env) otherIngressGateway(gateway string) ingressgateway.IngressGatewayID {
	e.t.Helper()
	group := e.id(`INSERT INTO ingress_gateway_groups (name, purpose, network) VALUES ('other', 'authenticated', 'internal') RETURNING id`)
	return e.ingressGatewayOf(group, gateway)
}

func (e *env) ingressGatewayOf(group uuid.UUID, gateway string) ingressgateway.IngressGatewayID {
	e.t.Helper()
	return entity.NewID[ingressgateway.Kind](e.id(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES ($1, $2, 'kubernetes', 'ns', $3) RETURNING id`, group, e.cluster, gateway))
}

func (e *env) move(id ingressgateway.IngressGatewayID, gateway string) {
	e.t.Helper()
	e.exec(`UPDATE ingress_gateways SET gateway_name = $2 WHERE id = $1`, id, gateway)
}

// target is the only target of the store.
func (e *env) target() gatewayauth.Target {
	e.t.Helper()
	out, err := e.store.Targets(e.t.Context(), time.Hour)
	if err != nil || len(out) != 1 {
		e.t.Fatalf("Targets() = %v, %v, want one", out, err)
	}
	return out[0]
}

// targetOf is the target of the ingress gateway.
func (e *env) targetOf(id ingressgateway.IngressGatewayID) gatewayauth.Target {
	e.t.Helper()
	out, err := e.store.Targets(e.t.Context(), time.Hour)
	if err != nil {
		e.t.Fatal(err)
	}
	i := slices.IndexFunc(out, func(t gatewayauth.Target) bool { return t.IngressGatewayID == id })
	if i < 0 {
		e.t.Fatalf("no target of the ingress gateway %s", id)
	}
	return out[i]
}

// issue issues a new token for the only target and returns its hash.
func (e *env) issue() []byte {
	e.t.Helper()
	return e.issueFor(e.target())
}

func (e *env) issueFor(target gatewayauth.Target) []byte {
	e.t.Helper()
	hash := gatewayauth.NewToken().Hash()
	if ok, err := e.store.IssueToken(e.t.Context(), target, hash); err != nil || !ok {
		e.t.Fatalf("IssueToken() = %v, %v", ok, err)
	}
	return hash
}

func (e *env) set(hash []byte, state gatewayauth.State, reason string) bool {
	e.t.Helper()
	return e.setFor(e.target(), gatewayauth.Write{TokenHash: hash, State: state, Reason: reason})
}

// setFor saves the state of w for the ingress gateway and the Gateway of t.
func (e *env) setFor(t gatewayauth.Target, w gatewayauth.Write) bool {
	e.t.Helper()
	w.IngressGatewayID, w.Location = t.IngressGatewayID, t.Location
	changed, err := e.store.SetState(e.t.Context(), w)
	if err != nil {
		e.t.Fatal(err)
	}
	return changed
}

// times are changed_at and updated_at of the only record.
func (e *env) times() (out [2]time.Time) {
	e.t.Helper()
	err := e.pool.QueryRow(e.t.Context(), `SELECT changed_at, updated_at FROM ingress_gateway_auths`).Scan(&out[0], &out[1])
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) deleteOld(appliedFor time.Duration) int {
	e.t.Helper()
	n, err := e.store.DeleteOldTokens(e.t.Context(), appliedFor)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) unused(unusedFor time.Duration) []gatewayauth.Record {
	e.t.Helper()
	if err := e.store.MarkUnused(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	out, err := e.store.Unused(e.t.Context(), unusedFor)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) tokens() (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.t.Context(), `SELECT count(*) FROM ingress_component_tokens`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestTheOldTokenStaysUntilTheNewOneIsApplied(t *testing.T) {
	e := newEnv(t)
	e.ingressGateway("public", "gw-public")
	e.ingressGateway("authenticated", "gw")
	if got := e.target(); got.Record != nil || got.TokenValid {
		t.Fatalf("a new target = %+v", got)
	}

	first := e.issue()
	if got := e.target(); got.Record.State != gatewayauth.StatePending || !got.TokenValid || got.RotationDue {
		t.Fatalf("an issued target = %+v", got)
	}
	if !e.set(first, gatewayauth.StateApplied, "") {
		t.Fatal("applied is not saved")
	}
	saved := e.times()
	if !e.set(first, gatewayauth.StateApplied, "") || e.times() != saved {
		t.Fatal("applied again is held and writes nothing")
	}
	due, err := e.store.Targets(t.Context(), 0)
	if err != nil || !due[0].RotationDue {
		t.Fatalf("Targets(0) = %+v, %v, want a rotation due", due, err)
	}

	second := e.issue()
	if n := e.deleteOld(0); n != 0 || e.tokens() != 2 {
		t.Fatalf("deleted %d tokens while the new one is pending", n)
	}
	if e.set(first, gatewayauth.StateApplied, "") {
		t.Fatal("a state read before the new token was saved")
	}
	e.set(second, gatewayauth.StateApplied, "")
	if n := e.deleteOld(time.Hour); n != 0 {
		t.Fatalf("deleted %d tokens within the grace period", n)
	}
	if n := e.deleteOld(0); n != 1 || !e.target().TokenValid {
		t.Fatalf("deleted %d tokens, want the old one", n)
	}
}

func TestFailuresAndAPendingGatewayAddNoToken(t *testing.T) {
	e := newEnv(t)
	e.ingressGateway("authenticated", "gw")
	// A state with no token yet, such as a worker with no setting of the api.
	if e.set(nil, gatewayauth.StateApplied, "") || e.target().Record.State == gatewayauth.StateApplied {
		t.Fatal("applied on a Gateway with no record")
	}
	for range 2 {
		if !e.set(nil, gatewayauth.StateFailed, "no api service") {
			t.Fatal("a failure is not saved")
		}
	}
	if e.set(nil, gatewayauth.StateApplied, "") {
		t.Fatal("applied with no token")
	}
	if got := e.target(); got.TokenValid || e.tokens() != 0 {
		t.Fatalf("target = %+v, tokens = %d", got, e.tokens())
	}
	hash := e.issue()
	for range 3 {
		e.set(hash, gatewayauth.StateFailed, "rejected")
		e.set(hash, gatewayauth.StatePending, "not accepted")
	}
	if n := e.tokens(); n != 1 {
		t.Fatalf("tokens = %d, want 1", n)
	}
}

func TestTheTokenOfTheLeftGatewayStaysUntilItsSettingsAreDeleted(t *testing.T) {
	e := newEnv(t)
	id := e.ingressGateway("authenticated", "gw")
	old := e.issue()
	e.set(old, gatewayauth.StateApplied, "")
	left := e.target()

	e.move(id, "gw-new")
	if ok, err := e.store.IssueToken(t.Context(), left, gatewayauth.NewToken().Hash()); err != nil || ok {
		t.Fatalf("IssueToken() on a left Gateway = %v, %v", ok, err)
	}
	if e.setFor(left, gatewayauth.Write{TokenHash: old, State: gatewayauth.StateFailed, Reason: "late"}) {
		t.Fatal("SetState() on a left Gateway saved a state")
	}
	if got := e.target(); got.Record != nil {
		t.Fatalf("the new Gateway has a record: %+v", got.Record)
	}
	next := e.issue()
	e.set(next, gatewayauth.StateApplied, "")
	if n := e.deleteOld(0); n != 0 || e.tokens() != 2 {
		t.Fatalf("deleted %d tokens while the left Gateway has settings", n)
	}
	if got := e.unused(time.Hour); len(got) != 0 {
		t.Fatalf("Unused(1h) = %v", got)
	}
	got := e.unused(0)
	if len(got) != 1 || got[0].Location != left.Location || got[0].State != gatewayauth.StatePending {
		t.Fatalf("Unused(0) = %+v", got)
	}
	if err := e.store.SetUnusedReason(t.Context(), left.Location, "a route remains"); err != nil {
		t.Fatal(err)
	}
	if got := e.unused(0); got[0].Reason != "a route remains" {
		t.Fatalf("reason = %q", got[0].Reason)
	}
	if err := e.store.Forget(t.Context(), left.Location); err != nil {
		t.Fatal(err)
	}
	if n := e.deleteOld(0); n != 1 || len(e.unused(0)) != 0 {
		t.Fatalf("deleted %d tokens, want the one of the left Gateway", n)
	}
}

func TestARecordOutlivesItsIngressGatewayAndIsTakenOver(t *testing.T) {
	e := newEnv(t)
	id := e.ingressGateway("authenticated", "gw")
	e.set(e.issue(), gatewayauth.StateApplied, "")
	e.exec(`DELETE FROM ingress_gateways WHERE id = $1`, id)
	got := e.unused(0)
	if len(got) != 1 || got[0].IngressGatewayID != nil || e.tokens() != 0 {
		t.Fatalf("Unused() = %+v, tokens = %d", got, e.tokens())
	}

	next := e.ingressGateway("authenticated", "gw")
	taken := e.target()
	if taken.TokenValid || taken.Record == nil || taken.Record.IngressGatewayID != nil {
		t.Fatalf("target = %+v", taken)
	}
	if e.set(nil, gatewayauth.StateApplied, "") || e.target().Record.State == gatewayauth.StateApplied {
		t.Fatal("applied on the record of another ingress gateway")
	}
	if !e.set(nil, gatewayauth.StatePending, "") {
		t.Fatal("the record is not taken over")
	}
	record := e.target().Record
	if record.IngressGatewayID == nil || *record.IngressGatewayID != next || record.TokenHash != nil || len(e.unused(0)) != 0 {
		t.Fatalf("record = %+v", record)
	}
	// A record in use is not forgotten.
	if err := e.store.Forget(t.Context(), taken.Location); err != nil {
		t.Fatal(err)
	}
	if e.target().Record == nil {
		t.Fatal("a used record was deleted")
	}
}

func TestTheOldTokenStaysWhileTheTakenOverGatewayIsNotApplied(t *testing.T) {
	takeOver := map[string]func(*env, gatewayauth.Target) []byte{
		"a token issued": func(e *env, next gatewayauth.Target) []byte { return e.issueFor(next) },
		"a failure saved": func(e *env, next gatewayauth.Target) []byte {
			if e.setFor(next, gatewayauth.Write{State: gatewayauth.StateApplied}) ||
				e.targetOf(next.IngressGatewayID).Record.State == gatewayauth.StateApplied {
				e.t.Fatal("applied on the record of another ingress gateway")
			}
			e.setFor(next, gatewayauth.Write{State: gatewayauth.StateFailed, Reason: "no api service"})
			return nil
		},
	}
	for name, take := range takeOver {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			moved := e.ingressGateway("authenticated", "gw1")
			old := e.issue()
			e.set(old, gatewayauth.StateApplied, "")
			e.move(moved, "gw2")
			current := e.issue()
			e.set(current, gatewayauth.StateApplied, "")

			other := e.otherIngressGateway("gw1")
			hash := take(e, e.targetOf(other))
			record := e.targetOf(other).Record
			if record.IngressGatewayID == nil || *record.IngressGatewayID != other || !bytes.Equal(record.TokenHash, hash) {
				t.Fatalf("the record is not taken over: %+v", record)
			}
			if n := e.deleteOld(0); n != 0 {
				t.Fatalf("deleted %d tokens while the taken over Gateway is not applied", n)
			}

			if hash == nil {
				hash = e.issueFor(e.targetOf(other))
			}
			e.setFor(e.targetOf(other), gatewayauth.Write{TokenHash: hash, State: gatewayauth.StateApplied})
			if n := e.deleteOld(0); n != 1 || !e.targetOf(moved).TokenValid {
				t.Fatalf("deleted %d tokens, want the old one of the moved ingress gateway", n)
			}
		})
	}
}

// The wait of the old tokens starts again for a Gateway that was taken over and applied.
func TestTheOldTokenStaysForAWhileAfterAnotherGatewayIsApplied(t *testing.T) {
	e := newEnv(t)
	first := e.ingressGateway("authenticated", "apps")
	old := e.issueFor(e.targetOf(first))
	e.setFor(e.targetOf(first), gatewayauth.Write{TokenHash: old, State: gatewayauth.StateApplied})
	next := e.issueFor(e.targetOf(first))
	e.setFor(e.targetOf(first), gatewayauth.Write{TokenHash: next, State: gatewayauth.StateApplied})
	second := e.otherIngressGateway("second")
	hash := e.issueFor(e.targetOf(second))
	e.setFor(e.targetOf(second), gatewayauth.Write{TokenHash: hash, State: gatewayauth.StateApplied})
	e.exec(`UPDATE ingress_gateway_auths SET changed_at = now() - interval '2 hours' WHERE gateway_name = 'apps'`)
	if n := e.deleteOld(time.Hour); n != 0 {
		t.Fatalf("deleted %d tokens while the other Gateway was applied just now", n)
	}
	e.exec(`UPDATE ingress_gateway_auths SET changed_at = now() - interval '2 hours'`)
	if n := e.deleteOld(time.Hour); n != 1 {
		t.Fatalf("deleted %d tokens, want one", n)
	}
}

func TestARecordOfAGatewayOfAPublicIngressGatewayIsUnused(t *testing.T) {
	e := newEnv(t)
	id := e.ingressGateway("authenticated", "gw")
	e.set(e.issue(), gatewayauth.StateApplied, "")
	left := e.target().Location
	e.move(id, "gw-new")
	e.ingressGateway("public", "gw")
	got := e.unused(0)
	if len(got) != 1 || got[0].Location != left || got[0].State != gatewayauth.StatePending {
		t.Fatalf("Unused() = %+v", got)
	}
}
