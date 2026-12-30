package migrate_test

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
)

// ruleFrontends are the kinds of frontends the rule of the public address tells apart. The
// revision has port 8001 before port 8000, so its order is not that of the port numbers, and no
// port 6000 or 7000.
func ruleFrontends() []tokenFrontend {
	var out []tokenFrontend
	for _, port := range []*int{nil, new(8000), new(8001), new(6000), new(7000)} {
		for _, group := range []string{"default-public", "default-authenticated", "other-public", "other-authenticated"} {
			for _, url := range []bool{false, true} {
				out = append(out, tokenFrontend{group: group, port: port, url: url})
			}
		}
	}
	return out
}

// sameAddress reports two frontends one backend cannot have both of: one group on one port.
func sameAddress(a, b tokenFrontend) bool {
	return a.group == b.group && (a.port == nil) == (b.port == nil) && (a.port == nil || *a.port == *b.port)
}

// ruleDeployment adds a deployment with a saved token and the frontends, and returns its id. One
// with a served revision also has a target revision, with the ports in the other order.
func ruleDeployment(t *testing.T, db *sql.DB, c routeCase, frontends []tokenFrontend) string {
	t.Helper()
	id := insertRoute(t, db, c)
	mustExec(t, db, `INSERT INTO public.deployment_revision_ports (deployment_revision_id, position, port, protocol)
		SELECT r.id, p.position, p.port, 'http' FROM public.deployment_revisions r,
		(VALUES (0, 8001), (1, 8000)) AS p (position, port) WHERE r.deployment_id = $1`, id)
	if !c.target {
		mustExec(t, db, `WITH r AS (
			INSERT INTO public.deployment_revisions (id, deployment_id, revision_number) VALUES (public.uuid_generate_v7(), $1, 2) RETURNING id
		), p AS (
			INSERT INTO public.deployment_revision_ports (deployment_revision_id, position, port, protocol)
			SELECT r.id, p.position, p.port, 'http' FROM r, (VALUES (0, 8000), (1, 8001)) AS p (position, port)
		)
		UPDATE public.deployments SET target_revision_id = (SELECT id FROM r) WHERE id = $1`, id)
	}
	insertTokenFrontends(t, db, id, frontends)
	saveHash(t, db, savedHash{deployment: id, token: id})
	return id
}

// The SQL of v1_access_tokens picks the frontend ingressfrontend.PublicFrontendOf picks, over
// every pair of kinds of frontends, the served revision and the target one. A change of either
// rule fails here.
func TestV1AccessTokensFollowTheRuleOfThePublicAddress(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewFrom(t, migrationFiles(t, v1AccessTokensStep, false))
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	// One connection for the session settings. No commit of the many rows waits for the disk.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET synchronous_commit = off`)
	mustExec(t, db, `SET session_replication_role = replica`)
	insertOtherGroups(t, db)
	mustExec(t, db, `INSERT INTO public.ingress_groups (name, purpose, network) VALUES ('third-public', 'public', 'external')`)
	var cases [][]tokenFrontend
	kinds := ruleFrontends()
	for i, a := range kinds {
		releasing := a
		releasing.releasing = true
		// The next but one differs in its group or port.
		cases = append(cases, []tokenFrontend{releasing, kinds[(i+2)%len(kinds)]})
		for _, b := range kinds {
			if !sameAddress(a, b) {
				cases = append(cases, []tokenFrontend{a, b})
			}
		}
	}
	// Two that only their ids tell apart.
	for _, port := range []*int{nil, new(8000)} {
		for range 2 {
			cases = append(cases, []tokenFrontend{{group: "other-public", port: port}, {group: "third-public", port: port}})
		}
	}
	var deployments []uuid.UUID
	for i, frontends := range cases {
		c := routeCase{name: fmt.Sprintf("rule-%d", i), state: "ready", desired: "ready", target: i%2 == 1}
		deployments = append(deployments, uuid.MustParse(ruleDeployment(t, db, c, frontends)))
	}
	mustExec(t, db, `SET session_replication_role = origin`)

	mustUpThrough(t, db, v1AccessTokensStep)

	moved := map[uuid.UUID]uuid.UUID{}
	rows, err := pool.Query(t.Context(), `SELECT b.entity_id, f.id FROM public.ingress_access_tokens t
		JOIN public.ingress_frontends f ON f.id = t.ingress_frontend_id
		JOIN public.ingress_backends b ON b.id = f.ingress_backend_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var deployment, frontend uuid.UUID
		if err := rows.Scan(&deployment, &frontend); err != nil {
			t.Fatal(err)
		}
		moved[deployment] = frontend
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	read, err := ingressaddress.New().Frontends(t.Context(), pool, deployments)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range deployments {
		publications := make([]ingressfrontend.Publication, len(read[id]))
		for j, f := range read[id] {
			publications[j] = ingressfrontend.Publication{
				ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
				Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
			}
		}
		want, ok := ingressfrontend.PublicFrontendOf(publications)
		if got := moved[id]; !ok || got != want.ID.UUID() {
			t.Fatalf("frontends %+v: the migration picks %v, the rule %v", publications, got, want.ID.UUID())
		}
	}
}
