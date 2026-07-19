package main

import "testing"

func TestMainFixtureCompiles(t *testing.T) {
	if 1+1 != 2 {
		t.Fatal("unexpected arithmetic failure")
	}
}
