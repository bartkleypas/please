package lang

import (
	"sort"
	"strings"
	"unicode/utf8"
)

type builtinEntry struct {
	name string
	fn   func([]Value) (Value, error)
}

var defaultBuiltins = []builtinEntry{
	// Core list primitives.
	{name: "cons", fn: builtinCons},
	{name: "first", fn: builtinFirst},
	{name: "rest", fn: builtinRest},
	{name: "list", fn: builtinList},
	{name: "count", fn: builtinCount},

	// Core predicates.
	{name: "eq?", fn: builtinEq},
	{name: "not", fn: builtinNot},
	{name: "null?", fn: builtinNullP},
	{name: "string?", fn: builtinStringP},
	{name: "number?", fn: builtinNumberP},
	{name: "int?", fn: builtinIntP},
	{name: "float?", fn: builtinFloatP},
	{name: "non-empty?", fn: builtinNonEmptyP},

	// Strings & higher-order dispatch.
	{name: "string-append", fn: builtinStringAppend},
	{name: "string-prefix?", fn: builtinStringPrefixP},
	{name: "string-contains?", fn: builtinStringContainsP},
	{name: "apply", fn: builtinApply},

	// Numeric arithmetic (exact Int when all args are Int; Float promotion when any arg is Float).
	{name: "+", fn: builtinAdd},
	{name: "-", fn: builtinSub},
	{name: "*", fn: builtinMul},
	{name: "/", fn: builtinDiv},

	// Numeric comparisons.
	{name: "=", fn: makeNumCompare("=", func(a, b int64) bool { return a == b }, func(a, b float64) bool { return a == b })},
	{name: "<", fn: makeNumCompare("<", func(a, b int64) bool { return a < b }, func(a, b float64) bool { return a < b })},
	{name: "<=", fn: makeNumCompare("<=", func(a, b int64) bool { return a <= b }, func(a, b float64) bool { return a <= b })},
	{name: ">", fn: makeNumCompare(">", func(a, b int64) bool { return a > b }, func(a, b float64) bool { return a > b })},
	{name: ">=", fn: makeNumCompare(">=", func(a, b int64) bool { return a >= b }, func(a, b float64) bool { return a >= b })},

	// List extrema helpers (used by window-bounds).
	{name: "min-val", fn: makeListExtremum("min-val", func(cur, candidate int64) bool { return candidate < cur })},
	{name: "max-val", fn: makeListExtremum("max-val", func(cur, candidate int64) bool { return candidate > cur })},
}

// SpecialForms returns the names of the core evaluator special forms.
func SpecialForms() []string {
	return []string{"quote", "if", "define", "lambda", "let", "and", "or", "cond"}
}

// BuiltinNames returns the sorted names of all primitives registered in DefaultEnv.
func BuiltinNames() []string {
	names := make([]string, len(defaultBuiltins))
	for i, entry := range defaultBuiltins {
		names[i] = entry.name
	}
	sort.Strings(names)
	return names
}

// DefaultEnv returns a new root environment populated with core list, predicate,
// arithmetic, and comparison primitives.
func DefaultEnv() *Env {
	env := NewEnv(nil)
	for _, entry := range defaultBuiltins {
		env.Define(entry.name, &Builtin{Name: entry.name, Fn: entry.fn})
	}
	return env
}

func builtinCons(args []Value) (Value, error) {
	if err := requireArity("cons", args, 2); err != nil {
		return nil, err
	}
	tail, err := requireList("cons", args[1])
	if err != nil {
		return nil, err
	}
	items := make([]Value, 1+len(tail.Items))
	items[0] = args[0]
	copy(items[1:], tail.Items)
	return List{Items: items}, nil
}

func builtinFirst(args []Value) (Value, error) {
	if err := requireArity("first", args, 1); err != nil {
		return nil, err
	}
	xs, err := requireNonEmptyList("first", args[0])
	if err != nil {
		return nil, err
	}
	return xs.Items[0], nil
}

func builtinRest(args []Value) (Value, error) {
	if err := requireArity("rest", args, 1); err != nil {
		return nil, err
	}
	xs, err := requireNonEmptyList("rest", args[0])
	if err != nil {
		return nil, err
	}
	tail := make([]Value, len(xs.Items)-1)
	copy(tail, xs.Items[1:])
	return List{Items: tail}, nil
}

func builtinList(args []Value) (Value, error) {
	items := make([]Value, len(args))
	copy(items, args)
	return List{Items: items}, nil
}

func builtinCount(args []Value) (Value, error) {
	if err := requireArity("count", args, 1); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case List:
		return Int(len(v.Items)), nil
	case String:
		return Int(utf8.RuneCountInString(string(v))), nil
	case Nil:
		return Int(0), nil
	default:
		return nil, evalErrorf("count expects a list, string, or nil, got %s", Format(args[0]))
	}
}

