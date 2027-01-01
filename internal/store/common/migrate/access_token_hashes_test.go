package migrate_test

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/migrations"
)

// signedToken is a compact JWS of payload signed with HS256 and secret.
func signedToken(secret, header, payload string) string {
	signed := base64.RawURLEncoding.EncodeToString([]byte(header)) + "." + base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// 0051 counts the tokens it leaves out by reason and puts no token and no secret in a notice. A
// value that is not a JWT does not stop it.
func TestMigration0053TheAccessTokensLeftOutAreCountedInNotices(t *testing.T) {
	t.Parallel()
	const hs256 = `{"alg":"HS256"}`
	key := rand.Text()
	tokens := []string{
		signedToken(key, hs256, `{"exp":4102444800}`),
		signedToken(key, hs256, `{"exp":4102444800}`),
		signedToken(key, hs256, `{}`),
		signedToken(key, hs256, `{"exp":1}`),
		signedToken("some_jwt_secret", hs256, `{"exp":4102444800}`),
		signedToken("JWT_SECRET", hs256, `{"exp":4102444800}`),
		signedToken(key, `{"alg":"none"}`, `{"exp":4102444800}`),
		"",
		"made-up-token",
		"e.e.e",
		"////.////.////",
		signedToken(key, `[1]`, `{}`),
		signedToken(key, hs256, `not json`),
		signedToken(key, hs256, `{"a":"\u0000"}`),
		signedToken(key, hs256, `{"exp":"4102444800"}`),
		signedToken(key, hs256, `{"exp":1e300}`),
		signedToken(key, "\xff", `{}`),
	}
	insert := `INSERT INTO public.endpoint_tokens (id, token, endpoint, session_owner, domain, project) VALUES `
	for i, token := range tokens {
		if i > 0 {
			insert += ", "
		}
		insert += `(public.uuid_generate_v7(), convert_from(decode('` + hex.EncodeToString([]byte(token)) + `', 'hex'), 'UTF8'), '{e1}', '{user}', 'd1', '{project}')`
	}
	seed := withIDs(deploymentSeed + insert + ";")
	pool := migrationtest.NewSeeded(t, migrationFiles(t, "unfinished_sessions", false), seed, migrationFiles(t, "metric_presets", false))
	var notices []string
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	mustUpThrough(t, db, lastDeploymentMigration)

	// The seed has one token more, the value "jwt".
	for _, want := range []string{
		"kept the hash and expiry of 2 access tokens",
		"left out 11 access tokens that are not a JWT",
		"left out 1 access tokens that are not signed with HS256",
		"left out 2 access tokens signed with an example jwt_secret",
		"left out 1 expired access tokens",
		"left out 1 repeated access tokens",
		"left out 0 access tokens of the destroyed deployments",
	} {
		if !slices.ContainsFunc(notices, func(n string) bool { return strings.Contains(n, want) }) {
			t.Errorf("no notice %q in %q", want, notices)
		}
	}
	for _, n := range notices {
		leaked := strings.Contains(n, "eyJ") || strings.Contains(n, key) || strings.Contains(n, "some_jwt_secret")
		if leaked || slices.ContainsFunc(tokens, func(token string) bool { return len(token) > 4 && strings.Contains(n, token) }) {
			t.Error("a notice holds a token or a secret")
		}
	}
	expectRows(t, db, `SELECT encode(token_hash, 'hex'), COALESCE(extract(epoch FROM expires_at)::bigint::text, 'NULL')
		FROM public.v1_access_token_hashes ORDER BY expires_at NULLS LAST`, [][]string{
		{sha256Hex(tokens[0]), "4102444800"},
		{sha256Hex(tokens[2]), "NULL"},
	})
	expectRows(t, db, `SELECT count(*)::text FROM pg_catalog.pg_proc WHERE proname IN ('hmac_pad', 'hmac_sha256', 'base64url_decode', 'read_jwt')`, [][]string{{"0"}})
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// The HMAC functions of 0051 give the values of RFC 4231, with keys under and over the block of 64 bytes.
func TestMigration0051TheHMACOfTheAccessTokenUpgradeIsRFC4231(t *testing.T) {
	t.Parallel()
	names, err := fs.Glob(migrations.Files, "0051_*.sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("migration 0051: %v, %v", names, err)
	}
	file, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(t.Context(), dbtest.NewEmpty(t).Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(t.Context()) })
	for _, name := range []string{"hmac_pad", "hmac_sha256"} {
		_, block, found := strings.Cut(string(file), "-- +goose StatementBegin\nCREATE FUNCTION pg_temp."+name+"(")
		block, _, _ = strings.Cut(block, "-- +goose StatementEnd")
		if !found {
			t.Fatalf("no function %s", name)
		}
		if _, err := conn.Exec(t.Context(), "CREATE FUNCTION pg_temp."+name+"("+block); err != nil {
			t.Fatal(err)
		}
	}
	long := strings.Repeat("\xaa", 131)
	for name, c := range map[string]struct{ key, message, want string }{
		"case 1": {strings.Repeat("\x0b", 20), "Hi There", "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7"},
		"case 2": {"Jefe", "what do ya want for nothing?", "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"},
		"case 6": {long, "Test Using Larger Than Block-Size Key - Hash Key First", "60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54"},
		"case 7": {long, "This is a test using a larger than block-size key and a larger than block-size data. The key needs to be hashed before being used by the HMAC algorithm.", "9b09ffa71b942fcb27635fbcd5b0e944bfdc63644f0713938a7f51535c3a35e2"},
	} {
		var got []byte
		err := conn.QueryRow(t.Context(), `SELECT pg_temp.hmac_sha256(pg_temp.hmac_pad($1, 54), pg_temp.hmac_pad($1, 92), $2)`,
			[]byte(c.key), []byte(c.message)).Scan(&got)
		if err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(got) != c.want {
			t.Errorf("%s = %x, want %s", name, got, c.want)
		}
	}
}
