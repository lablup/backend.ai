# App Proxy Traefik Go Plugin

Tracks circuit and session access times and WebSocket activity through the
app proxy worker's Unix socket API. On inference circuits it also asks the worker
whether the request's token is revoked, and answers 401 if so. Authentication remains in the
[Rust/WASM plugin](https://github.com/lablup/backend.ai-appproxy-worker-traefik).
Both plugins are required for the app proxy's
Traefik HTTP routing.

## Development

Run from this directory:

```sh
gofmt -w plugin.go
go vet ./...
go test ./...
```

## Integration

- The app proxy coordinator generates the `id`, `sessionids`, `lastusedmarkerpath`, `contentencoding`, and `checktokenrevocation` settings.
- Traefik loads the source from `plugins-local/src/backend.ai/appproxy-traefik-plugin-go/`.
- This source import does not change CI, packaging, or deployment configuration.

See the [Traefik integration guide](../../docs/app-proxy/traefik-integration.md).
