// Package deploymentmachine is the Machine of the deployment. It runs the operations of
// `store/worker/deployment` through Store and decides the result of each row from the facts
// they return.
//
// Steps, in priority order within each (From, Desired), a force first:
//
//   - begin_deploying from pending and from ready, finish_deploying, begin_rolling_back
//     (timeout), finish_rolling_back.
//   - begin_terminating from pending, deploying, rolling_back and ready; finish_terminating
//     once every replica group ended.
//   - force from every state but terminated: groups, replicas and sessions end in the same
//     transaction.
//
// Actions:
//
//   - prepare_target gives the target revision its replica group, shift_traffic moves the
//     traffic of blue_green and canary, rollback_traffic gives it back (deploying and
//     rolling_back).
//   - write_address (ready, deploying and rolling_back) writes each pending ingress frontend
//     through Addresses, outside a transaction, and records the state the cluster gives: applied,
//     failed, or pending while it has not answered. A frontend with no ingress gateway or domain is
//     failed; one of authenticated use is not written until the ext_authz settings of its
//     ingress gateway are applied. The previous address of a frontend that was applied is written to
//     a route of its own before the new one, with the ratio of now; one of authenticated use without
//     those settings leaves the frontend pending with nothing written. While the new one cannot be written the route of the frontend takes it
//     too. It is deleted once the new one is applied, and the record then gives up its name and
//     port. An address whose values changed during the write is written again. A
//     request that fails is tried again after the backoff, a failed frontend when it is pending
//     again, and one that is held or not answered for when it is pended or after the recheck time
//     of the store. A written route the cluster has not answered for is first read again in the
//     same Apply, after waits that double (Options.AddressRereadAfter and AddressRereadFor). It
//     runs only when Options has Addresses.
//   - auto_scale runs only when the store has a metric source.
package deploymentmachine
