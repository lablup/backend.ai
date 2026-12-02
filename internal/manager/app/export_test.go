package app

import (
	"context"
	"io"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, getenv, stderr)
}
