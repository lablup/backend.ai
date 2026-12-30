// Package sessionappjob is the routine of the worker that passes the requests to start and stop
// an app of a session to the kernel. It runs under the lease `session_app`, apart from the
// Machines of the session and the kernel, so a call to an app takes no slot of theirs.
//
// Parts returns a dispatcher and Options.Concurrency executors, which `worker/app` runs as one
// group. The dispatcher takes a request only when an executor is free: it claims a pending
// request (`pending` to `running`, committed before the call) or takes a running one whose next
// attempt has come. Requests of one kernel and app run one at a time; others do not wait.
//
// The dispatcher reads for a new request after Wake, which `worker/app` calls on a notification
// of `session_app_request` that the API server sends after it records one, and every
// Options.Interval (2s) without one. Wake-ups that arrive during a read merge into one, and a
// wake-up neither shortens the wait of a request to be tried again nor the wait after an error
// of the database.
//
// A request whose session or kernel ended, or whose kernel is not current, fails without a call.
// A rejected or failed answer fails the request. An error of the call is tried again with a wait
// that doubles from Options.BackoffBase to Options.BackoffMax, until Options.Window has passed
// since the request became running; then it fails with the last reason. A request past the
// window fails without a call. A waiting request takes no executor.
//
// The waits are in memory. The dispatcher reads the running requests after it takes the lease,
// after an error of a claim and every Options.Rescan, so a request of an ended worker, or one
// whose claim committed late, is handled again: a restart begins the waits anew and keeps the
// window. A result whose write failed is written again without a call. Once the context ends,
// as when the lease is lost, no result is written.
//
// A reason that holds a value of the arguments or of the environment variables, before or after
// the characters the database does not take are removed, is left out of the database and the
// logs. The routine does not import the store, the database driver or
// `internal/routine`: it defines the interfaces of its store and of the runtime.
package sessionappjob
