//go:build integration

package kernel_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/shellast"
)

const reactiveNotebook = `#!/usr/bin/env bash
# %% setup:
greet() { echo "hi $1"; }
# %% cell: source
# @slider N min=0 max=10 default=1
DOUBLE=$(( N * 2 ))
# %% cell: consumer
greet "$DOUBLE"
# %% cell: independent
echo alone
`

type recorder struct {
	events chan kernel.Event
}

func (r recorder) emit(event kernel.Event) {
	r.events <- event
}

// waitIdle reads events until every cell in want finished, and counts the
// runs per cell.
func (r recorder) waitIdle(t *testing.T, want ...string) map[string]int {
	t.Helper()

	runs := map[string]int{}
	pending := map[string]bool{}

	for _, id := range want {
		pending[id] = true
	}

	for len(pending) > 0 {
		select {
		case event := <-r.events:
			if event.Type != kernel.EventStatus {
				continue
			}

			switch event.Status {
			case kernel.StatusRunning:
				runs[event.Cell]++
			case kernel.StatusDone, kernel.StatusFailed, kernel.StatusHidden, kernel.StatusWaiting:
				delete(pending, event.Cell)
			default:
			}
		case <-t.Context().Done():
			t.Fatalf("cells %v never finished", pending)
		}
	}

	return runs
}

func open(t *testing.T) (*kernel.Kernel, recorder) {
	t.Helper()

	return openSource(t, reactiveNotebook)
}

func openSource(t *testing.T, src string) (*kernel.Kernel, recorder) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "nb.sh")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := recorder{events: make(chan kernel.Event, 1024)}
	k := kernel.New(kernel.Config{Path: path, Env: []string{"PATH=" + os.Getenv("PATH")}, Emit: rec.emit}, src)

	t.Cleanup(func() { k.Close() })

	return k, rec
}

func ids(snap kernel.Snapshot) map[string]string {
	out := map[string]string{}
	for _, cell := range snap.Cells {
		out[cell.Header.Name] = cell.ID
	}

	return out
}

func logText(snap kernel.Snapshot, id string) string {
	var b strings.Builder

	for _, cell := range snap.Cells {
		if cell.ID != id {
			continue
		}

		for _, entry := range cell.Log {
			b.Write(entry.Data)
		}
	}

	return b.String()
}

// TestWidgetChangeCascades checks the reactive chain: the widget reruns its
// reader, the changed output reruns the consumer, the independent cell stays.
func TestWidgetChangeCascades(t *testing.T) {
	t.Parallel()

	k, rec := open(t)
	cell := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cell["source"], cell["consumer"], cell["independent"])

	if got := logText(k.Snapshot(), cell["consumer"]); !strings.Contains(got, "hi 2") {
		t.Fatalf("consumer printed %q", got)
	}

	if err := k.SetWidget("N", "4"); err != nil {
		t.Fatal(err)
	}

	runs := rec.waitIdle(t, cell["source"], cell["consumer"])

	if runs[cell["independent"]] != 0 || runs[cell["source"]] != 1 || runs[cell["consumer"]] != 1 {
		t.Fatalf("runs %v", runs)
	}

	if got := logText(k.Snapshot(), cell["consumer"]); !strings.Contains(got, "hi 8") {
		t.Fatalf("consumer printed %q after change", got)
	}
}

// TestSaveKeepsOutputs checks that saving edited cells writes the file and
// keeps the outputs of cells with known IDs.
func TestSaveKeepsOutputs(t *testing.T) {
	t.Parallel()

	k, rec := open(t)
	snap := k.Snapshot()
	cell := ids(snap)

	if err := k.Run(cell["source"], runner.Size{}); err != nil {
		t.Fatal(err)
	}

	rec.waitIdle(t, cell["source"])

	inputs := make([]kernel.CellInput, 0, len(snap.Cells))
	for _, view := range snap.Cells {
		inputs = append(inputs, kernel.CellInput{ID: view.ID, Marker: view.Marker, Body: view.Body})
	}

	inputs = append(inputs, kernel.CellInput{Marker: "# %% cell: extra\n", Body: "echo extra\n"})

	if err := k.Save("tab", snap.Rev, inputs); err != nil {
		t.Fatal(err)
	}

	saved, err := os.ReadFile(k.Snapshot().File)
	if err != nil {
		t.Fatal(err)
	}

	loaded := notebook.Load(string(saved))
	if len(loaded) != len(inputs) {
		t.Fatalf("saved %q loads %d cells, want %d", saved, len(loaded), len(inputs))
	}

	for i, input := range inputs {
		got, _ := notebook.ParseMarker(loaded[i].Marker)
		want, _ := notebook.ParseMarker(input.Marker)

		if got.Name != want.Name || got.Kind != want.Kind || got.Cond != want.Cond || notebook.Canonical(loaded[i].Body) != notebook.Canonical(input.Body) {
			t.Fatalf("cell %d loads as %+v, want %+v", i, loaded[i], input)
		}
	}

	for _, view := range k.Snapshot().Cells {
		if view.ID == cell["source"] && len(view.Outputs) == 0 {
			t.Fatalf("source lost outputs after save")
		}
	}
}

