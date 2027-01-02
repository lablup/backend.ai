// Package appwrite writes the planned addresses of apps (BEP-1092) through the runtime, for the
// Machines that write ingress frontends. worker/app builds it and gives it to them as
// appaddress.Writer. It reads no database: the Machine reads the plan and records the result.
//
// The previous address of a frontend is written to a route of its own before the new one, with the
// ratio of now; one the plan leaves out stays unwritten. While the new one cannot be written the
// route of the frontend takes it too. It is deleted once the new one is applied. A written route
// the cluster has not answered for is read again within the write, after waits that double
// (Options.RereadAfter and RereadFor). An environment whose request timed out is not asked again in
// the same batch, and one that did not answer for a route in the time of the rereads has its next
// routes read once.
//
// An address the checks refuse leaves no endpoint. In an environment that is not synced the objects
// are written and the write is Deferred: the recorded state, reason and times stay, and it is
// written again at the next wake-up or poll.
package appwrite
