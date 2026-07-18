package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	oteltrace "go.opentelemetry.io/otel/trace"

	"patchproof/internal/evidence"
	"patchproof/internal/impact"
)

var defaultImpactAnalyzer = impact.NewAnalyzer()

func analyzeImpact(ctx context.Context, repo, base, head, resolvedBase, resolvedHead string, tracer oteltrace.Tracer) (impact.Result, func() error, error) {
	return defaultImpactAnalyzer.Analyze(ctx, impact.Config{
		Repo:               repo,
		BaseRevision:       base,
		HeadRevision:       head,
		ResolvedBaseCommit: resolvedBase,
		ResolvedHeadCommit: resolvedHead,
		Tracer:             tracer,
	})
}

func runImpact(args []string, stdout, stderr io.Writer) (err error) {
	flags := flag.NewFlagSet("impact", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", ".", "path to the Git repository")
	base := flags.String("base", "", "base Git revision")
	head := flags.String("head", "", "head Git revision")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	for _, pair := range []struct {
		name  string
		value string
	}{
		{name: "--repo", value: *repo},
		{name: "--base", value: *base},
		{name: "--head", value: *head},
	} {
		if strings.TrimSpace(pair.value) == "" {
			return fmt.Errorf("%s is required", pair.name)
		}
	}
	if err := validateRepository(*repo); err != nil {
		return err
	}
	if err := validateRevision(*repo, *base, "base"); err != nil {
		return err
	}
	if err := validateRevision(*repo, *head, "head"); err != nil {
		return err
	}
	resolvedBase, err := resolveRevision(*repo, *base)
	if err != nil {
		return err
	}
	resolvedHead, err := resolveRevision(*repo, *head)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	result, cleanup, err := analyzeImpact(ctx, *repo, *base, *head, resolvedBase, resolvedHead, nil)
	if cleanup != nil {
		defer func() {
			if cleanupErr := cleanup(); cleanupErr != nil && err == nil {
				err = cleanupErr
			}
		}()
	}
	if err != nil {
		return err
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result.Report)
}

func impactAnalysisForEvidence(mode string, result impact.Result) evidence.ImpactAnalysis {
	return evidence.ImpactAnalysis{
		Mode:                    mode,
		DirectlyChangedPackages: append([]string(nil), result.Report.DirectlyChangedPackages...),
		AffectedPackages:        append([]string(nil), result.Report.AffectedPackages...),
		SelectedTestPackages:    append([]string(nil), result.Report.SelectedTestPackages...),
		FallbackToAllPackages:   result.Report.FallbackToAllPackages,
		FallbackReason:          result.Report.FallbackReason,
		SelectionReasons:        cloneStringMap(result.Report.SelectionReasons),
		GeneratedTestCommand:    result.GeneratedTestCommand,
	}
}

func cloneStringMap(values map[string][]string) map[string][]string {
	if len(values) == 0 {
		return map[string][]string{}
	}
	cloned := make(map[string][]string, len(values))
	for key, items := range values {
		cloned[key] = append([]string(nil), items...)
	}
	return cloned
}

func runImpactAnalysis(ctx context.Context, repo, base, head, resolvedBase, resolvedHead string) (impact.Result, func() error, error) {
	return analyzeImpact(ctx, repo, base, head, resolvedBase, resolvedHead, nil)
}

func autoTestGoCommand(result impact.Result) string {
	return result.GeneratedTestCommand
}

func needsAutoTestGoCommand(mode string) bool {
	return mode == impact.ModeAutoTestGo
}

func validateImpactMode(mode string) string {
	switch mode {
	case impact.ModeAutoTestGo, impact.ModeCommand, "":
		return mode
	default:
		return impact.ModeCommand
	}
}

func commandModeFromReplay(report evidence.VerificationReport) string {
	mode := strings.TrimSpace(report.ReplayInputs.Mode)
	if mode != "" {
		return mode
	}
	if report.ImpactAnalysis.Mode != "" {
		return report.ImpactAnalysis.Mode
	}
	return impact.ModeCommand
}

func readEvidenceFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("missing evidence file: %s", path)
		}
		return nil, fmt.Errorf("read evidence file: %w", err)
	}
	return data, nil
}

func parseReplayTimeout(value string) time.Duration {
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0
	}
	return duration
}

func ensureAutoTestGoCommand(command, mode string) error {
	if mode == impact.ModeAutoTestGo && strings.TrimSpace(command) == "" {
		return errors.New("auto-test-go command was not generated")
	}
	return nil
}
