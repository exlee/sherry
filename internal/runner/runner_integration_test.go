//go:build integration

package runner_test

import (
	"bytes"
	"context"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/capture"
	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/words"
)

type sink struct {
	mu   sync.Mutex
	data map[runner.Stream]*bytes.Buffer
}

func newSink() *sink { return &sink{data: map[runner.Stream]*bytes.Buffer{}} }

func (s *sink) out(stream runner.Stream, p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.data[stream] == nil {
		s.data[stream] = &bytes.Buffer{}
	}

	_, _ = s.data[stream].Write(p)
}

func (s *sink) text(stream runner.Stream) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.data[stream] == nil {
		return ""
	}

	return s.data[stream].String()
}

func run(tb testing.TB, spec runner.Spec) (runner.Result, *sink) {
	tb.Helper()

	if spec.Dir == "" {
		spec.Dir = os.TempDir()
	}

	spec.Env = append(spec.Env, "PATH="+os.Getenv("PATH"))
	output := newSink()

	proc, err := runner.Start(tb.Context(), spec, output.out)
	if err != nil {
		tb.Fatalf("start: %v", err)
	}

	return proc.Wait(), output
}

func nameGen() *rapid.Generator[string] {
	return rapid.StringMatching(`v_[a-z][a-z0-9_]{0,6}`)
}

// TestOutputsFlowToNextCell checks that a value assigned in one cell reaches
// the next cell through the delta, for any value bash can hold.
func TestOutputsFlowToNextCell(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		name := nameGen().Draw(rt, "name")
		value := rapid.StringMatching(`[^\x00]{0,20}`).Draw(rt, "value")
		exported := rapid.Bool().Draw(rt, "exported")

		quoted, err := words.Quote(value)
		if err != nil {
			rt.Skip("unquotable")
		}

		body := name + "=" + quoted
		if exported {
			body = "export " + body
		}

		first, _ := run(t, runner.Spec{Name: "first", Body: body})
		if first.CaptureErr != nil {
			rt.Fatalf("capture: %v", first.CaptureErr)
		}

		decl, ok := first.Delta.Set[capture.Key{Kind: capture.Var, Name: name}]
		if !ok || capture.Exported(decl) != exported {
			rt.Fatalf("delta %v misses %s (exported=%v)", first.Delta.Set, name, exported)
		}

		second, output := run(t, runner.Spec{Name: "second", Restore: first.Delta, Body: `printf '%s' "$` + name + `"`})
		if second.Exit != 0 || output.text(runner.Stdout) != value {
			rt.Fatalf("second cell printed %q (exit %d, stderr %q), want %q", output.text(runner.Stdout), second.Exit, output.text(runner.Stderr), value)
		}
	})
}

// TestUnchangedRestoreIsNotOutput checks that restored state which the cell
// leaves alone does not count as output of the cell.
func TestUnchangedRestoreIsNotOutput(t *testing.T) {
	t.Parallel()

	first, _ := run(t, runner.Spec{Name: "a", Body: "a=1; f() { echo f; }"})
	second, output := run(t, runner.Spec{Name: "b", Restore: first.Delta, Body: "f; b=2"})

	if strings.TrimSpace(output.text(runner.Stdout)) != "f" {
		t.Fatalf("restored function did not run: %q %q", output.text(runner.Stdout), output.text(runner.Stderr))
	}

	keys := second.Delta.Keys()
	if len(keys) != 1 || keys[0] != (capture.Key{Kind: capture.Var, Name: "b"}) {
		t.Fatalf("second delta keys %v", keys)
	}
}

// TestExitCode checks that the exit status of the body is the result.
func TestExitCode(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		code := rapid.IntRange(0, 125).Draw(rt, "code")

		result, _ := run(t, runner.Spec{Name: "exit", Body: "x=1\nexit " + strconv.Itoa(code)})
		if result.Exit != code {
			rt.Fatalf("exit %d, want %d", result.Exit, code)
		}

		if _, ok := result.Delta.Set[capture.Key{Kind: capture.Var, Name: "x"}]; !ok {
			rt.Fatalf("outputs lost on exit: %v", result.Delta.Set)
		}
	})
}

