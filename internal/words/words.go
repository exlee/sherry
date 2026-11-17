// Package words splits marker and widget lines into literal shell words.
//
// Marker lines ("# %% cell: name key=value") and widget lines
// ("# @slider NAME min=1") use shell quoting, so they go through the same
// lexer as the cell bodies.
package words

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// ErrNotLiteral is returned when a word contains an expansion.
var ErrNotLiteral = errors.New("word is not a literal")

// ErrNotSimple is returned when the line is more than one simple command.
var ErrNotSimple = errors.New("line is not a single simple command")

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// IsIdent reports whether s is a valid shell variable name.
func IsIdent(s string) bool { return identRe.MatchString(s) }

// Word is one word of a line. Value is the literal value of a literal word.
// Raw is the shell text of the word, quotes included. Literal is false when
// the word has an expansion, such as $NAME; Value is then empty.
type Word struct {
	Value   string
	Raw     string
	Literal bool
}

// Split parses line as one simple shell command and returns its words.
// Every word must be a literal: quotes are allowed, expansions are not.
func Split(line string) ([]string, error) {
	list, err := SplitRaw(line)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(list))

	for _, word := range list {
		if !word.Literal {
			return nil, fmt.Errorf("split %q: %w", line, ErrNotLiteral)
		}

		out = append(out, word.Value)
	}

	return out, nil
}

// SplitRaw parses line as one simple shell command and returns its words.
// Words with expansions keep their shell text in Raw, so that bash can
// expand them later.
func SplitRaw(line string) ([]Word, error) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(line), "")
	if err != nil {
		return nil, fmt.Errorf("split %q: %w", line, err)
	}

	if len(file.Stmts) == 0 {
		return nil, nil
	}

	stmt := file.Stmts[0]

	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if len(file.Stmts) > 1 || !ok || stmt.Negated || stmt.Background || stmt.Coprocess || len(stmt.Redirs) > 0 {
		return nil, fmt.Errorf("split %q: %w", line, ErrNotSimple)
	}

	out := make([]Word, 0, len(call.Assigns)+len(call.Args))

	for _, assign := range call.Assigns {
		word, err := assignWord(line, assign)
		if err != nil {
			return nil, fmt.Errorf("split %q: %w", line, err)
		}

		out = append(out, word)
	}

	for _, arg := range call.Args {
		word, err := rawWord(line, arg)
		if err != nil {
			return nil, fmt.Errorf("split %q: %w", line, err)
		}

		out = append(out, word)
	}

	return out, nil
}

func assignWord(line string, assign *syntax.Assign) (Word, error) {
	if assign.Name == nil || assign.Index != nil || assign.Array != nil || assign.Append {
		return Word{}, ErrNotLiteral
	}

	prefix := assign.Name.Value + "="

	if assign.Value == nil {
		return Word{Value: prefix, Raw: prefix, Literal: true}, nil
	}

	value, err := rawWord(line, assign.Value)
	if err != nil {
		return Word{}, err
	}

	value.Raw = prefix + value.Raw
	if value.Literal {
		value.Value = prefix + value.Value
	}

	return value, nil
}

func rawWord(line string, word *syntax.Word) (Word, error) {
	raw := line[word.Pos().Offset():word.End().Offset()]

	if !isLiteral(word) {
		return Word{Raw: raw}, nil
	}

	value, err := literal(word)
	if err != nil {
		return Word{}, err
	}

	return Word{Value: value, Raw: raw, Literal: true}, nil
}

func isLiteral(word *syntax.Word) bool {
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if _, ok := inner.(*syntax.Lit); !ok {
					return false
				}
			}
		default:
			return false
		}
	}

	return true
}

func literal(word *syntax.Word) (string, error) {
	// A fresh config per call: a nil config makes expand share and modify
	// one global value, which races.
	value, err := expand.Literal(&expand.Config{}, word)
	if err != nil {
		return "", fmt.Errorf("expand literal: %w", err)
	}

	return value, nil
}

// Quote returns s quoted so that Split returns it unchanged as one word.
func Quote(s string) (string, error) {
	quoted, err := syntax.Quote(s, syntax.LangBash)
	if err != nil {
		return "", fmt.Errorf("quote %q: %w", s, err)
	}

	return quoted, nil
}

// KeyValue splits word into key and value when word has the form key=value
// with an identifier key.
func KeyValue(word string) (string, string, bool) {
	key, value, found := strings.Cut(word, "=")
	if !found || !IsIdent(key) {
		return "", "", false
	}

	return key, value, true
}
