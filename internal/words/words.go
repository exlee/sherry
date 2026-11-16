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

// Split parses line as one simple shell command and returns its words.
// Every word must be a literal: quotes are allowed, expansions are not.
func Split(line string) ([]string, error) {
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

	out := make([]string, 0, len(call.Assigns)+len(call.Args))

	for _, assign := range call.Assigns {
		word, err := assignWord(assign)
		if err != nil {
			return nil, fmt.Errorf("split %q: %w", line, err)
		}

		out = append(out, word)
	}

	for _, arg := range call.Args {
		word, err := literal(arg)
		if err != nil {
			return nil, fmt.Errorf("split %q: %w", line, err)
		}

		out = append(out, word)
	}

	return out, nil
}

func assignWord(assign *syntax.Assign) (string, error) {
	if assign.Name == nil || assign.Index != nil || assign.Array != nil || assign.Append {
		return "", ErrNotLiteral
	}

	if assign.Value == nil {
		return assign.Name.Value + "=", nil
	}

	value, err := literal(assign.Value)
	if err != nil {
		return "", err
	}

	return assign.Name.Value + "=" + value, nil
}

func literal(word *syntax.Word) (string, error) {
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if _, ok := inner.(*syntax.Lit); !ok {
					return "", ErrNotLiteral
				}
			}
		default:
			return "", ErrNotLiteral
		}
	}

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