// TestWidgetsAndSetup checks that widget values reach the setup cell and the
// body, and that setup state is not output.
func TestWidgetsAndSetup(t *testing.T) {
	t.Parallel()

	result, output := run(t, runner.Spec{
		Name:    "w",
		Widgets: map[string]string{"COUNT": "7"},
		Setup:   "double=$(( COUNT * 2 ))",
		Body:    `echo "$COUNT $double"`,
	})

	if got := strings.TrimSpace(output.text(runner.Stdout)); got != "7 14" {
		t.Fatalf("stdout %q stderr %q", got, output.text(runner.Stderr))
	}

	if keys := result.Delta.Keys(); len(keys) != 0 {
		t.Fatalf("setup leaked into outputs: %v", keys)
	}
}

// TestSherryFunction checks that `sherry` inside a cell calls the binary.
func TestSherryFunction(t *testing.T) {
	t.Parallel()

	_, output := run(t, runner.Spec{Name: "s", Bin: "/bin/echo", Body: "sherry ui link x"})
	if got := strings.TrimSpace(output.text(runner.Stdout)); got != "ui link x" {
		t.Fatalf("stdout %q stderr %q", got, output.text(runner.Stderr))
	}
}

// TestCancelStopsCell checks that cancelling the context ends a long cell
// and its children.
func TestCancelStopsCell(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())

	output := newSink()

	proc, err := runner.Start(ctx, runner.Spec{Dir: os.TempDir(), Name: "sleep", Body: "echo started; sleep 30 & wait"}, output.out)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	cancel()

	if result := proc.Wait(); result.Exit == 0 {
		t.Fatalf("cancelled cell exited 0")
	}
}

// TestPTY checks that a PTY cell has a terminal and takes input.
func TestPTY(t *testing.T) {
	t.Parallel()

	output := newSink()

	proc, err := runner.Start(t.Context(), runner.Spec{Dir: os.TempDir(), Name: "pty", PTY: true, Body: "[ -t 0 ] && echo tty-ok; read -r line; echo \"got:$line\""}, output.out)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	if err := proc.Write([]byte("hello\n")); err != nil {
		t.Fatalf("write: %v", err)
	}

	result := proc.Wait()
	text := output.text(runner.Terminal)

	if result.Exit != 0 || !strings.Contains(text, "tty-ok") || !strings.Contains(text, "got:hello") {
		t.Fatalf("exit %d output %q", result.Exit, text)
	}

	if _, ok := result.Delta.Set[capture.Key{Kind: capture.Var, Name: "line"}]; !ok {
		t.Fatalf("pty outputs %v", result.Delta.Set)
	}
}

func assocBash(tb testing.TB) {
	tb.Helper()

	info, err := runner.DetectBash(tb.Context(), "")
	if err != nil || !info.Assoc {
		tb.Skipf("bash %q has no associative arrays: %v", info.Version, err)
	}
}

// TestCellMap checks that ${CELL[name]} holds the stdout of each earlier cell
// and that CELL is not an output of the cell.
func TestCellMap(t *testing.T) {
	t.Parallel()
	assocBash(t)

	rapid.Check(t, func(rt *rapid.T) {
		outputs := rapid.MapOfN(
			rapid.StringMatching(`[A-Za-z0-9 _.'\[\]-]{1,10}`),
			rapid.StringMatching(`[^\x00]{0,20}`), 0, 4,
		).Draw(rt, "outputs")

		body := `for k in "${!CELL[@]}"; do printf '%s\0%s\0' "$k" "${CELL[$k]}"; done`

		result, output := run(t, runner.Spec{Body: body, Cells: outputs, Assoc: true})
		if result.Exit != 0 {
			rt.Fatalf("exit %d: %s", result.Exit, output.text(runner.Stderr))
		}

		got := map[string]string{}
		fields := strings.Split(output.text(runner.Stdout), "\x00")

		for i := 0; i+1 < len(fields); i += 2 {
			got[fields[i]] = fields[i+1]
		}

		if !maps.Equal(got, outputs) {
			rt.Fatalf("CELL = %q, want %q", got, outputs)
		}

		if _, ok := result.Delta.Set[capture.Key{Kind: capture.Var, Name: runner.CellVar}]; ok {
			rt.Fatalf("CELL is an output: %v", result.Delta.Keys())
		}
	})
}

