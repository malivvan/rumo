package vm

import (
	"context"
	"fmt"
)

// builtinFuncs is a list of all builtin functions.
var builtinFuncs []*BuiltinFunction

// if needVMObj is true, VM will pass [VMObj, args...] to fn when calling it.
func addBuiltinFunction(name string, fn CallableFunc) {
	builtinFuncs = append(builtinFuncs, &BuiltinFunction{Name: name, Value: fn})
}

// isType reports whether o has type T.
func isType[T any](o Object) bool {
	_, ok := o.(T)
	return ok
}

// numericConvert builds the shared one-or-two-argument conversion body used by
// the numeric constructors: return the argument unchanged when it already has
// the target type, otherwise convert and wrap it; on failure use the optional
// fallback argument, or undefined.
func numericConvert[T any](
	already func(Object) bool,
	convert func(Object) (T, bool),
	wrap func(T) Object,
) CallableFunc {
	return func(_ context.Context, args ...Object) (Object, error) {
		argsLen := len(args)
		if argsLen != 1 && argsLen != 2 {
			return nil, ErrWrongNumArguments
		}
		if already(args[0]) {
			return args[0], nil
		}
		v, ok := convert(args[0])
		if ok {
			return wrap(v), nil
		}
		if argsLen == 2 {
			return args[1], nil
		}
		return UndefinedValue, nil
	}
}

// Numeric conversion builtins. Aliases reuse the same callable so the 1/2-arg,
// already-converted, fallback and undefined behaviour cannot drift.
var (
	builtinInt = numericConvert(isType[*Int], ToInt64,
		func(v int64) Object { return &Int{Value: v} })
	builtinInt8 = numericConvert(isType[*Int8], ToInt64,
		func(v int64) Object { return &Int8{Value: int8(v)} })
	builtinInt16 = numericConvert(isType[*Int16], ToInt64,
		func(v int64) Object { return &Int16{Value: int16(v)} })
	builtinInt32 = numericConvert(isType[*Int32], ToInt64,
		func(v int64) Object { return &Int32{Value: int32(v)} })
	builtinInt64 = builtinInt

	builtinUint = numericConvert(isType[*Uint], ToUint64,
		func(v uint64) Object { return &Uint{Value: uint32(v)} })
	builtinUint8 = numericConvert(isType[*Uint8], ToUint64,
		func(v uint64) Object { return &Uint8{Value: uint8(v)} })
	builtinUint16 = numericConvert(isType[*Uint16], ToUint64,
		func(v uint64) Object { return &Uint16{Value: uint16(v)} })
	builtinUint64 = numericConvert(isType[*Uint64], ToUint64,
		func(v uint64) Object { return &Uint64{Value: v} })
	builtinByte = numericConvert(isType[*Byte], ToInt64,
		func(v int64) Object { return &Byte{Value: byte(v)} })

	builtinFloat = numericConvert(isType[*Float64], ToFloat64,
		func(v float64) Object { return &Float64{Value: v} })
	builtinFloat32 = numericConvert(isType[*Float32], ToFloat64,
		func(v float64) Object { return &Float32{Value: float32(v)} })
	builtinFloat64 = builtinFloat
	builtinDouble  = builtinFloat64

	builtinChar = numericConvert(isType[*Char], ToRune,
		func(v rune) Object { return &Char{Value: v} })
	builtinRune = builtinChar
)

