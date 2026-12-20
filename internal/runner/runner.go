// Package runner runs one cell in a fresh bash process.
//
// The driver script exports the widget values, sources the setup cell,
// restores the outputs of the earlier cells, checks the condition, snapshots the state, sources
// the cell body and snapshots the state again on exit. The difference of the
// two snapshots is the output of the cell.
package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/exlee/sherry/internal/capture"
	"github.com/exlee/sherry/internal/words"
)

// Stream names an output stream.
type Stream string

// Streams.
const (
	Stdout Stream = "stdout"
	Stderr Stream = "stderr"
	// Terminal is the merged output of a PTY cell.
	Terminal Stream = "pty"
)

// Environment variables that the driver script sets.
const (
	EnvBin  = "SHERRY_BIN"
	EnvDir  = "SHERRY_DIR"
	EnvCell = "SHERRY_CELL"
	EnvFile = "SHERRY_FILE"
)

// StopGrace is how long a cancelled cell gets between SIGTERM and SIGKILL.
const StopGrace = 2 * time.Second

// Size is a terminal size.
type Size struct {
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// PTY size before the browser reports one.
const (
	DefaultCols = 100
	DefaultRows = 30
)

// File modes of the run directory.
const (
	dirMode  = 0o700
	fileMode = 0o600
)

// readBuffer is the size of one PTY read.
const readBuffer = 32 * 1024

// Spec describes one run.
type Spec struct {
	Bash string
	// Dir is the working directory, normally the directory of the notebook.
	Dir string
	// File is the notebook path, exported as SHERRY_FILE.
	File string
	// Bin is the sherry executable that the `sherry` function calls.
	Bin string
	// Env is the base environment.
	Env []string
	// Args are the positional parameters $1, $2 and so on.
	Args []string
	// Widgets are exported before the setup cell runs.
	Widgets map[string]string
	// Setup is the body of the setup cell. It runs before every cell.
	Setup string
	// Restore carries the outputs of the earlier cells.
	Restore capture.Delta
	// Last is the stdout of the previous cell. The cell body sees it as $_.
	Last string
	// Cells maps the names of the earlier cells to their stdout. The cell
	// body sees it as the associative array CELL when Assoc is set.
	Cells map[string]string
	// Assoc is set when the bash has associative arrays (bash 4 and later).
	Assoc bool
	// Name labels the cell in bash error messages.
	Name string
	Body string
	// Cond is a bash condition that runs after the restore, in a subshell. When it
	// fails, the body does not run and the result is Hidden. Empty means the
	// cell always runs.
	Cond string
	// Require names the variables that must be set before the condition and
	// the body run. When one is unset, nothing runs and the result lists the
	// unset names in Missing.
	Require []string
	// Expand lists shell words, such as "$OPTIONS", that the run expands
	// after the restore and before the require check, each in a subshell.
	// Result.Expanded maps every word that expanded without error to its
	// value.
	Expand []string
	// Check is bash code that runs instead of the condition and the body,
	// in a subshell. Result.Check holds its exit status and output.
	Check string
	PTY   bool
	Size  Size
}

// Check is the outcome of Spec.Check.
type Check struct {
	Exit   int
	Output string
}

// Result is the outcome of a run.
type Result struct {
	Exit int
	// Hidden is set when Cond failed. The body did not run.
	Hidden bool
	// Missing lists the names of Spec.Require that were unset. The
	// condition and the body did not run.
	Missing []string
	// Expanded maps the words of Spec.Expand to their values.
	Expanded map[string]string
	// Check is set when Spec.Check ran.
	Check *Check
	// Delta is the change that the cell body made to the shell state.
	Delta capture.Delta
	// CaptureErr is set when the state could not be read back, for example
	// after `exec` replaced the shell.
	CaptureErr error
}

// Output receives the output of a run. Calls can come from several
// goroutines; the receiver serializes them.
type Output func(stream Stream, data []byte)

// Proc is a running cell.
type Proc struct {
	cmd  *exec.Cmd
	dir  string
	ptmx *os.File
	// expand is Spec.Expand.
	expand []string
	reads  sync.WaitGroup
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// Start launches the cell described by spec.
func Start(ctx context.Context, spec Spec, out Output) (*Proc, error) {
	dir, err := os.MkdirTemp("", "sherry-run-")
	if err != nil {
		return nil, fmt.Errorf("run dir: %w", err)
	}

	name := unsafeName.ReplaceAllString(spec.Name, "_")
	if name == "" {
		name = "cell"
	}

	files, err := writeFiles(dir, name, spec)
	if err != nil {
		_ = os.RemoveAll(dir)

		return nil, err
	}

	bash := spec.Bash
	if bash == "" {
		bash = "bash"
	}

	//nolint:gosec // Running the user's notebook cell is the purpose of the tool.
	cmd := exec.CommandContext(ctx, bash, append([]string{"--noprofile", "--norc", files.driver}, spec.Args...)...)
	cmd.Dir = spec.Dir
	cmd.Env = append(slices.Clone(spec.Env),
		EnvBin+"="+spec.Bin, EnvDir+"="+dir, EnvCell+"="+spec.Name, EnvFile+"="+spec.File)
	cmd.WaitDelay = StopGrace
	cmd.Cancel = func() error {
		return signalGroup(cmd, syscall.SIGTERM)
	}

	proc := &Proc{cmd: cmd, dir: dir, expand: slices.Clone(spec.Expand)}

	if spec.PTY {
		err = proc.startPTY(spec.Size, out)
	} else {
		err = proc.startPipes(out)
	}

	if err != nil {
		_ = os.RemoveAll(dir)

		return nil, err
	}

	return proc, nil
}

type runFiles struct {
	driver string
}

func writeFiles(dir, name string, spec Spec) (runFiles, error) {
	prelude, err := widgetScript(spec.Widgets)
	if err != nil {
		return runFiles{}, err
	}

	expand, err := expandScript(spec.Expand)
	if err != nil {
		return runFiles{}, err
	}

	cells := ""

	if spec.Assoc {
		cells, err = CellScript(spec.Cells)
		if err != nil {
			return runFiles{}, err
		}
	}

	bodyDir := filepath.Join(dir, "cells")
	if err := os.Mkdir(bodyDir, dirMode); err != nil {
		return runFiles{}, fmt.Errorf("run dir: %w", err)
	}

	paths := map[string]string{
		filepath.Join(dir, "widgets.sh"):   prelude,
		filepath.Join(dir, "restore.sh"):   spec.Restore.Script(),
		filepath.Join(dir, "cellmap.sh"):   cells,
		filepath.Join(dir, "last"):         spec.Last,
		filepath.Join(dir, "cond.sh"):      spec.Cond,
		filepath.Join(dir, requireFile):    requireList(spec.Require),
		filepath.Join(dir, expandFile):     expand,
		filepath.Join(dir, checkFile):      spec.Check,
		filepath.Join(bodyDir, "setup.sh"): spec.Setup,
		filepath.Join(bodyDir, name+".sh"): cellScript(spec.Body),
		filepath.Join(dir, "driver.sh"):    driverScript(name),
	}

	for path, content := range paths {
		if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
			return runFiles{}, fmt.Errorf("write %s: %w", filepath.Base(path), err)
		}
	}

	return runFiles{driver: filepath.Join(dir, "driver.sh")}, nil
}

// ErrNotWord is returned when an expansion is not exactly one shell word.
var ErrNotWord = errors.New("expansion is not one shell word")

// Files of the expansions and the check in the run directory.
const (
	expandFile    = "expand.sh"
	expandedFile  = "expanded."
	checkFile     = "check.sh"
	checkOutFile  = "check.out"
	checkExitFile = "check.exit"
)

// expandScript expands every word in its own subshell into the file
// expanded.N. A word that fails to expand writes no file.
func expandScript(list []string) (string, error) {
	var b strings.Builder

	for index, word := range list {
		list, err := words.SplitRaw(word)
		if err != nil {
			return "", fmt.Errorf("expand %q: %w", word, err)
		}

		if len(list) != 1 {
			return "", fmt.Errorf("expand %q: %w", word, ErrNotWord)
		}

		fmt.Fprintf(&b, "( __sherry_x=%s && printf %%s \"$__sherry_x\" > \"$%s/%s%d\" ) </dev/null\n",
			word, EnvDir, expandedFile, index)
	}

	return b.String(), nil
}

func widgetScript(values map[string]string) (string, error) {
	var b strings.Builder

	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !words.IsIdent(name) {
			continue
		}

		quoted, err := words.Quote(values[name])
		if err != nil {
			return "", fmt.Errorf("widget %s: %w", name, err)
		}

		fmt.Fprintf(&b, "export %s=%s\n", name, quoted)
	}

	return b.String(), nil
}

