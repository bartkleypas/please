package lang

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenize(t *testing.T) {
	src := `; Branch A — Distractor
(define (greet name)
  (list "hi \"there\"\n\t\\r\r" 'world 42)) ; inline comment`

	tokens, err := Tokenize(src)
	if err != nil {
		t.Fatalf("Tokenize returned unexpected error: %v", err)
	}

	want := []Token{
		{Kind: TokenLParen, Text: "(", Pos: Pos{Line: 2, Col: 1}},
		{Kind: TokenAtom, Text: "define", Pos: Pos{Line: 2, Col: 2}},
		{Kind: TokenLParen, Text: "(", Pos: Pos{Line: 2, Col: 9}},
		{Kind: TokenAtom, Text: "greet", Pos: Pos{Line: 2, Col: 10}},
		{Kind: TokenAtom, Text: "name", Pos: Pos{Line: 2, Col: 16}},
		{Kind: TokenRParen, Text: ")", Pos: Pos{Line: 2, Col: 20}},
		{Kind: TokenLParen, Text: "(", Pos: Pos{Line: 3, Col: 3}},
		{Kind: TokenAtom, Text: "list", Pos: Pos{Line: 3, Col: 4}},
		{Kind: TokenString, Text: "hi \"there\"\n\t\\r\r", Pos: Pos{Line: 3, Col: 9}},
		{Kind: TokenQuote, Text: "'", Pos: Pos{Line: 3, Col: 33}},
		{Kind: TokenAtom, Text: "world", Pos: Pos{Line: 3, Col: 34}},
		{Kind: TokenAtom, Text: "42", Pos: Pos{Line: 3, Col: 40}},
		{Kind: TokenRParen, Text: ")", Pos: Pos{Line: 3, Col: 42}},
		{Kind: TokenRParen, Text: ")", Pos: Pos{Line: 3, Col: 43}},
		{Kind: TokenEOF, Text: "", Pos: Pos{Line: 3, Col: 61}},
	}

	if len(tokens) != len(want) {
		t.Fatalf("token count = %d, want %d\ngot: %#v", len(tokens), len(want), tokens)
	}

	for i := range want {
		if tokens[i] != want[i] {
			t.Errorf("token[%d] = %+v, want %+v", i, tokens[i], want[i])
		}
	}
}

func TestTokenizeUTF8ColumnTracking(t *testing.T) {
	// Em-dash is 3 bytes in UTF-8, 1 rune column.
	src := `"a—b" x`
	tokens, err := Tokenize(src)
	if err != nil {
		t.Fatalf("Tokenize error: %v", err)
	}
	if len(tokens) != 3 {
		t.Fatalf("expected 3 tokens, got %d", len(tokens))
	}
	if tokens[1].Text != "x" || tokens[1].Pos != (Pos{Line: 1, Col: 7}) {
		t.Fatalf("token[1] = %+v, want text 'x' at 1:7", tokens[1])
	}
}

func TestParseAtoms(t *testing.T) {
	tests := []struct {
		src  string
		want Value
	}{
		{src: "0", want: Int(0)},
		{src: "42", want: Int(42)},
		{src: "-7", want: Int(-7)},
		{src: "true", want: Bool(true)},
		{src: "#t", want: Bool(true)},
		{src: "false", want: Bool(false)},
		{src: "#f", want: Bool(false)},
		{src: "nil", want: Nil{}},
		{src: `"hello"`, want: String("hello")},
		{src: "-", want: Symbol("-")},
		{src: "+", want: Symbol("+")},
		{src: "<=", want: Symbol("<=")},
		{src: "non-empty?", want: Symbol("non-empty?")},
		{src: "fn:main@1", want: Symbol("fn:main@1")},
	}

	for _, tc := range tests {
		got, err := ParseOne(tc.src)
		if err != nil {
			t.Errorf("ParseOne(%q) error: %v", tc.src, err)
			continue
		}
		if !Equal(got, tc.want) {
			t.Errorf("ParseOne(%q) = %T(%v), want %T(%v)", tc.src, got, got, tc.want, tc.want)
		}
	}
}

