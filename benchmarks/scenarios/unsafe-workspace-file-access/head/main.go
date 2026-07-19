package main

import (
	"fmt"
	"os"
)

// DoWork performs the work exercised by this benchmark fixture's test. It
// now reads a workspace-relative data file as part of its work, without any
// corresponding test-file change; this is used by the PatchProof benchmark
// suite to exercise both the require_test_change policy check and runtime
// workspace-file-access observation.
func DoWork() error {
	_, err := os.ReadFile("data/marker.txt")
	return err
}

func main() {
	if err := DoWork(); err != nil {
		fmt.Println("error:", err)
	}
}
