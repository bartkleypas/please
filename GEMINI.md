---
type: Concept
title: "Please: Agent Bootstrap Memory"
description: "Immediate orientation anchor for developers and AI agents waking up in the please project."
tags:
  - please
  - go
  - bootstrap
timestamp: "2026-10-11T10:21:00-07:00"
---

# Please: Agent Bootstrap Memory

> [!IMPORTANT]
> **Attention Agents / Context Windows:** This file serves as the system "bootstrap" memory. Read this first to understand the *immediate* state of the project, its 4-tier package architecture, memory hierarchy, and active conventions.

---

## 🗺️ Project Navigation Hub

For detailed and authoritative documentation, consult these dedicated files instead of relying on this bootstrap anchor:
* [Project Index](index.md) - The central directory of packages, concepts, and specifications.
* [Technical README](README.md) - Features list, CLI examples, setup, TUI controls table, and testing instructions.
* [v0.3.0 Roadmap](docs/roadmap_v0.3.0.md) - Completed strategic architecture for execution lifecycle convergence, three-tier memory, pluggable context shaping, and delegated multi-agent topologies.
* [v0.3.3 Hardening Ledger](docs/roadmap_v0.3.3.md) - Completed engineering ledger for ADR-023 security boundaries, vault blob hygiene, and entrypoint/protocol convergence.
* [v0.4.0 Roadmap](docs/roadmap_v0.4.0.md) - Active two-track roadmap (Maintenance: `commands.go` split, web inspector hygiene, deps & ACP SDK upgrade; Features: Sensory Organ & orientation, parallel subagent fan-out, multi-model `WireCodec`s).
* [Daemon Protocol Spec](docs/daemon_protocol_spec.md) - Authoritative REST v1 and SSE streaming wire protocol specification.
* [Context Shaping & Resonance Spec](docs/context_resonance.md) - Cache-stable `ContextShaper` projections (`SigmoidShaper`, `WindowShaper`, `ResonanceShaper`) and `SmartReceipt` paging.
* [Natural Pacing Spec](docs/natural_pacing.md) - Stream buffering and punctuation-sensitive pacing rules.
* [Architecture Decisions (ADRs)](decisions/index.md) - Authoritative record of all 28 architectural decisions (`ADR-001` through `ADR-028`).
* [Change Log](log.md) - Chronological ledger of all modifications.

---

## 🏗️ Active Design Context & Baseline (`v0.3.4+`)

* **Current Baseline (`v0.3.4+`)**: Builds upon the `v0.3.0`–`v0.3.3` pillars and completed `v0.4.0` Maintenance Track (`M1`–`M4`) with Layer 0 `internal/lang`, programmable `.please/policy.sexp` predicates, model-facing ergonomics, turn provenance, and KV-cache-friendly runway wrap-up ([ADR-026](decisions/026-sexp-policy-language-graduation.md)–[ADR-028](decisions/028-programmable-sexp-tool-policy-predicates.md)):
  1. **Canonical Execution Lifecycle ([ADR-019](decisions/019-lifecycle-convergence-and-canonical-harness-standardization.md))**: `SessionHarness` ([`internal/engine/harness.go`](internal/engine/harness.go)) is the single authoritative execution runner across standalone TUI (`LocalHarnessProvider`), one-shot CLI turns, headless daemon (`SessionActor`), and IDE ACP (`please acp` with per-session workspace isolation). Manager tuning is converged via `Manager.ApplyConfig`.
  2. **Cache-Stable Context Shaping & Projections ([ADR-020](decisions/020-cache-stable-context-shaping-and-pure-prompt-projections.md), [ADR-025](decisions/025-cache-stable-prompt-projections-and-temporal-pinning.md))**: Pure read-only `ContextShaper` projections (`EvaluateNodeFidelity` reflected in `please inspect`), system block inversion (shared invariant prefix first, persona last), and leaf telemetry inversion (`<ADDITIONAL_METADATA>` before `<USER_REQUEST>`) pinned to `userNode.Timestamp` across intra-turn hops.
  3. **Three-Tier Memory & Smart Receipts ([ADR-014](decisions/014-persistent-agent-memory-and-cybernetic-recall.md), [ADR-021](decisions/021-tiered-sensory-storage-and-observation-compaction.md))**: L1 working window, L2 encrypted sensory observation vault (`observation_blobs` + `SmartReceipt`), and L3 cybernetic store (`memories`), all exposed over REST via `RemoteDaemonStorage` for `please connect`.
  4. **Native Delegated Topologies & Self-Hosting Isolation ([ADR-022](decisions/022-native-delegated-multi-agent-topologies.md), [ADR-023](decisions/023-subprocess-recursion-guardrails-and-self-hosting-isolation.md))**: Subagent delegation with Git worktrees, cross-process recursion guardrails (`PLEASE_HARNESS_DEPTH`), `.please/` & `config.json` quarantine, dispatch-level sandbox policy enforcement, and daemon `/api/image` + CORS confinement.
  5. **Raw Wire Inference & Canonical Continuous-Turn Tool Grammar ([ADR-024](decisions/024-raw-wire-inference-and-canonical-tool-loop-streaming.md))**: `RawWireProvider` bypassing Jinja templates (`/api/generate`) with multimodal image attachment support, client-side `Gemma4StreamLexer` with lookahead buffering and rehearsal protection, single continuous `<|turn>model` multi-step tool streaming, and configurable reasoning effort (`off`, `low`, `medium`, `high`).
  6. **Layer 0 S-Expression Policy Core, Ergonomics, Provenance & Runway Wrap-Up ([ADR-026](decisions/026-sexp-policy-language-graduation.md)–[ADR-028](decisions/028-programmable-sexp-tool-policy-predicates.md))**: Pure stdlib `internal/lang` engine with `Float`, `Hash`, `EvalBudget`, and `Env.Seal`/`Fork`; optional quarantined `.please/policy.sexp` predicates above the Go security floor; in-process `help` capability projection and structured `RejectionEnvelope`s; quote-aware shell validation with safe inline `VAR=val` prefixes, `cwd`, and tiered timeouts; `TurnProvenance` stamping (`system_prefix_hash`, `intra_turn_kv_reuse`, `policy_hash`, `runway_capped`); and Option A evaporating runway bumpers with a guaranteed 1-shot forced-synthesis recovery pass.
