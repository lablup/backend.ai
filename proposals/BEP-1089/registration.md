<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Gateway and Node Agent Contract)
scope: authentication paths between components, join token and component token, identity verification, Kubernetes cluster installation
depends-on: [requests.md, webhook.md]
-->

# BEP-1089: Registration and authentication

## Design

### Authentication paths and identity verification

![Authentication paths between components](auth-paths.svg)

In the first release, connections between components authenticate with a component token over TLS (server certificate only). No L7 load balancer that terminates TLS sits in between, and L4 TCP passthrough is used.

| Path | Authentication |
|---|---|
| Tunnel connection from gateway to api and reports over the tunnel, Prometheus and Prometheus agent → api for the list of scrape targets (BEP-1097) | Component token |
| worker → api (tunnel request relay) | Internal HTTP inside the Manager network |
| worker → Storage Proxy, report from Storage Proxy → api | Component token (details in a v2 Storage Proxy BEP to be added later) |
| ext_authz from Envoy → api | The component token is sent as a request header |
| node agent → agent gateway | Component token, over the connection the node agent opened first. The agent gateway asks the api to verify the token over the tunnel |
| External webhook | Body HMAC (BEP-1088) |
| kernel entrypoint | BEP-1090 |

| Identity | Rule |
|---|---|
| Component id | The row id of the component token is matched with the registration row in the Manager DB (which site, which gateway of a cluster, node agent) |
| Report check | The api checks that the reporting gateway is responsible for that node or cluster |
| Revocation | Delete the registration row |
| Site Envoy | The agent gateway obtains a separate component token for Envoy over the tunnel and puts it in the Envoy configuration |
| Envoy Gateway of a cluster | The cluster gateway obtains a separate component token for Envoy over the tunnel and puts it in the ext_authz configuration of the Envoy Gateway |
| Storage Proxy | Covered by a v2 Storage Proxy BEP to be added later |

### Join token and component token

![Issuance of the join token and component token](join.svg)

On the first connection with a join token, the component verifies the api server by the fingerprint in the token (the same way as kubeadm, k3s and Teleport), and the api creates a registration row and issues a component token. Later connections authenticate with the component token over TLS. No private CA is used.

| Item | Rule |
|---|---|
| Join token | Short lifetime, limited number of registrations, includes the fingerprint of the api server certificate |
| First connection | Verify the api server by the fingerprint in the token, then send the registration request, and the api creates the registration row |
| Component token | `<row id>.<secret part>`, a hash in the DB |
| node agent registration | When the node agent connects to the agent gateway with the site join token, the agent gateway asks the api to register it over the tunnel, and the api issues the node registration row and the component token |
| Later | mTLS and a private CA (root and intermediate CA, the intermediate CA key kept on the internal side or in a KMS, not in the api, customer PKI), and alignment with the license server (identity per installation, intermediate CA signing). Only the credentials change on top of the registration row |

### Kubernetes cluster installation

![Kubernetes cluster installation](cluster-install.svg)

One chart (namespace, ServiceAccount, namespace-scoped RBAC, cluster gateway) is installed in the customer cluster and a join token is registered. Cluster credentials exist only as a ServiceAccount inside the cluster, and the cluster that runs the Manager is registered the same way. Remote clusters are supported from the first release, and app access places an Envoy Gateway in every registered cluster (BEP-1092).

| Item | Content |
|---|---|
| Installed by the chart | namespace, ServiceAccount, namespace-scoped RBAC, cluster gateway. With the metrics Collector on, the cluster-wide permissions to read `nodes/metrics` and watch pods and nodes (BEP-1097) |
| Registration | Register the join token |
| Must exist beforehand | Envoy Gateway, DRA driver (device plugin if absent), storage for vfolders |
