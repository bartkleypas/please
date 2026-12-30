---
type: Concept
title: "Package internal/tools Index"
description: "Host tool registry, 3-tier sandbox policy enforcement, sensory/mutation/execution tools, SmartReceipt paging, cybernetic memory tools, and subagent delegation (ADR-005, ADR-011, ADR-014, ADR-021, ADR-022)."
tags:
  - please
  - tools
  - sandbox
  - memory
  - receipts
  - delegation
  - index
timestamp: "2026-10-11T10:23:00-07:00"
---

# Package internal/tools Index (`internal/tools`)

The `internal/tools` package (Layer 1: Infrastructure) provides host workspace interaction capabilities, JSON schema definitions, sandbox perimeter enforcement, observation receipt paging, persistent memory tools, and subagent delegation per [ADR-005](../../decisions/005-modular-tools-extraction.md), [ADR-011](../../decisions/011-agent-sandboxing-execution-isolation.md), [ADR-014](../../decisions/014-persistent-agent-memory-and-cybernetic-recall.md), [ADR-021](../../decisions/021-tiered-sensory-storage-and-observation-compaction.md), and [ADR-022](../../decisions/022-native-delegated-multi-agent-topologies.md).

## Core Files & Components

* [registry.go](registry.go) - Central `ToolRegistry` managing tool registration (`RegisterDefaults` including in-process `help`), deterministic KV-cache sequence ordering (`CategorySensory` $\rightarrow$ `CategoryMutate` $\rightarrow$ `CategoryExecute`), 3-tier sandbox policy filtering (`strict`, `standard`, `permissive`), dispatch-level policy enforcement (`IsToolAllowedForPolicy`, `DispatchWithPolicy`) with structured `RejectionError` envelopes, and optional `PolicyEngine` evaluation ([ADR-023](../../decisions/023-subprocess-recursion-guardrails-and-self-hosting-isolation.md), [ADR-027](../../decisions/027-model-ergonomics-provenance-and-runway-wrapup.md), [ADR-028](../../decisions/028-programmable-sexp-tool-policy-predicates.md)).
* [capabilities.go](capabilities.go) - Pure in-process capability projection (`BuildCapabilityMap`, `CapabilityMap` including `policy_hash`) shared verbatim by the `help` sensory tool and `please help` / `please capabilities` CLI ([ADR-027](../../decisions/027-model-ergonomics-provenance-and-runway-wrapup.md)).
* [rejection.go](rejection.go) - Non-dead-end structured `RejectionError` / `RejectionEnvelope` (`code`, `message`, `hint`, `alternatives`), `FormatForModel`, and `WithSandboxPolicy` / `SandboxPolicyFromContext` helpers ([ADR-027](../../decisions/027-model-ergonomics-provenance-and-runway-wrapup.md)).
* [policy.go](policy.go) - Optional workspace `.please/policy.sexp` predicate engine (`PolicyEngine`, `CompilePolicy`, `LoadPolicyFile`, `DiscoverWorkspacePolicy`, `Evaluate`) running in a sealed/forked Layer 0 `internal/lang` environment with tight `EvalBudget`, fail-closed semantics, and canonical `policy_hash` ([ADR-028](../../decisions/028-programmable-sexp-tool-policy-predicates.md)).
* [sandbox.go](sandbox.go) - Security perimeter gatekeeper: workspace path confinement (`ValidateSafePath`), Git worktree path virtualization/rebasing, workspace-relative `.please` directory quarantine, `SensitivePathPatterns` credential quarantine (`.env`, `.ssh`, `.aws`, `vault.db`, `config.json`, `policy.sexp`), structured `PATH_OUTSIDE_WORKSPACE`/`PATH_QUARANTINED`/`MISSING_ARGUMENT` rejections, and argument extraction helpers.
* [sense.go](sense.go) - Workspace perception tools (`CategorySensory`):
  * `read_file`: Offset/limit line windowing, 64 KB byte budget, and non-punitive continuation coordinates.
  * `list_directory` & `list_files_recursive`: Safe directory traversal skipping `.git`, `.please`, quarantined files, and escaping/quarantined symlinks (`ValidateSafePath`).
  * `grep_search`: Fast regex search across text files with automatic binary/SQLite file skipping (`isBinaryFile`) and symlink target confinement.
* [mutate.go](mutate.go) - Workspace modification tools (`CategoryMutate`):
  * `write_file` (with explicit `overwrite` guard), `append_file` (with line-boundary hygiene), `edit_file` (`replace_string`, `insert_after`, `replace_regex` with multi-match ambiguity protection), and `delete_file`.
* [exec.go](exec.go) - Host compute tool (`CategoryExecute`):
  * `execute_command`: Gated shell execution with environment variable credential scrubbing (`sanitizeEnvironment`), cross-process recursion sentinels (`PLEASE_HARNESS_DEPTH`, `PLEASE_PARENT_SESSION` per [ADR-023](../../decisions/023-subprocess-recursion-guardrails-and-self-hosting-isolation.md)), binary allow-listing (`DefaultAllowedCommands`, including `blood`), quote-aware pipeline tokenization (`parsePipelineSegments`) with safe inline `VAR=val` prefixes (`ENV_VAR_PROHIBITED` blocking privileged/hook overrides), workspace-confined `cwd` parameter, tiered command timeouts (`DefaultCommandTimeout` 30s / `SlowCommandTimeout` 180s), and targeted 1-hop refusal hints (`cd`, `please`, `rm`, `sed`/`awk`, `xargs`, `env`, interpreters).
* [receipt.go](receipt.go) - L2 Sensory Paging tool (`CategorySensory`, [ADR-021](../../decisions/021-tiered-sensory-storage-and-observation-compaction.md)):
  * `inspect_receipt`: Dereferences past `obs_<hash>` Smart Receipts from `observation_blobs` (or legacy node observations) with 1-indexed line slicing (`offset`, `limit`) and regex `grep` filtering.
* [memory.go](memory.go) - L3 Cybernetic Memory tool suite ([ADR-014](../../decisions/014-persistent-agent-memory-and-cybernetic-recall.md)):
  * `memory_store` (`CategoryMutate`), `memory_recall` (`CategorySensory`), `memory_delete` (`CategoryMutate`, with fuzzy key suggestions on miss), and `memory_diagnose` (`CategorySensory`).
* [delegate.go](delegate.go) - Multi-Agent Delegation tools ([ADR-022](../../decisions/022-native-delegated-multi-agent-topologies.md)):
  * `spawn_subagent` (`CategoryExecute`): Spawns a bounded child session with isolated Git worktree sandboxing (`isolate_worktree`), tool preset (`read_only` vs `full` safety guard), and optional nested repository `target_dir`.
  * `inspect_subagent` (`CategorySensory`): Forensically inspects a child session's internal steps, modified files, and git diff stats.
  * `reconcile_subagent` (`CategoryMutate`): Merges (`merge` / `squash`) or discards (`discard`) a subagent's isolated worktree branch back into the parent checkout.
* [tools_test.go](tools_test.go), [sandbox_test.go](sandbox_test.go), [exec_test.go](exec_test.go), [registry_test.go](registry_test.go), [receipt_test.go](receipt_test.go), [delegate_test.go](delegate_test.go), [ergonomics_shape_test.go](ergonomics_shape_test.go), & [policy_test.go](policy_test.go) - Hermetic unit and ADR-0002 shape tests covering all tool contracts, quote-aware shell validation, non-dead-end rejections, capability parity, `.please/policy.sexp` security sandwich, and Go-floor immutability.
