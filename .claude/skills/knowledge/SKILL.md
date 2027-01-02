---
name: knowledge
description: Search and author KNOWLEDGE.md background-knowledge documents - frontmatter schema, search/check scripts, and the generated/verified lifecycle rules
disable-model-invocation: false
tags:
  - docs
  - knowledge
---

> Step 1 of the workflow (the "Workflow" table in AGENTS.md).

## Purpose

`KNOWLEDGE.md` files hold background knowledge (rationale, decision tables, constraints) with a fixed frontmatter schema so they can be **found without being read**. This skill covers finding them and writing them.

**When to use:** search before designing or reviewing in an unfamiliar area. Author when a decision or rationale worth keeping has been settled.

## Search

```bash
go run ./tools/knowledge search                # list all documents
go run ./tools/knowledge search lookup rbac    # every term must match
```

Terms match name, type, keywords, description and path (case-insensitive).
Judge by the printed description; open only the files you actually need.

## Frontmatter schema

The `knowledge` values of `doclint.yaml` define the schema the check reads: change a field there.

| Field | Required | Value |
|---|---|---|
| `name` | yes | stable id, kebab-case, unique across the repo. Do not rename |
| `type` | yes | document kind: `design-rationale` / `decision-table` / `constraints` / `reference` (open vocabulary) |
| `description` | yes | noun-phrase list of what the document covers, the primary search signal. Not a sentence about the document |
| `scope` | yes | directory the knowledge applies to |
| `keywords` | no | 5-10 terms; include code identifiers (class and function names) |
| `sources` | no | file and directory paths the content is grounded in, not PR or issue numbers |
| `generated` | yes | `{by, at}`, the actor and date of the first version. Does not change |
| `updated` | no | `{by, at}`, the actor and date of the last meaningful change after generation |
| `verified` | no | list of `{by, at}`, human review sign-off for the current content |
| `status` | no | `draft` / `stable` (default) / `deprecated` |

Actor convention: `<producer>/<version>` for agents (for example `claude-code/fable-5`), `human:<id>` for people (for example `human:hyeokjin`).

The frontmatter is YAML. Quote a value that contains `: `, such as a `description` with a colon; the check reports a parse error otherwise.

## Lifecycle rules

- A meaningful change (content, judgment, table) sets `updated` and
  **removes `verified`**, the sign-off applied to the old content. `generated`
  stays. Typo and formatting fixes touch none of them.
- `verified` is added only for a human review of the current content.
- Set `status: deprecated` before deleting a document, so inbound links get a
  window to migrate.
- Knowledge follows the rules: when an `AGENTS.md` change shifts a base
  assumption, or a migration that a document describes as in-progress completes,
  update the affected document **in the same change**. Routine task-level edits
  are not a trigger; the test is whether the document's assumptions still hold.

## Body structure

- **The document's job is the package's background knowledge**: what a
  newcomer must assume before touching the package. Local curiosities without
  that frame do not stand alone.
- **Open with why the package exists**: the reason it is defined as its own
  package and what role it plays for its consumers, before any specific
  topic.
- **The heading is the claim**: each section heading states one claim; the
  body backs it with 2-4 single-sentence bullets. Comparisons and
  enumerations use tables or list syntax, not a long paragraph. Prose
  paragraphs are allowed only in the opening section, two sentences at most.
- A parent document does not restate knowledge a subpackage document owns.
  Link it from the header pointer or where the context needs it. Every
  section must be knowledge about this package itself.

## English and Korean

- English goes in `KNOWLEDGE.md`, Korean in `KNOWLEDGE.ko.md` in the same folder.
- Frontmatter goes only in `KNOWLEDGE.md`. Search and the schema check read only that file.
- Both files keep the same headings in the same order. Update both in the same change.
- Do not add Korean to `KNOWLEDGE.md`.
- Run `go run ./tools/doclint check <file>` and fix what it prints. The rules are in
  `glossary/registry/`.

## Size and splitting

- **One `KNOWLEDGE.md` per package.** The document follows the package
  structure; there are no per-topic knowledge files.
- Keep each language file under **about 200 lines** and on one topic cluster. The
  description is the test: when it reads as two unrelated lists, the package
  is carrying two concerns.
- An oversized `KNOWLEDGE.md` is a package-design signal, not a documentation
  problem. Split the package, or move the extra topic's knowledge into the
  subpackage's own `KNOWLEDGE.md`.

## References and links

- Code references go in `sources` (paths only). Document-to-document
  references go **in the body** as relative markdown links, where the
  surrounding sentence says why the link matters. There is no frontmatter
  link list.
- No dangling links: CI fails on links to missing files. Mention a planned
  document in plain text, without a link.

## Check before pushing

```bash
go run ./tools/doclint check --base origin/v2
```

Validates the schema, scope and sources path existence, body links, name
uniqueness, and the verified-not-older-than-generated invariant.
The criteria are in `doclint.yaml`. `go run ./tools/doclint check` runs seven checks: `frontmatter`, `bilingual` (the
`.md` and `.ko.md` pairs, no Korean added to a `.md` file), `words` (the words the
registry rejects, in added lines), `bep-length`, `agents-lines`, `guide-chars` (line and file
characters of the guide documents, when the spec has `guides`) and `rule-chars` (characters of
a rule and of a growing document, when the spec has `rules`). `--only <check>`
picks one, and file arguments check whole files. The `build` job of `ci.yml` runs
it on pull requests. For a wording fix to one document of a pair, label the pull request
`allow:one-side-doc`: CI then passes `--allow-one-side`. `--spec <file>` reads another spec; the
`writing` skill lists its keys. `go run ./tools/knowledge` needs the `knowledge` part in the spec.

## What goes where

| Content | Home |
|---|---|
| Imperative rules | `AGENTS.md` |
| Rationale, decision tables, constraints, canonical examples | `KNOWLEDGE.md` |
| Human-facing component overview | `README.md` |
| Pointer to `AGENTS.md` | `CLAUDE.md` (symlink) |
| Rules of the words check | `glossary/registry/` |
| Criteria of the document checks | `doclint.yaml` |
| Scenario test results, generated and not edited by hand | `report.md`, `report.ko.md` |
| Issue-scoped working notes | outside the repo |

Next: `/bep-guide` (a large feature) or `/test-guide`
