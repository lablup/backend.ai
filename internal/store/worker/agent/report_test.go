package workeragent_test

import (
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func (f *environmentFixture) count(t *testing.T, table string) int {
	t.Helper()
	// The queries are spelled for tools/dbuses to read the tables.
	query, ok := map[string]string{
		"agents":          "SELECT count(*) FROM agents",
		"runtime_objects": "SELECT count(*) FROM runtime_objects",
	}[table]
	if !ok {
		t.Fatalf("no count of %s", table)
	}
	var n int
	if err := f.pool.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The default group of the fixture has an execution environment.
func TestAFirstReportIntoAGroupWithAnEnvironmentIsAConflict(t *testing.T) {
	f := newEnvironment(t)
	for name, group := range map[string]string{"named": "k8s", "default": ""} {
		r := agent.Report{Name: name, ResourceGroup: group, ObservedAt: time.Now(), Status: agent.StatusAlive, Architecture: "x86_64", Version: "1"}
		if res, err := f.agents.Report(t.Context(), r); !errors.Is(err, errcode.Conflict) || res.Registered {
			t.Errorf("%s: Report = %+v, %v, want Conflict", name, res, err)
		}
	}
	if agents, objects := f.count(t, "agents"), f.count(t, "runtime_objects"); agents != 0 || objects != 0 {
		t.Errorf("agents = %d, runtime objects = %d, want none", agents, objects)
	}
}

func TestAReportRegistersInAGroupWithoutAnEnvironmentAndAKnownAgentKeepsReporting(t *testing.T) {
	f := newEnvironment(t)
	plain := f.resourceGroup(t, "plain", false)
	now := time.Now()
	r := agent.Report{Name: "a1", ResourceGroup: "plain", ObservedAt: now, Status: agent.StatusAlive, Architecture: "x86_64", Version: "1"}
	if res, err := f.agents.Report(t.Context(), r); err != nil || !res.Registered || !res.Applied {
		t.Fatalf("first report = %+v, %v", res, err)
	}
	f.join(t, plain)
	r.ObservedAt = now.Add(time.Second)
	if res, err := f.agents.Report(t.Context(), r); err != nil || res.Registered || !res.Applied {
		t.Fatalf("report of a known agent = %+v, %v, want applied", res, err)
	}
}
