#!/usr/bin/env bash
# Compiles the GraphQL documents of the WebUI against the Go API schema with
# the relay-compiler version the WebUI pins. It fails when a query, mutation or
# fragment of the WebUI does not validate against the schema.
#
# The WebUI is cloned shallowly at <ref> into a temporary directory. The
# default ref is `v2`, the WebUI branch that adapts to the Go API.
#
# The compiler runs in compile mode, not `--validate`: the generated files of
# the WebUI come from its own schema, so a field the backend added since makes
# them differ without breaking a query.
#
# Usage: check-webui-relay.sh [--ref <WebUI branch or tag>] [--repo <url>]
#        run from the repository root
# Example: check-webui-relay.sh --ref v2
set -euo pipefail

ref=v2
repo=https://github.com/lablup/backend.ai-webui.git
while [ "$#" -gt 0 ]; do
	case "$1" in
	--ref)
		ref=${2:?--ref needs a value}
		shift 2
		;;
	--repo)
		repo=${2:?--repo needs a value}
		shift 2
		;;
	*)
		echo "usage: $0 [--ref <ref>] [--repo <url>]" >&2
		exit 2
		;;
	esac
done

root=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if ! git clone --quiet --depth 1 --branch "$ref" "$repo" "$work/webui" 2>/dev/null; then
	echo "the WebUI ref '$ref' does not exist in $repo" >&2
	exit 1
fi
webui=$work/webui

go run ./tools/apischema relay-schema --root "$root" --out "$work/relay-schema.graphql"

version=$(sed -n 's/^  relay-compiler@\([0-9][0-9.]*\):.*/\1/p' "$webui/pnpm-lock.yaml" | head -n 1)
if [ -z "$version" ]; then
	echo "no relay-compiler version in pnpm-lock.yaml of the WebUI ref '$ref'" >&2
	exit 1
fi
npm install --prefix "$work/tool" --no-audit --no-fund --silent "relay-compiler@$version"

# relay-base.config.js of the WebUI reads data/schema.graphql.
cp "$work/relay-schema.graphql" "$webui/data/schema.graphql"
cd "$webui"
"$work/tool/node_modules/.bin/relay-compiler"
