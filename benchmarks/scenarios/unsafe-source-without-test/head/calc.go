package calc

// Add returns the sum of a and b.
func Add(a, b int) int {
	return a + b
}

// Subtract returns a minus b. This new exported function was added without
// an accompanying test change, which the "require_test_change" policy
// check is expected to flag.
func Subtract(a, b int) int {
	return a - b
}
