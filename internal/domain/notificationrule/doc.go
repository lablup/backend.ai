// Package notificationrule holds the types and the pure rules of the notification rule entity:
// the row, the inputs of the operations and their checks, the rule types and the values a
// message template reads, the delivery record, the search input and the operations the gate
// decides. The sender is the worker's (internal/domain/notificationdispatch). It does not open
// a transaction or run SQL.
package notificationrule
