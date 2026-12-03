---
name: bep-guide
description: Guide for writing and managing BEPs (Backend.AI Enhancement Proposals) - creation workflow, template sections and length limits, the single-file rule
version: 1.2.0
tags:
  - bep
  - proposal
  - documentation
  - design
---

> Step 2 of the workflow (the "Workflow" table in AGENTS.md).

# BEP Writing Guide

Guide for creating and managing Backend.AI Enhancement Proposals (BEPs).

- Rules for the content: `proposals/AGENTS.md`.
- The blank document to copy: `proposals/BEP-0000-template.md` (sections, placeholders and length limits).
- This skill: the workflow and the single-file rule.

## When to Write a BEP

- New feature that spans multiple components
- Architectural change or refactoring
- API design changes (breaking or significant additions)
- New subsystem or plugin
- Changes requiring migration planning

## Workflow

```
1. Reserve number → 2. Create issue → 3. Create branch → 4. Write BEP → 5. Review → 6. Submit PR → 7. Accept/Reject
```

### Step 1: Reserve BEP Number

Add an entry to the **BEP Number Registry** table in `proposals/README.md`:

```markdown
| 1046 | Your Proposal Title | Your Name | Draft |
```

Numbers start from 1000. Pick the next available number.

### Step 2: Create Issue

Create an issue for the BEP and list it in the Related issue cells of the goals table.

### Step 3: Create Document

```bash
cp proposals/BEP-0000-template.md proposals/BEP-XXXX-title.md
cp proposals/BEP-0000-template.ko.md proposals/BEP-XXXX-title.ko.md
```

Write one BEP in one file. See Single File below.

### Step 4: Fill Metadata

```yaml
---
Author: Full Name (email@example.com)
Status: Draft
Created: YYYY-MM-DD
Created-Version: YY.Sprint.Patch
Target-Version:
Implemented-Version:
---
```

### Step 5: Write Sections

Write in the template order: Goals, Non-goals, Design, Impact, Implementation Order, References.

| Section | Holds |
|---|---|
| Goals | What the BEP achieves, and a table of the capabilities it provides with the current state, the done condition and the issue |
| Non-goals | Items the BEP does not cover or settle, and where they are covered |
| Design | One subsection per component that resolves a goal: an SVG, contract tables, a short explanation and the rejected alternative |
| Impact | Compatibility, permission, performance and metrics, only when they apply |
| Implementation Order | One step per issue, each with the goal or result it resolves |
| References | Related BEPs and documents |

- The `bep` values of `doclint.yaml` set the length limits and the first BEP they apply to. `go run ./tools/doclint check --only bep-length` checks them.
- Settle open questions in the review and write the result into the design. The BEP keeps no decision log.
- Before requesting the review, run `/writing`.

### Step 6: Submit PR and Iterate

- Create branch: `bep/XXXX-short-title`
- Submit the PR with both language files
- Iterate based on review feedback

## English and Korean Pairs

A BEP is a pair in the same folder: English `BEP-NNNN-title.md` and Korean `BEP-NNNN-title.ko.md`.

- Frontmatter goes only in the English file.
- Both files keep the same headings in the same order.
- Update both files in the same change.
- `go run ./tools/doclint check --only bilingual` validates the pairs.

## Single File

Write one BEP in one file per language. Do not create sub-documents.

```
proposals/
├── BEP-XXXX-title.md              # The whole BEP, English
├── BEP-XXXX-title.ko.md           # The whole BEP, Korean
└── BEP-XXXX/                      # Figures only, BEP number only
    ├── <diagram-name>.svg
    └── <diagram-name>.ko.svg
```

When the content does not fit in the `bep` limits of `doclint.yaml`, do the following in order.

1. Move implementation details to the PR (the "BEP and PR boundary" table in `proposals/AGENTS.md`).
2. Merge the components that share a contract into one Design subsection.
3. Split the topic into separate BEPs, each with its own number, goals and implementation order.

The BEPs that already have sub-documents stay as they are. Edit their sub-documents and `context-for-ai` blocks in place, update the document index when the structure changes, and do not add new sub-documents. A new BEP has no `context-for-ai` block.

## Status Management

See `proposals/README.md` for the status lifecycle, transition rules and version fields.

## AI Agent Working Pattern

### Reading an Existing BEP

1. **Read the goals and the non-goals first**
2. **Read the Design subsections of the task at hand.** In a BEP with sub-documents, read the relevant sub-document

### Updating an Existing BEP

1. Edit the targeted subsection, in both language files
2. Update the figure pair when the figure changes

### Receiving Implementation Tasks from a BEP

1. **Read the goals, the non-goals and the Implementation Order**
2. **Read the Design subsections of the assigned step**
3. **Follow the design.** If the task needs a decision the design does not make, raise it before proceeding

## Cross-References

- `proposals/AGENTS.md`: content rules
- `proposals/README.md`: process, number registry, file structure
- `proposals/BEP-0000-template.md`: template with placeholders and length limits
- `/writing`: writing rules and the document lint before the review request
- `/test-guide`: test scenarios for the implementation step

Next: `/test-guide`
