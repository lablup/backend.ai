FROM alpine:3.24

RUN apk upgrade --no-cache && apk add --no-cache xz

# Raise the version whenever the image changes, so that agents replace the installed one.
LABEL ai.backend.version=1

# vim: ft=dockerfile
