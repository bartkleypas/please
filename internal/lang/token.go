// Package sexp provides a zero-dependency S-expression tokenizer, parser,
// AST representation, and canonical formatter.
package lang

import (
	"fmt"
	"strings"
	"unicode"
)

// Pos represents a 1-indexed line and column position in source text.
type Pos struct {
	Line int
	Col  int
}

// String returns the position formatted as "line:col".
func (p Pos) String() string {
	return fmt.Sprintf("%d:%d", p.Line, p.Col)
}

// TokenKind identifies the lexical category of a Token.
type TokenKind int

const (
	TokenLParen TokenKind = iota
	TokenRParen
	TokenQuote
	TokenString
	TokenAtom
	TokenEOF
)

// String returns a human-readable name for the token kind.
func (k TokenKind) String() string {
	switch k {
	case TokenLParen:
		return "LParen"
	case TokenRParen:
		return "RParen"
	case TokenQuote:
		return "Quote"
	case TokenString:
		return "String"
	case TokenAtom:
		return "Atom"
	case TokenEOF:
		return "EOF"
	default:
		return fmt.Sprintf("TokenKind(%d)", int(k))
	}
}

// Token is a single lexical unit produced by Tokenize.
type Token struct {
	Kind TokenKind
	Text string
	Pos  Pos
}

// ParseError describes a lexical or syntactic error at a specific source position.
type ParseError struct {
	Pos     Pos
	Message string
}

// Error implements the error interface.
func (e *ParseError) Error() string {
	return fmt.Sprintf("sexp parse error at %s: %s", e.Pos, e.Message)
}

type scanner struct {
	runes []rune
	idx   int
	line  int
	col   int
}

func (s *scanner) eof() bool {
	return s.idx >= len(s.runes)
}

func (s *scanner) peek() rune {
	return s.runes[s.idx]
}

func (s *scanner) pos() Pos {
	return Pos{Line: s.line, Col: s.col}
}

func (s *scanner) advance() rune {
	r := s.runes[s.idx]
	s.idx++
	if r == '\n' {
		s.line++
		s.col = 1
	} else {
		s.col++
	}
	return r
}

// Tokenize scans S-expression source text into a slice of Tokens ending with TokenEOF.
func Tokenize(src string) ([]Token, error) {
	s := scanner{
		runes: []rune(src),
		line:  1,
		col:   1,
	}
	tokens := make([]Token, 0)

	for !s.eof() {
		r := s.peek()

		if unicode.IsSpace(r) {
			s.advance()
			continue
		}

		if r == ';' {
			for !s.eof() && s.peek() != '\n' {
				s.advance()
			}
			continue
		}

		startPos := s.pos()

		switch r {
		case '(':
			s.advance()
			tokens = append(tokens, Token{Kind: TokenLParen, Text: "(", Pos: startPos})
		case ')':
			s.advance()
			tokens = append(tokens, Token{Kind: TokenRParen, Text: ")", Pos: startPos})
		case '\'':
			s.advance()
			tokens = append(tokens, Token{Kind: TokenQuote, Text: "'", Pos: startPos})
		case '"':
			s.advance() // consume opening '"'
			text, err := s.scanString(startPos)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, Token{Kind: TokenString, Text: text, Pos: startPos})
		default:
			var sb strings.Builder
			for !s.eof() && !isAtomBoundary(s.peek()) {
				sb.WriteRune(s.advance())
			}
			tokens = append(tokens, Token{Kind: TokenAtom, Text: sb.String(), Pos: startPos})
		}
	}

	tokens = append(tokens, Token{Kind: TokenEOF, Pos: s.pos()})
	return tokens, nil
}

func (s *scanner) scanString(startPos Pos) (string, error) {
	var sb strings.Builder

	for !s.eof() {
		r := s.peek()
		if r == '"' {
			s.advance()
			return sb.String(), nil
		}
		if r == '\\' {
			escPos := s.pos()
			s.advance()
			if s.eof() {
				return "", &ParseError{Pos: startPos, Message: "unterminated string literal"}
			}
			esc := s.advance()
			switch esc {
			case '"':
				sb.WriteByte('"')
			case '\\':
				sb.WriteByte('\\')
			case 'n':
				sb.WriteByte('\n')
			case 't':
				sb.WriteByte('\t')
			case 'r':
				sb.WriteByte('\r')
			default:
				return "", &ParseError{
					Pos:     escPos,
					Message: fmt.Sprintf("unknown escape sequence \\%c", esc),
				}
			}
			continue
		}
		sb.WriteRune(s.advance())
	}

	return "", &ParseError{Pos: startPos, Message: "unterminated string literal"}
}

func isAtomBoundary(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '(', ')', '\'', '"', ';':
		return true
	default:
		return false
	}
}
