package secretreencryptstore_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	secretreencryptstore "github.com/lablup/backend.ai/internal/store/api/secretreencrypt"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

const (
	credentialsColumn = secretreencrypt.Column(schema.CredentialsSecret)
	channelsColumn    = secretreencrypt.Column(schema.NotificationChannelsSecret)
	sshColumn         = secretreencrypt.Column(schema.SSHKeypairsPrivateKey)
)

func testKey(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, secret.KeySize))
}

// pool builds the secret pool that writes through the config provider under the key active
// and holds the keys of keys (id to the byte of the key). An empty active writes plaintext.
func secretPool(t *testing.T, active string, keys map[string]byte) *secret.Pool {
	t.Helper()
	c := secretcol.Config{}
	if len(keys) > 0 {
		opts := &secret.ConfigProviderOptions{ActiveKeyID: active, Keys: map[string]string{}}
		if active == "" {
			opts.ActiveKeyID = "v1"
		}
		for id, b := range keys {
			opts.Keys[id] = testKey(b)
		}
		c.ConfigProvider = opts
	}
	if active != "" {
		c.WriteProviderType = secret.ProviderConfig
	}
	p, err := c.Pool()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// recorder writes the audit entries into the table audit_probe in the transaction of the
// operation.
type recorder struct{}

func (recorder) Record(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	msg := ""
	if e.Err != nil {
		msg = e.Err.Error()
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_probe (action_name, kind, result, error, description) VALUES ($1, $2, $3, $4, $5)`,
		e.Operation.ActionName, string(e.Kind), int(e.Result), msg, e.Description)
	return err
}

type auditRow struct {
	action string
	result audit.Result
	desc   string
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	pool  *pgxpool.Pool
	admin context.Context
	mon   context.Context
	user  context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	for _, stmt := range []string{
		`CREATE TABLE audit_probe (id bigserial PRIMARY KEY, action_name text NOT NULL, kind text NOT NULL, result int NOT NULL, error text NOT NULL, description text NOT NULL)`,
		// The rows of the test name users that do not exist.
		`ALTER TABLE ssh_keypairs DROP CONSTRAINT fk_ssh_keypairs_user_id_users`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	return &env{pool: pool, admin: userCtx(rbac.Superadmin), mon: userCtx(rbac.Monitor), user: userCtx(rbac.User)}
}

// store builds an API server store whose secret pool is p.
func (e *env) store(t *testing.T, p *secret.Pool) *secretreencryptstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := secretreencryptstore.New(secretreencryptstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder{}, Positions: writepos.New()},
		Secrets:  p,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *env) runner(t *testing.T, p *secret.Pool) *secretreencryptstore.Runner {
	t.Helper()
	r, err := secretreencryptstore.NewRunner(e.pool, p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// seed is the plaintext of the rows the test inserts, and the ids by column.
type seed struct {
	credentials []uuid.UUID
	channels    []uuid.UUID
	ssh         []uuid.UUID
}

// insert stores plaintext n in each column, each encrypted by p (plaintext when p writes
// none): a credential, a notification channel and an ssh keypair per value.
func (e *env) insert(t *testing.T, p *secret.Pool, plains ...string) seed {
	t.Helper()
	ctx := t.Context()
	var s seed
	for _, plain := range plains {
		cred := e.encrypt(t, p, schema.CredentialsSecret, plain)
		channel := e.encrypt(t, p, schema.NotificationChannelsSecret, plain)
		ssh := e.encrypt(t, p, schema.SSHKeypairsPrivateKey, plain)
		var id uuid.UUID
		if err := e.pool.QueryRow(ctx, `INSERT INTO credentials (name, type, secret) VALUES ($1, 'basic', $2) RETURNING id`,
			"credential-"+plain, cred).Scan(&id); err != nil {
			t.Fatal(err)
		}
		s.credentials = append(s.credentials, id)
		if err := e.pool.QueryRow(ctx, `INSERT INTO notification_channels (name, type, enabled, created_at, updated_at, secret)
			VALUES ($1, 'webhook', true, now(), now(), $2) RETURNING id`, "channel-"+plain, channel).Scan(&id); err != nil {
			t.Fatal(err)
		}
		s.channels = append(s.channels, id)
		if err := e.pool.QueryRow(ctx, `INSERT INTO ssh_keypairs (user_id, public_key, private_key) VALUES ($1, 'ssh-ed25519 AAAA', $2) RETURNING id`,
			uuid.Must(uuid.NewV7()), ssh).Scan(&id); err != nil {
			t.Fatal(err)
		}
		s.ssh = append(s.ssh, id)
	}
	return s
}

func (e *env) encrypt(t *testing.T, p *secret.Pool, col schema.Col[string], plain string) string {
	t.Helper()
	c, err := secretcol.New(p, col)
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.Encrypt(t.Context(), plain)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// stored reads the stored value of a row.
func (e *env) stored(t *testing.T, table, column string, id uuid.UUID) string {
	t.Helper()
	// The queries are spelled for tools/dbuses to read the tables.
	query, ok := map[string]string{
		"credentials.secret":           `SELECT secret FROM credentials WHERE id = $1`,
		"notification_channels.secret": `SELECT secret FROM notification_channels WHERE id = $1`,
		"ssh_keypairs.private_key":     `SELECT private_key FROM ssh_keypairs WHERE id = $1`,
		"chat_connections.api_key":     `SELECT api_key FROM chat_connections WHERE id = $1`,
	}[table+"."+column]
	if !ok {
		t.Fatalf("no query of %s.%s", table, column)
	}
	var v string
	if err := e.pool.QueryRow(t.Context(), query, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// wantPlain decrypts the stored value of every row of s with p and compares it with plains.
func (e *env) wantPlain(t *testing.T, p *secret.Pool, s seed, plains ...string) {
	t.Helper()
	for _, c := range []struct {
		table, column string
		col           schema.Col[string]
		ids           []uuid.UUID
	}{
		{"credentials", "secret", schema.CredentialsSecret, s.credentials},
		{"notification_channels", "secret", schema.NotificationChannelsSecret, s.channels},
		{"ssh_keypairs", "private_key", schema.SSHKeypairsPrivateKey, s.ssh},
	} {
		col, err := secretcol.New(p, c.col)
		if err != nil {
			t.Fatal(err)
		}
		for i, id := range c.ids {
			got, err := col.Decrypt(t.Context(), e.stored(t, c.table, c.column, id))
			if err != nil || got != plains[i] {
				t.Fatalf("%s.%s of %s = %q, %v, want %q", c.table, c.column, id, got, err, plains[i])
			}
		}
	}
}

func wantKind(t *testing.T, err error, k errcode.Kind) {
	t.Helper()
	if !errors.Is(err, k) {
		t.Fatalf("err = %v, want kind %s", err, k)
	}
}

func (e *env) audits(t *testing.T) []auditRow {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT action_name, result, description FROM audit_probe ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		var result int
		if err := rows.Scan(&r.action, &result, &r.desc); err != nil {
			t.Fatal(err)
		}
		r.result = audit.Result(result)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// counts maps "<column> <provider> <key id>" to the count of a status.
func counts(st secretreencrypt.Status) map[string]int {
	out := map[string]int{}
	for _, k := range st.Counts {
		out[strings.Join([]string{string(k.Column), string(k.Provider), string(k.KeyID)}, " ")] = k.Count
	}
	return out
}

func wantCounts(t *testing.T, st secretreencrypt.Status, want map[string]int) {
	t.Helper()
	got := counts(st)
	if len(got) != len(want) {
		t.Fatalf("counts = %v, want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Fatalf("counts = %v, want %v", got, want)
		}
	}
}

// Plaintext and a value of the old key become values of the new key, and the old key can then
// be removed from the config.
func TestReencryptMovesEveryColumnToTheActiveKey(t *testing.T) {
	e := newEnv(t)
	old := secretPool(t, "v1", map[string]byte{"v1": 1})
	rotated := secretPool(t, "v2", map[string]byte{"v1": 1, "v2": 2})
	s := e.insert(t, old, "alpha", "beta")
	s2 := e.insert(t, secretPool(t, "", nil), "gamma")
	store := e.store(t, rotated)

	before, err := store.Status(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if before.WriteProvider != string(secret.ProviderConfig) {
		t.Fatalf("write provider = %q", before.WriteProvider)
	}
	for _, c := range []secretreencrypt.Column{credentialsColumn, channelsColumn, sshColumn} {
		wantCounts(t, secretreencrypt.Status{Counts: filter(before.Counts, c)}, map[string]int{
			string(c) + " config v1": 2,
			string(c) + " plain ":    1,
		})
	}

	res, err := store.Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if res.Scanned != 9 || res.Reencrypted != 9 {
		t.Fatalf("scanned, reencrypted = %d, %d, want 9, 9", res.Scanned, res.Reencrypted)
	}
	want := map[string]int{}
	for _, c := range []secretreencrypt.Column{credentialsColumn, channelsColumn, sshColumn} {
		want[string(c)+" config v2"] = 3
	}
	wantCounts(t, res.Status, want)
	after, err := store.Status(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	wantCounts(t, after, want)

	// The old key is gone; the stored values still decrypt.
	only := secretPool(t, "v2", map[string]byte{"v2": 2})
	e.wantPlain(t, only, s, "alpha", "beta")
	e.wantPlain(t, only, s2, "gamma")
}

func filter(all []secretreencrypt.KeyCount, c secretreencrypt.Column) []secretreencrypt.KeyCount {
	var out []secretreencrypt.KeyCount
	for _, k := range all {
		if k.Column == c {
			out = append(out, k)
		}
	}
	return out
}

// The data encryption key of a row is drawn again, so a second pass changes the stored value
// of a row that is already on the active key.
func TestReencryptDrawsAFreshKeyForEveryRow(t *testing.T) {
	e := newEnv(t)
	p := secretPool(t, "v1", map[string]byte{"v1": 1})
	s := e.insert(t, p, "alpha")
	before := e.stored(t, "credentials", "secret", s.credentials[0])
	res, err := e.store(t, p).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reencrypted != 3 {
		t.Fatalf("reencrypted = %d, want 3", res.Reencrypted)
	}
	if after := e.stored(t, "credentials", "secret", s.credentials[0]); after == before {
		t.Fatal("the stored value did not change")
	}
	e.wantPlain(t, p, s, "alpha")
}

// A write provider of plain turns every value back into plaintext.
func TestReencryptToPlain(t *testing.T) {
	e := newEnv(t)
	enc := secretPool(t, "v1", map[string]byte{"v1": 1})
	s := e.insert(t, enc, "alpha")
	toPlain := secretPool(t, "", map[string]byte{"v1": 1})
	res, err := e.store(t, toPlain).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{}
	for _, c := range []secretreencrypt.Column{credentialsColumn, channelsColumn, sshColumn} {
		want[string(c)+" plain "] = 1
	}
	wantCounts(t, res.Status, want)
	if got := e.stored(t, "credentials", "secret", s.credentials[0]); got != "alpha" {
		t.Fatalf("stored = %q, want alpha", got)
	}
}

// A column of more rows than a chunk is covered by several chunks.
func TestReencryptCoversMoreRowsThanAChunk(t *testing.T) {
	e := newEnv(t)
	n := secretreencryptstore.ChunkSize*2 + 7
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO credentials (name, type, secret)
		SELECT 'bulk-' || i, 'basic', 'plain-' || i FROM generate_series(1, $1) AS i`, n); err != nil {
		t.Fatal(err)
	}
	p := secretPool(t, "v1", map[string]byte{"v1": 1})
	res, err := e.store(t, p).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if res.Scanned != n || res.Reencrypted != n {
		t.Fatalf("scanned, reencrypted = %d, %d, want %d", res.Scanned, res.Reencrypted, n)
	}
	wantCounts(t, res.Status, map[string]int{string(credentialsColumn) + " config v1": n})
	// One audit entry for each chunk, naming the column.
	chunks := 0
	for _, a := range e.audits(t) {
		if a.action == "reencrypt_secrets" && a.result == audit.Succeeded && strings.Contains(a.desc, string(credentialsColumn)) {
			chunks++
		}
	}
	if chunks != 3 {
		t.Fatalf("audit entries of the credentials = %d, want 3", chunks)
	}
}

// A monitor reads the status and may not run the pass; any other role may do neither.
func TestRolesOfStatusAndReencrypt(t *testing.T) {
	e := newEnv(t)
	p := secretPool(t, "v1", map[string]byte{"v1": 1})
	s := e.insert(t, secretPool(t, "", nil), "alpha")
	store := e.store(t, p)

	st, err := store.Status(e.mon)
	if err != nil {
		t.Fatalf("monitor status: %v", err)
	}
	wantCounts(t, st, map[string]int{
		string(credentialsColumn) + " plain ": 1,
		string(channelsColumn) + " plain ":    1,
		string(sshColumn) + " plain ":         1,
	})
	_, err = store.Reencrypt(e.mon)
	wantKind(t, err, errcode.Forbidden)
	if got := e.stored(t, "credentials", "secret", s.credentials[0]); got != "alpha" {
		t.Fatalf("a refused pass wrote %q", got)
	}
	audits := e.audits(t)
	last := audits[len(audits)-1]
	if last.action != "reencrypt_secrets" || last.result != audit.Refused {
		t.Fatalf("last audit entry = %+v, want a denied reencrypt_secrets", last)
	}

	_, err = store.Status(e.user)
	wantKind(t, err, errcode.Forbidden)
	_, err = store.Reencrypt(e.user)
	wantKind(t, err, errcode.Forbidden)
	_, err = store.Status(context.Background())
	wantKind(t, err, errcode.Unauthorized)
}

// A value that no configured key decrypts stops the pass with an error that names the column
// and not the value; the stored value stays as it is.
func TestReencryptStopsAtAnUndecryptableValue(t *testing.T) {
	e := newEnv(t)
	lost := secretPool(t, "v1", map[string]byte{"v1": 1})
	s := e.insert(t, lost, "alpha")
	keep := e.stored(t, "credentials", "secret", s.credentials[0])
	rotated := secretPool(t, "v2", map[string]byte{"v2": 2})
	_, err := e.store(t, rotated).Reencrypt(e.admin)
	wantKind(t, err, errcode.Internal)
	if !strings.Contains(err.Error(), string(credentialsColumn)) || strings.Contains(err.Error(), keep) || strings.Contains(err.Error(), "alpha") {
		t.Fatalf("error = %v", err)
	}
	if got := e.stored(t, "credentials", "secret", s.credentials[0]); got != keep {
		t.Fatal("a failed pass changed the stored value")
	}
}

// The write holds only while the row still has the value the pass read: a value that was
// replaced in between is not overwritten.
func TestReplaceKeepsAValueThatChanged(t *testing.T) {
	e := newEnv(t)
	p := secretPool(t, "v1", map[string]byte{"v1": 1})
	s := e.insert(t, secretPool(t, "", nil), "alpha")
	r := e.runner(t, p)
	id := s.credentials[0]
	if _, err := e.pool.Exec(t.Context(), `UPDATE credentials SET secret = 'reissued' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	written, err := r.ReplaceFirst(t.Context(), id, "alpha", "encrypted")
	if err != nil || written {
		t.Fatalf("ReplaceFirst = %v, %v, want false", written, err)
	}
	if got := e.stored(t, "credentials", "secret", id); got != "reissued" {
		t.Fatalf("stored = %q, want reissued", got)
	}
}

// The runner runs the same pass with no acting user.
func TestRunnerReencryptsAndReportsStatus(t *testing.T) {
	e := newEnv(t)
	p := secretPool(t, "v1", map[string]byte{"v1": 1})
	s := e.insert(t, secretPool(t, "", nil), "alpha", "beta")
	r := e.runner(t, p)
	before, err := r.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	wantCounts(t, before, map[string]int{
		string(credentialsColumn) + " plain ": 2,
		string(channelsColumn) + " plain ":    2,
		string(sshColumn) + " plain ":         2,
	})
	res, err := r.Reencrypt(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Scanned != 6 || res.Reencrypted != 6 {
		t.Fatalf("scanned, reencrypted = %d, %d, want 6, 6", res.Scanned, res.Reencrypted)
	}
	wantCounts(t, res.Status, map[string]int{
		string(credentialsColumn) + " config v1": 2,
		string(channelsColumn) + " config v1":    2,
		string(sshColumn) + " config v1":         2,
	})
	e.wantPlain(t, p, s, "alpha", "beta")
	if n := len(e.audits(t)); n != 0 {
		t.Fatalf("the runner recorded %d audit entries", n)
	}
}

// A NULL value is not a secret: it is neither counted nor written.
func TestNullValuesAreSkipped(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO ssh_keypairs (user_id, public_key) VALUES ($1, 'ssh-ed25519 AAAA')`, uuid.Must(uuid.NewV7())); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO notification_channels (name, type, enabled, created_at, updated_at) VALUES ('c', 'webhook', true, now(), now())`); err != nil {
		t.Fatal(err)
	}
	res, err := e.store(t, secretPool(t, "v1", map[string]byte{"v1": 1})).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if res.Scanned != 0 || len(res.Status.Counts) != 0 {
		t.Fatalf("result = %+v, want nothing", res)
	}
}

// The columns of the pass are the eleven secret columns.
func TestTargets(t *testing.T) {
	e := newEnv(t)
	got := e.store(t, secretPool(t, "", nil)).Targets()
	want := []secretreencrypt.Column{
		credentialsColumn, channelsColumn, sshColumn,
		secretreencrypt.Column(schema.AuthProvidersSecret),
		secretreencrypt.Column(schema.UserIdentitiesRefreshToken),
		secretreencrypt.Column(schema.LoginChallengesCarry),
		secretreencrypt.Column(schema.LoginSessionsIDToken),
		secretreencrypt.Column(schema.UsersTotpKey),
		secretreencrypt.Column(schema.DataSourcesSecret),
		secretreencrypt.Column(schema.DeploymentGroupDependenciesToken),
		secretreencrypt.Column(schema.ChatConnectionsAPIKey),
	}
	if len(got) != len(want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("targets = %v, want %v", got, want)
		}
	}
}

func TestStoreImplementsSecrets(t *testing.T) {
	var s secretreencrypt.Secrets = (*secretreencryptstore.Store)(nil)
	_ = s
}

// The secret of a data source is written again under the active key.
func TestReencryptMovesTheSecretOfADataSource(t *testing.T) {
	e := newEnv(t)
	old := secretPool(t, "v1", map[string]byte{"v1": 1})
	col, err := secretcol.New(old, schema.DataSourcesSecret)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := col.Encrypt(t.Context(), `{"password":"p"}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO data_sources (name, signal, kind, secret) VALUES ('m', 'metric', 'prometheus', $1)`, stored); err != nil {
		t.Fatal(err)
	}
	rotated := secretPool(t, "v2", map[string]byte{"v1": 1, "v2": 2})
	res, err := e.store(t, rotated).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	wantCounts(t, res.Status, map[string]int{string(schema.DataSourcesSecret) + " config v2": 1})
}

// The token a deployment group keeps in a dependency stays bound to its row.
func TestReencryptMovesTheTokenOfADeploymentGroupDependency(t *testing.T) {
	e := newEnv(t)
	col, err := secretcol.NewRowBound(secretPool(t, "v1", map[string]byte{"v1": 1}), schema.DeploymentGroupDependenciesToken)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	stored, err := col.EncryptFor(t.Context(), id, "access-token")
	if err != nil {
		t.Fatal(err)
	}
	// The rows the dependency belongs to are not what this checks.
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO deployment_group_dependencies (id, component_id, depends_on_component_id, token)
			VALUES ($1, gen_random_uuid(), gen_random_uuid(), $2)`, id, stored)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rotated := secretPool(t, "v2", map[string]byte{"v1": 1, "v2": 2})
	res, err := e.store(t, rotated).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	wantCounts(t, res.Status, map[string]int{string(schema.DeploymentGroupDependenciesToken) + " config v2": 1})

	var again string
	if err := e.pool.QueryRow(t.Context(), `SELECT token FROM deployment_group_dependencies WHERE id = $1`, id).Scan(&again); err != nil {
		t.Fatal(err)
	}
	moved, err := secretcol.NewRowBound(rotated, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := moved.DecryptFor(t.Context(), id, again); err != nil || plain != "access-token" || again == stored {
		t.Fatalf("token = %q, %v", plain, err)
	}
}

// The API key of a chat connection is tied to its row: it does not decrypt for another row, and
// a pass moves it to the active key.
func TestReencryptMovesTheAPIKeyOfAChatConnection(t *testing.T) {
	e := newEnv(t)
	old := secretPool(t, "v1", map[string]byte{"v1": 1})
	rotated := secretPool(t, "v2", map[string]byte{"v1": 1, "v2": 2})
	col, err := secretcol.NewRowBound(old, schema.ChatConnectionsAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	stored, err := col.EncryptFor(t.Context(), id, "api-key")
	if err != nil {
		t.Fatal(err)
	}
	// The row of the test names a user that does not exist.
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE chat_connections DROP CONSTRAINT fk_chat_connections_user_id`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO chat_connections (id, user_id, name, base_url, api_key) VALUES ($1, $2, 'c', 'https://h.example.com', $3)`,
		id, uuid.Must(uuid.NewV7()), stored); err != nil {
		t.Fatal(err)
	}
	if _, err := col.DecryptFor(t.Context(), uuid.Must(uuid.NewV7()), stored); err == nil {
		t.Fatal("a value copied to another row decrypts")
	}

	res, err := e.store(t, rotated).Reencrypt(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reencrypted != 1 {
		t.Fatalf("reencrypted = %d, want 1", res.Reencrypted)
	}
	column := secretreencrypt.Column(schema.ChatConnectionsAPIKey)
	wantCounts(t, secretreencrypt.Status{Counts: filter(res.Status.Counts, column)}, map[string]int{string(column) + " config v2": 1})
	only, err := secretcol.NewRowBound(secretPool(t, "v2", map[string]byte{"v2": 2}), schema.ChatConnectionsAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := only.DecryptFor(t.Context(), id, e.stored(t, "chat_connections", "api_key", id))
	if err != nil || got != "api-key" {
		t.Fatalf("DecryptFor with the new key = %q, %v", got, err)
	}
}
