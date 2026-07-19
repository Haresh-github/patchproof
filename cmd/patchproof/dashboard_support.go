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
	"os/signal"
	"strings"
	"syscall"
	"time"

	"patchproof/internal/dashboard"
	"patchproof/internal/history"
)

// registerHistoryDirFlag registers the optional --history-dir flag shared
// by the verify and replay commands. History archival is disabled unless
// this flag is explicitly set; existing behavior is unchanged otherwise.
func registerHistoryDirFlag(flags *flag.FlagSet) *string {
	return flags.String("history-dir", "", "optional path to a directory for archiving a read-only copy of completed evidence reports (disabled unless set)")
}

// archiveEvidenceToHistory archives an exact copy of the evidence report
// already written to outputPath into historyDir, if historyDir was
// supplied. It reads back the bytes PatchProof itself just wrote atomically
// to outputPath, so it only ever archives a fully written evidence file. It
// is a no-op when historyDir is empty.
func archiveEvidenceToHistory(historyDir, outputPath, runID string) error {
	if strings.TrimSpace(historyDir) == "" {
		return nil
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		return fmt.Errorf("read written evidence for history archival: %w", err)
	}
	if err := history.Archive(historyDir, runID, data); err != nil {
		return fmt.Errorf("archive evidence to history: %w", err)
	}
	return nil
}

// runDashboard starts the local, read-only verification-history dashboard.
func runDashboard(args []string, stdout, stderr io.Writer) error {
	return runDashboardContext(context.Background(), args, stdout, stderr)
}

// runDashboardContext is the testable core of runDashboard: it accepts a
// context so tests can trigger a clean shutdown without relying on OS
// signals.
func runDashboardContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("dashboard", flag.ContinueOnError)
	flags.SetOutput(stderr)
	historyDir := flags.String("history-dir", "", "path to the history directory to serve (required)")
	listen := flags.String("listen", "127.0.0.1:8080", "loopback address to listen on")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if strings.TrimSpace(*historyDir) == "" {
		return errors.New("--history-dir is required")
	}
	if strings.TrimSpace(*listen) == "" {
		return errors.New("--listen is required")
	}
	if err := dashboard.ValidateLoopbackAddress(*listen); err != nil {
		return err
	}

	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return fmt.Errorf("listen on %q: %w", *listen, err)
	}

	server := dashboard.NewServer(*historyDir)
	httpServer := &http.Server{Handler: server.Handler()}

	fmt.Fprintf(stdout, "PatchProof dashboard listening on http://%s (loopback only, read-only, no authentication)\n", listener.Addr().String())

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.Serve(listener)
	}()

	notifyCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-notifyCtx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutdownErr := httpServer.Shutdown(shutdownCtx); shutdownErr != nil {
			return fmt.Errorf("shut down dashboard server: %w", shutdownErr)
		}
		<-serveErr
		return nil
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