// isPredicates is the ordered type-predicate table. The order must stay stable:
// each entry's position becomes its OpGetBuiltin index in compiled bytecode.
var isPredicates = []struct {
	name string
	pred func(Object) bool
}{
	{"is_int", isType[*Int]},
	{"is_int8", isType[*Int8]},
	{"is_int16", isType[*Int16]},
	{"is_int32", isType[*Int32]},
	{"is_int64", isType[*Int]},
	{"is_uint", isType[*Uint]},
	{"is_uint8", isType[*Uint8]},
	{"is_uint16", isType[*Uint16]},
	{"is_uint32", isType[*Uint]},
	{"is_uint64", isType[*Uint64]},
	{"is_byte", isType[*Byte]},
	{"is_float", func(o Object) bool { return isType[*Float32](o) || isType[*Float64](o) }},
	{"is_float32", isType[*Float32]},
	{"is_float64", isType[*Float64]},
	{"is_double", isType[*Float64]},
	{"is_string", isType[*String]},
	{"is_bool", isType[*Bool]},
	{"is_char", isType[*Char]},
	{"is_rune", isType[*Char]},
	{"is_bytes", isType[*Bytes]},
	{"is_array", isType[*Array]},
	{"is_map", isType[*Map]},
	{"is_iterable", func(o Object) bool { return o.CanIterate() }},
	{"is_error", isType[*Error]},
	{"is_undefined", func(o Object) bool { return o == UndefinedValue }},
	{"is_function", isType[*CompiledFunction]},
	{"is_callable", func(o Object) bool { return o.CanCall() }},
}

// makeIsBuiltin wraps a predicate in the shared is_* builtin body.
func makeIsBuiltin(pred func(Object) bool) CallableFunc {
	return func(_ context.Context, args ...Object) (Object, error) {
		if len(args) != 1 {
			return nil, ErrWrongNumArguments
		}
		if pred(args[0]) {
			return TrueValue, nil
		}
		return FalseValue, nil
	}
}

// init registers ALL built-in functions in one place with a fixed, explicit
// order.  Every call to addBuiltinFunction appends to builtinFuncs; the
// position of each function in that slice becomes its OpGetBuiltin index baked
// into bytecode.  Having a single init() in a single file makes the ordering
// deterministic regardless of build-tag combinations or file additions
// (addresses issue 6.6: "init()-driven builtin registration spans 3 files").
//
// Rules for future changes:
//   - Append new builtins at the END of this list.
//   - Never remove or reorder existing entries (that would shift indices and
//     break existing bytecode).
//   - Builtins that are implemented in other files (e.g. routine.go) must
//     be registered here, not in a separate init() in that file.
func init() {
	// --- core operations ---
	addBuiltinFunction("len", builtinLen)
	addBuiltinFunction("copy", builtinCopy)
	addBuiltinFunction("append", builtinAppend)
	addBuiltinFunction("delete", builtinDelete)
	addBuiltinFunction("splice", builtinSplice)

	// --- type constructors ---
	addBuiltinFunction("string", builtinString)
	addBuiltinFunction("int", builtinInt)
	addBuiltinFunction("int8", builtinInt8)
	addBuiltinFunction("int16", builtinInt16)
	addBuiltinFunction("int32", builtinInt32)
	addBuiltinFunction("int64", builtinInt64)
	addBuiltinFunction("uint", builtinUint)
	addBuiltinFunction("uint8", builtinUint8)
	addBuiltinFunction("uint16", builtinUint16)
	addBuiltinFunction("uint64", builtinUint64)
	addBuiltinFunction("byte", builtinByte)
	addBuiltinFunction("bool", builtinBool)
	addBuiltinFunction("float", builtinFloat)
	addBuiltinFunction("float32", builtinFloat32)
	addBuiltinFunction("float64", builtinFloat64)
	addBuiltinFunction("double", builtinDouble)
	addBuiltinFunction("char", builtinChar)
	addBuiltinFunction("rune", builtinRune)
	addBuiltinFunction("bytes", builtinBytes)
	addBuiltinFunction("error", builtinError)
	addBuiltinFunction("array", builtinArray)
	addBuiltinFunction("map", builtinMap)

	// --- type predicates ---
	// Registered from a single ordered table (order is part of the bytecode
	// ABI: each entry's position is its OpGetBuiltin index).
	for _, p := range isPredicates {
		addBuiltinFunction(p.name, makeIsBuiltin(p.pred))
	}

	// --- misc ---
	addBuiltinFunction("type_name", builtinTypeName)
	addBuiltinFunction("format", builtinFormat)
	addBuiltinFunction("range", builtinRange)
	addBuiltinFunction("args", builtinArgs)

	// --- concurrency (implemented in routine.go) ---
	// These are registered here so their indices are part of the same
	// deterministic table; routine.go must NOT have its own init().
	addBuiltinFunction("stop", builtinStop)
	addBuiltinFunction("chan", builtinChan)
	// Hidden helper used by the compiler to lower `select` statements.  The
	// leading underscore reserves it from idiomatic user identifiers; keep
	// it at the end of the table so existing bytecode indices don't shift.
	addBuiltinFunction("__select", builtinSelect)

	// --- mutability control ---
	addBuiltinFunction("freeze", builtinFreeze)
	addBuiltinFunction("melt", builtinMelt)
	addBuiltinFunction("is_frozen", builtinIsFrozen)

	// Hidden helper emitted by the compiler to validate `var x Type = ...`
	// initialisers and reassignments to typed variables. Appended at the end
	// so existing builtin indices do not shift.
	addBuiltinFunction("__coerce", builtinCoerce)

	// close(ch) is the script-visible way to close a channel; channels no
	// longer expose send/recv/close methods.
	addBuiltinFunction("close", builtinClose)

	// cap(x) reports array/string/bytes length or a channel's buffer capacity.
	addBuiltinFunction("cap", builtinCap)

	// Hidden helper emitted by method declarations: registers a method on a
	// user struct type. Appended last so existing indices do not shift.
	addBuiltinFunction("__method", builtinMethod)

	// Hidden helper emitted by typed collection literals and adopted on
	// assignment: validates the elements and records the declared types.
	addBuiltinFunction("__typed", builtinTyped)
}

