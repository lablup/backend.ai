package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/usertoken"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	usertokenstore "github.com/lablup/backend.ai/internal/store/api/usertoken"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// TokenCommand is the first argument of the admin command of the user tokens.
const TokenCommand = "token"

// TokenMain runs `manager token issue` for cmd/manager and returns the exit code. args follow the
// word token.
func TokenMain(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runToken(ctx, args, tokenProcess{getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr, now: time.Now})
}

// tokenUsage is printed for a missing or an unknown subcommand of `manager token`.
const tokenUsage = "usage: manager token issue --user <email> --name <name> [--expires <duration>] [flags]"

// tokenProcess is what runToken takes from the operating system.
type tokenProcess struct {
	getenv         func(string) string
	stdout, stderr io.Writer
	now            func() time.Time
}

// runToken runs `manager token issue` and returns the exit code. It runs outside the server on the
// same flags: it issues a personal token to the user with the email, valid for --expires
// (--expires defaults to 90d, at most 365 days; a number of days is written `90d`), and prints the plain
// token alone on stdout. The token is shown this once: the database holds its hash only. The
// pass has no acting user, so it asks no gate and writes no audit entry.
func runToken(ctx context.Context, args []string, p tokenProcess) int {
	stdout, stderr := p.stdout, p.stderr
	if len(args) == 0 || args[0] != "issue" {
		_, _ = fmt.Fprintln(stderr, tokenUsage)
		return 2
	}
	var user, name, expires string
	parsed, err := parseOptionsWith(args[1:], p.getenv, stderr, commandFlags{usage: tokenUsage, extra: func(fs *flag.FlagSet) {
		fs.StringVar(&user, "user", "", "email of the user the token is issued to")
		fs.StringVar(&name, "name", "", "name of the token, 1 to 64 characters")
		fs.StringVar(&expires, "expires", defaultTokenExpires, "time the token stays valid, such as 720h or 90d (at most 365d)")
	}})
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "token: invalid options: %v\n", err)
		return 2
	}
	if len(parsed.rest) > 0 {
		_, _ = fmt.Fprintf(stderr, "token: unexpected arguments %q\n%s\n", parsed.rest, tokenUsage)
		return 2
	}
	if user == "" || name == "" {
		_, _ = fmt.Fprintf(stderr, "token: --user and --name are required\n%s\n", tokenUsage)
		return 2
	}
	lifetime, err := parseLifetime(expires)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "token: invalid --expires: %v\n", err)
		return 2
	}
	in := usertoken.IssueInput{Email: user, Name: name, Kind: usertoken.KindPersonal, Lifetime: lifetime}
	if err := in.Validate(); err != nil {
		_, _ = fmt.Fprintf(stderr, "token: %v\n", err)
		return 2
	}
	c, err := parsed.options.Complete()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "token: invalid options: %v\n", err)
		return 2
	}
	pools, err := db.OpenPools(ctx, c.postgres)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "token: %v\n", err)
		return 1
	}
	defer pools.Close()
	store, err := newTokenStore(ctx, pools)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "token: %v\n", err)
		return 1
	}
	issued, err := store.Issue(ctx, in, p.now())
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "token: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "issued token %s to %s, expires at %s\n", issued.Token.ID, user, issued.Token.ExpiresAt.Format(time.RFC3339))
	_, _ = fmt.Fprintln(stdout, issued.Plain)
	return 0
}

// defaultTokenExpires is the default of --expires.
const defaultTokenExpires = "90d"

const hoursPerDay = 24

// maxTokenDays is the days of usertoken.MaxLifetime.
const maxTokenDays = int(usertoken.MaxLifetime / (hoursPerDay * time.Hour))

// parseLifetime reads the value of --expires: `<n>d` is n days, and anything else is a Go
// duration. The days are checked against the limit before they are multiplied.
func parseLifetime(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%q is not a number of days", s)
		}
		if n > maxTokenDays {
			return 0, fmt.Errorf("%d days are over the limit of %d days", n, maxTokenDays)
		}
		return time.Duration(n) * hoursPerDay * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	return d, nil
}

// newTokenStore builds the user token store the way the server does.
func newTokenStore(ctx context.Context, pools *db.Pools) (*usertokenstore.Store, error) {
	singletons, err := rbacstore.LoadSingletons(ctx, pools.Primary())
	if err != nil {
		return nil, fmt.Errorf("load the global singletons: %w", err)
	}
	recorder, err := newAuditRecorder()
	if err != nil {
		return nil, err
	}
	return usertokenstore.New(usertokenstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
	})
}
