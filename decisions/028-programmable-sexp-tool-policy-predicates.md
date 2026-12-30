---
type: Decision
title: "028: Programmable .please/policy.sexp Tool Predicates and Security Sandwich"
description: "Layers an optional, quarantined .please/policy.sexp predicate powered by Layer 0 internal/lang strictly above the hardcoded ADR 011/023 Go security floor, surfacing canonical policy_hash in provenance and capability projections."
tags:
  - please
  - go
  - architecture
  - decision
  - adr
  - policy
  - sexp
  - security
  - sandbox
timestamp: "2026-12-30T15:05:00-08:00"
---

# ADR 028: Programmable `.please/policy.sexp` Tool Predicates and Security Sandwich

## Status

Accepted

---

## Context

[ADR 026](026-sexp-policy-language-graduation.md) graduated the zero-dependency S-expression engine into Layer 0 [`internal/lang`](../internal/lang/index.md) under a **policies-as-data** boundary: the model navigates a self-describing tool/verb tree (`help` + `RejectionEnvelope`), while canonical S-expressions encode deterministic policies underneath.

Previously, `please` offered only three coarse sandbox buckets (`strict`, `standard`, `permissive`) and a hardcoded `DefaultAllowedCommands` list. Operators could not express fine-grained rules such as *"auto-approve `go test` and `git status`, freeze `decisions/`, and ask before other edits"* without modifying and recompiling Go.

---

## Decision

We adopt a **two-layer security sandwich** combining an unbreakable Go floor with an optional, workspace-scoped `.please/policy.sexp` predicate:

### 1. Layer A — Unbreakable Go Floor (Runs First)
* All [ADR 011](011-agent-sandboxing-execution-isolation.md) and [ADR 023](023-subprocess-recursion-guardrails-and-self-hosting-isolation.md) invariants remain hardcoded in Go and **cannot** be weakened by `.sexp`:
  * Workspace root containment and symlink escape rejection (`ValidateSafePath`).
  * Quarantined paths (`SensitivePathPatterns`: `.env`, `.ssh`, `.aws`, `vault.db`, `config.json`, **and `policy.sexp`**) plus workspace-relative `.please/`.
  * Shell restrictions (`sudo`, subshells, process substitution, blocked `please` subprocess, privileged `ENV_VAR_PROHIBITED` overrides, binary allow-list).
  * Coarse `SandboxPolicy` dispatch gating (`IsToolAllowedForPolicy`).

### 2. Layer B — Optional `.please/policy.sexp` Predicate (Runs Above the Floor)
* [`internal/tools/policy.go`](../internal/tools/policy.go) implements `PolicyEngine`, `CompilePolicy`, `LoadPolicyFile`, `DiscoverWorkspacePolicy`, and `Evaluate`.
* Auto-discovered from `<workspace>/.please/policy.sexp` inside `Manager.RegisterDefaultTools` ([`internal/engine/tool_defaults.go`](../internal/engine/tool_defaults.go)). When absent, existing behavior is completely unchanged.
* Compiled once into a sealed root environment (`env.Seal()`) and invoked per tool call as `(allow? tool category path command)` inside `env.Fork()` with tight `lang.EvalBudget{MaxSteps: 1000, MaxDepth: 32}`.
* Valid return values map to three explicit outcomes:
  * `'allow` / `true` (`DecisionAllow`): Skips `PermissionGate` (Go floor checks still execute inside the tool).
  * `'ask` (`DecisionAsk`): Routes the call through interactive `PermissionGate`.
  * `'deny` / `false` or `(list 'deny "custom hint")` (`DecisionDeny`): Skips `PermissionGate` and emits a structured `POLICY_SCRIPT_DENIED` `RejectionEnvelope` carrying the operator's custom hint.
* **Fail-Closed Guarantee:** Any evaluation error, budget exhaustion, or unrecognized return value returns `DecisionDeny` with a diagnostic hint.

### 3. Canonical Content-Addressing (`policy_hash`)
* `PolicyEngine.Hash` stores the 64-char SHA-256 hex digest from `lang.Hash(astRoot)` (whitespace- and comment-invariant).
* Projected into `CapabilityMap.PolicyHash` (`help` / `please help --json`) and stamped into `TurnProvenance.PolicyHash` and `TurnProvenance.PolicyParams["policy_hash"]` ([ADR 027](027-model-ergonomics-provenance-and-runway-wrapup.md)).
* Operators can validate and hash policies from the CLI with `please eval --hash -f .please/policy.sexp`.

---

## Consequences

### Positive
* Operators gain fine-grained, zero-recompile tool policies with custom model-facing deny hints.
* Hard ADR 011/023 guarantees remain mathematically unbypassable regardless of `.sexp` contents.
* `policy_hash` binds every vault trace to the exact canonical policy AST in force during that turn.
* `policy.sexp` quarantine prevents an agent from relaxing its own workspace rules.

### Neutral / Deferred
* Context-shaping curves (`ContextShaper`) and memory recall ranking remain in Go; adopting `internal/lang` for them is deferred until simpler policy deployments prove out in daily use.
