package migrate_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const entitySharesLowerEmail = "entity_shares_lower_email_index"

// Live shares of one target offered to addresses that differ only in case upgrade as they are.
func TestMigration0145EntitySharesLowerEmailIndexKeepsSharesThatDifferInCase(t *testing.T) {
	t.Parallel()
	db := migrate.Open(migrationtest.NewFrom(t, migrationFiles(t, entitySharesLowerEmail, false)).Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.entity_shares (target_entity_type, target_entity_id, recipient_email)
		SELECT 'vfolder', t.id, e.email FROM (SELECT gen_random_uuid() AS id) t, (VALUES ('a@example.com'), ('A@example.com')) e (email)`)

	upOK(t, db, entitySharesLowerEmail)

	wantText(t, db, "A@example.com,a@example.com",
		`SELECT string_agg(recipient_email, ',' ORDER BY recipient_email COLLATE "C") FROM public.entity_shares`)
}
