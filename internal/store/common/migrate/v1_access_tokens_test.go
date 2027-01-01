package migrate_test

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
)

const v1AccessTokensStep = "v1_access_tokens"

// tokenFrontend is one frontend of a deployment.
type tokenFrontend struct {
	group string
	// port is the port of the backend; nil is the first port of the revision.
	port      *int
	url       bool
	releasing bool
}

// insertTokenFrontends adds the frontends of a deployment and returns their ids, the earlier one
// with the lower id.
func insertTokenFrontends(t *testing.T, db *sql.DB, deployment string, frontends []tokenFrontend) []string {
	t.Helper()
	ids := make([]string, len(frontends))
	for i := range frontends {
		ids[i] = queryID(t, db, `SELECT public.uuid_generate_v7()`)
	}
	slices.Sort(ids)
	backends := map[int]string{}
	for i, f := range frontends {
		key := 0
		if f.port != nil {
			key = *f.port
		}
		if backends[key] == "" {
			backends[key] = queryID(t, db, `INSERT INTO public.ingress_backends (entity_type, entity_id, port)
				VALUES ('deployment', $1, $2) RETURNING id`, deployment, f.port)
		}
		state := "applied"
		if f.releasing {
			state = "releasing"
		}
		var url *string
		if f.url {
			url = new("https://" + ids[i])
		}
		mustExec(t, db, `INSERT INTO public.ingress_frontends (id, ingress_backend_id, ingress_group_id, subdomain, port, url, state)
			SELECT $1, $2, id, $3, 443, $4, $5 FROM public.ingress_groups WHERE name = $6`,
			ids[i], backends[key], strings.ReplaceAll(ids[i], "-", ""), url, state, f.group)
	}
	return ids
}

