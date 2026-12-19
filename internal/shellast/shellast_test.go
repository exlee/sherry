package shellast_test

import (
	"slices"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/shellast"
)

func nameGen() *rapid.Generator[string] {
	return rapid.StringMatching(`[A-Za-z_][A-Za-z0-9_]{0,8}`).Filter(func(s string) bool {
		return !syntax.IsKeyword(s)
	})
}

// readForms are contexts in which bash reads the variable named %s.
var readForms = []string{
	`echo $%s`, `echo "${%s}"`, `echo "${%s:-x}"`, `echo ${#%s}`, `x=$(echo "$%s")`,
	`echo $(( %s + 1 ))`, `(( %s > 2 ))`, `cat <<EOF` + "\n$%s\nEOF", `echo ${arr[%s]}`,
	`[[ -n $%s ]] && echo y`, `%s+=1`, `(( %s++ ))`,
}

// assignForms are contexts in which bash assigns %s without reading it.
var assignForms = []string{
	`%s=1`, `export %s=1`, `declare -a %s=(a b)`, `local %s`, `read -r %s`, `read -ra %s`,
	`for %s in a b; do :; done`, `(( %s = 3 ))`, `printf -v %s '%%s' x`, `mapfile -t %s < f`,
	`getopts ab %s`, `readonly %s=2`,
}

// quietForms mention %s without reading it as a variable.
var quietForms = []string{
	`echo '$%s'`, `echo \$%s`, `# $%s`, `cat <<'EOF'` + "\n$%s\nEOF", `echo %s`,
}

func fill(form, name string) string { return strings.ReplaceAll(form, "%s", name) }

// TestReadsAreInputs checks that every read form marks the name as input.
func TestReadsAreInputs(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		src := fill(rapid.SampledFrom(readForms).Draw(t, "form"), name)

		if got := shellast.Analyze(src); !slices.Contains(got.Inputs, name) {
			t.Fatalf("%q: inputs %v miss %s (%s)", src, got.Inputs, name, got.Err)
		}
	})
}

// TestAssignBeforeReadIsNotInput checks that a name assigned before it is
// read is an assign and not an input.
func TestAssignBeforeReadIsNotInput(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		assign := fill(rapid.SampledFrom(assignForms).Draw(t, "assign"), name)
		read := fill(rapid.SampledFrom(readForms[:5]).Draw(t, "read"), name)
		src := assign + "\n" + read

		got := shellast.Analyze(src)
		if slices.Contains(got.Inputs, name) || !slices.Contains(got.Assigns, name) {
			t.Fatalf("%q: inputs %v assigns %v (%s)", src, got.Inputs, got.Assigns, got.Err)
		}
	})
}

// TestReadBeforeAssignIsInput checks that order decides: reading first makes
// the name an input even when the cell assigns it later.
func TestReadBeforeAssignIsInput(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		src := fill(rapid.SampledFrom(readForms[:5]).Draw(t, "read"), name) + "\n" +
			fill(rapid.SampledFrom(assignForms).Draw(t, "assign"), name)

		got := shellast.Analyze(src)
		if !slices.Contains(got.Inputs, name) || !slices.Contains(got.Assigns, name) {
			t.Fatalf("%q: inputs %v assigns %v", src, got.Inputs, got.Assigns)
		}
	})
}

// TestQuietFormsAreNotInputs checks that quoted and escaped mentions are not
// treated as reads.
func TestQuietFormsAreNotInputs(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		src := fill(rapid.SampledFrom(quietForms).Draw(t, "form"), name)

		if got := shellast.Analyze(src); slices.Contains(got.Inputs, name) {
			t.Fatalf("%q: inputs %v hold %s", src, got.Inputs, name)
		}
	})
}

// TestFunctionsAndCalls checks function declarations and command names.
func TestFunctionsAndCalls(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		fn := nameGen().Draw(t, "fn")
		cmd := nameGen().Draw(t, "cmd")

		got := shellast.Analyze(fn + "() { " + cmd + " a; }\n" + fn)
		if !slices.Contains(got.Functions, fn) || !slices.Contains(got.Calls, cmd) || !slices.Contains(got.Calls, fn) {
			t.Fatalf("functions %v calls %v", got.Functions, got.Calls)
		}
	})
}

