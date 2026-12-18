package db

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// SQLSTATE codes TranslateError maps.
const (
	sqlstateNotNull    = "23502"
	sqlstateForeignKey = "23503"
	sqlstateUnique     = "23505"
	sqlstateCheck      = "23514"
	// A NUL character in a text value, an invalid text representation (such as an unpaired
	// surrogate in a jsonb value) and a NUL character in a jsonb value.
	sqlstateInvalidByte    = "22021"
	sqlstateInvalidText    = "22P02"
	sqlstateUntranslatable = "22P05"
)

// The suffixes of the CHECK constraints of a `settings` column (migrations/AGENTS.md,
// "Entity extension settings"): `ck_<table>_settings_object` and `ck_<table>_settings_size`.
const (
	settingsObjectCheck = "_settings_object"
	settingsSizeCheck   = "_settings_size"
)

// Optional reads the result of a `:one` query that may match no row, as
// db.Optional(q.Select(ctx, ...)). pgx.ErrNoRows gives (zero, false, nil);
// another error passes through.
func Optional[T any](v T, err error) (T, bool, error) {
	var zero T
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	return v, true, nil
}

// TranslateError turns a database error of an operation on owner into an errcode
// error that wraps err. It maps nil to nil, pgx.ErrNoRows to NotFound, unique
// violation to Conflict, foreign key violation to Conflict for SoftDelete and Purge
// (the row is still referenced) and to InvalidInput for the other operations, and
// check and not-null violation, a NUL character in a text or jsonb value and an invalid text
// representation (SQLSTATE 22P02: an invalid enum value or uuid text, an unpaired surrogate in a
// jsonb value) to InvalidInput. The last applies to every entity. Any other error is returned unchanged.
func TranslateError(err error, owner entity.Type, op errcode.Operation) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errcode.NewEntity(owner, op, errcode.NotFound).Wrap(err)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch pgErr.Code {
	case sqlstateUnique:
		return errcode.NewEntity(owner, op, errcode.Conflict).Wrap(err)
	case sqlstateForeignKey:
		if op == errcode.SoftDelete || op == errcode.Purge {
			return errcode.NewEntity(owner, op, errcode.Conflict).Wrap(err)
		}
		return errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
	case sqlstateCheck:
		e := errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
		switch {
		case strings.HasSuffix(pgErr.ConstraintName, settingsSizeCheck):
			e = e.WithMsg("settings is over the size limit")
		case strings.HasSuffix(pgErr.ConstraintName, settingsObjectCheck):
			e = e.WithMsg("settings must be a JSON object")
		}
		return e
	case sqlstateNotNull, sqlstateInvalidByte, sqlstateInvalidText, sqlstateUntranslatable:
		return errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
	}
	return err
}

// UniqueViolated reports whether err is a unique violation.
func UniqueViolated(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == sqlstateUnique
}

// Rejected reports whether err is an errcode error of InvalidInput, NotFound or Conflict: the
// store refused the input, and it is not a failure of the server.
func Rejected(err error) bool {
	k, ok := errcode.KindOf(err)
	return ok && (k == errcode.InvalidInput || k == errcode.NotFound || k == errcode.Conflict)
}

// TranslateSearchError is TranslateError for a search: a data exception (SQLSTATE class
// 22, such as an invalid text representation) is InvalidInput.
func TranslateSearchError(err error, owner entity.Type) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return errcode.NewEntity(owner, errcode.Search, errcode.InvalidInput).Wrap(err)
	}
	return TranslateError(err, owner, errcode.Search)
}
