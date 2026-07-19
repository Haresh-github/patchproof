package benchmark

import (
	"os"
	"path/filepath"
)

// writeTestFile writes content to path, creating any parent directories.
// It is a small helper shared across this package's test files.
func writeTestFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
