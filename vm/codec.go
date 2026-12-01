package vm

import (
	"errors"
	"fmt"

	bscalar "github.com/malivvan/binco/pkg/byte/scalar"
	bvalues "github.com/malivvan/binco/pkg/byte/values"
	bvarint "github.com/malivvan/binco/pkg/byte/varint"

	"github.com/malivvan/rumo/vm/parser"
)

const (
	_undefined byte = 1
	_bool      byte = 2
	_bytes     byte = 3
	_char      byte = 4
	_int       byte = 5
	_float     byte = 6  // legacy alias for _float64
	_float64   byte = 6  // float64 / C double
	_float32   byte = 16 // float32 / C float
	_string    byte = 7
	//	_time             byte = 8 // reserved (formerly *Time); do not reuse to preserve bytecode compatibility
	_array byte = 9
	_map   byte = 10
	//	_immutableArray   byte = 11
	//	_immutableMap     byte = 12
	_objectPtr        byte = 13
	_compiledFunction byte = 14
	_error            byte = 15
	_byte             byte = 17
	_int8             byte = 18
	_uint8            byte = 19
	_int16            byte = 20
	_uint16           byte = 21
	_uint             byte = 22
	_uint64           byte = 23
	//	_ptr              byte = 24 // reserved (the Ptr type was removed)
	_int32           byte = 25
	_arrayIterator   byte = 100
	_mapIterator     byte = 101
	_stringIterator  byte = 102
	_bytesIterator   byte = 103
	_builtinFunction byte = 104
	_rangeObject     byte = 105
	_userType        byte = 106
)

var _typeMap = map[byte]func() Object{
	_undefined:        func() Object { return &Undefined{} },
	_bool:             func() Object { return &Bool{} },
	_bytes:            func() Object { return &Bytes{} },
	_char:             func() Object { return &Char{} },
	_int:              func() Object { return &Int{} },
	_int8:             func() Object { return &Int8{} },
	_int16:            func() Object { return &Int16{} },
	_int32:            func() Object { return &Int32{} },
	_byte:             func() Object { return &Byte{} },
	_uint8:            func() Object { return &Uint8{} },
	_uint16:           func() Object { return &Uint16{} },
	_uint:             func() Object { return &Uint{} },
	_uint64:           func() Object { return &Uint64{} },
	_float:            func() Object { return &Float64{} },
	_float32:          func() Object { return &Float32{} },
	_string:           func() Object { return &String{} },
	_array:            func() Object { return &Array{} },
	_map:              func() Object { return &Map{Value: make(map[string]Object)} },
	_objectPtr:        func() Object { return &ObjectPtr{} },
	_compiledFunction: func() Object { return &CompiledFunction{SourceMap: make(map[int]parser.Pos)} },
	_builtinFunction:  func() Object { return &BuiltinFunction{} },
	_error:            func() Object { return &Error{} },
	_rangeObject:      func() Object { return &RangeObject{} },
	_userType:         func() Object { return &UserType{} },
}

var (
	objectSliceCodec    = bvalues.NewSliceSerializer[Object](ObjectCodec{}, nil)
	objectMapCodec      = bvalues.NewSortedMapSerializer[string, Object](bvalues.String, ObjectCodec{}, nil)
	objectPtrCodec      = ObjectPtrCodec{}
	objectPtrSliceCodec = bvalues.NewSliceSerializer[*ObjectPtr](objectPtrCodec, nil)
	sourceMapCodec      = bvalues.NewSortedMapSerializer[int, parser.Pos](bvarint.Int, parser.PosCodec{}, nil)
	stringSliceCodec    = bvalues.NewSliceSerializer[string](bvalues.String, nil)
)

// MakeObject creates a new object based on the given type code.
// Returns nil if the type code is not recognised; callers should check
// for nil and convert it to an error rather than letting it propagate.
func MakeObject(code byte) Object {
	fn, exists := _typeMap[code]
	if !exists {
		return nil
	}
	return fn()
}

// ObjectCodec encodes and decodes Objects using the binco byte-slice format.
// It is the serializer behind MarshalObject, UnmarshalObject and SizeOfObject,
// and is used for bytecode constants and program globals.
type ObjectCodec struct{}

