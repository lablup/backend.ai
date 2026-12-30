# Build context MUST be the repository root.  Starts FROM the shared
# backend.ai-base image (docker/backend.ai-base.dockerfile), which must be
# buildable at the same PKGVER — bake builds both (see docker-bake.hcl):
#   docker buildx bake backend_ai-client --set '*.platform=linux/amd64' --load

ARG PKGVER
FROM backend.ai-base:${PKGVER}

# `backend.ai ssh` and `backend.ai scp` run the OpenSSH client, which the slim base lacks.
RUN apt-get update \
    && apt-get install -y --no-install-recommends openssh-client \
    && rm -rf /var/lib/apt/lists/*
