// Package networkmachine is the Machine of the network. A Step runs one operation of
// `store/worker/network` for rows and decides the result of each row from the facts it returns.
//
//   - ready and fail: a creating network whose runtime object reports created or failed is Done,
//     any other Stale.
//   - begin_purge: a moved network is Done, one an unfinished session names is Wait.
//   - purge: a deleted network is Done, one a session names is Wait, any other Stale.
//
// The Actions create_network (creating), purge_network (purging) and repair_network (ready) ask
// the runtime and record its report: Applied when the report changed an observed state or the
// runtime gave up, Retry when the call failed, Done otherwise. A network is made in every
// execution environment of the worker, so the report is the sum of the environments that
// answered (created when every one has it, absent when every one reports it absent, failed when
// one failed, partial otherwise): a create is ready once every environment that answered has it
// and at least one does, a purge is done once every registered environment reports it absent (one
// that is unavailable or failed to build holds it), and a partial report is not stored. With no
// environment and no default runtime a create fails with the reason, so the network waits and
// fails with the create timeout. repair_network asks the runtime to apply the network again (it is
// created where an environment lacks it, and its settings follow the row: a change of the allowed
// scope applies at the next poll), and never moves the network out of ready; a rejection is a
// failure row with its code, and the failure backoff spaces out the repeats. The transition
// timeout fails a network whose runtime object was registered (the first create attempt) longer
// ago than Options.CreateTimeout (10 minutes by default) with the code create_timeout. An Action
// skips its rows with Stale while the runtime is not loaded. A purging network has no timeout.
// Without a Runtime the Machine has no Actions.
package networkmachine