// TestPTYJobDoesNotBlockWait checks that a background job in its own process
// group, which keeps the terminal open, does not keep Wait from returning
// after the cell exits.
func TestPTYJobDoesNotBlockWait(t *testing.T) {
	t.Parallel()

	output := newSink()

	proc, err := runner.Start(t.Context(), runner.Spec{Dir: os.TempDir(), Name: "job", PTY: true, Body: "set -m; sleep 60 & echo started"}, output.out)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	done := make(chan runner.Result, 1)

	go func() { done <- proc.Wait() }()

	select {
	case <-done:
	case <-time.After(4 * runner.StopGrace):
		t.Fatalf("Wait blocked on a job that holds the terminal; output %q", output.text(runner.Terminal))
	}
}

// TestCancelPTYJob checks that cancelling a PTY cell returns even when the
// cell's foreground job ignores SIGTERM and SIGHUP.
func TestCancelPTYJob(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	output := newSink()

	proc, err := runner.Start(ctx, runner.Spec{Dir: os.TempDir(), Name: "job", PTY: true, Body: "set -m; trap '' TERM HUP; (trap '' TERM HUP; sleep 60) & echo started; wait"}, output.out)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	cancel()

	done := make(chan runner.Result, 1)

	go func() { done <- proc.Wait() }()

	select {
	case <-done:
	case <-time.After(4 * runner.StopGrace):
		t.Fatalf("cancelled PTY cell did not return; output %q", output.text(runner.Terminal))
	}
}

// TestCondGatesBody checks that the condition sees widgets, env and restored
// outputs, that the body runs exactly when the test succeeds, and that the
// test leaves no state behind.
func TestCondGatesBody(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		const role = "devops"

		roles := []string{role, "admin", ""}
		widget := rapid.SampledFrom(roles).Draw(rt, "widget")
		env := rapid.SampledFrom(roles).Draw(rt, "env")
		restored := rapid.SampledFrom(roles).Draw(rt, "restored")

		first, _ := run(t, runner.Spec{Name: "first", Body: "v_prev=" + strconv.Quote(restored)})
		cond := `v_probe=1; [[ $ROLE == devops && $v_env == devops && $v_prev == devops ]]`

		result, output := run(t, runner.Spec{
			Name:    "gated",
			Widgets: map[string]string{"ROLE": widget},
			Env:     []string{"v_env=" + env},
			Restore: first.Delta,
			Cond:    cond,
			Body:    `echo ran; v_out=1`,
		})

		visible := widget == role && env == role && restored == role
		if result.Hidden == visible {
			rt.Fatalf("hidden=%v for widget=%q env=%q restored=%q", result.Hidden, widget, env, restored)
		}

		ran := strings.TrimSpace(output.text(runner.Stdout)) == "ran"
		if ran != visible {
			rt.Fatalf("body ran=%v, visible=%v (stderr %q)", ran, visible, output.text(runner.Stderr))
		}

		for _, key := range result.Delta.Keys() {
			if key.Name == "v_probe" {
				rt.Fatalf("condition leaked %s", key.Name)
			}
		}
	})
}

// TestRequireGatesBody checks that a required name set by a widget, the
// environment or an earlier cell lets the body run, and that an unset one
// stops the run and is reported in Missing.
func TestRequireGatesBody(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		sources := []string{"widget", "env", "restored", "empty", "unset"}
		source := rapid.SampledFrom(sources).Draw(rt, "source")
		value := rapid.StringMatching(`[a-z]{0,4}`).Draw(rt, "value")

		spec := runner.Spec{Name: "gated", Require: []string{"v_need"}, Body: "echo ran; v_out=1"}

		switch source {
		case "widget":
			spec.Widgets = map[string]string{"v_need": value}
		case "env":
			spec.Env = []string{"v_need=" + value}
		case "restored":
			first, _ := run(t, runner.Spec{Name: "earlier", Body: "v_need=" + strconv.Quote(value)})
			spec.Restore = first.Delta
		case "empty":
			first, _ := run(t, runner.Spec{Name: "earlier", Body: "v_need=()"})
			spec.Restore = first.Delta
		}

		result, output := run(t, spec)

		set := source != "unset"
		if ran := strings.TrimSpace(output.text(runner.Stdout)) == "ran"; ran != set {
			rt.Fatalf("source %s: body ran=%v (stderr %q)", source, ran, output.text(runner.Stderr))
		}

		if missing := slices.Contains(result.Missing, "v_need"); missing == set {
			rt.Fatalf("source %s: missing %v", source, result.Missing)
		}

		if !set && len(result.Delta.Keys()) > 0 {
			rt.Fatalf("waiting run changed %v", result.Delta.Keys())
		}
	})
}

