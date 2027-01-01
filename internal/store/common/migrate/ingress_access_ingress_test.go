package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

const accessIngressStep = "ingress_access_ingress"

// accessRows adds, to openWithFrontends migrated to frontendIngressStep, a second address of one
// ingress, a token of each frontend with one hash on the frontends of different ingresses, and a
// login of the second address.
func accessRows(t *testing.T) (db *sql.DB, second string) {
	t.Helper()
	db = openWithFrontends(t)
	mustUpThrough(t, db, frontendIngressStep)
	second = queryText(t, db, `SELECT public.uuid_generate_v7()::text`)
	group := queryText(t, db, `SELECT id::text FROM public.ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`)
	mustExec(t, db, `INSERT INTO public.ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
		SELECT '`+second+`', ingress_id, '`+group+`', 'second', 443 FROM public.ingress_frontends ORDER BY id LIMIT 1;
		INSERT INTO public.ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) VALUES ('`+group+`', 'second', '`+second+`');
		INSERT INTO public.ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) VALUES ('`+group+`', 443, '`+second+`')`)
	mustExec(t, db, `INSERT INTO public.ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
		SELECT id, sha256('one'), now() + interval '1 day' FROM public.ingress_frontends WHERE id <> '`+second+`';
		INSERT INTO public.ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
		VALUES ('`+second+`', sha256('two'), now() + interval '1 day')`)
	// The login names no user.
	mustExec(t, db, `SET session_replication_role = replica;
		INSERT INTO public.ingress_access_logins (ingress_frontend_id, login_session_id, state_hash, return_path)
		VALUES ('`+second+`', gen_random_uuid(), sha256('state'), '/');
		SET session_replication_role = origin`)
	return db, second
}

// Each token and login takes the ingress of its frontend; a login keeps the frontend, which has
// to be one of its ingress.
func TestMigration0138IngressAccessMigrationTakeTheIngressOfTheirFrontend(t *testing.T) {
	t.Parallel()
	db, second := accessRows(t)
	tokens := queryText(t, db, `SELECT string_agg(concat_ws(' ', t.id, f.ingress_id, t.expires_at, t.created_at, encode(t.token_hash, 'hex') = encode(sha256('one'), 'hex')), ',' ORDER BY t.id)
		FROM public.ingress_access_tokens t JOIN public.ingress_frontends f ON f.id = t.ingress_frontend_id`)

	mustUpThrough(t, db, accessIngressStep)

	wantText(t, db, tokens, `SELECT string_agg(concat_ws(' ', id, ingress_id, expires_at, created_at, encode(token_hash, 'hex') = encode(sha256('one'), 'hex')), ',' ORDER BY id)
		FROM public.ingress_access_tokens`)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.ingress_access_logins l
		JOIN public.ingress_frontends f ON f.id = l.ingress_frontend_id AND f.ingress_id = l.ingress_id
		WHERE l.ingress_frontend_id = '`+second+`'`)
	_, err := db.ExecContext(t.Context(), `UPDATE public.ingress_access_logins
		SET ingress_id = (SELECT ingress_id FROM public.ingress_frontends ORDER BY id DESC OFFSET 1 LIMIT 1)`)
	if err == nil || !strings.Contains(err.Error(), "fk_ingress_access_logins_ingress_frontend_id_ingress_frontends") {
		t.Fatalf("update = %v, want the foreign key of the frontend", err)
	}
}

// A token with no frontend and tokens of one ingress with one hash stop the run, which changes
// nothing. The message names row ids and no hash.
func TestMigration0138IngressAccessMigrationStops(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ change, want, named string }{
		"a token with no frontend": {
			change: `SET session_replication_role = replica;
				UPDATE public.ingress_access_tokens SET ingress_frontend_id = gen_random_uuid() WHERE token_hash = sha256('two');
				SET session_replication_role = origin`,
			want: "ingress access tokens whose ingress frontend has no row: ",
		},
		"a login with no frontend": {
			change: `SET session_replication_role = replica;
				UPDATE public.ingress_access_logins SET ingress_frontend_id = gen_random_uuid();
				SET session_replication_role = origin`,
			want:  "ingress access logins whose ingress frontend has no row: ",
			named: `SELECT id::text FROM public.ingress_access_logins`,
		},
		"one hash of two users on one ingress": {
			change: `SET session_replication_role = replica;
				UPDATE public.ingress_access_tokens SET token_hash = sha256('one'), user_id = gen_random_uuid() WHERE token_hash = sha256('two');
				SET session_replication_role = origin`,
			want: "ingress access tokens of one ingress with the same hash and different users: ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, _ := accessRows(t)
			mustExec(t, db, c.change)
			query := c.named
			if query == "" {
				query = `SELECT id::text FROM public.ingress_access_tokens t WHERE t.ingress_frontend_id NOT IN (SELECT id FROM public.ingress_frontends)
				UNION SELECT t.id::text FROM public.ingress_access_tokens t WHERE t.created_at IS NOT NULL AND EXISTS (
					SELECT 1 FROM public.ingress_access_tokens o JOIN public.ingress_frontends a ON a.id = o.ingress_frontend_id
					JOIN public.ingress_frontends b ON b.ingress_id = a.ingress_id
					WHERE b.id = t.ingress_frontend_id AND o.id <> t.id AND o.token_hash = t.token_hash)
				ORDER BY 1 LIMIT 1`
			}
			named := queryText(t, db, query)
			hash := queryText(t, db, `SELECT encode(sha256('one'), 'hex')`)

			err := upThrough(t, db, accessIngressStep)
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), named) {
				t.Fatalf("up = %v, want %q with %s", err, c.want, named)
			}
			if strings.Contains(err.Error(), hash) {
				t.Fatal("the message has a hash")
			}
			wantText(t, db, "4", `SELECT count(ingress_frontend_id)::text FROM public.ingress_access_tokens`)
		})
	}
}

// Of the tokens of one ingress with one hash, the one that expires last stays, one without an
// expiry being the last.
func TestMigration0138IngressAccessMigrationKeepsOneOfAHash(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"a later expiry": `expires_at = now() + interval '30 days'`,
		"no expiry":      `expires_at = NULL, deployment_group_id = gen_random_uuid()`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, second := accessRows(t)
			mustExec(t, db, `SET session_replication_role = replica;
				UPDATE public.ingress_access_tokens SET token_hash = sha256('one'), `+change+` WHERE ingress_frontend_id = '`+second+`';
				SET session_replication_role = origin`)
			kept := queryText(t, db, `SELECT id::text FROM public.ingress_access_tokens WHERE ingress_frontend_id = '`+second+`'`)

			mustUpThrough(t, db, accessIngressStep)

			wantText(t, db, "3", `SELECT count(*)::text FROM public.ingress_access_tokens`)
			wantText(t, db, "1", `SELECT count(*)::text FROM public.ingress_access_tokens WHERE id = '`+kept+`'`)
		})
	}
}
