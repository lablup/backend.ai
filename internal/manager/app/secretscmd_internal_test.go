package app

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/secret"
)

func noEnv(string) string { return "" }

func TestSecretsCommandRejectsAMissingOrUnknownSubcommand(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"rotate"}} {
		var out, errOut bytes.Buffer
		if code := runSecrets(t.Context(), args, secretsProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 2 {
			t.Fatalf("runSecrets(%v) = %d, want 2", args, code)
		}
		if !strings.Contains(errOut.String(), secretsUsage) || out.Len() != 0 {
			t.Fatalf("stdout = %q, stderr = %q", out.String(), errOut.String())
		}
	}
}

func TestSecretsCommandNeedsTheDatabase(t *testing.T) {
	t.Parallel()
	for _, sub := range []string{"status", "reencrypt"} {
		var out, errOut bytes.Buffer
		if code := runSecrets(t.Context(), []string{sub}, secretsProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 2 {
			t.Fatalf("runSecrets(%s) = %d, want 2", sub, code)
		}
		if !strings.Contains(errOut.String(), "invalid options") {
			t.Fatalf("stderr = %q", errOut.String())
		}
	}
}

// The command encrypts the stored secrets again with the key of the file and prints the count
// per column and key id.
func TestSecretsCommandReencryptsAndReportsStatus(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO credentials (name, type, secret) VALUES ('c', 'basic', 'legacy-plaintext')`); err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, secret.KeySize))
	file := filepath.Join(t.TempDir(), "secret-encryption.json")
	conf := `{"write-provider-type": "config", "config-provider": {"active-key-id": "v1", "keys": {"v1": "` + key + `"}}}`
	if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"-postgres-url", dbtest.URL(t, pool), "-secret-encryption-file", file}

	var out, errOut bytes.Buffer
	if code := runSecrets(t.Context(), append([]string{"status"}, flags...), secretsProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("status = %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "credentials.secret\tplain\t\t1") {
		t.Fatalf("status output = %q", out.String())
	}

	out.Reset()
	if code := runSecrets(t.Context(), append([]string{"reencrypt"}, flags...), secretsProcess{getenv: noEnv, stdout: &out, stderr: &errOut}); code != 0 {
		t.Fatalf("reencrypt = %d: %s", code, errOut.String())
	}
	for _, want := range []string{"writing through: config\nscanned: 1\n", "reencrypted: 1\n", "write provider: config\n", "credentials.secret\tconfig\tv1\t1\n"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("reencrypt output = %q, want %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), "legacy-plaintext") || strings.Contains(out.String(), key) {
		t.Fatalf("the output shows a secret: %q", out.String())
	}
}
