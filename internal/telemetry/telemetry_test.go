package telemetry

import (
	"bytes"
	"context"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestConfigEnabled(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want bool
	}{
		{name: "empty endpoint", cfg: Config{}, want: false},
		{name: "whitespace endpoint", cfg: Config{Endpoint: "   "}, want: false},
		{name: "endpoint set", cfg: Config{Endpoint: "localhost:4317"}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.Enabled(); got != tc.want {
				t.Fatalf("Enabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConfigValidateDisabledSkipsChecks(t *testing.T) {
	cfg := Config{SampleRate: -5}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil when disabled", err)
	}
}

func TestConfigValidateSampleRate(t *testing.T) {
	cases := []struct {
		name       string
		sampleRate float64
		wantErr    bool
	}{
		{name: "below range", sampleRate: -0.01, wantErr: true},
		{name: "above range", sampleRate: 1.01, wantErr: true},
		{name: "zero", sampleRate: 0, wantErr: false},
		{name: "one", sampleRate: 1, wantErr: false},
		{name: "mid range", sampleRate: 0.5, wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Endpoint: "localhost:4317", ServiceName: "svc", SampleRate: tc.sampleRate}
			err := cfg.Validate()
			if tc.wantErr && err == nil {
				t.Fatal("Validate() = nil, want error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestConfigValidateRequiresServiceName(t *testing.T) {
	if err := (Config{Endpoint: "localhost:4317", ServiceName: "", SampleRate: 1}).Validate(); err == nil {
		t.Fatal("Validate() = nil, want error for empty service name")
	}
}

func TestStartDisabledReturnsNoopTelemetry(t *testing.T) {
	var stderr bytes.Buffer
	tel := Start(context.Background(), Config{}, &stderr)
	if tel.Enabled() {
		t.Fatal("Enabled() = true, want false for disabled config")
	}
	if got := tel.ExportStatus(); got != ExportDisabled {
		t.Fatalf("ExportStatus() = %q, want %q", got, ExportDisabled)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty when telemetry disabled", stderr.String())
	}

	_, span := tel.Tracer().Start(context.Background(), "test.span")
	defer span.End()
	if span.SpanContext().IsValid() {
		t.Fatal("expected a no-op span with an invalid span context")
	}
}

func TestStartDisabledOnNilTelemetry(t *testing.T) {
	var tel *Telemetry
	if tel.Enabled() {
		t.Fatal("Enabled() = true, want false for nil Telemetry")
	}
	if got := tel.ExportStatus(); got != ExportDisabled {
		t.Fatalf("ExportStatus() = %q, want %q", got, ExportDisabled)
	}
	if got := tel.ServiceName(); got != DefaultServiceName {
		t.Fatalf("ServiceName() = %q, want %q", got, DefaultServiceName)
	}
	if got := tel.SanitizedEndpoint(); got != "" {
		t.Fatalf("SanitizedEndpoint() = %q, want empty", got)
	}
	if err := tel.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() = %v, want nil for nil Telemetry", err)
	}
	if got := tel.Flush(context.Background()); got != ExportDisabled {
		t.Fatalf("Flush() = %q, want %q", got, ExportDisabled)
	}
	_, span := tel.Tracer().Start(context.Background(), "test.span")
	span.End()
}

// newInMemoryTelemetry builds an enabled Telemetry backed by an in-memory
// span exporter, exercising the same tracer-provider wiring as Start's
// enabled path without requiring a live OTLP collector.
func newInMemoryTelemetry(t *testing.T) (*Telemetry, *tracetest.InMemoryExporter) {
	t.Helper()
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exporter),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	tel := &Telemetry{
		enabled:           true,
		serviceName:       "patchproof-test",
		sanitizedEndpoint: "localhost:4317",
		tracer:            provider.Tracer(instrumentationName),
		provider:          provider,
		exportStatus:      ExportConfigured,
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	return tel, exporter
}

func TestRootAndChildSpanRelationship(t *testing.T) {
	tel, exporter := newInMemoryTelemetry(t)

	rootCtx, rootSpan := tel.Tracer().Start(context.Background(), "patchproof.verify")
	_, childSpan := tel.Tracer().Start(rootCtx, "git.diff")
	childSpan.End()
	rootSpan.End()

	if status := tel.Flush(context.Background()); status != ExportExported {
		t.Fatalf("Flush() = %q, want %q", status, ExportExported)
	}

	spans := exporter.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("exported span count = %d, want 2", len(spans))
	}

	var root, child tracetest.SpanStub
	for _, span := range spans {
		switch span.Name {
		case "patchproof.verify":
			root = span
		case "git.diff":
			child = span
		}
	}
	if root.Name == "" || child.Name == "" {
		t.Fatalf("missing expected span names, got %#v", spans)
	}
	if child.Parent.SpanID() != root.SpanContext.SpanID() {
		t.Fatal("child span parent does not match root span")
	}
	if child.Parent.TraceID() != root.SpanContext.TraceID() {
		t.Fatal("child span trace ID does not match root span trace ID")
	}
}

func TestRecordErrorAndSetOK(t *testing.T) {
	tel, exporter := newInMemoryTelemetry(t)

	_, errSpan := tel.Tracer().Start(context.Background(), "op.error")
	RecordError(errSpan, "safe failure message")
	errSpan.End()

	_, okSpan := tel.Tracer().Start(context.Background(), "op.ok")
	SetOK(okSpan)
	okSpan.End()

	if status := tel.Flush(context.Background()); status != ExportExported {
		t.Fatalf("Flush() = %q, want %q", status, ExportExported)
	}

	spans := exporter.GetSpans()
	var errStub, okStub tracetest.SpanStub
	for _, span := range spans {
		switch span.Name {
		case "op.error":
			errStub = span
		case "op.ok":
			okStub = span
		}
	}
	if errStub.Status.Description != "safe failure message" {
		t.Fatalf("error span status description = %q, want %q", errStub.Status.Description, "safe failure message")
	}
	if len(errStub.Events) == 0 {
		t.Fatal("expected an error event to be recorded")
	}
	if okStub.Status.Description != "" {
		t.Fatalf("ok span status description = %q, want empty", okStub.Status.Description)
	}
}

func TestRecordErrorAndSetOKAreSafeOnNilSpan(t *testing.T) {
	RecordError(nil, "message")
	SetOK(nil)
}

func TestEvidenceFromSpan(t *testing.T) {
	tel, _ := newInMemoryTelemetry(t)
	_, span := tel.Tracer().Start(context.Background(), "patchproof.verify")
	defer span.End()

	got := tel.Evidence(span)
	if !got.Enabled {
		t.Fatal("Evidence().Enabled = false, want true")
	}
	if got.ServiceName != "patchproof-test" {
		t.Fatalf("Evidence().ServiceName = %q, want %q", got.ServiceName, "patchproof-test")
	}
	if got.TraceID == "" || len(got.TraceID) != 32 {
		t.Fatalf("Evidence().TraceID = %q, want a 32 character hex trace ID", got.TraceID)
	}
	if got.RootSpanID == "" || len(got.RootSpanID) != 16 {
		t.Fatalf("Evidence().RootSpanID = %q, want a 16 character hex span ID", got.RootSpanID)
	}
	if got.Endpoint != "localhost:4317" {
		t.Fatalf("Evidence().Endpoint = %q, want %q", got.Endpoint, "localhost:4317")
	}
}

func TestEvidenceDisabledOmitsIdentifiers(t *testing.T) {
	var stderr bytes.Buffer
	tel := Start(context.Background(), Config{}, &stderr)
	_, span := tel.Tracer().Start(context.Background(), "patchproof.verify")
	defer span.End()

	got := tel.Evidence(span)
	if got.Enabled {
		t.Fatal("Evidence().Enabled = true, want false")
	}
	if got.TraceID != "" {
		t.Fatalf("Evidence().TraceID = %q, want empty for a disabled/no-op span", got.TraceID)
	}
	if got.RootSpanID != "" {
		t.Fatalf("Evidence().RootSpanID = %q, want empty for a disabled/no-op span", got.RootSpanID)
	}
	if got.Endpoint != "" {
		t.Fatalf("Evidence().Endpoint = %q, want empty when disabled", got.Endpoint)
	}
}

func TestShutdownIsIdempotent(t *testing.T) {
	tel, _ := newInMemoryTelemetry(t)
	_, span := tel.Tracer().Start(context.Background(), "op")
	span.End()

	if err := tel.Shutdown(context.Background()); err != nil {
		t.Fatalf("first Shutdown() = %v, want nil", err)
	}
	if err := tel.Shutdown(context.Background()); err != nil {
		t.Fatalf("second Shutdown() = %v, want nil", err)
	}
	if err := tel.Shutdown(context.Background()); err != nil {
		t.Fatalf("third Shutdown() = %v, want nil", err)
	}
}

func TestSanitizeEndpoint(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		want     string
	}{
		{name: "bare host and port", endpoint: "localhost:4317", want: "localhost:4317"},
		{name: "scheme and port", endpoint: "http://collector.example.com:4318", want: "collector.example.com:4318"},
		{name: "credentials stripped", endpoint: "https://user:secret@collector.example.com:4318/v1/traces?token=abc", want: "collector.example.com:4318"},
		{name: "empty", endpoint: "", want: ""},
		{name: "whitespace", endpoint: "   ", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeEndpoint(tc.endpoint)
			if got != tc.want {
				t.Fatalf("SanitizeEndpoint(%q) = %q, want %q", tc.endpoint, got, tc.want)
			}
			if strings.Contains(got, "secret") || strings.Contains(got, "token") || strings.Contains(got, "/") {
				t.Fatalf("SanitizeEndpoint(%q) = %q leaked credentials or path", tc.endpoint, got)
			}
		})
	}
}

func TestSanitizeRepositoryIdentity(t *testing.T) {
	cases := []struct {
		name string
		repo string
		want string
	}{
		{name: "simple path", repo: "/Users/example/projects/patchproof", want: "patchproof"},
		{name: "trailing slash", repo: "/Users/example/projects/patchproof/", want: "patchproof"},
		{name: "relative path", repo: "./patchproof", want: "patchproof"},
		{name: "empty", repo: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeRepositoryIdentity(tc.repo)
			if got != tc.want {
				t.Fatalf("SanitizeRepositoryIdentity(%q) = %q, want %q", tc.repo, got, tc.want)
			}
		})
	}

	root := SanitizeRepositoryIdentity("/")
	if !strings.HasPrefix(root, "repo-") {
		t.Fatalf("SanitizeRepositoryIdentity(\"/\") = %q, want repo-<hash> fallback", root)
	}
	if strings.Contains(root, "/") {
		t.Fatalf("SanitizeRepositoryIdentity(\"/\") = %q leaked a path separator", root)
	}
}
