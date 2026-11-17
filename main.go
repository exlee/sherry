// Command sherry edits bash scripts as reactive notebooks in the browser.
//
//	sherry edit FILE.sh     open FILE.sh in the browser editor
//	sherry play FILE.sh     open FILE.sh read-only, code hidden
//	sherry tutorial TOPIC   open a copy of a tutorial notebook
//	sherry ui KIND ARGS   show a UI element in the output of a cell
//	sherry render MODE    render standard input or the arguments as MODE
//	sherry themes         list the color themes
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"syscall"
	"time"

	"axk.sh/sherry/internal/kernel"
	"axk.sh/sherry/internal/runner"
	"axk.sh/sherry/internal/server"
	"axk.sh/sherry/internal/theme"
	"axk.sh/sherry/internal/tutorial"
	"axk.sh/sherry/internal/uiproto"
)

// emptyNotebook is the content of a notebook that `sherry edit` creates.
const emptyNotebook = "#!/usr/bin/env bash\n\n# %% cell: main\n"

const usage = `usage:
  sherry edit [flags] FILE.sh   open FILE.sh in the browser editor; a missing FILE is created empty
  sherry play [flags] FILE.sh   open FILE.sh read-only: code hidden, widgets and outputs shown
  sherry tutorial               list the tutorial topics
  sherry tutorial TOPIC [flags] [-out FILE]
                                open a copy of a tutorial notebook (in a temporary directory without -out)
  sherry ui form [action=get|post] target=URL [mode=tab|fetch] [submit=LABEL] [title=T] NAME=VALUE...
  sherry ui link URL [LABEL]
  sherry ui html [HTML]         HTML from the arguments or standard input
  sherry ui text_input [name=N] [label=L] [placeholder=P] [default=D]
                                print the variable name REF_<name or hash>; read the value with ${!NAME}
  sherry render MODE [TEXT...]  render standard input, or TEXT without input, as text, markdown, html, json or csv
  sherry themes                 list the color themes
  sherry version
`

// newFileMode is the mode of a notebook that `sherry edit` creates.
const newFileMode = 0o600

// ReadHeaderTimeout bounds the request headers of the editor.
const ReadHeaderTimeout = 10 * time.Second

// defaultAddr is the listen address when -addr is not given.
const defaultAddr = "127.0.0.1:0"

// ReuseWait is how long sherry waits at start for an open tab to reconnect
// before it opens a new one. It is longer than RECONNECT_MAX in web/src/main.ts.
const ReuseWait = 1500 * time.Millisecond

// ShutdownGrace bounds the HTTP shutdown.
const ShutdownGrace = 3 * time.Second

var errUsage = errors.New("bad usage")

var errStuck = errors.New("cells did not stop")

// AbandonGrace is how long sherry waits for a tab to come back after the
// last tab closed, so that a page reload does not stop it.
const AbandonGrace = 3 * time.Second

// abandonedMessage is printed when the last tab closed.
const abandonedMessage = "sherry: last tab closed; stopping"

// stoppingMessage is printed on the first Ctrl-C.
const stoppingMessage = "sherry: stopping; press Ctrl-C again to quit at once"

// goroutineDumpDetail selects the panic-style dump of every goroutine.
const goroutineDumpDetail = 2

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, errUsage) || errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprint(os.Stderr, usage)
		}

		if !errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprintln(os.Stderr, "sherry:", err)
		}

		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}

	switch args[0] {
	case "edit":
		return edit(args[1:], stdout, stderr)
	case "play":
		return play(args[1:], stdout, stderr)
	case "tutorial":
		return tutorialCommand(args[1:], stdout, stderr)
	case "render":
		return render(args[1:], stdin, stdout)
	case "ui":
		return ui(args[1:], stdin, stdout)
	case "themes":
		themes, errs := theme.Load(theme.UserDir())
		for _, t := range themes {
			_, _ = fmt.Fprintln(stdout, t.Name)
		}

		return errors.Join(errs...)
	case "version":
		_, _ = fmt.Fprintln(stdout, version())

		return nil
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage)

		return nil
	}

	return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}

	return "unknown"
}

func ui(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: ui needs an element kind", errUsage)
	}

	var body string

	if args[0] == string(uiproto.KindHTML) && len(args) == 1 {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return fmt.Errorf("read html: %w", err)
		}

		body = string(data)
	}

	element, err := uiproto.ParseArgs(args[0], args[1:], body)
	if err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}

	if socket := os.Getenv(uiproto.EnvSocket); socket != "" {
		value, err := uiproto.Send(context.Background(), socket, os.Getenv(uiproto.EnvRun), element)
		if err != nil {
			return fmt.Errorf("ui: %w", err)
		}

		return printValue(stdout, element, value)
	}

	// Outside the editor the variable has the same name; the user sets it.
	if element.Input() {
		return printValue(stdout, element, uiproto.VarName(element.InputID()))
	}

	encoded, err := uiproto.Encode(element)
	if err != nil {
		return fmt.Errorf("ui: %w", err)
	}

	if _, err := stdout.Write(encoded); err != nil {
		return fmt.Errorf("write ui element: %w", err)
	}

	return nil
}

