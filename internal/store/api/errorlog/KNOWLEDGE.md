---
name: store-error-log
type: reference
description: "Filter conversion of the error log"
scope: internal/store/api/errorlog
keywords: [errorlog, valueCond, filter]
sources:
  - internal/store/api/errorlog/search.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# error log store

The store of error logs. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## Filters are converted without function values

- The filter conversion of the error log uses a function with a type parameter (`valueCond`), not function values, to turn the equality, inequality and membership operators of a column into conditions.