func builtinEq(args []Value) (Value, error) {
	if err := requireArity("eq?", args, 2); err != nil {
		return nil, err
	}
	return Bool(Equal(args[0], args[1])), nil
}

func builtinNot(args []Value) (Value, error) {
	if err := requireArity("not", args, 1); err != nil {
		return nil, err
	}
	return Bool(!isTruthy(args[0])), nil
}

func builtinNullP(args []Value) (Value, error) {
	if err := requireArity("null?", args, 1); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case Nil:
		return Bool(true), nil
	case List:
		return Bool(len(v.Items) == 0), nil
	default:
		return Bool(false), nil
	}
}

func builtinStringAppend(args []Value) (Value, error) {
	var sb strings.Builder
	for _, arg := range args {
		s, ok := arg.(String)
		if !ok {
			return nil, evalErrorf("string-append expects string arguments, got %s", Format(arg))
		}
		sb.WriteString(string(s))
	}
	return String(sb.String()), nil
}

func builtinStringPrefixP(args []Value) (Value, error) {
	if err := requireArity("string-prefix?", args, 2); err != nil {
		return nil, err
	}
	s, ok := args[0].(String)
	if !ok {
		return nil, evalErrorf("string-prefix? expects string as arg 1, got %s", Format(args[0]))
	}
	prefix, ok := args[1].(String)
	if !ok {
		return nil, evalErrorf("string-prefix? expects string as arg 2, got %s", Format(args[1]))
	}
	return Bool(strings.HasPrefix(string(s), string(prefix))), nil
}

func builtinStringContainsP(args []Value) (Value, error) {
	if err := requireArity("string-contains?", args, 2); err != nil {
		return nil, err
	}
	s, ok := args[0].(String)
	if !ok {
		return nil, evalErrorf("string-contains? expects string as arg 1, got %s", Format(args[0]))
	}
	substr, ok := args[1].(String)
	if !ok {
		return nil, evalErrorf("string-contains? expects string as arg 2, got %s", Format(args[1]))
	}
	return Bool(strings.Contains(string(s), string(substr))), nil
}

func builtinApply(args []Value) (Value, error) {
	if err := requireArity("apply", args, 2); err != nil {
		return nil, err
	}
	argList, err := requireList("apply", args[1])
	if err != nil {
		return nil, err
	}
	return Apply(args[0], argList.Items)
}

func builtinStringP(args []Value) (Value, error) {
	if err := requireArity("string?", args, 1); err != nil {
		return nil, err
	}
	_, ok := args[0].(String)
	return Bool(ok), nil
}

func builtinNumberP(args []Value) (Value, error) {
	if err := requireArity("number?", args, 1); err != nil {
		return nil, err
	}
	switch args[0].(type) {
	case Int, Float:
		return Bool(true), nil
	default:
		return Bool(false), nil
	}
}

func builtinIntP(args []Value) (Value, error) {
	if err := requireArity("int?", args, 1); err != nil {
		return nil, err
	}
	_, ok := args[0].(Int)
	return Bool(ok), nil
}

func builtinFloatP(args []Value) (Value, error) {
	if err := requireArity("float?", args, 1); err != nil {
		return nil, err
	}
	_, ok := args[0].(Float)
	return Bool(ok), nil
}

func builtinNonEmptyP(args []Value) (Value, error) {
	if err := requireArity("non-empty?", args, 1); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case List:
		return Bool(len(v.Items) > 0), nil
	case String:
		return Bool(len(v) > 0), nil
	case Nil:
		return Bool(false), nil
	default:
		return nil, evalErrorf("non-empty? expects a list, string, or nil, got %s", Format(args[0]))
	}
}

func extractNumbers(op string, args []Value) ([]int64, []float64, bool, error) {
	hasFloat := false
	for _, arg := range args {
		switch arg.(type) {
		case Int:
		case Float:
			hasFloat = true
		default:
			return nil, nil, false, evalErrorf("%s expects numeric arguments, got %s", op, Format(arg))
		}
	}
	if !hasFloat {
		ints := make([]int64, len(args))
		for i, arg := range args {
			ints[i] = int64(arg.(Int))
		}
		return ints, nil, false, nil
	}
	floats := make([]float64, len(args))
	for i, arg := range args {
		switch v := arg.(type) {
		case Int:
			floats[i] = float64(v)
		case Float:
			floats[i] = float64(v)
		}
	}
	return nil, floats, true, nil
}

