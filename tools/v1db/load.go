package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// area is the rows of one area of the data, in one file named after it.
type area struct {
	name string
	rows []row
}

// row is one row of a v1 table and what the migrations make of it.
type row struct {
	// name is unique in the area.
	name   string
	table  string
	values values
	// late is the columns set after every row is added, for two rows that refer to each other.
	late values
	// only is the schema the row is added to, or empty for both.
	only schemaKind
	// secrets is the columns whose values a failed want does not print.
	secrets []string
	want    []want
}

// values is column name → value.
type values map[string]any

// ago is a time that long before the run. A row and a want of one run take the same time. Inside
// values, []values and []any it is that time as JSON writes it.
type ago time.Duration

// MarshalJSON rejects an ago that at did not replace, which JSON would write as a number.
func (a ago) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("ago %s in a type that holds no time: use values, []values or []any", time.Duration(a))
}

// ref is, in the key or the values of a want, the column of the one row of table that key finds. It
// follows a link to an id that a migration makes; a ref in key follows the next link.
type ref struct {
	table  string
	column string
	key    values
}

// MarshalJSON rejects a ref in a JSON value, which check does not resolve and JSON would write as {}.
func (r ref) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("ref to %s.%s in a JSON value: a ref is the whole value of a column", r.table, r.column)
}

// want is what one row of a v2 table is after the migrations. key finds the row; exactly one row
// must match it, or none when gone says why the row does not exist.
type want struct {
	table  string
	key    values
	values values
	gone   string
}

// areas lists the areas in the order their rows are added: a row comes after the rows it refers to.
func areas() []area {
	return []area{
		resourcePolicyArea(),
		domainArea(),
		globalEntityArea(),
		userArea(),
		projectArea(),
		keypairArea(),
		roleArea(),
		sessionOwnerArea(),
		resourceGroupArea(),
		usageArea(),
		sessionLinkArea(),
		sessionArea(),
		sessionDependencyArea(),
		registryArea(),
		imageArea(),
		artifactArea(),
		storageVolumeArea(),
		vfolderArea(),
		deploymentArea(),
		presetArea(),
		modelCardArea(),
		storedMountArea(),
		sessionTemplateArea(),
		updatePermissionArea(),
	}
}

type target struct {
	schema schemaKind
	ddl    string
	areas  []area
	// bulk is the bulk size added after the areas, or nil.
	bulk *bulkSize
	// now is the time of the run that ago counts from.
	now time.Time
}

// load makes the schema of t and adds the rows of its areas and its bulk rows in one transaction,
// and returns the number of rows of the areas. A database that has a table is left as it is and rejected.
func load(ctx context.Context, conn *pgx.Conn, t target) (int, error) {
	var n int
	var later []added
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := checkEmpty(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, t.ddl); err != nil {
			return fmt.Errorf("make the schema: %w", err)
		}
		for _, a := range t.areas {
			for _, r := range a.rows {
				if r.only != "" && r.only != t.schema {
					continue
				}
				ctid, err := insert(ctx, tx, r, t.now)
				if err != nil {
					return fmt.Errorf("add the row %q of the area %s: %w", r.name, a.name, err)
				}
				if len(r.late) > 0 {
					later = append(later, added{area: a.name, row: r, ctid: ctid})
				}
				n++
			}
		}
		for _, l := range later {
			if err := update(ctx, tx, l, t.now); err != nil {
				return fmt.Errorf("set the late columns of the row %q of the area %s: %w", l.row.name, l.area, err)
			}
		}
		if t.bulk != nil {
			return insertBulk(ctx, tx, *t.bulk)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

func checkEmpty(ctx context.Context, tx pgx.Tx) error {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND n.nspname NOT IN ('pg_catalog', 'information_schema')
  AND n.nspname NOT LIKE 'pg\_%'`).Scan(&n)
	if err != nil {
		return fmt.Errorf("count the tables: %w", err)
	}
	if n > 0 {
		return fmt.Errorf("the database has %d tables or views: give an empty database", n)
	}
	return nil
}

// added is a row in the database that has late columns.
type added struct {
	area string
	row  row
	ctid string
}

// insert adds r and returns its ctid. The table is in the public schema: the schema file empties
// search_path.
func insert(ctx context.Context, tx pgx.Tx, r row, now time.Time) (string, error) {
	columns := slices.Sorted(maps.Keys(r.values))
	names := make([]string, len(columns))
	params := make([]string, len(columns))
	args := make([]any, len(columns))
	for i, c := range columns {
		names[i] = pgx.Identifier{c}.Sanitize()
		params[i] = fmt.Sprintf("$%d", i+1)
		args[i] = at(r.values[c], now)
	}
	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) RETURNING ctid::text",
		pgx.Identifier{"public", r.table}.Sanitize(), strings.Join(names, ", "), strings.Join(params, ", "))
	var ctid string
	err := tx.QueryRow(ctx, query, args...).Scan(&ctid)
	return ctid, err
}

func update(ctx context.Context, tx pgx.Tx, a added, now time.Time) error {
	columns := slices.Sorted(maps.Keys(a.row.late))
	sets := make([]string, len(columns))
	args := []any{a.ctid}
	for i, c := range columns {
		args = append(args, at(a.row.late[c], now))
		sets[i] = fmt.Sprintf("%s = $%d", pgx.Identifier{c}.Sanitize(), len(args))
	}
	query := fmt.Sprintf("UPDATE %s SET %s WHERE ctid = $1::text::tid",
		pgx.Identifier{"public", a.row.table}.Sanitize(), strings.Join(sets, ", "))
	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return err
	}
	if n := tag.RowsAffected(); n != 1 {
		return fmt.Errorf("%d rows updated, want 1", n)
	}
	return nil
}

// daysAgo is the date that many days before the run, in a date column or in JSON.
type daysAgo int

func (d daysAgo) date(now time.Time) string {
	return now.UTC().AddDate(0, 0, -int(d)).Format(time.DateOnly)
}

// MarshalJSON rejects a daysAgo that at did not replace, as ago does.
func (d daysAgo) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("daysAgo %d in a type that holds no date: use values, []values or []any", int(d))
}

// at is v with every ago replaced by its time.
func at(v any, now time.Time) any {
	if d, ok := v.(ago); ok {
		return now.Add(-time.Duration(d))
	}
	return nested(v, now)
}

// nested is at for a value in JSON. Its times are in UTC to the microsecond, which PostgreSQL keeps.
func nested(v any, now time.Time) any {
	switch x := v.(type) {
	case ago:
		return now.Add(-time.Duration(x)).UTC().Truncate(time.Microsecond)
	case daysAgo:
		return x.date(now)
	case values:
		out := make(values, len(x))
		for k, e := range x {
			out[k] = nested(e, now)
		}
		return out
	case []values:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = nested(e, now)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = nested(e, now)
		}
		return out
	default:
		return v
	}
}
