package environment_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// budgetClock fires After of the interval on ticks and of the label timeout on expire.
type budgetClock struct{ ticks, expire chan time.Time }

func (budgetClock) Now() time.Time { return time.Unix(0, 0) }

func (c budgetClock) After(d time.Duration) <-chan time.Time {
	if d == time.Second {
		return c.ticks
	}
	return c.expire
}

// stuckLabels sends each call of LabelNode to the test and holds the one of the stuck agent until
// its context ends.
type stuckLabels struct {
	*environment.FakeEnvironment
	calls chan entity.AgentID
	stuck chan entity.AgentID
}

func (e stuckLabels) LabelNode(ctx context.Context, labels agent.NodeLabels) error {
	id := labels.AgentID
	var stuck entity.AgentID
	select {
	case stuck = <-e.stuck:
		e.stuck <- stuck
	default:
	}
	select {
	case e.calls <- id:
	case <-ctx.Done():
		return ctx.Err()
	}
	if id != stuck {
		return nil
	}
	<-ctx.Done()
	return errors.New("the wait for a slot would pass the limit")
}

func TestAStuckLabelHoldsNoReportAndTheOtherNodesHaveTheirTurn(t *testing.T) {
	logged := &warnings{Handler: slog.DiscardHandler}
	before := slog.Default()
	slog.SetDefault(slog.New(logged))
	t.Cleanup(func() { slog.SetDefault(before) })

	names := []string{"env-l_n1", "env-l_n2", "env-l_n3"}
	results := resultReporter{}
	byAgent := map[entity.AgentID]string{}
	for _, n := range names {
		results[n] = applied()
		byAgent[results[n].AgentID] = n
	}
	env := stuckLabels{FakeEnvironment: environment.NewFakeEnvironment("env-l"), calls: make(chan entity.AgentID), stuck: make(chan entity.AgentID, 1)}
	env.SetNodes(nodeReports(names...)...)
	env.stuck <- results["env-l_n2"].AgentID
	id := newID()
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, environment.NewFakeEnvironment("default"), watchFactory{env: env})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(id, "env-l", entity.ResourceGroupID{})}); err != nil {
		t.Fatal(err)
	}
	reporter := &countingReporter{results: results}
	clock := budgetClock{ticks: make(chan time.Time), expire: make(chan time.Time)}
	nodes, err := environment.NewNodeReport(reg, reporter, clock, nodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	go func() {
		done <- nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(id), Holder: "w", Term: 1}).Run(ctx)
	}()

	called := func(want ...string) {
		t.Helper()
		var got []string
		for range want {
			select {
			case a := <-env.calls:
				got = append(got, byAgent[a])
			case <-time.After(5 * time.Second):
				t.Fatalf("labels = %v, want %v", got, want)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("labels = %v, want %v", got, want)
		}
	}
	called("env-l_n1", "env-l_n2")
	if n := reporter.count(); n != 3 {
		t.Fatalf("reports while a label is stuck = %d, want 3", n)
	}
	clock.expire <- time.Now()
	clock.ticks <- time.Now()
	// The next pass starts at the node it stopped at, which takes the whole time again.
	called("env-l_n2")
	clock.expire <- time.Now()
	clock.ticks <- time.Now()
	called("env-l_n3", "env-l_n1", "env-l_n2")
	clock.expire <- time.Now()
	// Nothing is stuck from the next pass on.
	<-env.stuck
	clock.ticks <- time.Now()
	called("env-l_n2", "env-l_n3", "env-l_n1")
	if n := logged.count(); n != 0 {
		t.Fatalf("warnings of the time limit = %d, want 0", n)
	}
}

// countingReporter answers the result of each name and counts the reports.
type countingReporter struct {
	results resultReporter
	reports termReporter
}

func (r *countingReporter) ReportFromEnvironment(ctx context.Context, w agent.EnvironmentWrite, rep agent.Report) (agent.ReportResult, error) {
	if _, err := r.reports.ReportFromEnvironment(ctx, w, rep); err != nil {
		return agent.ReportResult{}, err
	}
	return r.results.ReportFromEnvironment(ctx, w, rep)
}

func (r *countingReporter) count() int { return reportCount(&r.reports) }
