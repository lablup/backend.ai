package workeragent_test

import (
	"context"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/devicemodel/devicemodelstoretest"
)

// superadminContext is the context of a superadmin's request to the API server.
func superadminContext(t *testing.T) context.Context {
	t.Helper()
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(context.WithoutCancel(t.Context()), "device-model"), netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// mergeOf is the merge of two device models.
func (f *environmentFixture) mergeOf(t *testing.T, source, target string) func() error {
	t.Helper()
	store, ctx := devicemodelstoretest.New(t, f.pool), superadminContext(t)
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

// lockWaitLimit bounds the wait for the writes of a test to wait for a lock.
const lockWaitLimit = 30 * time.Second

// monitor is a connection outside the pool: the writes of a test can hold every connection of
// the pool while they wait.
func (f *environmentFixture) monitor(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.ConnectConfig(t.Context(), f.pool.Config().ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// untilWaiting returns when n statements wait for a lock.
func untilWaiting(t *testing.T, monitor *pgx.Conn, n int, done <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), lockWaitLimit)
	defer cancel()
	for waiting := 0; waiting < n; time.Sleep(5 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("a write ended before %d writes waited: %v", n, err)
		default:
		}
		if err := monitor.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("%d of %d writes waited for a lock within %s: %v", waiting, n, lockWaitLimit, err)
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
				monitor, waiting := f.monitor(t), 0
				for _, writes := range [][]func() error{first, second} {
					for _, write := range writes {
						go func() { done <- write() }()
					}
					waiting += len(writes)
					untilWaiting(t, monitor, waiting, done)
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

// The purge of a device model no device refers to is held after it locked the model, and a report
// with a new GPU of its name runs then.
func TestAReportWithANewGPUOfAModelBeingPurgedStoresItsModel(t *testing.T) {
	f := newEnvironment(t)
	l, _ := f.acquire(t, "worker-1")
	now := time.Now()
	a := gpu("gpu-0", "a", "H100", 80*gib)
	f.send(t, l, now, devices(a, gpu("gpu-1", "b", "A100", 80*gib)))
	if _, err := f.pool.Exec(t.Context(), `DELETE FROM agent_devices WHERE device_uuid = 'b'`); err != nil {
		t.Fatal(err)
	}
	store, ctx := devicemodelstoretest.New(t, f.pool), superadminContext(t)
	purged := f.model(t, "A100")

	hold, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(t.Context())) }()
	// The purge stops at the names of the model, which go with its row.
	if _, err := hold.Exec(t.Context(), `SELECT 1 FROM device_model_names WHERE device_model_id = $1 FOR UPDATE`, purged.UUID()); err != nil {
		t.Fatal(err)
	}
	monitor, done := f.monitor(t), make(chan error, 2)
	go func() {
		_, err := store.Purge(ctx, purged)
		done <- err
	}()
	untilWaiting(t, monitor, 1, done)
	r := f.report(now.Add(time.Minute))
	r.DeviceList = devices(a, gpu("gpu-2", "c", "A100", 80*gib))
	go func() {
		_, err := f.agents.ReportFromEnvironment(context.WithoutCancel(t.Context()), f.write(l), r)
		done <- err
	}()
	untilWaiting(t, monitor, 2, done)
	if err := hold.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	want(t, f.stored(t), "gpu-0 a H100 80 true", "gpu-2 c A100 80 true")
}
