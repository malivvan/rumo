// Package path exposes slash-separated path helpers.
package path

import (
	"context"
	"path"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

var Module = module.NewBuiltin().
	Func("join(parts array(string)) (result string)  joins path elements", pathJoin).
	Func("base(p string) (result string)              last element of a path", unary(path.Base)).
	Func("dir(p string) (result string)               all but the last element", unary(path.Dir)).
	Func("clean(p string) (result string)             shortest equivalent path", unary(path.Clean)).
	Func("ext(p string) (result string)               file extension", unary(path.Ext)).
	Func("is_abs(p string) (result bool)              whether the path is absolute", func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		if len(args) != 1 {
			return nil, vm.ErrWrongNumArguments
		}
		s, ok := vm.ToString(args[0])
		if !ok {
			return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
		}
		if path.IsAbs(s) {
			return vm.TrueValue, nil
		}
		return vm.FalseValue, nil
	})

func unary(fn func(string) string) vm.CallableFunc {
	return func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		if len(args) != 1 {
			return nil, vm.ErrWrongNumArguments
		}
		s, ok := vm.ToString(args[0])
		if !ok {
			return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
		}
		res := fn(s)
		if len(res) > vm.ConfigFromContext(ctx).MaxStringLen {
			return nil, vm.ErrStringLimit
		}
		return &vm.String{Value: res}, nil
	}
}

func pathJoin(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	arr, ok := args[0].(*vm.Array)
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(string)", Found: args[0].TypeName()}
	}
	parts := make([]string, len(arr.Value))
	for i, e := range arr.Value {
		s, ok := vm.ToString(e)
		if !ok {
			return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "array(string)", Found: e.TypeName()}
		}
		parts[i] = s
	}
	res := path.Join(parts...)
	if len(res) > vm.ConfigFromContext(ctx).MaxStringLen {
		return nil, vm.ErrStringLimit
	}
	return &vm.String{Value: res}, nil
}