const lastOutputNotebook = `#!/usr/bin/env bash
# %% cell: producer
# @slider N min=0 max=10 default=1
echo "n=$N"
# %% setup:
true
# %% cell: reader
echo "got $_"
`

// TestLastOutput checks that $_ holds the stdout of the previous cell and
// that the reader reruns when that stdout changes.
func TestLastOutput(t *testing.T) {
	t.Parallel()

	k, rec := openSource(t, lastOutputNotebook)
	cell := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cell["producer"], cell["reader"])

	producer := strings.TrimRight(logText(k.Snapshot(), cell["producer"]), "\n")
	if got := logText(k.Snapshot(), cell["reader"]); !strings.Contains(got, producer) {
		t.Fatalf("reader printed %q, producer printed %q", got, producer)
	}

	if err := k.SetWidget("N", "4"); err != nil {
		t.Fatal(err)
	}

	runs := rec.waitIdle(t, cell["producer"], cell["reader"])
	if runs[cell["reader"]] != 1 {
		t.Fatalf("runs %v", runs)
	}

	producer = strings.TrimRight(logText(k.Snapshot(), cell["producer"]), "\n")
	if got := logText(k.Snapshot(), cell["reader"]); !strings.Contains(got, producer) {
		t.Fatalf("reader printed %q after change, producer printed %q", got, producer)
	}
}

const cellMapNotebook = `#!/usr/bin/env bash
# %% cell: producer
# @slider N min=0 max=10 default=1
echo "n=$N"
# %% cell: middle
echo middle
# %% cell: reader
echo "got ${CELL[producer]}"
`

// TestCellMapReader checks that ${CELL[name]} holds the stdout of a named
// earlier cell and that the reader reruns when that stdout changes.
func TestCellMapReader(t *testing.T) {
	t.Parallel()

	shell, err := runner.DetectBash(t.Context(), "")
	if err != nil || !shell.Assoc {
		t.Skipf("bash %q has no associative arrays: %v", shell.Version, err)
	}

	path := filepath.Join(t.TempDir(), "nb.sh")
	rec := recorder{events: make(chan kernel.Event, 1024)}
	k := kernel.New(kernel.Config{Path: path, Shell: shell, Env: []string{"PATH=" + os.Getenv("PATH")}, Emit: rec.emit}, cellMapNotebook)

	t.Cleanup(func() { k.Close() })

	cell := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cell["producer"], cell["middle"], cell["reader"])

	check := func() {
		t.Helper()

		producer := strings.TrimRight(logText(k.Snapshot(), cell["producer"]), "\n")
		if got := logText(k.Snapshot(), cell["reader"]); !strings.Contains(got, producer) {
			t.Fatalf("reader printed %q, producer printed %q", got, producer)
		}
	}

	check()

	if err := k.SetWidget("N", "4"); err != nil {
		t.Fatal(err)
	}

	runs := rec.waitIdle(t, cell["producer"], cell["reader"])
	if runs[cell["reader"]] != 1 || runs[cell["middle"]] != 0 {
		t.Fatalf("runs %v", runs)
	}

	check()
}

const audienceNotebook = `# %% cell: role
# @option ROLE options=devops,vendor default=devops
# %% cell: ops tags=devops if [[ $ROLE == devops ]]
OPS=1
echo ops
# %% cell: after
echo "ops=${OPS:-none}"
# %% pty: shell tags=vendor if [[ $ROLE == vendor ]]
bash
`

// waitStatus reads events until cell id has status in the snapshot.
func (r recorder) waitStatus(t *testing.T, k *kernel.Kernel, id string, want kernel.Status) {
	t.Helper()

	for status(k.Snapshot(), id) != want {
		select {
		case <-r.events:
		case <-t.Context().Done():
			t.Fatalf("cell %s never reached %s", id, want)
		}
	}
}

