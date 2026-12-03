// Package port is the Go port of `mathops.ts` (TypeScript).
package port

// Add is the port of `add` (mathops.ts:3): a JS number addition is a float64 addition.
func Add(a float64, b float64) (float64, error) {
	return a + b, nil
}

// Greet is the port of `greet` (mathops.ts:7).
func Greet(name string) (string, error) {
	return "Hello, " + name + "!", nil
}
