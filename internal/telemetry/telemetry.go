// Package telemetry provides optional OpenTelemetry distributed tracing for
// the PatchProof verify and replay workflows. Telemetry is disabled by
// default and never changes the outcome of verification, replay, or policy
// evaluation. When telemetry cannot be initialized or exported, PatchProof
// continues operating normally and reports a concise warning instead.
package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// Export status values recorded in evidence.
const (
	ExportDisabled   = "disabled"
	ExportConfigured = "configured"
	ExportExported   = "exported"
	ExportFailed     = "export_failed"
)

// DefaultServiceName is used when telemetry is enabled without an explicit
// --otel-service-name value.
const DefaultServiceName = "patchproof"

// DefaultSampleRate is used when telemetry is enabled without an explicit
// --otel-sample-rate value.
const DefaultSampleRate = 1.0

const instrumentationName = "patchproof"

// Config describes the optional OpenTelemetry configuration requested on the
// command line. Telemetry is disabled whenever Endpoint is empty.
type Config struct {
	Endpoint    string
	Insecure    bool
	ServiceName string
	SampleRate  float64
}

// Enabled reports whether the configuration requests telemetry. Telemetry is
// only enabled when an OTLP endpoint has been supplied; --otel-insecure,
// --otel-service-name, and --otel-sample-rate never enable telemetry by
// themselves.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.Endpoint) != ""
}

// Validate checks the configuration. Validation is skipped when telemetry is
// not enabled so that unrelated flag values never change existing behavior.
func (c Config) Validate() error {
	if !c.Enabled() {
		return nil
	}
	if strings.TrimSpace(c.Endpoint) == "" {
		return errors.New("--otel-endpoint must not be empty when telemetry is enabled")
	}
	if c.SampleRate < 0 || c.SampleRate > 1 {
		return errors.New("--otel-sample-rate must be between 0 and 1")
	}
	if strings.TrimSpace(c.ServiceName) == "" {
		return errors.New("--otel-service-name must not be empty when telemetry is enabled")
	}
	return nil
}

// Telemetry wraps an optional OpenTelemetry tracer provider for a single CLI
// invocation. A disabled or failed Telemetry still exposes a valid, no-op
// Tracer so call sites never need to branch on whether telemetry is active.
type Telemetry struct {
	enabled           bool
	serviceName       string
	sanitizedEndpoint string
	tracer            oteltrace.Tracer
	provider          *sdktrace.TracerProvider

	mu           sync.Mutex
	exportStatus string
	finished     bool
}

// Start initializes telemetry from cfg. It never returns an error: invalid
// runtime failures (as opposed to configuration validation errors, which
// callers should check with Config.Validate before Start) are reported as a
// concise warning on stderr and result in a disabled-but-safe Telemetry
// value so the primary PatchProof workflow is unaffected.
func Start(ctx context.Context, cfg Config, stderr io.Writer) *Telemetry {
	serviceName := strings.TrimSpace(cfg.ServiceName)
	if serviceName == "" {
		serviceName = DefaultServiceName
	}

	if !cfg.Enabled() {
		return &Telemetry{
			enabled:      false,
			serviceName:  serviceName,
			tracer:       noop.NewTracerProvider().Tracer(instrumentationName),
			exportStatus: ExportDisabled,
			finished:     true,
		}
	}

	sanitizedEndpoint := SanitizeEndpoint(cfg.Endpoint)
	sampleRate := cfg.SampleRate

	exporterOptions := []otlptracegrpc.Option{otlptracegrpc.WithEndpoint(cfg.Endpoint)}
	if cfg.Insecure {
		exporterOptions = append(exporterOptions, otlptracegrpc.WithInsecure())
	}

	exporter, err := otlptracegrpc.New(ctx, exporterOptions...)
	if err != nil {
		fmt.Fprintf(stderr, "patchproof: telemetry disabled: failed to initialize OTLP exporter for %s\n", sanitizedEndpoint)
		return &Telemetry{
			enabled:           true,
			serviceName:       serviceName,
			sanitizedEndpoint: sanitizedEndpoint,
			tracer:            noop.NewTracerProvider().Tracer(instrumentationName),
			exportStatus:      ExportFailed,
			finished:          true,
		}
	}

	res, resErr := resource.Merge(resource.Default(), resource.NewSchemaless(attribute.String("service.name", serviceName)))
	if resErr != nil {
		res = resource.Default()
	}

	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(sampleRate))),
	)

	return &Telemetry{
		enabled:           true,
		serviceName:       serviceName,
		sanitizedEndpoint: sanitizedEndpoint,
		tracer:            provider.Tracer(instrumentationName),
		provider:          provider,
		exportStatus:      ExportConfigured,
	}
}

// Tracer returns the tracer to use for creating spans. It is always safe to
// call, even when telemetry is disabled or failed to initialize.
func (t *Telemetry) Tracer() oteltrace.Tracer {
	if t == nil || t.tracer == nil {
		return noop.NewTracerProvider().Tracer(instrumentationName)
	}
	return t.tracer
}

// Enabled reports whether telemetry was requested on the command line.
func (t *Telemetry) Enabled() bool {
	return t != nil && t.enabled
}