func status(snap kernel.Snapshot, id string) kernel.Status {
	for _, cell := range snap.Cells {
		if cell.ID == id {
			return cell.Status
		}
	}

	return ""
}

// TestCondFollowsWidget checks that a widget change hides and shows cells,
// that a hidden cell passes no outputs on, and that PTY cells get probed.
func TestCondFollowsWidget(t *testing.T) {
	t.Parallel()

	k, rec := openSource(t, audienceNotebook)
	cell := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cell["ops"], cell["after"])

	snap := k.Snapshot()
	if status(snap, cell["ops"]) != kernel.StatusDone || !strings.Contains(logText(snap, cell["after"]), "ops=1") {
		t.Fatalf("visible run: ops %s, after %q", status(snap, cell["ops"]), logText(snap, cell["after"]))
	}

	rec.waitStatus(t, k, cell["shell"], kernel.StatusHidden)

	if err := k.SetWidget("ROLE", "vendor"); err != nil {
		t.Fatal(err)
	}

	rec.waitIdle(t, cell["ops"], cell["after"])
	rec.waitStatus(t, k, cell["shell"], kernel.StatusIdle)

	snap = k.Snapshot()
	if status(snap, cell["ops"]) != kernel.StatusHidden || logText(snap, cell["ops"]) != "" {
		t.Fatalf("ops %s with log %q, want hidden and empty", status(snap, cell["ops"]), logText(snap, cell["ops"]))
	}

	if got := logText(snap, cell["after"]); !strings.Contains(got, "ops=none") {
		t.Fatalf("after printed %q, want no OPS from the hidden cell", got)
	}
}

const waitingNotebook = `# %% cell: ask
# @text QUERY
GREETING="hello $QUERY"
# %% cell: show
echo "$GREETING"
# %% cell: free
echo free
`

func statusOf(snap kernel.Snapshot, id string) kernel.CellView {
	for _, cell := range snap.Cells {
		if cell.ID == id {
			return cell
		}
	}

	return kernel.CellView{}
}

// TestUnsetWidgetWaits checks that a widget without a default leaves its
// reader waiting, that the reader's dependents wait too, that independent
// cells run, and that setting the widget runs the waiting chain.
func TestUnsetWidgetWaits(t *testing.T) {
	t.Parallel()

	k, rec := openSource(t, waitingNotebook)
	cells := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cells["ask"], cells["show"], cells["free"])

	snap := k.Snapshot()
	for _, name := range []string{"ask", "show"} {
		if view := statusOf(snap, cells[name]); view.Status != kernel.StatusWaiting || len(view.Missing) != 1 {
			t.Fatalf("%s: status %s, missing %v", name, view.Status, view.Missing)
		}
	}

	if view := statusOf(snap, cells["free"]); view.Status != kernel.StatusDone {
		t.Fatalf("free: status %s", view.Status)
	}

	if err := k.SetWidget("QUERY", "world"); err != nil {
		t.Fatal(err)
	}

	rec.waitIdle(t, cells["ask"], cells["show"])

	snap = k.Snapshot()
	if view := statusOf(snap, cells["show"]); view.Status != kernel.StatusDone || len(view.Missing) != 0 {
		t.Fatalf("show after set: status %s, missing %v", view.Status, view.Missing)
	}

	if got := strings.TrimSpace(logText(snap, cells["show"])); !strings.HasSuffix(got, "world") {
		t.Fatalf("show printed %q", got)
	}
}

const unsetCondNotebook = `# %% cell: gated if [[ $NEVER_SET == yes ]]
echo gated
`

// TestUnsetCondHides checks that a condition on a variable that no cell sets
// fails and hides the cell, rather than leaving the cell waiting.
func TestUnsetCondHides(t *testing.T) {
	t.Parallel()

	k, rec := openSource(t, unsetCondNotebook)
	cells := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cells["gated"])

	if view := statusOf(k.Snapshot(), cells["gated"]); view.Status != kernel.StatusHidden || len(view.Missing) != 0 {
		t.Fatalf("gated: status %s, missing %v, want hidden", view.Status, view.Missing)
	}
}

const exprNotebook = `# %% cell: list
OPTS="$FIRST,beta"
# %% cell: pick
# @option PICK options="$OPTS" default="${OPTS%%,*}" validate='[[ $PICK != beta ]] || { echo "no beta"; false; }'
echo "picked $PICK"
# %% cell: label
# @text NOTE label="for $PICK" placeholder="note"
echo "note ${NOTE:-}"
`

