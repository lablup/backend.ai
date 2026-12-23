// Package volumeusagejob is the periodic job of the worker that has the Storage Proxies compute the
// usage of the quota scopes of their volumes and stores it (BEP-1100). It runs while the server
// holds the lease of the vfolder (`reconcile.Worker.RegisterTypeRoutine`).
//
// Each pass, every Options.PollInterval (or Options.Interval when that is shorter), takes one
// ready volume of each name a Storage Proxy serves, and asks about every computation that has not
// ended in one call:
//
//   - While a computation runs or waits, nothing else is requested for the volume. A succeeded one
//     has its usage file read, verified and stored; a file that cannot be used (missing, unsigned,
//     a wrong signature, too large), and a result computed more than Options.ClockSkew ahead of the
//     clock of the server or no later than the stored one, end it with nothing stored. A read that
//     gets no answer is made again by the next pass. A failed one ends.
//   - A computation to be requested again (vfolder.Listing.Resend: it failed in a way another try
//     can fix, its request is gone or was not answered) is requested under the same operation id,
//     and the record stays. The client numbers the attempts, waits its backoff after a failure and
//     takes the next attempt only when the one before will not run. A superseded one is dropped
//     instead, and the next request is a new one: the Storage Proxy has seen a later request, so
//     every attempt of this id would be superseded. A Storage Proxy whose worker is down keeps its
//     computation waiting (BEP-1100, liveness).
//   - A volume with no computation is requested one when Options.Interval has passed since this
//     server requested one for it, so a server that starts requests at once. The id
//     `refresh_usage:<volume>:<time>` is recorded on the volume before the request is sent.
//
// A volume that fails does not stop the pass, and the other volumes of a Storage Proxy that gave no
// answer are left for the next pass. A cause is logged once for a volume, at debug while it goes
// on, until a computation of the volume is stored.
//
// Once is the pass of one call, so a request for a computation now can be added as another caller.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interfaces of its store and of the Storage Proxies, and it implements the methods of a routine.
package volumeusagejob
