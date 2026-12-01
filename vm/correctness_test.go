package vm_test

import "testing"

// TestUserTypeStrictAssignment covers Part 0.1: declared user types are
// validated by identity at run time instead of accepting unrelated values.
func TestUserTypeStrictAssignment(t *testing.T) {
	expectRun(t, `
type Point struct { x, y int }
var p Point
p = Point{x: 1}
out = [p.x, p.y]`, nil, ARR{1, 0})

	expectError(t, `
type Point struct { x, y int }
var p Point
p = "str"`, nil, "type mismatch")

	expectError(t, `
type Point struct { x, y int }
var p Point
p = {x: 1}`, nil, "type mismatch")

	// A value alias delegates to its underlying type.
	expectRun(t, `
type Point struct { x, y int }
type Alias Point
var a Alias
a = Point{x: 2}
out = a.x`, nil, 2)
	expectError(t, `
type MyInt int
var m MyInt
m = "x"`, nil, "type mismatch")

	// Typed function variables accept callables but not other values.
	expectRun(t, `
var f func(int) int = func(a) { return a }
f = func(a) { return a + 1 }
out = f(1)`, nil, 2)
	expectError(t, `
var f func(int) int = func(a) { return a }
f = "x"`, nil, "type mismatch")

	// Named function types require their validating wrapper.
	expectRun(t, `
type Handler func(a int) int
var h Handler = Handler(func(a) { return a })
h = Handler(func(a) { return a + 1 })
out = h(1)`, nil, 2)
	expectError(t, `
type Handler func(a int) int
var h Handler = Handler(func(a) { return a })
h = "x"`, nil, "type mismatch")

	// Dotted (host-provided) type names remain permissive.
	expectRun(t, `
var x pkg.External
x = "anything"
out = x`, nil, "anything")
}

// TestTypedReceiveCoercion covers Part 0.2: assignments from a two-result
// receive and select receive honour the target's declared type.
func TestTypedReceiveCoercion(t *testing.T) {
	expectRun(t, `
c := chan(1)
c <- 5
var v int
var ok bool
v, ok = <-c
out = [v, ok]`, nil, ARR{5, true})

	expectError(t, `
c := chan(1)
c <- "x"
var v int
var ok bool
v, ok = <-c`, nil, "type mismatch")

	expectRun(t, `
c := chan(1)
c <- 7
var v int
select {
case v = <-c:
}
out = v`, nil, 7)

	expectError(t, `
c := chan(1)
c <- "x"
var v int
select {
case v = <-c:
}`, nil, "type mismatch")

	// Closure-captured typed variables are validated too.
	expectError(t, `
var v int
f := func() { v = "x" }
f()`, nil, "type mismatch")
}

// TestStructZeroValues covers Part 0.3: a declared struct zero is a real
// instance with recursively zero-filled fields, not undefined.
func TestStructZeroValues(t *testing.T) {
	expectRun(t, `
type Point struct { x, y int }
var p Point
out = [p.x, p.y]`, nil, ARR{0, 0})

	expectRun(t, `
type Inner struct { n int }
type Outer struct { a, b Inner }
var o Outer
out = [o.a.n, o.b.n]`, nil, ARR{0, 0})

	// Keyed construction still zero-fills missing fields.
	expectRun(t, `
type Point struct { x, y int }
out = Point({y: 2}).x`, nil, 0)
}
