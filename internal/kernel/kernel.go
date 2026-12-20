// Package kernel holds the state of an open notebook: cells, widget values,
// cell outputs and runs. It decides which cells rerun when a widget or an
// upstream output changes.
package kernel

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/exlee/sherry/internal/capture"
	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/shellast"
	"github.com/exlee/sherry/internal/uiproto"
)

// Status is the run state of a cell.
type Status string

// Cell statuses.
const (
	StatusIdle      Status = "idle"
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusDone      Status = "done"
	StatusFailed    Status = "failed"
	StatusStale     Status = "stale"
	StatusCancelled Status = "cancelled"
	// StatusHidden marks a cell whose condition failed. Its body did not run
	// and it has no outputs.
	StatusHidden Status = "hidden"
	// StatusWaiting marks a cell with a required input that is unset, such
	// as a widget without a default. Its body did not run and it has no
	// outputs. Setting the input reruns it.
	StatusWaiting Status = "waiting"
)

// EventType names a kernel event.
type EventType string

// Event types.
const (
	EventNotebook EventType = "notebook"
	EventStatus   EventType = "status"
	EventOutput   EventType = "output"
	EventClear    EventType = "clear"
	EventValues   EventType = "values"
	EventError    EventType = "error"
	// EventWidgets carries the widgets of a cell after their expressions
	// expanded.
	EventWidgets EventType = "widgets"
)

// newFileMode is the mode of a notebook file that Save creates.
const newFileMode = 0o644

// DefaultLogLimit is the number of output bytes kept per cell for replay.
const DefaultLogLimit = 512 * 1024

// Kernel errors.
var (
	ErrNoCell   = errors.New("no such cell")
	ErrNoWidget = errors.New("no such widget")
	// ErrStale is returned for a save that was made before a change by someone
	// else. The EventNotebook of that change carries the newer notebook.
	ErrStale = errors.New("the notebook changed since the save was made")
	// ErrLink is returned for a save through a symbolic link without a target.
	ErrLink = errors.New("the link has no target")
)

// Process is a started cell run.
type Process interface {
	Write(data []byte) error
	Resize(size runner.Size) error
	Wait() runner.Result
	// Kill ends the run and everything it started, without a grace period.
	Kill()
}

// DefaultCloseGrace is how long Close waits for cancelled runs before it
// kills them, and again before it gives up.
const DefaultCloseGrace = runner.StopGrace + time.Second

// StartFunc starts a cell run.
type StartFunc func(ctx context.Context, spec runner.Spec, out runner.Output) (Process, error)

// StartBash starts a cell with the bash runner.
//
//nolint:ireturn // StartBash adapts runner.Start to StartFunc.
func StartBash(ctx context.Context, spec runner.Spec, out runner.Output) (Process, error) {
	proc, err := runner.Start(ctx, spec, out)
	if err != nil {
		return nil, fmt.Errorf("start cell: %w", err)
	}

	return proc, nil
}

// Config configures a kernel.
type Config struct {
	// Path is the notebook file. Save writes to it.
	Path string
	Bash string
	// Shell is the detected version of Bash. Without associative arrays the
	// cells get no CELL array.
	Shell runner.BashInfo
	// Bin is the sherry executable for the `sherry` function in cells.
	Bin string
	Env []string
	// Args are the positional parameters of the notebook: $1, $2 and so on.
	Args []string
	// Start starts runs; StartBash when nil.
	Start StartFunc
	// Emit receives every event. It must not block.
	Emit     func(Event)
	LogLimit int
	// CloseGrace bounds Close; DefaultCloseGrace when zero.
	CloseGrace time.Duration
}

