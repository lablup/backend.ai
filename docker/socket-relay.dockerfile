FROM alpine:3.24

RUN apk upgrade --no-cache && apk add --no-cache socat  # 1.8.1.3

ENTRYPOINT ["/usr/bin/socat"]

LABEL ai.backend.system=1 \
      ai.backend.version=3
