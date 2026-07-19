package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func writeJSONReport(path string, report Report) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	tempFile, err := os.CreateTemp(dir, "benchmark-results-*.json")
	if err != nil {
		return fmt.Errorf("create temporary results file: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	encoder := json.NewEncoder(tempFile)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("write results report: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary results file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace results file: %w", err)
	}
	return nil
}