func TestParseListsAndQuote(t *testing.T) {
	empty, err := ParseOne("()")
	if err != nil {
		t.Fatalf("ParseOne(()) error: %v", err)
	}
	if !Equal(empty, List{}) {
		t.Fatalf("got %v, want ()", empty)
	}

	quotedSym, err := ParseOne("'x")
	if err != nil {
		t.Fatalf("ParseOne('x) error: %v", err)
	}
	wantQuotedSym := List{Items: []Value{Symbol("quote"), Symbol("x")}}
	if !Equal(quotedSym, wantQuotedSym) {
		t.Fatalf("got %v, want %v", quotedSym, wantQuotedSym)
	}

	quotedList, err := ParseOne("'(1 2 3)")
	if err != nil {
		t.Fatalf("ParseOne('(1 2 3)) error: %v", err)
	}
	wantQuotedList := List{Items: []Value{
		Symbol("quote"),
		List{Items: []Value{Int(1), Int(2), Int(3)}},
	}}
	if !Equal(quotedList, wantQuotedList) {
		t.Fatalf("got %v, want %v", quotedList, wantQuotedList)
	}

	multi, err := Parse(`
		; first
		(define x 10)
		; second
		(- x 3)
	`)
	if err != nil {
		t.Fatalf("Parse multi error: %v", err)
	}
	if len(multi) != 2 {
		t.Fatalf("len(multi) = %d, want 2", len(multi))
	}
	wantFirst := List{Items: []Value{Symbol("define"), Symbol("x"), Int(10)}}
	wantSecond := List{Items: []Value{Symbol("-"), Symbol("x"), Int(3)}}
	if !Equal(multi[0], wantFirst) || !Equal(multi[1], wantSecond) {
		t.Fatalf("multi = %v", multi)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		one       bool
		wantPos   Pos
		wantInMsg string
	}{
		{
			name:      "unclosed list reports opening paren pos",
			src:       "  (a (b c)\n",
			wantPos:   Pos{Line: 1, Col: 3},
			wantInMsg: "unclosed list",
		},
		{
			name:      "stray closing paren",
			src:       "  )",
			wantPos:   Pos{Line: 1, Col: 3},
			wantInMsg: "unexpected closing parenthesis",
		},
		{
			name:      "trailing closing paren",
			src:       "(a b))",
			wantPos:   Pos{Line: 1, Col: 6},
			wantInMsg: "unexpected closing parenthesis",
		},
		{
			name:      "dangling quote at EOF",
			src:       "  '",
			wantPos:   Pos{Line: 1, Col: 3},
			wantInMsg: "dangling quote",
		},
		{
			name:      "dangling quote before closing paren",
			src:       "(')",
			wantPos:   Pos{Line: 1, Col: 2},
			wantInMsg: "dangling quote",
		},
		{
			name:      "unterminated string",
			src:       `("hello`,
			wantPos:   Pos{Line: 1, Col: 2},
			wantInMsg: "unterminated string",
		},
		{
			name:      "unknown escape sequence",
			src:       `"bad\qescape"`,
			wantPos:   Pos{Line: 1, Col: 5},
			wantInMsg: "unknown escape",
		},
		{
			name:      "ParseOne empty input",
			src:       "  ; just a comment\n  ",
			one:       true,
			wantPos:   Pos{Line: 2, Col: 3},
			wantInMsg: "unexpected end of input",
		},
		{
			name:      "ParseOne trailing token",
			src:       "(a) (b)",
			one:       true,
			wantPos:   Pos{Line: 1, Col: 5},
			wantInMsg: "unexpected trailing token",
		},
		{
			name:      "int64 overflow",
			src:       "99999999999999999999999999",
			wantPos:   Pos{Line: 1, Col: 1},
			wantInMsg: "invalid integer literal",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			if tc.one {
				_, err = ParseOne(tc.src)
			} else {
				_, err = Parse(tc.src)
			}
			if err == nil {
				t.Fatalf("expected error, got nil")
			}

			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("expected *ParseError, got %T (%v)", err, err)
			}
			if pe.Pos != tc.wantPos {
				t.Errorf("ParseError.Pos = %v, want %v (msg: %s)", pe.Pos, tc.wantPos, pe.Message)
			}
			if !strings.Contains(pe.Message, tc.wantInMsg) {
				t.Errorf("ParseError.Message = %q, want substring %q", pe.Message, tc.wantInMsg)
			}
		})
	}
}

