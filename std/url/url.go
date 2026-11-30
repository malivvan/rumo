// Package url exposes URL escaping helpers.
package url

import (
	"context"
	"net/url"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

var Module = module.NewBuiltin().
	Func("query_escape(s string) (result string)   escapes a query component", func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		return escape(ctx, args, url.QueryEscape)
	}).
	Func("query_unescape(s string) (result string, err error) unescapes a query component", func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		return unescape(ctx, args, url.QueryUnescape)
	}).
	Func("path_escape(s string) (result string)    escapes a path segment", func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		return escape(ctx, args, url.PathEscape)
	}).
	Func("path_unescape(s string) (result string, err error) unescapes a path segment", func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		return unescape(ctx, args, url.PathUnescape)
	})

func escape(ctx context.Context, args []vm.Object, fn func(string) string) (vm.Object, error) {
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

func unescape(ctx context.Context, args []vm.Object, fn func(string) (string, error)) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	s, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	res, err := fn(s)
	if err != nil {
		return nil, err
	}
	if len(res) > vm.ConfigFromContext(ctx).MaxStringLen {
		return nil, vm.ErrStringLimit
	}
	return &vm.String{Value: res}, nil
}
