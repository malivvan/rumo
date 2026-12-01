package vm_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/malivvan/rumo"
	"github.com/malivvan/rumo/vm"
)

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

// TestVarDeclarations covers var declarations and typed zero values.
func TestVarDeclarations(t *testing.T) {
	expectRun(t, `var x int; out = x`, nil, 0)
	expectRun(t, `var s string; out = s`, nil, "")
	expectRun(t, `var b bool; out = b`, nil, false)
	expectRun(t, `var f float64; out = f`, nil, 0.0)
	expectRun(t, `var x int = 5; out = x`, nil, 5)
	expectRun(t, `var x = 5; out = x`, nil, 5)
	expectRun(t, `var x = "anything"; out = x`, nil, "anything")
	expectRun(t, `var x; out = x`, nil, vm.UndefinedValue)

	// Names share the declared type.
	expectRun(t, `var a, b int = 1, 2; out = a + b`, nil, 3)

	// Container zero values are independent objects.
	expectRun(t, `
var a array
var m map
a = append(a, 1)
m["k"] = 2
out = [len(a), m["k"]]`, nil, ARR{1, 2})

	// Reassignment keeps working and is validated.
	expectRun(t, `var x int = 5; x = 7; out = x`, nil, 7)
	expectRun(t, `var x int; x += 2; out = x`, nil, 2)

	// Dynamic variables are unaffected.
	expectRun(t, `y := "dyn"; y = 1; out = y`, nil, 1)
}

// TestVarTypedFunctions covers `var f func(...) R = ...`.
func TestVarTypedFunctions(t *testing.T) {
	expectRun(t, `
var f func(int) int = func(a) { return a * 2 }
out = f(21)`, nil, 42)

	// Typed function variables can be reassigned with another callable.
	expectRun(t, `
var f func(int) int = func(a) { return a }
f = func(a) { return a + 1 }
out = f(1)`, nil, 2)

	// Variadic signature.
	expectRun(t, `
var f func(xs ...int) int = func(...xs) {
	s := 0
	for x in xs { s += x }
	return s
}
out = f(1, 2, 3)`, nil, 6)
}

// TestVarErrors covers declaration and reassignment validation.
func TestVarErrors(t *testing.T) {
	// Reassignment with the wrong type is a runtime error.
	expectError(t, `var x int = 5; x = "no"`, nil, "type mismatch")

	// Compound assignment is validated too.
	expectError(t, `var x int = 5; x += 1.5`, nil, "type mismatch")

	// Initialiser mismatches are reported at the declaration.
	expectError(t, `var x int = "s"`, nil, "type mismatch")

	// Function argument and result types are checked by the wrapper.
	expectError(t, `
var f func(int) int = func(a) { return a * 2 }
f("x")`, nil, "type mismatch")

	expectError(t, `
var f func(int) int = func(a) { return "s" }
f(1)`, nil, "return value type mismatch")

	// Unknown type annotations are compile errors.
	expectError(t, `var x Bogus`, nil, "unknown type")

	// Redeclaration in the same block.
	expectError(t, `var x int; var x int`, nil, "redeclared in this block")

	// Initialiser count must match the names.
	expectError(t, `var a, b int = 1`, nil, "assignment mismatch")
}

// TestChanOperators covers `ch <- v`, `<-ch` and the two-result receive.
func TestChanOperators(t *testing.T) {
	expectRun(t, `c := chan(1); c <- 42; v := <-c; out = v`, nil, 42)

	// Unbuffered handoff between routines.
	expectRun(t, `
c := chan(0)
g := go func() { c <- 7 }()
out = <-c
g.wait()`, nil, 7)

	// Receive from a closed channel yields undefined.
	expectRun(t, `
c := chan(1)
c <- 1
close(c)
a := <-c
b := <-c
out = [a, b]`, nil, ARR{1, vm.UndefinedValue})

	// Two-result receive: ok reports whether the channel was open.
	expectRun(t, `
c := chan(1)
c <- 7
close(c)
v, ok := <-c
v2, ok2 := <-c
out = [v, ok, v2, ok2]`, nil, ARR{7, true, vm.UndefinedValue, false})

	expectRun(t, `
c := chan(1)
c <- 9
_, ok := <-c
out = ok`, nil, true)

	expectRun(t, `
c := chan(1)
c <- 9
v, _ := <-c
out = v`, nil, 9)

	// Send on a closed channel is a runtime error.
	expectError(t, `c := chan(0); close(c); c <- 1`, nil, "send on closed channel")
}

