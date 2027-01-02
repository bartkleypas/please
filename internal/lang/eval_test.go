package lang

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func evalMust(t *testing.T, env *Env, src string) Value {
	t.Helper()
	val, err := EvalString(src, env)
	if err != nil {
		t.Fatalf("EvalString(%q) unexpected error: %v", src, err)
	}
	return val
}

func TestEvalSelfEvaluatingAndQuote(t *testing.T) {
	env := DefaultEnv()

	tests := []struct {
		src  string
		want Value
	}{
		{src: "42", want: Int(42)},
		{src: "-7", want: Int(-7)},
		{src: `"hello"`, want: String("hello")},
		{src: "true", want: Bool(true)},
		{src: "false", want: Bool(false)},
		{src: "nil", want: Nil{}},
		{src: "'x", want: Symbol("x")},
		{src: "'()", want: List{}},
		{src: "'(1 2 3)", want: List{Items: []Value{Int(1), Int(2), Int(3)}}},
		{src: "(quote (+ 1 2))", want: List{Items: []Value{Symbol("+"), Int(1), Int(2)}}},
	}

	for _, tc := range tests {
		got := evalMust(t, env, tc.src)
		if !Equal(got, tc.want) {
			t.Errorf("EvalString(%q) = %s, want %s", tc.src, Format(got), Format(tc.want))
		}
	}
}

func TestEvalIfAndTruthiness(t *testing.T) {
	env := DefaultEnv()

	tests := []struct {
		src  string
		want Value
	}{
		{src: `(if true 1 2)`, want: Int(1)},
		{src: `(if false 1 2)`, want: Int(2)},
		{src: `(if nil 1 2)`, want: Int(2)},
		// Clojure-style truthiness: 0, "", and () are truthy.
		{src: `(if 0 "yes" "no")`, want: String("yes")},
		{src: `(if "" "yes" "no")`, want: String("yes")},
		{src: `(if '() "yes" "no")`, want: String("yes")},
		// 2-arm if returns nil when falsy.
		{src: `(if false "yes")`, want: Nil{}},
		{src: `(if nil "yes")`, want: Nil{}},
		{src: `(if true "yes")`, want: String("yes")},
		// Laziness: untaken branch is never evaluated.
		{src: `(if true 99 (/ 1 0))`, want: Int(99)},
		{src: `(if false nonexistent-symbol 77)`, want: Int(77)},
	}

	for _, tc := range tests {
		got := evalMust(t, env, tc.src)
		if !Equal(got, tc.want) {
			t.Errorf("EvalString(%q) = %s, want %s", tc.src, Format(got), Format(tc.want))
		}
	}
}

func TestEvalDefineAndRecursion(t *testing.T) {
	env := DefaultEnv()

	got := evalMust(t, env, `
		(define base 10)
		(define (fact n)
			(if (<= n 1)
				1
				(* n (fact (- n 1)))))
		(+ base (fact 5))
	`)
	if !Equal(got, Int(130)) {
		t.Fatalf("got %s, want 130", Format(got))
	}

	sum := evalMust(t, env, `
		(define (sum-list xs)
			(if (non-empty? xs)
				(+ (first xs) (sum-list (rest xs)))
				0))
		(sum-list '(10 20 30 40))
	`)
	if !Equal(sum, Int(100)) {
		t.Fatalf("sum-list = %s, want 100", Format(sum))
	}
}

func TestEvalLambdaAndNestedClosures(t *testing.T) {
	env := DefaultEnv()

	iife := evalMust(t, env, `((lambda (x y) (+ x y)) 3 4)`)
	if !Equal(iife, Int(7)) {
		t.Fatalf("IIFE = %s, want 7", Format(iife))
	}

	curried := evalMust(t, env, `
		(define (make-adder n)
			(lambda (x) (+ n x)))
		(define add10 (make-adder 10))
		(define add100 (make-adder 100))
		(list (add10 5) (add100 5) ((make-adder 1) 2))
	`)
	wantCurried := List{Items: []Value{Int(15), Int(105), Int(3)}}
	if !Equal(curried, wantCurried) {
		t.Fatalf("curried = %s, want %s", Format(curried), Format(wantCurried))
	}

	threeLevel := evalMust(t, env, `
		(define (make-linear m)
			(lambda (b)
				(lambda (x) (+ (* m x) b))))
		(((make-linear 2) 5) 10)
	`)
	if !Equal(threeLevel, Int(25)) {
		t.Fatalf("threeLevel = %s, want 25", Format(threeLevel))
	}
}

