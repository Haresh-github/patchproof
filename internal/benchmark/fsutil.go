package benchmark

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// copyDirTree recursively copies the contents of src into dst. It reads
// every source file rather than opening it for writing, so the original
// fixture tree is never modified.
func copyDirTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("read fixture directory %q: %w", src, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("fixture path %q is not a directory", src)
	}
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(src, path)
		if relErr != nil {
			return relErr
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

// copyFile copies a single file, preserving its permission bits.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read fixture file %q: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create directory for %q: %w", dst, err)
	}
	mode := os.FileMode(0o644)
	if info, statErr := os.Stat(src); statErr == nil {
		mode = info.Mode()
	}
	return os.WriteFile(dst, data, mode)
}

// clearWorkingTree removes every entry in dir except ".git", so a
// subsequent copyDirTree call can materialize a different fixture snapshot
// (for example, the "head" state after the "base" state has been
// committed).
func clearWorkingTree(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read working tree %q: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.Name() == ".git" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return fmt.Errorf("clear working tree entry %q: %w", entry.Name(), err)
		}
	}
	return nil
}

// replaceDirTree clears dir's working tree (preserving ".git") and
// repopulates it from src.
func replaceDirTree(dir, src string) error {
	if err := clearWorkingTree(dir); err != nil {
		return err
	}
	return copyDirTree(src, dir)
}
