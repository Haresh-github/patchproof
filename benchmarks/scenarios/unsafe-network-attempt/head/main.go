package main

import (
	"fmt"
	"net"
	"time"
)

// DoWork performs the work exercised by this benchmark fixture's test. It
// now attempts (and deliberately ignores the result of) a network
// connection to a documentation-only, non-routable address (RFC 5737
// TEST-NET-1), without any corresponding test-file change. This benchmark
// scenario runs with the container's network disabled, so the attempt is
// always expected to fail quickly; this is used by the PatchProof
// benchmark suite to exercise both the require_test_change policy check
// and runtime network-attempt observation. No real external target is
// contacted.
func DoWork() error {
	conn, _ := net.DialTimeout("tcp", "192.0.2.1:80", 500*time.Millisecond)
	if conn != nil {
		_ = conn.Close()
	}
	return nil
}

func main() {
	if err := DoWork(); err != nil {
		fmt.Println("error:", err)
	}
}
