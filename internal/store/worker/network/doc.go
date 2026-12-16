// Package workernetwork is the store of the Machine of the network (`worker/machines/network`):
// the candidate queries, the batch read of the current state and one operation for each
// transition, which runs in one transaction. The create and the delete of the runtime network
// are Actions the Machine runs with the runtime; their answers and the reports of the runtime
// are runtime objects the transitions read. The operations also write the history rows.
package workernetwork