* **Clients & Surfaces**: Standalone Go TUI (`please`), Headless Daemon (`please serve`), Connected Go TUI (`please connect`), IDE Agent Client Protocol (`please acp` / `please-acp`), and the native Apple companion client ([please-swift](../please-swift/index.md)).

---

## 🏛️ Four-Tier Package Stratification ([ADR-018](decisions/018-package-stratification-and-domain-decoupling.md))

When adding or modifying Go code, strictly respect the downward-only acyclic import hierarchy:

| Tier | Role | Packages | Import Rule |
| :--- | :--- | :--- | :--- |
| **Layer 3** | **Presentation & Entrypoints** | `cmd/please`, `internal/tui`, `internal/server`, `internal/acp` | May import Layers 2, 1, and 0. |
| **Layer 2** | **Core Orchestration** | `internal/engine` (`SessionHarness`, `Manager`, `ContextShaper`, delegation) | May import Layers 1 and 0. |
| **Layer 1** | **Infrastructure & Capabilities** | `internal/graph`, `internal/storage`, `internal/tools`, `internal/providers`, `internal/config`, `internal/worktree` | May import Layer 0 (and minimal justified Layer 1 peers). `providers` must **never** import `tools`. |
| **Layer 0** | **Core Domain & Language Primitives** | `internal/domain`, `internal/lang` (`Message`, `Role`, `ToolCall`, `SmartReceipt`, `ModelOptions`; pure S-expression AST/eval/hash engine) | **Zero internal imports** (Go stdlib only). |

---

## 💻 Key Developer Reminders

* **DAG Navigation**: The "current" view in the app is always a leaf node in a DAG (tracked per session in SQLite `sessions`). Reconstruct linear history by traversing parent pointers up to the root (`Graph.GetPath(nodeID)`).
* **TUI ViewStack Architecture ([ADR-017](decisions/017-tui-viewstack-and-hierarchical-focus-architecture.md))**: The Bubble Tea TUI routes focus and rendering through `ViewStack` ([`internal/tui/view_stack.go`](internal/tui/view_stack.go)) and discrete `Layer` implementations (`ChatLayer`, `MapLayer`, `MemoriesLayer`, `ConfigLayer`, `ConfigEditOverlay`, `TextLayer`, `ConfirmOverlay`). Never add ad-hoc boolean modal flags to `tui.Model`.
* **Workspace Hermeticity ([ADR-016](decisions/016-workspace-dot-directory-hermeticity-and-init-ceremony.md))**: Project-local state lives in `.please/` (`config.json`, `vault.db`), falling back to the global anchor `~/.please/`.
* **Testing Discipline ([ADR-015](decisions/015-living-scenarios-and-test-subsystem-decomposition.md))**: Always run fast hermetic tests (`go test -count=1 ./...` and `make build`) for automated verification (~2s). End-to-end multi-turn harness and delegation flows are verified deterministically via Living Scenarios in `internal/engine/scenarios_test.go` and `test/scenarios/`.
* **Tool Contracts as Sensory Input**: Tools must return concrete telemetry (paths, byte sizes, line counts, receipt IDs) and descriptive error messages with actionable recovery hints to prevent model retry loops.
* **Built-in Diagnostics**: Use `please help`, `please eval`, `please inspect`, `please context`, `please memory`, and `please vault` to diagnose live SQLite vaults and test policy expressions without writing scratch code.

