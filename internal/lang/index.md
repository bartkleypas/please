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
* `parser.go` — Recursive-descent parser (`Parse`, `ParseOne`) supporting signed integers, finite floats, strings with escapes, booleans, `nil`, `'quote` sugar, and symbols.
* `ast.go` — Unified `Value` AST (`Int`, `Float` with `NormalizeFloat`, `String`, `Bool`, `Nil`, `Symbol`, `List`, `Closure`, `Builtin`), structural `Equal`, canonical deterministic `Format`, `PrettyPrint`, and SHA-256 content-addressing `Hash`.
* `env.go` — Lexical `Env` with parent-chain lookup, `Seal`, `IsSealed`, `Fork`, and `TryDefine` for race-free concurrent sharing.
* `eval.go` — Lexical evaluator (`Eval`, `EvalContext`, `EvalAll`, `EvalAllContext`, `EvalString`, `EvalStringContext`, `Apply`), `EvalBudget` (`MaxSteps`, `MaxDepth`), context cancellation, short-circuiting `and`/`or` special forms, and `EvalError` with lexical `Frames` / `FormatStack`.
* `builtins.go` — Pure arity-checked primitives (`DefaultEnv`, `SpecialForms`, `BuiltinNames`): list ops, predicates (`eq?`, `not`, `null?`, `string?`, `number?`, `int?`, `float?`, `non-empty?`), numeric arithmetic/comparisons with exact `Int` preservation and `Float` promotion, string ops (`string-append`, `string-prefix?`, `string-contains?`), and `apply`.
* `parser_test.go` & `eval_test.go` — Hermetic unit tests covering lexing, parsing, canonical formatting & hashing, `Float` round-tripping, closures, `and`/`or`, `EvalBudget`/cancellation, concurrent `-race` `Env.Seal`/`Fork`, and call-frame stack traces.