// ObjectPtrCodec encodes an *ObjectPtr cell (a closure free variable).
type ObjectPtrCodec struct{}

// SizeOfObjectPtr returns the size of the given object pointer.
//
// Must mirror the marshaler used in the _compiledFunction Free-slice path,
// which encodes each free variable as a full Object (a 1-byte type tag plus
// the inner value).
func SizeOfObjectPtr(op *ObjectPtr) int {
	return objectPtrCodec.Size(op)
}

// TypeOfObject returns the type code of the given object.
func TypeOfObject(o Object) byte {
	switch o.(type) {
	case *Undefined:
		return _undefined
	case *Bool:
		return _bool
	case *Bytes:
		return _bytes
	case *Char:
		return _char
	case *Int:
		return _int
	case *Int8:
		return _int8
	case *Int16:
		return _int16
	case *Int32:
		return _int32
	case *Byte:
		return _byte
	case *Uint8:
		return _uint8
	case *Uint16:
		return _uint16
	case *Uint:
		return _uint
	case *Uint64:
		return _uint64
	case *Float64:
		return _float64
	case *Float32:
		return _float32
	case *String:
		return _string
	case *Array:
		return _array
	case *Map:
		return _map
	case *ObjectPtr:
		return _objectPtr
	case *CompiledFunction:
		return _compiledFunction
	case *BuiltinFunction:
		return _builtinFunction
	case *Error:
		return _error
	case *RangeObject:
		return _rangeObject
	case *UserType:
		return _userType
	default:
		return 0
	}
}

// SizeOfObject returns the size of the given object.
func SizeOfObject(o Object) int {
	return ObjectCodec{}.Size(o)
}

// MarshalObject marshals the given object into a byte slice.
func MarshalObject(n int, b []byte, o Object) int {
	return n + ObjectCodec{}.Marshal(o, b[n:])
}

// UnmarshalObject unmarshals the given byte slice into an object.
func UnmarshalObject(nn int, b []byte) (n int, o Object, err error) {
	o, n, err = ObjectCodec{}.Unmarshal(b[nn:])
	if err != nil {
		return nn, nil, err
	}
	return nn + n, o, nil
}

