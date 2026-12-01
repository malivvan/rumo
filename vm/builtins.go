package vm

import "context"

// builtinFuncs is a list of all builtin functions.
var builtinFuncs []*BuiltinFunction

// if needVMObj is true, VM will pass [VMObj, args...] to fn when calling it.
func addBuiltinFunction(name string, fn CallableFunc) {
	builtinFuncs = append(builtinFuncs, &BuiltinFunction{Name: name, Value: fn})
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
	addBuiltinFunction("is_int", builtinIsInt)
	addBuiltinFunction("is_int8", builtinIsInt8)
	addBuiltinFunction("is_int16", builtinIsInt16)
	addBuiltinFunction("is_int32", builtinIsInt32)
	addBuiltinFunction("is_int64", builtinIsInt)
	addBuiltinFunction("is_uint", builtinIsUint)
	addBuiltinFunction("is_uint8", builtinIsUint8)
	addBuiltinFunction("is_uint16", builtinIsUint16)
	addBuiltinFunction("is_uint32", builtinIsUint32)
	addBuiltinFunction("is_uint64", builtinIsUint64)
	addBuiltinFunction("is_byte", builtinIsByte)
	addBuiltinFunction("is_float", builtinIsFloat)
	addBuiltinFunction("is_float32", builtinIsFloat32)
	addBuiltinFunction("is_float64", builtinIsFloat64)
	addBuiltinFunction("is_double", builtinIsFloat64)
	addBuiltinFunction("is_string", builtinIsString)
	addBuiltinFunction("is_bool", builtinIsBool)
	addBuiltinFunction("is_char", builtinIsChar)
	addBuiltinFunction("is_rune", builtinIsChar)
	addBuiltinFunction("is_bytes", builtinIsBytes)
	addBuiltinFunction("is_array", builtinIsArray)
	addBuiltinFunction("is_map", builtinIsMap)
	addBuiltinFunction("is_iterable", builtinIsIterable)
	addBuiltinFunction("is_error", builtinIsError)
	addBuiltinFunction("is_undefined", builtinIsUndefined)
	addBuiltinFunction("is_function", builtinIsFunction)
	addBuiltinFunction("is_callable", builtinIsCallable)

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

func builtinIsString(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*String); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsInt(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsFloat(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	switch args[0].(type) {
	case *Float32, *Float64:
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsFloat32(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Float32); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsFloat64(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Float64); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsBool(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Bool); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsChar(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Char); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsBytes(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Bytes); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsArray(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Array); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsMap(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Map); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsError(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Error); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsUndefined(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if args[0] == UndefinedValue {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsFunction(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	switch args[0].(type) {
	case *CompiledFunction:
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsCallable(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if args[0].CanCall() {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsIterable(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if args[0].CanIterate() {
		return TrueValue, nil
	}
	return FalseValue, nil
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

func builtinInt(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int); ok {
		return args[0], nil
	}
	v, ok := ToInt64(args[0])
	if ok {
		return &Int{Value: v}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

func builtinFloat(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Float64); ok {
		return args[0], nil
	}
	v, ok := ToFloat64(args[0])
	if ok {
		return &Float64{Value: v}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

func builtinFloat32(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Float32); ok {
		return args[0], nil
	}
	v, ok := ToFloat64(args[0])
	if ok {
		return &Float32{Value: float32(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

func builtinFloat64(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Float64); ok {
		return args[0], nil
	}
	v, ok := ToFloat64(args[0])
	if ok {
		return &Float64{Value: v}, nil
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

func builtinChar(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Char); ok {
		return args[0], nil
	}
	v, ok := ToRune(args[0])
	if ok {
		return &Char{Value: v}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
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
		if arg.Frozen || arg.shared {
			// A frozen array must not change, and a shared backing slice may be
			// visible through another view: copy into fresh storage.
			values := make([]Object, len(arg.Value), len(arg.Value)+extra)
			copy(values, arg.Value)
			arg.mu.Unlock()
			values = append(values, args[1:]...)
			return &Array{Value: values}, nil
		}
		if cap(arg.Value) >= len(arg.Value)+extra {
			// The result will reuse this backing slice, so this array becomes
			// shared even though it keeps its own (shorter) length.
			arg.shared = true
		}
		values := append(arg.Value, args[1:]...)
		arg.mu.Unlock()
		return &Array{Value: values}, nil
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

	// return deleted items
	return &Array{Value: deleted}, nil
}

// ---------------------------------------------------------------------------
// Conversions and predicates for the wider numeric/container type set.
// ---------------------------------------------------------------------------

// builtinInt8 converts x to Int8.
func builtinInt8(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int8); ok {
		return args[0], nil
	}
	v, ok := ToInt64(args[0])
	if ok {
		return &Int8{Value: int8(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinInt16 converts x to Int16.
func builtinInt16(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int16); ok {
		return args[0], nil
	}
	v, ok := ToInt64(args[0])
	if ok {
		return &Int16{Value: int16(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinInt32 converts x to Int32.
func builtinInt32(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int32); ok {
		return args[0], nil
	}
	v, ok := ToInt64(args[0])
	if ok {
		return &Int32{Value: int32(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinInt64 converts x to Int64 (same as Int).
func builtinInt64(ctx context.Context, args ...Object) (Object, error) {
	return builtinInt(ctx, args...)
}

// builtinUint converts x to Uint (unsigned 32-bit).
func builtinUint(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint); ok {
		return args[0], nil
	}
	v, ok := ToUint64(args[0])
	if ok {
		return &Uint{Value: uint32(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinUint8 converts x to Uint8.
func builtinUint8(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint8); ok {
		return args[0], nil
	}
	v, ok := ToUint64(args[0])
	if ok {
		return &Uint8{Value: uint8(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinUint16 converts x to Uint16.
func builtinUint16(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint16); ok {
		return args[0], nil
	}
	v, ok := ToUint64(args[0])
	if ok {
		return &Uint16{Value: uint16(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinUint64 converts x to Uint64.
func builtinUint64(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint64); ok {
		return args[0], nil
	}
	v, ok := ToUint64(args[0])
	if ok {
		return &Uint64{Value: v}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinByte converts x to Byte.
func builtinByte(ctx context.Context, args ...Object) (Object, error) {
	argsLen := len(args)
	if argsLen != 1 && argsLen != 2 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Byte); ok {
		return args[0], nil
	}
	v, ok := ToInt64(args[0])
	if ok {
		return &Byte{Value: byte(v)}, nil
	}
	if argsLen == 2 {
		return args[1], nil
	}
	return UndefinedValue, nil
}

// builtinDouble converts x to Double (Float64).
func builtinDouble(ctx context.Context, args ...Object) (Object, error) {
	return builtinFloat64(ctx, args...)
}

// builtinRune converts x to Rune (same as Char).
func builtinRune(ctx context.Context, args ...Object) (Object, error) {
	return builtinChar(ctx, args...)
}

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

func builtinIsInt8(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int8); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsInt16(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int16); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsInt32(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Int32); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsUint(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

// builtinIsUint32 checks for *Uint (the rumo uint type, which stores uint32).
// It is a distinct function from builtinIsUint even though they return
// identical results, because is_uint32 and is_uint are separate builtins and
// must not share a function pointer.
func builtinIsUint32(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsUint8(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint8); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsUint16(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint16); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsUint64(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Uint64); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

func builtinIsByte(_ context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if _, ok := args[0].(*Byte); ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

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
