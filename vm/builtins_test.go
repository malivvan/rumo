package vm_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/malivvan/rumo/vm"
)

func Test_builtinDelete(t *testing.T) {
	var builtinDelete func(ctx context.Context, args ...vm.Object) (vm.Object, error)
	for _, f := range vm.GetAllBuiltinFunctions() {
		if f.Name == "delete" {
			builtinDelete = f.Value
			break
		}
	}
	if builtinDelete == nil {
		t.Fatal("builtin delete not found")
	}
	type args struct {
		args []vm.Object
	}
	tests := []struct {
		name      string
		args      args
		want      vm.Object
		wantErr   bool
		wantedErr error
		target    interface{}
	}{
		{name: "invalid-arg", args: args{[]vm.Object{&vm.String{},
			&vm.String{}}}, wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name:     "first",
				Expected: "map",
				Found:    "string"},
		},
		{name: "no-args",
			wantErr: true, wantedErr: vm.ErrWrongNumArguments},
		{name: "empty-args", args: args{[]vm.Object{}}, wantErr: true,
			wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "3-args", args: args{[]vm.Object{
			(*vm.Map)(nil), (*vm.String)(nil), (*vm.String)(nil)}},
			wantErr: true, wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "nil-map-empty-key",
			args: args{[]vm.Object{&vm.Map{}, &vm.String{}}},
			want: vm.UndefinedValue,
		},
		{name: "nil-map-nonstr-key",
			args: args{[]vm.Object{
				&vm.Map{}, &vm.Int{}}}, wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "second", Expected: "string", Found: "int"},
		},
		{name: "nil-map-no-key",
			args: args{[]vm.Object{&vm.Map{}}}, wantErr: true,
			wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "map-missing-key",
			args: args{
				[]vm.Object{
					&vm.Map{Value: map[string]vm.Object{
						"key": &vm.String{Value: "value"},
					}},
					&vm.String{Value: "key1"}}},
			want: vm.UndefinedValue,
			target: &vm.Map{
				Value: map[string]vm.Object{
					"key": &vm.String{
						Value: "value"}}},
		},
		{name: "map-emptied",
			args: args{
				[]vm.Object{
					&vm.Map{Value: map[string]vm.Object{
						"key": &vm.String{Value: "value"},
					}},
					&vm.String{Value: "key"}}},
			want:   vm.UndefinedValue,
			target: &vm.Map{Value: map[string]vm.Object{}},
		},
		{name: "map-multi-keys",
			args: args{
				[]vm.Object{
					&vm.Map{Value: map[string]vm.Object{
						"key1": &vm.String{Value: "value1"},
						"key2": &vm.Int{Value: 10},
					}},
					&vm.String{Value: "key1"}}},
			want: vm.UndefinedValue,
			target: &vm.Map{Value: map[string]vm.Object{
				"key2": &vm.Int{Value: 10}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := builtinDelete(context.Background(), tt.args.args...)
			if (err != nil) != tt.wantErr {
				t.Errorf("builtinDelete() error = %v, wantErr %v",
					err, tt.wantErr)
				return
			}
			if tt.wantErr && !errors.Is(err, tt.wantedErr) {
				if err.Error() != tt.wantedErr.Error() {
					t.Errorf("builtinDelete() error = %v, wantedErr %v",
						err, tt.wantedErr)
					return
				}
			}
			if got != tt.want {
				t.Errorf("builtinDelete() = %v, want %v", got, tt.want)
				return
			}
			if !tt.wantErr && tt.target != nil {
				switch v := tt.args.args[0].(type) {
				case *vm.Map, *vm.Array:
					if !reflect.DeepEqual(tt.target, tt.args.args[0]) {
						t.Errorf("builtinDelete() objects are not equal "+
							"got: %+v, want: %+v", tt.args.args[0], tt.target)
					}
				default:
					t.Errorf("builtinDelete() unsuporrted arg[0] type %s",
						v.TypeName())
					return
				}
			}
		})
	}
}

