#! /bin/bash

# IMPORTANT: this must be executed at the respository root.

set -euo pipefail
IMG="backendai-krunner-extractor:latest"
OUT_DIR="src/ai/backend/runner"
for ARCH in x86_64 aarch64; do
  case "$ARCH" in
    x86_64) PLATFORM="linux/amd64" ;;
    aarch64) PLATFORM="linux/arm64" ;;
  esac
  docker buildx build --platform "$PLATFORM" --provenance=false --sbom=false \
    -f docker/krunner-extractor.dockerfile -t "$IMG" --output "type=docker,dest=-" docker \
    | xz > "$OUT_DIR/krunner-extractor.img.$ARCH.tar.xz"
done
ARCHIVE="$OUT_DIR/krunner-extractor.img.x86_64.tar.xz"
CONFIG_BLOB=$(tar -xJOf "$ARCHIVE" manifest.json | jq -r '.[0].Config')
tar -xJOf "$ARCHIVE" "$CONFIG_BLOB" | jq -r '.config.Labels."ai.backend.version"' \
  > "$OUT_DIR/krunner-extractor.version.txt"
