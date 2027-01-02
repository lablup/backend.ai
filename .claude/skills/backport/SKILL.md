---
name: backport
description: Fix a backport pull request (branch backport/<PR>-to-<version>) or backport by hand - find the cause, resolve the conflicts or reapply the change on the release branch, verify, commit and push. Use when CI fails on a backport pull request, when it is a draft, or when no backport pull request was opened.
tags:
  - backport
  - release
  - conflict
---

# Backport Fix Workflow

Fixes a backport pull request, or makes one by hand. Runs five phases: find the cause → classify the conflicts → fix → verify → commit and push.

When a pull request is merged into `main`, the `lablup-hejo` GitHub App cherry-picks it for each target release branch and opens a backport pull request from `backport/<PR>-to-<version>`:

- The title is the original commit title, and the labels are `backport` and the labels of the original.
- An agent resolves the conflicts. The `## Conflicts` section of the description states the resolution of each resolved file.
- The pull request is a draft when a file is left unresolved or a check of the App fails. The `## Needs a human` section states why.
- An unresolved file can keep its conflict markers, committed to the branch.
- Auto-merge is not enabled.

Use this skill for:

- a backport pull request whose CI fails
- a draft backport pull request
- a backport by hand, when the App opens no pull request:
  - the original changes `.github/workflows/`
  - none of the code files of the original carries over

## Parameters

- **branches** (required): one or more backport branches (`backport/16488-to-26.9`), or the original pull request number. A backport by hand takes the original pull request number and the target versions.
- **jira_key** (optional): taken from the backport commit headline (`feat(BA-8229): ...`).

## Phase 1: Find the cause

For a backport by hand, read the comment of the App on the original pull request, then start the cherry-pick in Phase 3. When it conflicts, classify the conflicts in Phase 2, then continue Phase 3.

1. Find the pull request for each branch, read its description, then list the failed checks:
   ```bash
   gh pr list --repo lablup/backend.ai --head backport/<PR>-to-<ver> --state all --json number,title,state,isDraft
   gh pr view <number> --repo lablup/backend.ai --json body --jq .body
   gh pr checks <number> --repo lablup/backend.ai
   ```
2. Read the lint and typecheck logs first. They fail fastest and point at the failing file:
   ```bash
   gh run view --repo lablup/backend.ai --job <job-id> --log-failed
   ```
3. Fetch the backport branch and its release branch into tracking refs:
   ```bash
   git fetch origin "backport/<PR>-to-${ver}:refs/remotes/bp/${ver}" "${ver}:refs/remotes/bp/base-${ver}"
   ```
4. Take the conflicted files and their resolutions from the `## Conflicts` section of the description.
5. For a draft, read why in the `## Needs a human` section.
6. List the committed markers:
   ```bash
   git grep -n -E '^(<<<<<<<|=======$|>>>>>>>)' "bp/${ver}" -- src tests
   ```

If the description lists no conflict and no marker exists, the backported change itself breaks on the release branch. Skip to Phase 3 and fix it as an ordinary change.

## Phase 2: Classify the conflicts

For each branch, compare the release branch with the `main` commit in every conflicted file. In a cherry-pick by hand, `HEAD` is the release branch and the incoming side is the `main` commit.

1. Find where the release branch differs from `main`:

   | Difference | Example |
   |---|---|
   | Import path | `models.project` vs `models.project.row` |
   | Config key | etcd `"addr"` vs `"addrs"` |
   | Logger | `BraceStyleAdapter` vs `StructuredLogger` |
   | Action name | `ListMountsAction` vs `GlobalListMountsAction` |
   | Constructor argument | `own_check` present or absent |
   | Class, module or test present only on `main` | an error class the release branch does not have |

2. Check the code that applied without a conflict too. It can still break on the release branch, for example a test helper that uses a config key the release branch does not read.
3. Pick the fix:

   | Situation | Fix |
   |---|---|
   | Few hunks, and each hunk resolves by picking one side | Resolve the hunks, then patch the differences |
   | The cherry-pick pulled in code that exists only on `main` | Restore the conflicted files from the release branch and reapply the change |

4. Do not change the code when a conflict needs a human decision instead of a mechanical fix. Report the conflict and the options to the user, then wait. Examples:
   - The change behaves differently on the release branch.
   - The change depends on a feature or a schema the release branch does not have.
   - Resolving it means choosing which behavior the release branch keeps.

## Phase 3: Fix

1. Work in a separate worktree per branch so the current worktree stays untouched:
   ```bash
   git worktree add -B "backport/<PR>-to-${ver}" "<scratchpad>/bp-${ver}" "bp/${ver}"
   ```
   - For a backport by hand, start the branch from the release branch and cherry-pick the merged commit:
     ```bash
     git fetch origin main "${ver}:refs/remotes/bp/base-${ver}"
     git worktree add -B "backport/<PR>-to-${ver}" "<scratchpad>/bp-${ver}" "bp/base-${ver}"
     git -C "<scratchpad>/bp-${ver}" cherry-pick <merge-commit>
     ```
   - Keep the release branch's copy of the generated API docs (`/release`).
2. **Resolve the hunks** (few hunks):
   - Edit each hunk by hand: keep one side, or merge both, then delete the three conflict markers.
   - For an import conflict, keep the release branch's path and add only the new import.
3. **Reapply the change** (code from `main` pulled in):
   - Restore the conflicted files: `git checkout "bp/base-${ver}" -- <files>`.
   - Apply the final change from the squash commit on `main`, review fixes included, using the release branch's names and structure.
   - Leave out the classes, imports and tests that exist only on `main`.
4. Patch the differences from Phase 2: config keys, imports left unused, fixture names.

## Phase 4: Verify

Run every check inside the worktree.

1. No marker remains:
   ```bash
   git grep -n -E '^(<<<<<<<|=======$|>>>>>>>)' -- src tests
   ```
2. Check that each fixture and constructor argument the new tests use exists on the release branch (`grep`). CI runs the pants-based checks (root `AGENTS.md` "Before committing").
3. Compare `git diff --stat "bp/base-${ver}"` with the change on `main`. A backport much larger than the original pulled in `main`-only code.

## Phase 5: Commit and push

1. Commit on the backport branch. The pre-commit hook checks the staged files:
   - Fixing a backport pull request: add a commit on top of the existing one. Do not amend it.
     ```bash
     git add <files>
     git commit -m "fix(BA-XXXX): resolve backport conflicts for <ver>"
     ```
   - Backporting by hand: finish the cherry-pick, keeping the original commit title.
   - The body states what was kept from the release branch and what `main`-only code was dropped.
2. Push:
   ```bash
   git push origin "backport/<PR>-to-${ver}"
   ```
3. For a backport by hand, open the pull request with the original commit title, the `backport` label and the labels of the original:
   ```bash
   gh pr create --repo lablup/backend.ai --base "${ver}" --head "backport/<PR>-to-${ver}" --title "<title>" --label backport --label <label> --body "Backport of #<PR> to ${ver}."
   ```
4. Check that the pull request head is the new commit, then remove the worktree:
   ```bash
   gh pr view <number> --repo lablup/backend.ai --json headRefOid --jq .headRefOid
   git worktree remove "<scratchpad>/bp-${ver}"
   ```
5. Once CI passes, mark a draft ready (`gh pr ready <number>`). A person merges it. If CI fails again, go back to Phase 1 and find the cause in the failed job's log.

## Related documents

- `/submit` - choosing the backport targets (`Backport:` trailer) when creating the original pull request
- `.github/maintained-versions.yml` - the maintained release branches