func TestEvalCond(t *testing.T) {
	env := DefaultEnv()

	tests := []struct {
		name string
		src  string
		want Value
	}{
		{name: "basic multi-clause", src: `(cond (true 1) (false 2))`, want: Int(1)},
		{name: "multi-clause with truthy check", src: `(cond (false 1) (true 2))`, want: Int(2)},
		{name: "short circuiting skips later predicates", src: `(cond (true 99) ((/ 1 0) 0))`, want: Int(99)},
		{name: "short circuiting skips unmatched body", src: `(cond (false (/ 1 0)) (true 42))`, want: Int(42)},
		{name: "using else clause", src: `(cond (false 1) (else 2))`, want: Int(2)},
		{name: "no match returns nil", src: `(cond (false 1) (nil 2))`, want: Nil{}},
		{name: "empty cond returns nil", src: `(cond)`, want: Nil{}},
		{name: "predicate match via symbol", src: `(cond ((eq? 1 1) 'yes) (else 'no))`, want: Symbol("yes")},
		{name: "multi-expression clause body returns last", src: `(cond (true 1 (+ 2 3)))`, want: Int(5)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := evalMust(t, env, tc.src)
			if !Equal(got, tc.want) {
				t.Errorf("%s: got %s, want %s", tc.name, Format(got), Format(tc.want))
			}
		})
	}

	errorCases := []struct {
		name string
		src  string
	}{
		{name: "non-list clause", src: `(cond true 1)`},
		{name: "single-element clause", src: `(cond (true))`},
		{name: "else not last", src: `(cond (else 1) (true 2))`},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EvalString(tc.src, env); err == nil {
				t.Errorf("%s: expected error for %q, got nil", tc.name, tc.src)
			}
		})
	}
}

func TestEvalLexicalScopingProof(t *testing.T) {
	env := DefaultEnv()

	// get-x must resolve x from its definition environment (10), not the caller's let (999).
	got := evalMust(t, env, `
		(define x 10)
		(define (get-x) x)
		(let ((x 999))
			(get-x))
	`)
	if !Equal(got, Int(10)) {
		t.Fatalf("lexical lookup = %s, want 10", Format(got))
	}

	// Parallel let: (y x) sees outer x=1, not sibling x=2; outer x remains 1 afterwards.
	parallel := evalMust(t, env, `
		(let ((x 1))
			(let ((inner (let ((x 2) (y x)) (list x y))))
				(list inner x)))
	`)
	want := List{Items: []Value{
		List{Items: []Value{Int(2), Int(1)}},
		Int(1),
	}}
	if !Equal(parallel, want) {
		t.Fatalf("parallel let = %s, want %s", Format(parallel), Format(want))
	}
}

func TestEvalBuiltins(t *testing.T) {
	env := DefaultEnv()

	// Verify cons does not mutate an existing list binding.
	consCheck := evalMust(t, env, `
		(define xs '(2 3))
		(define ys (cons 1 xs))
		(list ys xs)
	`)
	wantCons := List{Items: []Value{
		List{Items: []Value{Int(1), Int(2), Int(3)}},
		List{Items: []Value{Int(2), Int(3)}},
	}}
	if !Equal(consCheck, wantCons) {
		t.Fatalf("consCheck = %s, want %s", Format(consCheck), Format(wantCons))
	}

	tests := []struct {
		src  string
		want Value
	}{
		{src: `(first '(10 20 30))`, want: Int(10)},
		{src: `(rest '(10 20 30))`, want: List{Items: []Value{Int(20), Int(30)}}},
		{src: `(rest '(10))`, want: List{}},
		{src: `(list)`, want: List{}},
		{src: `(list 1 "two" true nil)`, want: List{Items: []Value{Int(1), String("two"), Bool(true), Nil{}}}},
		{src: `(count '(a b c))`, want: Int(3)},
		{src: `(count "a—b")`, want: Int(3)},
		{src: `(count nil)`, want: Int(0)},
		{src: `(eq? '(1 2) (list 1 2))`, want: Bool(true)},
		{src: `(eq? nil '())`, want: Bool(false)},
		{src: `(string? "hi")`, want: Bool(true)},
		{src: `(string? 42)`, want: Bool(false)},
		{src: `(number? 42)`, want: Bool(true)},
		{src: `(number? "42")`, want: Bool(false)},
		{src: `(non-empty? '(1))`, want: Bool(true)},
		{src: `(non-empty? '())`, want: Bool(false)},
		{src: `(non-empty? "x")`, want: Bool(true)},
		{src: `(non-empty? "")`, want: Bool(false)},
		{src: `(non-empty? nil)`, want: Bool(false)},
		{src: `(+)`, want: Int(0)},
		{src: `(+ 1 2 3 4)`, want: Int(10)},
		{src: `(- 5)`, want: Int(-5)},
		{src: `(- 20 5 3)`, want: Int(12)},
		{src: `(*)`, want: Int(1)},
		{src: `(* 2 3 4)`, want: Int(24)},
		{src: `(/ 20 4 2)`, want: Int(2)},
		{src: `(= 3 3 3)`, want: Bool(true)},
		{src: `(= 3 3 4)`, want: Bool(false)},
		{src: `(< 1 2 3)`, want: Bool(true)},
		{src: `(<= 1 1 2)`, want: Bool(true)},
		{src: `(> 5 3 1)`, want: Bool(true)},
		{src: `(>= 5 5 2)`, want: Bool(true)},
		{src: `(min-val '(30 10 20))`, want: Int(10)},
		{src: `(max-val '(30 10 20))`, want: Int(30)},
	}

	for _, tc := range tests {
		got := evalMust(t, env, tc.src)
		if !Equal(got, tc.want) {
			t.Errorf("EvalString(%q) = %s, want %s", tc.src, Format(got), Format(tc.want))
		}
	}
}

