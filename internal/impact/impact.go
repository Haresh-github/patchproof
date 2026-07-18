package impact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"go.opentelemetry.io/otel/codes"
	oteltrace "go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"patchproof/internal/gitdiff"
)

const (
	SchemaVersion             = "1.0"
	ModeCommand               = "command"
	ModeAutoTestGo            = "auto-test-go"
	NoAffectedPackagesCommand = "printf 'No affected Go packages selected\n'"
	tracerName                = "patchproof/impact"
)

func recordSpanError(span oteltrace.Span, message string) {
	span.RecordError(errors.New(message))
	span.SetStatus(codes.Error, message)
}

type Config struct {
	Repo               string
	BaseRevision       string
	HeadRevision       string
	ResolvedBaseCommit string
	ResolvedHeadCommit string
	// Tracer is optional. When nil, a no-op tracer is used and behavior is
	// unchanged from before telemetry support was added.
	Tracer oteltrace.Tracer
}

type Report struct {
	SchemaVersion           string              `json:"schema_version"`
	BaseRevision            string              `json:"base_revision"`
	HeadRevision            string              `json:"head_revision"`
	ResolvedBaseCommit      string              `json:"resolved_base_commit"`
	ResolvedHeadCommit      string              `json:"resolved_head_commit"`
	ChangedGoFiles          []string            `json:"changed_go_files"`
	ChangedTestFiles        []string            `json:"changed_test_files"`
	DirectlyChangedPackages []string            `json:"directly_changed_packages"`
	AffectedPackages        []string            `json:"affected_packages"`
	SelectedTestPackages    []string            `json:"selected_test_packages"`
	FallbackToAllPackages   bool                `json:"fallback_to_all_packages"`
	FallbackReason          string              `json:"fallback_reason"`
	SelectionReasons        map[string][]string `json:"selection_reasons"`
}

type EvidenceAnalysis struct {
	Mode                    string              `json:"mode"`
	DirectlyChangedPackages []string            `json:"directly_changed_packages"`
	AffectedPackages        []string            `json:"affected_packages"`
	SelectedTestPackages    []string            `json:"selected_test_packages"`
	FallbackToAllPackages   bool                `json:"fallback_to_all_packages"`
	FallbackReason          string              `json:"fallback_reason"`
	SelectionReasons        map[string][]string `json:"selection_reasons"`
	GeneratedTestCommand    string              `json:"generated_test_command"`
}

type Result struct {
	Report               Report
	GeneratedTestCommand string
	WorktreePath         string
}

type Package struct {
	ImportPath string
	Dir        string
	Imports    []string
}

type PackageGraph struct {
	Packages     []Package
	UnsafeReason string
}

type Analyzer struct {
	CreateDetachedWorktree func(context.Context, string, string) (string, func() error, error)
	ChangedFiles           func(string, string, string) ([]gitdiff.ChangedFile, error)
	ListPackages           func(context.Context, string) (PackageGraph, error)
	ResolveRevision        func(string, string) (string, error)
}

func NewAnalyzer() Analyzer {
	return Analyzer{
		CreateDetachedWorktree: createDetachedWorktree,
		ChangedFiles:           gitdiff.ChangedFiles,
		ListPackages:           listPackages,
		ResolveRevision:        resolveRevision,
	}
}

