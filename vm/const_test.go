package vm_test

import "testing"

// TestConstDeclarations covers compile-time constant bindings.
func TestConstDeclarations(t *testing.T) {
	expectRun(t, `const x = 40 + 2; out = x`, nil, 42)
	expectRun(t, `const s = "a" + "b"; out = s`, nil, "ab")
	expectRun(t, `const n = -3; out = n`, nil, -3)
	expectRun(t, `const c = ^1; out = c`, nil, -2)
	expectRun(t, `const b = true && 5; out = b`, nil, 5)
	expectRun(t, `const x = 1 < 2; out = x`, nil, true)
	expectRun(t, `const x = 1 == 1; out = x`, nil, true)

	// Grouped constants may refer to earlier entries.
	expectRun(t, `
const (
	a = 1
	b = a + 1
)
out = [a, b]`, nil, ARR{1, 2})

	// Constants can be local to a function.
	expectRun(t, `
f := func() {
	const x = 2
	return x
}
out = f()`, nil, 2)

	// Shadowing a constant with a new variable in an inner block is allowed.
	expectRun(t, `
const x = 1
f := func() {
	x := 2
	return x
}
out = f()`, nil, 2)
}

// TestConstErrors covers immutability and the constant-expression surface.
func TestConstErrors(t *testing.T) {
	expectError(t, `const x = 1; x = 2`, nil, "cannot assign to constant")
	expectError(t, `const x = 1; x := 2`, nil, "cannot assign to constant")
	expectError(t, `const x = 1; x += 1`, nil, "cannot assign to constant")
	expectError(t, `const x = 1; x++`, nil, "cannot assign to constant")
	expectError(t, `const x = 1; x, y = 2, 3`, nil, "cannot assign to constant")

	// Initializers must be constant expressions.
	expectError(t, `const x = f()`, nil, "not a constant expression")
	expectError(t, `y := 1; const x = y`, nil, "'y' is not a constant")
	expectError(t, `const x = 1 + "a"`, nil, "const initializer")
	expectError(t, `const x = 1 / 0`, nil, "division by zero")
	expectError(t, `
const (
	a = b + 1
	b = 1
)`, nil, "'b' is not a constant")
}