func insertOtherGroups(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO public.ingress_groups (name, purpose, network)
		VALUES ('other-public', 'public', 'external'), ('other-authenticated', 'authenticated', 'external')`)
}

// savedHash is one row 0051 saved: the hash of token.
type savedHash struct {
	deployment string
	token      string
	expiresAt  *time.Time
}

func saveHash(t *testing.T, db *sql.DB, h savedHash) {
	t.Helper()
	hash := sha256.Sum256([]byte(h.token))
	mustExec(t, db, `INSERT INTO public.v1_access_token_hashes (deployment_id, token_hash, expires_at)
		VALUES ($1, $2, $3)`, h.deployment, hash[:], h.expiresAt)
}

// The token goes to the frontend the url of the deployment is of: the order of
// ingressfrontend.PublicAddressOf.
func TestMigration0127V1AccessTokensGoToTheFrontendOfTheURL(t *testing.T) {
	t.Parallel()
	db := openBefore(t, v1AccessTokensStep)
	mustExec(t, db, `SET session_replication_role = replica`)
	insertOtherGroups(t, db)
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
		{name: "authenticated before public", frontends: []tokenFrontend{{group: pub, url: true}, {group: auth, url: true}}, want: 1},
		{name: "an address before an authenticated one without", frontends: []tokenFrontend{{group: auth}, {group: pub, url: true}}, want: 1},
		{name: "the default group", frontends: []tokenFrontend{{group: "other-authenticated", url: true}, {group: auth, url: true}}, want: 1},
		{name: "the lowest id", frontends: []tokenFrontend{{group: "other-authenticated"}, {group: "other-public"}, {group: auth}, {group: pub}}, want: 2},
		{name: "the lowest id of two alike", frontends: []tokenFrontend{{group: "other-public", port: other}, {group: "other-public"}}, want: 1},
		{name: "a releasing one is left out", frontends: []tokenFrontend{{group: auth, url: true, releasing: true}, {group: pub, url: true}}, want: 1},
	}
	want := make([][]string, len(cases))
	for i, c := range cases {
		deployment := insertRoute(t, db, routeCase{name: c.name, state: "ready", desired: "ready", ports: []string{"http", "http"}})
		ids := insertTokenFrontends(t, db, deployment, c.frontends)
		saveHash(t, db, savedHash{deployment: deployment, token: c.name})
		want[i] = []string{c.name, ids[c.want]}
	}
	mustExec(t, db, `SET session_replication_role = origin`)

	mustUpThrough(t, db, v1AccessTokensStep)

	for i, c := range cases {
		hash := sha256.Sum256([]byte(c.name))
		got := queryText(t, db, fmt.Sprintf(`SELECT string_agg(ingress_frontend_id::text, ',') FROM public.ingress_access_tokens
			WHERE token_hash = '\x%x'`, hash))
		if got != want[i][1] {
			t.Errorf("%s: frontend = %q, want %q", c.name, got, want[i][1])
		}
	}
}

// openWithNotices is a database before the migration and the notices the migrations raise on it.
func openWithNotices(t *testing.T) (*sql.DB, *[]string) {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, v1AccessTokensStep, false))
	notices := new([]string)
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *notices = append(*notices, n.Message) }
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	return db, notices
}

func wantNotices(t *testing.T, got []string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("no notice %q in %q", w, got)
		}
	}
}

// Of one hash on one deployment the one that expires last is moved, an expired one and one of a
// deployment with no frontend are counted, a JWT with no expiry gets the longest lifetime, and the
// saved table is dropped. No notice holds a hash.
func TestMigration0127V1AccessTokensAreMovedAndCounted(t *testing.T) {
	t.Parallel()
	db, notices := openWithNotices(t)
	mustExec(t, db, `SET session_replication_role = replica`)
	// 0051 keeps one row of a hash: the key is dropped to give the file two.
	mustExec(t, db, `ALTER TABLE public.v1_access_token_hashes DROP CONSTRAINT pk_v1_access_token_hashes`)
	served := insertRoute(t, db, routeCase{name: "served", state: "ready", desired: "ready", ports: []string{"http"}})
	insertTokenFrontends(t, db, served, []tokenFrontend{{group: "default-authenticated", url: true}})
	bare := insertRoute(t, db, routeCase{name: "bare", state: "ready", desired: "ready", ports: []string{"tcp"}})
	released := insertRoute(t, db, routeCase{name: "released", state: "ready", desired: "ready", ports: []string{"http"}})
	insertTokenFrontends(t, db, released, []tokenFrontend{{group: "default-public", releasing: true}})
	sooner := time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC)
	later := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	saveHash(t, db, savedHash{deployment: served, token: "twice", expiresAt: &sooner})
	saveHash(t, db, savedHash{deployment: served, token: "twice", expiresAt: &later})
	saveHash(t, db, savedHash{deployment: served, token: "lasting"})
	saveHash(t, db, savedHash{deployment: served, token: "expired", expiresAt: &past})
	saveHash(t, db, savedHash{deployment: bare, token: "bare", expiresAt: &later})
	saveHash(t, db, savedHash{deployment: released, token: "released", expiresAt: &later})
	mustExec(t, db, `SET session_replication_role = origin`)

	before := time.Now()
	mustUpThrough(t, db, v1AccessTokensStep)
	after := time.Now()

	wantNotices(t, *notices,
		"moved 2 access tokens of main to ingress frontends",
		"left out 1 repeated access tokens of main",
		"left out 1 expired access tokens of main",
		"left out 2 access tokens of main of deployments without an ingress frontend",
	)
	for _, token := range []string{"twice", "lasting", "expired", "bare", "released"} {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
		if slices.ContainsFunc(*notices, func(n string) bool { return strings.Contains(n, hash) }) {
			t.Errorf("a notice holds the hash of %s", token)
		}
	}
	var expiry []time.Time
	for _, token := range []string{"twice", "lasting"} {
		hash := sha256.Sum256([]byte(token))
		var at time.Time
		if err := db.QueryRowContext(t.Context(), `SELECT expires_at FROM public.ingress_access_tokens
			WHERE token_hash = $1 AND user_id IS NULL AND deployment_group_id IS NULL`, hash[:]).Scan(&at); err != nil {
			t.Fatalf("%s: %v", token, err)
		}
		expiry = append(expiry, at)
	}
	if !expiry[0].Equal(later) {
		t.Errorf("twice: expires_at = %v, want %v", expiry[0], later)
	}
	// The clocks of the database and of the test may differ.
	const skew = time.Minute
	longest := ruletest.MaxTokenLifetime
	if expiry[1].Before(before.Add(longest-skew)) || expiry[1].After(after.Add(longest+skew)) {
		t.Errorf("lasting: expires_at = %v, want %v from now", expiry[1], longest)
	}
	wantText(t, db, "2", `SELECT count(*)::text FROM public.ingress_access_tokens`)
	wantText(t, db, "", `SELECT to_regclass('public.v1_access_token_hashes')::text`)
}

// A database that applied 0051 before it saved the hashes has no table.
func TestMigration0127V1AccessTokensWithNoSavedTable(t *testing.T) {
	t.Parallel()
	db, notices := openWithNotices(t)
	mustExec(t, db, `DROP TABLE public.v1_access_token_hashes`)

	mustUpThrough(t, db, v1AccessTokensStep)

	wantNotices(t, *notices, "moved 0 access tokens of main to ingress frontends")
	wantText(t, db, "0", `SELECT count(*)::text FROM public.ingress_access_tokens`)
	wantText(t, db, "", `SELECT to_regclass('public.v1_access_token_hashes')::text`)
}