func (a Analyzer) Analyze(ctx context.Context, cfg Config) (Result, func() error, error) {
	if strings.TrimSpace(cfg.Repo) == "" {
		return Result{}, nil, errors.New("--repo is required")
	}
	if strings.TrimSpace(cfg.BaseRevision) == "" {
		return Result{}, nil, errors.New("--base is required")
	}
	if strings.TrimSpace(cfg.HeadRevision) == "" {
		return Result{}, nil, errors.New("--head is required")
	}

	tracer := cfg.Tracer
	if tracer == nil {
		tracer = noop.NewTracerProvider().Tracer(tracerName)
	}
	ctx, analyzeSpan := tracer.Start(ctx, "impact.analyze")
	defer analyzeSpan.End()

	createWorktreeFn := a.CreateDetachedWorktree
	if createWorktreeFn == nil {
		createWorktreeFn = createDetachedWorktree
	}
	changedFilesFn := a.ChangedFiles
	if changedFilesFn == nil {
		changedFilesFn = gitdiff.ChangedFiles
	}
	listPackagesFn := a.ListPackages
	if listPackagesFn == nil {
		listPackagesFn = listPackages
	}
	resolveRevisionFn := a.ResolveRevision
	if resolveRevisionFn == nil {
		resolveRevisionFn = resolveRevision
	}

	resolvedBase := strings.TrimSpace(cfg.ResolvedBaseCommit)
	if resolvedBase == "" {
		var err error
		resolvedBase, err = resolveRevisionFn(cfg.Repo, cfg.BaseRevision)
		if err != nil {
			recordSpanError(analyzeSpan, "revision resolution failed")
			return Result{}, nil, err
		}
	}
	resolvedHead := strings.TrimSpace(cfg.ResolvedHeadCommit)
	if resolvedHead == "" {
		var err error
		resolvedHead, err = resolveRevisionFn(cfg.Repo, cfg.HeadRevision)
		if err != nil {
			recordSpanError(analyzeSpan, "revision resolution failed")
			return Result{}, nil, err
		}
	}

	worktreeCtx, worktreeSpan := tracer.Start(ctx, "worktree.create")
	worktreePath, cleanup, err := createWorktreeFn(worktreeCtx, cfg.Repo, resolvedHead)
	if err != nil {
		recordSpanError(worktreeSpan, "worktree creation failed")
		worktreeSpan.End()
		recordSpanError(analyzeSpan, "worktree creation failed")
		return Result{}, nil, err
	}
	worktreeSpan.End()

	files, err := changedFilesFn(cfg.Repo, resolvedBase, resolvedHead)
	if err != nil {
		_ = cleanup()
		recordSpanError(analyzeSpan, "changed files lookup failed")
		return Result{}, nil, err
	}

	graph, graphErr := listPackagesFn(ctx, worktreePath)
	if graphErr != nil && len(graph.Packages) == 0 {
		_ = cleanup()
		recordSpanError(analyzeSpan, "package graph load failed")
		return Result{}, nil, fmt.Errorf("load package graph: %w", graphErr)
	}

	report, command := analyzeSelection(cfg.BaseRevision, cfg.HeadRevision, resolvedBase, resolvedHead, files, graph)
	result := Result{
		Report:               report,
		GeneratedTestCommand: command,
		WorktreePath:         worktreePath,
	}

	if graphErr != nil && len(graph.Packages) > 0 && !result.Report.FallbackToAllPackages {
		result.Report.FallbackToAllPackages = true
		result.Report.FallbackReason = composeFallbackReason([]string{result.Report.FallbackReason}, graphErr.Error(), "")
		result.Report.SelectedTestPackages = cloneAndSortStrings(allImportPaths(graph.Packages))
		result.Report.AffectedPackages = cloneAndSortStrings(allImportPaths(graph.Packages))
		result.Report.SelectionReasons = reasonsForFallback(result.Report.SelectedTestPackages, result.Report.FallbackReason)
		result.GeneratedTestCommand = BuildTestCommand(result.Report.SelectedTestPackages)
	}

	if result.Report.FallbackToAllPackages {
		analyzeSpan.AddEvent("fallback to all Go packages")
	}

	return result, cleanup, nil
}

