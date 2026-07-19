package main

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDashboardCommandRequiresHistoryDir(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"dashboard", "--listen", "127.0.0.1:0"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected an error when --history-dir is missing")
	}
	if !strings.Contains(err.Error(), "history-dir") {
		t.Fatalf("error = %v, want it to mention --history-dir", err)
	}
}

func TestDashboardCommandRejectsNonLoopbackListenAddress(t *testing.T) {
	historyDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	err := run([]string{"dashboard", "--history-dir", historyDir, "--listen", "0.0.0.0:8080"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected an error for a non-loopback --listen address")
	}
}

func TestDashboardCommandStartsServesHealthAndShutsDownOnContextCancel(t *testing.T) {
	historyDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())

	var stdout syncBuffer
	var stderr bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- runDashboardContext(ctx, []string{"--history-dir", historyDir, "--listen", "127.0.0.1:0"}, &stdout, &stderr)
	}()

	addr := waitForListenAddr(t, &stdout)

	resp, err := http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runDashboardContext returned error after shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runDashboardContext did not shut down within 5s of context cancellation")
	}
}

// waitForListenAddr polls stdout for the "listening on http://<addr>" line
// printed by runDashboardContext and returns the host:port portion.
func waitForListenAddr(t *testing.T, stdout *syncBuffer) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		line := stdout.String()
		if idx := strings.Index(line, "http://"); idx != -1 {
			rest := line[idx+len("http://"):]
			if end := strings.IndexAny(rest, " \n"); end != -1 {
				rest = rest[:end]
			}
			return strings.TrimSpace(rest)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for dashboard listen address in stdout")
	return ""
}

// syncBuffer is a mutex-guarded io.Writer used where the writer may be read
// from a different goroutine than the one writing to it (bytes.Buffer alone
// is not safe for concurrent use).
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
