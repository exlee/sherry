//go:build integration

package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/exlee/sherry/internal/i18n"
	"github.com/exlee/sherry/internal/kernel"
)

// TestCtrlCStopsStubbornCell checks that Ctrl-C ends `sherry edit` while a
// cell ignores SIGINT and SIGTERM, and that the cell's job is killed.
func TestCtrlCStopsStubbornCell(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bin := filepath.Join(dir, "sherry")

	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	fifo := filepath.Join(dir, "pid")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}

	body := "trap '' TERM INT; (trap '' TERM INT; sleep 60) & echo $! > " + fifo + "; wait\n"
	notebookPath := filepath.Join(dir, "stubborn.sh")

	if err := os.WriteFile(notebookPath, []byte("#!/usr/bin/env bash\n# %% cell: stubborn\n"+body), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer

	cmd := exec.CommandContext(t.Context(), bin, "edit", "--no-open", "--run", "--addr", "127.0.0.1:0", notebookPath)
	cmd.Dir = dir
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	// Opening the FIFO blocks until the cell writes the job PID.
	pipe, err := os.Open(fifo)
	if err != nil {
		t.Fatal(err)
	}

	line, err := bufio.NewReader(pipe).ReadString('\n')
	_ = pipe.Close()

	job, convErr := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || convErr != nil {
		t.Fatalf("job pid %q: %v %v", line, err, convErr)
	}

	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)

	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v\n%s", err, stderr.String())
		}
	case <-time.After(3 * kernel.DefaultCloseGrace):
		_ = cmd.Process.Kill()
		_ = syscall.Kill(job, syscall.SIGKILL)

		t.Fatalf("sherry did not stop after Ctrl-C\n%s", stderr.String())
	}

	if !strings.Contains(stderr.String(), i18n.T(i18n.Stopping)) {
		t.Fatalf("stderr %q has no stopping message", stderr.String())
	}

	if err := syscall.Kill(job, 0); !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(job, syscall.SIGKILL)

		t.Fatalf("job %d of the cell outlived sherry: %v", job, err)
	}
}