// CellVar is the associative array that holds the stdout of earlier cells.
const CellVar = "CELL"

// CellScript declares CellVar with the stdout of every cell in outputs.
func CellScript(outputs map[string]string) (string, error) {
	var b strings.Builder

	fmt.Fprintf(&b, "declare -A %s=(", CellVar)

	for _, name := range slices.Sorted(maps.Keys(outputs)) {
		value, err := words.Quote(outputs[name])
		if err != nil {
			return "", fmt.Errorf("cell %s output: %w", name, err)
		}

		fmt.Fprintf(&b, "[%s]=%s ", singleQuote(name), value)
	}

	b.WriteString(")\n")

	return b.String(), nil
}

// singleQuote always quotes s, so that a "]" in an array key stays in the key.
func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// AssocMajor is the first bash major version with associative arrays.
const AssocMajor = 4

// BashInfo describes the bash that runs the cells.
type BashInfo struct {
	Version string `json:"version"`
	// Assoc is true when the bash has associative arrays.
	Assoc bool `json:"assoc"`
}

// ParseBashVersion reads $BASH_VERSION, for example "5.2.37(1)-release".
func ParseBashVersion(version string) BashInfo {
	majorText, _, _ := strings.Cut(version, ".")
	major, err := strconv.Atoi(majorText)

	return BashInfo{Version: version, Assoc: err == nil && major >= AssocMajor}
}

