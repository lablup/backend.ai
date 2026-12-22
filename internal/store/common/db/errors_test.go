package db_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

const owner = "domain"

func TestTranslateErrorPassThrough(t *testing.T) {
	if got := db.TranslateError(nil, owner, errcode.Read); got != nil {
		t.Errorf("TranslateError(nil) = %v, want nil", got)
	}

	err := db.TranslateError(fmt.Errorf("get: %w", pgx.ErrNoRows), owner, errcode.Read)
	if !errors.Is(err, errcode.NotFound) || !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("TranslateError(ErrNoRows) = %v, want NotFound wrapping ErrNoRows", err)
	}
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != "domain_read_not-found" {
		t.Errorf("code = %v, want domain_read_not-found", err)
	}

	unknown := errors.New("unknown")
	if got := db.TranslateError(unknown, owner, errcode.Read); got != unknown {
		t.Errorf("TranslateError(unknown) = %v, want the error unchanged", got)
	}
}

func TestOptional(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name    string
		v       int
		err     error
		want    int
		found   bool
		wantErr error
	}{
		{"row", 7, nil, 7, true, nil},
		{"no rows", 0, fmt.Errorf("get: %w", pgx.ErrNoRows), 0, false, nil},
		{"other error", 3, boom, 0, false, boom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := db.Optional(tt.v, tt.err)
			if got != tt.want || found != tt.found || !errors.Is(err, tt.wantErr) {
				t.Errorf("Optional() = (%v, %v, %v), want (%v, %v, %v)", got, found, err, tt.want, tt.found, tt.wantErr)
			}
		})
	}
}

func TestTranslateErrorSQLState(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	setup := []string{
		"CREATE TABLE tr_parent (id int PRIMARY KEY)",
		"CREATE TABLE tr_child (id int PRIMARY KEY, parent_id int REFERENCES tr_parent (id), name text NOT NULL DEFAULT 'x', n int CHECK (n >= 0))",
		"INSERT INTO tr_parent (id) VALUES (1)",
		"INSERT INTO tr_child (id, parent_id) VALUES (1, 1)",
	}
	for _, q := range setup {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		sql  string
		op   errcode.Operation
		want errcode.Kind
	}{
		{"unique", "INSERT INTO tr_parent (id) VALUES (1)", errcode.Create, errcode.Conflict},
		{"foreign key on create", "INSERT INTO tr_child (id, parent_id) VALUES (2, 99)", errcode.Create, errcode.InvalidInput},
		{"foreign key on update", "UPDATE tr_child SET parent_id = 99", errcode.Update, errcode.InvalidInput},
		{"foreign key on soft delete", "DELETE FROM tr_parent WHERE id = 1", errcode.SoftDelete, errcode.Conflict},
		{"foreign key on purge", "DELETE FROM tr_parent WHERE id = 1", errcode.Purge, errcode.Conflict},
		{"check", "INSERT INTO tr_child (id, n) VALUES (3, -1)", errcode.Create, errcode.InvalidInput},
		{"not null", "INSERT INTO tr_child (id, name) VALUES (4, NULL)", errcode.Create, errcode.InvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql)
			if err == nil {
				t.Fatal("the statement did not fail")
			}
			got := db.TranslateError(err, owner, tt.op)
			if !errors.Is(got, tt.want) {
				t.Errorf("TranslateError() = %v, want kind %s", got, tt.want)
			}
			if !errors.Is(got, err) {
				t.Errorf("TranslateError() = %v, does not wrap the original error", got)
			}
		})
	}

	t.Run("syntax error is unchanged", func(t *testing.T) {
		_, err := pool.Exec(ctx, "SELEC 1")
		if err == nil {
			t.Fatal("the statement did not fail")
		}
		if got := db.TranslateError(err, owner, errcode.Read); got != err {
			t.Errorf("TranslateError() = %v, want the error unchanged", got)
		}
	})
}

