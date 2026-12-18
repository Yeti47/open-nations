package main

import "testing"

// TestAppendTypedSingleByte: ä is one byte (0xE4), as the original stores
// and draws it, not the two UTF-8 bytes string(rune) would give.
func TestAppendTypedSingleByte(t *testing.T) {
	got := appendTyped("M", []rune{'ü', 'n', 'c', 'h', 'e', 'n', '€', '\n'}, 30)
	if want := "M\xfcnchen"; got != want {
		t.Fatalf("appendTyped = %q, want %q", got, want)
	}
	if got := appendTyped("abc", []rune{'d', 'e'}, 4); got != "abcd" {
		t.Fatalf("limit: %q", got)
	}
}