// GetAllBuiltinFunctions returns all builtin function objects.
func GetAllBuiltinFunctions() []*BuiltinFunction {
	return append([]*BuiltinFunction{}, builtinFuncs...)
}

func builtinTypeName(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	return &String{Value: args[0].TypeName()}, nil
}

// len(obj object) => int
func builtinLen(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	switch arg := args[0].(type) {
	case *Array:
		arg.mu.RLock()
		n := len(arg.Value)
		arg.mu.RUnlock()
		return NewInt(int64(n)), nil
	case *String:
		return NewInt(int64(len(arg.Value))), nil
	case *Bytes:
		return NewInt(int64(len(arg.Value))), nil
	case *Map:
		arg.mu.RLock()
		n := len(arg.Value)
		arg.mu.RUnlock()
		return NewInt(int64(n)), nil
	case *RangeObject:
		return &Int{Value: rangeLen(arg.Start, arg.Stop, arg.Step)}, nil
	default:
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "array/string/bytes/map",
			Found:    arg.TypeName(),
		}
	}
}

// cap(x) reports an array/string/bytes length or a channel's buffer capacity.
// Arrays are dynamic slices with no exposed spare capacity, so their cap is
// their length.
func builtinCap(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	switch arg := args[0].(type) {
	case *Array:
		arg.mu.RLock()
		n := len(arg.Value)
		arg.mu.RUnlock()
		return NewInt(int64(n)), nil
	case *Chan:
		return NewInt(int64(arg.Cap())), nil
	case *String:
		return NewInt(int64(len(arg.Value))), nil
	case *Bytes:
		return NewInt(int64(len(arg.Value))), nil
	default:
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "array/chan/string/bytes",
			Found:    arg.TypeName(),
		}
	}
}

