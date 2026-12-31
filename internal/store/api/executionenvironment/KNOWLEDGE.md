---
name: store-execution-environment
type: reference
description: "Id types and the device attribute map of execution environments"
scope: internal/store/api/executionenvironment
keywords: [execution_environments, DecodeStringMap]
sources:
  - internal/store/api/executionenvironment/specs.go
  - internal/store/api/executionenvironment/search.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# execution environment store

The column types of the execution environment. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The environment has typed ids and a jsonb map

- The execution environment table (`execution_environments`) and `agents.execution_environment_id` have the type `entity.ExecutionEnvironmentID` by the `sqlc.yaml` overrides. `agents.execution_environment_id` is nullable, so it is a pointer. The device attribute map column of the environment (`gpu_device_attributes`) is jsonb and `[]byte` in sqlc; the store converts them with `DecodeStringMap` and `EncodeStringMap` of `domain/executionenvironment`.
