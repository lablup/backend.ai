// Package workernotification is the store of the notification sender of the worker
// (`worker/notification`). It reads the state changes in transition_history for the rules and
// keeps the deliveries.
//
//   - Collect adds, for each enabled rule, a pending delivery for each state change its rule
//     type picks (notificationdispatch.RuleType.Selector) from the read position of the rule,
//     then moves the position to just before now so the next read covers the rows that
//     committed late. A delivery of one (rule, history row) is added once. A rule of a disabled
//     channel, of a disabled channel type, of a channel type no sender sends or of a rule type
//     the worker does not send gets none, and its position moves all the same.
//   - Due returns the pending deliveries whose next attempt has come and whose rule, channel and
//     channel type are on, with the channel and the values of the message. The secret of the
//     channel is decrypted here.
//   - Succeeded, Retry and Failed record the result of one attempt. They change only a pending
//     delivery, so a result is recorded once.
package workernotification
