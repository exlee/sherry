// Package shellast analyzes the bash AST of a cell.
//
// Inputs are the variables that a cell reads before it assigns them. Assigns
// are the variables that a cell can set. Calls are the command names that the
// cell runs, which can be functions defined by earlier cells.
package shellast

import (
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"axk.sh/sherry/internal/words"
)

// Analysis is the static view of one cell.
type Analysis struct {
	Inputs    []string `json:"inputs"`
	Assigns   []string `json:"assigns"`
	Functions []string `json:"functions"`
	Calls     []string `json:"calls"`
	// Statements is the number of top-level statements. Zero means that the
	// cell has only comments and blank lines.
	Statements int    `json:"statements"`
	Err        string `json:"error,omitempty"`
}

// Default variables of the builtins that assign without a name argument.
const (
	ReadDefault    = "REPLY"
	MapfileDefault = "MAPFILE"
)

type analyzer struct {
	refs  map[string]uint
	defs  map[string]uint
	funcs map[string]bool
	calls map[string]bool
}

// Analyze parses src as bash and returns its inputs and outputs.
// A parse error is reported in Analysis.Err; the result is then empty.
func Analyze(src string) Analysis {
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash), syntax.KeepComments(false))

	file, err := parser.Parse(strings.NewReader(src), "")
	if err != nil {
		return Analysis{Err: fmt.Sprintf("parse: %v", err)}
	}

	state := &analyzer{
		refs:  map[string]uint{},
		defs:  map[string]uint{},
		funcs: map[string]bool{},
		calls: map[string]bool{},
	}

	syntax.Walk(file, state.visit)

	result := Analysis{Statements: len(file.Stmts)}

	for name, at := range state.refs {
		if def, ok := state.defs[name]; !ok || at < def {
			result.Inputs = append(result.Inputs, name)
		}
	}

	for name := range state.defs {
		result.Assigns = append(result.Assigns, name)
	}

	for name := range state.funcs {
		result.Functions = append(result.Functions, name)
	}

	for name := range state.calls {
		result.Calls = append(result.Calls, name)
	}

	slices.Sort(result.Inputs)
	slices.Sort(result.Assigns)
	slices.Sort(result.Functions)
	slices.Sort(result.Calls)

	return result
}

func (a *analyzer) ref(name string, pos syntax.Pos) {
	if !words.IsIdent(name) {
		return
	}

	if at, ok := a.refs[name]; !ok || pos.Offset() < at {
		a.refs[name] = pos.Offset()
	}
}

// def records an assignment. The position is the end of the assigning node,
// because the value is evaluated before the name is bound: in x=$x the
// reference comes first.
func (a *analyzer) def(name string, end syntax.Pos) {
	if !words.IsIdent(name) {
		return
	}

	if at, ok := a.defs[name]; !ok || end.Offset() < at {
		a.defs[name] = end.Offset()
	}
}

func (a *analyzer) visit(node syntax.Node) bool {
	switch node := node.(type) {
	case *syntax.ParamExp:
		a.paramExp(node)
	case *syntax.Assign:
		a.assign(node)
	case *syntax.ArithmExp:
		a.arith(node.X)
	case *syntax.ArithmCmd:
		a.arith(node.X)
	case *syntax.LetClause:
		for _, expr := range node.Exprs {
			a.arith(expr)
		}
	case *syntax.CStyleLoop:
		a.arith(node.Init)
		a.arith(node.Cond)
		a.arith(node.Post)
	case *syntax.WordIter:
		if node.Name != nil {
			a.def(node.Name.Value, node.Name.End())
		}
	case *syntax.FuncDecl:
		// The parser leaves Name nil for an anonymous function such as "()00".
		for _, name := range append([]*syntax.Lit{node.Name}, node.Names...) {
			if name != nil {
				a.funcs[name.Value] = true
			}
		}
	case *syntax.CallExpr:
		a.call(node)
	}

	return true
}

func (a *analyzer) paramExp(node *syntax.ParamExp) {
	if node.Param != nil {
		a.ref(node.Param.Value, node.Param.Pos())
	}

	if node.Index != nil {
		a.arith(node.Index)
	}

	if node.Slice != nil {
		a.arith(node.Slice.Offset)
		a.arith(node.Slice.Length)
	}
}