func TestEvalErrors(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		wantInMsg string
	}{
		{
			name:      "undefined symbol",
			src:       `missing-var`,
			wantInMsg: "undefined symbol",
		},
		{
			name:      "empty list evaluation",
			src:       `()`,
			wantInMsg: "empty list",
		},
		{
			name:      "call non-function",
			src:       `(42 1)`,
			wantInMsg: "cannot call non-function",
		},
		{
			name:      "closure arity mismatch",
			src:       `((lambda (a b) (+ a b)) 1)`,
			wantInMsg: "expects 2 argument(s), got 1",
		},
		{
			name:      "builtin arity mismatch",
			src:       `(first 1 2)`,
			wantInMsg: "expects 1 argument(s), got 2",
		},
		{
			name:      "duplicate lambda parameter",
			src:       `(lambda (x x) x)`,
			wantInMsg: "duplicate lambda parameter",
		},
		{
			name:      "duplicate define parameter",
			src:       `(define (f x x) x)`,
			wantInMsg: "duplicate define parameter",
		},
		{
			name:      "duplicate let binding",
			src:       `(let ((x 1) (x 2)) x)`,
			wantInMsg: "duplicate let binding",
		},
		{
			name:      "first on empty list",
			src:       `(first '())`,
			wantInMsg: "non-empty list",
		},
		{
			name:      "rest on empty list",
			src:       `(rest '())`,
			wantInMsg: "non-empty list",
		},
		{
			name:      "division by zero",
			src:       `(/ 10 0)`,
			wantInMsg: "division by zero",
		},
		{
			name:      "min-val on empty list",
			src:       `(min-val '())`,
			wantInMsg: "non-empty list",
		},
		{
			name:      "max-val on non-integer element",
			src:       `(max-val '(1 "two"))`,
			wantInMsg: "integer arguments",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := DefaultEnv()
			_, err := EvalString(tc.src, env)
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			var ee *EvalError
			if !errors.As(err, &ee) {
				t.Fatalf("expected *EvalError, got %T (%v)", err, err)
			}
			if !strings.Contains(ee.Message, tc.wantInMsg) {
				t.Errorf("EvalError.Message = %q, want substring %q", ee.Message, tc.wantInMsg)
			}
		})
	}
}

