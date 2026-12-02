// Command apischema splits the legacy API schema snapshots into per-entity and
// per-tag files, checks that the schema sources and the legacy files together
// are valid, and compares them with the snapshots for breaking changes.
//
// Usage, from the repository root:
//
//	go run ./tools/apischema split [--root <dir>]
//	go run ./tools/apischema check [--root <dir>]
//	go run ./tools/apischema compat [--root <dir>]
//	go run ./tools/apischema relay-schema --out <file> [--root <dir>]
//	go run ./tools/apischema merge [--root <dir>]
//	go run ./tools/apischema bundle --tag <tag> --out <file> [--src <dir>] [--root <dir>]
//
// The rules and the file layout are in api/AGENTS.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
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
		return fmt.Errorf("usage: apischema split|check|compat|relay-schema|bundle|merge")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	root := fs.String("root", ".", "repository root")
	out := fs.String("out", "", "relay-schema, bundle: the file to write")
	tag := fs.String("tag", "", "bundle: the tag, the file <src>/<tag>.yaml")
	src := fs.String("src", "", "bundle: the directory of the tag file (default <root>/api/openapi)")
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
	case "merge":
		return merge(*root)
	case "compat":
		return compat(*root)
	case "relay-schema":
		if *out == "" {
			return fmt.Errorf("relay-schema needs --out <file>")
		}
		return relaySchema(*root, *out)
	case "bundle":
		if *out == "" || *tag == "" {
			return fmt.Errorf("bundle needs --tag <tag> and --out <file>")
		}
		dir := *src
		if dir == "" {
			dir = filepath.Join(*root, restNewDir)
		}
		return restBundle(*root, dir, *tag, *out)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// check validates the schemas merged from the new sources and the legacy files.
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
		fmt.Println("apischema: the merged schemas are valid")
		return nil
	}
	return fmt.Errorf("%d problems in the merged schemas\n%s", len(diffs), strings.Join(diffs, "\n"))
}
