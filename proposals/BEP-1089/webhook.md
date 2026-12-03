<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Gateway and Node Agent Contract)
scope: reports of the two gateways arriving over the tunnel, Envoy configuration file replacement
depends-on: [requests.md]
-->

# BEP-1089: Reports and Envoy configuration

## Design

### Report path

![Report path](reports.svg)

The node agent sends kernel transitions, image pull progress, app start results and lists to the agent gateway over the WebSocket, the agent gateway and the cluster gateway (watch results of managed-label objects) send reports over the tunnel they opened to the api first, and the api replica that holds that connection receives them. The worker does not receive reports; it reads the values the api recorded in the observation table, using NOTIFY and periodic checks. A transition report follows the unified transition event fields of BEP-1061 (kernel id, from, to, reason, result, error).

| Item | Rule |
|---|---|
| Receiving | The Manager api replica that holds the gateway tunnel receives the report and records it in the observation table (BEP-1087) |
| Reporter | The agent gateway and the cluster gateway. The api checks that the reporting gateway is responsible for that node or cluster, and drops reports of a connection whose generation is not current (the requests and connections, and registration and authentication documents) |
| Idempotency | `observed_at` comparison and a conditional update apply the same report once even if it arrives several times |
| Delivery failure | The agent gateway holds reports while the tunnel is down and resends them. The cluster gateway has no state, so recovery is the list comparison of the worker |
| State | A report carries facts only, and the worker decides state transitions |

### Envoy configuration file replacement

![Envoy configuration file replacement](envoy.svg)

A bare-metal site runs one Envoy process, and the agent gateway writes the configuration file (file xDS) to a temporary file and replaces it atomically by rename. Envoy detects the file change and applies it, and a rejected update keeps the last good configuration, so the gateway checks whether it was applied through Envoy stats, and route content and ext_authz are defined by BEP-1092.

| Item | Rule |
|---|---|
| Input | The route set and version (route set delivery in the requests and connections document) |
| Replacement | Temporary file, then rename |
| Apply check | Envoy stats, there is no ACK |

Rejected: Envoy Gateway standalone, whose official documentation marks it experimental and advises against production use.
