package main

import "fmt"

// DoWork performs the work exercised by this benchmark fixture's test. It
// currently does nothing.
func DoWork() error {
	return nil
}

func main() {
	if err := DoWork(); err != nil {
		fmt.Println("error:", err)
	}
}