// widgetOf returns the widget name of the snapshot.
func widgetOf(snap kernel.Snapshot, name string) notebook.Widget {
	for _, cell := range snap.Cells {
		for _, widget := range cell.Widgets {
			if widget.Name == name {
				return widget
			}
		}
	}

	return notebook.Widget{}
}

// TestWidgetExprsFollowCells checks that widget attributes expand from an
// earlier cell, that the widget gets its expanded default, that a change
// in the earlier cell updates the options and the readers, and that
// validate rejects a value with its output as the message.
func TestWidgetExprsFollowCells(t *testing.T) {
	t.Parallel()

	k, rec := openSource(t, strings.ReplaceAll(exprNotebook, "$FIRST", "alpha"))
	cells := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cells["list"], cells["pick"], cells["label"])

	for !strings.Contains(logText(k.Snapshot(), cells["pick"]), "picked alpha") {
		rec.waitIdle(t, cells["pick"])
	}

	snap := k.Snapshot()
	if pick := widgetOf(snap, "PICK"); pick.Pending || !slices.Equal(pick.Options(), []string{"alpha", "beta"}) {
		t.Fatalf("PICK widget %+v", pick)
	}

	for widgetOf(k.Snapshot(), "NOTE").Attrs[notebook.AttrLabel] != "for alpha" {
		rec.waitIdle(t, cells["label"])
	}

	if err := k.SetWidget("PICK", "beta"); err != nil {
		t.Fatal(err)
	}

	for k.Snapshot().Invalid["PICK"] == "" {
		select {
		case <-rec.events:
		case <-t.Context().Done():
			t.Fatal("validate never rejected beta")
		}
	}

	if snap := k.Snapshot(); snap.Invalid["PICK"] != "no beta" || snap.Values["PICK"] != "alpha" {
		t.Fatalf("after rejected value: invalid %q, value %q", snap.Invalid["PICK"], snap.Values["PICK"])
	}

	body := strings.ReplaceAll(exprNotebook, "$FIRST", "gamma")
	inputs := make([]kernel.CellInput, 0, len(snap.Cells))

	for _, raw := range notebook.Load(body) {
		header, _ := notebook.ParseMarker(raw.Marker)
		inputs = append(inputs, kernel.CellInput{ID: cells[header.Name], Marker: raw.Marker, Body: raw.Body})
	}

	if err := k.Save("tab", snap.Rev, inputs); err != nil {
		t.Fatal(err)
	}

	if err := k.Run(cells["list"], runner.Size{}); err != nil {
		t.Fatal(err)
	}

	for !strings.Contains(logText(k.Snapshot(), cells["pick"]), "picked gamma") {
		rec.waitIdle(t, cells["pick"])
	}

	if pick := widgetOf(k.Snapshot(), "PICK"); !slices.Equal(pick.Options(), []string{"gamma", "beta"}) {
		t.Fatalf("PICK options after change %v", pick.Options())
	}
}

// TestSaveWritesRunOutputs checks that the cellend marker of a cell that ran
// lists the outputs of the run, also those the analysis cannot see, and
// that a cell that did not run lists the outputs from the analysis.
func TestSaveWritesRunOutputs(t *testing.T) {
	t.Parallel()

	k, rec := openSource(t, "# %% cell hidden:\neval 'SECRET=1'\n\n# %% cell plain:\nPLAIN=1\n")
	snap := k.Snapshot()
	cell := ids(snap)

	if err := k.Run(cell["hidden"], runner.Size{}); err != nil {
		t.Fatal(err)
	}

	rec.waitIdle(t, cell["hidden"])

	inputs := make([]kernel.CellInput, 0, len(snap.Cells))
	for _, view := range snap.Cells {
		inputs = append(inputs, kernel.CellInput{ID: view.ID, Marker: view.Marker, Body: view.Body})
	}

	if err := k.Save("tab", snap.Rev, inputs); err != nil {
		t.Fatal(err)
	}

	saved, err := os.ReadFile(k.Snapshot().File)
	if err != nil {
		t.Fatal(err)
	}

	ends := map[string][]string{}

	name := ""

	for _, raw := range notebook.Parse(string(saved)) {
		if end, ok := notebook.ParseEnd(raw.Marker); ok {
			ends[name] = end.Outputs
		} else if header, err := notebook.ParseMarker(raw.Marker); err == nil {
			name = header.Name
		}
	}

	if !slices.Contains(ends["hidden"], "SECRET") {
		t.Fatalf("hidden outputs %q, want the run outputs\n%s", ends["hidden"], saved)
	}

	if want := notebook.Outputs(shellast.Analyze("PLAIN=1\n")); !slices.Equal(ends["plain"], want) {
		t.Fatalf("plain outputs %q, want %q", ends["plain"], want)
	}
}