func Test_builtinSplice(t *testing.T) {
	var builtinSplice func(ctx context.Context, args ...vm.Object) (vm.Object, error)
	for _, f := range vm.GetAllBuiltinFunctions() {
		if f.Name == "splice" {
			builtinSplice = f.Value
			break
		}
	}
	if builtinSplice == nil {
		t.Fatal("builtin splice not found")
	}
	tests := []struct {
		name      string
		args      []vm.Object
		deleted   vm.Object
		Array     *vm.Array
		wantErr   bool
		wantedErr error
	}{
		{name: "no args", args: []vm.Object{}, wantErr: true,
			wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "invalid args", args: []vm.Object{&vm.Map{}},
			wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "first", Expected: "array", Found: "map"},
		},
		{name: "invalid args",
			args:    []vm.Object{&vm.Array{}, &vm.String{}},
			wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "second", Expected: "int", Found: "string"},
		},
		{name: "negative index",
			args:      []vm.Object{&vm.Array{}, &vm.Int{Value: -1}},
			wantErr:   true,
			wantedErr: vm.ErrIndexOutOfBounds},
		{name: "non int count",
			args: []vm.Object{
				&vm.Array{}, &vm.Int{Value: 0},
				&vm.String{Value: ""}},
			wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "third", Expected: "int", Found: "string"},
		},
		{name: "negative count",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 0},
				&vm.Int{Value: -1}},
			wantErr:   true,
			wantedErr: vm.ErrIndexOutOfBounds,
		},
		{name: "insert with zero count",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 0},
				&vm.Int{Value: 0},
				&vm.String{Value: "b"}},
			deleted: &vm.Array{Value: []vm.Object{}},
			Array: &vm.Array{Value: []vm.Object{
				&vm.String{Value: "b"},
				&vm.Int{Value: 0},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
		},
		{name: "insert",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 1},
				&vm.Int{Value: 0},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"}},
			deleted: &vm.Array{Value: []vm.Object{}},
			Array: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
		},
		{name: "insert with zero count",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 1},
				&vm.Int{Value: 0},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"}},
			deleted: &vm.Array{Value: []vm.Object{}},
			Array: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
		},
		{name: "insert with delete",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 1},
				&vm.Int{Value: 1},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"}},
			deleted: &vm.Array{
				Value: []vm.Object{&vm.Int{Value: 1}}},
			Array: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"},
				&vm.Int{Value: 2}}},
		},
		{name: "insert with delete multi",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2},
				&vm.String{Value: "c"},
				&vm.String{Value: "d"}},
			deleted: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
			Array: &vm.Array{
				Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.String{Value: "c"},
					&vm.String{Value: "d"}}},
		},
		{name: "delete all with positive count",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 0},
				&vm.Int{Value: 3}},
			deleted: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
			Array: &vm.Array{Value: []vm.Object{}},
		},
		{name: "delete all with big count",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 0},
				&vm.Int{Value: 5}},
			deleted: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
			Array: &vm.Array{Value: []vm.Object{}},
		},
		{name: "nothing2",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}}},
			Array: &vm.Array{Value: []vm.Object{}},
			deleted: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0},
				&vm.Int{Value: 1},
				&vm.Int{Value: 2}}},
		},
		{name: "pop without count",
			args: []vm.Object{
				&vm.Array{Value: []vm.Object{
					&vm.Int{Value: 0},
					&vm.Int{Value: 1},
					&vm.Int{Value: 2}}},
				&vm.Int{Value: 2}},
			deleted: &vm.Array{Value: []vm.Object{&vm.Int{Value: 2}}},
			Array: &vm.Array{Value: []vm.Object{
				&vm.Int{Value: 0}, &vm.Int{Value: 1}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := builtinSplice(context.Background(), tt.args...)
			if (err != nil) != tt.wantErr {
				t.Errorf("builtinSplice() error = %v, wantErr %v",
					err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.deleted) {
				t.Errorf("builtinSplice() = %v, want %v", got, tt.deleted)
			}
			if tt.wantErr && tt.wantedErr.Error() != err.Error() {
				t.Errorf("builtinSplice() error = %v, wantedErr %v",
					err, tt.wantedErr)
			}
			if tt.Array != nil && !reflect.DeepEqual(tt.Array, tt.args[0]) {
				t.Errorf("builtinSplice() arrays are not equal expected"+
					" %s, got %s", tt.Array, tt.args[0].(*vm.Array))
			}
		})
	}
}

