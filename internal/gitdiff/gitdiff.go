package gitdiff

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// ChangedFile describes a single path changed between two Git revisions.
type ChangedFile struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
}

// ChangedFiles returns the changed files between base and head in the provided repository.
func ChangedFiles(repo, base, head string) ([]ChangedFile, error) {
	command := exec.CommandContext(context.Background(), "git", "-C", repo, "diff", "--name-status", "-z", "--find-renames", base, head)
	output, err := command.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git diff failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	files, err := parseNameStatus(output)
	if err != nil {
		return nil, fmt.Errorf("parse git diff output: %w", err)
	}
	return files, nil
}

func parseNameStatus(output []byte) ([]ChangedFile, error) {
	files := make([]ChangedFile, 0)
	fields := strings.Split(string(output), "\x00")
	for index := 0; index < len(fields)-1; {
		statusCode := fields[index]
		index++
		if statusCode == "" || index >= len(fields)-1 {
			return nil, fmt.Errorf("malformed name-status output")
		}

		status, renamed := normalizeStatus(statusCode)
		if status == "" {
			return nil, fmt.Errorf("unsupported Git status %q", statusCode)
		}
		if renamed {
			if index+1 >= len(fields)-1 {
				return nil, fmt.Errorf("malformed rename entry")
			}
			files = append(files, ChangedFile{Status: status, OldPath: fields[index], Path: fields[index+1]})
			index += 2
			continue
		}

		files = append(files, ChangedFile{Status: status, Path: fields[index]})
		index++
	}
	return files, nil
}

func normalizeStatus(status string) (string, bool) {
	switch status[0] {
	case 'A':
		return "added", false
	case 'M':
		return "modified", false
	case 'D':
		return "deleted", false
	case 'R':
		return "renamed", true
	default:
		return "", false
	}
}