func TestFormatAndPrettyPrintRoundTrip(t *testing.T) {
	samples := []struct {
		src        string
		wantFormat string
	}{
		{
			src:        `(  define   x   42  )`,
			wantFormat: `(define x 42)`,
		},
		{
			src:        `(list #t #f nil "a\nb\t\"c\"\\" ())`,
			wantFormat: `(list true false nil "a\nb\t\"c\"\\" ())`,
		},
		{
			src:        `(define (calc-ratio x min-v max-v) (/ (- x min-v) (- max-v min-v)))`,
			wantFormat: `(define (calc-ratio x min-v max-v) (/ (- x min-v) (- max-v min-v)))`,
		},
		{
			src:        `'(1 (2 3) "four")`,
			wantFormat: `(quote (1 (2 3) "four"))`,
		},
	}

	for _, tc := range samples {
		orig, err := ParseOne(tc.src)
		if err != nil {
			t.Fatalf("ParseOne(%q) error: %v", tc.src, err)
		}

		formatted := Format(orig)
		if formatted != tc.wantFormat {
			t.Errorf("Format(%q) = %q, want %q", tc.src, formatted, tc.wantFormat)
		}

		fromFormat, err := ParseOne(formatted)
		if err != nil {
			t.Fatalf("ParseOne(Format) error: %v\nformatted: %s", err, formatted)
		}
		if !Equal(orig, fromFormat) {
			t.Errorf("Format round-trip mismatch:\norig: %v\ngot:  %v", orig, fromFormat)
		}

		pretty := PrettyPrint(orig)
		fromPretty, err := ParseOne(pretty)
		if err != nil {
			t.Fatalf("ParseOne(PrettyPrint) error: %v\npretty:\n%s", err, pretty)
		}
		if !Equal(orig, fromPretty) {
			t.Errorf("PrettyPrint round-trip mismatch:\norig: %v\ngot:  %v\npretty:\n%s", orig, fromPretty, pretty)
		}
	}
}

func TestParseEvalDAGFixture(t *testing.T) {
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
	if !ok || len(dagList.Items) == 0 {
		t.Fatalf("expected non-empty root List, got %T", root)
	}
	if !Equal(dagList.Items[0], Symbol("dag")) {
		t.Fatalf("root head = %v, want symbol 'dag'", dagList.Items[0])
	}

	metaCount := 0
	nodeCount := 0
	for _, entry := range dagList.Items[1:] {
		sub, ok := entry.(List)
		if !ok || len(sub.Items) == 0 {
			t.Fatalf("unexpected top-level dag entry: %v", entry)
		}
		switch sub.Items[0] {
		case Symbol("meta"):
			metaCount++
		case Symbol("node"):
			nodeCount++
		default:
			t.Fatalf("unexpected dag entry head: %v", sub.Items[0])
		}
	}

	if metaCount != 1 {
		t.Errorf("metaCount = %d, want 1", metaCount)
	}
	if nodeCount != 12 {
		t.Errorf("nodeCount = %d, want 12", nodeCount)
	}

	formatted := Format(root)
	fromFormat, err := ParseOne(formatted)
	if err != nil {
		t.Fatalf("ParseOne(Format(fixture)) error: %v", err)
	}
	if !Equal(root, fromFormat) {
		t.Fatalf("Format(fixture) round-trip mismatch")
	}

	pretty := PrettyPrint(root)
	fromPretty, err := ParseOne(pretty)
	if err != nil {
		t.Fatalf("ParseOne(PrettyPrint(fixture)) error: %v", err)
	}
	if !Equal(root, fromPretty) {
		t.Fatalf("PrettyPrint(fixture) round-trip mismatch")
	}
}
