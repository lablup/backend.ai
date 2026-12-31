---
name: store-user
type: design-rationale
description: "Transaction of a user create, default policy shares and the domain change follow-up"
scope: internal/store/api/user
keywords: [user create, personal project, model-store, auto_assign, updateMyUser]
sources:
  - internal/store/api/user/create_steps.go
  - internal/store/api/user/personal.go
  - internal/store/api/user/ops.go
  - internal/store/api/user/specs.go
  - internal/store/api/user/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# user store

The create and update of a user. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A user create writes its relations in one transaction

- A user create runs in one transaction: the row, the node, the preset roles, the auto_assign roles of the user, domain and public scopes, the personal project (name `project.PersonalName`, then `-2` to `-999`, then the user id) with the user as owner, the join of every model-store project of the domain and `projectIds` (duplicates once, a personal project left out; order: project not found 404, the gate `project.JoinOperation` on `projectIds` only, other domain 400, `project.CheckJoin` 409; `ProvisionGlobal` of the project node before the join), and the READ share of the resource policy and storage policy of the user and of its personal project. A project create shares the policies of the project the same way. An update that changes a policy moves that share, and one that sets a password deletes the `login_sessions` of the user. A non-superadmin that updates itself gets 403 (`updateMyUser`).
- Follow-up: an update of `domainId` is rejected with 400, and a domain create does not create its model-store project, so a user create in such a domain joins no model-store project.
