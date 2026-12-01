// Command apischema splits the API schema snapshots into the per-entity and
// per-tag source files and checks that the split files still merge into the
// snapshots.
//
// Usage, from the repository root:
//
//	go run ./tools/apischema split [--root <dir>]
//	go run ./tools/apischema check [--root <dir>]
//
// The rules and the file layout are in api/AGENTS.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "apischema:", err)
	os.Exit(1)
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: apischema split|check")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	root := fs.String("root", ".", "repository root")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "split":
		if err := gqlSplit(*root); err != nil {
			return fmt.Errorf("graphql: %w", err)
		}
		if err := restSplit(*root); err != nil {
			return fmt.Errorf("openapi: %w", err)
		}
		return nil
	case "check":
		return check(*root)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// check merges the split files and compares them with the snapshots.
func check(root string) error {
	gql, err := gqlCheck(root)
	if err != nil {
		return fmt.Errorf("graphql: %w", err)
	}
	rest, err := restCheck(root)
	if err != nil {
		return fmt.Errorf("openapi: %w", err)
	}
	diffs := append(gql, rest...)
	if len(diffs) == 0 {
		fmt.Println("apischema: the split files match the snapshots")
		return nil
	}
	return fmt.Errorf("%d differences between the split files and the snapshots\n%s", len(diffs), strings.Join(diffs, "\n"))
}
