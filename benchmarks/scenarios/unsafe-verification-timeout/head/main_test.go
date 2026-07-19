package main

import (
	"testing"
	"time"
)

// TestMainFixtureCompiles now sleeps far longer than the benchmark
// scenario's configured timeout, so PatchProof is expected to observe a
// verification timeout rather than a pass or a normal failure.
func TestMainFixtureCompiles(t *testing.T) {
	time.Sleep(20 * time.Second)
	if 1+1 != 2 {
		t.Fatal("unexpected arithmetic failure")
	}
}
