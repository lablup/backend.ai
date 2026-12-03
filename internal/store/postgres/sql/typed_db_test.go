package sql_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

type rowField struct{}

func (rowField) FieldType() entity.Type { return "row_field" }

// TestIDsThroughTheDriver reads and writes entity.ID and entity.FieldID with pgx: one value,
// a nullable column through a pointer, an array and a NULL read into a plain id.
func TestIDsThroughTheDriver(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE typed_rows (id uuid PRIMARY KEY, owner_id uuid, field_id uuid NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	a := entity.NewID[entity.DomainKind](uuid.MustParse("00000000-0000-7000-8000-00000000000a"))
	b := entity.NewID[entity.DomainKind](uuid.MustParse("00000000-0000-7000-8000-00000000000b"))
	owner := entity.NewID[entity.UserKind](uuid.MustParse("00000000-0000-7000-8000-0000000000c1"))
	field := entity.NewFieldID[rowField](uuid.MustParse("00000000-0000-7000-8000-0000000000f1"))
	var noOwner *entity.UserID

	insert := `INSERT INTO typed_rows (id, owner_id, field_id) VALUES ($1, $2, $3)`
	if _, err := tx.Exec(ctx, insert, a, &owner, field); err != nil {
		t.Fatalf("insert with an owner: %v", err)
	}
	if _, err := tx.Exec(ctx, insert, b, noOwner, field); err != nil {
		t.Fatalf("insert without an owner: %v", err)
	}

	t.Run("one value", func(t *testing.T) {
		var got entity.DomainID
		var gotField entity.FieldID[rowField]
		if err := tx.QueryRow(ctx, `SELECT id, field_id FROM typed_rows WHERE id = $1`, a).Scan(&got, &gotField); err != nil {
			t.Fatal(err)
		}
		if got != a || gotField != field {
			t.Errorf("got %v and %v", got, gotField)
		}
	})

	t.Run("nullable column through a pointer", func(t *testing.T) {
		var withOwner, without *entity.UserID
		if err := tx.QueryRow(ctx, `SELECT owner_id FROM typed_rows WHERE id = $1`, a).Scan(&withOwner); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `SELECT owner_id FROM typed_rows WHERE id = $1`, b).Scan(&without); err != nil {
			t.Fatal(err)
		}
		if withOwner == nil || *withOwner != owner || without != nil {
			t.Errorf("with %v, without %v", withOwner, without)
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM typed_rows WHERE owner_id IS NOT DISTINCT FROM $1`, noOwner).Scan(&count); err != nil || count != 1 {
			t.Errorf("a nil pointer argument is NULL: count %d, err %v", count, err)
		}
	})

	t.Run("array", func(t *testing.T) {
		var got []entity.DomainID
		rows, err := tx.Query(ctx, `SELECT id FROM typed_rows WHERE id = ANY($1::uuid[]) ORDER BY id`, []entity.DomainID{b, a})
		if err != nil {
			t.Fatal(err)
		}
		got, err = pgx.CollectRows(rows, pgx.RowTo[entity.DomainID])
		if err != nil || !slices.Equal(got, []entity.DomainID{a, b}) {
			t.Errorf("rows %v, err %v", got, err)
		}
		var echoed []entity.DomainID
		if err := tx.QueryRow(ctx, `SELECT $1::uuid[]`, []entity.DomainID{a, b}).Scan(&echoed); err != nil || !slices.Equal(echoed, []entity.DomainID{a, b}) {
			t.Errorf("array column %v, err %v", echoed, err)
		}
		var fields []entity.FieldID[rowField]
		if err := tx.QueryRow(ctx, `SELECT $1::uuid[]`, []entity.FieldID[rowField]{field}).Scan(&fields); err != nil || len(fields) != 1 || fields[0] != field {
			t.Errorf("field id array %v, err %v", fields, err)
		}
	})

	t.Run("NULL read into an id is an error", func(t *testing.T) {
		var id entity.DomainID
		err := tx.QueryRow(ctx, `SELECT owner_id FROM typed_rows WHERE id = $1`, b).Scan(&id)
		if !errors.Is(err, entity.ErrNullID) {
			t.Errorf("id: err = %v", err)
		}
		var fid entity.FieldID[rowField]
		err = tx.QueryRow(ctx, `SELECT NULL::uuid`).Scan(&fid)
		if !errors.Is(err, entity.ErrNullID) {
			t.Errorf("field id: err = %v", err)
		}
	})
}
