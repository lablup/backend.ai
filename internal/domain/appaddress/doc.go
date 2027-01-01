// Package appaddress is the address of an app as it is written to a cluster (BEP-1092), shared by
// the runtime that writes it and the execution environment that asks for it.
//
// One ingress frontend (bai) is one HTTPRoute (k8s), and one replica group (bai) is one Service
// (k8s) that every frontend of the deployment uses: it has one port for each ingress backend. A
// Service selects the Pods of its replica group that receive requests, so the HTTPRoute holds only
// the ratio of the groups.
//
// The frontends of a session share one Service that has one port for each backend and selects the
// Pod of its main kernel, and each HTTPRoute sends every request to it.
//
// A frontend that moves to another name, port or group has a second HTTPRoute for its previous
// address until the new one is applied.
//
// The objects are written apart: an Endpoint is the Service of a session or of a replica group, and
// a Route is the HTTPRoute that sends to endpoints by weight. Address.Endpoints and Address.Route
// are those of an Address.
package appaddress