func TestTranslateErrorMessagesOfTheSettingsChecks(t *testing.T) {
	cases := map[string]string{
		"ck_container_registries_settings_size":   "settings is over the size limit",
		"ck_container_registries_settings_object": "settings must be a JSON object",
		"ck_data_sources_config_size":             "config is over the size limit",
		"ck_data_sources_config_object":           "config must be a JSON object",
		"ck_container_registries_other":           "",
	}
	for constraint, msg := range cases {
		err := db.TranslateError(&pgconn.PgError{Code: "23514", ConstraintName: constraint}, owner, errcode.Update)
		var e *errcode.Error
		if !errors.As(err, &e) || e.Kind != errcode.InvalidInput || e.Msg != msg {
			t.Errorf("%s: %v", constraint, err)
		}
	}
}

// A NUL character is rejected by the database: 22021 in text, 22P05 in jsonb. It is the
// caller's input, so it is InvalidInput.
func TestTranslateErrorNUL(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE tr_nul (t text, j jsonb)"); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		sql  string
		arg  string
		code string
	}{
		{"text", "INSERT INTO tr_nul (t) VALUES ($1)", "a\x00b", "22021"},
		{"jsonb", "INSERT INTO tr_nul (j) VALUES ($1::jsonb)", `{"k":"a\u0000b"}`, "22P05"},
		{"jsonb unpaired high surrogate", "INSERT INTO tr_nul (j) VALUES ($1::jsonb)", `{"k":"\ud800"}`, "22P02"},
		{"jsonb unpaired low surrogate", "INSERT INTO tr_nul (j) VALUES ($1::jsonb)", `{"k":"\udc00"}`, "22P02"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql, tt.arg)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tt.code {
				t.Fatalf("error = %v, want SQLSTATE %s", err, tt.code)
			}
			if got := db.TranslateError(err, owner, errcode.Create); !errors.Is(got, errcode.InvalidInput) {
				t.Errorf("TranslateError() = %v, want InvalidInput", got)
			}
		})
	}
}

// TranslateErrorMsg gives the message of the constraint to a foreign key violation of a write,
// and nothing else.
func TestTranslateErrorMsg(t *testing.T) {
	messages := map[string]string{"fk_child_parent": "parent_id names a parent that does not exist"}
	fk := func(constraint string) error {
		return &pgconn.PgError{Code: "23503", ConstraintName: constraint}
	}
	tests := []struct {
		name    string
		err     error
		op      errcode.Operation
		want    errcode.Kind
		wantMsg string
	}{
		{"a constraint in the map", fk("fk_child_parent"), errcode.Create, errcode.InvalidInput, "parent_id names a parent that does not exist"},
		{"a constraint in the map on update", fk("fk_child_parent"), errcode.Update, errcode.InvalidInput, "parent_id names a parent that does not exist"},
		{"a constraint not in the map", fk("fk_other"), errcode.Create, errcode.InvalidInput, ""},
		{"soft delete is a conflict with no message", fk("fk_child_parent"), errcode.SoftDelete, errcode.Conflict, ""},
		{"purge is a conflict with no message", fk("fk_child_parent"), errcode.Purge, errcode.Conflict, ""},
		{"a unique violation has no message", &pgconn.PgError{Code: "23505", ConstraintName: "fk_child_parent"}, errcode.Create, errcode.Conflict, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := db.TranslateErrorMsg(tt.err, owner, tt.op, messages)
			if !errors.Is(got, tt.want) {
				t.Fatalf("TranslateErrorMsg() = %v, want kind %s", got, tt.want)
			}
			var ec *errcode.Error
			if !errors.As(got, &ec) || ec.Msg != tt.wantMsg {
				t.Errorf("message = %q, want %q", ec.Msg, tt.wantMsg)
			}
			if !errors.Is(got, tt.err) {
				t.Errorf("TranslateErrorMsg() = %v, does not wrap the original error", got)
			}
		})
	}
	if got := db.TranslateErrorMsg(nil, owner, errcode.Create, messages); got != nil {
		t.Errorf("TranslateErrorMsg(nil) = %v", got)
	}
}
