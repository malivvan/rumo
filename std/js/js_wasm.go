//go:build js && wasm

// Package js exposes the browser's JavaScript environment to rumo scripts. It
// mirrors Go's syscall/js package: JS values are wrapped as the script-visible
// "js-value" object, callbacks are created with func_of (and must be released),
// and rumo values are converted to JS values on the way in.
//
// The module is only available on js/wasm builds; stdlib_js.go registers it
// there, and the non-wasm stub reports Available == false. Hosts can further
// restrict access with Script.SetImports / GetModuleMap.
package js

import (
	"context"
	"fmt"
	"sync"
	sysjs "syscall/js"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

// Available reports whether the js module can be used in this build.
const Available = true

// Module is the builtin `js` standard-library module.
var Module = module.NewBuiltin().
	Func("global() (v js-value)					returns the JavaScript global object (globalThis)", jsGlobal).
	Func("value_of(v object) (v js-value)		converts a rumo value to a JavaScript value", jsValueOf).
	Func("null() (v js-value)					returns the JavaScript null value", jsNull).
	Func("undefined() (v js-value)				returns the JavaScript undefined value", jsUndefined).
	Func("func_of(fn func) (v js-value)			wraps a rumo function as a JavaScript callback; call release() when done", jsFuncOf).
	Func("copy_bytes_to_go(v js-value) (b bytes)	copies a JavaScript Uint8Array into bytes", jsCopyBytesToGo).
	Func("copy_bytes_to_js(b bytes) (v js-value)	creates a JavaScript Uint8Array from bytes", jsCopyBytesToJS).
	Func("value_type(v js-value) (t string)		returns the JavaScript type name of a value", jsValueType)

// Value wraps a JavaScript value. It is the script-visible "js-value" object:
// reserved names resolve to bound methods, every other name is a property.
type Value struct {
	vm.ObjectImpl
	mu       sync.Mutex
	v        sysjs.Value
	fn       *sysjs.Func // non-nil for callbacks created by this module
	released bool
}

func wrap(v sysjs.Value) *Value { return &Value{v: v} }

func asValue(o vm.Object) (*Value, error) {
	v, ok := o.(*Value)
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "value",
			Expected: "js-value",
			Found:    o.TypeName(),
		}
	}
	return v, nil
}

func argErr(name, expected string, found vm.Object) error {
	return vm.ErrInvalidArgumentType{Name: name, Expected: expected, Found: found.TypeName()}
}

// guard converts panics raised by syscall/js (thrown JS exceptions) into Go
// errors so they surface as rumo runtime errors instead of crashing the host.
func guard(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("js: %v", r)
		}
	}()
	fn()
	return nil
}

func typeName(t sysjs.Type) string {
	if s := t.String(); s != "" {
		return s
	}
	return "unknown"
}

func consoleError(msg string) {
	defer func() { _ = recover() }()
	console := sysjs.Global().Get("console")
	if console.Truthy() {
		console.Call("error", msg)
	}
}

// ---------------------------------------------------------------------------
// Module functions
// ---------------------------------------------------------------------------

func jsGlobal(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 0 {
		return nil, vm.ErrWrongNumArguments
	}
	return wrap(sysjs.Global()), nil
}

func jsValueOf(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	v, err := toJS(ctx, args[0])
	if err != nil {
		return nil, err
	}
	return wrap(v), nil
}

func jsNull(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 0 {
		return nil, vm.ErrWrongNumArguments
	}
	return wrap(sysjs.Null()), nil
}

func jsUndefined(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 0 {
		return nil, vm.ErrWrongNumArguments
	}
	return wrap(sysjs.Undefined()), nil
}

func jsFuncOf(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	return newCallback(ctx, args[0])
}

