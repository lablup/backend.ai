// Package releasedfrontendjob closes the addresses of the releasing ingress frontends
// (BEP-1092), whatever their sessions and deployments are: it deletes the routes of each and then
// its row, which gives up its name and port.
//
//   - A frontend is taken Options.Grace after it became releasing, so that a write of its route
//     that was read before the release ends first.
//   - A frontend whose routes could not be deleted stays and is tried again in a later pass, for as
//     long as its execution environment does not answer. After a request that timed out, the other
//     frontends of that environment wait for the next pass.
//   - A release is never undone, so a pass that is repeated or runs beside another one deletes
//     the same routes, and an absent one is success.
//   - Then it deletes the app Service of each replica group that ended, once no route can send
//     to it, and records the result. A group never goes back from terminating.
//   - Then it deletes the app Service of each session finished for Options.Grace with no frontend
//     left, and then its registration. A finished session never runs again. A failed one is tried
//     again in a later pass, behind the ones not tried.
package releasedfrontendjob
