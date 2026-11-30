package crand

import (
	"context"
	"testing"

	"github.com/malivvan/rumo/vm"
)

func TestReadFillsBuffer(t *testing.T) {
	buf := &vm.Bytes{Value: make([]byte, 16)}
	obj, err := crandRead(context.Background(), buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	n, ok := obj.(*vm.Int)
	if !ok || n.Value != int64(len(buf.Value)) {
		t.Fatalf("read = %v, want %d", obj, len(buf.Value))
	}

	// All-zero output for 16 bytes is astronomically unlikely; if it happens
	// the buffer was never filled.
	zero := true
	for _, b := range buf.Value {
		if b != 0 {
			zero = false
			break
		}
	}
	if zero {
		t.Fatal("read did not fill the buffer")
	}
}

func TestReadArgumentValidation(t *testing.T) {
	if _, err := crandRead(context.Background()); err != vm.ErrWrongNumArguments {
		t.Fatalf("no args: err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := crandRead(context.Background(), &vm.String{Value: "x"}); err == nil {
		t.Fatal("string argument: expected an error")
	}
}

func TestIntInRange(t *testing.T) {
	for i := 0; i < 8; i++ {
		obj, err := crandInt(context.Background())
		if err != nil {
			t.Fatalf("int: %v", err)
		}
		v, ok := obj.(*vm.Int)
		if !ok {
			t.Fatalf("int returned %T, want *vm.Int", obj)
		}
		if v.Value < 0 {
			t.Fatalf("int = %d, want non-negative", v.Value)
		}
	}
	if _, err := crandInt(context.Background(), vm.TrueValue); err != vm.ErrWrongNumArguments {
		t.Fatalf("int(arg): err = %v, want ErrWrongNumArguments", err)
	}
}

func TestIntnInRange(t *testing.T) {
	const n = 10
	for i := 0; i < 16; i++ {
		obj, err := crandIntn(context.Background(), &vm.Int{Value: n})
		if err != nil {
			t.Fatalf("intn: %v", err)
		}
		v, ok := obj.(*vm.Int)
		if !ok {
			t.Fatalf("intn returned %T, want *vm.Int", obj)
		}
		if v.Value < 0 || v.Value >= n {
			t.Fatalf("intn = %d, want [0, %d)", v.Value, n)
		}
	}
}

func TestIntnArgumentValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := crandIntn(ctx); err != vm.ErrWrongNumArguments {
		t.Fatalf("no args: err = %v, want ErrWrongNumArguments", err)
	}
	for _, arg := range []vm.Object{&vm.Int{Value: 0}, &vm.Int{Value: -1}, &vm.String{Value: "x"}} {
		if _, err := crandIntn(ctx, arg); err == nil {
			t.Fatalf("intn(%v): expected an error", arg)
		}
	}
}
