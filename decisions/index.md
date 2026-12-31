---
type: Decision
title: "Architecture Decision Records (ADRs) Index"
description: "This index tracks key architectural decisions and engineering conventions throughout the lifecycle of the Please TUI application."
tags:
  - please
  - go
  - decision
  - index
timestamp: "2026-07-05T14:31:50-07:00"
---

# Architecture Decision Records (ADRs) Index

This index tracks key architectural decisions and engineering conventions throughout the lifecycle of the `Please` TUI application.

## Decision Records

* [001-tui-framework](001-tui-framework.md) - Selection of Charm Bubble Tea and Lipgloss for the terminal user interface.
* [002-graph-sqlite-storage](002-graph-sqlite-storage.md) - SQLite (WAL mode) database choice for persisting Directed Acyclic Graph (DAG) conversation nodes.
* [003-embedded-visualizer](003-embedded-visualizer.md) - Embed a lightweight Go HTTP server with static HTML/JS visualizer assets.
* [004-swift-apple-ecosystem-evolution](004-swift-apple-ecosystem-evolution.md) - Swift port strategy, iPad Mini device jump, and Intel Mac development bridge strategy.
* [005-modular-tools-extraction](005-modular-tools-extraction.md) - Extraction and decomposition of tool execution, sandboxing, and default tools from internal/engine into internal/tools.
* [006-modular-providers-extraction](006-modular-providers-extraction.md) - Extraction of LLM provider drivers, wire serialization protocols, and message contracts from internal/engine into internal/providers.
* [007-multi-session-daemon-branch-concurrency](007-multi-session-daemon-branch-concurrency.md) - Multi-session daemon architecture, cursor decoupling, branch-isolated compactions, and workspace sandboxing.
* [008-modular-config-extraction](008-modular-config-extraction.md) - Extraction of configuration schemas, directory discovery, and migration into internal/config.
* [009-modular-storage-extraction](009-modular-storage-extraction.md) - Extraction of SQLite WAL, JSONL, remote storage proxy, and vault encryption into internal/storage.
* [010-pure-dag-graph-extraction](010-pure-dag-graph-extraction.md) - Extraction of the pure in-memory conversation Node and DAG Graph data structures into internal/graph.
* [011-agent-sandboxing-execution-isolation](011-agent-sandboxing-execution-isolation.md) - Hardened agent sandboxing, credential quarantine, policy tiering (demoting raw shell access), and execution isolation without external container dependencies.
* [012-agent-client-protocol-support](012-agent-client-protocol-support.md) - Agent Client Protocol (ACP) support, stdio JSON-RPC harness integration, and human-in-the-loop tool authorization for modern IDEs (Zed, JetBrains, Xcode).
* [013-acoustic-theatrics-phonic-staging-and-talon-tap-telemetry](013-acoustic-theatrics-phonic-staging-and-talon-tap-telemetry.md) - Terminal bell staging (\a), turn-completion acoustic telemetry, and the journey from overengineered DSP pipelines to pure ASCII 0x07 simplicity.
* [014-persistent-agent-memory-and-cybernetic-recall](014-persistent-agent-memory-and-cybernetic-recall.md) - Persistent SQLite agent memory store, cybernetic memory_* tool suite (store, recall, delete, diagnose), and diagnostic inspection telemetry.
* [015-living-scenarios-and-test-subsystem-decomposition](015-living-scenarios-and-test-subsystem-decomposition.md) - End-to-End (E2E) living scenarios, seeded database fixtures, and test subsystem repatriation (retiring 'livefire' jargon).
* [016-workspace-dot-directory-hermeticity-and-init-ceremony](016-workspace-dot-directory-hermeticity-and-init-ceremony.md) - Workspace dot-directory hermeticity (.please/), universal global anchor (~/.please/), and the 'please init' setup ceremony.
* [017-tui-viewstack-and-hierarchical-focus-architecture](017-tui-viewstack-and-hierarchical-focus-architecture.md) - TUI ViewStack, hierarchical focus isolation, and modal compositing to retire boolean state sprawl and eliminate keystroke leakage.
* [018-package-stratification-and-domain-decoupling](018-package-stratification-and-domain-decoupling.md) - Strict four-tier architectural layering, zero-dependency core domain extraction (internal/domain), and elimination of inverted leaf dependencies and engine facade sprawl.
* [019-lifecycle-convergence-and-canonical-harness-standardization](019-lifecycle-convergence-and-canonical-harness-standardization.md) - Execution lifecycle convergence onto SessionHarness, retiring redundant TUI dispatch machinery, eliminating metadata segment hacks, and unifying turn state machines.
* [020-cache-stable-context-shaping-and-pure-prompt-projections](020-cache-stable-context-shaping-and-pure-prompt-projections.md) - Pure read-only ContextShaper prompt projection interface, retiring wall-clock time decay, and establishing monotonic prefix invariance for KV-cache reuse.
* [021-tiered-sensory-storage-and-observation-compaction](021-tiered-sensory-storage-and-observation-compaction.md) - Tiered sensory retention in SQLite vault, out-of-band telemetry blobs, deterministic Smart Receipts, and addressable observation paging via virtual pointers.
* [022-native-delegated-multi-agent-topologies](022-native-delegated-multi-agent-topologies.md) - Native in-engine agent delegation via spawn_subagent, bounded single-turn execution loops, isolated Git worktrees, and synthesized perception feedback.
* [023-subprocess-recursion-guardrails-and-self-hosting-isolation](023-subprocess-recursion-guardrails-and-self-hosting-isolation.md) - Cross-process recursion sentinels (PLEASE_HARNESS_DEPTH), config.json quarantine, dispatch-level sandbox policy enforcement, and subagent privilege-escalation prevention.
* [024-raw-wire-inference-and-canonical-tool-loop-streaming](024-raw-wire-inference-and-canonical-tool-loop-streaming.md) - Raw wire inference (`/api/generate`), client-side `WireCodec` control token lexing, and canonical continuous-turn tool streaming aligned with model-native grammars (Gemma 4).
* [025-cache-stable-prompt-projections-and-temporal-pinning](025-cache-stable-prompt-projections-and-temporal-pinning.md) - System prompt inversion for KV-cache prefix sharing across personas, leaf telemetry inversion for user-attentional focus, temporal pinning across intra-turn tool hops, and multi-tool segment unpacking.
* [026-sexp-policy-language-graduation](026-sexp-policy-language-graduation.md) - Graduating the zero-dependency S-expression reader, lexical evaluator, and canonical formatter from `please-ship/internal/sexp` into Layer 0 `internal/lang` under a policies-as-data boundary.
* [027-model-ergonomics-provenance-and-runway-wrapup](027-model-ergonomics-provenance-and-runway-wrapup.md) - In-process `help` capability projection, structured `RejectionEnvelope`s, quote-aware shell validation with inline `VAR=val` prefixes, relational shape tests, `TurnProvenance` with `please vault export`, and Option A evaporating runway wrap-up.
* [028-programmable-sexp-tool-policy-predicates](028-programmable-sexp-tool-policy-predicates.md) - Two-layer security sandwich pairing the unbreakable Go floor with optional quarantined `.please/policy.sexp` predicates, fail-closed `EvalBudget`/`Env.Seal`, and canonical `policy_hash` provenance.
* [029-network-egress-isolation-and-governed-egress-channels](029-network-egress-isolation-and-governed-egress-channels.md) - (Proposed) Offline-by-default OS-enforced subprocess isolation, legible network cosmology in `help`/rejections, external provenance tagging against memory laundering, and optional governed `net_fetch` / `CONNECT`-passthrough egress architecture.
