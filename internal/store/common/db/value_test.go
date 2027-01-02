package db_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestValueRejected(t *testing.T) {
	var environ map[string]string
	typed := json.Unmarshal([]byte(`{"A":1}`), &environ)
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"a text too long":        {err: &pgconn.PgError{Code: "22001"}, want: true},
		"a check violation":      {err: &pgconn.PgError{Code: "23514"}, want: true},
		"a JSON of a wrong type": {err: typed, want: true},
		"a deadlock":             {err: &pgconn.PgError{Code: "40P01"}},
		"a foreign key":          {err: &pgconn.PgError{Code: "23503"}},
		"a lost connection":      {err: errors.New("connection reset")},
		"none":                   {},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.err
			if err != nil {
				err = fmt.Errorf("write: %w", err)
			}
			if got := db.ValueRejected(err); got != c.want {
				t.Errorf("ValueRejected(%v) = %t, want %t", err, got, c.want)
			}
		})
	}
}