// TestSelfReferenceIsInput checks x=$x: the value is read before the bind.
func TestSelfReferenceIsInput(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")

		got := shellast.Analyze(name + `="$` + name + `/bin"`)
		if !slices.Contains(got.Inputs, name) {
			t.Fatalf("inputs %v", got.Inputs)
		}
	})
}

func FuzzAnalyze(f *testing.F) {
	f.Add("x=1\necho $x $y ${z[i]} $(( a += b ))")
	f.Add("for ((i=0;i<n;i++)); do read -r line; done")
	f.Add("f() { local v; }; f")

	f.Fuzz(func(t *testing.T, src string) {
		got := shellast.Analyze(src)

		for _, list := range [][]string{got.Inputs, got.Assigns, got.Functions} {
			if !slices.IsSorted(list) {
				t.Fatalf("unsorted %v", list)
			}
		}
	})
}

func BenchmarkAnalyze(b *testing.B) {
	src := strings.Repeat("for f in *.log; do\n  n=$(( n + 1 ))\n  grep -c \"$PATTERN\" \"$f\" > \"$OUT/$f\"\ndone\n", 50)

	b.ReportAllocs()

	for b.Loop() {
		_ = shellast.Analyze(src)
	}
}

// requiredForms read %s in a way that fails or misbehaves without a value.
var requiredForms = []string{
	`echo $%s`, `echo "${%s}"`, `x=$(echo "$%s")`, `[[ -n $%s ]] && echo y`, `echo ${#%s}`,
	`echo "${%s:?}"`, `echo $(( $%s + 1 ))`, `cat <<EOF` + "\n$%s\nEOF",
}

// optionalForms read %s with a fallback, inside a function body, or in
// arithmetic, where an unset name is 0.
var optionalForms = []string{
	`echo "${%s:-x}"`, `echo "${%s-}"`, `echo "${%s:+y}"`, `echo "${%s+y}"`, `: "${%s:=d}"`,
	`f() { echo "$%s"; }`, `(( %s > 2 ))`, `echo $(( %s + 1 ))`, `%s+=1`,
}

// TestRequiredReads checks that a plain read makes the name required, and
// that a required name is always an input.
func TestRequiredReads(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		src := fill(rapid.SampledFrom(requiredForms).Draw(t, "form"), name)

		got := shellast.Analyze(src)
		if !slices.Contains(got.Required, name) || !slices.Contains(got.Inputs, name) {
			t.Fatalf("%q: required %v, inputs %v miss %s (%s)", src, got.Required, got.Inputs, name, got.Err)
		}
	})
}

// TestOptionalReads checks that reads that work without a value, and reads
// after an assignment, do not make the name required.
func TestOptionalReads(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		src := fill(rapid.SampledFrom(optionalForms).Draw(t, "form"), name)

		if rapid.Bool().Draw(t, "assigned first") {
			src = fill(rapid.SampledFrom(assignForms).Draw(t, "assign"), name) + "\n" + fill(rapid.SampledFrom(requiredForms).Draw(t, "read"), name)
		}

		if got := shellast.Analyze(src); slices.Contains(got.Required, name) {
			t.Fatalf("%q: required %v has %s", src, got.Required, name)
		}
	})
}

// TestDynamicHasNoRequired checks that a cell that sources or evals code has
// no required inputs: that code can set any name.
func TestDynamicHasNoRequired(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := nameGen().Draw(t, "name")
		src := rapid.SampledFrom(shellast.Dynamic).Draw(t, "command") + " f\n" +
			fill(rapid.SampledFrom(requiredForms).Draw(t, "form"), name)

		if got := shellast.Analyze(src); len(got.Required) > 0 {
			t.Fatalf("%q: required %v", src, got.Required)
		}
	})
}
