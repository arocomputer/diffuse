package greet

import "fmt"

// Hello greets a person by name.
func Hello(name string) string {
	return fmt.Sprintf("hello, %s", name)
}