// Event is one message from the kernel to the browser.
type Event struct {
	Type     EventType         `json:"type"`
	Cell     string            `json:"cell,omitempty"`
	Stream   runner.Stream     `json:"stream,omitempty"`
	Data     []byte            `json:"data,omitempty"`
	Element  *uiproto.Element  `json:"element,omitempty"`
	Status   Status            `json:"status,omitempty"`
	Exit     *int              `json:"exit,omitempty"`
	Outputs  []OutputVar       `json:"outputs,omitempty"`
	Missing  []string          `json:"missing,omitempty"`
	Notebook *Snapshot         `json:"notebook,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
	// Invalid maps widget names to the message of a rejected value.
	Invalid      map[string]string      `json:"invalid,omitempty"`
	Widgets      []notebook.Widget      `json:"widgets,omitempty"`
	WidgetErrors []notebook.WidgetError `json:"widgetErrors,omitempty"`
	Error        string                 `json:"error,omitempty"`
}

// OutputVar is one variable or function that a cell run changed.
type OutputVar struct {
	Name     string `json:"name"`
	Func     bool   `json:"func,omitempty"`
	Exported bool   `json:"exported,omitempty"`
	Unset    bool   `json:"unset,omitempty"`
	Decl     string `json:"decl,omitempty"`
}

// LogEntry is one piece of recorded cell output.
type LogEntry struct {
	Stream  runner.Stream    `json:"stream"`
	Data    []byte           `json:"data,omitempty"`
	Element *uiproto.Element `json:"element,omitempty"`
}

// CellView is the browser view of one cell.
type CellView struct {
	ID           string                 `json:"id"`
	Marker       string                 `json:"marker"`
	Body         string                 `json:"body"`
	Header       notebook.Header        `json:"header"`
	Tags         []string               `json:"tags"`
	HeaderError  string                 `json:"headerError,omitempty"`
	Widgets      []notebook.Widget      `json:"widgets"`
	WidgetErrors []notebook.WidgetError `json:"widgetErrors,omitempty"`
	Analysis     shellast.Analysis      `json:"analysis"`
	Status       Status                 `json:"status"`
	Exit         *int                   `json:"exit,omitempty"`
	Outputs      []OutputVar            `json:"outputs"`
	// Missing lists the unset required inputs of a waiting cell.
	Missing []string   `json:"missing,omitempty"`
	Log     []LogEntry `json:"log"`
}

// Snapshot is the full browser view of the notebook.
type Snapshot struct {
	File    string            `json:"file"`
	Cells   []CellView        `json:"cells"`
	Values  map[string]string `json:"values"`
	Invalid map[string]string `json:"invalid,omitempty"`
	Bash    runner.BashInfo   `json:"bash"`
	// Rev counts the changes of the cells. Author is the client that made
	// the last one, or empty for the file.
	Rev    int    `json:"rev"`
	Author string `json:"author,omitempty"`
}

// CellInput is one cell sent by the browser on save. An empty or unknown ID
// makes a new cell.
type CellInput struct {
	ID     string `json:"id"`
	Marker string `json:"marker"`
	Body   string `json:"body"`
}

type activeRun struct {
	cancel context.CancelFunc
	// expand is Spec.Expand of the run.
	expand    []string
	proc      Process
	cancelled bool
	requeue   bool
}

type cell struct {
	view     CellView
	delta    capture.Delta
	hasDelta bool
	// stdout is the stdout of the last finished run, which the next cell
	// reads as $_.
	stdout   string
	logBytes int
	run      *activeRun
	// decl are the widgets as declared; view.Widgets are the resolved ones.
	decl     []notebook.Widget
	declErrs []notebook.WidgetError
	// expanded maps the widget expressions to their values from the last
	// run.
	expanded map[string]string
	// exprs is the analysis of the widget expressions; its inputs rerun the
	// cell.
	exprs shellast.Analysis
	// cond is the analysis of the condition; its inputs rerun the cell.
	cond shellast.Analysis
	// hidden is set while the last condition failed or the cell waits for
	// an input.
	hidden bool
	// probes counts the visibility probes of a PTY cell; only the latest
	// one applies.
	probes int
}

func (c *cell) kind() notebook.Kind { return c.view.Header.Kind }

// name is the header name of the cell, or its ID when the header has none.
func (c *cell) name() string {
	if c.view.Header.Name != "" {
		return c.view.Header.Name
	}

	return c.view.ID
}

// required lists the inputs of the body that must be set before the cell
// runs. The condition reads an unset variable as empty, fails and hides the
// cell. $_ and CELL are always provided by sherry.
func (c *cell) required() []string {
	names := slices.Clone(c.view.Analysis.Required)

	return slices.DeleteFunc(names, func(name string) bool { return name == LastKey.Name || name == CellKey.Name })
}

func (c *cell) runnable() bool {
	return c.view.HeaderError == "" && c.view.Analysis.Err == "" && c.view.Analysis.Statements > 0
}

// exprList returns the widget expressions of the cell, sorted and unique.
func (c *cell) exprList() []string {
	var list []string
	for _, widget := range c.decl {
		list = append(list, widget.ExprList()...)
	}

	slices.Sort(list)

	return slices.Compact(list)
}

// resolve fills the widget view from the declarations and the expanded
// expressions. It reports whether the view changed.
func (c *cell) resolve() bool {
	widgets := make([]notebook.Widget, 0, len(c.decl))
	errs := slices.Clone(c.declErrs)

	for _, widget := range c.decl {
		resolved, err := widget.Resolve(c.expanded)
		if err != nil {
			errs = append(errs, notebook.WidgetError{Line: widget.Line, Err: err.Error()})
		}

		widgets = append(widgets, resolved)
	}

	changed := !reflect.DeepEqual(widgets, c.view.Widgets) || !reflect.DeepEqual(errs, c.view.WidgetErrors)
	c.view.Widgets, c.view.WidgetErrors = widgets, errs

	return changed
}

func (c *cell) setSource(marker, body string) {
	c.view.Marker = marker
	c.view.Body = body
	c.view.HeaderError = ""

	header, err := notebook.ParseMarker(marker)
	if err != nil {
		c.view.HeaderError = err.Error()
	}

	c.view.Header = header
	c.view.Tags = header.Tags()

	c.cond = shellast.Analysis{}
	if cond := header.Cond; cond != "" {
		c.cond = shellast.Analyze(cond)
		if c.cond.Err != "" && c.view.HeaderError == "" {
			c.view.HeaderError = notebook.CondKeyword + ": " + c.cond.Err
		}
	}

	c.decl, c.declErrs = notebook.ParseWidgets(body)
	c.exprs = shellast.Analyze(": " + strings.Join(c.exprList(), " "))
	c.resolve()
	c.view.Analysis = shellast.Analyze(body)
}

// Kernel is the state of one open notebook. Its methods are safe for
// concurrent use.
type Kernel struct {
	cfg    Config
	ctx    context.Context //nolint:containedctx // Lifetime of the kernel; every run derives from it.
	cancel context.CancelFunc
	wake   chan struct{}
	wg     sync.WaitGroup

	mu     sync.Mutex
	cells  []*cell
	values map[string]string
	queue  map[*cell]bool
	nextID int

	// tags are the tags that the last RunAll selected.
	tags []string

	// invalid maps widget names to the message of a rejected value.
	invalid map[string]string
	// checks counts the validate runs per widget; only the latest applies.
	checks map[string]int

	// disk is the file content that the kernel last read or wrote.
	disk string

	// rev counts the changes of the cells and author made the last one.
	// foreign is the last revision that author did not make.
	rev     int
	author  string
	foreign int
}

// New opens the notebook source src and starts the run worker.
func New(cfg Config, src string) *Kernel {
	if cfg.Start == nil {
		cfg.Start = StartBash
	}

	if cfg.Emit == nil {
		cfg.Emit = func(Event) {}
	}

	if cfg.LogLimit <= 0 {
		cfg.LogLimit = DefaultLogLimit
	}

	if cfg.CloseGrace <= 0 {
		cfg.CloseGrace = DefaultCloseGrace
	}

	ctx, cancel := context.WithCancel(context.Background())

	k := &Kernel{
		cfg:     cfg,
		ctx:     ctx,
		cancel:  cancel,
		wake:    make(chan struct{}, 1),
		values:  map[string]string{},
		queue:   map[*cell]bool{},
		invalid: map[string]string{},
		checks:  map[string]int{},
		disk:    src,
	}

	for _, raw := range notebook.Load(src) {
		k.cells = append(k.cells, k.newCell(CellInput{Marker: raw.Marker, Body: raw.Body}))
	}

	k.refreshValues()

	k.wg.Go(k.worker)

	return k
}

// Close stops all runs and the worker. Runs that ignore cancellation are
// killed after CloseGrace. Close returns false when runs are still not done
// after a second CloseGrace; it never blocks longer.
func (k *Kernel) Close() bool {
	k.cancel()

	done := make(chan struct{})

	go func() {
		k.wg.Wait()
		close(done)
	}()

	if waitFor(done, k.cfg.CloseGrace) {
		return true
	}

	k.mu.Lock()
	for _, c := range k.cells {
		if c.run != nil && c.run.proc != nil {
			c.run.proc.Kill()
		}
	}
	k.mu.Unlock()

	return waitFor(done, k.cfg.CloseGrace)
}

func waitFor(done <-chan struct{}, limit time.Duration) bool {
	timer := time.NewTimer(limit)
	defer timer.Stop()

	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// Snapshot returns the full view of the notebook.
func (k *Kernel) Snapshot() Snapshot {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.snapshot()
}

// SnapshotAnd returns the full view and calls fn before any later event is
// emitted. A subscriber registers in fn to get exactly the events after the
// snapshot.
func (k *Kernel) SnapshotAnd(fn func()) Snapshot {
	k.mu.Lock()
	defer k.mu.Unlock()

	snap := k.snapshot()

	fn()

	return snap
}

// Save replaces the cells and writes the notebook file. Cells keep their
// outputs when their ID is known. client names who saves and base is the last
// revision that client has seen. Save returns ErrStale and changes nothing
// when the file or another client changed the notebook after base.
func (k *Kernel) Save(client string, base int, inputs []CellInput) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	// Save writes a missing file again.
	if err := k.reload(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	newest := k.rev
	if client == k.author {
		newest = k.foreign
	}

	if base < newest {
		return ErrStale
	}

	raw := k.replace(client, inputs)

	// The outputs of the last run replace the outputs from the analysis.
	runs := map[int][]string{}

	for index, c := range k.cells {
		if !c.hasDelta {
			continue
		}

		keys := c.delta.Keys()
		names := make([]string, 0, len(keys))

		for _, key := range keys {
			names = append(names, key.Name)
		}

		slices.Sort(names)
		runs[index] = slices.Compact(names)
	}

	src, err := notebook.SaveOutputs(raw, runs)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}

	if err := writeAtomic(k.cfg.Path, src); err != nil {
		return err
	}

	k.disk = src

	return nil
}

// Reload reads the notebook file and applies it when it differs from the
// content the kernel last read or wrote. A cell keeps its outputs when its
// source is unchanged, or else when it stays at the same position. The file
// is read under the kernel lock, so a save in flight never reverts.
func (k *Kernel) Reload() error {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.reload()
}

// Watch calls Reload each time the modification time or the size of the
// notebook file changes, until ctx ends. It checks once per every. after is
// the clock, normally time.After.
func (k *Kernel) Watch(ctx context.Context, every time.Duration, after func(time.Duration) <-chan time.Time) {
	last := stampOf(k.cfg.Path)

	for {
		select {
		case <-ctx.Done():
			return
		case <-after(every):
		}

		now := stampOf(k.cfg.Path)
		if now == last || now == (stamp{}) {
			continue
		}

		last = now

		if err := k.Reload(); err != nil {
			k.cfg.Emit(Event{Type: EventError, Error: err.Error()})
		}
	}
}

// Run queues a cell. A PTY cell starts at once.
func (k *Kernel) Run(id string, size runner.Size) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	c, _, err := k.find(id)
	if err != nil {
		return err
	}

	if c.kind() == notebook.KindPTY {
		if c.run == nil {
			k.startPTY(c, size)
		}

		return nil
	}

	k.schedule(c)
	k.signal()

	return nil
}

// RunAll queues every runnable plain cell. tags are the selected tags: from
// now on a cell without a selected tag is hidden, as SHERRY_TAGS does in the
// saved script. No tags select every cell.
func (k *Kernel) RunAll(tags []string) {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.tags = slices.Clone(tags)

	for _, c := range k.cells {
		if c.kind() == notebook.KindCell && c.runnable() {
			k.schedule(c)
		}

		k.probe(c)
	}

	k.signal()
}

// SetTags changes the selected tags without a run. A cell that the new tags
// leave out is hidden: a queued run is dropped and a running one stops. A
// cell that the new tags bring back is stale until it runs.
func (k *Kernel) SetTags(tags []string) {
	k.mu.Lock()
	defer k.mu.Unlock()

	old := k.tags
	k.tags = slices.Clone(tags)

	for index, c := range k.cells {
		if c.kind() != notebook.KindCell {
			continue
		}

		was, now := notebook.Selected(c.view.Tags, old), notebook.Selected(c.view.Tags, k.tags)

		switch {
		case was && !now && c.run != nil:
			// The requeued run reaches skip, which hides the cell.
			c.run.cancelled = true
			c.run.requeue = true
			c.run.cancel()
		case was && !now:
			delete(k.queue, c)
			k.hide(c, index, StatusHidden, nil)
		case !was && now && c.run == nil && !k.queue[c]:
			k.setStatus(c, StatusStale)
		}
	}

	k.signal()
}

// Stop cancels a queued or running cell.
func (k *Kernel) Stop(id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	c, _, err := k.find(id)
	if err != nil {
		return err
	}

	if k.queue[c] {
		delete(k.queue, c)
		k.setStatus(c, StatusIdle)
	}

	if c.run != nil {
		c.run.cancelled = true
		c.run.requeue = false
		c.run.cancel()
	}

	return nil
}

// Input sends terminal input to a running PTY cell.
func (k *Kernel) Input(id string, data []byte) error {
	k.mu.Lock()
	c, _, err := k.find(id)

	var proc Process
	if err == nil && c.run != nil {
		proc = c.run.proc
	}
	k.mu.Unlock()

	if err != nil || proc == nil {
		return err
	}

	if err := proc.Write(data); err != nil {
		return fmt.Errorf("input: %w", err)
	}

	return nil
}

// Resize changes the terminal size of a running PTY cell.
func (k *Kernel) Resize(id string, size runner.Size) error {
	k.mu.Lock()
	c, _, err := k.find(id)

	var proc Process
	if err == nil && c.run != nil {
		proc = c.run.proc
	}
	k.mu.Unlock()

	if err != nil || proc == nil {
		return err
	}

	if err := proc.Resize(size); err != nil {
		return fmt.Errorf("resize: %w", err)
	}

	return nil
}

// SetWidget changes a widget value and reruns the cells that read it. A
// widget with validate= takes the value only after its check passes.
func (k *Kernel) SetWidget(name, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	widget, ok := k.widgets()[name]
	if !ok {
		return fmt.Errorf("%q: %w", name, ErrNoWidget)
	}

	value, err := widget.Normalize(value)
	if err != nil {
		return fmt.Errorf("widget: %w", err)
	}

	if code := widget.Attrs[notebook.AttrValidate]; code != "" {
		k.validate(name, value, code)

		return nil
	}

	k.setValue(name, value)

	return nil
}

// stamp identifies one version of a file. The zero stamp means no file.
type stamp struct {
	mod  int64
	size int64
}

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}

	return stamp{mod: info.ModTime().UnixNano(), size: info.Size()}
}

// reload is Reload for a caller that holds k.mu.
func (k *Kernel) reload() error {
	if k.cfg.Path == "" {
		return nil
	}

	data, err := os.ReadFile(k.cfg.Path)
	if err != nil {
		return fmt.Errorf("reload: %w", err)
	}

	src := string(data)
	if src == k.disk {
		return nil
	}

	k.disk = src
	k.replace("", k.match(notebook.Load(src)))

	return nil
}

// match gives each cell of the file the ID of a current cell: first one
// with the same source, then one with the same marker, then the one at the
// same position.
func (k *Kernel) match(raw []notebook.Cell) []CellInput {
	used := map[*cell]bool{}
	inputs := make([]CellInput, len(raw))

	for i, r := range raw {
		inputs[i] = CellInput{Marker: r.Marker, Body: r.Body}

		for _, c := range k.cells {
			if !used[c] && c.view.Marker == r.Marker && c.view.Body == r.Body {
				used[c] = true
				inputs[i].ID = c.view.ID

				break
			}
		}
	}

	for i := range inputs {
		if inputs[i].ID != "" {
			continue
		}

		for _, c := range k.cells {
			if !used[c] && c.view.Marker == inputs[i].Marker {
				used[c] = true
				inputs[i].ID = c.view.ID

				break
			}
		}
	}

	for i := range inputs {
		if inputs[i].ID == "" && i < len(k.cells) && !used[k.cells[i]] {
			used[k.cells[i]] = true
			inputs[i].ID = k.cells[i].view.ID
		}
	}

	return inputs
}

// replace sets the cells from inputs as a change by author, emits the new
// view and returns the cells as file cells. The caller holds k.mu.
func (k *Kernel) replace(author string, inputs []CellInput) []notebook.Cell {
	if author != k.author {
		k.author, k.foreign = author, k.rev
	}

	k.rev++

	known := map[string]*cell{}
	for _, c := range k.cells {
		known[c.view.ID] = c
	}

	cells := make([]*cell, 0, len(inputs))
	raw := make([]notebook.Cell, 0, len(inputs))

	for _, input := range inputs {
		c, ok := known[input.ID]
		if ok {
			delete(known, input.ID)
			c.setSource(input.Marker, input.Body)
		} else {
			c = k.newCell(input)
		}

		cells = append(cells, c)
		raw = append(raw, notebook.Cell{Marker: input.Marker, Body: input.Body})
	}

	for _, gone := range known {
		delete(k.queue, gone)

		if gone.run != nil {
			gone.run.cancelled = true
			gone.run.cancel()
		}
	}

	k.cells = cells
	k.refreshValues()

	snap := k.snapshot()
	k.cfg.Emit(Event{Type: EventNotebook, Notebook: &snap})

	return raw
}

// setValue stores a checked widget value and reruns its readers.
func (k *Kernel) setValue(name, value string) {
	_, wasInvalid := k.invalid[name]
	delete(k.invalid, name)

	if k.values[name] == value {
		if wasInvalid {
			k.emitValues()
		}

		return
	}

	k.values[name] = value
	k.emitValues()

	key := capture.Key{Kind: capture.Var, Name: name}
	k.propagate(-1, []capture.Key{key}, k.setupReads(key))
	k.signal()
}

func (k *Kernel) emitValues() {
	k.cfg.Emit(Event{Type: EventValues, Values: k.copyValues(), Invalid: maps.Clone(k.invalid)})
}

// validate runs the validate code of widget name with value, in the
// environment of the cell that declares the widget. Only the latest check
// of a widget applies.
func (k *Kernel) validate(name, value, code string) {
	owner := k.cells[0]

	for _, c := range k.cells {
		if slices.ContainsFunc(c.view.Widgets, func(w notebook.Widget) bool { return w.Name == name }) {
			owner = c

			break
		}
	}

	spec := k.spec(owner, runner.Size{})
	spec.PTY, spec.Body, spec.Cond, spec.Require, spec.Expand = false, "", "", nil, nil
	spec.Check = code
	spec.Widgets[name] = value

	k.checks[name]++
	seq := k.checks[name]

	k.wg.Go(func() {
		check := runner.Check{Exit: -1}

		proc, err := k.cfg.Start(k.ctx, spec, func(runner.Stream, []byte) {})
		if err == nil {
			if result := proc.Wait(); result.Check != nil {
				check = *result.Check
			}
		} else {
			check.Output = err.Error()
		}

		k.mu.Lock()
		defer k.mu.Unlock()

		if k.checks[name] != seq || k.ctx.Err() != nil {
			return
		}

		if check.Exit == 0 {
			k.setValue(name, value)

			return
		}

		message := strings.TrimSpace(check.Output)
		if message == "" {
			message = "invalid value (exit " + strconv.Itoa(check.Exit) + ")"
		}

		k.invalid[name] = message
		k.emitValues()
	})
}

// applyExpanded stores the expanded widget expressions of a run of c. When
// the widgets change, the values are checked again and the readers of the
// changed values rerun.
func (k *Kernel) applyExpanded(c *cell, list []string, expanded map[string]string) {
	if len(list) == 0 {
		return
	}

	c.expanded = map[string]string{}
	for _, word := range list {
		if value, ok := expanded[word]; ok {
			c.expanded[word] = value
		}
	}

	if !c.resolve() {
		return
	}

	k.cfg.Emit(Event{Type: EventWidgets, Cell: c.view.ID, Widgets: c.view.Widgets, WidgetErrors: c.view.WidgetErrors})

	old := k.values
	k.refreshValues()

	var changed []capture.Key

	setup := false

	for _, name := range slices.Sorted(maps.Keys(k.widgets())) {
		before, had := old[name]
		after, has := k.values[name]

		if had != has || before != after {
			key := capture.Key{Kind: capture.Var, Name: name}
			changed = append(changed, key)
			setup = setup || k.setupReads(key)
		}
	}

	if len(changed) == 0 {
		return
	}

	k.emitValues()
	k.propagate(-1, changed, setup)
	k.signal()
}

// newCell makes a cell. The browser picks IDs for the cells it adds, so it
// can match them without waiting for the server; other cells get "cN".
func (k *Kernel) newCell(input CellInput) *cell {
	id := input.ID

	if id == "" || slices.ContainsFunc(k.cells, func(c *cell) bool { return c.view.ID == id }) {
		k.nextID++
		id = "c" + strconv.Itoa(k.nextID)
	}

	c := &cell{view: CellView{ID: id, Status: StatusIdle, Outputs: []OutputVar{}, Log: []LogEntry{}}}
	c.setSource(input.Marker, input.Body)

	return c
}

func (k *Kernel) snapshot() Snapshot {
	snap := Snapshot{
		File: k.cfg.Path, Values: k.copyValues(), Invalid: maps.Clone(k.invalid), Bash: k.cfg.Shell,
		Rev: k.rev, Author: k.author,
	}

	for _, c := range k.cells {
		view := c.view
		view.Log = slices.Clone(c.view.Log)
		snap.Cells = append(snap.Cells, view)
	}

	return snap
}

func (k *Kernel) copyValues() map[string]string {
	return maps.Clone(k.values)
}

// widgets returns the first declaration of every widget name, in file order.
func (k *Kernel) widgets() map[string]notebook.Widget {
	widgets := map[string]notebook.Widget{}

	for _, c := range k.cells {
		for _, widget := range c.view.Widgets {
			if _, ok := widgets[widget.Name]; !ok {
				widgets[widget.Name] = widget
			}
		}
	}

	return widgets
}

// refreshValues keeps every widget value that is still valid and resets the
// others to their defaults. A widget without a default has no value until
// SetWidget.
func (k *Kernel) refreshValues() {
	values := map[string]string{}

	for name, widget := range k.widgets() {
		if old, ok := k.values[name]; ok && widget.Pending {
			values[name] = old

			continue
		}

		if widget.HasDefault() {
			values[name] = widget.Default()
		}

		if old, ok := k.values[name]; ok {
			if value, err := widget.Normalize(old); err == nil {
				values[name] = value
			}
		}
	}

	k.values = values
}

func (k *Kernel) find(id string) (*cell, int, error) {
	for index, c := range k.cells {
		if c.view.ID == id {
			return c, index, nil
		}
	}

	return nil, -1, fmt.Errorf("%q: %w", id, ErrNoCell)
}

func (k *Kernel) nodes() []Node {
	nodes := make([]Node, len(k.cells))

	for index, c := range k.cells {
		if c.kind() == notebook.KindSetup {
			continue
		}

		nodes[index] = Node{
			Inputs: slices.Concat(c.view.Analysis.Inputs, c.cond.Inputs, c.exprs.Inputs),
			Calls:  slices.Concat(c.view.Analysis.Calls, c.cond.Calls, c.exprs.Calls),
			Auto:   c.kind() == notebook.KindCell && c.runnable(),
		}
	}

	return nodes
}

func (k *Kernel) setStatus(c *cell, status Status) {
	c.view.Status = status
	if status != StatusWaiting {
		c.view.Missing = nil
	}

	k.cfg.Emit(Event{
		Type: EventStatus, Cell: c.view.ID, Status: status,
		Exit: c.view.Exit, Outputs: c.view.Outputs, Missing: c.view.Missing,
	})
}

// schedule queues a cell, or restarts it when it is running.
func (k *Kernel) schedule(c *cell) {
	if c.run != nil {
		c.run.cancelled = true
		c.run.requeue = true
		c.run.cancel()

		return
	}

	k.queue[c] = true
	k.setStatus(c, StatusQueued)
}

func (k *Kernel) signal() {
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

// setupReads reports whether a setup cell reads key. Setup runs before
// every cell, so such a change affects every cell.
func (k *Kernel) setupReads(key capture.Key) bool {
	for _, c := range k.cells {
		if c.kind() == notebook.KindSetup && (Node{Inputs: c.view.Analysis.Inputs, Calls: c.view.Analysis.Calls}).Reads(key) {
			return true
		}
	}

	return false
}

func (k *Kernel) propagate(from int, changed []capture.Key, everything bool) {
	nodes := k.nodes()

	rerun, stale := Affected(nodes, from, changed)

	if everything {
		rerun, stale = nil, nil

		for index, node := range nodes {
			switch {
			case node.Auto:
				rerun = append(rerun, index)
			case k.cells[index].kind() == notebook.KindPTY:
				stale = append(stale, index)
			}
		}
	}

	for _, index := range rerun {
		k.schedule(k.cells[index])
	}

	for _, index := range stale {
		if c := k.cells[index]; c.run == nil {
			k.setStatus(c, StatusStale)
			k.probe(c)
		}
	}
}

// hide drops the outputs of c after a failed condition or a missing input,
// so later cells run as if c were not in the notebook. status is
// StatusHidden or StatusWaiting.
func (k *Kernel) hide(c *cell, index int, status Status, missing []string) {
	var changed []capture.Key
	if c.hasDelta {
		changed = c.delta.Keys()
	}

	wasHidden := c.hidden
	c.hidden = true
	c.delta = capture.Delta{Set: map[capture.Key]string{}}
	c.hasDelta = false
	c.view.Exit = nil
	c.view.Outputs = []OutputVar{}
	c.view.Missing = missing

	k.setStatus(c, status)

	if len(changed) > 0 {
		k.propagate(index, changed, false)
	}

	if c.stdout != "" || !wasHidden {
		c.stdout = ""

		k.propagateLast(index)

		if k.cfg.Shell.Assoc {
			k.propagate(index, []capture.Key{CellKey}, false)
		}
	}
}

// withheld hides c when its run stopped before the body: an input was
// unset or the condition failed.
func (k *Kernel) withheld(c *cell, index int, result runner.Result) bool {
	switch {
	case len(result.Missing) > 0:
		k.hide(c, index, StatusWaiting, result.Missing)
	case result.Hidden:
		k.hide(c, index, StatusHidden, nil)
	default:
		return false
	}

	return true
}

// probe checks the condition of an idle PTY cell, which never runs on its
// own, with an empty body.
func (k *Kernel) probe(c *cell) {
	if c.kind() != notebook.KindPTY || c.view.Header.Cond == "" || !c.runnable() || c.run != nil {
		return
	}

	c.probes++
	probe := c.probes
	spec := k.spec(c, runner.Size{})
	spec.PTY = false
	spec.Body = ""

	k.wg.Go(func() {
		proc, err := k.cfg.Start(k.ctx, spec, func(runner.Stream, []byte) {})
		if err != nil {
			return
		}

		result := proc.Wait()

		k.mu.Lock()
		defer k.mu.Unlock()

		_, index, err := k.find(c.view.ID)
		if err != nil || c.run != nil || c.probes != probe {
			return
		}

		k.applyExpanded(c, spec.Expand, result.Expanded)

		switch {
		case k.withheld(c, index, result):
		case c.hidden:
			c.hidden = false
			k.setStatus(c, StatusIdle)
		}
	})
}

func (k *Kernel) worker() {
	for {
		select {
		case <-k.ctx.Done():
			return
		case <-k.wake:
		}

		for k.runNext() {
		}
	}
}

// next returns the first queued cell in file order that is not running.
func (k *Kernel) next() *cell {
	for _, c := range k.cells {
		if k.queue[c] && c.run == nil {
			return c
		}
	}

	return nil
}

func (k *Kernel) runNext() bool {
	k.mu.Lock()

	c := k.next()
	if c == nil {
		k.mu.Unlock()

		return false
	}

	delete(k.queue, c)

	spec := k.spec(c, runner.Size{})
	if k.skip(c, spec) {
		k.mu.Unlock()

		return true
	}

	ctx, cancel := context.WithCancel(k.ctx)
	run := &activeRun{cancel: cancel, expand: spec.Expand}
	c.run = run

	k.clear(c)
	k.setStatus(c, StatusRunning)
	k.mu.Unlock()

	out, flush := k.output(c)

	proc, err := k.cfg.Start(ctx, spec, out)
	if err != nil {
		cancel()
		k.fail(c, err)

		return true
	}

	k.mu.Lock()
	run.proc = proc
	k.mu.Unlock()

	result := proc.Wait()

	flush()

	cancel()
	k.finish(c, run, result)

	return true
}

// skip hides c without a run when the selected tags leave c out, or when a
// CELL[name] that c reads has no entry in spec, for example because the
// tags hid that cell. It reports whether c was hidden.
func (k *Kernel) skip(c *cell, spec runner.Spec) bool {
	index := slices.Index(k.cells, c)

	if !notebook.Selected(c.view.Tags, k.tags) {
		k.hide(c, index, StatusHidden, nil)

		return true
	}

	if !k.cfg.Shell.Assoc {
		return false
	}

	var missing []string

	for _, name := range notebook.CellRefs(c.view.Body) {
		if _, ok := spec.Cells[name]; !ok && name != c.name() {
			missing = append(missing, CellKey.Name+"["+name+"]")
		}
	}

	if len(missing) == 0 {
		return false
	}

	k.hide(c, index, StatusWaiting, missing)

	return true
}

func (k *Kernel) startPTY(c *cell, size runner.Size) {
	ctx, cancel := context.WithCancel(k.ctx)
	spec := k.spec(c, size)
	run := &activeRun{cancel: cancel, expand: spec.Expand}
	c.run = run

	k.clear(c)
	k.setStatus(c, StatusRunning)

	out, flush := k.output(c)

	k.wg.Go(func() {
		proc, err := k.cfg.Start(ctx, spec, out)
		if err != nil {
			cancel()
			k.fail(c, err)

			return
		}

		k.mu.Lock()
		run.proc = proc
		k.mu.Unlock()

		result := proc.Wait()

		flush()
		cancel()
		k.finish(c, run, result)
	})
}

func (k *Kernel) fail(c *cell, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	c.run = nil
	c.view.Exit = nil
	k.cfg.Emit(Event{Type: EventError, Cell: c.view.ID, Error: err.Error()})
	k.setStatus(c, StatusFailed)
}

// spec builds the run of cell c: setup cells, widget values and the
// outputs of every earlier cell.
func (k *Kernel) spec(c *cell, size runner.Size) runner.Spec {
	spec := runner.Spec{
		Bash:    k.cfg.Bash,
		Dir:     filepath.Dir(k.cfg.Path),
		File:    k.cfg.Path,
		Bin:     k.cfg.Bin,
		Env:     k.cfg.Env,
		Args:    k.cfg.Args,
		Widgets: k.copyValues(),
		Name:    c.view.Header.Name,
		Body:    c.view.Body,
		Cond:    c.view.Header.Cond,
		Require: c.required(),
		Expand:  c.exprList(),
		PTY:     c.kind() == notebook.KindPTY,
		Size:    size,
		Restore: capture.Delta{Set: map[capture.Key]string{}},
		Cells:   map[string]string{},
		Assoc:   k.cfg.Shell.Assoc,
	}

	spec.Name = c.name()

	for _, other := range k.cells {
		if other == c {
			break
		}

		if other.kind() == notebook.KindSetup {
			continue
		}

		spec.Last = other.stdout

		if !other.hidden {
			spec.Cells[other.name()] = other.stdout
		}

		if other.hasDelta {
			spec.Restore = spec.Restore.Then(other.delta)
		}
	}

	if c.kind() != notebook.KindSetup {
		for _, other := range k.cells {
			if other.kind() == notebook.KindSetup && other.runnable() {
				spec.Setup += other.view.Body + "\n"
			}
		}
	}

	return spec
}

func (k *Kernel) clear(c *cell) {
	c.view.Log = []LogEntry{}
	c.logBytes = 0
	c.view.Exit = nil
	k.cfg.Emit(Event{Type: EventClear, Cell: c.view.ID})
}

// output returns the receiver for the output of one run of c, and the
// function that flushes an unfinished UI sequence after the run.
func (k *Kernel) output(c *cell) (runner.Output, func()) {
	var splitter uiproto.Splitter

	flush := func() {
		k.mu.Lock()
		defer k.mu.Unlock()

		for _, event := range splitter.Flush() {
			k.record(c, LogEntry{Stream: runner.Stdout, Data: event.Text})
		}
	}

	return func(stream runner.Stream, data []byte) {
		k.mu.Lock()
		defer k.mu.Unlock()

		if stream != runner.Stdout {
			k.record(c, LogEntry{Stream: stream, Data: data})

			return
		}

		for _, event := range splitter.Write(data) {
			k.record(c, LogEntry{Stream: stream, Data: event.Text, Element: event.Element})
		}
	}, flush
}

func (k *Kernel) record(c *cell, entry LogEntry) {
	c.view.Log = append(c.view.Log, entry)
	c.logBytes += len(entry.Data)

	for c.logBytes > k.cfg.LogLimit && len(c.view.Log) > 1 {
		c.logBytes -= len(c.view.Log[0].Data)
		c.view.Log = c.view.Log[1:]
	}

	k.cfg.Emit(Event{Type: EventOutput, Cell: c.view.ID, Stream: entry.Stream, Data: entry.Data, Element: entry.Element})
}

func (k *Kernel) finish(c *cell, run *activeRun, result runner.Result) {
	k.mu.Lock()
	defer k.mu.Unlock()

	defer k.signal()

	c.run = nil

	_, index, err := k.find(c.view.ID)
	if err != nil {
		return
	}

	if run.cancelled {
		if run.requeue {
			k.queue[c] = true
			k.setStatus(c, StatusQueued)
		} else {
			k.setStatus(c, StatusCancelled)
		}

		return
	}

	k.applyExpanded(c, run.expand, result.Expanded)

	if k.withheld(c, index, result) {
		return
	}

	c.hidden = false
	exit := result.Exit
	c.view.Exit = &exit

	if result.CaptureErr != nil {
		k.cfg.Emit(Event{Type: EventError, Cell: c.view.ID, Error: result.CaptureErr.Error()})
	}

	changed := result.Delta.Keys()
	if c.hasDelta {
		changed = c.delta.Changed(result.Delta)
	}

	if c.kind() != notebook.KindSetup && result.CaptureErr == nil {
		c.delta = result.Delta
		c.hasDelta = true
		c.view.Outputs = outputVars(result.Delta)
	}

	status := StatusDone
	if exit != 0 {
		status = StatusFailed
	}

	k.setStatus(c, status)

	if c.kind() != notebook.KindSetup && len(changed) > 0 {
		k.propagate(index, changed, false)
	}

	if stdout := stdoutText(c.view.Log); c.kind() != notebook.KindSetup && stdout != c.stdout {
		c.stdout = stdout

		k.propagateLast(index)

		if k.cfg.Shell.Assoc {
			k.propagate(index, []capture.Key{CellKey}, false)
		}
	}
}

// propagateLast reruns or marks stale the cell after index when it reads $_.
func (k *Kernel) propagateLast(index int) {
	next := index + 1
	for next < len(k.cells) && k.cells[next].kind() == notebook.KindSetup {
		next++
	}

	if next == len(k.cells) {
		return
	}

	rerun, stale := Affected(k.nodes()[:next+1], next-1, []capture.Key{LastKey})

	for _, i := range rerun {
		k.schedule(k.cells[i])
	}

	for _, i := range stale {
		if c := k.cells[i]; c.run == nil {
			k.setStatus(c, StatusStale)
		}
	}
}

func stdoutText(log []LogEntry) string {
	var b strings.Builder

	for _, entry := range log {
		if entry.Stream == runner.Stdout {
			b.Write(entry.Data)
		}
	}

	return b.String()
}

// linkTarget returns the file that path names. The rename in writeAtomic
// would replace a symbolic link with a regular file.
func linkTarget(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if err == nil {
		return target, nil
	}

	if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("save: %w: %w", ErrLink, err)
	}

	return path, nil
}

func writeAtomic(path, content string) error {
	if path == "" {
		return nil
	}

	path, err := linkTarget(path)
	if err != nil {
		return err
	}

	mode := os.FileMode(newFileMode)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}

	_, writeErr := tmp.WriteString(content)
	closeErr := tmp.Close()

	if err := errors.Join(writeErr, closeErr, os.Chmod(tmp.Name(), mode)); err != nil {
		_ = os.Remove(tmp.Name())

		return fmt.Errorf("save: %w", err)
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())

		return fmt.Errorf("save: %w", err)
	}

	return nil
}

func outputVars(delta capture.Delta) []OutputVar {
	keys := delta.Keys()
	vars := make([]OutputVar, 0, len(keys))

	for _, key := range keys {
		decl, set := delta.Set[key]
		vars = append(vars, OutputVar{
			Name:     key.Name,
			Func:     key.Kind == capture.Func,
			Exported: set && key.Kind == capture.Var && capture.Exported(decl),
			Unset:    !set,
			Decl:     decl,
		})
	}

	return vars
}