// printValue prints the reply for an input element on its own line.
func printValue(stdout io.Writer, element uiproto.Element, value string) error {
	if !element.Input() {
		return nil
	}

	if _, err := fmt.Fprintln(stdout, value); err != nil {
		return fmt.Errorf("write ui value: %w", err)
	}

	return nil
}

// render prints standard input, or the arguments when the input is empty or
// a terminal, between `%% output:` lines for the mode.
func render(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: render needs a MODE", errUsage)
	}

	content, err := readInput(stdin)
	if err != nil {
		return err
	}

	if content == "" {
		content = strings.Join(args[1:], " ")
	}

	out, err := uiproto.Render(args[0], content)
	if err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}

	if _, err := io.WriteString(stdout, out); err != nil {
		return fmt.Errorf("write render: %w", err)
	}

	return nil
}

// readInput reads stdin unless it is missing or an interactive terminal.
func readInput(stdin io.Reader) (string, error) {
	if stdin == nil {
		return "", nil
	}

	if file, ok := stdin.(*os.File); ok {
		info, err := file.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return "", nil //nolint:nilerr // An unreadable stdin means no input.
		}
	}

	data, err := io.ReadAll(stdin)
	if err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}

	return string(data), nil
}

type editFlags struct {
	addr   string
	theme  string
	bash   string
	out    string
	noOpen bool
	runAll bool
	play   bool
}

// parseEditFlags parses the editor flags. Tutorials add -out. run is the
// default of -run: tutorials and play run their cells on start.
func parseEditFlags(command string, args []string, tutorial, run bool, stderr io.Writer) (editFlags, []string, error) {
	var opts editFlags

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.addr, "addr", defaultAddr, "listen address; the default tries a port derived from FILE first")
	flags.StringVar(&opts.theme, "theme", theme.Default, "color theme (see `sherry themes`)")
	flags.StringVar(&opts.bash, "bash", "bash", "bash executable")
	flags.BoolVar(&opts.noOpen, "no-open", false, "do not open the browser")
	flags.BoolVar(&opts.runAll, "run", run, "run every cell on start")

	if tutorial {
		flags.StringVar(&opts.out, "out", "", "write the tutorial to `FILE` instead of a temporary directory")
	}

	if err := flags.Parse(args); err != nil {
		return opts, nil, fmt.Errorf("%s: %w", command, err)
	}

	return opts, flags.Args(), nil
}

func edit(args []string, stdout, stderr io.Writer) error {
	opts, rest, err := parseEditFlags("edit", args, false, false, stderr)
	if err != nil {
		return err
	}

	if len(rest) != 1 {
		return fmt.Errorf("%w: edit needs one FILE", errUsage)
	}

	path, err := filepath.Abs(rest[0])
	if err != nil {
		return fmt.Errorf("edit: %w", err)
	}

	src, err := readOrCreate(path)
	if err != nil {
		return err
	}

	return openEditor(path, src, opts, stdout, stderr)
}

// play opens an existing notebook read-only. It never creates the file.
func play(args []string, stdout, stderr io.Writer) error {
	opts, rest, err := parseEditFlags("play", args, false, true, stderr)
	if err != nil {
		return err
	}

	if len(rest) != 1 {
		return fmt.Errorf("%w: play needs one FILE", errUsage)
	}

	path, err := filepath.Abs(rest[0])
	if err != nil {
		return fmt.Errorf("play: %w", err)
	}

	data, err := os.ReadFile(path) //nolint:gosec // The user names the notebook to play.
	if err != nil {
		return fmt.Errorf("play: %w", err)
	}

	opts.play = true

	return openEditor(path, string(data), opts, stdout, stderr)
}

func tutorialCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		for _, topic := range tutorial.List() {
			_, _ = fmt.Fprintf(stdout, "%-10s %s\n", topic.Name, topic.Summary)
		}

		return nil
	}

	topic, err := tutorial.Find(args[0])
	if err != nil {
		return fmt.Errorf("%w: %w (see `sherry tutorial`)", errUsage, err)
	}

	opts, rest, err := parseEditFlags("tutorial", args[1:], true, true, stderr)
	if err != nil {
		return err
	}

	if len(rest) > 0 {
		return fmt.Errorf("%w: unexpected %q", errUsage, rest)
	}

	path, err := tutorialPath(topic.Name, opts.out)
	if err != nil {
		return err
	}

	// O_EXCL: a tutorial never overwrites an existing file.
	//nolint:gosec // The user names the output file.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, newFileMode)
	if err != nil {
		return fmt.Errorf("tutorial: %w", err)
	}

	_, writeErr := file.WriteString(topic.Source)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("tutorial: %w", err)
	}

	_, _ = fmt.Fprintln(stdout, "sherry: tutorial copied to", path)

	return openEditor(path, topic.Source, opts, stdout, stderr)
}