const taggedReaderNotebook = `#!/usr/bin/env bash
# %% cell: producer tags=test
echo made
# %% cell: reader tags=devops
echo "got ${CELL[producer]}"
`

// TestRunAllHidesUnselectedTags checks that RunAll hides the cells without a
// selected tag, and that a reader of a hidden cell waits for its CELL entry
// instead of reading an empty value.
func TestRunAllHidesUnselectedTags(t *testing.T) {
	t.Parallel()

	shell, err := runner.DetectBash(t.Context(), "")
	if err != nil || !shell.Assoc {
		t.Skipf("bash %q has no associative arrays: %v", shell.Version, err)
	}

	path := filepath.Join(t.TempDir(), "nb.sh")
	rec := recorder{events: make(chan kernel.Event, 1024)}
	k := kernel.New(kernel.Config{Path: path, Shell: shell, Env: []string{"PATH=" + os.Getenv("PATH")}, Emit: rec.emit}, taggedReaderNotebook)

	t.Cleanup(func() { k.Close() })

	cell := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cell["producer"], cell["reader"])

	k.RunAll([]string{"devops"})
	rec.waitIdle(t, cell["producer"], cell["reader"])

	snap := k.Snapshot()
	if view := statusOf(snap, cell["producer"]); view.Status != kernel.StatusHidden {
		t.Fatalf("producer: status %s, want hidden", view.Status)
	}

	view := statusOf(snap, cell["reader"])
	if view.Status != kernel.StatusWaiting || len(view.Missing) != 1 || !strings.Contains(view.Missing[0], "producer") {
		t.Fatalf("reader: status %s, missing %v, want waiting for producer", view.Status, view.Missing)
	}

	k.RunAll(nil)
	rec.waitIdle(t, cell["producer"], cell["reader"])

	producer := strings.TrimRight(logText(k.Snapshot(), cell["producer"]), "\n")
	if got := logText(k.Snapshot(), cell["reader"]); producer == "" || !strings.Contains(got, producer) {
		t.Fatalf("reader printed %q, producer printed %q", got, producer)
	}
}

// TestSetTagsHidesWithoutRunning checks that a new tag selection hides the
// cells that it leaves out without running any cell, and that a cell that the
// selection brings back is stale until it runs.
func TestSetTagsHidesWithoutRunning(t *testing.T) {
	t.Parallel()

	shell, err := runner.DetectBash(t.Context(), "")
	if err != nil || !shell.Assoc {
		t.Skipf("bash %q has no associative arrays: %v", shell.Version, err)
	}

	path := filepath.Join(t.TempDir(), "nb.sh")
	rec := recorder{events: make(chan kernel.Event, 1024)}
	k := kernel.New(kernel.Config{Path: path, Shell: shell, Env: []string{"PATH=" + os.Getenv("PATH")}, Emit: rec.emit}, taggedReaderNotebook)

	t.Cleanup(func() { k.Close() })

	cell := ids(k.Snapshot())

	k.RunAll(nil)
	rec.waitIdle(t, cell["producer"], cell["reader"])

	k.SetTags([]string{"devops"})

	if runs := rec.waitIdle(t, cell["producer"], cell["reader"]); runs[cell["producer"]] != 0 || runs[cell["reader"]] != 0 {
		t.Fatalf("runs %v, want none", runs)
	}

	snap := k.Snapshot()
	if view := statusOf(snap, cell["producer"]); view.Status != kernel.StatusHidden {
		t.Fatalf("producer: status %s, want hidden", view.Status)
	}

	if view := statusOf(snap, cell["reader"]); view.Status != kernel.StatusWaiting {
		t.Fatalf("reader: status %s, want waiting", view.Status)
	}

	k.SetTags(nil)

	if view := statusOf(k.Snapshot(), cell["producer"]); view.Status != kernel.StatusStale {
		t.Fatalf("producer after clear: status %s, want stale", view.Status)
	}
}
