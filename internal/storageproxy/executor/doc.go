// Package executor is what the Storage Proxy worker (BEP-1100) does for one volume. It has no
// connection and starts no goroutine: the loops of internal/storageproxy/app call it.
//
//   - Scan lists the request files of `.bai/requests/` that have no state file and are not being
//     handled. Of several `refresh_usage` requests of a volume, only the latest is run; the others
//     are marked Superseded.
//   - Run reads one request file through volume.ReadFile (a regular file, at most MaxFileSize), parses
//     it, and verifies it with the key set and the expected file name. It then claims the request by
//     publishing the state file `running` exclusively, runs it on the volume Backend and replaces the
//     state file with the signed state `succeeded` or `failed`. A request that already has a state
//     file is never run again, whichever attempt wrote it.
//   - A request that is not run is reported or logged by how far it got. A request that is not valid
//     JSON of the contract, or whose name is not its operation id and attempt, is logged once and
//     left. A request with a key version the worker does not hold, a wrong HMAC, an expiry later than
//     the longest ttl, another Storage Proxy or another volume gets a `failed` state with an error
//     code, signed with the current (highest) key. An expired request is deleted.
//   - Heartbeat updates the heartbeat file, and Cleanup deletes the request and state files older than
//     the retention, the request file before the state file, so a request is never run twice.
//
// The retention is longer than the longest request ttl, so a request file that was deleted is expired
// and a late copy of it is not run.
package executor
