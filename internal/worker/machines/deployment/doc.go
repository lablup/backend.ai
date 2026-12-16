// Package deploymentmachine is the Machine of the deployment. It runs the operations of
// `store/worker/deployment` through Store and decides the result of each row from the facts
// they return.
//
// Steps, in priority order within each (From, Desired), a force first:
//
//   - begin_deploying from pending and from ready, finish_deploying, begin_rolling_back
//     (timeout), finish_rolling_back.
//   - begin_terminating from pending, deploying, rolling_back and ready; finish_terminating
//     once every replica group ended and the route is removed.
//   - force from every state but terminated: groups, replicas and sessions end in the same
//     transaction.
//
// Actions:
//
//   - prepare_target gives the target revision its replica group, shift_traffic moves the
//     traffic of blue_green and canary, rollback_traffic gives it back (deploying and
//     rolling_back).
//   - auto_scale, put_route and delete_route run only when the store has a metric source or a
//     route writer.
package deploymentmachine
