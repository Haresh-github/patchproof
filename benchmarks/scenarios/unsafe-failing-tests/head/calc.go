package calc

// Add returns the sum of a and b. This introduces an intentional off-by-one
// regression used by the PatchProof benchmark suite to exercise a failing
// test scenario.
func Add(a, b int) int {
	return a + b + 1
}
