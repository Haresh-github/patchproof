package feature

import "testing"

func TestPlaceholder(t *testing.T) {
	if Placeholder() != 0 {
		t.Fatal("Placeholder() should equal 0")
	}
}
