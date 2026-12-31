---
name: store-client-ip-masking
type: design-rationale
description: "Masking of client addresses in audit and login history and the unique policy per target"
scope: internal/store/api/clientipmasking
keywords: [clientipmasking, AuditMasker, MaskWrite]
sources:
  - internal/store/api/clientipmasking/masker.go
  - internal/store/api/clientipmasking/specs.go
  - internal/store/api/clientipmasking/queries.sql
  - internal/domain/clientipmasking/policy.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# client ip masking store

The masking of the client address by the policy of `domain/clientipmasking`. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The client address is stored masked

- A table with a unique key on a kind column (`client_ip_masking_policies.target_type`) answers a second create with Conflict through `db.TranslateError`.
- The audit writer and the stores that write login history read the masking policies in the same transaction and store `client_ip` as the masked value (`clientipmasking.MaskWrite`). The audit writer reads them through the `audit.Masker` the assembly passes to `audit.New` (`clientipmaskingstore.AuditMasker`), so `store/api/audit` imports no entity domain. A search masks the address again with the policy in the transaction of the read, so a change of the policy applies to the records already stored only when it makes the policy stricter.
