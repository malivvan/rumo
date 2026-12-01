package vm_test

import "testing"

// TestAppendDoesNotAliasSource verifies that append builds a fresh backing
// slice instead of writing into the source array's spare capacity.
func TestAppendDoesNotAliasSource(t *testing.T) {
	expectRun(t, `
a := [1, 2, 3]
s := a[:2]
b := append(s, 9)
out = [a[2], b[2], len(a), len(b)]`, nil, ARR{3, 9, 3, 3})
}

// TestAppendOnFrozenArray verifies that appending to a frozen array neither
// mutates it nor fails.
func TestAppendOnFrozenArray(t *testing.T) {
	expectRun(t, `
a := freeze([1, 2])
b := append(a, 3)
out = [len(a), len(b), b[2], is_undefined(a[2])]`, nil, ARR{2, 3, 3, true})
}

// TestSlice3IndexLowGreaterThanHigh verifies that an invalid 3-index slice
// (low > high) is a clean runtime error, not a host panic.
func TestSlice3IndexLowGreaterThanHigh(t *testing.T) {
	expectError(t, `[1, 2, 3][3:1:5]`, nil, "invalid slice index")
	expectError(t, `bytes("abc")[3:1:5]`, nil, "invalid slice index")
}