// DetectBash asks bash for its version.
func DetectBash(ctx context.Context, bash string) (BashInfo, error) {
	if bash == "" {
		bash = "bash"
	}

	out, err := exec.CommandContext(ctx, bash, "--noprofile", "--norc", "-c", `printf %s "$BASH_VERSION"`).Output()
	if err != nil {
		return BashInfo{}, fmt.Errorf("bash version: %w", err)
	}

	return ParseBashVersion(string(out)), nil
}

// hiddenFile is the file in the run directory that marks a failed condition.
const hiddenFile = "hidden"

// requireFile lists the required names, one per line. missingFile lists the
// ones that were unset.
const (
	requireFile = "require"
	missingFile = "missing"
)

// requireList writes the names that are identifiers, one per line.
func requireList(names []string) string {
	var b strings.Builder

	for _, name := range names {
		if words.IsIdent(name) {
			b.WriteString(name + "\n")
		}
	}

	return b.String()
}

// driverScript is the script that bash runs. The cell body is sourced so
// that `return` ends the cell and errors name the cell file. The `:` line
// right before the body sets $_ to the stdout of the previous cell.
func driverScript(name string) string {
	return capture.SnapshotFunc() + `
sherry() { "$` + EnvBin + `" "$@"; }
export -f sherry
source "$` + EnvDir + `/widgets.sh"
source "$` + EnvDir + `/cells/setup.sh"
source "$` + EnvDir + `/restore.sh"
source "$` + EnvDir + `/cellmap.sh"
source "$` + EnvDir + `/` + expandFile + `"
if [ -s "$` + EnvDir + `/` + checkFile + `" ]; then
  ( source "$` + EnvDir + `/` + checkFile + `" ) </dev/null > "$` + EnvDir + `/` + checkOutFile + `" 2>&1
  printf %s "$?" > "$` + EnvDir + `/` + checkExitFile + `"
  exit 0
fi
while read -r __sherry_name; do
  declare -p "$__sherry_name" >/dev/null 2>&1 || printf '%s\n' "$__sherry_name" >> "$` + EnvDir + `/` + missingFile + `"
done < "$` + EnvDir + `/` + requireFile + `"
unset __sherry_name
if [ -s "$` + EnvDir + `/` + missingFile + `" ]; then exit 0; fi
if [ -s "$` + EnvDir + `/cond.sh" ] && ! ( source "$` + EnvDir + `/cond.sh" ) </dev/null >/dev/null 2>&1; then
  : > "$` + EnvDir + `/` + hiddenFile + `"
  exit 0
fi
__sherry_snap "$` + EnvDir + `/before"
trap '__sherry_rc=$?; __sherry_snap "$` + EnvDir + `/after"; exit $__sherry_rc' EXIT
source "$` + EnvDir + `/cells/` + name + `.sh"
` + cellFunc + ` "$@"
`
}

// cellFunc is the function that holds the cell body. A cell runs as a
// function call, as in the script that sherry saves, so declare and local
// make function-local variables in both.
const cellFunc = "__sherry_cell"

// cellScript wraps body in cellFunc. The `:` line sets $_ to the stdout of
// the previous cell and keeps an empty body valid.
func cellScript(body string) string {
	return cellFunc + "() {\n: \"$(< \"$" + EnvDir + "/last\")\"\n" + body + "\n}\n"
}

// Write sends input to a PTY cell. Pipe cells have no input.
func (p *Proc) Write(data []byte) error {
	if p.ptmx == nil {
		return nil
	}

	if _, err := p.ptmx.Write(data); err != nil {
		return fmt.Errorf("pty write: %w", err)
	}

	return nil
}

