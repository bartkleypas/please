---
type: Decision
title: "026: Graduating the S-Expression Policy Language Core into internal/lang"
description: "Formalizes the graduation of the zero-dependency S-expression reader, lexical evaluator, and canonical formatter from please-ship/internal/sexp into please/internal/lang, establishing its Layer 0 purity boundary and policies-as-data contract."
tags:
  - please
  - go
  - architecture
  - decision
  - adr
  - lang
  - sexp
  - policies-as-data
timestamp: "2026-12-26T06:45:00-08:00"
---

# ADR 026: Graduating the S-Expression Policy Language Core into `internal/lang`

## Status

Accepted

---

## Context

In the companion reference sandbox (`please-ship`), we built and validated a minimal, zero-dependency S-expression engine (`internal/sexp/`) with a position-tracking tokenizer, recursive-descent parser, unified `Value` AST, lexical environment with closures, arity-checked built-ins, and canonical deterministic `Format`/`PrettyPrint`.

Empirical sweeps across local open-weight models (Gemma 4, Qwen 3.8) in `please-ship` surfaced two complementary lessons (documented in `please-ship` ADR-0002, ADR-0004, and ADR-0005):

1. **Model-facing ergonomics belong to a self-describing verb surface:** Small local models are weak at authoring novel S-expressions from scratch, but navigate a compiled, policy-aware verb/tool tree (`help` + non-dead-end structured rejections) effectively.
2. **Canonical data-as-policy belongs to a pure S-expression substrate:** A deterministic canonical serializer (`Format(v)`) gives any policy expression a stable content-hash identity (`policy_hash`), pairing cleanly with turn provenance stamping and model-free relational shape tests.

Now that `please` has landed the model-facing capability projection (`help`), non-dead-end rejection envelopes, relational `ContextShaper` shape tests, and ADR-0004 turn provenance stamping, we want to graduate the proven S-expression core from `please-ship/internal/sexp/` into `please/internal/lang/` under strict architectural boundaries.

---

## Decision

### 1. Package Placement & ADR 018 Layering
We introduce `internal/lang` as a **Layer 0 pure foundation package** (alongside `internal/domain`):
* **Zero internal dependencies:** `internal/lang` must never import `internal/engine`, `internal/tools`, `internal/storage`, `internal/config`, or any other `internal/*` package.
* **Zero external dependencies:** Go standard library only.
* **Pure evaluation core:** `internal/lang` performs zero ambient filesystem, network, process, or clock I/O. Any host capabilities must be explicitly injected as `Builtin` functions by higher layers (`internal/tools` / `internal/engine`) under active `SandboxPolicy` and [ADR 023](023-subprocess-recursion-guardrails-and-self-hosting-isolation.md) guardrails.

### 2. Multi-File Modular Layout
Rather than collapsing the engine into a single monolith, we preserve the cohesive six-file decomposition proven in `please-ship`:
* `token.go` — `Pos`, `TokenKind`, `Token`, `ParseError`, `Tokenize` (supporting `;` line comments, string escapes, `'expr` quote sugar, signed integers, booleans, `nil`, and symbols).
* `parser.go` — `Parse` (multi-form), `ParseOne` (single-form with trailing-token rejection).
* `ast.go` — Unified `Value` AST (`Int`, `String`, `Bool`, `Nil`, `Symbol`, `List`, `Closure`, `Builtin`), structural `Equal`, canonical deterministic `Format`, `PrettyPrint`, and content-addressing `Hash`.
* `env.go` — Lexical `Env` with parent-chain lookup and mutation.
* `eval.go` — `EvalError` (with lexical `Frames` call-stack attribution), `Eval`, `EvalAll`, `EvalString`, `Apply`, and special forms (`quote`, `if`, `define`, `lambda`, `let`, `and`, `or`).
* `builtins.go` — `SpecialForms`, `BuiltinNames`, and `DefaultEnv` with arity-checked pure list, predicate (`not`, `null?`, `eq?`, etc.), arithmetic, comparison, string (`string-append`), and higher-order (`apply`) primitives.

### 3. Explicit Boundary: Policies-as-Data, Not Forced Model Syntax
* The **model-facing surface** in `please` remains the self-describing tool/verb projection (`help`, `ToolRegistry`, structured `RejectionEnvelope`). Models are never forced to author raw S-expressions to invoke workspace tools.
* `internal/lang` serves as the **canonical policy and expression engine** underneath `please`—enabling future declarative shaper/sandbox policies, canonical `policy_hash` provenance, and inspectable DAG-stored expressions without polluting the core runtime with an ad-hoc parser.

---

## Consequences

### Positive
* **Zero-risk graduation:** Brings over a tested, zero-dependency, deterministic S-expression core with full unit coverage (`parser_test.go`, `eval_test.go`).
* **Strict acyclicity (ADR 018):** Because `internal/lang` is Layer 0 with zero internal imports, any higher tier (`config`, `tools`, `engine`, `cmd/please`) can adopt it cleanly when a concrete policy earns being expressed as data.
* **Canonical identity:** `lang.Format(v)` provides deterministic serialization ready for `policy_hash` provenance stamping.

### Neutral / Deferred
* No existing `ContextShaper` or `SandboxPolicy` Go implementation is replaced in this ADR; wiring specific policies or host bridges into `internal/lang` will be evaluated incrementally in follow-up work once justified by real policy complexity.
