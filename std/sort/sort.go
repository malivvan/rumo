// Package sort exposes common sorting helpers to rumo scripts.
package sort

import (
	"context"
	std "sort"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

var Module = module.NewBuiltin().
	Func("ints(arr array(int)) (result array(int))        sorts an array of integers ascending", sortInts).
	Func("floats(arr array(float)) (result array(float))   sorts an array of floats ascending", sortFloats).
	Func("strings(arr array(string)) (result array(string)) sorts an array of strings ascending", sortStrings).
	Func("search_ints(arr array(int), x int) (index int)    binary-searches a sorted integer array", searchInts)

func intArray(o vm.Object) ([]int64, bool) {
	a, ok := o.(*vm.Array)
	if !ok {
		return nil, false
	}
	out := make([]int64, len(a.Value))
	for i, e := range a.Value {
		v, ok := vm.ToInt64(e)
		if !ok {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

func sortInts(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	vals, ok := intArray(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(int)", Found: args[0].TypeName()}
	}
	std.Slice(vals, func(i, j int) bool { return vals[i] < vals[j] })
	out := make([]vm.Object, len(vals))
	for i, v := range vals {
		out[i] = &vm.Int{Value: v}
	}
	return &vm.Array{Value: out}, nil
}

func sortFloats(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	a, ok := args[0].(*vm.Array)
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(float)", Found: args[0].TypeName()}
	}
	vals := make([]float64, len(a.Value))
	for i, e := range a.Value {
		v, ok := vm.ToFloat64(e)
		if !ok {
			return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(float)", Found: e.TypeName()}
		}
		vals[i] = v
	}
	std.Float64s(vals)
	out := make([]vm.Object, len(vals))
	for i, v := range vals {
		out[i] = &vm.Float64{Value: v}
	}
	return &vm.Array{Value: out}, nil
}

func sortStrings(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	a, ok := args[0].(*vm.Array)
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(string)", Found: args[0].TypeName()}
	}
	vals := make([]string, len(a.Value))
	for i, e := range a.Value {
		v, ok := vm.ToString(e)
		if !ok {
			return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(string)", Found: e.TypeName()}
		}
		vals[i] = v
	}
	std.Strings(vals)
	out := make([]vm.Object, len(vals))
	for i, v := range vals {
		out[i] = &vm.String{Value: v}
	}
	return &vm.Array{Value: out}, nil
}

func searchInts(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	vals, ok := intArray(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(int)", Found: args[0].TypeName()}
	}
	x, ok := vm.ToInt64(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	return &vm.Int{Value: int64(std.Search(len(vals), func(i int) bool { return vals[i] >= x }))}, nil
}
