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

## Add an area

1. Write `<area>.go` with a function that returns an `area`. Each `row` has a name, the v1 table and values, and the `want` of the v2 rows.
2. Cite in the comment of the function where the values and their ranges come from in v1.
3. Add the function to `areas()` in `load.go`, after the areas whose rows it refers to.

- A `want` with `gone` says why no row matches its `key`.
- A `row` with `only` is added to that schema only.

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
