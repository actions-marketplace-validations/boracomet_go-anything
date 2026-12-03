// Package port is the Go port of `textops.py` (Python).
package port

import "strings"

// Exclaim is the port of `exclaim` (textops.py:4).
func Exclaim(text string) (string, error) {
	return text + "!", nil
}

// ReverseWords is the port of `reverse_words` (textops.py:8): split on single spaces, as
// `str.split(" ")` does, and join them back in reverse order.
func ReverseWords(text string) (string, error) {
	words := strings.Split(text, " ")
	for i, j := 0, len(words)-1; i < j; i, j = i+1, j-1 {
		words[i], words[j] = words[j], words[i]
	}
	return strings.Join(words, " "), nil
}
