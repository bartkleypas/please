package lang

import (
	"errors"
	"fmt"
	"strings"
)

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

// Eval evaluates a single S-expression value in the given lexical environment.
func Eval(expr Value, env *Env) (Value, error) {
	if env == nil {
		return nil, evalErrorf("cannot evaluate in nil environment")
	}
	if expr == nil {
		return nil, evalErrorf("cannot evaluate nil expression")
	}

	switch v := expr.(type) {
	case Int, String, Bool, Nil, *Closure, *Builtin:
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
				return evalIf(v.Items[1:], env)
			case "define":
				return evalDefine(v.Items[1:], env)
			case "lambda":
				return evalLambda(v.Items[1:], env)
			case "let":
				return evalLet(v.Items[1:], env)
			case "and":
				return evalAnd(v.Items[1:], env)
			case "or":
				return evalOr(v.Items[1:], env)
			}
		}

		return evalCall(v.Items[0], v.Items[1:], env)

	default:
		return nil, evalErrorf("unsupported expression type %T", expr)
	}
}

// EvalAll evaluates each expression sequentially in env and returns the final result
// (or nil if exprs is empty).
func EvalAll(exprs []Value, env *Env) (Value, error) {
	if env == nil {
		return nil, evalErrorf("cannot evaluate in nil environment")
	}
	var result Value = Nil{}
	for _, expr := range exprs {
		var err error
		result, err = Eval(expr, env)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// EvalString parses src and evaluates all top-level expressions in env.
func EvalString(src string, env *Env) (Value, error) {
	exprs, err := Parse(src)
	if err != nil {
		return nil, err
	}
	return EvalAll(exprs, env)
}

func evalQuote(args []Value) (Value, error) {
	if len(args) != 1 {
		return nil, evalErrorf("quote expects 1 argument, got %d", len(args))
	}
	return args[0], nil
}

func evalIf(args []Value, env *Env) (Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, evalErrorf("if expects 2 or 3 arguments, got %d", len(args))
	}
	cond, err := Eval(args[0], env)
	if err != nil {
		return nil, err
	}
	if isTruthy(cond) {
		return Eval(args[1], env)
	}
	if len(args) == 3 {
		return Eval(args[2], env)
	}
	return Nil{}, nil
}

func evalAnd(args []Value, env *Env) (Value, error) {
	var result Value = Bool(true)
	for _, arg := range args {
		val, err := Eval(arg, env)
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

func evalOr(args []Value, env *Env) (Value, error) {
	var result Value = Bool(false)
	for _, arg := range args {
		val, err := Eval(arg, env)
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

func evalDefine(args []Value, env *Env) (Value, error) {
	if len(args) < 2 {
		return nil, evalErrorf("define requires at least 2 arguments, got %d", len(args))
	}

	switch target := args[0].(type) {
	case Symbol:
		if len(args) != 2 {
			return nil, evalErrorf("define %s expects 1 value expression, got %d", target, len(args)-1)
		}
		val, err := Eval(args[1], env)
		if err != nil {
			return nil, err
		}
		env.Define(string(target), val)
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
		env.Define(string(fnName), closure)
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

func evalLet(args []Value, env *Env) (Value, error) {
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
		val, err := Eval(b.expr, env)
		if err != nil {
			return nil, err
		}
		evaluated[i] = val
	}

	child := NewEnv(env)
	for i, b := range parsed {
		child.Define(b.name, evaluated[i])
	}
	return EvalAll(args[1:], child)
}

func evalCall(opExpr Value, argExprs []Value, env *Env) (Value, error) {
	fnVal, err := Eval(opExpr, env)
	if err != nil {
		return nil, err
	}

	evalArgs := make([]Value, len(argExprs))
	for i, argExpr := range argExprs {
		val, err := Eval(argExpr, env)
		if err != nil {
			return nil, err
		}
		evalArgs[i] = val
	}

	return Apply(fnVal, evalArgs)
}

// Apply invokes a *Builtin or *Closure with already-evaluated arguments.
func Apply(fnVal Value, evalArgs []Value) (Value, error) {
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
		val, err := EvalAll(fn.Body, callEnv)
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

func closureLabel(c *Closure) string {
	if c.Name != "" {
		return fmt.Sprintf("function %s", c.Name)
	}
	return "lambda"
}
