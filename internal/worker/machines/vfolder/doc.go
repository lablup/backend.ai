// Package vfoldermachine is the Machine of the vfolder. Its Actions ask the Storage Proxy to make,
// copy and delete the folder of a vfolder and to report a running operation again, and its Steps
// move the vfolder by the report: creating to ready or failed, then the purge.
//
// Proxy is the StorageProxy that asks the Storage Proxy api (BEP-1100). It signs each operation
// request with the highest version of the worker keys of the Storage Proxy
// (internal/domain/storageproxy) and sends it with the component token. It reads the states
// through listOperations and verifies each with VerifyState: the expected state is the attempt it
// requested, the storage proxy id of its config and the volume of the vfolder, so a state with a
// wrong signature, operation id, attempt, Storage Proxy or volume is an error and never a report.
// An answer that other bytes exist under the file name takes the next attempt number, and so does
// a request after a failed attempt. The expiry of a request is cut to a step, so a request made
// again in the same step has the same bytes and is accepted again. A Storage Proxy that does not
// answer is an error, which the Machine records as a failure row and asks again after the backoff.
// Mux sends the volumes a Proxy serves to it and the others to the Fake. The Proxy imports only
// domain/storageproxy: the generated client of internal/api/storageproxy is not used, because a
// machine imports only domain and reconcile, and the states are verified over the bytes the
// Storage Proxy sent.
package vfoldermachine
