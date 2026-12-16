package workerhistoryimport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/historyimport/internal/sqlgen"
)

// Store copies the old histories. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker history import store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// Position returns where the copy of the source stopped; the zero position when it has not
// started.
func (s *Store) Position(ctx context.Context, source history.Source) (history.ImportPosition, error) {
	row, err := s.q.GetImport(ctx, s.pool, string(source))
	if errors.Is(err, pgx.ErrNoRows) {
		return history.ImportPosition{}, nil
	}
	if err != nil {
		return history.ImportPosition{}, fmt.Errorf("read the position of %s: %w", source, err)
	}
	p := history.ImportPosition{Skipped: row.Skipped, Completed: row.CompletedAt.Valid}
	if row.CreatedAt.Valid && row.ID.Valid {
		p.CreatedAt, p.ID = row.CreatedAt.Time, row.ID.UUID
	}
	return p, nil
}

// Batch is a batch of one source: the rows to copy, the number of rows read that were left out,
// the position of the last row read and whether the source has no row left.
type Batch struct {
	Rows    []history.Imported
	Skipped int
	Last    history.ImportPosition
	Done    bool
}

// Save writes the rows of the batch and the position in one transaction.
func (s *Store) Save(ctx context.Context, source history.Source, b Batch) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if len(b.Rows) > 0 {
			if err := s.q.InsertImported(ctx, tx, insertParams(b.Rows)); err != nil {
				return err
			}
		}
		save := sqlgen.SaveImportParams{
			Source:    string(source),
			CreatedAt: pgtype.Timestamptz{Time: b.Last.CreatedAt, Valid: true},
			ID:        uuid.NullUUID{UUID: b.Last.ID, Valid: true},
			Skipped:   int64(b.Skipped),
		}
		if b.Done {
			save.CompletedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
		}
		return s.q.SaveImport(ctx, tx, save)
	})
	if err != nil {
		return fmt.Errorf("save a batch of %s: %w", source, err)
	}
	return nil
}

func insertParams(rows []history.Imported) sqlgen.InsertImportedParams {
	var p sqlgen.InsertImportedParams
	for _, r := range rows {
		p.Ids = append(p.Ids, r.ID)
		p.CreatedAts = append(p.CreatedAts, pgtype.Timestamptz{Time: r.CreatedAt, Valid: true})
		p.UpdatedAts = append(p.UpdatedAts, pgtype.Timestamptz{Time: r.UpdatedAt, Valid: true})
		p.TargetTypes = append(p.TargetTypes, string(r.TargetType))
		p.TargetIds = append(p.TargetIds, r.TargetID)
		p.FromStates = append(p.FromStates, deref(r.From))
		p.ToStates = append(p.ToStates, r.To)
		p.Phases = append(p.Phases, deref(r.Phase))
		p.Results = append(p.Results, string(r.Result))
		p.ErrorCodes = append(p.ErrorCodes, deref(r.ErrorCode))
		p.Messages = append(p.Messages, deref(r.Message))
		p.Attempts = append(p.Attempts, r.Attempts)
		p.SubSteps = append(p.SubSteps, string(r.SubSteps))
	}
	return p
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// after is the position the read starts after: the last row copied, or past the newest row.
func after(p history.ImportPosition) (pgtype.Timestamptz, uuid.UUID) {
	if p.CreatedAt.IsZero() {
		return pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true}, uuid.Max
	}
	return pgtype.Timestamptz{Time: p.CreatedAt, Valid: true}, p.ID
}

