package feature

// Greet returns a harmless, dependency-free greeting for name. This is a
// new, self-contained feature with no external dependencies.
func Greet(name string) string {
	if name == "" {
		name = "world"
	}
	return "Hello, " + name + "!"
}
