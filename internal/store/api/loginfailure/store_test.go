package loginfailurestore_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	loginfailurestore "github.com/lablup/backend.ai/internal/store/api/loginfailure"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

const allowed = 3

func newStore(t *testing.T) (*loginfailurestore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	s, err := loginfailurestore.New(loginfailurestore.Deps{
		Pools:  db.NewPools(pool, nil, nil, ""),
		Policy: loginfailure.Policy{BlockDuration: time.Hour, AllowedFailCount: allowed},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func name() string {
	s := uuid.Must(uuid.NewV7()).String()
	return "u" + s[len(s)-8:] + "@example.com"
}

func record(t *testing.T, s *loginfailurestore.Store, n string, times int) {
	t.Helper()
	for range times {
		if err := s.RecordFailure(t.Context(), n); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheAllowedCountOfFailuresBlocksTheName(t *testing.T) {
	s, _ := newStore(t)
	n := name()
	record(t, s, n, allowed-1)
	if err := s.Check(t.Context(), n); err != nil {
		t.Fatalf("check after %d failures = %v, want none", allowed-1, err)
	}
	record(t, s, n, 1)
	if err := s.Check(t.Context(), n); !errors.Is(err, loginfailure.ErrBlocked) {
		t.Fatalf("check after %d failures = %v, want blocked", allowed, err)
	}
	if err := s.Check(t.Context(), name()); err != nil {
		t.Fatalf("check of another name = %v, want none", err)
	}
}

func TestAFailureOfABlockedNameDoesNotExtendTheBlock(t *testing.T) {
	s, pool := newStore(t)
	n := name()
	record(t, s, n, allowed)
	var before time.Time
	if err := pool.QueryRow(t.Context(), `SELECT expires_at FROM login_failures WHERE login_name = $1`, n).Scan(&before); err != nil {
		t.Fatal(err)
	}
	record(t, s, n, 1)
	var after time.Time
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT expires_at, fail_count FROM login_failures WHERE login_name = $1`, n).Scan(&after, &count); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) || count != allowed+1 {
		t.Fatalf("expires_at = %v (was %v), count = %d, want the same time and %d", after, before, count, allowed+1)
	}
}

func TestAnExpiredCountIsForgotten(t *testing.T) {
	s, pool := newStore(t)
	n := name()
	if _, err := pool.Exec(t.Context(), `INSERT INTO login_failures (login_name, fail_count, expires_at) VALUES ($1, $2, now() - interval '1 second')`, n, allowed); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(t.Context(), n); err != nil {
		t.Fatalf("check of an expired block = %v, want none", err)
	}
	record(t, s, n, 1)
	var count int
	if err := pool.QueryRow(t.Context(), `SELECT fail_count FROM login_failures WHERE login_name = $1`, n).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count after an expired block = %d, want 1", count)
	}
}

func TestClearEndsTheBlock(t *testing.T) {
	s, _ := newStore(t)
	n := name()
	record(t, s, n, allowed)
	if err := s.Clear(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(t.Context(), n); err != nil {
		t.Fatalf("check after clear = %v, want none", err)
	}
}

func TestPolicyValidation(t *testing.T) {
	for name, p := range map[string]loginfailure.Policy{
		"short block": {BlockDuration: time.Millisecond, AllowedFailCount: 1},
		"no count":    {BlockDuration: time.Minute, AllowedFailCount: -1},
	} {
		if _, err := loginfailurestore.New(loginfailurestore.Deps{Pools: db.NewPools(nil, nil, nil, ""), Policy: p}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
