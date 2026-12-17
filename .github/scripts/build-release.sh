#!/usr/bin/env bash
# Builds every `main` package under `cmd/` for linux amd64 and arm64 into <out-dir>.
# VERSION and COMMIT become the constants of `internal/domain/buildinfo/release.go`, which `go build
# -overlay` replaces for the build (a package variable set by `-ldflags -X` is not allowed).
# An empty VERSION builds a development build (version `devel`).
# Usage: VERSION=<tag> COMMIT=<sha> build-release.sh <out-dir>
set -euo pipefail

out="${1:?usage: build-release.sh <out-dir>}"
version="${VERSION:-}"
commit="${COMMIT:-$(git rev-parse HEAD)}"

case "$version$commit" in
  *[!A-Za-z0-9._+-]*)
    echo "VERSION and COMMIT take only letters, digits and . _ + -" >&2
    exit 1
    ;;
esac

packages="$(go list -f '{{if eq .Name "main"}}{{.ImportPath}}{{end}}' ./cmd/... | sed '/^$/d')"
if [ -z "$packages" ]; then
  echo "no main package under cmd/; nothing to build"
  exit 0
fi

mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cat > "$work/release.go" <<EOF
package buildinfo

const (
	releaseVersion = "$version"
	releaseCommit  = "$commit"
)
EOF
target="$(go list -f '{{.Dir}}' ./internal/domain/buildinfo)/release.go"
case "$target$work" in
  *[\"\\]*)
    echo "the path of release.go or the work directory has a quote or a backslash" >&2
    exit 1
    ;;
esac
printf '{"Replace": {"%s": "%s"}}\n' "$target" "$work/release.go" > "$work/overlay.json"

for pkg in $packages; do
  name="$(basename "$pkg")"
  for arch in amd64 arm64; do
    echo "build $name linux/$arch"
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
      -overlay "$work/overlay.json" -ldflags "-s -w" \
      -o "$out/$name-linux-$arch" "$pkg"
    if [ "$name" = manager ] && ! grep -aqF -- "${version:-devel}" "$out/$name-linux-$arch"; then
      echo "the version is not in $out/$name-linux-$arch" >&2
      exit 1
    fi
  done
done
