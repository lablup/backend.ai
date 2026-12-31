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
//     through Options.AddressWriter (`worker/appwrite`), outside a transaction, and records the
//     state the cluster gives: applied, failed, or pending while it has not answered. A frontend
//     with no ingress gateway or domain is failed; one of authenticated use is not written until
//     the ext_authz settings of its ingress gateway are applied. A previous address of
//     authenticated use without those settings leaves the frontend pending with nothing written.
//     The record of an applied frontend gives up the name and port of its previous address. An
//     address whose values changed during the write is written again. A request that fails is
//     tried again after the backoff, a failed frontend when it is pending again, and one that is
//     held or not answered for when it is pended or after the recheck time of the store. It runs
//     only when Options has AddressWriter.
//   - auto_scale runs only when the store has a metric source.
package deploymentmachine
