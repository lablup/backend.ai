# v1db

Makes a v1 database for a migration test: the manager schema of 26.10.3 and rows of made-up values, in an empty database.

```bash
go run ./tools/v1db -schema fresh -database-url "$EMPTY_DATABASE_URL"
```

| `-schema` | Schema file | Database |
|---|---|---|
| `fresh` | `schema/fresh.sql` | A new 26.10.3 install |
| `upgraded` | `schema/upgraded.sql` | A 26.4.23 install upgraded to 26.10.3 with alembic |

A database that has a table or a view is rejected and left as it is. Run it from the repository root, or give `-schema-dir`.

`TEST_DATABASE_URL=... go test ./tools/v1db` applies the migrations after `0001` to both databases.
It checks the rows against what they want, and the schema against the one of an empty database, without the order of the columns.
The tests of the values a migration stops on (`checkStops`) are skipped under `-race`, so `go test -race` does not run them.

## Time the migrations

```bash
go build -o "$BIN/v1db" ./tools/v1db
"$BIN/v1db" -schema upgraded -database-url "$EMPTY_DATABASE_URL" -bulk -migrate -report times.txt
```

`-bulk` adds generated rows over the rows of the areas, with the columns 26.10.3 fills when it creates and runs them (`bulk_values.go`). A column it fills only when a request or a user sets it stays empty. `kernel_group_id` of the kernels stays empty too, as for the kernels of earlier releases, so `0018` makes their groups. The default size is an estimate of a large installation: no database was counted for it.

| Flag | Rows | Default |
|---|---|---|
| `-bulk-users` | users, each with a personal project and a keypair | 1,000 |
| `-bulk-sessions` | ended sessions | 100,000 |
| `-bulk-kernels` | kernels, dealt to the sessions in turn, each with a cpu and a mem allocation | 100,000 |
| `-bulk-session-histories` | session scheduling histories | 300,000 |
| `-bulk-audit-logs` | audit logs | 1,000,000 |
| `-bulk-vfolders` | vfolders of the users | 10,000 |

`-migrate` applies the migrations after `0001`, prints the time of each file, longest first, and of the whole run, and keeps them in the file of `-report` (`tmp/v1db-times.txt`).

| Flag | Limit | Default |
|---|---|---|
| `-max-total` | the whole run | `5m` |
| `-max-file` | one file | `1m` |

| Exit code | Meaning |
|---|---|
| 0 | every migration applied within the limits |
| 1 | another error, such as of the connection or the migration lock before a file starts |
| 2 | every migration applied and one file or the whole run is over its limit |
| 3 | a migration failed; the report has the times of the files before it and the failed file |

`go run` exits with 1 for every failure, so read the code from a built binary.

## Run the whole upgrade

```bash
go run ./tools/v1db upgrade
```

For the fresh and then the upgraded schema, it makes a v1 database with the data of every area, applies the migrations with a built `manager migrate up`, checks the values, starts the built `manager` and logs in with the v1 password. Run it from the repository root.

With `TEST_DATABASE_URL`, a `postgres://` URL, it creates databases of its own on that server and drops them. Without it, it starts a `postgres:16.3-alpine` container of its own with Docker and removes it, with its volume.

It removes what it made also on a failure, on SIGINT, SIGTERM or SIGHUP, and when its output is closed. Under `nohup`, SIGHUP stays ignored. SIGKILL and SIGQUIT do not let it: the databases are named `v1db_<id>_<schema>` and the container `v1db-<id>`. `go run` does not pass a signal sent to it on to the command, so signal a built binary.

The result is printed and kept in the file of `-report` (`tmp/v1db-upgrade.txt`): the time of each migration file, the v1 tables without a row, the rows of each table after the migrations, the values that differ and the logins. A password, a hash or a key is not written. In the errors, also of `-migrate`, the host, the addresses, the user, the password and the database of the server are replaced, and the cause stays. Two runs differ in the times only.

The file says `result: not finished` while a run goes on, and `result: failed` with the reason when the run ends before the upgrade, such as without Docker. A path of `-report` that cannot be written fails the run at its start.

The times are read from `goose_db_version`: a file ends where the next one begins. In a failed run the time of the last applied file includes the failed one. A run in which no file applied names the failed file only when the error does.

`-bulk`, the flags of the bulk size, `-max-total` and `-max-file` are the ones above.

| Exit code | Meaning |
|---|---|
| 0 | both schemas were upgraded, and every value and login is as wanted |
| 1 | another error, such as of the database URL, the container, a connection outside `manager migrate up`, the start of the Manager or an interrupt |
| 2 | one file or the whole run is over its limit, and nothing else failed, also no removal of a database or the container |
| 3 | `manager migrate up` failed, for any reason, also its connection or its lock wait |
| 4 | every migration applied and a value or a login is not as wanted |