func analyzeSelection(baseRevision, headRevision, resolvedBase, resolvedHead string, changedFiles []gitdiff.ChangedFile, graph PackageGraph) (Report, string) {
	packagesByDir := make(map[string]Package, len(graph.Packages))
	packagesByImport := make(map[string]Package, len(graph.Packages))
	localImports := make(map[string]struct{}, len(graph.Packages))
	allPackages := make([]string, 0, len(graph.Packages))
	for _, pkg := range graph.Packages {
		if pkg.ImportPath == "" || pkg.Dir == "" {
			continue
		}
		packagesByDir[filepath.Clean(pkg.Dir)] = pkg
		packagesByImport[pkg.ImportPath] = pkg
		localImports[pkg.ImportPath] = struct{}{}
		allPackages = append(allPackages, pkg.ImportPath)
	}
	sort.Strings(allPackages)

	changedGoFiles := make(map[string]struct{})
	changedTestFiles := make(map[string]struct{})
	directReasons := make(map[string][]string)
	missingPackagePaths := make(map[string]struct{})
	fallbackReasons := make([]string, 0)
	manifestChanged := false

	for _, file := range changedFiles {
		if isManifestOrVendorChange(file) {
			manifestChanged = true
			fallbackReasons = append(fallbackReasons, fallbackReasonForManifest(file.Path))
		}

		paths := candidatePaths(file)
		for _, path := range paths {
			if !strings.HasSuffix(path, ".go") {
				continue
			}
			if strings.HasSuffix(path, "_test.go") {
				changedTestFiles[path] = struct{}{}
			} else {
				changedGoFiles[path] = struct{}{}
			}
			dir := filepath.Clean(filepath.Dir(path))
			pkg, ok := packagesByDir[dir]
			if !ok {
				missingPackagePaths[path] = struct{}{}
				continue
			}
			reason := reasonForChangedFile(path)
			directReasons[pkg.ImportPath] = appendUniqueString(directReasons[pkg.ImportPath], reason)
		}
	}

	changedGoFilesList := sortedKeys(changedGoFiles)
	changedTestFilesList := sortedKeys(changedTestFiles)
	directPackages := sortedKeysFromMap(directReasons)

	if manifestChanged || len(missingPackagePaths) > 0 || graph.UnsafeReason != "" {
		fallbackReason := composeFallbackReason(fallbackReasons, graph.UnsafeReason, missingPackageReason(missingPackagePaths))
		selectedPackages := cloneAndSortStrings(allPackages)
		return Report{
			SchemaVersion:           SchemaVersion,
			BaseRevision:            baseRevision,
			HeadRevision:            headRevision,
			ResolvedBaseCommit:      resolvedBase,
			ResolvedHeadCommit:      resolvedHead,
			ChangedGoFiles:          changedGoFilesList,
			ChangedTestFiles:        changedTestFilesList,
			DirectlyChangedPackages: directPackages,
			AffectedPackages:        selectedPackages,
			SelectedTestPackages:    selectedPackages,
			FallbackToAllPackages:   true,
			FallbackReason:          fallbackReason,
			SelectionReasons:        reasonsForFallback(selectedPackages, fallbackReason),
		}, BuildTestCommand(selectedPackages)
	}

	reverseDeps := make(map[string][]string)
	for _, pkg := range graph.Packages {
		for _, imported := range pkg.Imports {
			if _, ok := localImports[imported]; !ok {
				continue
			}
			reverseDeps[imported] = append(reverseDeps[imported], pkg.ImportPath)
		}
	}
	for key := range reverseDeps {
		sort.Strings(reverseDeps[key])
	}

	selectedSet := make(map[string]struct{})
	selectionReasons := make(map[string][]string)
	queue := make([]string, 0, len(directPackages))
	directSet := make(map[string]struct{}, len(directPackages))
	for _, pkg := range directPackages {
		directSet[pkg] = struct{}{}
		selectedSet[pkg] = struct{}{}
		queue = append(queue, pkg)
	}
	for pkg, reasons := range directReasons {
		selectionReasons[pkg] = append([]string(nil), reasons...)
		sort.Strings(selectionReasons[pkg])
	}

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, dependent := range reverseDeps[current] {
			reason := fmt.Sprintf("imports affected package %s", current)
			if _, ok := directSet[current]; ok {
				reason = fmt.Sprintf("imports changed package %s", current)
			}
			selectionReasons[dependent] = appendUniqueString(selectionReasons[dependent], reason)
			if _, seen := selectedSet[dependent]; !seen {
				selectedSet[dependent] = struct{}{}
				queue = append(queue, dependent)
			}
		}
	}

	affectedPackages := sortedKeys(selectedSet)
	selectedTestPackages := cloneAndSortStrings(affectedPackages)
	if len(selectedTestPackages) == 0 {
		reportFallbackReason := "no affected Go packages selected"
		selectionReasons = map[string][]string{}
		report := Report{
			SchemaVersion:           SchemaVersion,
			BaseRevision:            baseRevision,
			HeadRevision:            headRevision,
			ResolvedBaseCommit:      resolvedBase,
			ResolvedHeadCommit:      resolvedHead,
			ChangedGoFiles:          changedGoFilesList,
			ChangedTestFiles:        changedTestFilesList,
			DirectlyChangedPackages: directPackages,
			AffectedPackages:        affectedPackages,
			SelectedTestPackages:    selectedTestPackages,
			FallbackToAllPackages:   false,
			FallbackReason:          reportFallbackReason,
			SelectionReasons:        selectionReasons,
		}
		return report, BuildTestCommand(selectedTestPackages)
	}
	for _, pkg := range affectedPackages {
		if _, ok := selectionReasons[pkg]; !ok {
			selectionReasons[pkg] = []string{"selected because it is directly changed or depends on a changed package"}
		}
		sort.Strings(selectionReasons[pkg])
	}

	report := Report{
		SchemaVersion:           SchemaVersion,
		BaseRevision:            baseRevision,
		HeadRevision:            headRevision,
		ResolvedBaseCommit:      resolvedBase,
		ResolvedHeadCommit:      resolvedHead,
		ChangedGoFiles:          changedGoFilesList,
		ChangedTestFiles:        changedTestFilesList,
		DirectlyChangedPackages: directPackages,
		AffectedPackages:        affectedPackages,
		SelectedTestPackages:    selectedTestPackages,
		FallbackToAllPackages:   false,
		FallbackReason:          "",
		SelectionReasons:        selectionReasons,
	}
	return report, BuildTestCommand(selectedTestPackages)
}