func TestEvalDAGFixtureEndToEnd(t *testing.T) {
	fixturePath := filepath.Join("testdata", "eval_dag.sexp")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("ReadFile(%s) error: %v", fixturePath, err)
	}

	root, err := ParseOne(string(raw))
	if err != nil {
		t.Fatalf("ParseOne(%s) error: %v", fixturePath, err)
	}

	dagList, ok := root.(List)
	if !ok {
		t.Fatalf("expected List root, got %T", root)
	}

	env := DefaultEnv()
	loaded := 0

	for _, entry := range dagList.Items[1:] {
		node, ok := entry.(List)
		if !ok || len(node.Items) == 0 || !Equal(node.Items[0], Symbol("node")) {
			continue
		}
		for _, field := range node.Items[1:] {
			pair, ok := field.(List)
			if !ok || len(pair.Items) != 2 || !Equal(pair.Items[0], Symbol("body")) {
				continue
			}
			if _, err := Eval(pair.Items[1], env); err != nil {
				t.Fatalf("loading node body failed: %v\nexpr: %s", err, Format(pair.Items[1]))
			}
			loaded++
		}
	}

	if loaded != 12 {
		t.Fatalf("loaded %d node bodies, want 12", loaded)
	}

	// Valid scoring path.
	res1 := evalMust(t, env, `(main '(30 10 20) "sensor-a")`)
	want1 := List{Items: []Value{
		List{Items: []Value{String("v1"), String("sensor-a")}},
		Int(100),
	}}
	if !Equal(res1, want1) {
		t.Fatalf("main valid = %s, want %s", Format(res1), Format(want1))
	}

	// Exercises strip-nil, clamp-outlier, and pad-label empty-string fallback.
	res2 := evalMust(t, env, `(main '(nil 1500 500) "")`)
	want2 := List{Items: []Value{
		List{Items: []Value{String("v1"), String("default")}},
		Int(100),
	}}
	if !Equal(res2, want2) {
		t.Fatalf("main edge cases = %s, want %s", Format(res2), Format(want2))
	}

	// Planted bug: uniform window triggers division by zero inside fn:calc-ratio@1.
	_, err = EvalString(`(main '(42 42 42) "sensor-a")`, env)
	if err == nil {
		t.Fatalf("expected division by zero error on uniform window, got nil")
	}
	var ee *EvalError
	if !errors.As(err, &ee) {
		t.Fatalf("expected *EvalError, got %T (%v)", err, err)
	}
	if !strings.Contains(ee.Message, "division by zero") {
		t.Fatalf("expected division by zero error, got %q", ee.Message)
	}
	if len(ee.Frames) < 2 || ee.Frames[0] != "/" || ee.Frames[len(ee.Frames)-1] != "main" {
		t.Fatalf("expected call-frame stack starting at '/' and ending at 'main', got %v", ee.Frames)
	}
}

func TestEvalShortCircuitAndOr(t *testing.T) {
	env := DefaultEnv()

	tests := []struct {
		src  string
		want Value
	}{
		{`(and)`, Bool(true)},
		{`(and 1 2 3)`, Int(3)},
		{`(and true false (/ 1 0))`, Bool(false)},
		{`(and nil (/ 1 0))`, Nil{}},
		{`(and 0 "" '())`, List{Items: []Value{}}}, // Clojure-style truthiness
		{`(or)`, Bool(false)},
		{`(or false nil 42 (/ 1 0))`, Int(42)},
		{`(or true (/ 1 0))`, Bool(true)},
		{`(or false nil)`, Nil{}},
		{`(or nil false)`, Bool(false)},
	}

	for _, tt := range tests {
		got := evalMust(t, env, tt.src)
		if !Equal(got, tt.want) {
			t.Errorf("Eval(%q) = %s, want %s", tt.src, Format(got), Format(tt.want))
		}
	}
}

func TestEvalLayer0PolishBuiltins(t *testing.T) {
	env := DefaultEnv()

	tests := []struct {
		src  string
		want Value
	}{
		{`(not false)`, Bool(true)},
		{`(not nil)`, Bool(true)},
		{`(not true)`, Bool(false)},
		{`(not 0)`, Bool(false)},
		{`(null? nil)`, Bool(true)},
		{`(null? '())`, Bool(true)},
		{`(null? '(1))`, Bool(false)},
		{`(null? "")`, Bool(false)},
		{`(string-append)`, String("")},
		{`(string-append "hello" " " "please")`, String("hello please")},
		{`(string-prefix? "go test ./..." "go test")`, Bool(true)},
		{`(string-prefix? "git status" "go test")`, Bool(false)},
		{`(string-contains? "decisions/026.md" "decisions/")`, Bool(true)},
		{`(string-contains? "internal/lang/ast.go" "decisions/")`, Bool(false)},
		{`(apply + '(1 2 3 4))`, Int(10)},
		{`(apply (lambda (a b) (+ a (* b 10))) '(3 4))`, Int(43)},
	}

	for _, tt := range tests {
		got := evalMust(t, env, tt.src)
		if !Equal(got, tt.want) {
			t.Errorf("Eval(%q) = %s, want %s", tt.src, Format(got), Format(tt.want))
		}
	}
}