func (a *analyzer) assign(node *syntax.Assign) {
	if node.Index != nil {
		a.arith(node.Index)
	}

	if node.Name == nil {
		return
	}

	if node.Append {
		a.ref(node.Name.Value, node.Name.Pos())
	}

	a.def(node.Name.Value, node.End())
}

func assignOps() map[syntax.BinAritOperator]bool {
	return map[syntax.BinAritOperator]bool{
		syntax.Assgn: true, syntax.AddAssgn: true, syntax.SubAssgn: true, syntax.MulAssgn: true,
		syntax.QuoAssgn: true, syntax.RemAssgn: true, syntax.AndAssgn: true, syntax.OrAssgn: true,
		syntax.XorAssgn: true, syntax.ShlAssgn: true, syntax.ShrAssgn: true,
	}
}

// arith records the bare names inside an arithmetic expression, where x
// means $x.
func (a *analyzer) arith(expr syntax.ArithmExpr) {
	switch expr := expr.(type) {
	case *syntax.Word:
		if name, ok := bareName(expr); ok {
			a.ref(name, expr.Pos())
		}
	case *syntax.BinaryArithm:
		if name, ok := bareName(expr.X); ok && assignOps()[expr.Op] {
			if expr.Op != syntax.Assgn {
				a.ref(name, expr.X.Pos())
			}

			a.arith(expr.Y)
			a.def(name, expr.End())

			return
		}

		a.arith(expr.X)
		a.arith(expr.Y)
	case *syntax.UnaryArithm:
		if name, ok := bareName(expr.X); ok && (expr.Op == syntax.Inc || expr.Op == syntax.Dec) {
			a.ref(name, expr.X.Pos())
			a.def(name, expr.End())

			return
		}

		a.arith(expr.X)
	case *syntax.ParenArithm:
		a.arith(expr.X)
	}
}

func bareName(expr syntax.ArithmExpr) (string, bool) {
	word, ok := expr.(*syntax.Word)
	if !ok || len(word.Parts) != 1 {
		return "", false
	}

	lit, ok := word.Parts[0].(*syntax.Lit)
	if !ok || !words.IsIdent(lit.Value) {
		return "", false
	}

	return lit.Value, true
}

func (a *analyzer) call(node *syntax.CallExpr) {
	if len(node.Args) == 0 {
		return
	}

	command := node.Args[0].Lit()
	if command == "" {
		return
	}

	a.calls[command] = true

	args := make([]string, 0, len(node.Args)-1)
	for _, arg := range node.Args[1:] {
		args = append(args, arg.Lit())
	}

	for _, name := range builtinAssigns(command, args) {
		a.def(name, node.End())
	}
}

// Flags that take a value, per builtin.
const (
	readValueFlags    = "dinNptu"
	mapfileValueFlags = "dnOsuCc"
)

// getoptsName is the argument of getopts that names the variable.
const getoptsName = 1

// builtinAssigns returns the names that a builtin call assigns. Non-literal
// arguments arrive as empty strings and are skipped.
func builtinAssigns(command string, args []string) []string {
	switch command {
	case "read":
		names, array := positional(args, readValueFlags, 'a')
		if array != "" {
			return []string{array}
		}

		if len(names) == 0 {
			return []string{ReadDefault}
		}

		return names
	case "mapfile", "readarray":
		names, _ := positional(args, mapfileValueFlags, 0)
		if len(names) == 0 {
			return []string{MapfileDefault}
		}

		return names[len(names)-1:]
	case "printf":
		_, target := positional(args, "", 'v')

		return []string{target}
	case "getopts":
		if len(args) > getoptsName {
			return []string{args[getoptsName]}
		}
	}

	return nil
}

// positional splits builtin arguments into positional names and the value
// of the flag named target. Flags in valueFlags consume the next argument.
func positional(args []string, valueFlags string, target byte) ([]string, string) {
	var (
		names []string
		value string
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			names = append(names, args[i+1:]...)

			break
		}

		if !strings.HasPrefix(arg, "-") || len(arg) < 2 {
			names = append(names, arg)

			continue
		}

		flag := arg[1]
		if flag != target && !strings.ContainsRune(valueFlags, rune(flag)) {
			continue
		}

		next := arg[2:]
		if next == "" && i+1 < len(args) {
			i++
			next = args[i]
		}

		if flag == target {
			value = next
		}
	}

	return names, value
}
