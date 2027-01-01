package migrate_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
)

const deploymentTokensStep = "deployment_tokens_ingress"

// deploymentTokens is a database before the step, where a row names no target that exists.
type deploymentTokens struct {
	t       *testing.T
	pool    *pgxpool.Pool
	db      *sql.DB
	notices *[]string
}

func openDeploymentTokens(t *testing.T) deploymentTokens {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, deploymentTokensStep, false))
	notices := new([]string)
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *notices = append(*notices, n.Message) }
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	// One connection for the session setting.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	return deploymentTokens{t: t, pool: pool, db: db, notices: notices}
}

// up applies the step with the checks of the database on.
func (d deploymentTokens) up() error {
	d.t.Helper()
	mustExec(d.t, d.db, `SET session_replication_role = origin`)
	return upThrough(d.t, d.db, deploymentTokensStep)
}

func (d deploymentTokens) mustUp() {
	d.t.Helper()
	if err := d.up(); err != nil {
		d.t.Fatal(err)
	}
}

// deployment adds a deployment whose served revision has the ports 8000 and 8001 and the
// frontends, and returns its id and the ingress of each frontend. Frontends of one port are of one
// ingress, and an earlier one has a lower id.
func (d deploymentTokens) deployment(frontends ...tokenFrontend) (string, []string) {
	d.t.Helper()
	id := queryID(d.t, d.db, `INSERT INTO public.deployments (id, name, owner_id, project_id, domain_id, resource_group_id,
			state, desired_state, state_changed_at, updated_at, replica_count, primary_replica_group_id)
		VALUES (public.uuid_generate_v7(), 'd' || gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(),
			gen_random_uuid(), 'ready', 'ready', now(), now(), 1, public.uuid_generate_v7()) RETURNING id`)
	revision := queryID(d.t, d.db, `SELECT public.uuid_generate_v7()`)
	mustExec(d.t, d.db, `INSERT INTO public.replica_groups (id, deployment_id, current_revision_id, session_group_id, state, state_changed_at)
		SELECT primary_replica_group_id, id, $2, gen_random_uuid(), 'ready', now() FROM public.deployments WHERE id = $1`, id, revision)
	mustExec(d.t, d.db, `INSERT INTO public.deployment_revision_ports (deployment_revision_id, position, port, protocol)
		VALUES ($1, 0, 8000, 'http'), ($1, 1, 8001, 'http')`, revision)
	ids := make([]string, len(frontends))
	for i := range ids {
		ids[i] = queryID(d.t, d.db, `SELECT public.uuid_generate_v7()`)
	}
	slices.Sort(ids)
	backends := map[int]string{}
	ingresses := make([]string, len(frontends))
	for i, f := range frontends {
		key := portOf(f)
		if backends[key] == "" {
			backends[key] = queryID(d.t, d.db, `INSERT INTO public.ingresses (entity_type, entity_id)
				VALUES ('deployment', $1) RETURNING id`, id)
			mustExec(d.t, d.db, `INSERT INTO public.ingress_backends (entity_type, entity_id, port, ingress_id)
				VALUES ('deployment', $1, $2, $3)`, id, f.port, backends[key])
		}
		ingresses[i] = backends[key]
		state := "applied"
		if f.releasing {
			state = "releasing"
		}
		var url *string
		if f.url {
			url = new("https://" + ids[i])
		}
		mustExec(d.t, d.db, `INSERT INTO public.ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, url, state)
			SELECT $1, $2, id, $3, 443, $4, $5 FROM public.ingress_gateway_groups WHERE name = $6`,
			ids[i], ingresses[i], strings.ReplaceAll(ids[i], "-", ""), url, state, f.group)
	}
	return id, ingresses
}