func TestEvalErrorFramesAndFormatStack(t *testing.T) {
	env := DefaultEnv()
	src := `
		(define (inner x) (/ 10 x))
		(define (outer x) (inner x))
		(outer 0)
	`
	_, err := EvalString(src, env)
	var ee *EvalError
	if !errors.As(err, &ee) {
		t.Fatalf("expected *EvalError, got %T (%v)", err, err)
	}
	wantStack := "/ <- inner <- outer"
	if got := ee.FormatStack(); got != wantStack {
		t.Errorf("FormatStack() = %q, want %q (frames=%v)", got, wantStack, ee.Frames)
	}
}

func TestHashCanonicalContentAddressing(t *testing.T) {
	v1, err := ParseOne(`(policy  (curve "sigmoid") ; comment
		(budget 32768))`)
	if err != nil {
		t.Fatalf("ParseOne(v1) error: %v", err)
	}
	v2, err := ParseOne(`(policy (curve "sigmoid") (budget 32768))`)
	if err != nil {
		t.Fatalf("ParseOne(v2) error: %v", err)
	}
	v3, err := ParseOne(`(policy (curve "window") (budget 32768))`)
	if err != nil {
		t.Fatalf("ParseOne(v3) error: %v", err)
	}

	h1, h2, h3 := Hash(v1), Hash(v2), Hash(v3)
	if len(h1) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex digest, got len=%d (%q)", len(h1), h1)
	}
	if h1 != h2 {
		t.Errorf("equivalent ASTs produced different hashes: %s vs %s", h1, h2)
	}
	if h1 == h3 {
		t.Errorf("distinct ASTs collided on hash %s", h1)
	}
}

func TestEvalBudget_StepFuelAndDepthAndCancel(t *testing.T) {
	t.Run("step_budget_stops_infinite_recursion", func(t *testing.T) {
		env := DefaultEnv()
		_, err := EvalStringContext(
			context.Background(),
			`(define (loop n) (loop (+ n 1))) (loop 0)`,
			env,
			EvalBudget{MaxSteps: 200, MaxDepth: 500},
		)
		if err == nil || !strings.Contains(err.Error(), "step budget exceeded") {
			t.Fatalf("expected step budget exceeded error, got: %v", err)
		}
	})

	t.Run("depth_budget_stops_stack_overflow", func(t *testing.T) {
		env := DefaultEnv()
		_, err := EvalStringContext(
			context.Background(),
			`(define (dive n) (if (= n 0) 0 (+ 1 (dive (- n 1))))) (dive 100)`,
			env,
			EvalBudget{MaxSteps: 50000, MaxDepth: 16},
		)
		if err == nil || !strings.Contains(err.Error(), "maximum call depth exceeded") {
			t.Fatalf("expected maximum call depth exceeded error, got: %v", err)
		}
	})

	t.Run("context_cancellation_aborts_eval", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		env := DefaultEnv()
		_, err := EvalStringContext(ctx, `(+ 1 2)`, env, EvalBudget{})
		if err == nil || !strings.Contains(err.Error(), "evaluation cancelled") {
			t.Fatalf("expected evaluation cancelled error, got: %v", err)
		}
	})
}

func TestEnv_SealAndConcurrentFork(t *testing.T) {
	root := DefaultEnv()
	root.Define("base-offset", Int(100))
	root.Seal()

	if !root.IsSealed() {
		t.Fatalf("expected root env to report IsSealed() == true")
	}

	// Direct define in sealed root must fail cleanly with EvalError
	if _, err := EvalString(`(define x 1)`, root); err == nil || !strings.Contains(err.Error(), "sealed environment") {
		t.Fatalf("expected sealed environment error on direct define, got: %v", err)
	}

	// Concurrent goroutines forking from sealed root must isolate definitions with zero races
	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			child := root.Fork()
			src := fmt.Sprintf(`
				(define local %d)
				(define (calc x) (+ x base-offset local))
				(calc 5)
			`, id)
			got, err := EvalString(src, child)
			if err != nil {
				errCh <- fmt.Errorf("worker %d eval error: %w", id, err)
				return
			}
			want := Int(5 + 100 + id)
			if !Equal(got, want) {
				errCh <- fmt.Errorf("worker %d got %s, want %s", id, Format(got), Format(want))
			}
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}

	// Root must not have been mutated by any child fork
	if _, exists := root.Get("local"); exists {
		t.Errorf("child binding 'local' leaked into sealed root env")
	}
}

