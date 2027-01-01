package migrate_test

import (
	"testing"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
)

// A template saved before the step is not specified and has no item, and a second run changes
// nothing.
func TestMigration0152SessionTemplatesOfBeforeAreNotSpecified(t *testing.T) {
	t.Parallel()
	const step = "session_template_ingress_frontends"
	db := stdlib.OpenDB(*migrationtest.NewFrom(t, migrationFiles(t, step, false)).Config().ConnConfig.Copy())
	t.Cleanup(func() { _ = db.Close() })
	// The template names a domain and a user that are not rows of the database.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.session_templates (name, domain_id, user_id, session_type, cluster_mode, state)
		VALUES ('old', public.uuid_generate_v7(), public.uuid_generate_v7(), 'interactive', 'single-node', 'ready')`)

	mustUpThrough(t, db, step)
	mustUpThrough(t, db, step)

	got := queryText(t, db, `SELECT t.name || ' ' || t.ingress_frontends_specified::text || ' ' ||
			(SELECT count(*) FROM public.session_template_ingress_frontends)::text
		FROM public.session_templates t`)
	if got != "old false 0" {
		t.Errorf("template = %q", got)
	}
}
