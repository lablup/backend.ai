// Package networkmachine is the Machine of the network. A Step runs one operation of
// `store/worker/network` for rows and decides the result of each row from the facts it returns.
//
//   - ready and fail: a creating network whose runtime object reports created or failed is Done,
//     any other Stale.
//   - begin_purge: a moved network is Done, one an unfinished session names is Wait.
//   - purge: a deleted network is Done, one a session names is Wait, any other Stale.
//
// The Actions create_network (creating) and delete_network (purging) ask the runtime and record
// its report: Applied when the report changed an observed state or the runtime gave up, Retry
// when the call failed, Done otherwise. Without a Runtime the Machine has no Actions.
package networkmachine