`go test ./tools/v1db` runs the upgrade without bulk rows.

## Add an area

1. Write `<area>.go` with a function that returns an `area`. Each `row` has a name, the v1 table and values, and the `want` of the v2 rows.
2. Cite in the comment of the function where the values and their ranges come from in v1.
3. Add the function to `areas()` in `load.go`, after the areas whose rows it refers to.

| Field or value | Meaning |
|---|---|
| `row.only` | The row is added to that schema only |
| `row.late` | Columns set after every row is added, for two rows that refer to each other |
| `row.secrets` | Columns of the wants whose values a failed want does not print |
| `want.key` | Finds the rows of `want.table`. Exactly one row must match it |
| `want.gone` | Says why no row matches `want.key` |
| `ref` | In `want.key` or `want.values`: the column of the one row that `ref.key` finds. A `ref` in `ref.key` follows the next link. A `ref` inside a JSON value fails |
| `ago` | A time that long before the run, also inside `values`, `[]values` and `[]any`. In another type the load fails |
| `daysAgo` | The date that many days before the run, as a column value and inside `values`, `[]values` and `[]any`. In another type the load fails |

- Every `row` has a `want`.
- Do not find a row by a name a migration makes from an order (`domain-1`). Follow the link to its id with `ref`.
- A want value is compared as the row values are sent; `values`, `[]values` and `[]any` are compared as JSON.

A route and its session refer to each other, so one of them sets the column late:

```go
row{name: "session", table: "sessions", values: values{"id": sessionID /* ... */}, late: values{"replica_id": routeID}}
row{name: "route", table: "routings", values: values{"id": routeID, "session": sessionID /* ... */}}
```

The quantity of a slot of a domain, two links from its name:

```go
policy := ref{table: "domains", column: "resource_policy_id", key: values{"name": "with-slots"}}
want{
	table: "resource_policy_slots",
	key: values{
		"resource_policy_id":    policy,
		"resource_slot_type_id": ref{table: "resource_slot_types", column: "id", key: values{"slot_name": "cpu"}},
		"limit_type":            "total",
	},
	values: values{"quantity": 8},
}
```

## Make the schema files again

The v1 code is read from the tags `26.10.3` and `26.4.23`. It needs Python 3.13, `uv` and Docker. Run from the repository root.

```bash
export WORK=$(mktemp -d)
for tag in 26.10.3 26.4.23; do
  mkdir "$WORK/$tag"
  git archive "$tag" src requirements.txt configs/manager VERSION | tar -x -C "$WORK/$tag"
  uv venv -p 3.13 "$WORK/venv-$tag"
  VIRTUAL_ENV="$WORK/venv-$tag" uv pip install -r "$WORK/$tag/requirements.txt"
done

docker run -d --name v1db-pg -e POSTGRES_PASSWORD=v1db -p 127.0.0.1:15499:5432 postgres:16.3-alpine
until docker exec v1db-pg pg_isready -h 127.0.0.1 -U postgres; do sleep 1; done
docker exec v1db-pg psql -U postgres -c 'CREATE DATABASE fresh' -c 'CREATE DATABASE upgraded'

# Writes the alembic.ini of a tag for a database and prints its path.
ini() {
  sed "s#^sqlalchemy.url.*#sqlalchemy.url = postgresql+asyncpg://postgres:v1db@127.0.0.1:15499/$2#" \
    "$WORK/$1/configs/manager/halfstack.alembic.ini" > "$WORK/$1-$2.ini"
  echo "$WORK/$1-$2.ini"
}
# Runs a Python module of a tag outside the repository.
v1() {
  tag=$1
  shift
  (cd "$WORK" && PYTHONPATH="$WORK/$tag/src" "$WORK/venv-$tag/bin/python" -m "$@")
}

v1 26.10.3 ai.backend.manager.cli schema oneshot -f "$(ini 26.10.3 fresh)"

v1 26.4.23 ai.backend.manager.cli schema oneshot -f "$(ini 26.4.23 upgraded)"
# The upgrade needs a project resource policy.
docker exec v1db-pg psql -U postgres -d upgraded -c "INSERT INTO project_resource_policies
  (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('default', 0, -1, -1)"
v1 26.10.3 alembic -c "$(ini 26.10.3 upgraded)" upgrade head
```

Each schema file is its first three lines, the dump of its database and the `alembic_version` row.

```bash
for db in fresh upgraded; do
  file=tools/v1db/schema/$db.sql
  { sed -n '1,3p' "$file"
    docker exec v1db-pg pg_dump -U postgres --schema-only --no-owner --no-privileges "$db"
    docker exec v1db-pg pg_dump -U postgres --data-only --column-inserts -t public.alembic_version "$db" | grep '^INSERT'
  } > "$WORK/$db.sql"
  cp "$WORK/$db.sql" "$file"
done
docker rm -f -v v1db-pg
```