// token adds a deployment token with the hash of name. expires is an SQL expression.
func (d deploymentTokens) token(deployment, name, expires string) string {
	d.t.Helper()
	hash := sha256.Sum256([]byte(name))
	return queryID(d.t, d.db, `INSERT INTO public.deployment_access_tokens (deployment_id, token_hash, expires_at, created_at)
		VALUES ($1, $2, `+expires+`, '2025-01-02T03:04:05Z') RETURNING id`, deployment, hash[:])
}

// dependency adds a dependency that refers to the token.
func (d deploymentTokens) dependency(token string) string {
	d.t.Helper()
	return queryID(d.t, d.db, `INSERT INTO public.deployment_group_dependencies (component_id, depends_on_component_id, access_token_id, token)
		VALUES (public.uuid_generate_v7(), public.uuid_generate_v7(), $1, 'ciphertext') RETURNING id`, token)
}

// noHash fails when a text holds the hash of one of the names.
func noHash(t *testing.T, texts []string, names ...string) {
	t.Helper()
	for _, name := range names {
		sum := sha256.Sum256([]byte(name))
		if slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, hex.EncodeToString(sum[:])) }) {
			t.Errorf("a message holds the hash of %s", name)
		}
	}
}

// A token moves with its id, hash, expiry and creation time, one longer than 365 days too, and
// its deployment row stays.
func TestMigration0140DeploymentTokenMigrationKeepsIDHashAndExpiry(t *testing.T) {
	t.Parallel()
	d := openDeploymentTokens(t)
	dep, ingresses := d.deployment(tokenFrontend{group: "default-authenticated"})
	d.token(dep, "soon", `now() + interval '1 day'`)
	d.token(dep, "far", `'2100-01-01T00:00:00Z'`)
	referred := d.token(dep, "referred", `NULL`)
	dependency := d.dependency(referred)
	const row = `concat_ws(' ', id, encode(token_hash, 'hex'), coalesce(expires_at::text, 'never'), created_at)`
	before := queryText(t, d.db, `SELECT string_agg(`+row+`, ',' ORDER BY id) FROM public.deployment_access_tokens`)

	d.mustUp()

	wantText(t, d.db, before, `SELECT string_agg(`+row+`, ',' ORDER BY id) FROM public.ingress_access_tokens`)
	wantText(t, d.db, "3", `SELECT count(*)::text FROM public.ingress_access_tokens WHERE user_id IS NULL AND ingress_id = '`+ingresses[0]+`'`)
	wantText(t, d.db, before, `SELECT string_agg(`+row+`, ',' ORDER BY id) FROM public.deployment_access_tokens`)
	wantText(t, d.db, referred+" ciphertext", `SELECT concat_ws(' ', access_token_id, token) FROM public.deployment_group_dependencies WHERE id = '`+dependency+`'`)
}

// The token goes to the ingress of the frontend the url of the deployment is of: the order of
// ingressfrontend.PublicFrontendOf.
func TestMigration0140DeploymentTokenMigrationTakesTheIngressOfTheURL(t *testing.T) {
	t.Parallel()
	d := openDeploymentTokens(t)
	const pub, auth = "default-public", "default-authenticated"
	first, second, other := new(8000), new(8001), new(7000)
	cases := []struct {
		name      string
		frontends []tokenFrontend
		want      int
	}{
		{name: "the backend of no port", frontends: []tokenFrontend{{group: auth, port: first, url: true}, {group: pub, url: true}}, want: 1},
		{name: "the earliest port of the revision", frontends: []tokenFrontend{{group: auth, port: second, url: true}, {group: auth, port: first}}, want: 1},
		{name: "a port of the revision before another", frontends: []tokenFrontend{{group: auth, port: other, url: true}, {group: auth, port: second}}, want: 1},
		{name: "an address not written yet", frontends: []tokenFrontend{{group: auth}}, want: 0},
		{name: "a releasing one is left out", frontends: []tokenFrontend{{group: auth, port: first, url: true, releasing: true}, {group: auth, port: second}}, want: 1},
	}
	want := make([]string, len(cases))
	for i, c := range cases {
		dep, ingresses := d.deployment(c.frontends...)
		d.token(dep, c.name, `now() + interval '1 day'`)
		want[i] = ingresses[c.want]
	}

	d.mustUp()

	for i, c := range cases {
		hash := sha256.Sum256([]byte(c.name))
		got := queryText(t, d.db, fmt.Sprintf(`SELECT string_agg(ingress_id::text, ',') FROM public.ingress_access_tokens
			WHERE token_hash = '\x%x'`, hash))
		if got != want[i] {
			t.Errorf("%s: ingress = %q, want %q", c.name, got, want[i])
		}
	}
}

