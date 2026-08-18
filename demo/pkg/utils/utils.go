package utils

import "strconv"

// Atoi parses s, returning fallback when s is empty or invalid.
func Atoi(s string, fallback int) int {
	if s == "" {
		return fallback
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return fallback
}
