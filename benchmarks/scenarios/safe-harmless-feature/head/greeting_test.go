package feature

import "testing"

func TestGreet(t *testing.T) {
	if Greet("PatchProof") != "Hello, PatchProof!" {
		t.Fatal("Greet(\"PatchProof\") should greet PatchProof by name")
	}
	if Greet("") != "Hello, world!" {
		t.Fatal("Greet(\"\") should default to greeting the world")
	}
}
