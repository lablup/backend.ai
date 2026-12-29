// Package workerrevisionports is the store of the job that fills the ports, the health check and
// the command of the model revisions made before a revision held them (`worker/revisionports`,
// BEP-1104).
//
//   - Portless returns the model revisions with no port after an id, in the order of the ids,
//     with the model definitions and the other inputs of ServeModel the database holds for each and
//     where its model definition file is (no volume for a vfolder that is not ready).
//   - Fill writes the ports, the health check and, when given, the command, the bootstrap script,
//     the environment and the metrics endpoint of one revision in one transaction that locks its
//     deployment and then the revision; a refused serving clears the startup command. A revision
//     that has ports, or is gone, is left as it is, so two servers that fill one revision write it
//     once; a health check it holds stays. It marks the deployment of the revision, so the worker
//     puts its route again.
package workerrevisionports