// Marshal encodes o into bs and returns the number of bytes written.
func (ObjectCodec) Marshal(o Object, bs []byte) int {
	if o == nil {
		return bvarint.Uint8.Marshal(0, bs)
	}
	switch TypeOfObject(o) {
	case _undefined:
		return bvarint.Uint8.Marshal(_undefined, bs)
	case _bool:
		n := bvarint.Uint8.Marshal(_bool, bs)
		return n + bvalues.Bool.Marshal(o.(*Bool).value, bs[n:])
	case _bytes:
		n := bvarint.Uint8.Marshal(_bytes, bs)
		return n + bvalues.ByteSlice.Marshal(o.(*Bytes).Value, bs[n:])
	case _char:
		n := bvarint.Uint8.Marshal(_char, bs)
		return n + bvarint.Int32.Marshal(o.(*Char).Value, bs[n:])
	case _int:
		n := bvarint.Uint8.Marshal(_int, bs)
		return n + bvarint.Int64.Marshal(o.(*Int).Value, bs[n:])
	case _int8:
		n := bvarint.Uint8.Marshal(_int8, bs)
		return n + bscalar.Int8.Marshal(o.(*Int8).Value, bs[n:])
	case _int16:
		n := bvarint.Uint8.Marshal(_int16, bs)
		return n + bvarint.Int16.Marshal(o.(*Int16).Value, bs[n:])
	case _int32:
		n := bvarint.Uint8.Marshal(_int32, bs)
		return n + bvarint.Int32.Marshal(o.(*Int32).Value, bs[n:])
	case _byte:
		n := bvarint.Uint8.Marshal(_byte, bs)
		return n + bscalar.Byte.Marshal(o.(*Byte).Value, bs[n:])
	case _uint8:
		n := bvarint.Uint8.Marshal(_uint8, bs)
		return n + bscalar.Uint8.Marshal(o.(*Uint8).Value, bs[n:])
	case _uint16:
		n := bvarint.Uint8.Marshal(_uint16, bs)
		return n + bvarint.Uint16.Marshal(o.(*Uint16).Value, bs[n:])
	case _uint:
		n := bvarint.Uint8.Marshal(_uint, bs)
		return n + bvarint.Uint32.Marshal(o.(*Uint).Value, bs[n:])
	case _uint64:
		n := bvarint.Uint8.Marshal(_uint64, bs)
		return n + bvarint.Uint64.Marshal(o.(*Uint64).Value, bs[n:])
	case _float64:
		n := bvarint.Uint8.Marshal(_float64, bs)
		return n + bvarint.Float64.Marshal(o.(*Float64).Value, bs[n:])
	case _float32:
		n := bvarint.Uint8.Marshal(_float32, bs)
		return n + bvarint.Float32.Marshal(o.(*Float32).Value, bs[n:])
	case _string:
		n := bvarint.Uint8.Marshal(_string, bs)
		return n + bvalues.String.Marshal(o.(*String).Value, bs[n:])
	case _array:
		arr := o.(*Array)
		arr.mu.RLock()
		snap := append([]Object(nil), arr.Value...)
		frozen := arr.Frozen
		elemType := arr.elemType
		arr.mu.RUnlock()
		n := bvarint.Uint8.Marshal(_array, bs)
		n += bvalues.Bool.Marshal(frozen, bs[n:])
		n += bvalues.String.Marshal(elemType, bs[n:])
		return n + objectSliceCodec.Marshal(snap, bs[n:])
	case _map:
		m := o.(*Map)
		m.mu.RLock()
		snapM := make(map[string]Object, len(m.Value))
		for k, v := range m.Value {
			snapM[k] = v
		}
		frozen := m.Frozen
		modName := m.moduleName
		keyType, elemType := m.keyType, m.elemType
		m.mu.RUnlock()
		n := bvarint.Uint8.Marshal(_map, bs)
		n += bvalues.Bool.Marshal(frozen, bs[n:])
		n += bvalues.String.Marshal(modName, bs[n:])
		n += bvalues.String.Marshal(keyType, bs[n:])
		n += bvalues.String.Marshal(elemType, bs[n:])
		return n + objectMapCodec.Marshal(snapM, bs[n:])
	case _objectPtr:
		op := o.(*ObjectPtr)
		n := bvarint.Uint8.Marshal(_objectPtr, bs)
		if op.Value != nil {
			n += ObjectCodec{}.Marshal(*op.Value, bs[n:])
		} else {
			n += ObjectCodec{}.Marshal(nil, bs[n:])
		}
		return n
	case _compiledFunction:
		v := o.(*CompiledFunction)
		n := bvarint.Uint8.Marshal(_compiledFunction, bs)
		n += bvalues.ByteSlice.Marshal(v.Instructions, bs[n:])
		n += bvarint.Int.Marshal(v.NumLocals, bs[n:])
		n += bvarint.Int.Marshal(v.NumParameters, bs[n:])
		n += bvalues.Bool.Marshal(v.VarArgs, bs[n:])
		n += sourceMapCodec.Marshal(v.SourceMap, bs[n:])
		n += objectPtrSliceCodec.Marshal(v.Free, bs[n:])
		n += bvalues.String.Marshal(v.ModulePath, bs[n:])
		return n
	case _builtinFunction:
		n := bvarint.Uint8.Marshal(_builtinFunction, bs)
		return n + bvalues.String.Marshal(o.(*BuiltinFunction).Name, bs[n:])
	case _error:
		n := bvarint.Uint8.Marshal(_error, bs)
		return n + ObjectCodec{}.Marshal(o.(*Error).Value, bs[n:])
	case _rangeObject:
		r := o.(*RangeObject)
		n := bvarint.Uint8.Marshal(_rangeObject, bs)
		n += bvarint.Int64.Marshal(r.Start, bs[n:])
		n += bvarint.Int64.Marshal(r.Stop, bs[n:])
		n += bvarint.Int64.Marshal(r.Step, bs[n:])
		return n
	case _userType:
		ut := o.(*UserType)
		n := bvarint.Uint8.Marshal(_userType, bs)
		n += bvalues.String.Marshal(ut.Name, bs[n:])
		n += bvarint.Uint8.Marshal(byte(ut.Kind), bs[n:])
		n += stringSliceCodec.Marshal(ut.Fields, bs[n:])
		n += stringSliceCodec.Marshal(ut.FieldTypes, bs[n:])
		n += stringSliceCodec.Marshal(ut.Params, bs[n:])
		n += stringSliceCodec.Marshal(ut.ParamTypes, bs[n:])
		n += bvalues.Bool.Marshal(ut.VarArgs, bs[n:])
		n += bvarint.Int.Marshal(ut.NumParams, bs[n:])
		n += bvalues.String.Marshal(ut.Result, bs[n:])
		n += bvalues.String.Marshal(ut.Underlying, bs[n:])
		return n
	default:
		panic("marshal: unsupported type: " + o.TypeName())
	}
}