func TestFloatAtomAndArithmetic(t *testing.T) {
	// 1. Canonical Format & Hash round-trip, including -0.0 -> 0.0 and 1.0 staying Float
	roundTrips := []struct {
		src      string
		wantFmt  string
		wantType string
	}{
		{"0.8", "0.8", "Float"},
		{"-1.25", "-1.25", "Float"},
		{"1.0", "1.0", "Float"},
		{"1.000", "1.0", "Float"},
		{"-0.0", "0.0", "Float"},
		{"1e-5", "1e-05", "Float"},
		{"v1.0", "v1.0", "Symbol"},
		{"foo.bar", "foo.bar", "Symbol"},
	}

	for _, tt := range roundTrips {
		val, err := ParseOne(tt.src)
		if err != nil {
			t.Fatalf("ParseOne(%q) error: %v", tt.src, err)
		}
		gotFmt := Format(val)
		if gotFmt != tt.wantFmt {
			t.Errorf("Format(ParseOne(%q)) = %q, want %q", tt.src, gotFmt, tt.wantFmt)
		}
		reparsed, err := ParseOne(gotFmt)
		if err != nil {
			t.Fatalf("round-trip ParseOne(%q) error: %v", gotFmt, err)
		}
		if !Equal(val, reparsed) || Hash(val) != Hash(reparsed) {
			t.Errorf("round-trip mismatch for %q: %T(%v) vs %T(%v)", tt.src, val, val, reparsed, reparsed)
		}
		switch tt.wantType {
		case "Float":
			if _, ok := reparsed.(Float); !ok {
				t.Errorf("expected Float after round-trip for %q, got %T", tt.src, reparsed)
			}
		case "Symbol":
			if _, ok := reparsed.(Symbol); !ok {
				t.Errorf("expected Symbol for %q, got %T", tt.src, reparsed)
			}
		}
	}

	// Distinct AST identity: Int(1) vs Float(1.0) must hash differently
	if Hash(Int(1)) == Hash(Float(1.0)) {
		t.Errorf("Int(1) and Float(1.0) must produce distinct canonical hashes")
	}

	// 2. Predicates, strict eq?, numeric promotion, and division semantics
	env := DefaultEnv()
	cases := []struct {
		src  string
		want Value
	}{
		{`(number? 42)`, Bool(true)},
		{`(number? 0.8)`, Bool(true)},
		{`(number? "0.8")`, Bool(false)},
		{`(int? 42)`, Bool(true)},
		{`(int? 1.0)`, Bool(false)},
		{`(float? 1.0)`, Bool(true)},
		{`(float? 42)`, Bool(false)},
		{`(eq? 1 1.0)`, Bool(false)},
		{`(= 1 1.0)`, Bool(true)},
		{`(< 0.5 1 1.5)`, Bool(true)},
		{`(>= 0.60 0.6)`, Bool(true)},
		{`(/ 5 2)`, Int(2)},
		{`(/ 5.0 2)`, Float(2.5)},
		{`(/ 5 2.0)`, Float(2.5)},
		{`(+ 1 0.5)`, Float(1.5)},
		{`(* 0.8 10)`, Float(8.0)},
		{`(- 0.0)`, Float(0.0)},
	}

	for _, tc := range cases {
		got := evalMust(t, env, tc.src)
		if !Equal(got, tc.want) {
			t.Errorf("Eval(%q) = %T(%s), want %T(%s)", tc.src, got, Format(got), tc.want, Format(tc.want))
		}
	}

	// -0.0 arithmetic result must format as "0.0" (never "-0.0")
	if negZero := evalMust(t, env, `(- 0.0)`); Format(negZero) != "0.0" {
		t.Errorf("Format((- 0.0)) = %q, want \"0.0\"", Format(negZero))
	}

	// 3. Reject division by 0.0 and overflow to +Inf
	if _, err := EvalString(`(/ 1.0 0.0)`, env); err == nil || !strings.Contains(err.Error(), "division by zero") {
		t.Errorf("expected division by zero for (/ 1.0 0.0), got: %v", err)
	}
	if _, err := EvalString(`(* 1e308 10.0)`, env); err == nil || !strings.Contains(err.Error(), "non-finite float") {
		t.Errorf("expected non-finite float error on overflow, got: %v", err)
	}
}
