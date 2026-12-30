#!/usr/bin/env bash
# Builds the entrypoint image of the Kubernetes runtime (deploy/entrypoint/Dockerfile) for one
# architecture: the static kernel entrypoint and ttyd in /entrypoint. It pushes nothing.
#
# Usage: build-entrypoint-image.sh <image> amd64|arm64
#
# Requires docker (or OrbStack) with BuildKit and go. Run from any directory.
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd "$script_dir/.." && pwd)

die() {
	echo "$*" >&2
	exit 1
}

[ "$#" -eq 2 ] || die "usage: $0 <image> amd64|arm64"
image=$1
arch=$2
[ "$arch" = amd64 ] || [ "$arch" = arm64 ] || die "the architecture must be amd64 or arm64: $arch"

# The build context holds the binary alone, so nothing else of the checkout can reach the image.
context=$(mktemp -d)
trap 'rm -rf "$context"' EXIT
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go -C "$repo_root" build -trimpath -o "$context/entrypoint" ./cmd/kernel-entrypoint
docker build -q --platform "linux/$arch" --provenance=false -t "$image" \
	-f "$repo_root/deploy/entrypoint/Dockerfile" "$context"