// range(start, stop[, step])
func builtinRange(ctx context.Context, args ...Object) (Object, error) {
	numArgs := len(args)
	if numArgs < 2 || numArgs > 3 {
		return nil, ErrWrongNumArguments
	}
	var start, stop, step *Int

	for i, arg := range args {
		v, ok := args[i].(*Int)
		if !ok {
			var name string
			switch i {
			case 0:
				name = "start"
			case 1:
				name = "stop"
			case 2:
				name = "step"
			}

			return nil, ErrInvalidArgumentType{
				Name:     name,
				Expected: "int",
				Found:    arg.TypeName(),
			}
		}
		if i == 2 && v.Value <= 0 {
			return nil, ErrInvalidRangeStep
		}
		switch i {
		case 0:
			start = v
		case 1:
			stop = v
		case 2:
			step = v
		}
	}

	if step == nil {
		step = &Int{Value: int64(1)}
	}

	return &RangeObject{Start: start.Value, Stop: stop.Value, Step: step.Value}, nil
}

// builtinArgs returns the argument list associated with the running VM
// (set via vm.Args / Program.SetArgs). Returns an empty array when running
// without a VM context or when no args were provided.
func builtinArgs(ctx context.Context, callArgs ...Object) (Object, error) {
	if len(callArgs) != 0 {
		return nil, ErrWrongNumArguments
	}
	v, ok := VMFromContext(ctx)
	if !ok || v == nil {
		return &Array{}, nil
	}
	result := make([]Object, len(v.Args))
	for i, a := range v.Args {
		result[i] = &String{Value: a}
	}
	return &Array{Value: result}, nil
}

func builtinFormat(ctx context.Context, args ...Object) (Object, error) {
	numArgs := len(args)
	if numArgs == 0 {
		return nil, ErrWrongNumArguments
	}
	format, ok := args[0].(*String)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name:     "format",
			Expected: "string",
			Found:    args[0].TypeName(),
		}
	}
	if numArgs == 1 {
		// okay to return 'format' directly as String is immutable
		return format, nil
	}
	// Use the running VM's config so that per-VM limits (MaxFormatWidth,
	// MaxStringLen) are respected; fall back to DefaultConfig when called
	// outside a VM context (e.g. tests).
	cfg := ConfigFromContext(ctx)
	s, err := FormatWithConfig(format.Value, cfg, args[1:]...)
	if err != nil {
		return nil, err
	}
	if len(s) > cfg.MaxStringLen {
		return nil, ErrStringLimit
	}
	return &String{Value: s}, nil
}

func builtinCopy(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	return args[0].Copy(), nil
}

