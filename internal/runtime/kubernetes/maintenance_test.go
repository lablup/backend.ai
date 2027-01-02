package kubernetes_test

import (
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/routine"
)

// clusterWrites are the requests to the cluster that change it.
func clusterWrites(e *env) []string {
	var out []string
	for _, a := range e.client.Actions() {
		if !slices.Contains([]string{"get", "list", "watch"}, a.GetVerb()) {
			out = append(out, a.GetVerb()+" "+a.GetResource().Resource)
		}
	}
	return out
}

// Every server runs the watch, so it only reads; the maintenance is what writes.
func TestTheWatchWritesNothingAndTheMaintenanceDoes(t *testing.T) {
	e := newEnv(t, nil)
	g, _ := routine.NewGroup(t.Context())
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	})
	g.Go(e.rt.Routine())
	select {
	case <-e.rt.Ready():
	case <-time.After(changeLimit):
		t.Fatal("the cache did not sync")
	}
	if got := clusterWrites(e); len(got) != 0 {
		t.Fatalf("the watch wrote %v", got)
	}

	g.Go(e.rt.Maintenance())
	deadline := time.After(changeLimit)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for len(clusterWrites(e)) == 0 {
		select {
		case <-deadline:
			t.Fatal("the maintenance wrote nothing")
		case <-tick.C:
		}
	}
}
