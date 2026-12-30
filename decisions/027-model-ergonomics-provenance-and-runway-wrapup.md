---
type: Decision
title: "027: Model-Facing Ergonomics, Turn Provenance, and Evaporating Runway Wrap-Up"
description: "Graduates please-ship harness contracts into please: in-process policy-aware capability projection (help), structured non-dead-end RejectionEnvelopes, quote-aware shell validation with inline VAR=val prefixes, relational shape tests, TurnProvenance stamping with vault export, and KV-cache-friendly evaporating runway bumpers."
tags:
  - please
  - go
  - architecture
  - decision
  - adr
  - ergonomics
  - provenance
  - runway
  - sandbox
timestamp: "2026-12-30T15:05:00-08:00"
---

# ADR 027: Model-Facing Ergonomics, Turn Provenance, and Evaporating Runway Wrap-Up

## Status

Accepted

---

## Context

Running local open-weight models (`gemma4:26b-mlx`, `qwen3.8:27b`) inside `please` surfaced four recurring sources of friction documented during companion experiments in `please-ship` (ADR-0002, ADR-0004, ADR-0005) and live vault traces (`please/.please/vault.db`, `math/.please/vault.db`):

1. **Blind Capability Discovery:** Models lacked an in-process map of what tools were callable under the active `SandboxPolicy`. Allowing `please` as a subprocess inside `execute_command` would violate [ADR 023](023-subprocess-recursion-guardrails-and-self-hosting-isolation.md) and wouldn't work in `strict` or `standard` modes.
2. **Dead-End Tool & Shell Rejections:** Flat error strings (`"security error: ..."`) and quote-blind pipeline splitting (breaking valid commands like `grep -E "foo|bar" file.go` or `echo "a; b"`) burned multiple retry turns per task.
3. **Unauthenticatable Traces:** Assistant nodes lacked stamped build, sampler, policy, and per-step KV-prefix hashing metadata to objectively verify whether `please` maintained prefix stability across turns.
4. **Silent Runway Exhaustion (`01a2c811`):** On step `maxDepth - 1`, `SessionHarness` silently zeroed `toolSpecs = nil` (invalidating the `<|turn>system` KV cache) without warning the model. Under `ollama-raw`, models continued emitting raw `<|call:...>` tags, executed the final tool call, and exited the loop with `Content: 0 chars` and no provenance.

---

## Decision

### 1. In-Process Policy-Aware Capability Projection (`help`)
* [`internal/tools/capabilities.go`](../internal/tools/capabilities.go) implements `BuildCapabilityMap`, a pure, deterministic in-memory projection matching `GetToolsForPolicy` (never listing `please` or `please-acp` as allowed shell binaries).
* Exposed through two surfaces backed by the same function:
  * **Model Tool (`help`, `CategorySensory`):** Available across `strict`, `standard`, and `permissive` policies with zero subprocess execution.
  * **CLI (`please help` / `please capabilities [--json] [--policy ...] [--category ...]`):** Prints the compiled capability map instead of dispatching `"help"` as a prompt.

### 2. Structured Non-Dead-End Rejections (`RejectionEnvelope`)
* [`internal/tools/rejection.go`](../internal/tools/rejection.go) introduces `RejectionError` and `RejectionEnvelope` (`{"ok":false,"error":{"code","message","hint","alternatives"}}`), preserving `Error()` substring compatibility while emitting structured JSON via `FormatForModel`.
* Wired across `ToolRegistry.Dispatch` / `DispatchWithPolicy`, `ValidateSafePath`, `ParseAndValidatePipeline`, loop circuit breakers (`LOOP_CIRCUIT_BREAKER`), and consent denials (`PERMISSION_DENIED`).

