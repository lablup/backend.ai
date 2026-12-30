// Package gatewayauthjob is the periodic job of the worker that keeps the ext_authz settings of
// the Gateways of the authenticated ingress gateways (BEP-1092). It runs on the server that holds the
// lease Name, every Options.Interval.
//
// For each authenticated ingress gateway with a Gateway, a pass observes the settings and then:
//
//   - With no token the api takes, or with applied settings whose token is older than
//     Options.RotateAfter, issues a new token and writes the settings.
//   - When the cluster has other settings than the wanted ones, or the token of another hash than
//     the recorded one, saves them as not applied and writes them again, with the token it has in
//     memory or, without one, with a new one.
//   - When the settings are written and not accepted, saves them as not applied and writes and
//     issues nothing.
//   - When the settings cannot be observed, changes nothing. An environment the worker cannot use
//     is the same for applied settings; for others the reason is saved.
//
// The hash of a new token is saved before the cluster is written, and the settings are saved as
// applied only when the cluster sets the token of that hash. The text of a token is only in
// memory, so a restart keeps the settings that are written and issues a new token when it has to
// write them again.
//
// A public ingress gateway gets no settings. The settings of a Gateway no authenticated ingress gateway has used
// for Options.Grace are deleted, unless a route other than those of the public group that uses
// the Gateway now may still send through it. The old tokens are deleted Options.Grace after the
// new one is applied.
//
// A failure of one ingress gateway or Gateway does not stop the pass; the next pass tries it again. After
// a request that runs out of Options.CallTimeout, the pass leaves the other Gateways of that
// execution environment for the next one.
//
// The job does not import the store or the database driver: it defines the interface of its
// store, and it implements the methods of a routine.
package gatewayauthjob