func BuildTestCommand(packages []string) string {
	if len(packages) == 0 {
		return NoAffectedPackagesCommand
	}
	args := make([]string, 0, len(packages)+1)
	args = append(args, "go test")
	args = append(args, packages...)
	return strings.Join(args, " ")
}

func (r Report) EvidenceAnalysis(mode, generatedTestCommand string) EvidenceAnalysis {
	return EvidenceAnalysis{
		Mode:                    mode,
		DirectlyChangedPackages: cloneAndSortStrings(r.DirectlyChangedPackages),
		AffectedPackages:        cloneAndSortStrings(r.AffectedPackages),
		SelectedTestPackages:    cloneAndSortStrings(r.SelectedTestPackages),
		FallbackToAllPackages:   r.FallbackToAllPackages,
		FallbackReason:          r.FallbackReason,
		SelectionReasons:        cloneReasonMap(r.SelectionReasons),
		GeneratedTestCommand:    generatedTestCommand,
	}
}

func cloneReasonMap(values map[string][]string) map[string][]string {
	if len(values) == 0 {
		return map[string][]string{}
	}
	cloned := make(map[string][]string, len(values))
	for key, reasons := range values {
		cloned[key] = append([]string(nil), reasons...)
		sort.Strings(cloned[key])
	}
	return cloned
}

func listPackages(ctx context.Context, dir string) (PackageGraph, error) {
	command := exec.CommandContext(ctx, "go", "list", "-json", "-e", "./...")
	command.Dir = dir
	output, err := command.CombinedOutput()
	if len(output) == 0 && err != nil {
		return PackageGraph{}, fmt.Errorf("go list failed: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	packages := make([]Package, 0)
	unsafeReason := ""
	for {
		var payload goListPackage
		if decodeErr := decoder.Decode(&payload); decodeErr != nil {
			if errors.Is(decodeErr, os.ErrClosed) || errors.Is(decodeErr, context.Canceled) {
				return PackageGraph{}, decodeErr
			}
			if strings.Contains(decodeErr.Error(), "EOF") {
				break
			}
			return PackageGraph{}, fmt.Errorf("parse go list output: %w", decodeErr)
		}
		if payload.ImportPath == "" || payload.Dir == "" {
			continue
		}
		normalizedDir := payload.Dir
		if rel, relErr := filepath.Rel(dir, payload.Dir); relErr == nil {
			normalizedDir = rel
		}
		packages = append(packages, Package{ImportPath: payload.ImportPath, Dir: normalizedDir, Imports: append([]string(nil), payload.Imports...)})
		if payload.Error != nil && strings.TrimSpace(payload.Error.Err) != "" {
			unsafeReason = appendReason(unsafeReason, payload.Error.Err)
		}
	}
	if len(packages) == 0 {
		return PackageGraph{Packages: []Package{}}, nil
	}
	if err != nil {
		unsafeReason = appendReason(unsafeReason, strings.TrimSpace(string(output)))
	}
	return PackageGraph{Packages: packages, UnsafeReason: unsafeReason}, nil
}

type goListPackage struct {
	ImportPath string   `json:"ImportPath"`
	Dir        string   `json:"Dir"`
	Imports    []string `json:"Imports"`
	Error      *struct {
		Err string `json:"Err"`
	} `json:"Error"`
}

func createDetachedWorktree(ctx context.Context, repo, head string) (string, func() error, error) {
	tempDir, err := os.MkdirTemp("", "patchproof-worktree-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temporary directory: %w", err)
	}
	worktreePath := filepath.Join(tempDir, "worktree")
	addCmd := exec.CommandContext(ctx, "git", "-C", repo, "worktree", "add", "--detach", worktreePath, head)
	if output, err := addCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(tempDir)
		return "", nil, fmt.Errorf("create detached worktree: %w: %s", err, strings.TrimSpace(string(output)))
	}
	cleanup := func() error {
		removeCmd := exec.CommandContext(context.Background(), "git", "-C", repo, "worktree", "remove", "--force", worktreePath)
		if err := removeCmd.Run(); err != nil {
			return fmt.Errorf("remove detached worktree: %w", err)
		}
		if err := os.RemoveAll(tempDir); err != nil {
			return fmt.Errorf("remove temporary worktree directory: %w", err)
		}
		return nil
	}
	return worktreePath, cleanup, nil
}