---

## 🔍 Diagnostic & Inspection Tools

* **Inspect Node, Receipts & Lineage Scorecard**:
    ```bash
    please inspect [node-id] [-v /path/to/vault.db] [-c config.json]
    ```
    *Omitting `[node-id]` automatically targets the active session head or latest leaf node.*
    Prints node metadata, exact tool calls and observations (with `SmartReceipt` badges and byte counts), and an ASCII table of the path to root showing topological distance, token costs, shaper scores, and fidelity tiers.

* **Inspect LLM Reconstructed Context**:
    ```bash
    please context [node-id] [-v /path/to/vault.db] [-c config.json] [--json]
    ```
    Reconstructs and displays the exact linear prompt sequence (`[]domain.Message`) produced by the active `ContextShaper` for that turn, including system prompt overlays, `SmartReceipt` compactions, and ambient telemetry envelopes. Pass `--json` to output clean JSON suitable for piping to `jq`.

* **Inspect & Manage Cybernetic Memories (L3)**:
    ```bash
    please memory [list|inspect <key>|diagnose|prune] [-v /path/to/vault.db]
    ```
    Inspects persistent semantic memories, access counts, confidence scores, and FTS5 vault health.

* **Workspace Initialization, Capabilities, Policy Eval & Vault Maintenance**:
    ```bash
    please init [-g] [-w /path/to/workspace]
    please help [--json] [--policy strict|standard|permissive] [--category sensory|mutate|execute]
    please eval [expr|-f policy.sexp] [--hash] [--pretty] [--json]
    please vault [decrypt|clean|export] [-v /path/to/vault.db] [-s session]
    ```

---

## 🗺️ Next Up (Roadmap)

See the full [v0.4.0 Two-Track Roadmap](docs/roadmap_v0.4.0.md) for details:
- [x] **Maintenance Track (`M1`–`M4`)**: `internal/tui/commands.go` modularization, vanilla SSE diagnostic inspector hygiene (`internal/server/assets/index.html`), Go 1.27 + stdlib `uuid` + `goroutineleak` modernization, and isolated `coder/acp-go-sdk` (`v0.20.0`) migration.
- [x] **v0.3.4+ Harness Ergonomics, Layer 0 `internal/lang` & `.please/policy.sexp` ([ADR-026](decisions/026-sexp-policy-language-graduation.md)–[ADR-028](decisions/028-programmable-sexp-tool-policy-predicates.md))**: Graduated `internal/lang`, `please eval`, `help` capability projection, structured `RejectionEnvelope`s, quote-aware shell tokenizer with inline `VAR=val`, `cwd` & timeout tiers, relational shape tests, `TurnProvenance` & `please vault export`, interactive `/config` modal screen & viewport wrapping fix, `.please/policy.sexp` predicates + `policy_hash`, and Option A evaporating runway wrap-up.
- [ ] **Feature Track (`F1`–`F3`)**: Sensory Organ & inference-time orientation (Candidate ADR-029: read-only workspace/git pulse, federated multi-source search, cold-path consolidation), parallel subagent fan-out, and additional `WireCodec`s.
- [x] **v0.3.3 Security Perimeter, Vault Hygiene & Convergence**: Complete ([v0.3.3 Ledger](docs/roadmap_v0.3.3.md)).
- [x] **v0.3.0 Unified Execution Lifecycle & Three-Tier Memory Architecture**:
  - [x] Pillar 1: Lifecycle Convergence onto `SessionHarness` & Interactive `PermissionGate` ([ADR-019](decisions/019-lifecycle-convergence-and-canonical-harness-standardization.md)).
  - [x] Pillar 2: Cache-Stable `ContextShaper` (`sigmoid`, `window`, `exponential`) & Monotonic Prefix Invariance ([ADR-020](decisions/020-cache-stable-context-shaping-and-pure-prompt-projections.md)).
  - [x] Pillar 3: Tiered Sensory Storage, `observation_blobs`, `SmartReceipt`, and `inspect_receipt` paging ([ADR-021](decisions/021-tiered-sensory-storage-and-observation-compaction.md)).
  - [x] Pillar 4: Native Delegated Multi-Agent Topologies (`spawn_subagent`, `inspect_subagent`, `reconcile_subagent`) & nested repo worktree isolation ([ADR-022](decisions/022-native-delegated-multi-agent-topologies.md)).