func jsCopyBytesToGo(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	v, err := asValue(args[0])
	if err != nil {
		return nil, err
	}
	var n int
	if err := guard(func() { n = v.v.Length() }); err != nil {
		return nil, err
	}
	if n < 0 {
		n = 0
	}
	if cfg := vm.ConfigFromContext(ctx); cfg.MaxBytesLen > 0 && n > cfg.MaxBytesLen {
		return nil, vm.ErrBytesLimit
	}
	dst := make([]byte, n)
	var copied int
	if err := guard(func() { copied = sysjs.CopyBytesToGo(dst, v.v) }); err != nil {
		return nil, err
	}
	return &vm.Bytes{Value: dst[:copied]}, nil
}

func jsCopyBytesToJS(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	b, ok := args[0].(*vm.Bytes)
	if !ok {
		return nil, argErr("first", "bytes", args[0])
	}
	v, err := bytesToJS(b.Value)
	if err != nil {
		return nil, err
	}
	return wrap(v), nil
}

func jsValueType(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	v, err := asValue(args[0])
	if err != nil {
		return nil, err
	}
	return &vm.String{Value: typeName(v.v.Type())}, nil
}

// ---------------------------------------------------------------------------
// Conversions
// ---------------------------------------------------------------------------

func bytesToJS(b []byte) (sysjs.Value, error) {
	var arr sysjs.Value
	if err := guard(func() {
		arr = sysjs.Global().Get("Uint8Array").New(len(b))
		sysjs.CopyBytesToJS(arr, b)
	}); err != nil {
		return sysjs.Undefined(), err
	}
	return arr, nil
}

func toJSArgs(ctx context.Context, args []vm.Object) ([]any, error) {
	out := make([]any, len(args))
	for i, a := range args {
		jsv, err := toJS(ctx, a)
		if err != nil {
			return nil, err
		}
		out[i] = jsv
	}
	return out, nil
}

// toJS converts a rumo value to a JavaScript value. Callables become JS
// callbacks; cycles and very deep nesting are rejected.
func toJS(ctx context.Context, o vm.Object) (sysjs.Value, error) {
	return toJSSeen(ctx, o, make(map[vm.Object]bool), 0)
}

func toJSSeen(ctx context.Context, o vm.Object, seen map[vm.Object]bool, depth int) (sysjs.Value, error) {
	if depth > 64 {
		return sysjs.Undefined(), fmt.Errorf("js: value nesting too deep")
	}
	if o == nil {
		return sysjs.Undefined(), nil
	}
	switch x := o.(type) {
	case *Value:
		return x.v, nil
	case *vm.Undefined:
		return sysjs.Undefined(), nil
	case *vm.Bool:
		b, _ := vm.ToBool(x)
		return sysjs.ValueOf(b), nil
	case *vm.String:
		return sysjs.ValueOf(x.Value), nil
	case *vm.Char:
		return sysjs.ValueOf(string(x.Value)), nil
	case *vm.Bytes:
		return bytesToJS(x.Value)
	case *vm.Error:
		var errObj sysjs.Value
		if err := guard(func() {
			errObj = sysjs.Global().Get("Error").New(x.String())
		}); err != nil {
			return sysjs.Undefined(), err
		}
		return errObj, nil
	case *vm.Array:
		if seen[o] {
			return sysjs.Undefined(), fmt.Errorf("js: cannot convert a cyclic array")
		}
		seen[o] = true
		vals := x.Snapshot()
		out := make([]any, len(vals))
		for i, el := range vals {
			jsv, err := toJSSeen(ctx, el, seen, depth+1)
			if err != nil {
				delete(seen, o)
				return sysjs.Undefined(), err
			}
			out[i] = jsv
		}
		delete(seen, o)
		return sysjs.ValueOf(out), nil
	case *vm.Map:
		if seen[o] {
			return sysjs.Undefined(), fmt.Errorf("js: cannot convert a cyclic map")
		}
		seen[o] = true
		snap := x.Snapshot()
		out := make(map[string]any, len(snap))
		for k, el := range snap {
			jsv, err := toJSSeen(ctx, el, seen, depth+1)
			if err != nil {
				delete(seen, o)
				return sysjs.Undefined(), err
			}
			out[k] = jsv
		}
		delete(seen, o)
		return sysjs.ValueOf(out), nil
	}
	if f, ok := vm.ToFloat64(o); ok {
		return sysjs.ValueOf(f), nil
	}
	if o.CanCall() {
		cb, err := newCallback(ctx, o)
		if err != nil {
			return sysjs.Undefined(), err
		}
		return cb.v, nil
	}
	return sysjs.Undefined(), fmt.Errorf("js: cannot convert %s to a JavaScript value", o.TypeName())
}