// ServiceName returns the resolved service name reported in traces.
func (t *Telemetry) ServiceName() string {
	if t == nil {
		return DefaultServiceName
	}
	return t.serviceName
}

// Flush attempts to export any buffered spans without shutting down the
// tracer provider, and updates the recorded export status based on the
// outcome. It returns the resulting export status. Flush is safe to call on
// a nil, disabled, or already-failed Telemetry, and safe to call multiple
// times; a later Shutdown call still performs a final flush.
func (t *Telemetry) Flush(ctx context.Context) string {
	if t == nil {
		return ExportDisabled
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.provider == nil {
		return t.exportStatus
	}
	if err := t.provider.ForceFlush(ctx); err != nil {
		t.exportStatus = ExportFailed
	} else {
		t.exportStatus = ExportExported
	}
	return t.exportStatus
}

// Shutdown flushes any buffered spans and releases the tracer provider. It
// updates the recorded export status based on whether the flush succeeded.
// Shutdown is safe to call multiple times and safe to call on a nil,
// disabled, or already-failed Telemetry.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return nil
	}
	t.finished = true
	if t.provider == nil {
		return nil
	}

	flushErr := t.provider.ForceFlush(ctx)
	shutdownErr := t.provider.Shutdown(ctx)
	if flushErr != nil || shutdownErr != nil {
		t.exportStatus = ExportFailed
		if flushErr != nil {
			return flushErr
		}
		return shutdownErr
	}
	t.exportStatus = ExportExported
	return nil
}

// ExportStatus returns the current export status value for evidence:
// disabled, configured, exported, or export_failed.
func (t *Telemetry) ExportStatus() string {
	if t == nil {
		return ExportDisabled
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.exportStatus
}

// SanitizedEndpoint returns the sanitized host and port for evidence, with
// any user information, path, and query string removed. It is empty when
// telemetry is disabled.
func (t *Telemetry) SanitizedEndpoint() string {
	if t == nil {
		return ""
	}
	return t.sanitizedEndpoint
}

// TelemetryEvidence describes the safe subset of telemetry state recorded in
// evidence reports.
type TelemetryEvidence struct {
	Enabled      bool   `json:"enabled"`
	ServiceName  string `json:"service_name"`
	TraceID      string `json:"trace_id,omitempty"`
	RootSpanID   string `json:"root_span_id,omitempty"`
	ExportStatus string `json:"export_status"`
	Endpoint     string `json:"endpoint,omitempty"`
}

// Evidence builds the telemetry evidence object for the given root span. The
// span may be a no-op span (when telemetry is disabled or failed to
// initialize), in which case TraceID and RootSpanID are left empty.
func (t *Telemetry) Evidence(rootSpan oteltrace.Span) TelemetryEvidence {
	evidence := TelemetryEvidence{
		Enabled:      t.Enabled(),
		ServiceName:  t.ServiceName(),
		ExportStatus: t.ExportStatus(),
		Endpoint:     t.SanitizedEndpoint(),
	}
	if rootSpan != nil {
		spanContext := rootSpan.SpanContext()
		if spanContext.HasTraceID() {
			evidence.TraceID = spanContext.TraceID().String()
		}
		if spanContext.HasSpanID() {
			evidence.RootSpanID = spanContext.SpanID().String()
		}
	}
	return evidence
}

// RecordError records a safe, caller-supplied message on span as an error and
// sets the span status accordingly. Callers must never pass raw error text
// that may contain file paths, credentials, or other sensitive values; only
// short, static, safe descriptions should be used.
func RecordError(span oteltrace.Span, safeMessage string) {
	if span == nil {
		return
	}
	span.RecordError(errors.New(safeMessage))
	span.SetStatus(codes.Error, safeMessage)
}

// SetOK marks span as successfully completed.
func SetOK(span oteltrace.Span) {
	if span == nil {
		return
	}
	span.SetStatus(codes.Ok, "")
}

// SanitizeEndpoint reduces an OTLP endpoint to a bare host and port, removing
// any scheme, user information, path, and query string so that credentials
// never leak into evidence or logs.
func SanitizeEndpoint(endpoint string) string {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return ""
	}
	candidate := trimmed
	if !strings.Contains(candidate, "://") {
		candidate = "otlp://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err == nil && parsed.Host != "" {
		return parsed.Host
	}

	host := trimmed
	if idx := strings.IndexAny(host, "?#"); idx >= 0 {
		host = host[:idx]
	}
	if idx := strings.LastIndex(host, "@"); idx >= 0 {
		host = host[idx+1:]
	}
	if idx := strings.Index(host, "/"); idx >= 0 {
		host = host[:idx]
	}
	return host
}

// SanitizeRepositoryIdentity reduces a repository path to a safe identifier
// suitable for trace attributes: only the final directory name, or a stable
// hash when no safe directory name is available. It never includes a full
// path, the home directory, or a username.
func SanitizeRepositoryIdentity(repo string) string {
	trimmed := strings.TrimSpace(repo)
	if trimmed == "" {
		return ""
	}
	base := filepath.Base(filepath.Clean(trimmed))
	if base == "" || base == "." || base == string(filepath.Separator) {
		sum := sha256.Sum256([]byte(trimmed))
		return "repo-" + hex.EncodeToString(sum[:8])
	}
	return base
}
