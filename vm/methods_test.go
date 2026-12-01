package vm_test

import (
	"context"
	"testing"

	"github.com/malivvan/rumo/vm/require"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
)

// TestMethods covers method declarations, receiver mutation and values.
func TestMethods(t *testing.T) {
	expectRun(t, `
type Counter struct { n int }

func (c Counter) inc() { c.n += 1 }
func (c Counter) value() int { return c.n }

c := Counter{n: 0}
c.inc()
c.inc()
out = c.value()`, nil, 2)

	// Method values capture the receiver by reference, so later mutations
	// through the same instance are visible.
	expectRun(t, `
type Counter struct { n int }
func (c Counter) value() int { return c.n }
func (c Counter) inc() { c.n += 1 }
c := Counter{n: 5}
v := c.value
c.inc()
out = [v(), c.value()]`, nil, ARR{6, 6})

	// A method value bound before a second instance exists stays on its own
	// receiver.
	expectRun(t, `
type Box struct { n int }
func (b Box) get() int { return b.n }
a := Box{n: 1}
d := Box{n: 2}
g := a.get
out = [g(), d.get()]`, nil, ARR{1, 2})

	// Recursion through the receiver.
	expectRun(t, `
type Counter struct { n int }
func (c Counter) countdown(n int) int {
	if n == 0 { return c.n }
	return c.countdown(n - 1)
}
c := Counter{n: 7}
out = c.countdown(5)`, nil, 7)

	// Typed method signatures validate arguments and results.
	expectRun(t, `
type Counter struct { n int }
func (c Counter) add(n int) int { return c.n + n }
c := Counter{n: 3}
out = c.add(4)`, nil, 7)
	expectError(t, `
type Counter struct { n int }
func (c Counter) add(n int) int { return c.n + n }
c := Counter{n: 3}
c.add("x")`, nil, "type mismatch")

	// Methods may be declared on a type declared earlier and called after.
	expectRun(t, `
type Point struct { x, y int }
func (p Point) sum() int { return p.x + p.y }
p := Point{1, 2}
out = p.sum()`, nil, 3)
}

// TestMethodErrors covers invalid method declarations and missing methods.
func TestMethodErrors(t *testing.T) {
	expectError(t, `
type T struct { x int }
func (t T) x() { }`, nil, "collides with a field")

	expectError(t, `
type T struct { x int }
func (t T) m() { }
func (t T) m() { }`, nil, "already declared")

	expectError(t, `
type MyInt int
func (m MyInt) f() { }`, nil, "only supported on struct types")

	expectError(t, `
type T struct { x int }
t := T{x: 1}
t.missing()`, nil, "no such field")
}

// TestMethodBytecodeRoundTrip verifies that method declarations survive a
// Marshal/Unmarshal round-trip and can be re-registered by running the decoded
// program more than once.
func TestMethodBytecodeRoundTrip(t *testing.T) {
	src := `
type Counter struct { n int }
func (c Counter) inc() { c.n += 1 }
func (c Counter) value() int { return c.n }
c := Counter{n: 0}
c.inc()
c.inc()
out = c.value()`

	fileSet := parser.NewFileSet()
	srcFile := fileSet.AddFile("test", -1, len(src))
	p := parser.NewParser(srcFile, []byte(src), nil)
	file, err := p.ParseFile()
	require.NoError(t, err)

	symTable := vm.NewSymbolTable()
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symTable.DefineBuiltin(idx, fn.Name)
	}
	symTable.Define("out")

	c := vm.NewCompiler(srcFile, symTable, nil, nil, nil)
	require.NoError(t, c.Compile(file))

	bc := c.Bytecode()
	bc.RemoveDuplicates()

	data, err := bc.Marshal()
	require.NoError(t, err)

	restored := &vm.Bytecode{}
	require.NoError(t, restored.Unmarshal(data, nil))

	outSym, depth, ok := symTable.Resolve("out", false)
	require.True(t, ok && depth == 0)

	for run := 0; run < 2; run++ {
		globals := make([]vm.Object, vm.DefaultConfig.GlobalsSize)
		machine := vm.NewVM(context.Background(), restored, globals, nil)
		require.NoError(t, machine.Run(), "run %d", run)

		got, ok := globals[outSym.Index].(*vm.Int)
		require.True(t, ok, "run %d: out is %T", run, globals[outSym.Index])
		require.Equal(t, int64(2), got.Value, "run %d", run)
	}
}
