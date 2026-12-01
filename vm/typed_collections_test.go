package vm_test

import (
	"context"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/require"
)

// TestTypedCollections covers the happy paths of typed arrays and maps: typed
// literals, zero values, adoption, named collection types and nesting.
func TestTypedCollections(t *testing.T) {
	expectRun(t, `xs := []int{1, 2, 3}; out = [len(xs), xs[0], xs[2]]`, nil,
		ARR{3, 1, 3})

	// Empty literals and zero values are empty typed collections.
	expectRun(t, `xs := []int{}; out = [len(xs), xs == []]`, nil, ARR{0, true})
	expectRun(t, `var xs []int; out = [len(xs), xs == [], type_name(xs)]`, nil,
		ARR{0, true, "array"})
	expectRun(t, `var m map[string]float; out = [len(m), type_name(m)]`, nil,
		ARR{0, "map"})

	// Typed maps.
	expectRun(t, `m := map[string]int{a: 1, b: 2}; out = [len(m), m.a, m.b]`, nil,
		ARR{2, 1, 2})

	// Nested collections.
	expectRun(t, `xs := [][]int{[]int{1}, []int{2, 3}}
out = [len(xs), len(xs[1])]`, nil, ARR{2, 2})
	expectRun(t, `m := map[string][]int{a: []int{1}}
out = [len(m), m.a[0]]`, nil, ARR{1, 1})

	// A dynamic collection is adopted by a typed declaration, and keeps its
	// element type afterwards.
	expectRun(t, `var xs []int = [1, 2]; xs[0] = 5; out = xs`, nil, ARR{5, 2})

	// Named collection types behave like their underlying type.
	expectRun(t, `type Names []string
n := Names(["a", "b"])
out = [len(n), n[1], type_name(n)]`, nil, ARR{2, "b", "array"})
	expectRun(t, `type Names []string
n := Names{"a", "b"}
out = n`, nil, ARR{"a", "b"})
	expectRun(t, `type Lookup map[string]int
l := Lookup{a: 1}
out = [len(l), l.a]`, nil, ARR{1, 1})
	expectRun(t, `type Names []string; var n Names; out = len(n)`, nil, 0)

	// Typed signatures validate arguments and results.
	expectRun(t, `func first(xs []int) int { return xs[0] }
out = first([]int{7, 8})`, nil, 7)
	expectError(t, `func first(xs []int) int { return xs[0] }
first(["x"])`, nil, "type mismatch")

	// Typed struct fields validate and record the element type.
	expectRun(t, `type Row struct { xs []int }
r := Row{xs: [1, 2]}
r.xs[0] = 9
out = r.xs`, nil, ARR{9, 2})
	expectError(t, `type Row struct { xs []int }
r := Row{xs: ["x"]}`, nil, "type mismatch")

	// Frozen collections may be adopted: the metadata is not element data.
	expectRun(t, `var xs []int = freeze([1, 2]); out = xs`, nil, ARR{1, 2})
}

// TestTypedCollectionEnforcement covers the write paths that re-check the
// declared element type: index assignment, append, splice and concatenation.
func TestTypedCollectionEnforcement(t *testing.T) {
	expectError(t, `xs := []int{1}; xs[0] = "y"`, nil,
		`[]int: element 0: type mismatch: want int, got string`)
	expectError(t, `m := map[string]int{a: 1}; m.b = "z"`, nil,
		`map[string]int: key "b": type mismatch: want int, got string`)

	// append keeps the element type on the result.
	expectRun(t, `xs := []int{1}
ys := append(xs, 2, 3)
out = [len(ys), ys[2]]`, nil, ARR{3, 3})
	expectError(t, `append([]int{1}, "q")`, nil, "element 1: type mismatch")

	// Appending to the (typed) result of append still validates.
	expectError(t, `append(append([]int{1}, 2), "q")`, nil, "type mismatch")

	// splice validates its inserted items and the deleted result stays typed.
	expectError(t, `splice([]int{1}, 0, 0, "q")`, nil,
		`[]int: element 0: type mismatch: want int, got string`)
	expectError(t, `ys := splice([]int{1, 2}, 0, 1); ys[0] = "q"`, nil,
		"type mismatch")

	// Concatenation validates the right-hand elements and keeps the type.
	expectRun(t, `xs := []int{1} + [2]; xs[0] = 3; out = xs`, nil, ARR{3, 2})
	expectError(t, `[]int{1} + ["z"]`, nil,
		`[]int: element 1: type mismatch: want int, got string`)

	// A slice of a typed array stays typed.
	expectError(t, `s := []int{1, 2, 3}[1:]; s[0] = "q"`, nil,
		`[]int: element 0: type mismatch: want int, got string`)

	// copy keeps the element type.
	expectError(t, `ys := copy([]int{1}); ys[0] = "q"`, nil, "type mismatch")
}

