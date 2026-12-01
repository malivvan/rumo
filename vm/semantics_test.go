package vm_test

import "testing"

// TestLoopCaptureByReference pins rumo's capture model: closures created in a
// loop share the loop variable (no Go 1.22 per-iteration copies).
func TestLoopCaptureByReference(t *testing.T) {
	expectRun(t, `
fns := []
for i := 0; i < 3; i++ {
	fns = append(fns, func() { return i })
}
out = [fns[0](), fns[1](), fns[2]()]`, nil, ARR{3, 3, 3})
}

// TestStringRuneByteSemantics pins rumo's string model: indexing/iteration is
// by rune, while len and slicing use bytes.
func TestStringRuneByteSemantics(t *testing.T) {
	expectRun(t, `
s := "éa"
out = [s[0], s[1], len(s), s[0:2], is_undefined(s[2])]`,
		nil, ARR{'é', 'a', 3, "é", true})
}

// TestMixedShortDeclaration covers Go's mixed := rule.
func TestMixedShortDeclaration(t *testing.T) {
	expectRun(t, `x := 1; x, y := 2, 3; out = [x, y]`, nil, ARR{2, 3})
	expectRun(t, `var v int; v, y := 5, 6; out = [v, y]`, nil, ARR{5, 6})

	// Two-result bindings follow the same rule.
	expectRun(t, `
var v int
c := chan(1)
c <- 7
v, ok := <-c
out = [v, ok]`, nil, ARR{7, true})
	expectRun(t, `
m := {a: 1}
var v int
v, ok := m["a"]
out = [v, ok]`, nil, ARR{1, true})

	// At least one name must be new.
	expectError(t, `x := 1; y := 2; x, y := 3, 4`, nil, "redeclared in this block")
	expectError(t, `x := 1; x, _ := 2, 3`, nil, "redeclared in this block")
	expectError(t, `x := 1; x := 2`, nil, "redeclared in this block")

	// Existing declared types are still validated on a mixed :=.
	expectError(t, `var v int; v, y := "s", 6`, nil, "type mismatch")

	// Constants cannot be assigned by a mixed :=.
	expectError(t, `const c = 1; c, y := 2, 3`, nil, "cannot assign to constant")
}