func builtinString(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*String); ok {
		return args[0], nil
	}
	v, ok := ToString(args[0])
	if ok {
		if len(v) > ConfigFromContext(ctx).MaxStringLen {
			return nil, ErrStringLimit
		}
		return &String{Value: v}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

func builtinBool(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Bool); ok {
		return args[0], nil
	}
	// ToBool always succeeds (every Object has truthiness), so the second
	// return value is intentionally ignored here.
	v, _ := ToBool(args[0])
	if v {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinBytes(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}

	cfg := ConfigFromContext(ctx)
	// bytes(N) => create a new bytes with given size N
	if n, ok := args[0].(*Int); ok {
		if n.Value > int64(cfg.MaxBytesLen) {
			return nil, ErrBytesLimit
		}
		return &Bytes{Value: make([]byte, int(n.Value))}, nil
	}
	v, ok := ToByteSlice(args[0])
	if ok {
		if len(v) > cfg.MaxBytesLen {
			return nil, ErrBytesLimit
		}
		return &Bytes{Value: v}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// append(arr, items...)
func builtinAppend(ctx context.Context, args ...Object) (Object, error) {
	if len(args) < 2 {
		return nil, ErrWrongNumArguments
	}
	switch arg := args[0].(type) {
	case *Array:
		extra := len(args) - 1
		arg.mu.Lock()
		// A typed array only grows with values of its declared element type,
		// and the result stays typed.
		if arg.elemType != "" {
			for i, v := range args[1:] {
				if !isOfType(arg.elemType, v) {
					err := fmt.Errorf("[]%s: element %d: type mismatch: want %s, got %s",
						arg.elemType, len(arg.Value)+i, arg.elemType, v.TypeName())
					arg.mu.Unlock()
					return nil, err
				}
			}
		}
		elemType := arg.elemType
		if arg.Frozen || arg.shared {
			// A frozen array must not change, and a shared backing slice may be
			// visible through another view: copy into fresh storage.
			values := make([]Object, len(arg.Value), len(arg.Value)+extra)
			copy(values, arg.Value)
			arg.mu.Unlock()
			values = append(values, args[1:]...)
			return &Array{Value: values, elemType: elemType}, nil
		}
		if cap(arg.Value) >= len(arg.Value)+extra {
			// The result will reuse this backing slice, so this array becomes
			// shared even though it keeps its own (shorter) length.
			arg.shared = true
		}
		values := append(arg.Value, args[1:]...)
		arg.mu.Unlock()
		return &Array{Value: values, elemType: elemType}, nil
	default:
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "array",
			Found:    arg.TypeName(),
		}
	}
}

// builtinDelete deletes Map keys
// usage: delete(map, "key")
// key must be a string
func builtinDelete(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	switch arg := args[0].(type) {
	case *Map:
		if key, ok := args[1].(*String); ok {
			arg.mu.Lock()
			if arg.Frozen {
				arg.mu.Unlock()
				return nil, ErrNotIndexAssignable
			}
			delete(arg.Value, key.Value)
			arg.mu.Unlock()
			return UndefinedValue, nil
		}
		return nil, ErrInvalidArgumentType{
			Name:     "second",
			Expected: "string",
			Found:    args[1].TypeName(),
		}
	default:
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "map",
			Found:    arg.TypeName(),
		}
	}
}

// builtinSplice deletes and changes given Array, returns deleted items.
// usage:
// deleted_items := splice(array[,start[,delete_count[,item1[,item2[,...]]]])
func builtinSplice(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen == 0 {
		return nil, ErrWrongNumArguments
	}

	array, ok := args[0].(*Array)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "array",
			Found:    args[0].TypeName(),
		}
	}

	// Validate non-array arguments before acquiring the lock.
	var startIdx int
	if argsLen > 1 {
		arg1, ok := args[1].(*Int)
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name:     "second",
				Expected: "int",
				Found:    args[1].TypeName(),
			}
		}
		startIdx = int(arg1.Value)
	}

	var hasDelCount bool
	var delCount int
	if argsLen > 2 {
		arg2, ok := args[2].(*Int)
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name:     "third",
				Expected: "int",
				Found:    args[2].TypeName(),
			}
		}
		delCount = int(arg2.Value)
		if delCount < 0 {
			return nil, ErrIndexOutOfBounds
		}
		hasDelCount = true
	}

	var insertItems []Object
	if argsLen > 3 {
		insertItems = make([]Object, 0, argsLen-3)
		for i := 3; i < argsLen; i++ {
			insertItems = append(insertItems, args[i])
		}
	}

	array.mu.Lock()
	defer array.mu.Unlock()

	if array.Frozen {
		return nil, ErrNotIndexAssignable
	}

	arrayLen := len(array.Value)

	if argsLen > 1 {
		if startIdx < 0 || startIdx > arrayLen {
			return nil, ErrIndexOutOfBounds
		}
	}
	for i, item := range insertItems {
		if err := array.checkElemType(startIdx+i, item); err != nil {
			return nil, err
		}
	}

	if !hasDelCount {
		delCount = arrayLen
	}

	// if count of to be deleted items is bigger than expected, truncate it
	if startIdx+delCount > arrayLen {
		delCount = arrayLen - startIdx
	}
	// delete items
	endIdx := startIdx + delCount
	deleted := append([]Object{}, array.Value[startIdx:endIdx]...)

	head := array.Value[:startIdx]
	items := append(insertItems, array.Value[endIdx:]...)
	array.Value = append(head, items...)

	// return deleted items; they keep the array's element type
	return &Array{Value: deleted, elemType: array.elemType}, nil
}

