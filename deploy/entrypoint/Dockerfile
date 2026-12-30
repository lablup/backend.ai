# The entrypoint image of the Kubernetes runtime (Options.EntrypointImage): its initContainer copies
# /entrypoint with `cp` into the kernel. Built by scripts/build-entrypoint-image.sh, whose build
# context holds the static kernel entrypoint.

# ttyd is the static binary of the official release. The checksums are of this version, the ones of
# its SHA256SUMS: change them together.
FROM scratch AS ttyd-amd64
ADD --checksum=sha256:8a217c968aba172e0dbf3f34447218dc015bc4d5e59bf51db2f2cd12b7be4f55 \
    https://github.com/tsl0922/ttyd/releases/download/1.7.7/ttyd.x86_64 /ttyd

FROM scratch AS ttyd-arm64
ADD --checksum=sha256:b38acadd89d1d396a0f5649aa52c539edbad07f4bc7348b27b4f4b7219dd4165 \
    https://github.com/tsl0922/ttyd/releases/download/1.7.7/ttyd.aarch64 /ttyd

FROM ttyd-${TARGETARCH} AS ttyd

# busybox:1.37-musl
FROM busybox@sha256:ab3c17bffe320906cb217e1ef8d840a2c188a4a133b53216f6f10acb6360981d
COPY --chmod=0755 entrypoint /entrypoint/entrypoint
COPY --from=ttyd --chmod=0755 /ttyd /entrypoint/ttyd
