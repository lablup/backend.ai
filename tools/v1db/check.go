package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// hidden is printed in place of a secret, such as a password, a hash or a key.
const hidden = "<hidden>"

// isSecret reports whether a value of column, or a JSON value that holds text, is a secret that
// is not written to a log.
func isSecret(column, text string) bool {
	for _, word := range []string{"password", "secret", "token", "private_key", "totp_key", "_hash"} {
		if strings.Contains(column, word) || strings.Contains(text, `"`+word) {
			return true
		}
	}
	return false
}

// shown is key with the values of its secrets hidden.
func shown(key values) values {
	out := make(values, len(key))
	for column, v := range key {
		out[column] = v
		if isSecret(column, "") {
			out[column] = hidden
		}
	}
	return out
}

// checker compares the wants of a row with the database. now is the time of the run that added it.
type checker struct {
	pool    *pgxpool.Pool
	now     time.Time
	secrets []string
}

// checkRow reports every want of r that the database does not meet, and a row with no want.
func checkRow(ctx context.Context, pool *pgxpool.Pool, r row, now time.Time) error {
	if len(r.want) == 0 {
		return errors.New("the row has no want")
	}
	c := checker{pool: pool, now: now, secrets: r.secrets}
	errs := make([]error, len(r.want))
	for i, w := range r.want {
		errs[i] = c.check(ctx, w)
	}
	return errors.Join(errs...)
}

// found is the rows of a table that a key finds.
type found struct {
	from string
	args []any
	n    int
}

func (c checker) check(ctx context.Context, w want) error {
	f, err := c.find(ctx, w.table, w.key)
	if err != nil {
		return err
	}
	wantN := 1
	if w.gone != "" {
		wantN = 0
	}
	if f.n != wantN {
		return fmt.Errorf("%d rows of %s with %v, want %d", f.n, w.table, shown(w.key), wantN)
	}
	var errs []error
	for _, column := range slices.Sorted(maps.Keys(w.values)) {
		value, err := c.resolve(ctx, w.values[column])
		if err != nil {
			return err
		}
		args := slices.Clone(f.args)
		cond, err := condition(column, value, &args)
		if err != nil {
			return err
		}
		query := fmt.Sprintf("SELECT coalesce(to_jsonb(%s), 'null')::text, coalesce(%s, false) %s",
			pgx.Identifier{column}.Sanitize(), cond, f.from)
		var got string
		var same bool
		if err := c.pool.QueryRow(ctx, query, args...).Scan(&got, &same); err != nil {
			return fmt.Errorf("%s.%s: %w", w.table, column, err)
		}
		if !same {
			// A secret is not written to a log, not even one of a test.
			if slices.Contains(c.secrets, column) || isSecret(column, got+fmt.Sprint(value)) {
				got, value = hidden, hidden
			}
			errs = append(errs, fmt.Errorf("%s.%s = %s, want %v", w.table, column, got, value))
		}
	}
	return errors.Join(errs...)
}

func (c checker) find(ctx context.Context, table string, key values) (found, error) {
	var conds []string
	var args []any
	for _, column := range slices.Sorted(maps.Keys(key)) {
		value, err := c.resolve(ctx, key[column])
		if err != nil {
			return found{}, err
		}
		cond, err := condition(column, value, &args)
		if err != nil {
			return found{}, err
		}
		conds = append(conds, cond)
	}
	f := found{
		from: fmt.Sprintf("FROM %s WHERE %s", pgx.Identifier{"public", table}.Sanitize(), strings.Join(conds, " AND ")),
		args: args,
	}
	if err := c.pool.QueryRow(ctx, "SELECT count(*) "+f.from, f.args...).Scan(&f.n); err != nil {
		return found{}, fmt.Errorf("find in %s: %w", table, err)
	}
	return f, nil
}

// resolve is the value v stands for: the time of an ago, or the column a ref follows as text.
func (c checker) resolve(ctx context.Context, v any) (any, error) {
	r, ok := v.(ref)
	if !ok {
		return at(v, c.now), nil
	}
	f, err := c.find(ctx, r.table, r.key)
	if err != nil {
		return nil, err
	}
	if f.n != 1 {
		return nil, fmt.Errorf("%d rows of %s with %v, want 1", f.n, r.table, shown(r.key))
	}
	var s *string
	query := fmt.Sprintf("SELECT %s::text %s", pgx.Identifier{r.column}.Sanitize(), f.from)
	if err := c.pool.QueryRow(ctx, query, f.args...).Scan(&s); err != nil {
		return nil, fmt.Errorf("%s.%s: %w", r.table, r.column, err)
	}
	if s == nil {
		return nil, fmt.Errorf("%s.%s with %v is NULL", r.table, r.column, shown(r.key))
	}
	return *s, nil
}

// condition is the SQL that column holds value, and appends the parameter it uses to args. The
// value is sent as the row values are; values, []values and []any are JSON, so a json column compares too.
func condition(column string, value any, args *[]any) (string, error) {
	name := pgx.Identifier{column}.Sanitize()
	switch v := value.(type) {
	case nil:
		return name + " IS NULL", nil
	case values, []values, []any:
		b, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		*args = append(*args, string(b))
		return fmt.Sprintf("to_jsonb(%s) = $%d::jsonb", name, len(*args)), nil
	default:
		*args = append(*args, v)
		return fmt.Sprintf("%s = $%d", name, len(*args)), nil
	}
}
