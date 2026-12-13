<!-- context-for-ai
type: detail-doc
parent: BEP-1088 (v2 Extension Points)
scope: isolation, invocation, deployment and versioning of the four mechanisms
depends-on: []
-->

# BEP-1088: Contracts per mechanism

## Design

### Isolation and invocation per mechanism

![Contracts per mechanism](ext-mechanisms.svg)

The four mechanisms implement the same Go interface, and the host calls only the interface without knowing the mechanism. The host-side adapters of go-plugin and WASM convert an interface call into an RPC or a WASM call.

| Mechanism | Isolation and invocation | Access to host capabilities |
|---|---|---|
| Built-in Go | Same process, function call. No isolation | The process permissions as they are |
| go-plugin | Subprocess, local gRPC. A panic does not kill the host | The process accesses devices, files and the network with its own permissions |
| Webhook | Separate service, HTTP request. The call policy follows the webhook policy document | Only the information in the request body |
| WASM (pilot) | Sandbox in the same process (wazero). Only the functions the host allows are called | Exposed only as host functions, no device or file access |

Rejected alternative: the Go `plugin` package (.so), which fails at run time unless the toolchain, build tags and dependency sources match the host's, and cannot be unloaded.

### Deployment and versioning

![Plugin deployment and versioning](ext-ship.svg)

go-plugin loads the binary in `dir` using the `sha256` in the configuration, and Kubernetes includes it in the image or runs it as a sidecar. When the version does not match, the plugin is not loaded and the host startup stops. A plugin passes its name and the JSON Schemas of `settings` and `secret` when loaded, and the host enters them in the BEP-1096 registry.

| Mechanism | Deployment | Version |
|---|---|---|
| Built-in Go | Included in the host binary | Go module version, an interface change is a compile error |
| go-plugin | Place the binary on the node, verify the checksum, receive the JSON Schema over RPC after the handshake | Protocol number in the handshake, raised when the interface breaks |
| Webhook | Deploy the service, set the URL and TLS | `apiVersion` in the request body |
| WASM (pilot) | Place the `.wasm` file and the manifest (name, extension point, ABI version, JSON Schema) in `dir` | ABI version in the manifest |

## References

- HashiCorp go-plugin: protocol number and checksum verification
- Go `plugin`, wazero, Extism, proxy-wasm, OPA WASM: basis of the mechanism comparison
