package vm_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
)

// TestIndexTwoMap covers `v, ok := m[k]` presence semantics.
func TestIndexTwoMap(t *testing.T) {
	// Present key.
	expectRun(t, `
m := {a: 1, u: undefined}
var v
var ok bool
v, ok = m["a"]
out = [v, ok]`, nil, ARR{1, true})

	// A key explicitly holding undefined is present.
	expectRun(t, `
m := {u: undefined}
var v
var ok bool
v, ok = m["u"]
out = [is_undefined(v), ok]`, nil, ARR{true, true})

	// Missing key reports ok=false.
	expectRun(t, `
m := {a: 1}
var v
var ok bool
v, ok = m["missing"]
out = [is_undefined(v), ok]`, nil, ARR{true, false})

	// Single-result lookup is unchanged.
	expectRun(t, `
m := {a: 1}
v := m["missing"]
out = is_undefined(v)`, nil, true)

	// Discards on either side.
	expectRun(t, `
m := {a: 1}
_, ok := m["a"]
out = ok`, nil, true)
	expectRun(t, `
m := {a: 1}
v, _ := m["a"]
out = v`, nil, 1)

	// Declared types are validated for the value slot.
	expectError(t, `
m := {a: "x"}
var v int
var ok bool
v, ok = m["a"]`, nil, "type mismatch")
}

// TestIndexTwoContainers covers arrays, strings, bytes and fallbacks.
func TestIndexTwoContainers(t *testing.T) {
	expectRun(t, `
a := [10, 20]
var x
var ok bool
x, ok = a[0]
out = [x, ok]`, nil, ARR{10, true})
	expectRun(t, `
a := [10, 20]
var x
var ok bool
x, ok = a[9]
out = [is_undefined(x), ok]`, nil, ARR{true, false})

	expectRun(t, `
s := "aé"
var c
var ok bool
c, ok = s[1]
out = [c, ok]`, nil, ARR{'é', true})
	expectRun(t, `
s := "aé"
var c
var ok bool
c, ok = s[9]
out = [is_undefined(c), ok]`, nil, ARR{true, false})

	expectRun(t, `
b := bytes("ab")
var n
var ok bool
n, ok = b[0]
out = [n, ok]`, nil, ARR{97, true})
	expectRun(t, `
b := bytes("ab")
var n
var ok bool
n, ok = b[9]
out = [is_undefined(n), ok]`, nil, ARR{true, false})

	// User indexables without IndexGet2 report ok=true.
	expectRun(t, `
type Point struct { x int }
p := Point{x: 1}
v, ok := p["x"]
out = [v, ok]`, nil, ARR{1, true})

	expectError(t, `v, ok := 5[0]`, nil, "not indexable")
}

// TestIndexTwoSingleEvaluation verifies the operand and key are evaluated once.
func TestIndexTwoSingleEvaluation(t *testing.T) {
	expectRun(t, `
n := 0
f := func() { n += 1; return {a: 1} }
k := func() { n += 1; return "a" }
v, ok := f()[k()]
out = [n, v, ok]`, nil, ARR{2, 1, true})
}

// TestVerifyIndexTwo checks the verifier understands OpIndex2's stack effect
// (it must reject a missing operand pair and accept a balanced sequence).
func TestVerifyIndexTwo(t *testing.T) {
	mk := func(insts []byte) *vm.Bytecode {
		return &vm.Bytecode{
			MainFunction: &vm.CompiledFunction{Instructions: insts},
			Constants:    []vm.Object{&vm.Int{Value: 0}, &vm.Int{Value: 1}},
		}
	}
	valid := mk([]byte{
		byte(parser.OpConstant), 0, 0,
		byte(parser.OpConstant), 0, 1,
		byte(parser.OpIndex2),
		byte(parser.OpPop),
		byte(parser.OpPop),
		byte(parser.OpSuspend),
	})
	if err := vm.VerifyBytecode(valid, vm.VerifyOptions{StackSize: 16}); err != nil {
		t.Fatalf("valid OpIndex2 bytecode rejected: %v", err)
	}
	underflow := mk([]byte{byte(parser.OpIndex2), byte(parser.OpSuspend)})
	if err := vm.VerifyBytecode(underflow, vm.VerifyOptions{StackSize: 16}); err == nil {
		t.Fatal("verifier accepted OpIndex2 without operands")
	}
}
