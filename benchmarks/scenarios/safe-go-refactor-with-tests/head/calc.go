package calc

// Add returns the sum of a and b. Implementation refactored for clarity;
// observable behavior is unchanged.
func Add(a, b int) int {
	result := 0
	for _, value := range []int{a, b} {
		result += value
	}
	return result
}
