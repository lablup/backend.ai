# Architecture guide: Guardrails

> The figures and the table of what to check: `KNOWLEDGE.md`.

- Do not edit an SVG. Change `<name>.yaml` and draw it again with `go run ./tools/figure`. `tools/figure/data.go` explains the fields.
- Change the figures in the same PR as the code that changes the structure: an entity or a reference is added or removed, a partial or planned part is implemented, the order of a flow changes.
- Do not change the `id` of a box or a step. Reviews and documents refer to it.
- Check the code before you write a state. `exists` can be used through the API, `partial` lacks the part its `note` names, and `planned` is not in the API.
- When the API gets an entity or a field, decide its group with the questions in `KNOWLEDGE.md` and add it to the figure of that group. Only the entities that decide the structure go in `overview.yaml`. A relation type can go in `with` of a related box.
- Put the entity that depends on more higher. A line goes down or to the panel right beside, never up.
- Write the panels it depends on in `uses`, and set `member: true` on a reference that the grouped side holds.
- Do not add a reference to a group the type may not depend on. When it is needed, agree on it in a BEP, then write the reason in `exceptions` of `overview.yaml`. Do not loosen the check.
- Set `external: true` on an entity that exists outside and is only registered, and `makes` on one that makes the real thing outside. The difference is whether a purge deletes the real thing.
- Write a `type` in a `planned` box only when a BEP has settled the name. When the schema gets the type, the check fails so that the state is updated.
- Set `kind` to `field`, `dangling` or `relation` on a box that is no entity, by the table of the kinds in `KNOWLEDGE.md`.
- A field or a dangling field has either `owner` (a box of the same panel) or `of` (the types it belongs to, `"*"` for every entity). The tool draws its mark in the box of the entity.
- `go run ./tools/figure structure` prints the boxes, the tables, the foreign keys between them, the API operations and the permissions of the default roles as JSON.
- An operation is linked to an entity and an action by its name (`tools/figure/operations.go`). Write one the rules do not link in `api/operations.yaml`, only when its entity and action are plain.
- A box has the table of each of its types (`session_templates` for `SessionTemplate`). Otherwise set `tables` with every table of the box, `[]` for none. The check fails on a table the migrations do not have.
- Do not write an issue number or a security defect.
- A figure of an idea and not of the schema has `sketch` (`tools/figure/sketch.go`): boxes, lines and texts with their places. Use it only when `panels` and `steps` cannot say it.
- One figure answers one question. Add a new figure to `KNOWLEDGE.md`, and do not draw what a table can say.

## Code structure data (`code/`)

`code/<layer>.yaml` holds the boxes of one layer of BEP-1107 and `code/<server>.yaml` the figure of one server.

`code/config.yaml` configures `layerimport` and is no figure. `tools/internal/codemap` reads the files.

- `go tool lint run` (the `devflow` analyzer `layerimport`) checks `internal/` against the boxes.
  - It checks code and test files, generated files excepted.
  - A package in no box or in two fails. So does an import that neither stays in its box nor follows a solid line.
  - A box of `test-tools.yaml` has no import limit.
  - A test file may also import the boxes of `test_imports` of its box (`"*"`: every other box).
  - `TestEveryPackageIsInOneBox` checks the box of every package, one with generated files only included.
  - It also judges the imports of generated and build-tagged files, but not of a `//go:build ignore` only file.

- Every package of `internal/` is in exactly one box.
  - A test of `tools/internal/codemap` names the ones that are not. Another holds the `test_imports` cases.
- Package `internal` itself is in no box. It holds `doc.go` only, without a declaration or an import.
  - The test fails on another Go file there, but not on a generated one beside `doc.go`.
- `packages` are paths under `internal/`: `*` stands for a part of one element, `**` for any number of elements.
- When patterns of two boxes match a package, the highest one takes it: a box of `test-tools.yaml`, then an exact path, then the longer path before the first wildcard. Two boxes of the same rank are a failure.
- `state` is `planned` for a box with no package yet and `deprecated` for packages that go away. The test fails on a `planned` box with a package and on another box without one.
- `imports` are solid lines: the imports the code files have and BEP-1107 allows. An import only a test file has gets no line. Besides them a line goes only to a `deprecated` box, for an import the code has now. Do not add another line to make an import pass.
- `calls` are dotted lines: only the port calls of entry and operation boxes, to what the assembly code puts in the port now. Do not draw the port calls of the implementation layer, or a call to a box that already has a solid line. They allow no import.
- Imports within one box need no line.
- The lines are about code files. A test file is checked against them and `test_imports`.
