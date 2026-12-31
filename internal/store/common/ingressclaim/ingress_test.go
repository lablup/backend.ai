package ingressclaim_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// ingresses counts the ingress rows and the graph nodes of the type.
func (e *env) ingresses() (rows, nodes int) {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM ingresses`), e.count(`SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress'`)
}

// holders lists the types of the nodes that own, and that govern, the ingress of the frontend.
func (e *env) holders(frontend uuid.UUID) (owners, governors []string) {
	e.t.Helper()
	const node = `FROM ingress_frontends f
		JOIN ingress_backends b ON b.ingress_id = f.ingress_id
		JOIN virtual_entities n ON n.entity_type = 'ingress' AND n.entity_id = b.ingress_id`
	for _, q := range []struct {
		sql string
		out *[]string
	}{
		{`SELECT h.entity_type ` + node + `
			JOIN entity_memberships m ON m.member_entity_id = n.id
			JOIN virtual_entities h ON h.id = m.virtual_entity_id WHERE f.id = $1 ORDER BY 1`, &owners},
		{`SELECT h.entity_type ` + node + `
			JOIN scope_bindings s ON s.virtual_entity_id = n.id
			JOIN virtual_entities h ON h.id = s.scope_entity_id WHERE f.id = $1 ORDER BY 1`, &governors},
	} {
		rows, err := e.pool.Query(e.t.Context(), q.sql, frontend)
		if err != nil {
			e.t.Fatal(err)
		}
		if *q.out, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			e.t.Fatal(err)
		}
	}
	return owners, governors
}

func TestCreateMakesTheIngressOfTheBackend(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	for _, kind := range []entity.Type{entity.SessionKind{}.Type(), entity.DeploymentKind{}.Type()} {
		in := e.input(web)
		if kind == (entity.SessionKind{}).Type() {
			in = e.sessionInput(web, "s")
		}
		frontend, err := e.create(in)
		if err != nil {
			t.Fatal(err)
		}
		owners, governors := e.holders(frontend)
		want := []string{"ingress", "project", "user"}
		if !slices.Equal(owners, want) || !slices.Equal(governors, want) {
			t.Errorf("%s: owners = %v and governors %v, want %v", kind, owners, governors, want)
		}
	}

	// A second frontend of a backend takes its ingress, and another target port has its own.
	in := e.input(web)
	if _, err := e.create(in); err != nil {
		t.Fatal(err)
	}
	in.Group = vpn
	if _, err := e.create(in); err != nil {
		t.Fatal(err)
	}
	port := 8000
	in.TargetPort = &port
	if _, err := e.create(in); err != nil {
		t.Fatal(err)
	}
	if rows, nodes := e.ingresses(); rows != 4 || nodes != 4 {
		t.Fatalf("ingresses = %d and nodes %d, want 4 of each", rows, nodes)
	}

	// A refused create leaves none behind.
	if _, err := e.create(in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("the same address again = %v, want a conflict", err)
	}
	if rows, nodes := e.ingresses(); rows != 4 || nodes != 4 {
		t.Fatalf("ingresses = %d and nodes %d after a refusal, want 4 of each", rows, nodes)
	}
}

func TestConcurrentCreatesMakeOneIngress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	web, vpn := e.group("web"), e.group("vpn")
	first := e.input(web)
	second := first
	second.Group = vpn
	// The second create sees no backend yet, makes an ingress and waits for the backend of the
	// first: it takes that backend and deletes its own ingress.
	err := e.race(race{
		first: func(tx pgx.Tx) error {
			_, err := e.writer.Create(t.Context(), tx, first)
			return err
		},
		second: func() error {
			_, err := e.create(second)
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows, nodes := e.ingresses(); rows != 1 || nodes != 1 {
		t.Fatalf("ingresses = %d and nodes %d, want 1 of each", rows, nodes)
	}
	if n := e.count(`SELECT count(*) FROM ingress_frontends`); n != 2 {
		t.Fatalf("frontends = %d, want 2", n)
	}
}

func TestDeleteIngresses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	in, other := e.input(group), e.input(group)
	for i, name := range []string{"a", "b"} {
		port := 8000 + i
		in.TargetPort, in.Group = &port, e.group(name)
		if _, err := e.create(in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.create(other); err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	remove := func() error {
		return dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
			return e.writer.DeleteIngresses(ctx, tx, in.Target.Type, []uuid.UUID{in.Target.UUID})
		})
	}
	// A frontend holds back its ingress.
	if err := remove(); err == nil {
		t.Fatal("an ingress with a frontend was deleted")
	}
	// What the permission graph holds of an ingress goes with it, a label included.
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `SELECT id FROM ingresses WHERE entity_id = $1 LIMIT 1`, in.Target.UUID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ('ingress', $1, 'k', 'v')`, id)
	err = dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `DELETE FROM ingress_frontends WHERE ingress_id IN
			(SELECT id FROM ingresses WHERE entity_id = $1)`, in.Target.UUID)
		if err != nil {
			return err
		}
		return e.writer.DeleteIngresses(ctx, tx, in.Target.Type, []uuid.UUID{in.Target.UUID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows, nodes := e.ingresses(); rows != 1 || nodes != 1 {
		t.Fatalf("ingresses = %d and nodes %d, want the one of the other target", rows, nodes)
	}
	if n := e.count(`SELECT count(*) FROM ingress_backends WHERE entity_id = $1`, in.Target.UUID); n != 0 {
		t.Fatalf("backends = %d, want none", n)
	}
	if n := e.count(`SELECT count(*) FROM entity_labels WHERE entity_type = 'ingress'`); n != 0 {
		t.Fatalf("labels = %d, want none", n)
	}
	// Nothing left to delete is no error.
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if _, completed := e.purges(); completed != 2 {
		t.Fatalf("completed purges = %d, want one of each deleted ingress", completed)
	}
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		return graph.New().Teardown(t.Context(), tx, in.Target)
	}); err != nil {
		t.Fatal(err)
	}
}
