// Package ingressaddress reads the ingress frontends of deployments for the rule of their public
// address, and what the frontend of a deployment or a session is written to its cluster from
// (BEP-1092). The API server and the
// worker both call it; it opens no transaction and decides no permission.
//
// It imports no entity package of internal/domain: the caller gives the rows to the rule.
package ingressaddress
