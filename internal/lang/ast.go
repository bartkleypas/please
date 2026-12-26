package lang

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const prettyMaxFlatWidth = 60

// Value is the unified AST and runtime data representation for S-expressions.
type Value interface {
	String() string
	isValue()
}

// Int represents a signed 64-bit integer atom.
type Int int64

func (v Int) String() string {
	return strconv.FormatInt(int64(v), 10)
}

func (Int) isValue() {}

// Float represents a finite IEEE-754 64-bit floating-point atom.
// Canonical formatting normalizes -0.0 to 0.0 and always includes a decimal point
// or exponent so ParseOne(Format(Float)) strictly round-trips back to Float.
type Float float64

// NormalizeFloat validates that f is finite (rejecting NaN and ±Inf) and normalizes -0.0 to 0.0.
func NormalizeFloat(f float64) (Float, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, evalErrorf("non-finite float (NaN or Inf) is not permitted")
	}
	if f == 0 {
		f = 0
	}
	return Float(f), nil
}

func (v Float) String() string {
	f := float64(v)
	if f == 0 {
		f = 0
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

func (Float) isValue() {}

// String represents a UTF-8 string atom.
type String string

func (v String) String() string {
	return quoteString(string(v))
}

func (String) isValue() {}

// Bool represents a boolean atom (true or false).
type Bool bool

func (v Bool) String() string {
	if v {
		return "true"
	}
	return "false"
}

func (Bool) isValue() {}

// Nil represents the explicit nil atom, distinct from the empty list ().
type Nil struct{}

func (Nil) String() string {
	return "nil"
}

func (Nil) isValue() {}

// Symbol represents an identifier or operator atom.
type Symbol string

func (v Symbol) String() string {
	return string(v)
}

func (Symbol) isValue() {}

// List represents an ordered sequence of S-expression values.
type List struct {
	Items []Value
}

func (v List) String() string {
	if len(v.Items) == 0 {
		return "()"
	}
	var sb strings.Builder
	sb.WriteByte('(')
	for i, item := range v.Items {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(item.String())
	}
	sb.WriteByte(')')
	return sb.String()
}

func (List) isValue() {}

// Closure is a user-defined function paired with its lexical definition environment.
type Closure struct {
	Name   string
	Params []string
	Body   []Value
	Env    *Env
}

func (c *Closure) String() string {
	if c.Name != "" {
		return fmt.Sprintf("#<closure:%s>", c.Name)
	}
	return "#<closure>"
}

func (*Closure) isValue() {}

// Builtin is a Go-backed primitive function.
type Builtin struct {
	Name string
	Fn   func(args []Value) (Value, error)
}

func (b *Builtin) String() string {
	return fmt.Sprintf("#<builtin:%s>", b.Name)
}

func (*Builtin) isValue() {}

func quoteString(s string) string {
	var sb strings.Builder
	sb.Grow(len(s) + 2)
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\t':
			sb.WriteString(`\t`)
		case '\r':
			sb.WriteString(`\r`)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// Equal reports whether two Values are structurally identical.
func Equal(a, b Value) bool {
	if a == nil || b == nil {
		return a == b
	}
	switch av := a.(type) {
	case Int:
		bv, ok := b.(Int)
		return ok && av == bv
	case Float:
		bv, ok := b.(Float)
		return ok && float64(av) == float64(bv)
	case String:
		bv, ok := b.(String)
		return ok && av == bv
	case Bool:
		bv, ok := b.(Bool)
		return ok && av == bv
	case Nil:
		_, ok := b.(Nil)
		return ok
	case Symbol:
		bv, ok := b.(Symbol)
		return ok && av == bv
	case List:
		bv, ok := b.(List)
		if !ok || len(av.Items) != len(bv.Items) {
			return false
		}
		for i := range av.Items {
			if !Equal(av.Items[i], bv.Items[i]) {
				return false
			}
		}
		return true
	case *Closure:
		bv, ok := b.(*Closure)
		return ok && av == bv
	case *Builtin:
		bv, ok := b.(*Builtin)
		return ok && av == bv
	default:
		return false
	}
}

// Format returns the canonical deterministic single-line S-expression string.
func Format(v Value) string {
	if v == nil {
		return ""
	}
	return v.String()
}

// Hash returns the deterministic SHA-256 hex digest of the canonical Format(v) serialization.
func Hash(v Value) string {
	sum := sha256.Sum256([]byte(Format(v)))
	return hex.EncodeToString(sum[:])
}

// PrettyPrint formats v as a deterministic, 2-space indented S-expression.
func PrettyPrint(v Value) string {
	if v == nil {
		return ""
	}
	var sb strings.Builder
	writePretty(&sb, v, 0)
	return sb.String()
}

func writePretty(sb *strings.Builder, v Value, indent int) {
	list, ok := v.(List)
	if !ok {
		sb.WriteString(v.String())
		return
	}
	if len(list.Items) == 0 {
		sb.WriteString("()")
		return
	}

	if isFlatList(list) && utf8.RuneCountInString(Format(list)) <= prettyMaxFlatWidth {
		sb.WriteString(Format(list))
		return
	}

	childIndent := indent + 1
	childPad := strings.Repeat("  ", childIndent)

	sb.WriteByte('(')
	startIdx := 0
	if _, firstIsList := list.Items[0].(List); !firstIsList {
		sb.WriteString(list.Items[0].String())
		startIdx = 1
	}

	for i := startIdx; i < len(list.Items); i++ {
		sb.WriteByte('\n')
		sb.WriteString(childPad)
		writePretty(sb, list.Items[i], childIndent)
	}
	sb.WriteByte(')')
}

func isFlatList(l List) bool {
	for _, item := range l.Items {
		if _, isList := item.(List); isList {
			return false
		}
	}
	return true
}