func tutorialPath(name, out string) (string, error) {
	if out != "" {
		path, err := filepath.Abs(out)
		if err != nil {
			return "", fmt.Errorf("tutorial: %w", err)
		}

		return path, nil
	}

	dir, err := os.MkdirTemp("", "sherry-tutorial-")
	if err != nil {
		return "", fmt.Errorf("tutorial: %w", err)
	}

	return filepath.Join(dir, name+".sh"), nil
}

func openEditor(path, src string, opts editFlags, stdout, stderr io.Writer) error {
	themes, themeErrs := theme.Load(theme.UserDir())
	for _, err := range themeErrs {
		_, _ = fmt.Fprintln(stderr, "sherry: theme:", err)
	}

	if _, err := theme.Find(themes, opts.theme); err != nil {
		return fmt.Errorf("edit: %w", err)
	}

	bin, err := os.Executable()
	if err != nil {
		return fmt.Errorf("edit: %w", err)
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)

	defer signal.Stop(signals)

	// The first signal starts the shutdown. Then the default handling is
	// back, so a second Ctrl-C ends sherry at once.
	go func() {
		select {
		case <-signals:
			signal.Stop(signals)

			_, _ = fmt.Fprintln(stderr, stoppingMessage)

			stop()
		case <-ctx.Done():
		}
	}()

	shell, err := runner.DetectBash(ctx, opts.bash)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sherry: %v\n", err)
	}

	hub := server.NewHub()

	go hub.StopWhenAbandoned(ctx, AbandonGrace, time.After, func() {
		_, _ = fmt.Fprintln(stderr, abandonedMessage)

		stop()
	})

	cfg := kernel.Config{Path: path, Bash: opts.bash, Shell: shell, Bin: bin, Env: os.Environ(), Emit: hub.Emit}
	k := kernel.New(cfg, src)

	abs, err := filepath.Abs(path)
	if err != nil {
		k.Close()

		return fmt.Errorf("edit: %w", err)
	}

	srv, err := server.New(server.Config{
		Kernel: k, Hub: hub, Themes: themes, Theme: opts.theme, Play: opts.play,
		Token: server.TokenFor(abs, time.Now()),
	})
	if err != nil {
		k.Close()

		return fmt.Errorf("edit: %w", err)
	}

	serveErr := serve(ctx, srv, hub, k, opts, abs, stdout)

	if !k.Close() {
		return errors.Join(serveErr, stuck(stderr))
	}

	return serveErr
}

// stuck reports runs that did not end after Close killed them. It writes a
// goroutine dump, so that the hang can be found.
func stuck(stderr io.Writer) error {
	file, err := os.CreateTemp("", "sherry-stuck-*.txt")
	if err != nil {
		return fmt.Errorf("%w: %w", errStuck, err)
	}

	_ = pprof.Lookup("goroutine").WriteTo(file, goroutineDumpDetail)
	_ = file.Close()

	_, _ = fmt.Fprintln(stderr, "sherry: goroutine dump in", file.Name())

	return errStuck
}

func serve(
	ctx context.Context, srv *server.Server, hub *server.Hub, k *kernel.Kernel, opts editFlags, abs string,
	stdout io.Writer,
) error {
	listener, err := listen(ctx, opts.addr, abs)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	url := fmt.Sprintf("http://%s/?%s=%s", listener.Addr(), server.TokenParam, srv.Token())

	verb := "editing"
	if opts.play {
		verb = "playing"
	}

	_, _ = fmt.Fprintln(stdout, "sherry:", verb, "at", url)

	httpServer := &http.Server{Handler: srv, ReadHeaderTimeout: ReadHeaderTimeout}

	errc := make(chan error, 1)

	go func() { errc <- httpServer.Serve(listener) }()

	if opts.runAll {
		k.RunAll()
	}

	// A tab left open from an earlier run reconnects on its own; open the
	// browser only when none does.
	if !opts.noOpen && !hub.AwaitTab(ctx, ReuseWait, time.After) {
		openBrowser(url)
	}

	select {
	case err := <-errc:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownGrace)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	return nil
}

// listen opens addr. For the default address it first tries the port of
// the notebook at abs, so that a reopened tab finds a restarted sherry.
func listen(ctx context.Context, addr, abs string) (net.Listener, error) {
	var config net.ListenConfig

	if addr == defaultAddr {
		preferred := net.JoinHostPort("127.0.0.1", strconv.Itoa(server.PortFor(abs)))
		if listener, err := config.Listen(ctx, "tcp", preferred); err == nil {
			return listener, nil
		}
	}

	return config.Listen(ctx, "tcp", addr) //nolint:wrapcheck // serve wraps it.
}

func readOrCreate(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The user names the notebook to edit.
	if err == nil {
		return string(data), nil
	}

	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("edit: %w", err)
	}

	if err := os.WriteFile(path, []byte(emptyNotebook), newFileMode); err != nil {
		return "", fmt.Errorf("edit: create %s: %w", path, err)
	}

	return emptyNotebook, nil
}

func openBrowser(url string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}

	//nolint:gosec,noctx // Opens the editor URL that sherry itself built; the command outlives no context.
	cmd := exec.Command(name, url)
	if err := cmd.Start(); err != nil {
		return
	}

	go func() { _ = cmd.Wait() }()
}