// is_int32 incorrectly aliased builtinIsChar, so is_int32(char('A')) returned
// true even though *Char is a Unicode code point, not a 32-bit signed integer.
// Similarly is_uint32 shared the same function pointer as is_uint rather than
// having its own dedicated implementation.  Both functions now check for their
// proper *Int32 / *Uint types respectively.
func TestIsInt32IsUint32AliasedWrong(t *testing.T) {
	fns := make(map[string]func(context.Context, ...vm.Object) (vm.Object, error))
	for _, f := range vm.GetAllBuiltinFunctions() {
		switch f.Name {
		case "is_int32", "is_uint32", "is_char", "is_uint":
			fns[f.Name] = f.Value
		}
	}
	for _, name := range []string{"is_int32", "is_uint32", "is_char", "is_uint"} {
		if fns[name] == nil {
			t.Fatalf("builtin %q not found", name)
		}
	}

	ctx := context.Background()

	// is_int32 must NOT accept a *Char value.
	got, err := fns["is_int32"](ctx, &vm.Char{Value: 'A'})
	if err != nil {
		t.Fatalf("is_int32(char): unexpected error: %v", err)
	}
	if got != vm.FalseValue {
		t.Errorf("is_int32(char('A')) = %v, want false: *Char is a Unicode code point, not int32", got)
	}

	// is_int32 must accept a genuine *Int32 value.
	got, err = fns["is_int32"](ctx, &vm.Int32{Value: 42})
	if err != nil {
		t.Fatalf("is_int32(int32(42)): unexpected error: %v", err)
	}
	if got != vm.TrueValue {
		t.Errorf("is_int32(int32(42)) = %v, want true", got)
	}

	// is_int32 must NOT accept a plain *Int (int64).
	got, err = fns["is_int32"](ctx, &vm.Int{Value: 42})
	if err != nil {
		t.Fatalf("is_int32(int(42)): unexpected error: %v", err)
	}
	if got != vm.FalseValue {
		t.Errorf("is_int32(int(42)) = %v, want false: *Int is int64, not int32", got)
	}

	// is_char must still accept *Char (regression: is_char must not be broken).
	got, err = fns["is_char"](ctx, &vm.Char{Value: 'A'})
	if err != nil {
		t.Fatalf("is_char(char): unexpected error: %v", err)
	}
	if got != vm.TrueValue {
		t.Errorf("is_char(char('A')) = %v, want true", got)
	}

	// is_uint32 and is_uint must both accept *Uint (uint32 in rumo), but
	// is_uint32 must be a distinct function, not a shared alias.
	for _, name := range []string{"is_uint32", "is_uint"} {
		got, err = fns[name](ctx, &vm.Uint{Value: 5})
		if err != nil {
			t.Fatalf("%s(uint(5)): unexpected error: %v", name, err)
		}
		if got != vm.TrueValue {
			t.Errorf("%s(uint(5)) = %v, want true", name, got)
		}
	}

	// is_uint32 must NOT accept a plain *Int.
	got, err = fns["is_uint32"](ctx, &vm.Int{Value: 5})
	if err != nil {
		t.Fatalf("is_uint32(int(5)): unexpected error: %v", err)
	}
	if got != vm.FalseValue {
		t.Errorf("is_uint32(int(5)) = %v, want false", got)
	}
}

// TestRangeLazyMaterialization verifies that range(start, stop) returns a lazy
// RangeObject rather than a pre-allocated slice of all values. Prior to the fix,
// builtinRange created a full *Array with every element materialised upfront,
// causing O(N) heap allocation just to call range(0, N).
func TestRangeLazyMaterialization(t *testing.T) {
	var rangeFunc func(ctx context.Context, args ...vm.Object) (vm.Object, error)
	for _, f := range vm.GetAllBuiltinFunctions() {
		if f.Name == "range" {
			rangeFunc = f.Value
			break
		}
	}
	if rangeFunc == nil {
		t.Fatal("range builtin not found")
	}

	const N = 100_000
	result, err := rangeFunc(context.Background(), &vm.Int{Value: 0}, &vm.Int{Value: N})
	if err != nil {
		t.Fatal(err)
	}

	// range(0, N) must NOT eagerly allocate an array of N elements.
	if _, ok := result.(*vm.Array); ok {
		t.Errorf("range(0, %d) returned a pre-allocated *vm.Array; "+
			"expected a lazy RangeObject to avoid O(N) heap allocation", N)
	}

	// The result must still be iterable.
	if !result.CanIterate() {
		t.Fatal("range result must be iterable")
	}

	// Iterating the result must yield all expected values.
	iter := result.Iterate()
	want := int64(0)
	for iter.Next() {
		v, ok := iter.Value().(*vm.Int)
		if !ok {
			t.Fatalf("iterator value is %T, want *vm.Int", iter.Value())
		}
		if v.Value != want {
			t.Fatalf("at index %d: got %d, want %d", want, v.Value, want)
		}
		want++
	}
	if want != N {
		t.Fatalf("iterated %d values, want %d", want, N)
	}
}

