package environment

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/routine"
)

type movedClock struct{ now time.Time }

func (c *movedClock) Now() time.Time                     { return c.now }
func (*movedClock) After(time.Duration) <-chan time.Time { return nil }

type failing struct{}

func (failing) Name() string              { return "failing watch" }
func (failing) Run(context.Context) error { return errors.New("the cluster lacks an API") }

// A watch that keeps failing is not run again at every match.
func TestARoutineThatKeepsFailingRunsAgainWithABackoff(t *testing.T) {
	clock := &movedClock{now: time.Unix(0, 0)}
	attempts := 0
	f := &follower{
		clock: clock,
		retry: retryBackoff{base: time.Second, limit: time.Minute},
		routine: func(Environment) (routine.Routine, bool) {
			attempts++
			return failing{}, true
		},
	}
	env := NewFakeEnvironment("env")
	// Ten minutes of matches, one a second.
	for range 600 {
		f.follow(t.Context(), env)
		if f.g != nil {
			<-f.g.Done()
		}
		clock.now = clock.now.Add(time.Second)
	}
	if attempts < 2 || attempts > 20 {
		t.Fatalf("attempts in 10 minutes = %d, want 2 to 20", attempts)
	}
}
