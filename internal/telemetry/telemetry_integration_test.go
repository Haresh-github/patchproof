package telemetry

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

// TestExportsToLiveCollectorIntegration exercises Start against a real OTLP
// gRPC collector (for example, the Jaeger instance started via
// observability/docker-compose.yml). It is skipped unless
// PATCHPROOF_OTEL_INTEGRATION_ENDPOINT is set, so it never runs as part of
// the normal unit test suite and never requires network access by default.
//
// To run it locally:
//
//	docker compose -f observability/docker-compose.yml up -d
//	PATCHPROOF_OTEL_INTEGRATION_ENDPOINT=localhost:4317 go test ./internal/telemetry/... -run Integration -v
func TestExportsToLiveCollectorIntegration(t *testing.T) {
	endpoint := os.Getenv("PATCHPROOF_OTEL_INTEGRATION_ENDPOINT")
	if endpoint == "" {
		t.Skip("PATCHPROOF_OTEL_INTEGRATION_ENDPOINT not set; skipping live collector integration test")
	}

	cfg := Config{
		Endpoint:    endpoint,
		Insecure:    true,
		ServiceName: "patchproof-integration-test",
		SampleRate:  1,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}

	var stderr bytes.Buffer
	tel := Start(context.Background(), cfg, &stderr)
	if !tel.Enabled() {
		t.Fatal("Enabled() = false, want true for a configured endpoint")
	}

	ctx, rootSpan := tel.Tracer().Start(context.Background(), "patchproof.verify")
	_, childSpan := tel.Tracer().Start(ctx, "git.diff")
	childSpan.End()
	rootSpan.End()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := tel.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown() = %v, want nil when exporting to a live collector", err)
	}
	if got := tel.ExportStatus(); got != ExportExported {
		t.Fatalf("ExportStatus() = %q, want %q", got, ExportExported)
	}
}
