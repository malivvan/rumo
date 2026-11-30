package require

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/malivvan/rumo"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/token"
)

// TestObjectConversions exercises every Go type the helper knows how to turn
// into a rumo object.
func TestObjectConversions(t *testing.T) {
	obj := &vm.Int{Value: 1}
	cases := []struct {
		in   interface{}
		want vm.Object
	}{
		{obj, obj}, // vm.Object passes through
		{"s", &vm.String{Value: "s"}},
		{int64(7), &vm.Int{Value: 7}},
		{7, &vm.Int{Value: 7}},
		{true, vm.TrueValue},
		{false, vm.FalseValue},
		{'x', &vm.Char{Value: 'x'}},
		{byte('y'), &vm.Char{Value: 'y'}},
		{float32(1.5), &vm.Float32{Value: 1.5}},
		{float64(2.5), &vm.Float64{Value: 2.5}},
		{[]byte{1}, &vm.Bytes{Value: []byte{1}}},
		{[]int{1, 2}, &vm.Array{Value: []vm.Object{&vm.Int{Value: 1}, &vm.Int{Value: 2}}}},
	}
	for _, tc := range cases {
		got := Object(tc.in)
		if !got.Equals(tc.want) {
			t.Fatalf("Object(%T) = %v, want %v", tc.in, got, tc.want)
		}
	}

	if m, ok := Object(MAP{"k": 1}).(*vm.Map); !ok || m.Frozen {
		t.Fatalf("MAP should be a mutable map, got %#v", Object(MAP{"k": 1}))
	}
	if a, ok := Object(ARR{1}).(*vm.Array); !ok || a.Frozen || len(a.Value) != 1 {
		t.Fatalf("ARR should be a mutable one-element array")
	}
	if m, ok := Object(IMAP{"k": 1}).(*vm.Map); !ok || !m.Frozen {
		t.Fatal("IMAP should be a frozen map")
	}
	if a, ok := Object(IARR{1}).(*vm.Array); !ok || !a.Frozen {
		t.Fatal("IARR should be a frozen array")
	}
	if got, ok := Object(time.Unix(0, 0)).(*vm.Map); !ok || got == nil {
		t.Fatalf("time.Time should convert to a map, got %T", Object(time.Unix(0, 0)))
	}
}

func TestEqualBranches(t *testing.T) {
	type errorer struct{ error }
	same := errors.New("boom")

	obj := &vm.Int{Value: 3}
	Equal(t, 1, 1)
	Equal(t, int64(2), int64(2))
	Equal(t, float64(1.5), float64(1.5))
	Equal(t, "s", "s")
	Equal(t, []byte("ab"), []byte("ab"))
	Equal(t, []string{"a", "b"}, []string{"a", "b"})
	Equal(t, []int{1, 2}, []int{1, 2})
	Equal(t, true, true)
	Equal(t, 'x', 'x')
	Equal(t, &vm.Symbol{Name: "a", Index: 1}, &vm.Symbol{Name: "a", Index: 1})
	Equal(t, parser.NoPos, parser.NoPos)
	Equal(t, token.Add, token.Add)
	Equal(t, []vm.Object{obj}, []vm.Object{obj})
	Equal(t, &vm.Int{Value: 3}, &vm.Int{Value: 3})
	Equal(t, &vm.Float32{Value: 1.5}, &vm.Float32{Value: 1.5})
	Equal(t, &vm.Float64{Value: 1.5}, &vm.Float64{Value: 1.5})
	Equal(t, &vm.String{Value: "s"}, &vm.String{Value: "s"})
	Equal(t, &vm.Char{Value: 'c'}, &vm.Char{Value: 'c'})
	Equal(t, vm.TrueValue, vm.TrueValue)
	Equal(t, &vm.Array{Value: []vm.Object{obj}}, &vm.Array{Value: []vm.Object{obj}})
	Equal(t, &vm.Bytes{Value: []byte("x")}, &vm.Bytes{Value: []byte("x")})
	Equal(t, &vm.Map{Value: map[string]vm.Object{"k": obj}}, &vm.Map{Value: map[string]vm.Object{"k": obj}})
	Equal(t, &vm.CompiledFunction{NumLocals: 1}, &vm.CompiledFunction{NumLocals: 1})
	Equal(t, vm.UndefinedValue, vm.UndefinedValue)
	Equal(t, &vm.Error{Value: obj}, &vm.Error{Value: obj})
	Equal(t, same, same)
	Equal(t, errorer{same}, errorer{same})

	fs := parser.NewFileSet()
	f := fs.AddFile("test", -1, 10)
	Equal(t, fs, fs)
	Equal(t, f, f)

	// *rumo.Program uses Program.Equals.
	s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(`a := 1`)}), "main.rumo")
	p, err := s.Compile()
	if err != nil {
		t.Fatal(err)
	}
	Equal(t, p, p)
}

