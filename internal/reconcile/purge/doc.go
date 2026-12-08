// Package purge holds the contract of the purge of an entity row: the Spec an entity
// declares. It defines no implementation.
//
// How a Reconciler made from a Spec handles one row:
//
//	| Situation                                    | Does                      | Result                       |
//	|----------------------------------------------|---------------------------|------------------------------|
//	| no row                                       | nothing                   | Done                         |
//	| desired state is NULL                        | nothing                   | Done                         |
//	| desired `purged` and state `deleted`         | BeginPurging, then Finish | by the Finish rows below     |
//	| state `purging`                              | Finish                    | by the Finish rows below     |
//	| Finish returns children left                 | nothing                   | Retry, phase `wait_children` |
//	| BeginPurging or Finish changes no row        | nothing                   | Stale                        |
//
// The transaction of Finish also deletes the retry record of the target.
//
// The constructor is added with the purge implementation:
//
//	New(spec Spec) reconcile.Reconciler
package purge
