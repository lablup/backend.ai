package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/routine"
)

// stopMargin is how long a binary waits for its routines after the time it gives them to stop.
const stopMargin = time.Second

// wait returns the result of the group g, whose routines run with the context group, once its routines are done. It starts the bounded wait
// when the context of the group ends (the process was stopped, or a routine failed), and gives the
// routines `grace` plus a margin to return. A routine that is still running then, such as one that
// hangs on a volume, is an error, so the process exits with a failure.
func wait(group context.Context, g *routine.Group, grace time.Duration) error {
	select {
	case <-g.Done():
		return g.Wait()
	case <-group.Done():
	}
	stop, cancel := context.WithTimeout(context.WithoutCancel(group), grace+stopMargin)
	defer cancel()
	err := g.WaitContext(stop)
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the routines did not stop within %s, a volume may hang: %w", grace+stopMargin, err)
	}
	return err
}