// newCallback wraps a rumo callable as a JavaScript function. The callback
// receives `this` followed by the JS arguments as js-value wrappers; its result
// is converted back to JS. Panics and errors are reported to console.error and
// become undefined rather than escaping into the JS runtime.
func newCallback(ctx context.Context, fn vm.Object) (*Value, error) {
	if !fn.CanCall() {
		return nil, fmt.Errorf("js: value is not callable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var f sysjs.Func
	f = sysjs.FuncOf(func(this sysjs.Value, args []sysjs.Value) (result any) {
		defer func() {
			if r := recover(); r != nil {
				consoleError(fmt.Sprintf("rumo js callback panic: %v", r))
				result = sysjs.Undefined()
			}
		}()
		callArgs := make([]vm.Object, 0, len(args)+1)
		callArgs = append(callArgs, wrap(this))
		for _, a := range args {
			callArgs = append(callArgs, wrap(a))
		}
		res, err := vm.CallFunc(ctx, fn, callArgs...)
		if err != nil {
			consoleError(err.Error())
			return sysjs.Undefined()
		}
		jsv, err := toJS(ctx, res)
		if err != nil {
			consoleError(err.Error())
			return sysjs.Undefined()
		}
		return jsv
	})
	return &Value{v: f.Value, fn: &f}, nil
}

// ---------------------------------------------------------------------------
// Object implementation
// ---------------------------------------------------------------------------

// TypeName returns the name of the type.
func (v *Value) TypeName() string { return "js-value" }

func (v *Value) String() string {
	if v.v.IsUndefined() {
		return "undefined"
	}
	if v.v.IsNull() {
		return "null"
	}
	var s string
	if err := guard(func() { s = v.v.String() }); err != nil {
		return "<js-value>"
	}
	return s
}

// IsFalsy reports whether the JS value is falsy.
func (v *Value) IsFalsy() bool {
	var b bool
	if err := guard(func() { b = v.v.Truthy() }); err != nil {
		return false
	}
	return !b
}

// Equals compares JS values.
func (v *Value) Equals(o vm.Object) bool {
	other, ok := o.(*Value)
	if !ok {
		return false
	}
	var eq bool
	if err := guard(func() { eq = v.v.Equal(other.v) }); err != nil {
		return false
	}
	return eq
}

// Copy returns the same wrapper; JS values are references.
func (v *Value) Copy() vm.Object { return v }

// CanCall reports whether the wrapped JS value is a function (and, for
// callbacks created here, has not been released).
func (v *Value) CanCall() bool {
	if v.isReleased() {
		return false
	}
	return v.v.Type() == sysjs.TypeFunction
}

// Call invokes a wrapped JS function.
func (v *Value) Call(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !v.CanCall() {
		return nil, fmt.Errorf("js: value is not callable")
	}
	jsArgs, err := toJSArgs(ctx, args)
	if err != nil {
		return nil, err
	}
	var res sysjs.Value
	if err := guard(func() { res = v.v.Invoke(jsArgs...) }); err != nil {
		return nil, err
	}
	return wrap(res), nil
}

// IndexGet resolves reserved method names to bound functions; every other name
// reads the JS property.
func (v *Value) IndexGet(index vm.Object) (vm.Object, error) {
	s, ok := index.(*vm.String)
	if !ok {
		return nil, vm.ErrInvalidIndexType
	}
	if fn := v.method(s.Value); fn != nil {
		return fn, nil
	}
	var res sysjs.Value
	if err := guard(func() { res = v.v.Get(s.Value) }); err != nil {
		return nil, err
	}
	return wrap(res), nil
}

// IndexSet writes a JS property. Reserved method names are not assignable.
func (v *Value) IndexSet(index, value vm.Object) error {
	s, ok := index.(*vm.String)
	if !ok {
		return vm.ErrInvalidIndexType
	}
	if v.method(s.Value) != nil {
		return vm.ErrNotIndexAssignable
	}
	jsv, err := toJS(context.Background(), value)
	if err != nil {
		return err
	}
	return guard(func() { v.v.Set(s.Value, jsv) })
}

func (v *Value) isReleased() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.released
}

func (v *Value) release() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.fn != nil && !v.released {
		v.fn.Release()
		v.released = true
	}
}

