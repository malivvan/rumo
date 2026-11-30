package fmt_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	rumofmt "github.com/malivvan/rumo/std/fmt"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

func TestFmtSprintf(t *testing.T) {
	require.Module(t, `fmt`).Call("sprintf", "").Expect("")
	require.Module(t, `fmt`).Call("sprintf", "foo").Expect("foo")
	require.Module(t, `fmt`).Call("sprintf", `foo %d %v %s`, 1, 2, "bar").Expect("foo 1 2 bar")
	require.Module(t, `fmt`).Call("sprintf", "foo %v", require.ARR{1, "bar", true}).Expect(`foo [1, "bar", true]`)
	require.Module(t, `fmt`).Call("sprintf", "foo %v %d", require.ARR{1, "bar", true}, 19).Expect(`foo [1, "bar", true] 19`)
	require.Module(t, `fmt`).Call("sprintf", "foo %v", require.MAP{"a": require.IMAP{"b": require.IMAP{"c": require.ARR{1, 2, 3}}}}).Expect(`foo {a: {b: {c: [1, 2, 3]}}}`)
	require.Module(t, `fmt`).Call("sprintf", "%v", require.IARR{1, require.IARR{2, require.IARR{3, 4}}}).Expect(`[1, [2, [3, 4]]]`)
}

// fmtCtx returns a context backed by a VM whose Out stream is out, so the
// print builtins write somewhere observable (and inside a VM, like real
// scripts) instead of to the process stdout.
func fmtCtx(t *testing.T, out io.Writer, cfg *vm.Config) context.Context {
	t.Helper()
	v := vm.NewVM(context.Background(), &vm.Bytecode{MainFunction: &vm.CompiledFunction{}}, nil, cfg)
	v.Out = out
	return v.Context()
}

// call invokes the module builtin name through the module's object map, so the
// test exercises the same registration path scripts use.
func call(t *testing.T, ctx context.Context, name string, args ...vm.Object) (vm.Object, error) {
	t.Helper()
	obj, ok := rumofmt.Module.Objects()[name]
	if !ok {
		t.Fatalf("module has no %q", name)
	}
	fn, ok := obj.(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("%q is %T, want *vm.BuiltinFunction", name, obj)
	}
	return fn.Call(ctx, args...)
}

func TestFmtPrintWritesToVMOutput(t *testing.T) {
	var out bytes.Buffer
	ctx := fmtCtx(t, &out, nil)

	if _, err := call(t, ctx, "println", &vm.String{Value: "a"}, &vm.Int{Value: 1}, vm.TrueValue); err != nil {
		t.Fatalf("println: %v", err)
	}
	if _, err := call(t, ctx, "print", &vm.String{Value: "x"}, &vm.Int{Value: 2}); err != nil {
		t.Fatalf("print: %v", err)
	}
	if _, err := call(t, ctx, "printf", &vm.String{Value: "%d-%s|"}, &vm.Int{Value: 1}, &vm.String{Value: "z"}); err != nil {
		t.Fatalf("printf: %v", err)
	}

	if got, want := out.String(), "a1true\nx21-z|"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestFmtPrintfSingleArgumentWritesRawFormat(t *testing.T) {
	var out bytes.Buffer
	ctx := fmtCtx(t, &out, nil)
	if _, err := call(t, ctx, "printf", &vm.String{Value: "100% raw"}); err != nil {
		t.Fatalf("printf: %v", err)
	}
	if got, want := out.String(), "100% raw"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestFmtPrintArgumentErrors(t *testing.T) {
	ctx := fmtCtx(t, io.Discard, nil)

	if _, err := call(t, ctx, "printf"); err != vm.ErrWrongNumArguments {
		t.Fatalf("printf(): err = %v, want ErrWrongNumArguments", err)
	}
	_, err := call(t, ctx, "printf", &vm.Int{Value: 1})
	var invalid vm.ErrInvalidArgumentType
	if !errors.As(err, &invalid) {
		t.Fatalf("printf(int): err = %v, want ErrInvalidArgumentType", err)
	}
}

func TestFmtPrintRespectsStringLimit(t *testing.T) {
	ctx := fmtCtx(t, io.Discard, &vm.Config{MaxStringLen: 2})

	if _, err := call(t, ctx, "print", &vm.String{Value: "abcd"}); err != vm.ErrStringLimit {
		t.Fatalf("print: err = %v, want ErrStringLimit", err)
	}
	if _, err := call(t, ctx, "println", &vm.String{Value: "abcd"}); err != vm.ErrStringLimit {
		t.Fatalf("println: err = %v, want ErrStringLimit", err)
	}
	if _, err := call(t, ctx, "printf", &vm.String{Value: "abcd"}); err != vm.ErrStringLimit {
		t.Fatalf("printf: err = %v, want ErrStringLimit", err)
	}
}
