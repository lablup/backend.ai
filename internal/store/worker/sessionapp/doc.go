// Package workersessionapp is the store of the routine that passes the requests to start and
// stop an app of a session to the kernel (`worker/periodic/sessionapp`), on `session_app_requests`.
//
// Claim makes the oldest pending request whose kernel and app have no running one running and
// commits, so the call to the kernel is outside a transaction and a later request of the API
// server does not supersede it. Running lists the running requests, which the routine reads after
// it takes its lease, after an error of Claim and at a long interval, and Get reads one of them with what the routine needs to pass it.
// Finish ends a request only while it is running, and sets updated_at, from which the retention
// policy counts. It decides nothing: the routine does. The values of a request are in no error.
package workersessionapp
