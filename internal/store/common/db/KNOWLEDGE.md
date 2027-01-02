---
name: store-db
type: reference
description: "Messages of foreign key, not-null and CHECK violations"
scope: internal/store/common/db
keywords: [db.TranslateError, TranslateErrorMsg, TranslateErrorMsgs]
sources:
  - internal/store/common/db
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store db

The error translation of `store/common/db`. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A constraint violation gets a message

- `db.TranslateErrorMsg` is `db.TranslateError` that gives a foreign key violation of a write the message of its constraint, so a create or an update says which id names a row that does not exist (the login method instance uses it for a project, a domain and a resource policy). `errors_test.go` tests it without a database, with a `pgconn.PgError` built by hand.
- `db.TranslateErrorMsgs` gives a not-null violation the message of its column (`Messages.NotNull`, keyed by table and column), so a create whose value comes from a default row that does not exist names the missing value.
- `db.TranslateError` gives a CHECK a message by the suffix of its name: `_settings_object` and `_settings_size`, and `_config_object` and `_config_size` of a `config` column (`data_sources.config`).
- `db.ValueRejected` tells that an error comes from a stored value and stays for the same rows (SQLSTATE class 22, a CHECK violation, a JSON value that does not decode), so a worker store records it as a failure and does not only try again.
