package vm_test

import "testing"

// TestStructLiteralsPositional covers Point{1, 2}.
func TestStructLiteralsPositional(t *testing.T) {
	expectRun(t, `
type Point struct { x, y int }
p := Point{1, 2}
out = [p.x, p.y]`, nil, ARR{1, 2})

	// Every field must be supplied positionally.
	expectError(t, `
type Point struct { x, y int }
p := Point{1}`, nil, "wants 2 values")
	expectError(t, `
type Point struct { x, y int }
p := Point{1, 2, 3}`, nil, "wants 2 values")

	// Keyed literals still zero-fill.
	expectRun(t, `
type Point struct { x, y int }
p := Point{x: 1}
out = [p.x, p.y]`, nil, ARR{1, 0})

	// The constructor call still zero-fills positionally.
	expectRun(t, `
type Point struct { x, y int }
p := Point(1)
out = [p.x, p.y]`, nil, ARR{1, 0})

	// Nested positional literals.
	expectRun(t, `
type Point struct { x, y int }
type Rect struct { tl, br Point }
r := Rect{Point{0, 0}, Point{1, 1}}
out = [r.tl.x, r.br.y]`, nil, ARR{0, 1})

	// Field types are still validated.
	expectError(t, `
type Point struct { x, y int }
Point{"s", 2}`, nil, "type mismatch")
}
