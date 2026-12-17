package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// stopMargin is how long a binary waits for its routines after the time it gives them to stop.
const stopMargin = time.Second

// wait returns the result of the group g once its routines are done. It starts the bounded wait
// when the context of the group ends (the process was stopped, or a routine failed), and gives the
// routines `grace` plus a margin to return. A routine that is still running then, such as one that
// hangs on a volume, is an error, so the process exits with a failure.
func wait(g *routine.Group, group context.Context, grace time.Duration) error {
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

// sameRoot returns an error when two volumes have the same root, which one lock would serve twice
// and the volumes would share their requests.
func sameRoot(vols []volume.Location) error {
	infos := make([]os.FileInfo, len(vols))
	for i, v := range vols {
		info, err := os.Stat(v.Root)
		if err != nil {
			continue
		}
		for j := range i {
			if infos[j] != nil && os.SameFile(infos[j], info) {
				return fmt.Errorf("volumes %q and %q have the same root %q", vols[j].Name, v.Name, v.Root)
			}
		}
		infos[i] = info
	}
	return nil
}
