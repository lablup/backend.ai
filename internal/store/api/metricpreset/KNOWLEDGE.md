---
name: store-metric-preset
type: reference
description: "Gates of the preset list under categories"
scope: internal/store/api/metricpreset
keywords: [metricpreset, ReadNested]
sources:
  - internal/store/api/metricpreset/category_list.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# metric preset store

The list of the presets under categories. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The presets under categories are a nested read

- The list of the presets under categories is a `pipeline.ReadNested`: the parent gate is the READ of each category and the end gate the READ of each preset, and a page is cut after the presets the acting user may not read are left out.