// TestExpandSeesEarlierState checks that Spec.Expand sees widgets, setup
// and restored variables, leaves no state behind, and skips words that fail.
func TestExpandSeesEarlierState(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		value := rapid.StringMatching(`[a-z ,]{0,8}`).Draw(rt, "value")

		prior, _ := run(t, runner.Spec{Name: "prior", Body: "v_rest=" + strconv.Quote(value)})
		spec := runner.Spec{
			Name:    "reader",
			Widgets: map[string]string{"v_wid": value},
			Setup:   "v_set=" + strconv.Quote(value) + "\n",
			Restore: prior.Delta,
			Expand:  []string{`"$v_wid"`, `$v_set`, `"${v_rest}"`, `"${v_assign:=x}"`, `"${v_fail?}"`},
			Body:    `echo "${v_assign-none}"`,
		}

		result, output := run(t, spec)

		for _, word := range spec.Expand[:3] {
			if got, ok := result.Expanded[word]; !ok || got != value {
				rt.Fatalf("%s expanded to %q (%v), want %q", word, got, ok, value)
			}
		}

		if _, ok := result.Expanded[`"${v_fail?}"`]; ok {
			rt.Fatal("a failed expansion has a value")
		}

		if got := strings.TrimSpace(output.text(runner.Stdout)); got != "none" {
			rt.Fatalf("expansion leaked state: body printed %q", got)
		}
	})
}

// TestCheckReportsStatus checks that Spec.Check runs instead of the body,
// sees the widget value and reports its exit status and output.
func TestCheckReportsStatus(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		value := rapid.StringMatching(`[a-z]{1,6}`).Draw(rt, "value")
		ok := rapid.Bool().Draw(rt, "ok")

		want := value
		if !ok {
			want = value + "x"
		}

		spec := runner.Spec{
			Name:    "check",
			Widgets: map[string]string{"v_in": value},
			Check:   `[[ $v_in == ` + want + ` ]] || { echo "bad $v_in"; false; }`,
			Body:    "echo body",
		}

		result, output := run(t, spec)

		if result.Check == nil || (result.Check.Exit == 0) != ok {
			rt.Fatalf("check %+v, want ok=%v", result.Check, ok)
		}

		if !ok && strings.TrimSpace(result.Check.Output) != "bad "+value {
			rt.Fatalf("check output %q", result.Check.Output)
		}

		if output.text(runner.Stdout) != "" {
			rt.Fatalf("body ran: %q", output.text(runner.Stdout))
		}
	})
}

// TestArgsReachEveryPart checks that the setup cell, the condition, a widget
// expression and the body all see the script arguments, byte for byte.
func TestArgsReachEveryPart(t *testing.T) {
	t.Parallel()

	args := []string{"two words", "-x", "", "$HOME `id` \"q\" 'q'", "line\nbreak", "ż"}
	spec := runner.Spec{
		Args:   args,
		Setup:  `FROM_SETUP=$4`,
		Cond:   `[[ $# -eq ` + strconv.Itoa(len(args)) + ` && $2 == -x ]]`,
		Expand: []string{`"$1"`},
		Body:   "printf '%s\\0' \"$@\"\nprintf '%s' \"$FROM_SETUP\"\n",
	}

	result, out := run(t, spec)

	if want := strings.Join(args, "\x00") + "\x00" + args[3]; result.Hidden || out.text(runner.Stdout) != want {
		t.Fatalf("hidden %v, stdout %q, want %q", result.Hidden, out.text(runner.Stdout), want)
	}

	if got := result.Expanded[spec.Expand[0]]; got != args[0] {
		t.Fatalf("widget expression got %q, want %q", got, args[0])
	}
}
