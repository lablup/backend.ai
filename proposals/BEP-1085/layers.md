<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go Code Structure)
scope: interface placement, prohibited list, configuration, binaries and contract
depends-on: []
-->

# BEP-1085: Layers and Assembly

## Design

### interface placement and prohibited list

![interface placement and prohibited list](layers-interface.svg)

Assembly is done by the code of `app` and `assembly`.

| Rule | Content |
|---|---|
| Placement | Define a small interface in the package that uses it |
| Signature | Contain only domain types |
| Implementation | Return a concrete type |
| Timing | Do not define an interface before it is needed |
| Between entities | Entity packages do not import each other. When another entity is needed, define a small interface on the using side |
| Test substitute | Not in the package that defines the interface but in a package next to the implementation (`runtime/fake`) |

| Prohibited | Note |
|---|---|
| DI library | |
| `init()` registration | |
| Package-global service | |
| `common`, `util` packages | |
| A `testutil` that imports every package | Replaced by per-layer helpers |

### Configuration

![Configuration assembly](layers-config.svg)

Each binary assembles in the order Options → Complete → New. A layer package receives only its own Config.

| Step | Content |
|---|---|
| Options | Input values the binary received |
| Complete | Fill defaults, validate |
| New | Assemble the server from the validated configuration |

### Binaries and contract

![Binaries and contract](binaries.svg)

A binary is a pair of `cmd/<binary>` and `internal/<binary>/app`, and the request and report types between components are in `internal/contract/<contract>/`. Components import only contract, and depguard checks it.

| Binary | Role |
|---|---|
| Manager api | Operation API, report receipt, ext_authz (BEP-1084) |
| worker | sokovan, reconcilers. A binary separate from the api |
| agent gateway | One per bare-metal site |
| cluster gateway | One per Kubernetes cluster, stateless |
| node agent | One per bare-metal node |
| kernel entrypoint | Resident in every kernel |
