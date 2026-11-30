package sort_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

func TestSortInts(t *testing.T) {
	got := require.Module(t, "sort").Call("ints", require.ARR{3, 1, 2}).O
	want := &vm.Array{Value: []vm.Object{&vm.Int{Value: 1}, &vm.Int{Value: 2}, &vm.Int{Value: 3}}}
	if got.(*vm.Array).String() != want.String() {
		t.Fatalf("ints = %v, want %v", got, want)
	}
}

func TestSortFloats(t *testing.T) {
	got := require.Module(t, "sort").Call("floats", require.ARR{2.5, 1.5}).O.(*vm.Array)
	if got.Value[0].(*vm.Float64).Value != 1.5 || got.Value[1].(*vm.Float64).Value != 2.5 {
		t.Fatalf("floats = %v", got)
	}
}

func TestSortStrings(t *testing.T) {
	got := require.Module(t, "sort").Call("strings", require.ARR{"b", "a", "c"}).O.(*vm.Array)
	for i, want := range []string{"a", "b", "c"} {
		if v := got.Value[i].(*vm.String).Value; v != want {
			t.Fatalf("strings[%d] = %q, want %q", i, v, want)
		}
	}
}

func TestSearchInts(t *testing.T) {
	arr := require.ARR{1, 3, 5}
	require.Module(t, "sort").Call("search_ints", arr, 3).Expect(1)
	require.Module(t, "sort").Call("search_ints", arr, 4).Expect(2)
}

func TestSortErrors(t *testing.T) {
	require.Module(t, "sort").Call("ints").ExpectError()
	require.Module(t, "sort").Call("ints", require.ARR{"a"}).ExpectError()
	require.Module(t, "sort").Call("floats", vm.UndefinedValue).ExpectError()
	require.Module(t, "sort").Call("strings", vm.UndefinedValue).ExpectError()
	require.Module(t, "sort").Call("search_ints", require.ARR{1}, "x").ExpectError()
}