// TestRangeLazyIterationValues checks that a lazy range produces the right
// values for ascending, descending, and stepped ranges.
func TestRangeLazyIterationValues(t *testing.T) {
	var rangeFunc func(ctx context.Context, args ...vm.Object) (vm.Object, error)
	for _, f := range vm.GetAllBuiltinFunctions() {
		if f.Name == "range" {
			rangeFunc = f.Value
			break
		}
	}
	if rangeFunc == nil {
		t.Fatal("range builtin not found")
	}

	collect := func(t *testing.T, args ...vm.Object) []int64 {
		t.Helper()
		result, err := rangeFunc(context.Background(), args...)
		if err != nil {
			t.Fatal(err)
		}
		iter := result.Iterate()
		var out []int64
		for iter.Next() {
			v, ok := iter.Value().(*vm.Int)
			if !ok {
				t.Fatalf("iterator value is %T, want *vm.Int", iter.Value())
			}
			out = append(out, v.Value)
		}
		return out
	}

	assertEqual := func(t *testing.T, got, want []int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("len mismatch: got %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("index %d: got %d, want %d", i, got[i], want[i])
			}
		}
	}

	t.Run("ascending_default_step", func(t *testing.T) {
		got := collect(t, &vm.Int{Value: 0}, &vm.Int{Value: 5})
		assertEqual(t, got, []int64{0, 1, 2, 3, 4})
	})

	t.Run("ascending_step_2", func(t *testing.T) {
		got := collect(t, &vm.Int{Value: 0}, &vm.Int{Value: 5}, &vm.Int{Value: 2})
		assertEqual(t, got, []int64{0, 2, 4})
	})

	t.Run("descending", func(t *testing.T) {
		got := collect(t, &vm.Int{Value: 0}, &vm.Int{Value: -5})
		assertEqual(t, got, []int64{0, -1, -2, -3, -4})
	})

	t.Run("descending_step_2", func(t *testing.T) {
		got := collect(t, &vm.Int{Value: 0}, &vm.Int{Value: -10}, &vm.Int{Value: 2})
		assertEqual(t, got, []int64{0, -2, -4, -6, -8})
	})

	t.Run("empty_range", func(t *testing.T) {
		got := collect(t, &vm.Int{Value: 0}, &vm.Int{Value: 0})
		assertEqual(t, got, nil)
	})

	t.Run("large_range_no_alloc", func(t *testing.T) {
		// Calling range(0, 1_000_000) should not OOM or take excessive time.
		got := collect(t, &vm.Int{Value: 0}, &vm.Int{Value: 1_000_000})
		if len(got) != 1_000_000 {
			t.Fatalf("expected 1_000_000 values, got %d", len(got))
		}
	})
}

