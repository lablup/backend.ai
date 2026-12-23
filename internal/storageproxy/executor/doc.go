// Package executor is what the Storage Proxy worker (BEP-1100) does for one volume. It has no
// connection and starts no goroutine: the loops of internal/storageproxy/app call it.
//
//   - Scan lists the request files of `.bai/requests/` that have no state file and are not being
//     handled. It remembers the names that have a state file until Cleanup deletes them. The
//     `refresh_usage` requests come last, the latest first: Run runs the latest one that passes the
//     verification and fails the older ones as superseded, so a forged request cannot replace one.
//   - Run reads one request file through volume.ReadFile (a regular file, at most MaxFileSize), parses
//     it, and verifies it with the key set and the expected file name. It then claims the request by
//     publishing the state file `running` exclusively, runs it on the volume Backend and replaces the
//     state file with the signed state `succeeded` or `failed`. A request that already has a state
//     file is never run again. After the stop of the worker Run claims no request. The
//     caller of Run ends the context of the operation some time after the stop; an operation that is
//     cancelled gets the state `failed` with the code interrupted (storageproxy.CodeInterrupted).
//     No claimed request stays `running`. The expiry is checked again right after the claim: a request
//     that expired between its verification and its claim is not run, and its state is replaced by
//     `failed` with the code expired (storageproxy.CodeExpired), which the next attempt follows.
//   - Init takes an exclusive lock on `.bai/worker.lock` of the volume, so one worker serves a volume.
//     It then replaces every `running` state with `failed` and the code interrupted: it is of a
//     worker that was killed, and without this it would stay `running` until the retention ends.
//   - A request that is not run is reported or logged by how far it got. A request that is not valid
//     JSON of the contract, or whose name is not its operation id and attempt, is logged once and
//     left. A request with a key version the worker does not hold, a wrong HMAC, an expiry later than
//     the longest ttl, another Storage Proxy or another volume gets a `failed` state with an error
//     code, signed with the current (highest) key. An expired request is deleted
//     before its claim, and reported as `expired` after it.
//   - Heartbeat updates the heartbeat file, and Cleanup deletes the request and state files older than
//     the retention, the request file before the state file, so a request is never run twice.
//
// failure.go is the only file that tells errors apart with errors.Is (the error boundary of .golangci.yml).
//
// The retention is longer than the longest request ttl, so a request file that was deleted is expired
// and a late copy of it is not run.
package executor
