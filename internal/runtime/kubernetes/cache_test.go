package kubernetes

import (
	"context"
	"testing"
	"time"

	k8sfake "k8s.io/client-go/kubernetes/fake"

	"github.com/lablup/backend.ai/internal/routine"
)

// A run that stops after a later run has replaced its listers leaves the cache of the later run.
func TestAStoppedRunLeavesTheCacheOfTheRunThatReplacedIt(t *testing.T) {
	client := k8sfake.NewClientset()
	o, err := Options{Client: client, MetadataClient: MetadataOf(client), DisablePodGroups: true}.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	c := newCache(o.Client, o)
	first, firstCtx := routine.NewGroup(t.Context())
	first.Go(watcher{c: c})
	select {
	case <-c.readyChan():
	case <-firstCtx.Done():
		t.Fatal("the first run did not sync")
	}
	firstListers := c.cur.Load()
	second, secondCtx := routine.NewGroup(t.Context())
	second.Go(watcher{c: c})
	ctx, cancel := context.WithTimeout(secondCtx, 10*time.Second)
	defer cancel()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for c.cur.Load() == firstListers {
		select {
		case <-ctx.Done():
			t.Fatal("the second run never replaced the listers")
		case <-tick.C:
		}
	}
	secondListers := c.cur.Load()
	first.Stop()
	if err := first.Wait(); err != nil {
		t.Fatal(err)
	}
	if c.cur.Load() != secondListers || secondListers == nil {
		t.Fatal("the first run cleared the listers of the second run when it stopped")
	}
	select {
	case <-c.readyChan():
	default:
		t.Fatal("the first run replaced the ready channel of the second run")
	}
	second.Stop()
	if err := second.Wait(); err != nil {
		t.Fatal(err)
	}
	if c.cur.Load() != nil {
		t.Fatal("the cache is still synced after the last run stopped")
	}
}