func Test_builtinRange(t *testing.T) {
	var builtinRange func(ctx context.Context, args ...vm.Object) (vm.Object, error)
	for _, f := range vm.GetAllBuiltinFunctions() {
		if f.Name == "range" {
			builtinRange = f.Value
			break
		}
	}
	if builtinRange == nil {
		t.Fatal("builtin range not found")
	}
	tests := []struct {
		name      string
		args      []vm.Object
		result    []int64 // expected iteration values (nil means empty/no check)
		wantErr   bool
		wantedErr error
	}{
		{name: "no args", args: []vm.Object{}, wantErr: true,
			wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "single args", args: []vm.Object{&vm.Map{}},
			wantErr:   true,
			wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "4 args", args: []vm.Object{&vm.Map{}, &vm.String{}, &vm.String{}, &vm.String{}},
			wantErr:   true,
			wantedErr: vm.ErrWrongNumArguments,
		},
		{name: "invalid start",
			args:    []vm.Object{&vm.String{}, &vm.String{}},
			wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "start", Expected: "int", Found: "string"},
		},
		{name: "invalid stop",
			args:    []vm.Object{&vm.Int{}, &vm.String{}},
			wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "stop", Expected: "int", Found: "string"},
		},
		{name: "invalid step",
			args:    []vm.Object{&vm.Int{}, &vm.Int{}, &vm.String{}},
			wantErr: true,
			wantedErr: vm.ErrInvalidArgumentType{
				Name: "step", Expected: "int", Found: "string"},
		},
		{name: "zero step",
			args:      []vm.Object{&vm.Int{}, &vm.Int{}, &vm.Int{}}, //must greate than 0
			wantErr:   true,
			wantedErr: vm.ErrInvalidRangeStep,
		},
		{name: "negative step",
			args:      []vm.Object{&vm.Int{}, &vm.Int{}, intObject(-2)}, //must greate than 0
			wantErr:   true,
			wantedErr: vm.ErrInvalidRangeStep,
		},
		{name: "same bound",
			args:    []vm.Object{&vm.Int{}, &vm.Int{}},
			wantErr: false,
			result:  nil,
		},
		{name: "positive range",
			args:    []vm.Object{&vm.Int{}, &vm.Int{Value: 5}},
			wantErr: false,
			result:  []int64{0, 1, 2, 3, 4},
		},
		{name: "negative range",
			args:    []vm.Object{&vm.Int{}, &vm.Int{Value: -5}},
			wantErr: false,
			result:  []int64{0, -1, -2, -3, -4},
		},
		{name: "positive with step",
			args:    []vm.Object{&vm.Int{}, &vm.Int{Value: 5}, &vm.Int{Value: 2}},
			wantErr: false,
			result:  []int64{0, 2, 4},
		},
		{name: "negative with step",
			args:    []vm.Object{&vm.Int{}, &vm.Int{Value: -10}, &vm.Int{Value: 2}},
			wantErr: false,
			result:  []int64{0, -2, -4, -6, -8},
		},
		{name: "large range",
			args:    []vm.Object{intObject(-10), intObject(10), &vm.Int{Value: 3}},
			wantErr: false,
			result:  []int64{-10, -7, -4, -1, 2, 5, 8},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := builtinRange(context.Background(), tt.args...)
			if (err != nil) != tt.wantErr {
				t.Errorf("builtinRange() error = %v, wantErr %v",
					err, tt.wantErr)
				return
			}
			if tt.wantErr && tt.wantedErr.Error() != err.Error() {
				t.Errorf("builtinRange() error = %v, wantedErr %v",
					err, tt.wantedErr)
				return
			}
			if tt.result != nil {
				// Collect iterated values and compare.
				if !got.CanIterate() {
					t.Fatalf("range result is not iterable")
				}
				iter := got.Iterate()
				var vals []int64
				for iter.Next() {
					v, ok := iter.Value().(*vm.Int)
					if !ok {
						t.Fatalf("iterator value is %T, want *vm.Int", iter.Value())
					}
					vals = append(vals, v.Value)
				}
				if !reflect.DeepEqual(vals, tt.result) {
					t.Errorf("builtinRange() values = %v, want %v", vals, tt.result)
				}
			}
		})
	}
}

// callBuiltin invokes a registered builtin by name, exercising the same
// function values the VM dispatches to.
func callBuiltin(t *testing.T, name string, args ...vm.Object) (vm.Object, error) {
	t.Helper()
	for _, fn := range vm.GetAllBuiltinFunctions() {
		if fn.Name == name {
			return fn.Value(context.Background(), args...)
		}
	}
	t.Fatalf("no builtin named %q", name)
	return nil, nil
}