// ---------------------------------------------------------------------------
// Conversions and predicates for the wider numeric/container type set.
// ---------------------------------------------------------------------------

// builtinError wraps x in an Error.
func builtinError(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if e, ok := args[0].(*Error); ok {
		return e, nil
	}
	return &Error{Value: args[0]}, nil
}

// builtinArray ensures the value is a mutable Array. A Frozen Array is
// shallow-copied into a fresh, mutable Array.
func builtinArray(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if a, ok := args[0].(*Array); ok {
		if !a.IsFrozen() {
			return a, nil
		}
		a.mu.RLock()
		arr := make([]Object, len(a.Value))
		copy(arr, a.Value)
		a.mu.RUnlock()
		return &Array{Value: arr}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinMap ensures the value is a mutable Map.
func builtinMap(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if m, ok := args[0].(*Map); ok {
		if !m.IsFrozen() {
			return m, nil
		}
		m.mu.RLock()
		c := make(map[string]Object, len(m.Value))
		for k, v := range m.Value {
			c[k] = v
		}
		m.mu.RUnlock()
		return &Map{Value: c}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinFreeze marks the given object as immutable and returns it. For
// objects that are inherently immutable (scalars), Freeze is a no-op.
func builtinFreeze(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	args[0].Freeze()
	return args[0], nil
}

// builtinMelt restores mutability on the given object and returns it.
func builtinMelt(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	args[0].Melt()
	return args[0], nil
}

// builtinIsFrozen returns true if the given object is currently immutable.
func builtinIsFrozen(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if args[0].IsFrozen() {
		return TrueValue, nil
	}
	return FalseValue, nil
}

// ---------------------------------------------------------------------------
// Type checking functions for the new types.
// ---------------------------------------------------------------------------

// It is a distinct function from builtinIsUint even though they return
// identical results, because is_uint32 and is_uint are separate builtins and
// must not share a function pointer.

// builtinCoerce validates/coerces a value against a declared type name. It is
// emitted by the compiler for `var x Type = ...` initialisers and for
// assignments to typed variables; it is not part of the user-facing surface.
func builtinCoerce(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 2 {
		return nil, ErrWrongNumArguments
	}
	typeName, ok := args[0].(*String)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "string",
			Found:    args[0].TypeName(),
		}
	}
	return coerceTo("variable", typeName.Value, args[1])
}

// builtinMethod registers a method on a user struct type. It is emitted by the
// compiler for method declarations and is not part of the user-facing surface.
func builtinMethod(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 3 {
		return nil, ErrWrongNumArguments
	}
	ut, ok := args[0].(*UserType)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name: "first", Expected: "type", Found: args[0].TypeName(),
		}
	}
	name, ok := args[1].(*String)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name: "second", Expected: "string", Found: args[1].TypeName(),
		}
	}
	fn := args[2]
	if !fn.CanCall() {
		return nil, ErrInvalidArgumentType{
			Name: "third", Expected: "callable", Found: fn.TypeName(),
		}
	}
	if err := registerUserMethod(ut, name.Value, fn); err != nil {
		return nil, err
	}
	return UndefinedValue, nil
}

// builtinTyped validates a collection against a type name (`[]int`,
// `map[string]int`) and records the declared element types on the container.
// It is emitted by the compiler for typed literals and used by the __coerce
// path when a dynamic collection is assigned to a typed variable.
func builtinTyped(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 2 {
		return nil, ErrWrongNumArguments
	}
	typeName, ok := args[1].(*String)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name: "second", Expected: "string", Found: args[1].TypeName(),
		}
	}
	return adoptTypedCollection("typed collection", typeName.Value, args[0])
}