// Read returns up to batch rows of the source after the position, not older than since,
// newest first.
func (s *Store) Read(ctx context.Context, source history.Source, since time.Time, pos history.ImportPosition, batch int) ([]history.Legacy, error) {
	at, id := after(pos)
	since0 := pgtype.Timestamptz{Time: since, Valid: true}
	limit := int32(min(batch, 1<<30))
	var (
		out []history.Legacy
		err error
	)
	switch source {
	case history.SourceSession:
		var rows []sqlgen.ReadSessionHistoryRow
		rows, err = s.q.ReadSessionHistory(ctx, s.pool, sqlgen.ReadSessionHistoryParams{Since: since0, AfterCreatedAt: at, AfterID: id, Batch: limit})
		for _, r := range rows {
			out = append(out, legacy(r.ID, r.TargetID, r.Category, r.Phase, r.FromStatus, r.ToStatus, r.Result, r.ErrorCode, r.Message, r.SubSteps, r.Attempts, r.CreatedAt, r.UpdatedAt))
		}
	case history.SourceKernel:
		var rows []sqlgen.ReadKernelHistoryRow
		rows, err = s.q.ReadKernelHistory(ctx, s.pool, sqlgen.ReadKernelHistoryParams{Since: since0, AfterCreatedAt: at, AfterID: id, Batch: limit})
		for _, r := range rows {
			out = append(out, legacy(r.ID, r.TargetID, r.Category, r.Phase, r.FromStatus, r.ToStatus, r.Result, r.ErrorCode, r.Message, r.SubSteps, r.Attempts, r.CreatedAt, r.UpdatedAt))
		}
	case history.SourceDeployment:
		var rows []sqlgen.ReadDeploymentHistoryRow
		rows, err = s.q.ReadDeploymentHistory(ctx, s.pool, sqlgen.ReadDeploymentHistoryParams{Since: since0, AfterCreatedAt: at, AfterID: id, Batch: limit})
		for _, r := range rows {
			out = append(out, legacy(r.ID, r.TargetID, r.Category, r.Phase, r.FromStatus, r.ToStatus, r.Result, r.ErrorCode, r.Message, r.SubSteps, r.Attempts, r.CreatedAt, r.UpdatedAt))
		}
	case history.SourceRoute:
		var rows []sqlgen.ReadRouteHistoryRow
		rows, err = s.q.ReadRouteHistory(ctx, s.pool, sqlgen.ReadRouteHistoryParams{Since: since0, AfterCreatedAt: at, AfterID: id, Batch: limit})
		for _, r := range rows {
			out = append(out, legacy(r.ID, r.TargetID, r.Category, r.Phase, r.FromStatus, r.ToStatus, r.Result, r.ErrorCode, r.Message, r.SubSteps, r.Attempts, r.CreatedAt, r.UpdatedAt))
		}
	case history.SourceReplicaGroup:
		var rows []sqlgen.ReadReplicaGroupHistoryRow
		rows, err = s.q.ReadReplicaGroupHistory(ctx, s.pool, sqlgen.ReadReplicaGroupHistoryParams{Since: since0, AfterCreatedAt: at, AfterID: id, Batch: limit})
		for _, r := range rows {
			out = append(out, legacy(r.ID, r.TargetID, r.Category, r.Phase, r.FromStatus, r.ToStatus, r.Result, r.ErrorCode, r.Message, r.SubSteps, r.Attempts, r.CreatedAt, r.UpdatedAt))
		}
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", source, err)
	}
	return out, nil
}

func legacy(id, target uuid.UUID, category, phase string, from, to pgtype.Text, result string, code pgtype.Text, message, steps string,
	attempts int32, created, updated pgtype.Timestamptz) history.Legacy {
	l := history.Legacy{
		ID: id, TargetID: target, Category: category, Phase: phase, Result: result, Message: message,
		Attempts: attempts, CreatedAt: created.Time, UpdatedAt: updated.Time,
	}
	if from.Valid {
		l.From = &from.String
	}
	if to.Valid {
		l.To = &to.String
	}
	if code.Valid {
		l.ErrorCode = &code.String
	}
	if steps != "" {
		l.SubSteps = []byte(steps)
	}
	return l
}

// EnsurePartitions creates the monthly partitions of transition_history, named
// transition_history_YYYY_MM, from the month of since through the month after now, in UTC.
func (s *Store) EnsurePartitions(ctx context.Context, since, now time.Time) error {
	month := time.Date(since.UTC().Year(), since.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(now.UTC().Year(), now.UTC().Month()+1, 1, 0, 0, 0, 0, time.UTC)
	for ; !month.After(last); month = month.AddDate(0, 1, 0) {
		name := "transition_history_" + month.Format("2006_01")
		found, err := s.q.PartitionExists(ctx, s.pool, "public."+name)
		if err != nil {
			return fmt.Errorf("look for the partition %s: %w", name, err)
		}
		if found != "" {
			continue
		}
		ddl := fmt.Sprintf("CREATE TABLE public.%s PARTITION OF public.transition_history FOR VALUES FROM ('%s 00:00:00+00') TO ('%s 00:00:00+00')",
			pgx.Identifier{name}.Sanitize(), month.Format(time.DateOnly), month.AddDate(0, 1, 0).Format(time.DateOnly))
		if _, err := s.pool.Exec(ctx, ddl); err != nil {
			return fmt.Errorf("create the partition %s: %w", name, err)
		}
	}
	return nil
}
