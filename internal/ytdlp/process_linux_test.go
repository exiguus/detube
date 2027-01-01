//go:build linux

package ytdlp_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/ytdlp"
)

func processGone(pid int) bool {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return true
	}
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	closing := bytes.LastIndexByte(stat, ')')
	return closing >= 0 && len(stat) > closing+2 && stat[closing+2] == 'Z'
}

func waitForChildPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var lastErr error
	for {
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			lastErr = readErr
		} else {
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(content)))
			if parseErr == nil && pid > 0 {
				return pid
			}
			if parseErr == nil {
				parseErr = errors.New("invalid child pid")
			}
			lastErr = parseErr
		}
		if time.Now().After(deadline) {
			t.Fatalf("child pid not available: %v", lastErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitForProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !processGone(pid) {
		if time.Now().After(deadline) {
			t.Fatal("grandchild process survived cancellation")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRunnerCancellationKillsProcessGroup(t *testing.T) {
	bin := writeRunnerScript(t, "#!/bin/sh\nsleep 30 &\nchild=$!\necho \"$child\" > child.pid\nwait \"$child\"\n")
	workDir := t.TempDir()
	runner := ytdlp.NewRunner(bin, "conf", "archive", workDir, 0, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runWithExecRetry(func() error {
			return runner.DownloadOther(ctx, "https://youtu.be/abc", 1)
		})
	}()
	pid := waitForChildPID(t, filepath.Join(workDir, "child.pid"))
	defer func() { _ = syscall.Kill(pid, syscall.SIGKILL) }()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("cancellation took too long")
	}
	waitForProcessGone(t, pid)
}
