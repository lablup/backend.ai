package workeragent_test

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	devicemodelstore "github.com/lablup/backend.ai/internal/store/api/devicemodel"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// mergeOf is the merge of two device models and the context of the superadmin who asks for it.
func (f *environmentFixture) mergeOf(t *testing.T, source, target string) func() error {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), f.pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := devicemodelstore.New(devicemodelstore.Deps{
		Pools: db.NewPools(f.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: audit.New(), Positions: writepos.New(), Graph: graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(context.WithoutCancel(t.Context()), "merge"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	in := devicemodel.MergeInput{SourceID: f.model(t, source), TargetID: f.model(t, target)}
	return func() error {
		_, err := store.Merge(ctx, in)
		return err
	}
}

func (f *environmentFixture) model(t *testing.T, name string) devicemodelentity.DeviceModelID {
	t.Helper()
	var id devicemodelentity.DeviceModelID
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM device_models WHERE display_name = $1`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// untilWaiting returns when n statements wait for a lock.
func (f *environmentFixture) untilWaiting(t *testing.T, n int, done <-chan error) {
	t.Helper()
	for waiting := 0; waiting < n; time.Sleep(5 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("a write ended before %d writes waited: %v", n, err)
		default:
		}
		if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
}

// The GPU "a" has the model H100 and "b" the model A100 when a report and a merge of the two run
// together. Each side is held at a row lock of the test until the other one waits.
func TestAReportAndAMergeOfDeviceModelsBothSucceed(t *testing.T) {
	a := func(model, note string) agent.Device {
		d := gpu("gpu-0", "a", model, 80*gib)
		d.Attributes = []byte(`{"note":{"string":"` + note + `"}}`)
		return d
	}
	b := gpu("gpu-1", "b", "A100", 80*gib)
	newGPUs := []agent.Device{a("H100", "seen"), b, gpu("gpu-2", "c", "H100", 80*gib), gpu("gpu-3", "d", "B200", 80*gib)}
	changed := []agent.Device{a("A100", "seen"), b}
	for _, c := range []struct {
		name           string
		source, target string
		// report is what the node of "a" reports during the merge.
		report []agent.Device
		// other is what a second node reports at the same time.
		other []agent.Device
		want  []string
	}{
		{name: "a GPU changes from the merged model", source: "H100", target: "A100", report: changed,
			want: []string{"gpu-0 a A100 80 true", "gpu-1 b A100 80 true"}},
		{name: "a GPU changes to the merged model", source: "A100", target: "H100", report: changed,
			want: []string{"gpu-0 a H100 80 true", "gpu-1 b H100 80 true"}},
		{name: "new GPUs of the merged model and of a new one", source: "H100", target: "A100", report: newGPUs,
			want: []string{"gpu-0 a A100 80 true", "gpu-1 b A100 80 true", "gpu-2 c A100 80 true", "gpu-3 d B200 80 true"}},
		{name: "two nodes report the merged model", source: "H100", target: "A100", report: newGPUs,
			other: []agent.Device{gpu("gpu-0", "e", "H100", 80*gib), gpu("gpu-1", "f", "B200", 80*gib)},
			want: []string{"gpu-0 a A100 80 true", "gpu-0 e A100 80 true", "gpu-1 b A100 80 true",
				"gpu-1 f B200 80 true", "gpu-2 c A100 80 true", "gpu-3 d B200 80 true"}},
	} {
		for _, mergeFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, merge first %v", c.name, mergeFirst), func(t *testing.T) {
				f := newEnvironment(t)
				l, _ := f.acquire(t, "worker-1")
				now := time.Now()
				f.send(t, l, now, devices(a("H100", "first"), b))
				merge := f.mergeOf(t, c.source, c.target)
				reportOf := func(node string, list []agent.Device) func() error {
					r := f.report(now.Add(time.Minute))
					r.Name, r.DeviceList = node, devices(list...)
					return func() error {
						_, err := f.agents.ReportFromEnvironment(context.WithoutCancel(t.Context()), f.write(l), r)
						return err
					}
				}
				reports := []func() error{reportOf(f.report(now).Name, c.report)}
				if c.other != nil {
					reports = append(reports, reportOf("cluster-a_node-2", c.other))
				}

				hold, err := f.pool.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = hold.Rollback(context.WithoutCancel(t.Context())) }()
				// The merge stops at the names of the source, after it locked the two models. The
				// report stops at the row of "a".
				lock := `SELECT 1 FROM agent_devices WHERE device_uuid = 'a' FOR UPDATE`
				var args []any
				if mergeFirst {
					lock, args = `SELECT 1 FROM device_model_names WHERE device_model_id = $1 FOR UPDATE`, []any{f.model(t, c.source).UUID()}
				}
				if _, err := hold.Exec(t.Context(), lock, args...); err != nil {
					t.Fatal(err)
				}
				first, second := []func() error{merge}, reports
				if !mergeFirst {
					first, second = reports[:1], append([]func() error{merge}, reports[1:]...)
				}
				done := make(chan error, len(reports)+1)
				waiting := 0
				for _, writes := range [][]func() error{first, second} {
					for _, write := range writes {
						go func() { done <- write() }()
					}
					waiting += len(writes)
					f.untilWaiting(t, waiting, done)
				}
				if err := hold.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
				for range len(reports) + 1 {
					if err := <-done; err != nil {
						t.Error(err)
					}
				}
				want(t, f.stored(t), c.want...)
			})
		}
	}
}

func TestAReportThatChangesNoDeviceDoesNotWaitForAMerge(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	list := devices(gpu("gpu-0", "a", "H100", 80*gib))
	f.send(t, l, now, list)

	hold, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := hold.Exec(t.Context(), `SELECT 1 FROM device_models FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	r := f.report(now.Add(time.Minute))
	r.DeviceList = list
	if _, err := f.agents.ReportFromEnvironment(ctx, f.write(l), r); err != nil {
		t.Fatal(err)
	}
}
