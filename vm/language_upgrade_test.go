package vm_test

import "testing"

// TestNamedFunctions covers named (`func f(...) {...}`) declarations.
func TestNamedFunctions(t *testing.T) {
	// Simple recursion.
	expectRun(t, `
func fib(n) {
	if n < 2 { return n }
	return fib(n-1) + fib(n-2)
}
out = fib(10)`, nil, 55)

	// Mutual recursion at the top level: both names are globals resolved at
	// call time, so forward references work.
	expectRun(t, `
func isEven(n) {
	if n == 0 { return true }
	return isOdd(n - 1)
}
func isOdd(n) {
	if n == 0 { return false }
	return isEven(n - 1)
}
out = isEven(10)`, nil, true)

	// A named function is a value: it can be assigned and passed around.
	expectRun(t, `
func add(a, b) { return a + b }
h := add
out = h(2, 3)`, nil, 5)

	// Named functions inside a function body can capture outer locals.
	expectRun(t, `
func outer(x) {
	func inner(y) { return x + y }
	return inner
}
f := outer(10)
out = f(5)`, nil, 15)

	// Captured variable is shared, not copied.
	expectRun(t, `
func makeCounter() {
	n := 0
	func inc() { n = n + 1; return n }
	return inc
}
c := makeCounter()
c(); c()
out = c()`, nil, 3)

	// Nested named function can recurse through itself.
	expectRun(t, `
func outer() {
	func fact(n) {
		if n <= 1 { return 1 }
		return n * fact(n - 1)
	}
	return fact(5)
}
out = outer()`, nil, 120)
}

// TestNamedFunctionTailCall checks that tail-call optimisation still applies to
// the named declaration form (deep recursion must not overflow the stack).
func TestNamedFunctionTailCall(t *testing.T) {
	expectRun(t, `
func count(n) {
	if n == 0 { return 0 }
	return count(n - 1)
}
out = count(100000)`, nil, 0)
}

// TestNamedFunctionErrors covers declaration errors.
func TestNamedFunctionErrors(t *testing.T) {
	expectError(t, `a := 1; func a() { }`, nil, "redeclared in this block")
}

// TestForRange covers Go-style range loops.
func TestForRange(t *testing.T) {
	// Array: key and value.
	expectRun(t, `
out = []
for i, v := range [10, 20, 30] {
	out = append(out, [i, v])
}`, nil, ARR{ARR{0, 10}, ARR{1, 20}, ARR{2, 30}})

	// Single variable yields the key.
	expectRun(t, `
out = []
for i := range [10, 20, 30] {
	out = append(out, i)
}`, nil, ARR{0, 1, 2})

	// No variables: body runs once per element.
	expectRun(t, `
n := 0
for range [1, 2, 3] { n++ }
out = n`, nil, 3)

	// Map: key and value.
	expectRun(t, `
n := 0
s := 0
for k, v := range {a: 1, b: 2} {
	n++
	s += v
}
out = [n, s]`, nil, ARR{2, 3})

	// Map with a single variable yields the key.
	expectRun(t, `
s := ""
for k := range {a: 1} { s += k }
out = s`, nil, "a")

	// range(...) builtin remains usable as the iterable.
	expectRun(t, `
out = []
for i, v := range range(2, 5) {
	out = append(out, [i, v])
}`, nil, ARR{ARR{0, 2}, ARR{1, 3}, ARR{2, 4}})

	// Reassignment form updates existing variables.
	expectRun(t, `
i := -1
v := -1
for i, v = range [7, 8] { }
out = [i, v]`, nil, ARR{1, 8})

	// String iteration: index + char.
	expectRun(t, `
out = []
for i, c := range "ab" {
	out = append(out, [i, c])
}`, nil, ARR{ARR{0, 'a'}, ARR{1, 'b'}})

	// break / continue inside a range loop, plus a nested loop to prove
	// continue targets the right one.
	expectRun(t, `
out = []
for i, v := range [1, 2, 3, 4] {
	if v % 2 == 0 { continue }
	for j := range [1] {
		if j == 0 { break }
	}
	out = append(out, v)
}`, nil, ARR{1, 3})

	// Nested range loops.
	expectRun(t, `
out = []
for i := range [1, 2] {
	for j, v := range [10, 20] {
		out = append(out, i*100 + j*10 + v)
	}
}`, nil, ARR{10, 30, 110, 130})
}

// TestForRangeErrors covers the reassignment form with undeclared variables.
func TestForRangeErrors(t *testing.T) {
	expectError(t, `for k, v = range [1] { }`, nil, "unresolved reference")
}

// TestStructLiterals covers TypeName{...} construction.
func TestStructLiterals(t *testing.T) {
	expectRun(t, `
type Point struct { x, y int }
p := Point{x: 1, y: 2}
out = [p.x, p.y]`, nil, ARR{1, 2})

	// Missing fields take their zero value.
	expectRun(t, `
type Point struct { x, y int }
p := Point{x: 1}
out = [p.x, p.y]`, nil, ARR{1, 0})

	// Nested structs.
	expectRun(t, `
type Point struct { x, y int }
type Rect struct { tl, br Point }
r := Rect{tl: Point{x: 1, y: 2}, br: Point{x: 3}}
out = [r.tl.x, r.tl.y, r.br.x, r.br.y]`, nil, ARR{1, 2, 3, 0})

	// Instance equality.
	expectRun(t, `
type Point struct { x, y int }
p := Point{x: 1, y: 2}
q := Point{x: 1, y: 2}
out = p == q`, nil, true)

	// Struct literals work in init statements and as call arguments.
	expectRun(t, `
type Point struct { x, y int }
func norm(p) { return p.x + p.y }
out = 0
if p := Point{x: 4, y: 5}; p.x > 0 { out = norm(p) }`, nil, 9)

	// Empty literal yields an all-zero instance.
	expectRun(t, `
type Point struct { x, y int }
p := Point{}
out = [p.x, p.y]`, nil, ARR{0, 0})
}

// TestStructLiteralErrors covers invalid literals.
func TestStructLiteralErrors(t *testing.T) {
	expectError(t, `
type Point struct { x, y int }
Point{x: 1, z: 3}`, nil, "unknown field")

	expectError(t, `
type Point struct { x, y int }
Point{x: "s"}`, nil, "type mismatch")

	expectError(t, `
type MyInt int
MyInt{}`, nil, "is not a struct type")

	expectError(t, `Bogus{x: 1}`, nil, "unresolved type")

	expectError(t, `
type Point struct { x, y int }
k := "x"
Point{k: 1}`, nil, "unknown field")

	expectError(t, `
type Point struct { x, y int }
k := "x"
Point{(k): 1}`, nil, "field name must be an identifier")
}