func TestNilAndBoolHelpers(t *testing.T) {
	var nilPtr *vm.Int
	Nil(t, nil)
	Nil(t, nilPtr)
	Nil(t, []int(nil))
	NotNil(t, 1)
	True(t, true)
	False(t, false)
	NoError(t, nil)
	Error(t, errors.New("x"))
	IsType(t, 1, 2)
	IsType(t, "a", "b")
}

func TestMessageAndSlices(t *testing.T) {
	if got := message(); got != "" {
		t.Fatalf("message() = %q", got)
	}
	if got := message("a %d", 1); got != "a 1" {
		t.Fatalf("message = %q", got)
	}
	if !equalIntSlice([]int{1, 2}, []int{1, 2}) || equalIntSlice([]int{1}, []int{2}) {
		t.Fatal("equalIntSlice mismatch")
	}
	if !equalStringSlice([]string{"a"}, []string{"a"}) || equalStringSlice([]string{"a"}, []string{"b"}) {
		t.Fatal("equalStringSlice mismatch")
	}
	if !isNil(nil) || isNil(1) {
		t.Fatal("isNil mismatch")
	}
	if !isTest("TestFoo", "Test") || isTest("BenchmarkFoo", "Test") {
		t.Fatal("isTest mismatch")
	}
}

func TestModuleCallPaths(t *testing.T) {
	// A real builtin module.
	res := Module(t, "fmt").Call("sprintf", "%d", 7)
	res.Expect("7")
	Module(t, "fmt").Call("nope").ExpectError()
	Module(t, "does-not-exist").Call("x").ExpectError()

	// A bare builtin function.
	fn := CallRes{T: t, O: &vm.BuiltinFunction{Name: "one", Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		return &vm.Int{Value: 1}, nil
	}}}
	fn.Call("whatever").Expect(1)

	// A map of builtins.
	m := CallRes{T: t, O: &vm.Map{Value: map[string]vm.Object{
		"two": &vm.BuiltinFunction{Name: "two", Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			return &vm.Int{Value: 2}, nil
		}},
		"notafn": &vm.Int{Value: 0},
	}}}
	m.Call("two").Expect(2)
	m.Call("missing").ExpectError()
	m.Call("notafn").ExpectError()

	// CallWithContext and CallWithPermissions go through the same path.
	Module(t, "fmt").CallWithContext(context.Background(), "sprintf", "%s", "x").Expect("x")
	Module(t, "sys").CallWithPermissions(vm.Permissions{AllowEnvRead: true}, "os").ExpectNoError()

	// A CallRes that already carries an error short-circuits.
	CallRes{T: t, E: errors.New("stop")}.Call("anything").ExpectError()
}

func TestExpectNoError(t *testing.T) {
	CallRes{T: t, O: &vm.Int{Value: 1}}.ExpectNoError()
	CallRes{T: t, O: &vm.Int{Value: 1}, E: errors.New("x")}.ExpectError()
}
