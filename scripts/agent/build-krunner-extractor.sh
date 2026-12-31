#! /bin/bash

# IMPORTANT: this must be executed at the respository root.

set -euo pipefail
# Keep this the same as KRUNNER_EXTRACTOR_IMAGE in src/ai/backend/agent/utils.py.
IMG="backendai-krunner-extractor:v2"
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
