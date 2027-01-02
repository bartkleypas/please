package lang

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	// DefaultMaxSteps is the default evaluation step fuel budget when EvalBudget.MaxSteps <= 0.
	DefaultMaxSteps = 100000
	// DefaultMaxDepth is the default maximum nested call depth when EvalBudget.MaxDepth <= 0.
	DefaultMaxDepth = 256
)

// EvalBudget bounds evaluation fuel (steps) and nested call depth to prevent runaway
// loops or stack overflows in agent-authored or policy expressions.
type EvalBudget struct {
	MaxSteps int // <= 0 defaults to DefaultMaxSteps
	MaxDepth int // <= 0 defaults to DefaultMaxDepth
}

type evalState struct {
	ctx      context.Context
	steps    int
	maxSteps int
	depth    int
	maxDepth int
}

func newEvalState(ctx context.Context, budget EvalBudget) *evalState {
	maxSteps := budget.MaxSteps
	if maxSteps <= 0 {
		maxSteps = DefaultMaxSteps
	}
	maxDepth := budget.MaxDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}
	return &evalState{
		ctx:      ctx,
		maxSteps: maxSteps,
		maxDepth: maxDepth,
	}
}

func (s *evalState) step() error {
	s.steps++
	if s.ctx != nil && (s.steps == 1 || s.steps%64 == 0) {
		if err := s.ctx.Err(); err != nil {
			return evalErrorf("evaluation cancelled: %v", err)
		}
	}
	if s.steps > s.maxSteps {
		return evalErrorf("evaluation step budget exceeded (%d steps)", s.maxSteps)
	}
	return nil
}

func (s *evalState) enter() error {
	s.depth++
	if s.depth > s.maxDepth {
		s.depth--
		return evalErrorf("maximum call depth exceeded (%d)", s.maxDepth)
	}
	return nil
}

func (s *evalState) leave() {
	if s.depth > 0 {
		s.depth--
	}
}

// EvalError represents a runtime evaluation error (undefined symbol, arity,
// type mismatch, division by zero, etc.) with optional lexical call-frame attribution.
type EvalError struct {
	Message string
	Frames  []string // Innermost-to-outermost call frame labels
}

// Error implements the error interface.
func (e *EvalError) Error() string {
	return "sexp eval error: " + e.Message
}

// FormatStack returns a human-readable call stack string (innermost -> outermost),
// or "" if no call frames were recorded.
func (e *EvalError) FormatStack() string {
	if e == nil || len(e.Frames) == 0 {
		return ""
	}
	return strings.Join(e.Frames, " <- ")
}

func appendEvalFrame(err error, frame string) error {
	if err == nil || frame == "" {
		return err
	}
	var evalErr *EvalError
	if errors.As(err, &evalErr) && evalErr != nil {
		evalErr.Frames = append(evalErr.Frames, frame)
	}
	return err
}

func evalErrorf(format string, args ...any) error {
	return &EvalError{Message: fmt.Sprintf(format, args...)}
}

// isTruthy defines truthiness using Clojure-style semantics:
// only false and nil are falsy; all other values (including 0, "", and ()) are truthy.
func isTruthy(v Value) bool {
	switch tv := v.(type) {
	case Bool:
		return bool(tv)
	case Nil:
		return false
	default:
		return true
	}
}

// Eval evaluates a single S-expression value in the given lexical environment
// using DefaultMaxSteps and DefaultMaxDepth.
func Eval(expr Value, env *Env) (Value, error) {
	return EvalContext(context.Background(), expr, env, EvalBudget{})
}

// EvalContext evaluates a single S-expression value bounded by ctx and budget.
func EvalContext(ctx context.Context, expr Value, env *Env, budget EvalBudget) (Value, error) {
	return evalWithState(expr, env, newEvalState(ctx, budget))
}

func evalWithState(expr Value, env *Env, state *evalState) (Value, error) {
	if env == nil {
		return nil, evalErrorf("cannot evaluate in nil environment")
	}
	if expr == nil {
		return nil, evalErrorf("cannot evaluate nil expression")
	}
	if err := state.step(); err != nil {
		return nil, err
	}

	switch v := expr.(type) {
	case Int, Float, String, Bool, Nil, *Closure, *Builtin:
		return expr, nil

	case Symbol:
		val, ok := env.Get(string(v))
		if !ok {
			return nil, evalErrorf("undefined symbol %q", string(v))
		}
		return val, nil

	case List:
		if len(v.Items) == 0 {
			return nil, evalErrorf("cannot evaluate empty list ()")
		}

		if head, ok := v.Items[0].(Symbol); ok {
			switch head {
			case "quote":
				return evalQuote(v.Items[1:])
			case "if":
				return evalIf(v.Items[1:], env, state)
			case "define":
				return evalDefine(v.Items[1:], env, state)
			case "lambda":
				return evalLambda(v.Items[1:], env)
			case "let":
				return evalLet(v.Items[1:], env, state)
			case "and":
				return evalAnd(v.Items[1:], env, state)
			case "or":
				return evalOr(v.Items[1:], env, state)
			case "cond":
				return evalCond(v.Items[1:], env, state)
			}
		}

		return evalCall(v.Items[0], v.Items[1:], env, state)

	default:
		return nil, evalErrorf("unsupported expression type %T", expr)
	}
}

