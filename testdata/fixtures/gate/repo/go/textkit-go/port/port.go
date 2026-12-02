// Package port is the hand-written Go port of textkit.py: the one file a person or an agent
// writes in a port module.
package port

import "errors"

// Shout appends an exclamation mark; the empty string is an error, as in the original.
func Shout(text string) (string, error) {
	if len(text) == 0 {
		return "", errors.New("ValueError: text must not be empty")
	}
	return text + "!", nil
}

// Grade turns a score into a band.
func Grade(score int64) (string, error) {
	if score < 0 {
		return "", errors.New("ValueError: score must not be negative")
	}
	if score >= 90 {
		return "excellent result", nil
	}
	if score >= 60 {
		return "passing result", nil
	}
	return "failing result", nil
}

// Half divides by two.
func Half(x float64) (float64, error) {
	return x / 2, nil
}
