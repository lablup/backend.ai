// Package notificationdispatch holds the pure rules of the notification sender of the worker:
// the rule types and the transition_history rows each one picks, the status of a delivery, the
// message a due delivery renders and the retry time. It does not open a transaction, run SQL or
// call outside.
package notificationdispatch
