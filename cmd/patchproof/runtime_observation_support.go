package main

import (
	"flag"

	"go.opentelemetry.io/otel/attribute"

	"patchproof/internal/evidence"
	"patchproof/internal/runner"
	"patchproof/internal/runtimeobs"
)

// observedRunOutput is the JSON shape printed by the run command when
// --observe-runtime is set: the same runner.Result fields as an unobserved
// run, plus a sibling runtime_observation object.
type observedRunOutput struct {
	runner.Result
	RuntimeObservation *runtimeobs.Observation `json:"runtime_observation,omitempty"`
}

// registerRuntimeObservationFlag registers the optional --observe-runtime
// flag shared by the run and verify commands. Runtime observation is
// disabled by default; existing behavior is unchanged unless the flag is
// explicitly set.
func registerRuntimeObservationFlag(flags *flag.FlagSet) *bool {
	return flags.Bool("observe-runtime", false, "optionally observe container runtime behavior (processes, file access, network attempts) via strace")
}

// toEvidenceRuntimeObservation converts the runtimeobs package's observation
// view into the evidence package's exported type.
func toEvidenceRuntimeObservation(o runtimeobs.Observation) evidence.RuntimeObservation {
	executablePaths := make([]evidence.RuntimeExecutablePath, 0, len(o.ProcessSummary.UniqueExecutablePaths))
	for _, entry := range o.ProcessSummary.UniqueExecutablePaths {
		executablePaths = append(executablePaths, evidence.RuntimeExecutablePath{Path: entry.Path, Count: entry.Count})
	}
	workspaceFiles := make([]evidence.RuntimeWorkspaceFile, 0, len(o.FileSummary.WorkspaceFiles))
	for _, entry := range o.FileSummary.WorkspaceFiles {
		workspaceFiles = append(workspaceFiles, evidence.RuntimeWorkspaceFile{Path: entry.Path, Count: entry.Count})
	}
	systemPathCategories := make([]evidence.RuntimeSystemPathCategory, 0, len(o.FileSummary.SystemPathCategories))
	for _, entry := range o.FileSummary.SystemPathCategories {
		systemPathCategories = append(systemPathCategories, evidence.RuntimeSystemPathCategory{Category: entry.Category, Count: entry.Count})
	}
	connectionAttempts := make([]evidence.RuntimeNetworkAttempt, 0, len(o.NetworkSummary.ConnectionAttempts))
	for _, entry := range o.NetworkSummary.ConnectionAttempts {
		connectionAttempts = append(connectionAttempts, evidence.RuntimeNetworkAttempt{
			Family:          entry.Family,
			Port:            entry.Port,
			Result:          entry.Result,
			DestinationHash: entry.DestinationHash,
			Count:           entry.Count,
		})
	}
	return evidence.RuntimeObservation{
		Enabled: o.Enabled,
		Backend: o.Backend,
		Status:  o.Status,
		ProcessSummary: evidence.RuntimeProcessSummary{
			TotalTracedProcesses:  o.ProcessSummary.TotalTracedProcesses,
			UniqueExecutablePaths: executablePaths,
			TotalProcessEvents:    o.ProcessSummary.TotalProcessEvents,
		},
		FileSummary: evidence.RuntimeFileSummary{
			WorkspaceFiles:       workspaceFiles,
			SystemPathCategories: systemPathCategories,
			TotalFileEvents:      o.FileSummary.TotalFileEvents,
		},
		NetworkSummary: evidence.RuntimeNetworkSummary{
			ConnectionAttempts: connectionAttempts,
			TotalNetworkEvents: o.NetworkSummary.TotalNetworkEvents,
		},
		ParseWarningCount: o.ParseWarningCount,
	}
}

// fromEvidenceRuntimeObservation converts a previously recorded evidence
// runtime observation back into the runtimeobs package's type, so that a
// replay run can compare its fresh observation against the original.
func fromEvidenceRuntimeObservation(e evidence.RuntimeObservation) runtimeobs.Observation {
	executablePaths := make([]runtimeobs.ExecutablePathCount, 0, len(e.ProcessSummary.UniqueExecutablePaths))
	for _, entry := range e.ProcessSummary.UniqueExecutablePaths {
		executablePaths = append(executablePaths, runtimeobs.ExecutablePathCount{Path: entry.Path, Count: entry.Count})
	}
	workspaceFiles := make([]runtimeobs.WorkspaceFileCount, 0, len(e.FileSummary.WorkspaceFiles))
	for _, entry := range e.FileSummary.WorkspaceFiles {
		workspaceFiles = append(workspaceFiles, runtimeobs.WorkspaceFileCount{Path: entry.Path, Count: entry.Count})
	}
	systemPathCategories := make([]runtimeobs.SystemPathCategoryCount, 0, len(e.FileSummary.SystemPathCategories))
	for _, entry := range e.FileSummary.SystemPathCategories {
		systemPathCategories = append(systemPathCategories, runtimeobs.SystemPathCategoryCount{Category: entry.Category, Count: entry.Count})
	}
	connectionAttempts := make([]runtimeobs.NetworkAttempt, 0, len(e.NetworkSummary.ConnectionAttempts))
	for _, entry := range e.NetworkSummary.ConnectionAttempts {
		connectionAttempts = append(connectionAttempts, runtimeobs.NetworkAttempt{
			Family:          entry.Family,
			Port:            entry.Port,
			Result:          entry.Result,
			DestinationHash: entry.DestinationHash,
			Count:           entry.Count,
		})
	}
	return runtimeobs.Observation{
		Enabled: e.Enabled,
		Backend: e.Backend,
		Status:  e.Status,
		ProcessSummary: runtimeobs.ProcessSummary{
			TotalTracedProcesses:  e.ProcessSummary.TotalTracedProcesses,
			UniqueExecutablePaths: executablePaths,
			TotalProcessEvents:    e.ProcessSummary.TotalProcessEvents,
		},
		FileSummary: runtimeobs.FileSummary{
			WorkspaceFiles:       workspaceFiles,
			SystemPathCategories: systemPathCategories,
			TotalFileEvents:      e.FileSummary.TotalFileEvents,
		},
		NetworkSummary: runtimeobs.NetworkSummary{
			ConnectionAttempts: connectionAttempts,
			TotalNetworkEvents: e.NetworkSummary.TotalNetworkEvents,
		},
		ParseWarningCount: e.ParseWarningCount,
	}
}

// runtimeObservationAttributes returns exactly the safe span attributes
// recorded on the "runtime.observe" span: counts and status only, never raw
// paths, destinations, or trace content.
func runtimeObservationAttributes(o runtimeobs.Observation) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.Int("runtime.process_count", o.ProcessSummary.TotalTracedProcesses),
		attribute.Int("runtime.unique_executable_count", len(o.ProcessSummary.UniqueExecutablePaths)),
		attribute.Int("runtime.workspace_file_count", len(o.FileSummary.WorkspaceFiles)),
		attribute.Int("runtime.network_attempt_count", len(o.NetworkSummary.ConnectionAttempts)),
		attribute.String("runtime.observation_status", o.Status),
	}
}