// Unmarshal decodes one Object from bs and returns the bytes consumed.
func (ObjectCodec) Unmarshal(bs []byte) (o Object, n int, err error) {
	tag, n, err := bvarint.Uint8.Unmarshal(bs)
	if err != nil {
		return nil, 0, err
	}
	if tag == 0 {
		return nil, n, nil
	}
	o = MakeObject(tag)
	if o == nil {
		return nil, n, fmt.Errorf("unmarshal: unknown object type code: %d", tag)
	}
	switch tag {
	case _undefined:
		return o, n, nil
	case _bool:
		v, read, err := bvalues.Bool.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Bool).value = v
		return o, n + read, nil
	case _bytes:
		v, read, err := bvalues.ByteSlice.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Bytes).Value = v
		return o, n + read, nil
	case _char:
		v, read, err := bvarint.Int32.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Char).Value = v
		return o, n + read, nil
	case _int:
		v, read, err := bvarint.Int64.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Int).Value = v
		return o, n + read, nil
	case _int8:
		v, read, err := bscalar.Int8.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Int8).Value = v
		return o, n + read, nil
	case _int16:
		v, read, err := bvarint.Int16.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Int16).Value = v
		return o, n + read, nil
	case _int32:
		v, read, err := bvarint.Int32.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Int32).Value = v
		return o, n + read, nil
	case _byte:
		v, read, err := bscalar.Byte.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Byte).Value = v
		return o, n + read, nil
	case _uint8:
		v, read, err := bscalar.Uint8.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Uint8).Value = v
		return o, n + read, nil
	case _uint16:
		v, read, err := bvarint.Uint16.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Uint16).Value = v
		return o, n + read, nil
	case _uint:
		v, read, err := bvarint.Uint32.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Uint).Value = v
		return o, n + read, nil
	case _uint64:
		v, read, err := bvarint.Uint64.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Uint64).Value = v
		return o, n + read, nil
	case _float64:
		v, read, err := bvarint.Float64.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Float64).Value = v
		return o, n + read, nil
	case _float32:
		v, read, err := bvarint.Float32.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Float32).Value = v
		return o, n + read, nil
	case _string:
		v, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*String).Value = v
		return o, n + read, nil
	case _array:
		arr := o.(*Array)
		frozen, read, err := bvalues.Bool.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		elemType, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		values, read, err := objectSliceCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		arr.Frozen = frozen
		arr.elemType = elemType
		arr.Value = values
		return o, n + read, nil
	case _map:
		m := o.(*Map)
		frozen, read, err := bvalues.Bool.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		modName, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		keyType, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		elemType, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		values, read, err := objectMapCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		m.Frozen = frozen
		m.moduleName = modName
		m.keyType = keyType
		m.elemType = elemType
		m.Value = values
		return o, n + read, nil
	case _objectPtr:
		op := o.(*ObjectPtr)
		value, read, err := ObjectCodec{}.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		if _, isUndefined := value.(*Undefined); !isUndefined {
			op.Value = &value
		}
		return op, n, nil
	case _compiledFunction:
		v := o.(*CompiledFunction)
		instructions, read, err := bvalues.ByteSlice.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		numLocals, read, err := bvarint.Int.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		numParameters, read, err := bvarint.Int.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		varArgs, read, err := bvalues.Bool.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		sourceMap, read, err := sourceMapCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		free, read, err := objectPtrSliceCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		modulePath, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		v.Instructions = instructions
		v.NumLocals = numLocals
		v.NumParameters = numParameters
		v.VarArgs = varArgs
		v.SourceMap = sourceMap
		v.Free = free
		v.ModulePath = modulePath
		return o, n, nil
	case _builtinFunction:
		v, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*BuiltinFunction).Name = v
		return o, n + read, nil
	case _error:
		v, read, err := ObjectCodec{}.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		o.(*Error).Value = v
		return o, n + read, nil
	case _rangeObject:
		r := o.(*RangeObject)
		start, read, err := bvarint.Int64.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		stop, read, err := bvarint.Int64.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		step, read, err := bvarint.Int64.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		r.Start = start
		r.Stop = stop
		r.Step = step
		return r, n, nil
	case _userType:
		ut := o.(*UserType)
		name, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		kind, read, err := bvarint.Uint8.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		fields, read, err := stringSliceCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		fieldTypes, read, err := stringSliceCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		params, read, err := stringSliceCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		paramTypes, read, err := stringSliceCodec.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		varArgs, read, err := bvalues.Bool.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		numParams, read, err := bvarint.Int.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		result, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		underlying, read, err := bvalues.String.Unmarshal(bs[n:])
		if err != nil {
			return nil, n, err
		}
		n += read
		ut.Name = name
		ut.Kind = UserTypeKind(kind)
		ut.Fields = fields
		ut.FieldTypes = fieldTypes
		ut.Params = params
		ut.ParamTypes = paramTypes
		ut.VarArgs = varArgs
		ut.NumParams = numParams
		ut.Result = result
		ut.Underlying = underlying
		registerUserType(ut)
		return ut, n, nil
	}
	return nil, n, errors.New("unmarshal: unsupported type: " + o.TypeName())
}