### 3. Quote-Aware Shell Validation, `cwd`, Timeouts & Targeted Hints
* [`internal/tools/exec.go`](../internal/tools/exec.go) replaces raw separator replacement with a single-pass, quote-aware `parsePipelineSegments` parser (handling `'...'`, `"..."`, backslash escapes, and unquoted `&&`/`||`/`;`/`|`/`\n`).
* Supports **safe inline `VAR=val` prefixes** while rejecting privileged/hook overrides (`ENV_VAR_PROHIBITED`: `LD_*`, `DYLD_*`, `PLEASE_*`, `BASH_FUNC_*`, `PATH`, `BASH_ENV`, `GIT_SSH_COMMAND`, etc.).
* Adds an optional workspace-confined `cwd` parameter on `execute_command`, tiered execution deadlines (`DefaultCommandTimeout` 30s, `SlowCommandTimeout` 180s for `git`/`go`/`swift`/`make`/`cargo`/`npm`/`blood`), and targeted 1-hop recovery hints for `cd`, `please`, `rm`/`rmdir`, `sed`/`awk`, `xargs`, `env`, and blocked interpreters/shells.
* `env`, `xargs`, `sed`, and shell `rm` remain excluded from `DefaultAllowedCommands` to preserve ADR 011/023 allow-list and path-quarantine integrity.

### 4. Pure Model-Free Relational Shape Tests
* [`internal/tools/ergonomics_shape_test.go`](../internal/tools/ergonomics_shape_test.go) asserts zero dead-end rejections, 1:1 projection↔dispatch parity, and byte-identical determinism across all sandbox policies.
* [`internal/engine/shaper_shape_test.go`](../internal/engine/shaper_shape_test.go) asserts turn-over-turn KV-prefix reuse (`>= 0.95` normal turns; upward convergence under `SmartReceipt` compaction), `peak_ctx < raw`, ephemeral `<ADDITIONAL_METADATA>` evaporation, and zero orphaned `RoleTool` messages.

### 5. Turn Provenance Stamping & JSONL Escape Hatch
* [`internal/engine/provenance.go`](../internal/engine/provenance.go) stamps `TurnProvenance` into `asstNode.Metadata["provenance"]` on turn completion (zero SQLite schema migration), capturing `harness_version`, `git_sha` (`ResolveGitSHA()` via Go build info), `timestamp_utc`, `provider`, `model`, `sandbox_policy`, `policy_hash`, `context_shaper`, `policy_params`, sampler settings (`temperature`, `top_p`, `top_k`, `reasoning_effort`, `think`), `system_prefix_hash`, `prompt_hash`, `step_prefix_hashes`, and `intra_turn_kv_reuse`.
* `please vault export [-v] [-c] [-s] [-o]` ([`cmd/please/vault.go`](../cmd/please/vault.go)) emits flat JSONL records for instant `jq` inspection.

### 6. Option A KV-Cache-Friendly Evaporating Runway Wrap-Up
* [`internal/engine/harness.go`](../internal/engine/harness.go) appends ephemeral, in-memory notices (`appendEphemeralTailNotice`) to the active tail `RoleTool` message (never persisted to the DAG, never touching `<|turn>system`):
  * **Yellow** (`remaining <= 2` or `fillRatio >= 0.70`): Advises wrapping up or checkpointing via `memory_store`.
  * **Red** (`depth >= maxDepth - 1` or `fillRatio >= 0.85`): Closes tool execution while keeping `toolSpecs` **intact** for KV-cache prefix stability.
* **Hard Guard & 1-Shot Forced Recovery:** If the model still emits tool calls on a closed Red step, they are never executed; the harness records structured `RUNWAY_EXHAUSTED` rejections and runs one tool-less synthesis pass (`toolSpecs = nil`, skipping `ExtractContentToolCalls`), always finalizing through `finalizeTurn` with `policy_params.runway_capped = true`.

---

## Consequences

### Positive
* Local models orient in 1 hop with `help()` and recover cleanly from shell/policy refusals without retry spirals.
* Every turn carries verifiable provenance (`system_prefix_hash`, `intra_turn_kv_reuse`, `policy_hash`, `runway_capped`).
* Zero turns terminate with empty `0 chars` output on step-budget or context-fill exhaustion.

### Trade-offs
* Keeping `toolSpecs` intact on the Red step relies on prompt compliance before falling back to the 1-shot forced recovery pass—trading at most one extra lightweight pass when a model ignores the bumper for 99.99% KV-cache reuse on compliant turns.
