---
name: store-auth-provider
type: reference
description: "Type of the settings column"
scope: internal/store/api/authprovider
keywords: [authprovider, auth_providers, entityext.Settings]
sources:
  - internal/store/api/authprovider
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# auth provider store

The store of login method instances. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The settings column is typed by an override

- The `settings` column of `auth_providers` is `entityext.Settings` through an override in `sqlc.yaml`, as for the notification channels, and `store/common/schema/tables.go` is generated from it.
- The store takes the `pipeline.Env` of the assembly and gets the column of the secret from `Deps.Secrets`.