// Resize changes the terminal size of a PTY cell.
func (p *Proc) Resize(size Size) error {
	if p.ptmx == nil || size.Cols == 0 || size.Rows == 0 {
		return nil
	}

	if err := pty.Setsize(p.ptmx, &pty.Winsize{Cols: size.Cols, Rows: size.Rows}); err != nil {
		return fmt.Errorf("pty resize: %w", err)
	}

	return nil
}

// Wait waits for the cell to exit and reads its outputs.
func (p *Proc) Wait() Result {
	defer func() { _ = os.RemoveAll(p.dir) }()

	err := p.cmd.Wait()

	// Children that outlive the shell would keep the PTY open.
	_ = signalGroup(p.cmd, syscall.SIGKILL)

	if p.ptmx != nil {
		p.reads.Wait()
		_ = p.ptmx.Close()
	}

	result := Result{Exit: exitCode(err), Expanded: p.expanded()}

	if check, ok := p.check(); ok {
		result.Check = &check
		result.Delta = capture.Delta{Set: map[capture.Key]string{}}

		return result
	}

	if missing, err := os.ReadFile(filepath.Join(p.dir, missingFile)); err == nil && len(missing) > 0 {
		result.Missing = strings.Fields(string(missing))
		result.Delta = capture.Delta{Set: map[capture.Key]string{}}

		return result
	}

	if _, err := os.Stat(filepath.Join(p.dir, hiddenFile)); err == nil {
		result.Hidden = true
		result.Delta = capture.Delta{Set: map[capture.Key]string{}}

		return result
	}

	before, beforeErr := readSnapshot(filepath.Join(p.dir, "before"))
	after, afterErr := readSnapshot(filepath.Join(p.dir, "after"))

	if err := errors.Join(beforeErr, afterErr); err != nil {
		result.CaptureErr = err
		result.Delta = capture.Delta{Set: map[capture.Key]string{}}

		return result
	}

	result.Delta = capture.Diff(before, after)

	return result
}

// Kill ends the cell and its process group at once.
func (p *Proc) Kill() {
	_ = signalGroup(p.cmd, syscall.SIGKILL)

	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

func (p *Proc) expanded() map[string]string {
	values := map[string]string{}

	for index, word := range p.expand {
		data, err := os.ReadFile(filepath.Join(p.dir, expandedFile+strconv.Itoa(index)))
		if err == nil {
			values[word] = string(data)
		}
	}

	return values
}

func (p *Proc) check() (Check, bool) {
	exit, err := os.ReadFile(filepath.Join(p.dir, checkExitFile))
	if err != nil {
		return Check{}, false
	}

	code, err := strconv.Atoi(strings.TrimSpace(string(exit)))
	if err != nil {
		code = -1
	}

	// A check without output may leave no file; the output is then empty.
	out, _ := os.ReadFile(filepath.Join(p.dir, checkOutFile))

	return Check{Exit: code, Output: string(out)}, true
}

func (p *Proc) startPipes(out Output) error {
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p.cmd.Stdin = nil
	p.cmd.Stdout = writer{stream: Stdout, out: out}
	p.cmd.Stderr = writer{stream: Stderr, out: out}

	if err := p.cmd.Start(); err != nil {
		return fmt.Errorf("start bash: %w", err)
	}

	return nil
}

func (p *Proc) startPTY(size Size, out Output) error {
	if size.Cols == 0 || size.Rows == 0 {
		size = Size{Cols: DefaultCols, Rows: DefaultRows}
	}

	p.cmd.Env = append(p.cmd.Env, "TERM=xterm-256color")

	winsize := &pty.Winsize{Cols: size.Cols, Rows: size.Rows}

	ptmx, err := pty.StartWithAttrs(p.cmd, winsize, &syscall.SysProcAttr{Setsid: true, Setctty: true})
	if err != nil {
		return fmt.Errorf("start pty: %w", err)
	}

	p.ptmx = ptmx
	p.reads.Go(func() {
		buf := make([]byte, readBuffer)

		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				out(Terminal, slices.Clone(buf[:n]))
			}

			if err != nil {
				return
			}
		}
	})

	return nil
}

func readSnapshot(path string) (capture.Snapshot, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The path is a file in the run directory that sherry made.
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}

	snap, err := capture.ParseSnapshot(data)
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}

	return snap, nil
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}

	return -1
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd.Process == nil {
		return nil
	}

	if err := syscall.Kill(-cmd.Process.Pid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("signal cell: %w", err)
	}

	return nil
}

type writer struct {
	stream Stream
	out    Output
}

func (w writer) Write(p []byte) (int, error) {
	w.out(w.stream, slices.Clone(p))

	return len(p), nil
}

var _ io.Writer = writer{}
