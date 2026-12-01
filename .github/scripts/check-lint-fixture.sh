#!/usr/bin/env bash
# Fails when the depguard layer rules of .golangci.yml do not reject exactly the
# imports the fixture marks.
#
# The fixture tree internal/lintfixture/testdata/overlay/ is laid out like the
# module (cmd/..., internal/...). It is copied, with go.mod, go.sum and
# .golangci.yml, into a temporary module of the same path, where golangci-lint
# runs. A line marked `// want:depguard` must be reported by depguard; an
# unmarked import must not be reported by any linter.
#
# Usage: check-lint-fixture.sh
set -euo pipefail

root=$(git rev-parse --show-toplevel)
fixture="$root/internal/lintfixture/testdata/overlay"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

cp "$root/go.mod" "$root/go.sum" "$root/.golangci.yml" "$work/"
cp -R "$fixture/." "$work/"
# github.com/google/uuid is not a dependency yet; the domain rule allows it.
cp -R "$root/internal/lintfixture/testdata/uuid" "$work/uuid-stub"
go -C "$work" mod edit -require=github.com/google/uuid@v0.0.0 -replace=github.com/google/uuid=./uuid-stub
go -C "$work" mod tidy

# golangci-lint exits 1 when it reports an issue, which is the expected result.
status=0
(cd "$work" && go tool golangci-lint run ./...) >"$work/lint.out" 2>&1 || status=$?

if [ "$status" -ne 1 ]; then
	echo "golangci-lint exited with $status; the fixture must fail the lint with exit 1" >&2
	cat "$work/lint.out" >&2
	exit 1
fi

want=$(cd "$fixture" && grep -rn --include='*.go' '// want:depguard' . | sed -E 's|^\./||; s|^([^:]+:[0-9]+):.*|\1|' | sort -u)
got=$( (grep -E '^[^ ]+\.go:[0-9]+:[0-9]+: .*\(depguard\)' "$work/lint.out" || true) | sed -E 's|^([^:]+:[0-9]+):.*|\1|' | sort -u)
other=$(grep -E '^[^ ]+\.go:[0-9]+:[0-9]+: ' "$work/lint.out" | grep -v '(depguard)' || true)

fail=0
if [ "$want" != "$got" ]; then
	echo "depguard reports differ from the fixture marks (< expected, > reported):" >&2
	diff <(echo "$want") <(echo "$got") >&2 || true
	fail=1
fi
if [ -n "$other" ]; then
	echo "the fixture raises other lint issues:" >&2
	echo "$other" >&2
	fail=1
fi
if [ "$fail" -ne 0 ]; then
	echo "--- golangci-lint output ---" >&2
	cat "$work/lint.out" >&2
	exit 1
fi
echo "lint fixture: $(echo "$want" | wc -l | tr -d ' ') expected depguard reports, no others"