func builtinAdd(args []Value) (Value, error) {
	ints, floats, hasFloat, err := extractNumbers("+", args)
	if err != nil {
		return nil, err
	}
	if !hasFloat {
		var sum int64
		for _, n := range ints {
			sum += n
		}
		return Int(sum), nil
	}
	var sum float64
	for _, f := range floats {
		sum += f
	}
	return NormalizeFloat(sum)
}

func builtinSub(args []Value) (Value, error) {
	if err := requireMinArity("-", args, 1); err != nil {
		return nil, err
	}
	ints, floats, hasFloat, err := extractNumbers("-", args)
	if err != nil {
		return nil, err
	}
	if !hasFloat {
		if len(ints) == 1 {
			return Int(-ints[0]), nil
		}
		acc := ints[0]
		for _, n := range ints[1:] {
			acc -= n
		}
		return Int(acc), nil
	}
	if len(floats) == 1 {
		return NormalizeFloat(-floats[0])
	}
	acc := floats[0]
	for _, f := range floats[1:] {
		acc -= f
	}
	return NormalizeFloat(acc)
}

func builtinMul(args []Value) (Value, error) {
	ints, floats, hasFloat, err := extractNumbers("*", args)
	if err != nil {
		return nil, err
	}
	if !hasFloat {
		var prod int64 = 1
		for _, n := range ints {
			prod *= n
		}
		return Int(prod), nil
	}
	prod := 1.0
	for _, f := range floats {
		prod *= f
	}
	return NormalizeFloat(prod)
}

func builtinDiv(args []Value) (Value, error) {
	if err := requireMinArity("/", args, 2); err != nil {
		return nil, err
	}
	ints, floats, hasFloat, err := extractNumbers("/", args)
	if err != nil {
		return nil, err
	}
	if !hasFloat {
		acc := ints[0]
		for _, n := range ints[1:] {
			if n == 0 {
				return nil, evalErrorf("division by zero")
			}
			acc /= n
		}
		return Int(acc), nil
	}
	acc := floats[0]
	for _, f := range floats[1:] {
		if f == 0 {
			return nil, evalErrorf("division by zero")
		}
		acc /= f
	}
	return NormalizeFloat(acc)
}

func makeNumCompare(name string, cmpInt func(a, b int64) bool, cmpFloat func(a, b float64) bool) func([]Value) (Value, error) {
	return func(args []Value) (Value, error) {
		if err := requireMinArity(name, args, 2); err != nil {
			return nil, err
		}
		ints, floats, hasFloat, err := extractNumbers(name, args)
		if err != nil {
			return nil, err
		}
		if !hasFloat {
			for i := 0; i < len(ints)-1; i++ {
				if !cmpInt(ints[i], ints[i+1]) {
					return Bool(false), nil
				}
			}
			return Bool(true), nil
		}
		for i := 0; i < len(floats)-1; i++ {
			if !cmpFloat(floats[i], floats[i+1]) {
				return Bool(false), nil
			}
		}
		return Bool(true), nil
	}
}

func makeListExtremum(name string, better func(cur, candidate int64) bool) func([]Value) (Value, error) {
	return func(args []Value) (Value, error) {
		if err := requireArity(name, args, 1); err != nil {
			return nil, err
		}
		xs, err := requireNonEmptyList(name, args[0])
		if err != nil {
			return nil, err
		}
		nums, err := requireInts(name, xs.Items)
		if err != nil {
			return nil, err
		}
		best := nums[0]
		for _, n := range nums[1:] {
			if better(best, n) {
				best = n
			}
		}
		return Int(best), nil
	}
}

func requireArity(name string, args []Value, want int) error {
	if len(args) != want {
		return evalErrorf("%s expects %d argument(s), got %d", name, want, len(args))
	}
	return nil
}

func requireMinArity(name string, args []Value, min int) error {
	if len(args) < min {
		return evalErrorf("%s expects at least %d argument(s), got %d", name, min, len(args))
	}
	return nil
}

func requireList(name string, v Value) (List, error) {
	xs, ok := v.(List)
	if !ok {
		return List{}, evalErrorf("%s expects a list, got %s", name, Format(v))
	}
	return xs, nil
}

func requireNonEmptyList(name string, v Value) (List, error) {
	xs, err := requireList(name, v)
	if err != nil {
		return List{}, err
	}
	if len(xs.Items) == 0 {
		return List{}, evalErrorf("%s expects a non-empty list, got ()", name)
	}
	return xs, nil
}

func requireInts(name string, args []Value) ([]int64, error) {
	nums := make([]int64, len(args))
	for i, arg := range args {
		n, ok := arg.(Int)
		if !ok {
			return nil, evalErrorf("%s expects integer arguments, got %s", name, Format(arg))
		}
		nums[i] = int64(n)
	}
	return nums, nil
}
