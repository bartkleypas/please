---
type: Component
title: "internal/lang — Pure S-Expression Policy Language Core"
description: "Layer 0 zero-dependency S-expression reader, lexical evaluator, and canonical serializer graduated from please-ship/internal/sexp (ADR 026)."
tags:
  - please
  - go
  - lang
  - sexp
  - layer-0
timestamp: "2026-12-26T06:45:00-08:00"
---

# `internal/lang` — Pure S-Expression Policy Language Core

Graduated from `please-ship/internal/sexp` per [ADR 026](../../decisions/026-sexp-policy-language-graduation.md). Sits at **Layer 0** (ADR 018) with zero internal or external dependencies (Go standard library only) and zero ambient I/O.

## Files
* `token.go` — Position-tracking tokenizer (`Tokenize`, `Token`, `Pos`, `ParseError`).
* `parser.go` — Recursive-descent parser (`Parse`, `ParseOne`).
* `ast.go` — Unified `Value` AST (`Int`, `String`, `Bool`, `Nil`, `Symbol`, `List`, `Closure`, `Builtin`), `Equal`, canonical `Format`, and `PrettyPrint`.
* `env.go` — Lexical `Env` with parent-chain lookup.
* `eval.go` — Lexical evaluator (`Eval`, `EvalAll`, `EvalString`, `Apply`, `EvalError`).
* `builtins.go` — Pure arity-checked primitives (`DefaultEnv`, `SpecialForms`, `BuiltinNames`).
* `parser_test.go` & `eval_test.go` — Hermetic unit tests covering lexing, parsing, canonical formatting, closures, lexical scoping, and error diagnostics.
