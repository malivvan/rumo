package path_test

import (
	"context"
	"testing"

	pathmod "github.com/malivvan/rumo/std/path"
	"github.com/malivvan/rumo/vm"
)

func call(t *testing.T, name string, args ...vm.Object) (vm.Object, error) {
	t.Helper()
	obj, ok := pathmod.Module.Objects()[name]
	if !ok {
		t.Fatalf("module has no %q", name)
	}
	fn, ok := obj.(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("%q is not callable", name)
	}
	return fn.Call(context.Background(), args...)
}

func str(s string) *vm.String { return &vm.String{Value: s} }

func TestPathFunctions(t *testing.T) {
	cases := []struct {
		name string
		args []vm.Object
		want string
	}{
		{"join", []vm.Object{&vm.Array{Value: []vm.Object{str("a"), str("b"), str("c")}}}, "a/b/c"},
		{"base", []vm.Object{str("/a/b/c.txt")}, "c.txt"},
		{"dir", []vm.Object{str("/a/b/c.txt")}, "/a/b"},
		{"clean", []vm.Object{str("/a//b/../c")}, "/a/c"},
		{"ext", []vm.Object{str("/a/b/c.txt")}, ".txt"},
	}
	for _, tc := range cases {
		got, err := call(t, tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if s, ok := got.(*vm.String); !ok || s.Value != tc.want {
			t.Fatalf("%s = %v, want %q", tc.name, got, tc.want)
		}
	}

	for _, tc := range []struct {
		path string
		want vm.Object
	}{{"/a/b", vm.TrueValue}, {"a/b", vm.FalseValue}} {
		got, err := call(t, "is_abs", str(tc.path))
		if err != nil {
			t.Fatalf("is_abs: %v", err)
		}
		if got != tc.want {
			t.Fatalf("is_abs(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestPathErrors(t *testing.T) {
	if _, err := call(t, "join"); err != vm.ErrWrongNumArguments {
		t.Fatalf("join() err = %v", err)
	}
	if _, err := call(t, "join", vm.UndefinedValue); err == nil {
		t.Fatal("join(undefined): expected an error")
	}
	if _, err := call(t, "join", &vm.Array{Value: []vm.Object{vm.UndefinedValue}}); err == nil {
		t.Fatal("join([undefined]): expected an error")
	}
	if _, err := call(t, "base"); err != vm.ErrWrongNumArguments {
		t.Fatalf("base() err = %v", err)
	}
	if _, err := call(t, "base", vm.UndefinedValue); err == nil {
		t.Fatal("base(undefined): expected an error")
	}
	if _, err := call(t, "is_abs"); err != vm.ErrWrongNumArguments {
		t.Fatalf("is_abs() err = %v", err)
	}
}
