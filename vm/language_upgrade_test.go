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
