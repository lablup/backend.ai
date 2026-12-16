package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
	secretreencryptstore "github.com/lablup/backend.ai/internal/store/api/secretreencrypt"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// SecretsCommand is the first argument of the admin command of the stored secrets.
const SecretsCommand = "secrets"

// SecretsMain runs `manager secrets <status|reencrypt>` for cmd/manager and returns the exit
// code. args follow the word secrets.
func SecretsMain(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runSecrets(ctx, args, secretsProcess{getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr})
}

// secretsUsage is printed for a missing or an unknown subcommand of `manager secrets`.
const secretsUsage = "usage: manager secrets <status|reencrypt> [flags]"

// secretsProcess is what runSecrets takes from the operating system.
type secretsProcess struct {
	getenv         func(string) string
	stdout, stderr io.Writer
}

// runSecrets runs `manager secrets <status|reencrypt>` and returns the exit code. It runs outside
// the server on the same flags and the same secret-encryption file (BEP-1065): `status` counts
// the stored secrets per column and key id, and `reencrypt` encrypts every one again through
// the write provider and prints the status after it. The pass has no acting user, so it asks no
// gate and writes no audit entry.
func runSecrets(ctx context.Context, args []string, p secretsProcess) int {
	getenv, stdout, stderr := p.getenv, p.stdout, p.stderr
	if len(args) == 0 || (args[0] != "status" && args[0] != "reencrypt") {
		_, _ = fmt.Fprintln(stderr, secretsUsage)
		return 2
	}
	opts, err := parseOptions(args[1:], getenv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "secrets: invalid options: %v\n", err)
		return 2
	}
	c, err := opts.Complete()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "secrets: invalid options: %v\n", err)
		return 2
	}
	pool, err := db.Open(ctx, c.postgres)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "secrets: %v\n", err)
		return 1
	}
	defer pool.Close()
	runner, err := secretreencryptstore.NewRunner(pool, c.secrets)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "secrets: %v\n", err)
		return 1
	}
	if args[0] == "status" {
		st, err := runner.Status(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "secrets: status: %v\n", err)
			return 1
		}
		printSecretStatus(stdout, st)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "writing through: %s\n", c.secrets.WriteProvider())
	res, err := runner.Reencrypt(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "secrets: reencrypt: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "scanned: %d\nreencrypted: %d\n", res.Scanned, res.Reencrypted)
	printSecretStatus(stdout, res.Status)
	return 0
}

// printSecretStatus prints the write provider and a line for each column, provider and key id.
func printSecretStatus(w io.Writer, st secretreencrypt.Status) {
	_, _ = fmt.Fprintf(w, "write provider: %s\n", st.WriteProvider)
	for _, k := range st.Counts {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\n", k.Column, k.Provider, k.KeyID, k.Count)
	}
}