// revisionKinds changes the revision of a deployment the helper made: the ports 8001 and 8000 in
// that order, so it is not that of the port numbers, as the served revision with a target one in
// the other order, as the target of a deployment that serves none, or no revision.
func revisionKinds() [][]string {
	return [][]string{
		{
			`UPDATE public.deployments SET target_revision_id = public.uuid_generate_v7() WHERE id = $1`,
			`INSERT INTO public.deployment_revision_ports (deployment_revision_id, position, port, protocol)
				SELECT d.target_revision_id, p.position, p.port, 'http' FROM public.deployments d,
				(VALUES (0, 8000), (1, 8001)) AS p (position, port) WHERE d.id = $1`,
		},
		{
			`UPDATE public.deployments d SET target_revision_id = r.current_revision_id FROM public.replica_groups r
				WHERE r.id = d.primary_replica_group_id AND d.id = $1`,
			`UPDATE public.replica_groups SET current_revision_id = NULL WHERE deployment_id = $1`,
		},
		{`UPDATE public.replica_groups SET current_revision_id = NULL WHERE deployment_id = $1`},
	}
}

// The SQL of the step picks the ingress of the frontend ingressfrontend.PublicFrontendOf picks,
// over every pair of kinds of frontends and every kind of revision. A change of the order of the
// ports in either rule fails here.
func TestMigration0140DeploymentTokenMigrationFollowsTheRuleOfThePublicAddress(t *testing.T) {
	t.Parallel()
	d := openDeploymentTokens(t)
	// No commit of the many rows waits for the disk.
	mustExec(t, d.db, `SET synchronous_commit = off`)
	var kinds []tokenFrontend
	for _, port := range []*int{nil, new(8000), new(8001), new(6000), new(7000)} {
		for _, group := range []string{"default-public", "default-authenticated"} {
			kinds = append(kinds, tokenFrontend{group: group, port: port}, tokenFrontend{group: group, port: port, url: true})
		}
	}
	var cases [][]tokenFrontend
	for _, a := range kinds {
		releasing := a
		releasing.releasing = true
		cases = append(cases, []tokenFrontend{releasing})
		for _, b := range kinds {
			// One backend has one frontend of a group.
			if a.group != b.group || portOf(a) != portOf(b) {
				cases = append(cases, []tokenFrontend{a, b}, []tokenFrontend{releasing, b})
			}
		}
	}
	var deployments []uuid.UUID
	for _, revision := range revisionKinds() {
		for _, frontends := range cases {
			id, _ := d.deployment(frontends...)
			mustExec(t, d.db, `DELETE FROM public.deployment_revision_ports WHERE deployment_revision_id =
				(SELECT current_revision_id FROM public.replica_groups WHERE deployment_id = $1)`, id)
			mustExec(t, d.db, `INSERT INTO public.deployment_revision_ports (deployment_revision_id, position, port, protocol)
				SELECT r.current_revision_id, p.position, p.port, 'http' FROM public.replica_groups r,
				(VALUES (0, 8001), (1, 8000)) AS p (position, port) WHERE r.deployment_id = $1`, id)
			for _, change := range revision {
				mustExec(t, d.db, change, id)
			}
			d.token(id, id, `now() + interval '1 day'`)
			deployments = append(deployments, uuid.MustParse(id))
		}
	}

	d.mustUp()

	moved := d.movedIngresses()
	read, err := ingressaddress.New().Frontends(t.Context(), d.pool, deployments)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range deployments {
		var want uuid.UUID
		if picked, ok := ruletest.PublicFrontend(read[id]); ok {
			i := slices.IndexFunc(read[id], func(f ingressaddress.Frontend) bool { return f.ID == picked })
			want = read[id][i].IngressID
		}
		if got := moved[id]; got != want {
			t.Fatalf("frontends %+v: the migration picks the ingress %v, the rule %v", read[id], got, want)
		}
	}
}

