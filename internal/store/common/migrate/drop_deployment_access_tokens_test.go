package migrate_test

import (
	"crypto/sha256"
	"testing"
)

const dropDeploymentTokensStep = "drop_deployment_access_tokens"

// lateToken adds a row of the old table written after 0140, as an old manager does.
func (d deploymentTokens) lateToken(deployment, name, expires string) {
	d.t.Helper()
	hash := sha256.Sum256([]byte(name))
	mustExec(d.t, d.db, `INSERT INTO public.deployment_access_tokens (deployment_id, token_hash, expires_at)
		VALUES ($1, $2, `+expires+`)`, deployment, hash[:])
}

// The table goes, and the access tokens and the references of the dependencies stay. A row that
// 0140 left out, a moved token purged afterwards and a late row that cannot move do not stop it.
func TestMigration0143DropDeploymentAccessTokensKeepsAccessTokens(t *testing.T) {
	t.Parallel()
	d := openDeploymentTokens(t)
	served, _ := d.deployment(tokenFrontend{group: "default-authenticated"})
	bare, _ := d.deployment()
	// A moved token written just before 0140 is in the margin of the time of 0140.
	soon := d.token(served, "soon", `now() + interval '1 day'`)
	mustExec(t, d.db, `UPDATE public.deployment_access_tokens SET created_at = now() WHERE id = $1`, soon)
	d.dependency(d.token(served, "referred", `NULL`))
	d.token(served, "expired", `now() - interval '1 second'`)
	d.token(bare, "bare", `NULL`)
	purged := d.token(served, "purged", `now() + interval '1 day'`)
	d.mustUp()
	mustExec(t, d.db, `DELETE FROM public.ingress_access_tokens WHERE id = $1`, purged)
	d.lateToken(served, "late-expired", `now() - interval '1 second'`)
	d.lateToken(bare, "late-bare", `NULL`)
	const tokens = `SELECT string_agg(concat_ws(' ', id, ingress_id, encode(token_hash, 'hex'), coalesce(expires_at::text, 'never')), ',' ORDER BY id)
		FROM public.ingress_access_tokens`
	const dependencies = `SELECT string_agg(concat_ws(' ', id, access_token_id, token), ',' ORDER BY id) FROM public.deployment_group_dependencies`
	beforeTokens, beforeDependencies := queryText(t, d.db, tokens), queryText(t, d.db, dependencies)

	mustUpThrough(t, d.db, dropDeploymentTokensStep)

	wantText(t, d.db, "", `SELECT to_regclass('public.deployment_access_tokens')::text`)
	wantText(t, d.db, beforeTokens, tokens)
	wantText(t, d.db, beforeDependencies, dependencies)
}

// A row written after 0140 that could move stops the file, which changes nothing, whatever the
// time zones of the two runs. The message gives the count and no token or hash. After the row is
// deleted the file applies.
func TestMigration0143DropDeploymentAccessTokensStopsOnALateRow(t *testing.T) {
	t.Parallel()
	for name, zones := range map[string]struct{ of0140, ofDrop string }{
		"one zone":       {of0140: "UTC", ofDrop: "UTC"},
		"east then west": {of0140: "Pacific/Kiritimati", ofDrop: "Etc/GMT+12"},
		"west then east": {of0140: "Etc/GMT+12", ofDrop: "Pacific/Kiritimati"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := openDeploymentTokens(t)
			served, _ := d.deployment(tokenFrontend{group: "default-authenticated"})
			mustExec(t, d.db, `SET TimeZone = '`+zones.of0140+`'`)
			d.mustUp()
			mustExec(t, d.db, `SET TimeZone = '`+zones.ofDrop+`'`)
			d.lateToken(served, "late", `now() + interval '1 day'`)
			d.lateToken(served, "late-unexpiring", `NULL`)

			err := upThrough(t, d.db, dropDeploymentTokensStep)

			wantError(t, err, "2 access tokens of deployments written since 0140 are not moved to ingresses")
			noHash(t, []string{err.Error()}, "late", "late-unexpiring")
			wantText(t, d.db, "2", `SELECT count(*)::text FROM public.deployment_access_tokens`)

			mustExec(t, d.db, `DELETE FROM public.deployment_access_tokens`)
			mustUpThrough(t, d.db, dropDeploymentTokensStep)
			wantText(t, d.db, "", `SELECT to_regclass('public.deployment_access_tokens')::text`)
		})
	}
}
