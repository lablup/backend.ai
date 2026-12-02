#!/usr/bin/env bash
# Compiles the WebUI's GraphQL documents against a schema with the
# relay-compiler version the WebUI pins. It fails when a query, mutation or
# fragment of the WebUI does not validate against the schema.
#
# The compiler runs in compile mode, not `--validate`: the WebUI's generated
# files come from its own schema, so a field the backend added since makes
# them differ without breaking a query. The generated files are rewritten in
# the given WebUI directory.
#
# Usage: check-relay-compile.sh <webui checkout> <schema file>
# Example: check-relay-compile.sh webui /tmp/relay.graphql
set -euo pipefail

if [ "$#" -ne 2 ]; then
	echo "usage: $0 <webui checkout> <schema file>" >&2
	exit 2
fi
webui=$1
schema=$2

version=$(sed -n 's/^  relay-compiler@\([0-9][0-9.]*\):.*/\1/p' "$webui/pnpm-lock.yaml" | head -n 1)
if [ -z "$version" ]; then
	echo "no relay-compiler version in $webui/pnpm-lock.yaml" >&2
	exit 1
fi

tool=$(mktemp -d)
trap 'rm -rf "$tool"' EXIT
npm install --prefix "$tool" --no-audit --no-fund --silent "relay-compiler@$version"

# relay-base.config.js of the WebUI reads data/schema.graphql.
cp "$schema" "$webui/data/schema.graphql"
cd "$webui"
"$tool/node_modules/.bin/relay-compiler"
