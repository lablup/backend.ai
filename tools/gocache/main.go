// Command gocache deletes the entries of a Go build cache that a run did not use.
//
// Usage, from the repository root:
//
//	go run ./tools/gocache prune <cache-dir> --marker <file> [--min-kept-percent <n>] [--dry-run]
//
// An action entry (`<id>-a`) newer than the marker was used or written by the run. The output
// (`<output id>-d`, a file or, for an executable, a directory) it names stays with it. Every other
// action entry and output is deleted, unless the kept entries are less than --min-kept-percent of
// all of them: a run that ended early used few entries, and nothing is deleted. Files that are not entries (`trim.txt`, `README`) stay.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gocache:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	if len(args) < 1 || args[0] != "prune" {
		return fmt.Errorf("usage: gocache prune <cache-dir> --marker <file> [--min-kept-percent <n>] [--dry-run]")
	}
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	marker := fs.String("marker", "", "file whose modification time separates the unused entries")
	dryRun := fs.Bool("dry-run", false, "list what would be deleted; delete nothing")
	minKept := fs.Int("min-kept-percent", 0, "delete nothing when fewer action entries than this percent are kept")
	// The cache directory comes first: flags after it are still parsed.
	if len(args) < 2 {
		return fmt.Errorf("usage: gocache prune <cache-dir> --marker <file> [--min-kept-percent <n>] [--dry-run]")
	}
	dir := args[1]
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if *minKept < 0 || *minKept > 100 {
		return fmt.Errorf("--min-kept-percent is between 0 and 100")
	}
	if *marker == "" {
		return fmt.Errorf("prune needs --marker")
	}
	info, err := os.Stat(*marker)
	if err != nil {
		return err
	}
	res, err := prune(dir, pruneOptions{marker: info.ModTime(), minKeptPercent: *minKept, dryRun: *dryRun}, stdout)
	if err != nil {
		return err
	}
	if res.skipped {
		_, err = fmt.Fprintf(stdout, "kept %d of %d action entries, less than %d percent: deleted nothing\n",
			res.kept, res.total, *minKept)
		return err
	}
	verb := "deleted"
	if *dryRun {
		verb = "would delete"
	}
	_, err = fmt.Fprintf(stdout, "kept %d action entries, %s %d action entries and %d outputs (%d bytes)\n",
		res.kept, verb, res.removedActions, res.removedOutputs, res.removedBytes)
	return err
}
