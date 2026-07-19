package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"patchproof/internal/benchmark"
)

// runBenchmark implements the "benchmark" CLI command: it runs the
// reproducible benchmark and seeded scenario suite described by a manifest
// file, writing a JSON results report and a Markdown report.
func runBenchmark(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("benchmark", flag.ContinueOnError)
	flags.SetOutput(stderr)
	manifestPath := flags.String("manifest", "", "path to a benchmark manifest JSON file")
	image := flags.String("image", "", "Docker image used to run scenario verifications")
	outputPath := flags.String("output", "", "path to write the benchmark results JSON report")
	reportPath := flags.String("report", "", "path to write the benchmark Markdown report")
	timeout := flags.Duration("timeout", benchmark.DefaultScenarioTimeout, "default per-scenario timeout")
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
		{name: "--manifest", value: *manifestPath},
		{name: "--image", value: *image},
		{name: "--output", value: *outputPath},
		{name: "--report", value: *reportPath},
	} {
		if strings.TrimSpace(pair.value) == "" {
			return fmt.Errorf("%s is required", pair.name)
		}
	}
	if *timeout <= 0 {
		return errors.New("--timeout must be greater than zero")
	}

	report, err := benchmark.Run(context.Background(), benchmark.Config{
		ManifestPath: *manifestPath,
		Image:        *image,
		OutputPath:   *outputPath,
		ReportPath:   *reportPath,
		Timeout:      *timeout,
	})
	if encodeErr := encodeIndentedJSON(stdout, report); encodeErr != nil {
		return encodeErr
	}
	return err
}
