package db

import (
	"encoding/json"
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
	sqlstateDeadlock       = "40P01"
	// The class of the data exceptions.
	sqlstateDataException = "22"
)

// The suffixes of the CHECK constraints of a `settings` column (migrations/AGENTS.md,
// "Entity extension settings"): `ck_<table>_settings_object` and `ck_<table>_settings_size`.
const (
	settingsObjectCheck = "_settings_object"
	settingsSizeCheck   = "_settings_size"
)

// The suffixes of the CHECK constraints of a `config` column, the settings of a data source
// (`data_sources.config`, BEP-1097).
const (
	configObjectCheck = "_config_object"
	configSizeCheck   = "_config_size"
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
	return TranslateErrorMsg(err, owner, op, nil)
}

// TranslateErrorMsg is TranslateError that gives a foreign key violation of a write the message
// of its constraint in fkMessages (the constraint name to the message), so the caller learns
// which id names a row that does not exist.
func TranslateErrorMsg(err error, owner entity.Type, op errcode.Operation, fkMessages map[string]string) error {
	return TranslateErrorMsgs(err, owner, op, Messages{ForeignKey: fkMessages})
}

// Messages are the messages of the violations of a write: ForeignKey by constraint name and
// NotNull by table and column name (`users.resource_policy_id`).
type Messages struct {
	ForeignKey map[string]string
	NotNull    map[string]string
}

// TranslateErrorMsgs is TranslateErrorMsg that also gives a not-null violation the message of its
// column, so the caller learns which value is missing.
func TranslateErrorMsgs(err error, owner entity.Type, op errcode.Operation, msgs Messages) error {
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
		e := errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
		if msg, ok := msgs.ForeignKey[pgErr.ConstraintName]; ok {
			e = e.WithMsg(msg)
		}
		return e
	case sqlstateCheck:
		e := errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
		switch {
		case strings.HasSuffix(pgErr.ConstraintName, settingsSizeCheck):
			e = e.WithMsg("settings is over the size limit")
		case strings.HasSuffix(pgErr.ConstraintName, settingsObjectCheck):
			e = e.WithMsg("settings must be a JSON object")
		case strings.HasSuffix(pgErr.ConstraintName, configSizeCheck):
			e = e.WithMsg("config is over the size limit")
		case strings.HasSuffix(pgErr.ConstraintName, configObjectCheck):
			e = e.WithMsg("config must be a JSON object")
		}
		return e
	case sqlstateNotNull:
		e := errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
		if msg, ok := msgs.NotNull[pgErr.TableName+"."+pgErr.ColumnName]; ok {
			e = e.WithMsg(msg)
		}
		return e
	case sqlstateInvalidByte, sqlstateInvalidText, sqlstateUntranslatable:
		return errcode.NewEntity(owner, op, errcode.InvalidInput).Wrap(err)
	}
	return err
}

// ValueRejected reports whether err is caused by a stored value and stays for the same rows: a
// data exception (SQLSTATE class 22, such as a text too long for its column), a check
// violation, or a JSON value that does not decode into its type.
func ValueRejected(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return strings.HasPrefix(pgErr.Code, sqlstateDataException) || pgErr.Code == sqlstateCheck
	}
	var syntax *json.SyntaxError
	var typed *json.UnmarshalTypeError
	return errors.As(err, &syntax) || errors.As(err, &typed)
}

// UniqueViolated reports whether err is a unique violation.
func UniqueViolated(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == sqlstateUnique
}

// ForeignKeyViolated reports whether err is a violation of the foreign key constraint.
func ForeignKeyViolated(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == sqlstateForeignKey && pgErr.ConstraintName == constraint
}

// Deadlocked reports whether err is the error of a statement or commit the database ended to
// break a deadlock. The transaction can be run again from its start.
func Deadlocked(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == sqlstateDeadlock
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
