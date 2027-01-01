package globalsettings

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/globalsettings/internal/sqlgen"
)

// entityType is the entity type of the errors of a read.
const entityType entity.Type = "global_settings"

// Values are the global values as the row holds them.
type Values struct {
	MaxAccessTokenLifetimeDays int
	UpdatedAt                  time.Time
}

// Reader reads the global values. Build it with New.
type Reader struct{ q *sqlgen.Queries }

// New returns the Reader.
func New() *Reader { return &Reader{q: sqlgen.New()} }

// Read returns the global values in the transaction of the caller.
func (r *Reader) Read(ctx context.Context, tx pgx.Tx) (Values, error) {
	row, found, err := db.Optional(r.q.GetGlobalSettings(ctx, tx))
	if err != nil {
		return Values{}, db.TranslateError(err, entityType, errcode.Read)
	}
	if !found {
		return Values{}, errors.New("global_settings has no row")
	}
	return Values{MaxAccessTokenLifetimeDays: int(row.MaxAccessTokenLifetimeDays), UpdatedAt: row.UpdatedAt.Time}, nil
}
