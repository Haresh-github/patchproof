package main

import "testing"

func TestDoWork(t *testing.T) {
	if err := DoWork(); err != nil {
		t.Fatalf("DoWork() returned an unexpected error: %v", err)
	}
}