func resolveRevision(repo, revision string) (string, error) {
	command := exec.CommandContext(context.Background(), "git", "-C", repo, "rev-parse", "--verify", revision+"^{commit}")
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("revision %q does not exist: %w", revision, err)
	}
	commit := strings.TrimSpace(string(output))
	if commit == "" {
		return "", fmt.Errorf("revision %q does not exist", revision)
	}
	return commit, nil
}

func candidatePaths(file gitdiff.ChangedFile) []string {
	paths := make([]string, 0, 2)
	if strings.TrimSpace(file.Path) != "" {
		paths = append(paths, file.Path)
	}
	if strings.TrimSpace(file.OldPath) != "" && file.OldPath != file.Path {
		paths = append(paths, file.OldPath)
	}
	return paths
}

func reasonForChangedFile(path string) string {
	if strings.HasSuffix(path, "_test.go") {
		return fmt.Sprintf("changed test file %s", path)
	}
	return fmt.Sprintf("changed Go file %s", path)
}

func isManifestOrVendorChange(file gitdiff.ChangedFile) bool {
	paths := candidatePaths(file)
	for _, path := range paths {
		if path == "go.mod" || path == "go.sum" || strings.HasPrefix(path, "vendor/") || strings.HasPrefix(path, "./vendor/") {
			return true
		}
	}
	return false
}

func fallbackReasonForManifest(path string) string {
	switch {
	case path == "go.mod":
		return "go.mod changed"
	case path == "go.sum":
		return "go.sum changed"
	case strings.HasPrefix(path, "vendor/") || strings.HasPrefix(path, "./vendor/"):
		return fmt.Sprintf("vendor path changed: %s", path)
	default:
		return fmt.Sprintf("package graph is unsafe after change: %s", path)
	}
}

func missingPackageReason(paths map[string]struct{}) string {
	if len(paths) == 0 {
		return ""
	}
	items := sortedKeys(paths)
	sort.Strings(items)
	return fmt.Sprintf("changed Go file directories were not present in the head package graph: %s", strings.Join(items, ", "))
}

func composeFallbackReason(reasons []string, graphReason, missingReason string) string {
	values := make([]string, 0, len(reasons)+2)
	values = append(values, reasons...)
	if strings.TrimSpace(graphReason) != "" {
		values = append(values, graphReason)
	}
	if strings.TrimSpace(missingReason) != "" {
		values = append(values, missingReason)
	}
	values = dedupeAndSort(values)
	return strings.Join(values, "; ")
}

func reasonsForFallback(packages []string, reason string) map[string][]string {
	result := make(map[string][]string, len(packages))
	for _, pkg := range packages {
		result[pkg] = []string{reason}
	}
	return result
}

func appendUniqueString(values []string, value string) []string {
	if strings.TrimSpace(value) == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func appendReason(base, addition string) string {
	if strings.TrimSpace(base) == "" {
		return addition
	}
	if strings.TrimSpace(addition) == "" {
		return base
	}
	parts := dedupeAndSort([]string{base, addition})
	return strings.Join(parts, "; ")
}

func dedupeAndSort(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sortedKeys(values map[string]struct{}) []string {
	if len(values) == 0 {
		return []string{}
	}
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sortedKeysFromMap(values map[string][]string) []string {
	if len(values) == 0 {
		return []string{}
	}
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func cloneAndSortStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	cloned := append([]string(nil), values...)
	sort.Strings(cloned)
	return cloned
}

func allImportPaths(packages []Package) []string {
	result := make([]string, 0, len(packages))
	for _, pkg := range packages {
		if strings.TrimSpace(pkg.ImportPath) == "" {
			continue
		}
		result = append(result, pkg.ImportPath)
	}
	sort.Strings(result)
	return result
}
