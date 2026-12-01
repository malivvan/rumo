package vm_test

import "testing"

// TestVarGroups covers grouped var declarations at top level and in blocks.
func TestVarGroups(t *testing.T) {
	expectRun(t, `
var (
	x int
	y = 2
	z
)
out = [x, y, is_undefined(z)]`, nil, ARR{0, 2, true})

	// Grouped names and typed initialisers inside a group.
	expectRun(t, `var ( a, b int = 1, 2 ); out = a + b`, nil, 3)

	// A declared struct zero is still constructed inside a group.
	expectRun(t, `
type Point struct { x int }
var ( p Point )
out = p.x`, nil, 0)

	// Local groups in a function body.
	expectRun(t, `
f := func() {
	var ( a int = 3; b = 4 )
	return a + b
}
out = f()`, nil, 7)

	// Empty groups are allowed.
	expectRun(t, `var (); out = 1`, nil, 1)
}