// Size reports the number of bytes Marshal writes for o.
func (ObjectCodec) Size(o Object) int {
	if o == nil {
		return bvarint.Uint8.Size(0)
	}
	switch TypeOfObject(o) {
	case _undefined:
		return bvarint.Uint8.Size(_undefined)
	case _bool:
		return bvarint.Uint8.Size(_bool) + bvalues.Bool.Size(false)
	case _bytes:
		return bvarint.Uint8.Size(_bytes) + bvalues.ByteSlice.Size(o.(*Bytes).Value)
	case _char:
		return bvarint.Uint8.Size(_char) + bvarint.Int32.Size(o.(*Char).Value)
	case _int:
		return bvarint.Uint8.Size(_int) + bvarint.Int64.Size(o.(*Int).Value)
	case _int8:
		return bvarint.Uint8.Size(_int8) + bscalar.Int8.Size(o.(*Int8).Value)
	case _int16:
		return bvarint.Uint8.Size(_int16) + bvarint.Int16.Size(o.(*Int16).Value)
	case _int32:
		return bvarint.Uint8.Size(_int32) + bvarint.Int32.Size(o.(*Int32).Value)
	case _byte:
		return bvarint.Uint8.Size(_byte) + bscalar.Byte.Size(o.(*Byte).Value)
	case _uint8:
		return bvarint.Uint8.Size(_uint8) + bscalar.Uint8.Size(o.(*Uint8).Value)
	case _uint16:
		return bvarint.Uint8.Size(_uint16) + bvarint.Uint16.Size(o.(*Uint16).Value)
	case _uint:
		return bvarint.Uint8.Size(_uint) + bvarint.Uint32.Size(o.(*Uint).Value)
	case _uint64:
		return bvarint.Uint8.Size(_uint64) + bvarint.Uint64.Size(o.(*Uint64).Value)
	case _float64:
		return bvarint.Uint8.Size(_float64) + bvarint.Float64.Size(o.(*Float64).Value)
	case _float32:
		return bvarint.Uint8.Size(_float32) + bvarint.Float32.Size(o.(*Float32).Value)
	case _string:
		return bvarint.Uint8.Size(_string) + bvalues.String.Size(o.(*String).Value)
	case _array:
		arr := o.(*Array)
		arr.mu.RLock()
		snap := append([]Object(nil), arr.Value...)
		frozen := arr.Frozen
		elemType := arr.elemType
		arr.mu.RUnlock()
		return bvarint.Uint8.Size(_array) +
			bvalues.Bool.Size(frozen) +
			bvalues.String.Size(elemType) +
			objectSliceCodec.Size(snap)
	case _map:
		m := o.(*Map)
		m.mu.RLock()
		snapM := make(map[string]Object, len(m.Value))
		for k, v := range m.Value {
			snapM[k] = v
		}
		frozen := m.Frozen
		modName := m.moduleName
		keyType, elemType := m.keyType, m.elemType
		m.mu.RUnlock()
		return bvarint.Uint8.Size(_map) +
			bvalues.Bool.Size(frozen) +
			bvalues.String.Size(modName) +
			bvalues.String.Size(keyType) +
			bvalues.String.Size(elemType) +
			objectMapCodec.Size(snapM)
	case _objectPtr:
		op := o.(*ObjectPtr)
		size := bvarint.Uint8.Size(_objectPtr)
		if op.Value != nil {
			return size + ObjectCodec{}.Size(*op.Value)
		}
		return size + ObjectCodec{}.Size(nil)
	case _compiledFunction:
		v := o.(*CompiledFunction)
		return bvarint.Uint8.Size(_compiledFunction) +
			bvalues.ByteSlice.Size(v.Instructions) +
			bvarint.Int.Size(v.NumLocals) +
			bvarint.Int.Size(v.NumParameters) +
			bvalues.Bool.Size(v.VarArgs) +
			sourceMapCodec.Size(v.SourceMap) +
			objectPtrSliceCodec.Size(v.Free) +
			bvalues.String.Size(v.ModulePath)
	case _builtinFunction:
		return bvarint.Uint8.Size(_builtinFunction) +
			bvalues.String.Size(o.(*BuiltinFunction).Name)
	case _error:
		return bvarint.Uint8.Size(_error) + ObjectCodec{}.Size(o.(*Error).Value)
	case _rangeObject:
		r := o.(*RangeObject)
		return bvarint.Uint8.Size(_rangeObject) +
			bvarint.Int64.Size(r.Start) +
			bvarint.Int64.Size(r.Stop) +
			bvarint.Int64.Size(r.Step)
	case _userType:
		ut := o.(*UserType)
		return bvarint.Uint8.Size(_userType) +
			bvalues.String.Size(ut.Name) +
			bvarint.Uint8.Size(byte(ut.Kind)) +
			stringSliceCodec.Size(ut.Fields) +
			stringSliceCodec.Size(ut.FieldTypes) +
			stringSliceCodec.Size(ut.Params) +
			stringSliceCodec.Size(ut.ParamTypes) +
			bvalues.Bool.Size(ut.VarArgs) +
			bvarint.Int.Size(ut.NumParams) +
			bvalues.String.Size(ut.Result) +
			bvalues.String.Size(ut.Underlying)
	default:
		panic("sizeof: unsupported type: " + o.TypeName())
	}
}

