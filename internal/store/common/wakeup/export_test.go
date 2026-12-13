package wakeup

import "context"

// Flush is flush for the tests.
func (n *Notifier) Flush(ctx context.Context) { n.flush(ctx) }