// TestSelectChanOperators checks that `select` accepts the Go-style forms.
func TestSelectChanOperators(t *testing.T) {
	expectRun(t, `
c := chan(1)
c <- 42
out = 0
select {
case v := <-c:
	out = v
}`, nil, 42)

	expectRun(t, `
c := chan(1)
out = 0
select {
case c <- 7:
	out = 1
}
if <-c == 7 { out = out + 10 }`, nil, 11)

	expectRun(t, `
c := chan(1)
c <- 5
out = 0
select {
case v, ok := <-c:
	if ok { out = v }
}`, nil, 5)

	expectRun(t, `
c := chan(0)
out = "none"
select {
case <-c:
	out = "recv"
default:
	out = "default"
}`, nil, "default")

	expectRun(t, `
c := chan(0)
close(c)
out = "open"
select {
case v, ok := <-c:
	if !ok { out = "closed" }
	v = v
}`, nil, "closed")
}

// TestRecvChanAbort checks that a blocked <-ch unblocks when the VM context is
// cancelled.
func TestRecvChanAbort(t *testing.T) {
	s := rumo.NewScript(rumo.MapFS(map[string][]byte{
		"main.rumo": []byte(`c := chan(0); <-c`),
	}), "main.rumo")
	p, err := s.Compile()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err = p.RunContext(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RunContext = %v, want context deadline exceeded", err)
	}
}

// TestImportStatements covers the Go-style import declaration.
func TestImportStatements(t *testing.T) {
	twice := `export func(x) { return x * 2 }`

	// Bind by module name (a name that does not shadow a builtin).
	expectRun(t, `import "twice"; out = twice(21)`,
		Opts().Module("twice", twice), 42)

	// Explicit alias.
	expectRun(t, `import d "twice"; out = d(21)`,
		Opts().Module("twice", twice), 42)

	// Module values are ordinary variables and can be used repeatedly.
	expectRun(t, `import "twice"; out = twice(twice(10))`,
		Opts().Module("twice", twice), 40)

	// Missing modules report the same error as the expression form.
	expectError(t, `import "missing"; out = 1`, nil, "module 'missing' not found")

	// Cyclic imports are rejected.
	expectError(t, `import "a"`,
		Opts().Module("a", `export import("b")()`).
			Module("b", `export import("a")()`),
		"cyclic module import")
}

// TestImportStatementFileImport checks that file imports resolve the same way
// as the expression form when a script filesystem is in use.
func TestImportStatementFileImport(t *testing.T) {
	s := rumo.NewScript(rumo.MapFS(map[string][]byte{
		"main.rumo": []byte(`import "lib"; out = lib(21)`),
		"lib.rumo":  []byte(`export func(x) { return x * 2 }`),
	}), "main.rumo")
	if err := s.Add("out", 0); err != nil {
		t.Fatal(err)
	}
	p, err := s.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := p.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := p.Get("out").Value(); got != int64(42) {
		t.Fatalf("out = %v, want 42", got)
	}
}

// TestTypedFunctions covers typed named functions and typed literals.
func TestTypedFunctions(t *testing.T) {
	// Typed declaration, including grouped parameters.
	expectRun(t, `
func add(a, b int) int { return a + b }
out = add(2, 3)`, nil, 5)

	// Untyped declaration is a regression check.
	expectRun(t, `
func add(a, b) { return a + b }
out = add(2, 3)`, nil, 5)

	// Variadic typed declaration.
	expectRun(t, `
func sum(xs ...int) int {
	s := 0
	for x in xs { s += x }
	return s
}
out = sum(1, 2, 3)`, nil, 6)

	// Recursion through the validating wrapper.
	expectRun(t, `
func fib(n int) int {
	if n < 2 { return n }
	return fib(n-1) + fib(n-2)
}
out = fib(10)`, nil, 55)

	// A typed function is a value; named function types keep working.
	expectRun(t, `
func add(a int, b int) int { return a + b }
var h func(int, int) int = add
out = h(4, 5)`, nil, 9)

	// Typed literals, including grouped names.
	expectRun(t, `
f := func(a int) int { return a * 2 }
out = f(21)`, nil, 42)
	expectRun(t, `
f := func(a, b int) int { return a + b }
out = f(2, 3)`, nil, 5)

	// Unnamed parameters are positional-only but still validated.
	expectRun(t, `
func seven(int) int { return 7 }
out = seven(1)`, nil, 7)
}

// TestTypedFunctionErrors covers runtime argument/result validation.
func TestTypedFunctionErrors(t *testing.T) {
	expectError(t, `
func add(a, b int) int { return a + b }
add(2, "x")`, nil, "type mismatch")

	expectError(t, `
func f() int { return "x" }
f()`, nil, "return value type mismatch")

	expectError(t, `
f := func(a int) int { return a * 2 }
f("x")`, nil, "type mismatch")

	expectError(t, `
func f(a int) int { return a }
f("x", 2)`, nil, "want 1 argument")
}
