// Package volumeusagejob is the periodic job of the worker that has the Storage Proxies compute the
// usage of the quota scopes of their volumes and stores it (BEP-1100). It runs while the server
// holds the lease of the vfolder (`reconcile.Worker.RegisterTypeRoutine`).
//
// Each pass, every Options.PollInterval (or Options.Interval when that is shorter), takes one
// ready volume of each name a Storage Proxy serves:
//
//   - A computation that has not ended is asked about, and nothing else is requested for the volume
//     while it runs or waits. A succeeded one has its usage file read, verified and stored; a file
//     that cannot be used (missing, unsigned, a wrong signature, too large) ends it with nothing
//     stored, and a read that gets no answer is made again by the next pass. A failed one ends.
//   - A computation the Storage Proxy will not finish (vfolder.Listing.Resend: it failed in a way
//     another try can fix, or its request is gone) is dropped, and the next request is a new one.
//     A Storage Proxy whose worker is down keeps its computation waiting (BEP-1100, liveness).
//   - A volume with no computation is requested one when Options.Interval has passed since this
//     server requested one for it, so a server that starts requests at once. The id
//     `refresh_usage:<volume>:<time>` is recorded on the volume before the request is sent.
//
// A volume that fails does not stop the pass. A pass logs a volume that starts to fail once, and
// each failure at debug.
//
// Once is the pass of one call, so a request for a computation now can be added as another caller.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interfaces of its store and of the Storage Proxies, and it implements the methods of a routine.
package volumeusagejob
