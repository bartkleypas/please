package lang

import (
	"fmt"
	"strconv"
)

// Parse tokenizes src and parses zero or more top-level S-expressions.
func Parse(src string) ([]Value, error) {
	tokens, err := Tokenize(src)
	if err != nil {
		return nil, err
	}

	p := parser{tokens: tokens}
	exprs := make([]Value, 0)
	for p.peek().Kind != TokenEOF {
		expr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		exprs = append(exprs, expr)
	}
	return exprs, nil
}

// ParseOne tokenizes src and parses exactly one S-expression, returning an error
// if the input is empty or contains trailing tokens.
func ParseOne(src string) (Value, error) {
	tokens, err := Tokenize(src)
	if err != nil {
		return nil, err
	}

	p := parser{tokens: tokens}
	if p.peek().Kind == TokenEOF {
		return nil, &ParseError{Pos: p.peek().Pos, Message: "unexpected end of input"}
	}

	expr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}

	if tok := p.peek(); tok.Kind != TokenEOF {
		return nil, &ParseError{
			Pos:     tok.Pos,
			Message: fmt.Sprintf("unexpected trailing token %q", tok.Text),
		}
	}
	return expr, nil
}

type parser struct {
	tokens []Token
	idx    int
}

func (p *parser) peek() Token {
	return p.tokens[p.idx]
}

func (p *parser) next() Token {
	tok := p.tokens[p.idx]
	if tok.Kind != TokenEOF {
		p.idx++
	}
	return tok
}

func (p *parser) parseExpr() (Value, error) {
	tok := p.peek()
	switch tok.Kind {
	case TokenEOF:
		return nil, &ParseError{Pos: tok.Pos, Message: "unexpected end of input"}
	case TokenRParen:
		return nil, &ParseError{Pos: tok.Pos, Message: "unexpected closing parenthesis ')'"}
	case TokenLParen:
		p.next()
		return p.parseList(tok.Pos)
	case TokenQuote:
		p.next()
		nextTok := p.peek()
		if nextTok.Kind == TokenEOF || nextTok.Kind == TokenRParen {
			return nil, &ParseError{Pos: tok.Pos, Message: "dangling quote with no expression"}
		}
		inner, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return List{Items: []Value{Symbol("quote"), inner}}, nil
	case TokenString:
		p.next()
		return String(tok.Text), nil
	case TokenAtom:
		p.next()
		return parseAtom(tok)
	default:
		return nil, &ParseError{Pos: tok.Pos, Message: fmt.Sprintf("unexpected token %s", tok.Kind)}
	}
}

func (p *parser) parseList(openPos Pos) (Value, error) {
	items := make([]Value, 0)
	for {
		tok := p.peek()
		if tok.Kind == TokenEOF {
			return nil, &ParseError{Pos: openPos, Message: "unclosed list '('"}
		}
		if tok.Kind == TokenRParen {
			p.next()
			return List{Items: items}, nil
		}
		item, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
}

func parseAtom(tok Token) (Value, error) {
	switch tok.Text {
	case "true", "#t":
		return Bool(true), nil
	case "false", "#f":
		return Bool(false), nil
	case "nil":
		return Nil{}, nil
	}

	if isIntLiteral(tok.Text) {
		n, err := strconv.ParseInt(tok.Text, 10, 64)
		if err != nil {
			return nil, &ParseError{
				Pos:     tok.Pos,
				Message: fmt.Sprintf("invalid integer literal %q: %v", tok.Text, err),
			}
		}
		return Int(n), nil
	}

	if isFloatLiteral(tok.Text) {
		f, err := strconv.ParseFloat(tok.Text, 64)
		if err != nil {
			return nil, &ParseError{
				Pos:     tok.Pos,
				Message: fmt.Sprintf("invalid float literal %q: %v", tok.Text, err),
			}
		}
		norm, err := NormalizeFloat(f)
		if err != nil {
			return nil, &ParseError{
				Pos:     tok.Pos,
				Message: fmt.Sprintf("invalid float literal %q: %v", tok.Text, err),
			}
		}
		return norm, nil
	}

	return Symbol(tok.Text), nil
}

func isFloatLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '-' {
		i++
		if i >= len(s) {
			return false
		}
	}
	intDigits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		intDigits++
		i++
	}
	if intDigits == 0 {
		return false
	}
	hasDotOrExp := false
	if i < len(s) && s[i] == '.' {
		hasDotOrExp = true
		i++
		fracDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			fracDigits++
			i++
		}
		if fracDigits == 0 {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		hasDotOrExp = true
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return false
		}
	}
	return hasDotOrExp && i == len(s)
}

func isIntLiteral(s string) bool {
	if s == "" {
		return false
	}
	start := 0
	if s[0] == '-' {
		if len(s) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
