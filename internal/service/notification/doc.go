// Package notificationservice sends the messages of the notification channels and runs the test
// messages of the API. It is the service layer of the notification: the calls to a system
// outside the database. It imports internal/domain and the libraries of the calls, and reaches
// the database only through the store interfaces it defines.
//
//   - Webhook and Email send a message to a channel of their type. Router picks the sender of
//     the channel type of a message. The worker sends the deliveries with them and the test
//     operations send with them too.
//   - TestChannel and TestRule are the test operations. The store decides each (the audit
//     entry is written in that transaction), then the message is sent after the transaction
//     ends. No delivery is recorded.
package notificationservice