// movedIngresses is the ingress of the moved token of each deployment.
func (d deploymentTokens) movedIngresses() map[uuid.UUID]uuid.UUID {
	d.t.Helper()
	rows, err := d.db.QueryContext(d.t.Context(), `SELECT t.deployment_id, a.ingress_id
		FROM public.ingress_access_tokens a JOIN public.deployment_access_tokens t ON t.id = a.id`)
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var deployment, ingress uuid.UUID
		if err := rows.Scan(&deployment, &ingress); err != nil {
			d.t.Fatal(err)
		}
		out[deployment] = ingress
	}
	if err := rows.Err(); err != nil {
		d.t.Fatal(err)
	}
	return out
}

// portOf is the port of the backend of the frontend, 0 for the one with no port.
func portOf(f tokenFrontend) int {
	if f.port == nil {
		return 0
	}
	return *f.port
}

// A token without an expiry keeps none only when a dependency refers to it, and else gets 365
// days, an ingress access token too.
func TestMigration0140DeploymentTokenMigrationSetsExpiry(t *testing.T) {
	t.Parallel()
	d := openDeploymentTokens(t)
	dep, ingresses := d.deployment(tokenFrontend{group: "default-authenticated"})
	referred := d.token(dep, "referred", `NULL`)
	d.dependency(referred)
	unused := d.token(dep, "unused", `NULL`)
	// A token a group issued on an ingress, which no dependency refers to.
	ofGroup := queryID(t, d.db, `INSERT INTO public.ingress_access_tokens (ingress_id, token_hash, deployment_group_id)
		VALUES ($1, sha256('of-group'), gen_random_uuid()) RETURNING id`, ingresses[0])

	d.mustUp()

	wantText(t, d.db, referred, `SELECT string_agg(id::text, ',') FROM public.ingress_access_tokens WHERE expires_at IS NULL`)
	wantText(t, d.db, "2", `SELECT count(*)::text FROM public.ingress_access_tokens WHERE id IN ('`+unused+`', '`+ofGroup+`')
		AND expires_at BETWEEN now() + interval '8759 hours' AND now() + interval '8760 hours'`)
	wantNotices(t, *d.notices,
		"moved 2 access tokens of deployments to ingresses, 1 of them given an expiry of 365 days",
		"gave 1 ingress access tokens without an expiry one of 365 days",
	)
}

// An expired token and one of a deployment with no frontend that is not releasing are counted
// and left out, and the dependency that referred to one loses its token.
func TestMigration0140DeploymentTokenMigrationLeavesOut(t *testing.T) {
	t.Parallel()
	d := openDeploymentTokens(t)
	served, _ := d.deployment(tokenFrontend{group: "default-authenticated", url: true})
	bare, _ := d.deployment()
	released, _ := d.deployment(tokenFrontend{group: "default-public", releasing: true})
	expired := d.token(served, "expired", `now() - interval '1 second'`)
	d.token(bare, "bare", `now() + interval '1 day'`)
	d.token(released, "released", `NULL`)
	lost := []string{d.dependency(d.token(bare, "of-a-dependency", `NULL`)), d.dependency(expired)}

	d.mustUp()

	wantText(t, d.db, "0", `SELECT count(*)::text FROM public.ingress_access_tokens`)
	wantText(t, d.db, "4", `SELECT count(*)::text FROM public.deployment_access_tokens`)
	wantText(t, d.db, "2", `SELECT count(*)::text FROM public.deployment_group_dependencies
		WHERE id IN ('`+lost[0]+`', '`+lost[1]+`') AND access_token_id IS NULL AND token IS NULL`)
	wantNotices(t, *d.notices,
		"moved 0 access tokens of deployments to ingresses, 0 of them given an expiry of 365 days",
		"left out 1 expired access tokens of deployments",
		"left out 3 access tokens of deployments without an ingress frontend",
		"removed the access token of 2 dependencies of deployment groups",
	)
	noHash(t, *d.notices, "expired", "bare", "released", "of-a-dependency")
}

