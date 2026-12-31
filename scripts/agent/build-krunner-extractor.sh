#! /bin/bash

# IMPORTANT: this must be executed at the respository root.

set -euo pipefail
# The agent looks the image up by this tag. Raise it there before rebuilding a changed image.
IMG=$(sed -n 's/^KRUNNER_EXTRACTOR_IMAGE: Final = "\(.*\)"$/\1/p' src/ai/backend/agent/utils.py)
OUT_DIR="src/ai/backend/runner"
for ARCH in x86_64 aarch64; do
  case "$ARCH" in
    x86_64) PLATFORM="linux/amd64" ;;
    aarch64) PLATFORM="linux/arm64" ;;
  esac
  docker buildx build --platform "$PLATFORM" --provenance=false --sbom=false \
    -f docker/krunner-extractor.dockerfile -t "${IMG:?}" --output "type=docker,dest=-" docker \
    | xz > "$OUT_DIR/krunner-extractor.img.$ARCH.tar.xz"
done
