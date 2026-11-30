package module_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
	"github.com/malivvan/rumo/vm/require"
)

func TestFuncAIR(t *testing.T) {
	uf := module.Func(func(int) {})
	ret, err := funcCall(uf, &vm.Int{Value: 10})
	require.NoError(t, err)
	require.Equal(t, vm.UndefinedValue, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAR(t *testing.T) {
	uf := module.Func(func() {})
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, vm.UndefinedValue, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARI(t *testing.T) {
	uf := module.Func(func() int { return 10 })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 10}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARE(t *testing.T) {
	uf := module.Func(func() error { return nil })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	uf = module.Func(func() error { return errors.New("some error") })
	ret, err = funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Error{
		Value: &vm.String{Value: "some error"},
	}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARIsE(t *testing.T) {
	uf := module.Func(func() ([]int, error) {
		return []int{1, 2, 3}, nil
	})
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, array(&vm.Int{Value: 1},
		&vm.Int{Value: 2}, &vm.Int{Value: 3}), ret)
	uf = module.Func(func() ([]int, error) {
		return nil, errors.New("some error")
	})
	ret, err = funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Error{
		Value: &vm.String{Value: "some error"},
	}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARS(t *testing.T) {
	uf := module.Func(func() string { return "foo" })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "foo"}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARSE(t *testing.T) {
	uf := module.Func(func() (string, error) { return "foo", nil })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "foo"}, ret)
	uf = module.Func(func() (string, error) {
		return "", errors.New("some error")
	})
	ret, err = funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Error{
		Value: &vm.String{Value: "some error"},
	}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARSs(t *testing.T) {
	uf := module.Func(func() []string { return []string{"foo", "bar"} })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, array(&vm.String{Value: "foo"},
		&vm.String{Value: "bar"}), ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASRE(t *testing.T) {
	uf := module.Func(func(a string) error { return nil })
	ret, err := funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	uf = module.Func(func(a string) error {
		return errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t, &vm.Error{
		Value: &vm.String{Value: "some error"},
	}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASRS(t *testing.T) {
	uf := module.Func(func(a string) string { return a })
	ret, err := funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "foo"}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASRSs(t *testing.T) {
	uf := module.Func(func(a string) []string { return []string{a} })
	ret, err := funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t, array(&vm.String{Value: "foo"}), ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASI64RE(t *testing.T) {
	uf := module.Func(func(a string, b int64) error { return nil })
	ret, err := funcCall(uf, &vm.String{Value: "foo"}, &vm.Int{Value: 5})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	uf = module.Func(func(a string, b int64) error {
		return errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.String{Value: "foo"}, &vm.Int{Value: 5})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAIIRE(t *testing.T) {
	uf := module.Func(func(a, b int) error { return nil })
	ret, err := funcCall(uf, &vm.Int{Value: 5}, &vm.Int{Value: 7})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	uf = module.Func(func(a, b int) error {
		return errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.Int{Value: 5}, &vm.Int{Value: 7})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASIIRE(t *testing.T) {
	uf := module.Func(func(a string, b, c int) error { return nil })
	ret, err := funcCall(uf, &vm.String{Value: "foo"}, &vm.Int{Value: 5},
		&vm.Int{Value: 7})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	uf = module.Func(func(a string, b, c int) error {
		return errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.String{Value: "foo"}, &vm.Int{Value: 5},
		&vm.Int{Value: 7})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASRSE(t *testing.T) {
	uf := module.Func(func(a string) (string, error) { return a, nil })
	ret, err := funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "foo"}, ret)
	uf = module.Func(func(a string) (string, error) {
		return a, errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASSRE(t *testing.T) {
	uf := module.Func(func(a, b string) error { return nil })
	ret, err := funcCall(uf, &vm.String{Value: "foo"},
		&vm.String{Value: "bar"})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	uf = module.Func(func(a, b string) error {
		return errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.String{Value: "foo"},
		&vm.String{Value: "bar"})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf, &vm.String{Value: "foo"})
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASsRS(t *testing.T) {
	uf := module.Func(func(a []string, b string) string {
		return strings.Join(a, b)
	})
	ret, err := funcCall(uf, array(&vm.String{Value: "foo"},
		&vm.String{Value: "bar"}), &vm.String{Value: " "})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "foo bar"}, ret)
	_, err = funcCall(uf, &vm.String{Value: "foo"})
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARF(t *testing.T) {
	uf := module.Func(func() float64 { return 10.0 })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Float{Value: 10.0}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAFRF(t *testing.T) {
	uf := module.Func(func(a float64) float64 { return a })
	ret, err := funcCall(uf, &vm.Float{Value: 10.0})
	require.NoError(t, err)
	require.Equal(t, &vm.Float{Value: 10.0}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAIRF(t *testing.T) {
	uf := module.Func(func(a int) float64 {
		return float64(a)
	})
	ret, err := funcCall(uf, &vm.Int{Value: 10.0})
	require.NoError(t, err)
	require.Equal(t, &vm.Float{Value: 10.0}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAFRI(t *testing.T) {
	uf := module.Func(func(a float64) int {
		return int(a)
	})
	ret, err := funcCall(uf, &vm.Float{Value: 10.5})
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 10}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAFRB(t *testing.T) {
	uf := module.Func(func(a float64) bool {
		return a > 0.0
	})
	ret, err := funcCall(uf, &vm.Float{Value: 0.1})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAFFRF(t *testing.T) {
	uf := module.Func(func(a, b float64) float64 {
		return a + b
	})
	ret, err := funcCall(uf, &vm.Float{Value: 10.0},
		&vm.Float{Value: 20.0})
	require.NoError(t, err)
	require.Equal(t, &vm.Float{Value: 30.0}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASIRS(t *testing.T) {
	uf := module.Func(func(a string, b int) string {
		return strings.Repeat(a, b)
	})
	ret, err := funcCall(uf, &vm.String{Value: "ab"}, &vm.Int{Value: 2})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "abab"}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAIFRF(t *testing.T) {
	uf := module.Func(func(a int, b float64) float64 {
		return float64(a) + b
	})
	ret, err := funcCall(uf, &vm.Int{Value: 10}, &vm.Float{Value: 20.0})
	require.NoError(t, err)
	require.Equal(t, &vm.Float{Value: 30.0}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAFIRF(t *testing.T) {
	uf := module.Func(func(a float64, b int) float64 {
		return a + float64(b)
	})
	ret, err := funcCall(uf, &vm.Float{Value: 10.0}, &vm.Int{Value: 20})
	require.NoError(t, err)
	require.Equal(t, &vm.Float{Value: 30.0}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAFIRB(t *testing.T) {
	uf := module.Func(func(a float64, b int) bool {
		return a < float64(b)
	})
	ret, err := funcCall(uf, &vm.Float{Value: 10.0}, &vm.Int{Value: 20})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAIRSsE(t *testing.T) {
	uf := module.Func(func(a int) ([]string, error) {
		return []string{"foo", "bar"}, nil
	})
	ret, err := funcCall(uf, &vm.Int{Value: 10})
	require.NoError(t, err)
	require.Equal(t, array(&vm.String{Value: "foo"},
		&vm.String{Value: "bar"}), ret)
	uf = module.Func(func(a int) ([]string, error) {
		return nil, errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.Int{Value: 10})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASSRSs(t *testing.T) {
	uf := module.Func(func(a, b string) []string {
		return []string{a, b}
	})
	ret, err := funcCall(uf, &vm.String{Value: "foo"},
		&vm.String{Value: "bar"})
	require.NoError(t, err)
	require.Equal(t, array(&vm.String{Value: "foo"},
		&vm.String{Value: "bar"}), ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASSIRSs(t *testing.T) {
	uf := module.Func(func(a, b string, c int) []string {
		return []string{a, b, strconv.Itoa(c)}
	})
	ret, err := funcCall(uf, &vm.String{Value: "foo"},
		&vm.String{Value: "bar"}, &vm.Int{Value: 5})
	require.NoError(t, err)
	require.Equal(t, array(&vm.String{Value: "foo"},
		&vm.String{Value: "bar"}, &vm.String{Value: "5"}), ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARB(t *testing.T) {
	uf := module.Func(func() bool { return true })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARYE(t *testing.T) {
	uf := module.Func(func() ([]byte, error) {
		return []byte("foo bar"), nil
	})
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Bytes{Value: []byte("foo bar")}, ret)
	uf = module.Func(func() ([]byte, error) {
		return nil, errors.New("some error")
	})
	ret, err = funcCall(uf)
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf, vm.TrueValue)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASRIE(t *testing.T) {
	uf := module.Func(func(a string) (int, error) { return 5, nil })
	ret, err := funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 5}, ret)
	uf = module.Func(func(a string) (int, error) {
		return 0, errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.String{Value: "foo"})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAYRIE(t *testing.T) {
	uf := module.Func(func(a []byte) (int, error) { return 5, nil })
	ret, err := funcCall(uf, &vm.Bytes{Value: []byte("foo")})
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 5}, ret)
	uf = module.Func(func(a []byte) (int, error) {
		return 0, errors.New("some error")
	})
	ret, err = funcCall(uf, &vm.Bytes{Value: []byte("foo")})
	require.NoError(t, err)
	require.Equal(t,
		&vm.Error{Value: &vm.String{Value: "some error"}}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASSRI(t *testing.T) {
	uf := module.Func(func(a, b string) int { return len(a) + len(b) })
	ret, err := funcCall(uf,
		&vm.String{Value: "foo"}, &vm.String{Value: "bar"})
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 6}, ret)
	_, err = funcCall(uf, &vm.String{Value: "foo"})
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASSRS(t *testing.T) {
	uf := module.Func(func(a, b string) string { return a + b })
	ret, err := funcCall(uf,
		&vm.String{Value: "foo"}, &vm.String{Value: "bar"})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "foobar"}, ret)
	_, err = funcCall(uf, &vm.String{Value: "foo"})
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASSRB(t *testing.T) {
	uf := module.Func(func(a, b string) bool { return len(a) > len(b) })
	ret, err := funcCall(uf,
		&vm.String{Value: "123"}, &vm.String{Value: "12"})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)
	_, err = funcCall(uf, &vm.String{Value: "foo"})
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAIRS(t *testing.T) {
	uf := module.Func(func(a int) string { return strconv.Itoa(a) })
	ret, err := funcCall(uf, &vm.Int{Value: 55})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "55"}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAIRIs(t *testing.T) {
	uf := module.Func(func(a int) []int { return []int{a, a} })
	ret, err := funcCall(uf, &vm.Int{Value: 55})
	require.NoError(t, err)
	require.Equal(t, array(&vm.Int{Value: 55}, &vm.Int{Value: 55}), ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAI64R(t *testing.T) {
	uf := module.Func(func(a int) {})
	ret, err := funcCall(uf, &vm.Int{Value: 55})
	require.NoError(t, err)
	require.Equal(t, vm.UndefinedValue, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncARI64(t *testing.T) {
	uf := module.Func(func() int64 { return 55 })
	ret, err := funcCall(uf)
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 55}, ret)
	_, err = funcCall(uf, &vm.Int{Value: 55})
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncASsSRS(t *testing.T) {
	uf := module.Func(func(a []string, b string) string {
		return strings.Join(a, b)
	})
	ret, err := funcCall(uf,
		array(&vm.String{Value: "abc"}, &vm.String{Value: "def"}),
		&vm.String{Value: "-"})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "abc-def"}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func TestFuncAI64RI64(t *testing.T) {
	uf := module.Func(func(a int64) int64 { return a * 2 })
	ret, err := funcCall(uf, &vm.Int{Value: 55})
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 110}, ret)
	_, err = funcCall(uf)
	require.Equal(t, vm.ErrWrongNumArguments, err)
}

func funcCall(
	fn vm.CallableFunc,
	args ...vm.Object,
) (vm.Object, error) {
	userFunc := &vm.BuiltinFunction{Value: fn}
	return userFunc.Call(context.Background(), args...)
}

func array(elements ...vm.Object) *vm.Array {
	return &vm.Array{Value: elements}
}

// callCtx invokes a CallableFunc with an explicit context, so limit-sensitive
// wrappers can be exercised against a VM configuration.
func callCtx(ctx context.Context, fn vm.CallableFunc, args ...vm.Object) (vm.Object, error) {
	return (&vm.BuiltinFunction{Value: fn}).Call(ctx, args...)
}

func ctxWithConfig(t *testing.T, cfg *vm.Config) context.Context {
	t.Helper()
	v := vm.NewVM(context.Background(), &vm.Bytecode{MainFunction: &vm.CompiledFunction{}}, nil, cfg)
	return v.Context()
}

func TestBuiltinModuleRegistry(t *testing.T) {
	m := module.NewBuiltin()
	m.Func("join(a string, b string) (c string) joins", func(a, b string) string { return a + b })
	m.Const("answer int the answer", 42)

	objects := m.Objects()
	if len(objects) != 2 {
		t.Fatalf("Objects() has %d entries, want 2", len(objects))
	}
	fn, ok := objects["join"].(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("join is %T, want *vm.BuiltinFunction", objects["join"])
	}
	ret, err := callCtx(context.Background(), fn.Value, &vm.String{Value: "a"}, &vm.String{Value: "b"})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "ab"}, ret)
	require.Equal(t, &vm.Int{Value: 42}, objects["answer"])

	exports := m.Exports()
	join := exports["join"]
	if join == nil {
		t.Fatal("missing export for join")
	}
	if join.Name != "join" || join.Comment != "joins" {
		t.Fatalf("export = %+v", join)
	}
	// Inputs/Output hold "<name> <type>" pairs: [[a string] [b string]] and
	// [c string].
	if len(join.Inputs) != 2 || join.Inputs[0][0] != "a" || join.Inputs[1][0] != "b" {
		t.Fatalf("export inputs = %+v", join.Inputs)
	}
	if len(join.Output) != 2 || join.Output[0] != "c" {
		t.Fatalf("export output = %+v", join.Output)
	}

	// Both accessors must copy: mutating the result may not affect the module.
	delete(objects, "join")
	join.Inputs[0][0] = "changed"
	join.Output[0] = "changed"
	again := m.Objects()
	if _, ok := again["join"]; !ok {
		t.Fatal("Objects() exposed the module's internal map")
	}
	fresh := m.Exports()["join"]
	if fresh.Inputs[0][0] != "a" || fresh.Output[0] != "c" {
		t.Fatalf("Exports() exposed the module's internal export: %+v", fresh)
	}
}

func TestBuiltinModuleTryFuncAndTryConst(t *testing.T) {
	m := module.NewBuiltin()

	if _, err := m.TryFunc("ok() () ok", func() {}); err != nil {
		t.Fatalf("TryFunc valid: %v", err)
	}
	if _, err := m.TryFunc("", func() {}); err == nil {
		t.Fatal("TryFunc bad definition: expected an error")
	}
	if _, err := m.TryFunc("x() () x", 42); err == nil {
		t.Fatal("TryFunc unsupported implementation: expected an error")
	}
	if _, err := m.TryConst("num int n", 7); err != nil {
		t.Fatalf("TryConst valid: %v", err)
	}
	if _, err := m.TryConst("", 7); err == nil {
		t.Fatal("TryConst bad definition: expected an error")
	}

	objects := m.Objects()
	if _, ok := objects["ok"]; !ok {
		t.Fatal("TryFunc did not register the function")
	}
	if _, ok := objects["x"]; ok {
		t.Fatal("TryFunc registered an unsupported implementation")
	}
	require.Equal(t, &vm.Int{Value: 7}, objects["num"])
}

func TestFuncAI64RS(t *testing.T) {
	fn := module.Func(func(i int64) string { return strings.Repeat("x", int(i)) })

	ret, err := funcCall(fn, &vm.Int{Value: 2})
	require.NoError(t, err)
	require.Equal(t, &vm.String{Value: "xx"}, ret)

	_, err = funcCall(fn)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(fn, vm.UndefinedValue)
	requireInvalidArgumentType(t, err)

	// MaxStringLen is enforced on the result.
	_, err = callCtx(ctxWithConfig(t, &vm.Config{MaxStringLen: 1}), fn, &vm.Int{Value: 2})
	require.Equal(t, vm.ErrStringLimit, err)
}

func TestFuncASI64RS(t *testing.T) {
	fn := module.Func(func(i int64) int64 { return i * 2 })

	ret, err := funcCall(fn, &vm.Int{Value: 21})
	require.NoError(t, err)
	require.Equal(t, &vm.Int{Value: 42}, ret)
	_, err = funcCall(fn)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(fn, vm.UndefinedValue)
	requireInvalidArgumentType(t, err)
}

func TestFuncASRSsE(t *testing.T) {
	fn := module.Func(func(s string) ([]string, error) {
		if s == "err" {
			return nil, errors.New("boom")
		}
		return strings.Split(s, ","), nil
	})

	ret, err := funcCall(fn, &vm.String{Value: "a,b"})
	require.NoError(t, err)
	require.Equal(t, array(&vm.String{Value: "a"}, &vm.String{Value: "b"}), ret)

	// A Go error becomes an error object, not a Go-level failure.
	failed, err := funcCall(fn, &vm.String{Value: "err"})
	require.NoError(t, err)
	if _, ok := failed.(*vm.Error); !ok {
		t.Fatalf("error result = %T, want *vm.Error", failed)
	}

	_, err = funcCall(fn)
	require.Equal(t, vm.ErrWrongNumArguments, err)
	_, err = funcCall(fn, vm.UndefinedValue)
	requireInvalidArgumentType(t, err)

	_, err = callCtx(ctxWithConfig(t, &vm.Config{MaxStringLen: 1}), fn, &vm.String{Value: "long,value"})
	require.Equal(t, vm.ErrStringLimit, err)
}

func TestFuncAYRYE(t *testing.T) {
	fn := module.Func(func(b []byte) ([]byte, error) {
		if string(b) == "err" {
			return nil, errors.New("boom")
		}
		return append([]byte("got:"), b...), nil
	})

	ret, err := funcCall(fn, &vm.Bytes{Value: []byte("x")})
	require.NoError(t, err)
	require.Equal(t, &vm.Bytes{Value: []byte("got:x")}, ret)

	failed, err := funcCall(fn, &vm.Bytes{Value: []byte("err")})
	require.NoError(t, err)
	if _, ok := failed.(*vm.Error); !ok {
		t.Fatalf("error result = %T, want *vm.Error", failed)
	}
	_, err = funcCall(fn, vm.UndefinedValue)
	requireInvalidArgumentType(t, err)
	_, err = callCtx(ctxWithConfig(t, &vm.Config{MaxBytesLen: 1}), fn, &vm.Bytes{Value: []byte("xx")})
	require.Equal(t, vm.ErrBytesLimit, err)
}

func TestFuncAYRE(t *testing.T) {
	fn := module.Func(func(b []byte) error {
		if string(b) == "err" {
			return errors.New("boom")
		}
		return nil
	})

	ret, err := funcCall(fn, &vm.Bytes{Value: []byte("ok")})
	require.NoError(t, err)
	require.Equal(t, vm.TrueValue, ret)

	failed, err := funcCall(fn, &vm.Bytes{Value: []byte("err")})
	require.NoError(t, err)
	if _, ok := failed.(*vm.Error); !ok {
		t.Fatalf("error result = %T, want *vm.Error", failed)
	}
	_, err = funcCall(fn, vm.UndefinedValue)
	requireInvalidArgumentType(t, err)
}

// requireInvalidArgumentType asserts that err is the typed argument error the
// callable wrappers return for unconvertible arguments.
func requireInvalidArgumentType(t *testing.T, err error) {
	t.Helper()
	var invalid vm.ErrInvalidArgumentType
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v (%T), want vm.ErrInvalidArgumentType", err, err)
	}
}