// An ingress access token with the hash of a token to move on its ingress, or with its id, stops
// the run, which changes nothing. The message names token ids and no hash.
func TestMigration0140DeploymentTokenMigrationStopsOnARepeatedHash(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ id, hash string }{
		"the hash": {id: "public.uuid_generate_v7()", hash: "sha256('one')"},
		"the id":   {id: "$2", hash: "sha256('two')"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := openDeploymentTokens(t)
			dep, ingresses := d.deployment(tokenFrontend{group: "default-authenticated"})
			token := d.token(dep, "one", `now() + interval '1 day'`)
			args := []any{ingresses[0]}
			if c.id == "$2" {
				args = append(args, token)
			}
			mustExec(t, d.db, `INSERT INTO public.ingress_access_tokens (ingress_id, id, token_hash, expires_at)
				VALUES ($1, `+c.id+`, `+c.hash+`, now() + interval '1 day')`, args...)

			err := d.up()

			wantError(t, err, "deployment access tokens whose id or hash an ingress access token has: "+token)
			noHash(t, []string{err.Error()}, "one", "two")
			wantText(t, d.db, "1", `SELECT count(*)::text FROM public.ingress_access_tokens`)
			wantText(t, d.db, "0", `SELECT count(deployment_group_id)::text FROM public.ingress_access_tokens`)
		})
	}
}

// After the step a token without an expiry is committed only while a dependency refers to it.
func TestUnexpiringTokenNeedsADependency(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	ingress := queryID(t, db, `INSERT INTO public.ingresses (entity_type, entity_id) VALUES ('deployment', gen_random_uuid()) RETURNING id`)
	dependency := queryID(t, db, `INSERT INTO public.deployment_group_dependencies (component_id, depends_on_component_id)
		VALUES (public.uuid_generate_v7(), public.uuid_generate_v7()) RETURNING id`)
	mustExec(t, db, `SET session_replication_role = origin`)
	const unexpiring = "fk_ingress_access_tokens_unexpiring_id"
	const insert = `INSERT INTO public.ingress_access_tokens (id, ingress_id, token_hash) VALUES ($1, $2, sha256($3::text::bytea))`
	first := queryID(t, db, `SELECT public.uuid_generate_v7()`)

	wantError(t, execError(t, db, insert, first, ingress, "first"), unexpiring)
	// The token and then the reference, as the worker writes them.
	refer := func(token, hash string) {
		t.Helper()
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(t.Context(), insert, token, ingress, hash); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(t.Context(), `UPDATE public.deployment_group_dependencies SET access_token_id = $1 WHERE id = $2`, token, dependency); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	refer(first, "first")
	wantError(t, execError(t, db, `DELETE FROM public.deployment_group_dependencies WHERE id = $1`, dependency), unexpiring)
	wantError(t, execError(t, db, `UPDATE public.deployment_group_dependencies SET access_token_id = NULL WHERE id = $1`, dependency), unexpiring)

	// The delete of the ingress takes the token and clears the reference.
	mustExec(t, db, `DELETE FROM public.ingresses WHERE id = $1`, ingress)
	wantText(t, db, "0 1", `SELECT concat_ws(' ', (SELECT count(*) FROM public.ingress_access_tokens),
		(SELECT count(*) FROM public.deployment_group_dependencies WHERE access_token_id IS NULL))`)
}
