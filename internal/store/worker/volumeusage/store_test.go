package workervolumeusage_test

import (
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	workervolumeusage "github.com/lablup/backend.ai/internal/store/worker/volumeusage"
)

func TestUsagesAreStoredForTheRecordedComputationAlone(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	store, err := workervolumeusage.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	insert := func(name string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO storage_volumes (name) VALUES ($1)`, name); err != nil {
			t.Fatal(err)
		}
	}
	insert("vol1")
	insert("vol1")
	insert("vol2")
	targets := func() []storagevolume.UsageTarget {
		t.Helper()
		out, err := store.Targets(ctx, []string{"vol1", "vol3"})
		if err != nil || len(out) != 1 {
			t.Fatalf("Targets() = %v, %v, want one vol1", out, err)
		}
		return out
	}
	begin := func(op string) storagevolume.UsageTarget {
		t.Helper()
		v := targets()[0]
		if ok, err := store.Begin(ctx, v.ID, op); err != nil || !ok {
			t.Fatalf("Begin(%s) = %v, %v", op, ok, err)
		}
		return targets()[0]
	}
	// rows are the bytes and the transaction that wrote each row.
	rows := func() (map[string]int64, map[string]string) {
		t.Helper()
		r, err := pool.Query(ctx, `SELECT quota_scope_id, used_bytes, xmin::text FROM storage_volume_quota_scope_usages`)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		sizes, versions := map[string]int64{}, map[string]string{}
		for r.Next() {
			var scope, version string
			var size int64
			if err := r.Scan(&scope, &size, &version); err != nil {
				t.Fatal(err)
			}
			sizes[scope], versions[scope] = size, version
		}
		if err := r.Err(); err != nil {
			t.Fatal(err)
		}
		return sizes, versions
	}
	objects := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM runtime_objects WHERE external_kind = 'storage_operation'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	save := func(v storagevolume.UsageTarget, at time.Time, sizes map[string]int64) bool {
		t.Helper()
		stored, err := store.Save(ctx, v, storagevolume.ScopeUsages{ComputedAt: at, Bytes: sizes})
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	a, b, c := "user:"+uuid.Must(uuid.NewV7()).String(), "user:"+uuid.Must(uuid.NewV7()).String(), "project:"+uuid.Must(uuid.NewV7()).String()
	at := time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)

	first := begin("refresh_usage:vol1:2027-01-15T08:00:00Z")
	if ok, err := store.Begin(ctx, first.ID, "refresh_usage:vol1:2027-01-15T08:00:01Z"); err != nil || ok {
		t.Fatalf("a second computation began: %v, %v", ok, err)
	}
	if n := objects(); n != 1 {
		t.Fatalf("%d runtime objects, want 1", n)
	}
	save(first, at, map[string]int64{a: 1, b: 2})
	sizes, before := rows()
	if !maps.Equal(sizes, map[string]int64{a: 1, b: 2}) || objects() != 0 || targets()[0].OperationID != "" {
		t.Fatalf("after the first: %v, %d objects, %q", sizes, objects(), targets()[0].OperationID)
	}

	// The same bytes are left as they are, a changed one is written and a gone one deleted.
	second := begin("refresh_usage:vol1:2027-01-15T08:05:00Z")
	save(second, at.Add(5*time.Minute), map[string]int64{a: 1, c: 3})
	sizes, after := rows()
	if !maps.Equal(sizes, map[string]int64{a: 1, c: 3}) || after[a] != before[a] {
		t.Fatalf("after the second: %v, version of the unchanged row %s, was %s", sizes, after[a], before[a])
	}

	// An older result, and one of a computation that is not recorded, are not stored.
	third := begin("refresh_usage:vol1:2027-01-15T08:10:00Z")
	if save(third, at, map[string]int64{a: 100}) || save(second, at.Add(time.Hour), map[string]int64{a: 200}) {
		t.Fatal("Save reports an old result or one of a computation that is not recorded as stored")
	}
	if sizes, _ = rows(); !maps.Equal(sizes, map[string]int64{a: 1, c: 3}) || targets()[0].OperationID != "" {
		t.Fatalf("after an old result: %v", sizes)
	}

	fourth := begin("refresh_usage:vol1:2027-01-15T08:15:00Z")
	if err := store.End(ctx, fourth.ID, fourth.OperationID); err != nil {
		t.Fatal(err)
	}
	if targets()[0].OperationID != "" || objects() != 0 {
		t.Fatalf("after End: %q, %d objects", targets()[0].OperationID, objects())
	}
	fifth := begin("refresh_usage:vol1:2027-01-15T08:20:00Z")
	save(fifth, at.Add(20*time.Minute), map[string]int64{})
	if sizes, _ = rows(); len(sizes) != 0 {
		t.Fatalf("after an empty result: %v", sizes)
	}
}
