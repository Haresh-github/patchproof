package main

import (
	"flag"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"patchproof/internal/evidence"
	"patchproof/internal/telemetry"
)

// telemetryShutdownTimeout bounds how long PatchProof waits to flush or shut
// down the OpenTelemetry tracer provider. It keeps an unreachable or slow
// OTLP collector from delaying the CLI's exit.
const telemetryShutdownTimeout = 5 * time.Second

// otelFlags holds the optional distributed tracing flags shared by the
// verify and replay commands. Telemetry remains disabled, and existing
// behavior is unchanged, whenever --otel-endpoint is not supplied.
type otelFlags struct {
	endpoint    *string
	insecure    *bool
	serviceName *string
	sampleRate  *float64
}

func registerOtelFlags(flags *flag.FlagSet) otelFlags {
	return otelFlags{
		endpoint:    flags.String("otel-endpoint", "", "optional OTLP gRPC endpoint (host:port) that enables distributed tracing"),
		insecure:    flags.Bool("otel-insecure", false, "use an insecure OTLP gRPC connection instead of TLS"),
		serviceName: flags.String("otel-service-name", telemetry.DefaultServiceName, "service name reported in traces when telemetry is enabled"),
		sampleRate:  flags.Float64("otel-sample-rate", telemetry.DefaultSampleRate, "trace sample rate between 0 and 1 when telemetry is enabled"),
	}
}

func (f otelFlags) config() telemetry.Config {
	return telemetry.Config{
		Endpoint:    *f.endpoint,
		Insecure:    *f.insecure,
		ServiceName: *f.serviceName,
		SampleRate:  *f.sampleRate,
	}
}

// toEvidenceTelemetry converts the telemetry package's evidence view into
// the evidence package's exported type.
func toEvidenceTelemetry(t telemetry.TelemetryEvidence) evidence.Telemetry {
	return evidence.Telemetry{
		Enabled:      t.Enabled,
		ServiceName:  t.ServiceName,
		TraceID:      t.TraceID,
		RootSpanID:   t.RootSpanID,
		ExportStatus: t.ExportStatus,
		Endpoint:     t.Endpoint,
	}
}

// verifyReportAttributes returns the safe span attributes recorded on the
// root patchproof.verify span once the verification report is available.
func verifyReportAttributes(report evidence.VerificationReport) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("patchproof.run_id", report.RunID),
		attribute.String("patchproof.schema_version", report.SchemaVersion),
		attribute.String("git.base_commit", report.Provenance.ResolvedBaseCommit),
		attribute.String("git.head_commit", report.Provenance.ResolvedHeadCommit),
		attribute.Int("git.changed_file_count", len(report.ChangedFiles)),
		attribute.Int("impact.selected_package_count", len(report.ImpactAnalysis.SelectedTestPackages)),
		attribute.String("docker.image_digest", report.Provenance.ImageDigest),
		attribute.String("verification.status", report.Verification.Status),
		attribute.Int("verification.exit_code", report.Verification.ExitCode),
		attribute.String("policy.status", report.Policy.Status),
		attribute.Int("policy.warning_count", report.Policy.WarningCount),
		attribute.Int("policy.error_count", report.Policy.ErrorCount),
	}
}

// replayReportAttributes returns the safe span attributes recorded on the
// root patchproof.replay span once the replay report is available.
func replayReportAttributes(report evidence.ReplayReport) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("patchproof.run_id", report.RunID),
		attribute.String("patchproof.schema_version", report.SchemaVersion),
		attribute.String("git.base_commit", report.OriginalResolvedBaseCommit),
		attribute.String("git.head_commit", report.OriginalResolvedHeadCommit),
		attribute.String("verification.status", report.Verification.Status),
		attribute.Int("verification.exit_code", report.Verification.ExitCode),
		attribute.String("policy.status", report.Policy.Status),
		attribute.Int("policy.warning_count", report.Policy.WarningCount),
		attribute.Int("policy.error_count", report.Policy.ErrorCount),
		attribute.String("replay.status", report.Status),
	}
}

// policyFindingEventName returns the safe span event name for a policy
// finding based on its severity, without including the finding message.
func policyFindingEventName(severity string) string {
	if severity == "error" {
		return "policy error"
	}
	return "policy warning"
}
