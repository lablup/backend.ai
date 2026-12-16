package workeragent_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
)

func TestMarkLostSetsSilentAgentsOnly(t *testing.T) {
	pool := dbtest.New(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	silent, fresh := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for id, at := range map[uuid.UUID]time.Time{silent: now.Add(-time.Hour), fresh: now} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at)
			VALUES ('node', $1, 'agent', $2, 'alive', $3)`, id.String(), id, at); err != nil {
			t.Fatal(err)
		}
	}
	s, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.MarkLost(t.Context(), now.Add(-time.Minute), 10)
	if err != nil || n != 1 {
		t.Fatalf("MarkLost = %d, %v, want 1", n, err)
	}
	state := func(id uuid.UUID) (string, time.Time) {
		var st string
		var at time.Time
		if err := pool.QueryRow(t.Context(), `SELECT observed_state, observed_at FROM runtime_objects WHERE target_id = $1`, id).Scan(&st, &at); err != nil {
			t.Fatal(err)
		}
		return st, at
	}
	if st, at := state(silent); st != "lost" || !at.Equal(now.Add(-time.Hour)) {
		t.Fatalf("silent agent = %s at %s, want lost with its observed_at kept", st, at)
	}
	if st, _ := state(fresh); st != "alive" {
		t.Fatalf("fresh agent = %s, want alive", st)
	}
	var rows int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_observations WHERE target_id = $1 AND observed_state = 'lost'`, silent).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("observation rows = %d, %v, want 1", rows, err)
	}
	if n, err = s.MarkLost(t.Context(), now.Add(-time.Minute), 10); err != nil || n != 0 {
		t.Fatalf("second MarkLost = %d, %v, want 0", n, err)
	}
}
