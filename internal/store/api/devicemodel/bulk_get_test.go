package devicemodelstore_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

// deviceModelReads counts the statements that read the device_models table.
type deviceModelReads struct{ n atomic.Int64 }

func (c *deviceModelReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "FROM device_models") {
		c.n.Add(1)
	}
	return ctx
}

func (*deviceModelReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestBulkGetReadsDeviceModelsWithAFixedNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	var ids []devicemodelentity.DeviceModelID
	for range 6 {
		ids = append(ids, e.add(t, deviceModelRow{name: "H100", memory: 1}))
	}
	reads := &deviceModelReads{}
	cfg := e.pool.Config()
	dbtest.Trace(cfg, reads)
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), traced)
	if err != nil {
		t.Fatal(err)
	}
	s := buildStore(t, traced, rbacstore.NewGate(rbacstore.NewReader(), singletons))
	count := func(list []devicemodelentity.DeviceModelID) int64 {
		reads.n.Store(0)
		res, err := s.BulkGet(e.reader, list)
		if err != nil || len(res.Successes) != len(list) {
			t.Fatalf("BulkGet = %+v, %v", res, err)
		}
		return reads.n.Load()
	}
	two := count(ids[:2])
	if six := count(ids); two == 0 || six != two {
		t.Errorf("statements of 2 device models = %d, of 6 = %d", two, six)
	}
}

// Every item of BulkGet is what Get answers for it: the value, or the error.
func TestBulkGetOfDeviceModelsAnswersAsGet(t *testing.T) {
	e := newEnv(t)
	vendor, generation := "nvidia", "Hopper"
	full := e.add(t, deviceModelRow{vendor: &vendor, generation: &generation, name: "H100", memory: 85899345920})
	bare := e.add(t, deviceModelRow{name: "A100", memory: 1})
	// A device model outside the public scope, which no role of that scope reads.
	var hidden devicemodelentity.DeviceModelID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO device_models (display_name, memory) VALUES ('hidden', 1) RETURNING id`).Scan(&hidden); err != nil {
		t.Fatal(err)
	}
	ids := []devicemodelentity.DeviceModelID{full, hidden, newID(uuid.Must(uuid.NewV7())), bare}
	for name, ctx := range map[string]context.Context{"superadmin": e.admin, "public reader": e.reader} {
		t.Run(name, func(t *testing.T) {
			res, err := e.store.BulkGet(ctx, ids)
			if err != nil {
				t.Fatal(err)
			}
			var found []devicemodel.DeviceModel
			failed := map[devicemodelentity.DeviceModelID]error{}
			for _, f := range res.Failed {
				failed[f.ID] = f.Err
			}
			for _, i := range ids {
				got, err := e.store.Get(ctx, i)
				if err == nil {
					found = append(found, got)
					continue
				}
				var one, many *errcode.Error
				if !errors.As(err, &one) || !errors.As(failed[i], &many) || one.Kind != many.Kind {
					t.Errorf("error of %v = %v, Get = %v", i, failed[i], err)
				}
			}
			if !reflect.DeepEqual(res.Successes, found) || len(found)+len(failed) != len(ids) {
				t.Errorf("successes = %+v, Get = %+v, failed = %v", res.Successes, found, failed)
			}
		})
	}
	if _, err := e.store.BulkGet(e.admin, []devicemodelentity.DeviceModelID{full, full}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an id twice = %v, want InvalidInput", err)
	}
}
