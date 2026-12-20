// Command sherry edits bash scripts as reactive notebooks in the browser.
//
//	sherry edit FILE.sh [ARG...]   open FILE.sh in the browser editor
//	sherry play FILE.sh [ARG...]   open FILE.sh read-only, code hidden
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

	"github.com/exlee/sherry/internal/i18n"
	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/server"
	"github.com/exlee/sherry/internal/theme"
	"github.com/exlee/sherry/internal/tutorial"
	"github.com/exlee/sherry/internal/uiproto"
)

// emptyNotebook is the content of a notebook that `sherry edit` creates.
const emptyNotebook = "#!/usr/bin/env bash\n\n### main:\n"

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

var errUsage = errors.New(i18n.T(i18n.BadUsage))

var errStuck = errors.New(i18n.T(i18n.CellsStuck))

// AbandonGrace is how long sherry waits for a tab to come back after the
// last tab closed, so that a page reload does not stop it.
const AbandonGrace = 3 * time.Second

// WatchInterval is how often sherry checks the notebook file for changes
// made outside the editor.
const WatchInterval = 300 * time.Millisecond

// goroutineDumpDetail selects the panic-style dump of every goroutine.
const goroutineDumpDetail = 2

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, errUsage) || errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprint(os.Stderr, i18n.T(i18n.Usage))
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
		_, _ = fmt.Fprint(stdout, i18n.T(i18n.Usage))

		return nil
	}

	return fmt.Errorf("%w: %s", errUsage, i18n.T(i18n.UnknownCommand, args[0]))
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}

	return "unknown"
}

func ui(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: %s", errUsage, i18n.T(i18n.UINeedsKind))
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

	encoded, err := uiproto.Encode(element)
	if err != nil {
		return fmt.Errorf("ui: %w", err)
	}

	if _, err := stdout.Write(encoded); err != nil {
		return fmt.Errorf("write ui element: %w", err)
	}

	return nil
}

// render prints standard input, or the arguments when the input is empty or
// a terminal, between `%% output:` lines for the mode.
func render(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: %s", errUsage, i18n.T(i18n.RenderNeedsMode))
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
	// args are the positional parameters of the notebook.
	args []string
}

// parseEditFlags parses the editor flags. Tutorials add -out. run is the
// default of -run: tutorials and play run their cells on start.
func parseEditFlags(command string, args []string, tutorial, run bool, stderr io.Writer) (editFlags, []string, error) {
	var opts editFlags

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.addr, "addr", defaultAddr, i18n.T(i18n.FlagAddr))
	flags.StringVar(&opts.theme, "theme", theme.Default, i18n.T(i18n.FlagTheme))
	flags.StringVar(&opts.bash, "bash", "bash", i18n.T(i18n.FlagBash))
	flags.BoolVar(&opts.noOpen, "no-open", false, i18n.T(i18n.FlagNoOpen))
	flags.BoolVar(&opts.runAll, "run", run, i18n.T(i18n.FlagRun))

	if tutorial {
		flags.StringVar(&opts.out, "out", "", i18n.T(i18n.FlagOut))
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

	if len(rest) == 0 {
		return fmt.Errorf("%w: %s", errUsage, i18n.T(i18n.EditNeedsFile))
	}

	opts.args = rest[1:]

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

	if len(rest) == 0 {
		return fmt.Errorf("%w: %s", errUsage, i18n.T(i18n.PlayNeedsFile))
	}

	opts.args = rest[1:]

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
		return fmt.Errorf("%w: %w (%s)", errUsage, err, i18n.T(i18n.SeeTutorial))
	}

	opts, rest, err := parseEditFlags("tutorial", args[1:], true, true, stderr)
	if err != nil {
		return err
	}

	if len(rest) > 0 {
		return fmt.Errorf("%w: %s", errUsage, i18n.T(i18n.Unexpected, rest))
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

	_, _ = fmt.Fprintln(stdout, i18n.T(i18n.TutorialCopied, path))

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
		_, _ = fmt.Fprintln(stderr, i18n.T(i18n.ThemeError, err))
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

			_, _ = fmt.Fprintln(stderr, i18n.T(i18n.Stopping))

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
		_, _ = fmt.Fprintln(stderr, i18n.T(i18n.Abandoned))

		stop()
	})

	cfg := kernel.Config{
		Path: path, Bash: opts.bash, Shell: shell, Bin: bin, Env: os.Environ(), Args: opts.args, Emit: hub.Emit,
	}
	k := kernel.New(cfg, src)

	go k.Watch(ctx, WatchInterval, time.After)

	abs, err := filepath.Abs(path)
	if err != nil {
		k.Close()

		return fmt.Errorf("edit: %w", err)
	}

	srv, err := server.New(server.Config{
		Kernel: k, Hub: hub, Themes: themes, Theme: opts.theme, Play: opts.play,
		Token: accessToken(abs),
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

// accessToken returns the token of the notebook at abs, or "" when there is
// no key. Then the server makes a random token, and a tab from an earlier
// run cannot reconnect.
func accessToken(abs string) string {
	secret, err := server.Secret(server.SecretDir())
	if err != nil {
		return ""
	}

	return server.TokenFor(secret, abs, time.Now())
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

	_, _ = fmt.Fprintln(stderr, i18n.T(i18n.GoroutineDump, file.Name()))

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

	serving := i18n.EditingAt
	if opts.play {
		serving = i18n.PlayingAt
	}

	_, _ = fmt.Fprintln(stdout, i18n.T(serving, url))

	httpServer := &http.Server{Handler: srv, ReadHeaderTimeout: ReadHeaderTimeout}

	errc := make(chan error, 1)

	go func() { errc <- httpServer.Serve(listener) }()

	if opts.runAll {
		k.RunAll(notebook.SplitTags(os.Getenv(notebook.TagsEnv)))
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