// EvalAll evaluates each expression sequentially in env and returns the final result
// (or nil if exprs is empty).
func EvalAll(exprs []Value, env *Env) (Value, error) {
	return EvalAllContext(context.Background(), exprs, env, EvalBudget{})
}

// EvalAllContext evaluates each expression sequentially in env bounded by ctx and budget.
func EvalAllContext(ctx context.Context, exprs []Value, env *Env, budget EvalBudget) (Value, error) {
	return evalAllWithState(exprs, env, newEvalState(ctx, budget))
}

func evalAllWithState(exprs []Value, env *Env, state *evalState) (Value, error) {
	if env == nil {
		return nil, evalErrorf("cannot evaluate in nil environment")
	}
	var result Value = Nil{}
	for _, expr := range exprs {
		var err error
		result, err = evalWithState(expr, env, state)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// EvalString parses src and evaluates all top-level expressions in env.
func EvalString(src string, env *Env) (Value, error) {
	return EvalStringContext(context.Background(), src, env, EvalBudget{})
}

// EvalStringContext parses src and evaluates all top-level expressions in env bounded by ctx and budget.
func EvalStringContext(ctx context.Context, src string, env *Env, budget EvalBudget) (Value, error) {
	exprs, err := Parse(src)
	if err != nil {
		return nil, err
	}
	return EvalAllContext(ctx, exprs, env, budget)
}

func evalQuote(args []Value) (Value, error) {
	if len(args) != 1 {
		return nil, evalErrorf("quote expects 1 argument, got %d", len(args))
	}
	return args[0], nil
}

func evalIf(args []Value, env *Env, state *evalState) (Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, evalErrorf("if expects 2 or 3 arguments, got %d", len(args))
	}
	cond, err := evalWithState(args[0], env, state)
	if err != nil {
		return nil, err
	}
	if isTruthy(cond) {
		return evalWithState(args[1], env, state)
	}
	if len(args) == 3 {
		return evalWithState(args[2], env, state)
	}
	return Nil{}, nil
}

func evalAnd(args []Value, env *Env, state *evalState) (Value, error) {
	var result Value = Bool(true)
	for _, arg := range args {
		val, err := evalWithState(arg, env, state)
		if err != nil {
			return nil, err
		}
		if !isTruthy(val) {
			return val, nil
		}
		result = val
	}
	return result, nil
}

func evalOr(args []Value, env *Env, state *evalState) (Value, error) {
	var result Value = Bool(false)
	for _, arg := range args {
		val, err := evalWithState(arg, env, state)
		if err != nil {
			return nil, err
		}
		if isTruthy(val) {
			return val, nil
		}
		result = val
	}
	return result, nil
}

func evalDefine(args []Value, env *Env, state *evalState) (Value, error) {
	if len(args) < 2 {
		return nil, evalErrorf("define requires at least 2 arguments, got %d", len(args))
	}

	switch target := args[0].(type) {
	case Symbol:
		if len(args) != 2 {
			return nil, evalErrorf("define %s expects 1 value expression, got %d", target, len(args)-1)
		}
		val, err := evalWithState(args[1], env, state)
		if err != nil {
			return nil, err
		}
		if err := env.TryDefine(string(target), val); err != nil {
			return nil, err
		}
		return val, nil

	case List:
		if len(target.Items) == 0 {
			return nil, evalErrorf("define function target cannot be empty list ()")
		}
		fnName, ok := target.Items[0].(Symbol)
		if !ok {
			return nil, evalErrorf("define function name must be a symbol, got %s", Format(target.Items[0]))
		}
		params, err := extractParamNames(target.Items[1:], "define")
		if err != nil {
			return nil, err
		}
		closure := &Closure{
			Name:   string(fnName),
			Params: params,
			Body:   args[1:],
			Env:    env,
		}
		if err := env.TryDefine(string(fnName), closure); err != nil {
			return nil, err
		}
		return closure, nil

	default:
		return nil, evalErrorf("define target must be a symbol or (name params...), got %s", Format(args[0]))
	}
}

func evalLambda(args []Value, env *Env) (Value, error) {
	if len(args) < 2 {
		return nil, evalErrorf("lambda requires parameter list and at least 1 body expression")
	}
	paramList, ok := args[0].(List)
	if !ok {
		return nil, evalErrorf("lambda parameter list must be a list, got %s", Format(args[0]))
	}
	params, err := extractParamNames(paramList.Items, "lambda")
	if err != nil {
		return nil, err
	}
	return &Closure{
		Params: params,
		Body:   args[1:],
		Env:    env,
	}, nil
}

func evalLet(args []Value, env *Env, state *evalState) (Value, error) {
	if len(args) < 2 {
		return nil, evalErrorf("let requires binding list and at least 1 body expression")
	}
	bindingsList, ok := args[0].(List)
	if !ok {
		return nil, evalErrorf("let bindings must be a list, got %s", Format(args[0]))
	}

	type letBinding struct {
		name string
		expr Value
	}

	parsed := make([]letBinding, 0, len(bindingsList.Items))
	seen := make(map[string]struct{}, len(bindingsList.Items))

	for _, raw := range bindingsList.Items {
		pair, ok := raw.(List)
		if !ok || len(pair.Items) != 2 {
			return nil, evalErrorf("let binding must be a (name expr) pair, got %s", Format(raw))
		}
		sym, ok := pair.Items[0].(Symbol)
		if !ok {
			return nil, evalErrorf("let binding name must be a symbol, got %s", Format(pair.Items[0]))
		}
		name := string(sym)
		if _, dup := seen[name]; dup {
			return nil, evalErrorf("duplicate let binding %q", name)
		}
		seen[name] = struct{}{}
		parsed = append(parsed, letBinding{name: name, expr: pair.Items[1]})
	}

	// Evaluate all initializer expressions in the outer environment first (parallel let).
	evaluated := make([]Value, len(parsed))
	for i, b := range parsed {
		val, err := evalWithState(b.expr, env, state)
		if err != nil {
			return nil, err
		}
		evaluated[i] = val
	}

	child := NewEnv(env)
	for i, b := range parsed {
		child.Define(b.name, evaluated[i])
	}
	return evalAllWithState(args[1:], child, state)
}

func evalCall(opExpr Value, argExprs []Value, env *Env, state *evalState) (Value, error) {
	fnVal, err := evalWithState(opExpr, env, state)
	if err != nil {
		return nil, err
	}

	evalArgs := make([]Value, len(argExprs))
	for i, argExpr := range argExprs {
		val, err := evalWithState(argExpr, env, state)
		if err != nil {
			return nil, err
		}
		evalArgs[i] = val
	}

	return applyWithState(fnVal, evalArgs, state)
}

// Apply invokes a *Builtin or *Closure with already-evaluated arguments.
func Apply(fnVal Value, evalArgs []Value) (Value, error) {
	return applyWithState(fnVal, evalArgs, newEvalState(context.Background(), EvalBudget{}))
}

func applyWithState(fnVal Value, evalArgs []Value, state *evalState) (Value, error) {
	if err := state.enter(); err != nil {
		return nil, err
	}
	defer state.leave()

	switch fn := fnVal.(type) {
	case *Builtin:
		val, err := fn.Fn(evalArgs)
		return val, appendEvalFrame(err, fn.Name)

	case *Closure:
		if len(evalArgs) != len(fn.Params) {
			return nil, evalErrorf("%s expects %d argument(s), got %d", closureLabel(fn), len(fn.Params), len(evalArgs))
		}
		// Lexical scoping: the call frame chains to the closure's definition env,
		// not the caller's dynamic env.
		callEnv := NewEnv(fn.Env)
		for i, param := range fn.Params {
			callEnv.Define(param, evalArgs[i])
		}
		val, err := evalAllWithState(fn.Body, callEnv, state)
		return val, appendEvalFrame(err, closureFrameName(fn))

	default:
		return nil, evalErrorf("cannot call non-function value %s", Format(fnVal))
	}
}

func closureFrameName(c *Closure) string {
	if c.Name != "" {
		return c.Name
	}
	return "<lambda>"
}

func extractParamNames(items []Value, formName string) ([]string, error) {
	params := make([]string, len(items))
	seen := make(map[string]struct{}, len(items))
	for i, item := range items {
		sym, ok := item.(Symbol)
		if !ok {
			return nil, evalErrorf("%s parameter must be a symbol, got %s", formName, Format(item))
		}
		name := string(sym)
		if _, dup := seen[name]; dup {
			return nil, evalErrorf("duplicate %s parameter %q", formName, name)
		}
		seen[name] = struct{}{}
		params[i] = name
	}
	return params, nil
}

func evalCond(args []Value, env *Env, state *evalState) (Value, error) {
	for i, arg := range args {
		clause, ok := arg.(List)
		if !ok || len(clause.Items) < 2 {
			return nil, evalErrorf("cond clause must be a list of (test expr...), got %s", Format(arg))
		}

		matched := false
		if sym, ok := clause.Items[0].(Symbol); ok && string(sym) == "else" {
			if i != len(args)-1 {
				return nil, evalErrorf("cond else clause must be the final clause")
			}
			matched = true
		} else {
			pred, err := evalWithState(clause.Items[0], env, state)
			if err != nil {
				return nil, err
			}
			matched = isTruthy(pred)
		}

		if matched {
			var result Value = Nil{}
			for _, bodyExpr := range clause.Items[1:] {
				var err error
				result, err = evalWithState(bodyExpr, env, state)
				if err != nil {
					return nil, err
				}
			}
			return result, nil
		}
	}

	return Nil{}, nil
}

func closureLabel(c *Closure) string {
	if c.Name != "" {
		return fmt.Sprintf("function %s", c.Name)
	}
	return "lambda"
}
