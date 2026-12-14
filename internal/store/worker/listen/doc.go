// Package listenstore receives the wake-up notifications of the API server
// (wakeup.Channel) for the worker. Listener is a routine the worker app starts in its group;
// the Reconciler reads Notifications.
//
//   - Run listens on its own direct connection apart from the pool (db.OpenListener, the
//     ListenURL of db.Options). It sends a Connected notification each time it starts to
//     listen, the first time included, so the Reconciler checks every candidate after a
//     gap in which notifications were lost.
//   - A lost connection, a failed connect and a LISTEN that fails (a standby rejects it)
//     are retried after Options.Retry, until ctx ends. The connect and the LISTEN together
//     end within Options.ConnectTimeout, so a server that accepts and does not answer is
//     retried as well. Each connect resolves the address
//     again, so after a failover of an HA setup it reaches the new primary when ListenURL
//     follows the primary.
//   - A failover can leave the connection open with no peer. When no notification arrives
//     for Options.Idle, Run pings the server within Options.PingTimeout and connects again
//     when the ping fails.
//   - A notification is a hint. When the channel is full it is dropped, a Connected
//     notification included; the periodic check of the Reconciler finds the work.
package listenstore