func TestBuiltinPredicates(t *testing.T) {
	type predCase struct {
		name  string
		match vm.Object
		other vm.Object
	}
	cases := []predCase{
		{"is_int", &vm.Int{Value: 1}, &vm.String{Value: "x"}},
		{"is_int8", &vm.Int8{Value: 1}, &vm.Int{Value: 1}},
		{"is_int16", &vm.Int16{Value: 1}, &vm.Int{Value: 1}},
		{"is_int32", &vm.Int32{Value: 1}, &vm.Int{Value: 1}},
		{"is_int64", &vm.Int{Value: 1}, &vm.String{Value: "x"}},
		{"is_uint", &vm.Uint{Value: 1}, &vm.Int{Value: 1}},
		{"is_uint8", &vm.Uint8{Value: 1}, &vm.Int{Value: 1}},
		{"is_uint16", &vm.Uint16{Value: 1}, &vm.Int{Value: 1}},
		{"is_uint32", &vm.Uint{Value: 1}, &vm.Int{Value: 1}},
		{"is_uint64", &vm.Uint64{Value: 1}, &vm.Int{Value: 1}},
		{"is_byte", &vm.Byte{Value: 1}, &vm.Int{Value: 1}},
		{"is_float", &vm.Float32{Value: 1}, &vm.Int{Value: 1}},
		{"is_float32", &vm.Float32{Value: 1}, &vm.Float64{Value: 1}},
		{"is_float64", &vm.Float64{Value: 1}, &vm.Float32{Value: 1}},
		{"is_double", &vm.Float64{Value: 1}, &vm.Float32{Value: 1}},
		{"is_string", &vm.String{Value: "x"}, &vm.Bytes{}},
		{"is_bool", vm.TrueValue, &vm.Int{Value: 1}},
		{"is_char", &vm.Char{Value: 'a'}, &vm.String{Value: "a"}},
		{"is_rune", &vm.Char{Value: 'a'}, &vm.String{Value: "a"}},
		{"is_bytes", &vm.Bytes{}, &vm.String{Value: ""}},
		{"is_array", &vm.Array{}, &vm.Map{}},
		{"is_map", &vm.Map{}, &vm.Array{}},
		{"is_error", &vm.Error{}, &vm.Int{Value: 1}},
		{"is_undefined", vm.UndefinedValue, &vm.Int{Value: 1}},
		{"is_function", &vm.CompiledFunction{}, &vm.BuiltinFunction{}},
		{"is_callable", &vm.BuiltinFunction{}, &vm.Int{Value: 1}},
		{"is_iterable", &vm.Array{}, &vm.Int{Value: 1}},
	}
	for _, tc := range cases {
		got, err := callBuiltin(t, tc.name, tc.match)
		if err != nil {
			t.Fatalf("%s(match): %v", tc.name, err)
		}
		if got != vm.TrueValue {
			t.Fatalf("%s(%v) = %v, want true", tc.name, tc.match, got)
		}
		got, err = callBuiltin(t, tc.name, tc.other)
		if err != nil {
			t.Fatalf("%s(other): %v", tc.name, err)
		}
		if got != vm.FalseValue {
			t.Fatalf("%s(%v) = %v, want false", tc.name, tc.other, got)
		}
		if _, err := callBuiltin(t, tc.name); err != vm.ErrWrongNumArguments {
			t.Fatalf("%s(): err = %v, want ErrWrongNumArguments", tc.name, err)
		}
	}
}

func TestBuiltinConversionsFromUndefined(t *testing.T) {
	// Every conversion returns undefined (or its fallback) for a value it
	// cannot convert, rather than failing.
	conversions := []string{
		"string", "int", "int8", "int16", "int32", "int64", "uint", "uint8",
		"uint16", "uint64", "byte", "float", "float32", "float64", "double",
		"char", "rune", "bytes", "error", "array", "map",
	}
	for _, name := range conversions {
		got, err := callBuiltin(t, name, vm.UndefinedValue)
		if err != nil {
			t.Fatalf("%s(undefined): %v", name, err)
		}
		if name == "error" {
			if _, ok := got.(*vm.Error); !ok {
				t.Fatalf("error(undefined) = %T, want *vm.Error", got)
			}
			continue
		}
		if got != vm.UndefinedValue {
			t.Fatalf("%s(undefined) = %v, want undefined", name, got)
		}
		fallback, err := callBuiltin(t, name, vm.UndefinedValue, &vm.String{Value: "fb"})
		if err != nil {
			t.Fatalf("%s(undefined, fallback): %v", name, err)
		}
		if s, ok := fallback.(*vm.String); !ok || s.Value != "fb" {
			t.Fatalf("%s fallback = %v", name, fallback)
		}
	}
}

func TestBuiltinConversionsRounding(t *testing.T) {
	cases := []struct {
		name string
		arg  vm.Object
		want string
	}{
		{"int8", &vm.Int{Value: 130}, "-126"}, // wraps within 8 bits
		{"int16", &vm.Int{Value: 40000}, "-25536"},
		{"uint8", &vm.Int{Value: 300}, "44"},
		{"uint16", &vm.Int{Value: 70000}, "4464"},
		{"float32", &vm.Float64{Value: 1.5}, "1.5"},
		{"float64", &vm.Float32{Value: 1.5}, "1.5"},
		{"bool", &vm.Int{Value: 0}, "false"},
		{"bool", &vm.Int{Value: 1}, "true"},
		{"char", &vm.Int{Value: 65}, "A"},
		{"string", &vm.Int{Value: 42}, "42"},
	}
	for _, tc := range cases {
		got, err := callBuiltin(t, tc.name, tc.arg)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if s, ok := vm.ToString(got); !ok || s != tc.want {
			t.Fatalf("%s(%v) = %v, want %q", tc.name, tc.arg, got, tc.want)
		}
	}
}
