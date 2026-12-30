package ingressgatewaygroupstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// claimEnv is an env with a domain, a project and the writer of the frontends of its groups.
type claimEnv struct {
	*env
	t       *testing.T
	writer  *ingressclaim.Writer
	domain  entity.DomainID
	project entity.ProjectID
}

func newClaimEnv(t *testing.T) *claimEnv {
	t.Helper()
	e := newEnv(t)
	writer, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	domain := seed.NewDomain(t, e.pool, seed.Domain{})
	return &claimEnv{env: e, t: t, writer: writer, domain: domain, project: seed.NewProject(t, e.pool, seed.Project{Domain: domain})}
}

func (e *claimEnv) rows(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// group makes a group with a TCP pool of 2000 and 2001, an HTTPS pool of 443, 8443 and 9443 and
// one allowed client network, and allows the domain and the project of the env.
func (e *claimEnv) group(name string) entity.RuntimeID {
	e.t.Helper()
	in := input(name)
	in.Ports = ingressgatewaygroup.PortPool{HTTPS: []int{443, 8443, 9443}, TCP: []int{2001, 2000}}
	in.AllowedClientIPs = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	id := e.create(e.t, in).ID
	e.allow(e.t, allow{group: id, holder: e.domain.Runtime()})
	e.allow(e.t, allow{group: id, holder: e.project.Runtime()})
	return id.Runtime()
}

// target inserts the row of a session or a deployment of the project and its graph node. A
// deployment gets the node of its owner too. The row names no resource group.
func (e *claimEnv) target(kind entity.Type) entity.RuntimeID {
	e.t.Helper()
	id := entity.RuntimeID{Type: kind, UUID: uuid.Must(uuid.NewV7())}
	err := dbtest.InTx(e.t, e.pool, func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		var err error
		if kind == (entity.SessionKind{}).Type() {
			_, err = tx.Exec(ctx, `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES ($1, 's', 'interactive', 0, 1, gen_random_uuid(), $2, 'running', 'strict', '{}', 'running', now(), now())`, id.UUID, e.project.UUID())
		} else {
			owner := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
			if err := graph.New().ProvisionGlobal(ctx, tx, owner.Runtime()); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, open_to_public, state, desired_state, state_changed_at, updated_at, replica_count)
				VALUES ($1, 'd-' || gen_random_uuid(), $4, $2, $3, gen_random_uuid(), false, 'ready', 'ready', now(), now(), 1)`, id.UUID, e.project.UUID(), e.domain.UUID(), owner.UUID())
		}
		if err != nil {
			return err
		}
		return graph.New().ProvisionIn(ctx, tx, id, []entity.RuntimeID{e.project.Runtime()})
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// input is an HTTP app of a new deployment in the group.
func (e *claimEnv) input(group entity.RuntimeID) ingressclaim.Input {
	e.t.Helper()
	return ingressclaim.Input{Target: e.target(entity.DeploymentKind{}.Type()), Group: group, Protocol: ingressclaim.ProtocolHTTP}
}

// app is the input of a frontend of an app of a new session.
func (e *claimEnv) app(group entity.RuntimeID, appName string) ingressclaim.Input {
	return ingressclaim.Input{Target: e.target(entity.SessionKind{}.Type()), AppName: &appName, Group: group, Protocol: ingressclaim.ProtocolHTTP}
}

func (e *claimEnv) claim(in ingressclaim.Input) (uuid.UUID, error) {
	e.t.Helper()
	return dbtest.InTxValue(e.t, e.pool, func(tx pgx.Tx) (uuid.UUID, error) {
		return e.writer.Create(e.t.Context(), tx, in)
	})
}

func (e *claimEnv) unlinkProject(ctx context.Context, group entity.RuntimeID) error {
	_, err := e.store.UnlinkProject(ctx, ingressgatewaygroup.ProjectRelation{HolderID: e.project, IngressGatewayGroupID: entity.NewID[ingressgatewaygroupid.Kind](group.UUID)})
	return err
}

// waitForRowLock returns once a session of the database waits for a lock of a row. A statement
// that does not wait ends in the deadline of ctx.
func (e *claimEnv) waitForRowLock(ctx context.Context) {
	e.t.Helper()
	for waiting := false; !waiting; {
		err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			e.t.Fatal(err)
		}
	}
}

// claimRace runs second while the transaction of first is open and waiting on it, commits it
// and returns the error of second.
type claimRace struct {
	first  func(pgx.Tx) error
	second func() error
}

func (e *claimEnv) race(r claimRace) error {
	e.t.Helper()
	ctx := e.t.Context()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := r.first(tx); err != nil {
		e.t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.second() }()
	for e.rows(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0 {
		select {
		case err := <-done:
			e.t.Fatalf("second did not wait for first: %v", err)
		case <-ctx.Done():
			e.t.Fatal(ctx.Err())
		default:
		}
	}
	if err := tx.Commit(ctx); err != nil {
		e.t.Fatal(err)
	}
	return <-done
}

func TestAnUnlinkKeepsFrontendsAndRefusesNewOnes(t *testing.T) {
	t.Parallel()
	for _, holder := range []string{"domain", "project"} {
		t.Run(holder, func(t *testing.T) {
			t.Parallel()
			e := newClaimEnv(t)
			group, other := e.group("web"), e.group("other")
			kept := e.app(group, "jupyter")
			if _, err := e.claim(kept); err != nil {
				t.Fatal(err)
			}
			const tokens = `SELECT count(*) FROM ingress_access_tokens t JOIN ingress_frontends f ON f.id = t.ingress_frontend_id WHERE f.ingress_gateway_group_id = $1`
			e.exec(t, `INSERT INTO ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
				SELECT id, decode(repeat('00', 32), 'hex'), now() + interval '1 day' FROM ingress_frontends WHERE ingress_gateway_group_id = $1`, group.UUID)
			movedIn := e.app(other, "lab")
			moved, err := e.claim(movedIn)
			if err != nil {
				t.Fatal(err)
			}

			id := ingressgatewaygroupid.IngressGatewayGroupID(entity.NewID[ingressgatewaygroupid.Kind](group.UUID))
			if holder == "domain" {
				_, err = e.store.UnlinkDomain(e.admin, ingressgatewaygroup.DomainRelation{HolderID: e.domain, IngressGatewayGroupID: id})
			} else {
				_, err = e.store.UnlinkProject(e.admin, ingressgatewaygroup.ProjectRelation{HolderID: e.project, IngressGatewayGroupID: id})
			}
			if err != nil {
				t.Fatal(err)
			}
			if n, k := e.rows(`SELECT count(*) FROM ingress_frontends WHERE ingress_gateway_group_id = $1`, group.UUID), e.rows(tokens, group.UUID); n != 1 || k != 1 {
				t.Errorf("frontends = %d, tokens = %d, want both kept", n, k)
			}
			if _, err := e.claim(e.app(group, "vscode")); !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("create: err = %v, want InvalidInput", err)
			}
			err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
				return e.writer.Regroup(t.Context(), tx, ingressclaim.Regroup{Target: movedIn.Target, Frontend: moved, Group: group, Protocol: movedIn.Protocol})
			})
			if !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("move: err = %v, want InvalidInput", err)
			}
		})
	}
}

// A create that holds the group commits, and the unlink waits for it.
func TestAnUnlinkWaitsForACreate(t *testing.T) {
	t.Parallel()
	e := newClaimEnv(t)
	group := e.group("web")
	in := e.app(group, "jupyter")
	ctx, cancel := context.WithTimeout(e.admin, time.Minute)
	defer cancel()
	create, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = create.Rollback(context.Background()) }()
	if _, err := e.writer.Create(ctx, create, in); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.unlinkProject(ctx, group) }()
	e.waitForRowLock(ctx)
	if err := create.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := e.rows(`SELECT count(*) FROM ingress_frontends WHERE ingress_gateway_group_id = $1`, group.UUID); n != 1 {
		t.Errorf("frontends = %d, want 1", n)
	}
}

// A create and an update of the pool or the client networks of the group wait for each other.
func TestConcurrentGroupUpdate(t *testing.T) {
	t.Parallel()
	port := 2000
	updates := map[string]struct {
		input ingressgatewaygroup.UpdateInput
		sql   string
	}{
		"pool": {
			ingressgatewaygroup.UpdateInput{TCPPorts: &[]int{2001}},
			`UPDATE ingress_gateway_groups SET tcp_ports = '{2001}' WHERE id = $1`,
		},
		"client networks": {
			ingressgatewaygroup.UpdateInput{AllowedClientIPs: &[]netip.Prefix{}},
			`UPDATE ingress_gateway_groups SET allowed_client_ips = '{}' WHERE id = $1`,
		},
	}
	for what, u := range updates {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			e := newClaimEnv(t)
			group := e.group("web")
			in := e.input(group)
			in.Protocol, in.Port = ingressclaim.ProtocolTCP, &port
			id := ingressgatewaygroupid.IngressGatewayGroupID{}
			if err := id.Scan(group.UUID.String()); err != nil {
				t.Fatal(err)
			}
			err := e.race(claimRace{
				first:  func(tx pgx.Tx) error { _, err := tx.Exec(t.Context(), u.sql, group.UUID); return err },
				second: func() error { _, err := e.claim(in); return err },
			})
			if !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("create after the update = %v, want invalid input", err)
			}
			e.exec(t, `UPDATE ingress_gateway_groups SET tcp_ports = '{2000,2001}', allowed_client_ips = '{192.0.2.0/24}' WHERE id = $1`, group.UUID)
			err = e.race(claimRace{
				first:  func(tx pgx.Tx) error { _, err := e.writer.Create(t.Context(), tx, in); return err },
				second: func() error { _, err := e.store.Update(e.admin, id, u.input); return err },
			})
			if !errors.Is(err, errcode.Conflict) {
				t.Fatalf("update after the create = %v, want conflict", err)
			}
		})
	}
}
