package postgres

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func IntervalDuration(i pgtype.Interval) time.Duration { return intervalDuration(i) }
