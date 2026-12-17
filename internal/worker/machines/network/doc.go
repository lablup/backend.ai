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
// execution environment of the worker, so the report is the sum of the environments (created
// when every one has it, absent when none has it, partial otherwise): a create is ready once
// every built environment created it, a purge is done once every built one reports it absent, and a
// partial report is not stored. With no environment and no default runtime a create fails with the
// reason, so the network waits. repair_network asks the runtime to create the network again where
// an environment reports it absent, records nothing and never moves the network out of ready.
// Without a Runtime the Machine has no Actions.
package networkmachine