// method returns the bound method for a reserved name, or nil for a property.
func (v *Value) method(name string) *vm.BuiltinFunction {
	mk := func(fn vm.CallableFunc) *vm.BuiltinFunction {
		return &vm.BuiltinFunction{Name: name, Value: fn}
	}
	switch name {
	case "get":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 1 {
				return nil, vm.ErrWrongNumArguments
			}
			p, ok := args[0].(*vm.String)
			if !ok {
				return nil, argErr("first", "string", args[0])
			}
			var res sysjs.Value
			if err := guard(func() { res = v.v.Get(p.Value) }); err != nil {
				return nil, err
			}
			return wrap(res), nil
		})
	case "set":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 2 {
				return nil, vm.ErrWrongNumArguments
			}
			p, ok := args[0].(*vm.String)
			if !ok {
				return nil, argErr("first", "string", args[0])
			}
			jsv, err := toJS(ctx, args[1])
			if err != nil {
				return nil, err
			}
			if err := guard(func() { v.v.Set(p.Value, jsv) }); err != nil {
				return nil, err
			}
			return args[1], nil
		})
	case "delete":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 1 {
				return nil, vm.ErrWrongNumArguments
			}
			p, ok := args[0].(*vm.String)
			if !ok {
				return nil, argErr("first", "string", args[0])
			}
			if err := guard(func() { v.v.Delete(p.Value) }); err != nil {
				return nil, err
			}
			return vm.UndefinedValue, nil
		})
	case "call":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) < 1 {
				return nil, vm.ErrWrongNumArguments
			}
			name, ok := args[0].(*vm.String)
			if !ok {
				return nil, argErr("first", "string", args[0])
			}
			jsArgs, err := toJSArgs(ctx, args[1:])
			if err != nil {
				return nil, err
			}
			var res sysjs.Value
			if err := guard(func() { res = v.v.Call(name.Value, jsArgs...) }); err != nil {
				return nil, err
			}
			return wrap(res), nil
		})
	case "invoke":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			jsArgs, err := toJSArgs(ctx, args)
			if err != nil {
				return nil, err
			}
			var res sysjs.Value
			if err := guard(func() { res = v.v.Invoke(jsArgs...) }); err != nil {
				return nil, err
			}
			return wrap(res), nil
		})
	case "new":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			jsArgs, err := toJSArgs(ctx, args)
			if err != nil {
				return nil, err
			}
			var res sysjs.Value
			if err := guard(func() { res = v.v.New(jsArgs...) }); err != nil {
				return nil, err
			}
			return wrap(res), nil
		})
	case "length":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			var n int
			if err := guard(func() { n = v.v.Length() }); err != nil {
				return nil, err
			}
			return &vm.Int{Value: int64(n)}, nil
		})
	case "index":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 1 {
				return nil, vm.ErrWrongNumArguments
			}
			i, ok := vm.ToInt64(args[0])
			if !ok {
				return nil, argErr("first", "int(compatible)", args[0])
			}
			var res sysjs.Value
			if err := guard(func() { res = v.v.Index(int(i)) }); err != nil {
				return nil, err
			}
			return wrap(res), nil
		})
	case "set_index":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 2 {
				return nil, vm.ErrWrongNumArguments
			}
			i, ok := vm.ToInt64(args[0])
			if !ok {
				return nil, argErr("first", "int(compatible)", args[0])
			}
			jsv, err := toJS(ctx, args[1])
			if err != nil {
				return nil, err
			}
			if err := guard(func() { v.v.SetIndex(int(i), jsv) }); err != nil {
				return nil, err
			}
			return vm.UndefinedValue, nil
		})
	case "type_name":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			return &vm.String{Value: typeName(v.v.Type())}, nil
		})
	case "is_undefined":
		return mk(isPredicate(v, "is_undefined", func(x sysjs.Value) bool { return x.IsUndefined() }))
	case "is_null":
		return mk(isPredicate(v, "is_null", func(x sysjs.Value) bool { return x.IsNull() }))
	case "is_nan":
		return mk(isPredicate(v, "is_nan", func(x sysjs.Value) bool { return x.IsNaN() }))
	case "is_string":
		return mk(isPredicate(v, "is_string", func(x sysjs.Value) bool { return x.Type() == sysjs.TypeString }))
	case "is_number":
		return mk(isPredicate(v, "is_number", func(x sysjs.Value) bool { return x.Type() == sysjs.TypeNumber }))
	case "is_boolean":
		return mk(isPredicate(v, "is_boolean", func(x sysjs.Value) bool { return x.Type() == sysjs.TypeBoolean }))
	case "is_function":
		return mk(isPredicate(v, "is_function", func(x sysjs.Value) bool { return x.Type() == sysjs.TypeFunction }))
	case "is_object":
		return mk(isPredicate(v, "is_object", func(x sysjs.Value) bool { return x.Type() == sysjs.TypeObject }))
	case "truthy":
		return mk(isPredicate(v, "truthy", func(x sysjs.Value) bool { return x.Truthy() }))
	case "float":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			var f float64
			if err := guard(func() { f = v.v.Float() }); err != nil {
				return nil, err
			}
			return &vm.Float64{Value: f}, nil
		})
	case "int":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			var n int
			if err := guard(func() { n = v.v.Int() }); err != nil {
				return nil, err
			}
			return &vm.Int{Value: int64(n)}, nil
		})
	case "bool":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			var b bool
			if err := guard(func() { b = v.v.Bool() }); err != nil {
				return nil, err
			}
			if b {
				return vm.TrueValue, nil
			}
			return vm.FalseValue, nil
		})
	case "string":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			var s string
			if err := guard(func() { s = v.v.String() }); err != nil {
				return nil, err
			}
			if cfg := vm.ConfigFromContext(ctx); cfg.MaxStringLen > 0 && len(s) > cfg.MaxStringLen {
				return nil, vm.ErrStringLimit
			}
			return &vm.String{Value: s}, nil
		})
	case "bytes":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			var n int
			if err := guard(func() { n = v.v.Length() }); err != nil {
				return nil, err
			}
			if n < 0 {
				n = 0
			}
			if cfg := vm.ConfigFromContext(ctx); cfg.MaxBytesLen > 0 && n > cfg.MaxBytesLen {
				return nil, vm.ErrBytesLimit
			}
			dst := make([]byte, n)
			var copied int
			if err := guard(func() { copied = sysjs.CopyBytesToGo(dst, v.v) }); err != nil {
				return nil, err
			}
			return &vm.Bytes{Value: dst[:copied]}, nil
		})
	case "equals":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 1 {
				return nil, vm.ErrWrongNumArguments
			}
			other, err := asValue(args[0])
			if err != nil {
				return nil, err
			}
			var eq bool
			if err := guard(func() { eq = v.v.Equal(other.v) }); err != nil {
				return nil, err
			}
			if eq {
				return vm.TrueValue, nil
			}
			return vm.FalseValue, nil
		})
	case "release":
		return mk(func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			if len(args) != 0 {
				return nil, vm.ErrWrongNumArguments
			}
			v.release()
			return vm.UndefinedValue, nil
		})
	}
	return nil
}

func isPredicate(v *Value, name string, pred func(sysjs.Value) bool) vm.CallableFunc {
	return func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
		if len(args) != 0 {
			return nil, vm.ErrWrongNumArguments
		}
		var ok bool
		if err := guard(func() { ok = pred(v.v) }); err != nil {
			return nil, err
		}
		if ok {
			return vm.TrueValue, nil
		}
		return vm.FalseValue, nil
	}
}