// TestTypedCollectionErrors covers construction and declaration errors.
func TestTypedCollectionErrors(t *testing.T) {
	expectError(t, `[]int{1, "x"}`, nil,
		`[]int: element 1: type mismatch: want int, got string`)
	expectError(t, `map[string]int{a: "x"}`, nil,
		`map[string]int: key "a": type mismatch: want int, got string`)

	// Assigning a collection with the wrong element type is rejected, and so
	// is assigning a typed collection of a different element type.
	expectError(t, `var xs []int = ["a"]`, nil, "type mismatch")
	expectError(t, `var xs []int = []string{"a"}`, nil, "type mismatch")
	expectError(t, `var m map[string]int = {a: "x"}`, nil, "type mismatch")
	expectError(t, `var m map[string][]int = {a: ["x"]}`, nil, "type mismatch")
	expectError(t, `var xs []int = "nope"`, nil, "type mismatch")

	// Map keys are strings only, and element types must be known.
	expectError(t, `var m map[int]int`, nil, "map keys are strings")
	expectError(t, `type Lookup map[int]string`, nil, "map keys are strings")
	expectError(t, `xs := []Nope{}`, nil, `unknown type "[]Nope"`)
	expectError(t, `var xs []Nope`, nil, "unknown type")

	// Named collection types validate their argument.
	expectError(t, `type Names []string
n := Names([1])`, nil, "type mismatch")
	expectError(t, `type Names []string
n := Names{"a"}
n[0] = 1`, nil, "type mismatch")
}

// TestTypedCollectionRoundTrip verifies that the declared element types survive
// a bytecode Marshal/Unmarshal round-trip, so enforcement still applies to a
// decoded program.
func TestTypedCollectionRoundTrip(t *testing.T) {
	run := func(t *testing.T, src string, symbols map[string]vm.Object) map[string]vm.Object {
		t.Helper()

		fileSet := parser.NewFileSet()
		srcFile := fileSet.AddFile("test", -1, len(src))
		p := parser.NewParser(srcFile, []byte(src), nil)
		file, err := p.ParseFile()
		require.NoError(t, err)

		symTable := vm.NewSymbolTable()
		for idx, fn := range vm.GetAllBuiltinFunctions() {
			symTable.DefineBuiltin(idx, fn.Name)
		}
		for name := range symbols {
			symTable.Define(name)
		}

		c := vm.NewCompiler(srcFile, symTable, nil, nil, nil)
		require.NoError(t, c.Compile(file))

		bc := c.Bytecode()
		bc.RemoveDuplicates()

		data, err := bc.Marshal()
		require.NoError(t, err)

		restored := &vm.Bytecode{}
		require.NoError(t, restored.Unmarshal(data, nil))

		globals := make([]vm.Object, vm.DefaultConfig.GlobalsSize)
		for name, val := range symbols {
			sym, depth, ok := symTable.Resolve(name, false)
			require.True(t, ok && depth == 0, "symbol %q not found", name)
			globals[sym.Index] = val
		}

		machine := vm.NewVM(context.Background(), restored, globals, nil)
		require.NoError(t, machine.Run())

		result := make(map[string]vm.Object, len(symbols))
		for name := range symbols {
			sym, depth, ok := symTable.Resolve(name, false)
			require.True(t, ok && depth == 0)
			result[name] = globals[sym.Index]
		}
		return result
	}

	src := `
xs := []int{1, 2}
ys := append(xs, 3)
m := map[string]int{a: 1}
out = [len(ys), ys[2], m.a]`
	res := run(t, src, map[string]vm.Object{"out": vm.UndefinedValue})
	arr, ok := res["out"].(*vm.Array)
	require.True(t, ok, "out is %T", res["out"])
	require.Equal(t, 3, len(arr.Value))

	// The decoded constants kept their element types.
	outRes := run(t, `xs := []int{1}; out = xs`, map[string]vm.Object{"out": vm.UndefinedValue})
	decoded, ok := outRes["out"].(*vm.Array)
	require.True(t, ok)
	require.Equal(t, "int", decoded.ElemType(),
		"element type must survive a bytecode round-trip")

	outRes = run(t, `m := map[string]int{a: 1}; out = m`, map[string]vm.Object{"out": vm.UndefinedValue})
	decodedMap, ok := outRes["out"].(*vm.Map)
	require.True(t, ok)
	keyType, elemType := decodedMap.Types()
	require.Equal(t, "string", keyType)
	require.Equal(t, "int", elemType)
}
