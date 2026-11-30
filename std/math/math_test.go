package math_test

import (
	"context"
	"math"
	"testing"

	mathmod "github.com/malivvan/rumo/std/math"
	"github.com/malivvan/rumo/vm"
)

func objects() map[string]vm.Object { return mathmod.Module.Objects() }

func callFn(t *testing.T, name string, args ...vm.Object) (vm.Object, error) {
	t.Helper()
	fn, ok := objects()[name].(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("%q is not a function", name)
	}
	return fn.Call(context.Background(), args...)
}

func floatArg(v float64) *vm.Float64 { return &vm.Float64{Value: v} }

func resultFloat(t *testing.T, name string, o vm.Object, err error, want float64) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var got float64
	switch v := o.(type) {
	case *vm.Float64:
		got = v.Value
	case *vm.Int:
		got = float64(v.Value)
	default:
		t.Fatalf("%s returned %T, want a float", name, o)
	}
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

func TestMathConstants(t *testing.T) {
	cases := map[string]float64{
		"e": math.E, "pi": math.Pi, "phi": math.Phi,
		"sqrt2": math.Sqrt2, "sqrtE": math.SqrtE, "sqrtPi": math.SqrtPi,
		"sqrtPhi": math.SqrtPhi, "ln2": math.Ln2, "log2E": math.Log2E,
		"ln10": math.Ln10, "log10E": math.Log10E,
	}
	for name, want := range cases {
		c, ok := objects()[name].(*vm.Float64)
		if !ok {
			t.Fatalf("%q is %T, want *vm.Float64", name, objects()[name])
		}
		if math.Abs(c.Value-want) > 1e-12 {
			t.Fatalf("%s = %v, want %v", name, c.Value, want)
		}
	}
}

func TestMathFunctions(t *testing.T) {
	cases := []struct {
		name string
		args []vm.Object
		want float64
	}{
		{"abs", []vm.Object{floatArg(-2.5)}, 2.5},
		{"sqrt", []vm.Object{floatArg(9)}, 3},
		{"cbrt", []vm.Object{floatArg(27)}, 3},
		{"pow", []vm.Object{floatArg(2), floatArg(10)}, 1024},
		{"floor", []vm.Object{floatArg(2.7)}, 2},
		{"ceil", []vm.Object{floatArg(2.1)}, 3},
		{"round", []vm.Object{floatArg(2.6)}, 3},
		{"trunc", []vm.Object{floatArg(-2.9)}, -2},
		{"log", []vm.Object{floatArg(math.E)}, 1},
		{"log2", []vm.Object{floatArg(8)}, 3},
		{"log10", []vm.Object{floatArg(1000)}, 3},
		{"exp", []vm.Object{floatArg(0)}, 1},
		{"sin", []vm.Object{floatArg(0)}, 0},
		{"cos", []vm.Object{floatArg(0)}, 1},
		{"atan2", []vm.Object{floatArg(1), floatArg(1)}, math.Pi / 4},
		{"hypot", []vm.Object{floatArg(3), floatArg(4)}, 5},
		{"mod", []vm.Object{floatArg(7), floatArg(3)}, 1},
		{"max", []vm.Object{floatArg(3), floatArg(7)}, 7},
		{"min", []vm.Object{floatArg(3), floatArg(7)}, 3},
	}
	for _, tc := range cases {
		got, err := callFn(t, tc.name, tc.args...)
		resultFloat(t, tc.name, got, err, tc.want)
	}
}

func TestMathErrors(t *testing.T) {
	if _, err := callFn(t, "abs"); err != vm.ErrWrongNumArguments {
		t.Fatalf("abs() err = %v", err)
	}
	if _, err := callFn(t, "pow", floatArg(2)); err != vm.ErrWrongNumArguments {
		t.Fatalf("pow(2) err = %v", err)
	}
	if _, err := callFn(t, "sqrt", vm.UndefinedValue); err == nil {
		t.Fatal("sqrt(undefined): expected an error")
	}
}