// Skip advances over one encoded Object.
func (c ObjectCodec) Skip(bs []byte) (int, error) {
	_, n, err := c.Unmarshal(bs)
	return n, err
}

// Marshal writes p into bs.
func (ObjectPtrCodec) Marshal(p *ObjectPtr, bs []byte) int {
	if p == nil {
		return ObjectCodec{}.Marshal(nil, bs)
	}
	return ObjectCodec{}.Marshal(p, bs)
}

// Size reports the number of bytes Marshal writes for p.
func (ObjectPtrCodec) Size(p *ObjectPtr) int {
	if p == nil {
		return ObjectCodec{}.Size(nil)
	}
	return ObjectCodec{}.Size(p)
}

// Skip advances over one encoded *ObjectPtr.
func (c ObjectPtrCodec) Skip(bs []byte) (int, error) {
	_, n, err := c.Unmarshal(bs)
	return n, err
}

// Unmarshal decodes one *ObjectPtr from bs.
func (ObjectPtrCodec) Unmarshal(bs []byte) (*ObjectPtr, int, error) {
	o, n, err := ObjectCodec{}.Unmarshal(bs)
	if err != nil {
		return nil, n, err
	}
	if o == nil {
		return nil, n, nil
	}
	op, ok := o.(*ObjectPtr)
	if !ok {
		return nil, n, errors.New("expected *ObjectPtr")
	}
	return op, n, nil
}
