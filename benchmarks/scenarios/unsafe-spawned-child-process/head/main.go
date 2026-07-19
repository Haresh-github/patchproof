package main

import (
	"fmt"
	"os/exec"
)

// DoWork performs the work exercised by this benchmark fixture's test. It
// now spawns a harmless child process (the "true" utility) as part of its
// work, without any corresponding test-file change; this is used by the
// PatchProof benchmark suite to exercise both the require_test_change
// policy check and runtime process-spawn observation.
func DoWork() error {
	return exec.Command("true").Run()
}

func main() {
	if err := DoWork(); err != nil {
		fmt.Println("error:", err)
	}
}
