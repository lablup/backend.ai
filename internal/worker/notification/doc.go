// Package notificationjob is the periodic job of the worker that sends the notifications. It
// runs under the lease `notification` (`reconcile.Worker.RegisterRoutine`).
//
// One pass asks the store to add the deliveries of the new state changes (Store.Collect), then
// sends the due deliveries one by one: it renders the message, sends it through the Sender
// outside any transaction, and records the result. A failed send is tried again later with a
// longer wait, and after Options.MaxAttempts attempts the delivery is failed. A delivery
// whose template does not render, whose channel type has no sender or whose secret does not
// decrypt is failed at once. A delivery that was sent is recorded as succeeded, so a restart
// does not send it again; a stop between the send and the record sends it once more, which the
// webhook sender (internal/service/notification) lets the receiver detect with the history id
// header.
//
// The job does not import the store, the database driver or `internal/routine`: it defines the
// interfaces of its store and of its sender, and it implements the methods of a routine.
package notificationjob
