// Package notificationchannel holds the types and the pure rules of the notification channel
// entity: the row, the inputs of the operations and their checks, the entity extensions
// (`webhook`, `email`) with the shapes of their settings and secret, the merge of a secret
// update, the search input and the operations the gate decides. The sender is the worker's
// (internal/domain/notificationdispatch). It does not open a transaction or run SQL.
package notificationchannel
