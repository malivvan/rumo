package vm

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/token"
)

var (
	// TrueValue represents a true value.
	TrueValue Object = &Bool{value: true}

	// FalseValue represents a false value.
	FalseValue Object = &Bool{value: false}

	// UndefinedValue represents an undefined value.
	UndefinedValue Object = &Undefined{}
)

// boolObject returns TrueValue if b is true, FalseValue otherwise.
func boolObject(b bool) Object {
	if b {
		return TrueValue
	}
	return FalseValue
}

// Small integer cache for interning [-128, 127] to avoid per-op heap
// allocations in tight arithmetic loops (issue 4.8).
const (
	intCacheMin = -128
	intCacheMax = 127
)

var intCache [intCacheMax - intCacheMin + 1]*Int

func init() {
	for i := range intCache {
		intCache[i] = &Int{Value: int64(i + intCacheMin)}
	}
}

// NewInt returns an *Int for v. For v in [-128, 127] a pre-allocated cached
// instance is returned so that arithmetic-heavy scripts do not churn the GC.
func NewInt(v int64) *Int {
	if v >= intCacheMin && v <= intCacheMax {
		return intCache[v-intCacheMin]
	}
	return &Int{Value: v}
}

// Object represents an object in the VM.
type Object interface {
	// TypeName should return the name of the type.
	TypeName() string

	// String should return a string representation of the type's value.
	String() string

	// BinaryOp should return another object that is the result of a given
	// binary operator and a right-hand side object. If BinaryOp returns an
	// error, the VM will treat it as a run-time error.
	BinaryOp(op token.Token, rhs Object) (Object, error)

	// IsFalsy should return true if the value of the type should be considered
	// as falsy.
	IsFalsy() bool

	// Equals should return true if the value of the type should be considered
	// as equal to the value of another object.
	Equals(another Object) bool

	// Copy should return a copy of the type (and its value). Copy function
	// will be used for copy() builtin function which is expected to deep-copy
	// the values generally.
	Copy() Object

	// IndexGet should take an index Object and return a result Object or an
	// error for indexable objects. Indexable is an object that can take an
	// index and return an object. If error is returned, the runtime will treat
	// it as a run-time error and ignore returned value. If Object is not
	// indexable, ErrNotIndexable should be returned as error. If nil is
	// returned as value, it will be converted to UndefinedToken value by the
	// runtime.
	IndexGet(index Object) (value Object, err error)

	// IndexSet should take an index Object and a value Object for index
	// assignable objects. Index assignable is an object that can take an index
	// and a value on the left-hand side of the assignment statement. If Object
	// is not index assignable, ErrNotIndexAssignable should be returned as
	// error. If an error is returned, it will be treated as a run-time error.
	IndexSet(index, value Object) error

	// Iterate should return an Iterator for the type.
	Iterate() Iterator

	// CanIterate should return whether the Object can be Iterated.
	CanIterate() bool

	// Call should take an arbitrary number of arguments and returns a return
	// value and/or an error, which the VM will consider as a run-time error.
	Call(ctx context.Context, args ...Object) (ret Object, err error)

	// CanCall should return whether the Object can be Called.
	CanCall() bool

	// Freeze makes the object immutable. After Freeze, mutating operations
	// (such as IndexSet) must return ErrNotIndexAssignable. Freeze is idempotent
	// and is a no-op for objects whose value is already inherently immutable
	// (Int, Float, String, Char, Bool, Bytes, ...).
	Freeze()

	// Melt makes the object mutable again. Melt is idempotent and is a
	// no-op for objects whose value is inherently immutable.
	Melt()

	// IsFrozen reports whether the object is currently immutable. Inherently
	// immutable objects always return true.
	IsFrozen() bool
}

// ObjectImpl represents a default Object Implementation. To defined a new
// value type, one can embed ObjectImpl in their type declarations to avoid
// implementing all non-significant methods. TypeName() and String() methods
// still need to be implemented.
type ObjectImpl struct {
}

// TypeName returns the name of the type.
func (o *ObjectImpl) TypeName() string {
	return "unknown"
}

func (o *ObjectImpl) String() string {
	return ""
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *ObjectImpl) BinaryOp(_ token.Token, _ Object) (Object, error) {
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *ObjectImpl) Copy() Object {
	return nil
}

// IsFalsy returns true if the value of the type is falsy.
func (o *ObjectImpl) IsFalsy() bool {
	return false
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *ObjectImpl) Equals(x Object) bool {
	return o == x
}

// IndexGet returns an element at a given index.
func (o *ObjectImpl) IndexGet(_ Object) (res Object, err error) {
	return nil, ErrNotIndexable
}

// IndexSet sets an element at a given index.
func (o *ObjectImpl) IndexSet(_, _ Object) (err error) {
	return ErrNotIndexAssignable
}

// Iterate returns an iterator.
func (o *ObjectImpl) Iterate() Iterator {
	return nil
}

// CanIterate returns whether the Object can be Iterated.
func (o *ObjectImpl) CanIterate() bool {
	return false
}

// Call takes an arbitrary number of arguments and returns a return value
// and/or an error.
func (o *ObjectImpl) Call(_ context.Context, _ ...Object) (ret Object, err error) {
	return nil, nil
}

// CanCall returns whether the Object can be Called.
func (o *ObjectImpl) CanCall() bool {
	return false
}

// Freeze is a no-op for inherently immutable objects.
func (o *ObjectImpl) Freeze() {}

// Melt is a no-op for inherently immutable objects.
func (o *ObjectImpl) Melt() {}

// IsFrozen returns true: types using the default ObjectImpl have no mutable
// state. Container types (Array, Map, StructInstance) override this method
// with a runtime-checked flag.
func (o *ObjectImpl) IsFrozen() bool { return true }

// indexGet2 is implemented by containers that can distinguish an absent
// element from one holding undefined. OpIndex2 uses it for `v, ok := x[k]`.
type indexGet2 interface {
	IndexGet2(index Object) (value Object, ok bool, err error)
}

// Array represents an array of objects.
type Array struct {
	ObjectImpl
	mu     sync.RWMutex
	Value  []Object
	Frozen bool

	// elemType is the declared element type of a typed collection (`[]int`).
	// An empty string means a dynamic (untyped) array. Writes go through
	// setElemType; readers must hold a lock or use ElemType.
	elemType string

	// shared records that this array's backing slice may also be referenced by
	// another *Array (created by slicing). append copies instead of growing in
	// place in that case, so a write into spare capacity cannot corrupt views.
	shared bool
}

// NewFrozenArray returns a Frozen *Array wrapping the given slice. The slice
// is used as-is (the caller must not retain a mutable reference to it).
func NewFrozenArray(values []Object) *Array {
	return &Array{Value: values, Frozen: true}
}

// ElemType returns the declared element type of a typed array (`[]int`), or
// the empty string for a dynamic array.
func (o *Array) ElemType() string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.elemType
}

// setElemType records the declared element type. It is a no-op when the type
// is already recorded, so adopting an already-typed collection is idempotent.
func (o *Array) setElemType(t string) {
	if t == "" {
		return
	}
	o.mu.Lock()
	if o.elemType == "" {
		o.elemType = t
	}
	o.mu.Unlock()
}

// Freeze marks the array as immutable. Subsequent IndexSet calls return
// ErrModifyFrozen.
func (o *Array) Freeze() {
	o.mu.Lock()
	o.Frozen = true
	o.mu.Unlock()
}

// Melt makes the array mutable again.
func (o *Array) Melt() {
	o.mu.Lock()
	o.Frozen = false
	o.mu.Unlock()
}

// IsFrozen reports whether the array has been Frozen.
func (o *Array) IsFrozen() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.Frozen
}

// TypeName returns the name of the type.
func (o *Array) TypeName() string {
	return "array"
}

func (o *Array) String() string {
	return o.stringWithVisited(make(map[Object]bool))
}

func (o *Array) stringWithVisited(vis map[Object]bool) string {
	key := Object(o)
	if vis[key] {
		return "[...]"
	}
	vis[key] = true
	defer delete(vis, key)
	o.mu.RLock()
	snap := make([]Object, len(o.Value))
	copy(snap, o.Value)
	o.mu.RUnlock()
	var elements []string
	for _, e := range snap {
		elements = append(elements, elemString(e, vis))
	}
	return fmt.Sprintf("[%s]", strings.Join(elements, ", "))
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *Array) BinaryOp(op token.Token, rhs Object) (Object, error) {
	if rhs, ok := rhs.(*Array); ok {
		switch op {
		case token.Add:
			o.mu.RLock()
			defer o.mu.RUnlock()
			rhs.mu.RLock()
			defer rhs.mu.RUnlock()
			if len(rhs.Value) == 0 {
				return o, nil
			}
			// Concatenation inserts elements: a typed array only accepts values
			// of its element type, and the result keeps the type.
			elemType := o.elemType
			if elemType == "" {
				elemType = rhs.elemType
			}
			if elemType != "" {
				for i, v := range rhs.Value {
					if !isOfType(elemType, v) {
						return nil, fmt.Errorf("[]%s: element %d: type mismatch: want %s, got %s",
							elemType, len(o.Value)+i, elemType, v.TypeName())
					}
				}
			}
			combined := make([]Object, len(o.Value)+len(rhs.Value))
			copy(combined, o.Value)
			copy(combined[len(o.Value):], rhs.Value)
			return &Array{Value: combined, elemType: elemType}, nil
		}
	}
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *Array) Copy() Object {
	return o.copyWithMemo(make(map[Object]Object))
}

func (o *Array) copyWithMemo(memo map[Object]Object) Object {
	key := Object(o)
	if existing, ok := memo[key]; ok {
		return existing
	}
	o.mu.RLock()
	snap := make([]Object, len(o.Value))
	copy(snap, o.Value)
	elemType := o.elemType
	o.mu.RUnlock()
	// Copy intentionally drops the Frozen flag so that `copy(freeze(x))` produces a thawed working copy.
	c := &Array{Value: make([]Object, len(snap)), elemType: elemType}
	memo[key] = c // register before recursing to break cycles
	for i, elem := range snap {
		c.Value[i] = copyElem(elem, memo)
	}
	return c
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Array) IsFalsy() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return len(o.Value) == 0
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Array) Equals(x Object) bool {
	return o.equalsWithVisited(x, make(map[[2]Object]bool))
}

func (o *Array) equalsWithVisited(xObj Object, vis map[[2]Object]bool) bool {
	oPtr := Object(o)
	xArr, ok := xObj.(*Array)
	if !ok {
		return false
	}
	xPtr := Object(xArr)
	pairKey := [2]Object{oPtr, xPtr}
	if vis[pairKey] {
		return true // assume equal on cycle
	}
	vis[pairKey] = true
	o.mu.RLock()
	defer o.mu.RUnlock()
	if xArr != o {
		xArr.mu.RLock()
		defer xArr.mu.RUnlock()
	}
	xVal := xArr.Value
	if len(o.Value) != len(xVal) {
		return false
	}
	for i, e := range o.Value {
		if !equalsElem(e, xVal[i], vis) {
			return false
		}
	}
	return true
}

// IndexGet returns an element at a given index.
func (o *Array) IndexGet(index Object) (res Object, err error) {
	intIdx, ok := index.(*Int)
	if !ok {
		err = ErrInvalidIndexType
		return
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	idxVal := int(intIdx.Value)
	if idxVal < 0 || idxVal >= len(o.Value) {
		res = UndefinedValue
		return
	}
	res = o.Value[idxVal]
	return
}

// IndexGet2 returns the element and reports whether the index is in bounds.
func (o *Array) IndexGet2(index Object) (res Object, ok bool, err error) {
	intIdx, valid := index.(*Int)
	if !valid {
		return nil, false, ErrInvalidIndexType
	}
	idx := intIdx.Value
	o.mu.RLock()
	if idx < 0 || idx >= int64(len(o.Value)) {
		o.mu.RUnlock()
		return UndefinedValue, false, nil
	}
	res = o.Value[int(idx)]
	o.mu.RUnlock()
	return res, true, nil
}

// Snapshot returns a shallow copy of the array's values taken under the lock.
// It lets host modules (for example std/js) read a consistent view without
// reaching into unexported locking state.
func (o *Array) Snapshot() []Object {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return append([]Object(nil), o.Value...)
}

// IndexSet sets an element at a given index.
func (o *Array) IndexSet(index, value Object) (err error) {
	intIdx, ok := ToInt(index)
	if !ok {
		err = ErrInvalidIndexType
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Frozen {
		err = ErrNotIndexAssignable
		return
	}
	if intIdx < 0 || intIdx >= len(o.Value) {
		err = ErrIndexOutOfBounds
		return
	}
	if err = o.checkElemType(int(intIdx), value); err != nil {
		return
	}
	o.Value[intIdx] = value
	return nil
}

// checkElemType rejects a value that does not match the array's declared
// element type. The caller must hold the write lock.
func (o *Array) checkElemType(index int, value Object) error {
	if o.elemType == "" || isOfType(o.elemType, value) {
		return nil
	}
	return fmt.Errorf("[]%s: element %d: type mismatch: want %s, got %s",
		o.elemType, index, o.elemType, value.TypeName())
}

// Iterate creates an array iterator. It snapshots the current slice so the
// iterator is not affected by concurrent mutations.
func (o *Array) Iterate() Iterator {
	o.mu.RLock()
	snapshot := make([]Object, len(o.Value))
	copy(snapshot, o.Value)
	o.mu.RUnlock()
	return &ArrayIterator{
		v:            snapshot,
		baseIterator: baseIterator{l: len(snapshot)},
	}
}

// CanIterate returns whether the Object can be Iterated.
func (o *Array) CanIterate() bool {
	return true
}

// Bool represents a boolean value.
type Bool struct {
	ObjectImpl

	// this is intentionally non-public to force using objects.TrueValue and
	// FalseValue always
	value bool
}

func (o *Bool) String() string {
	if o.value {
		return "true"
	}

	return "false"
}

// TypeName returns the name of the type.
func (o *Bool) TypeName() string {
	return "bool"
}

// Copy returns a copy of the type.
func (o *Bool) Copy() Object {
	return o
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Bool) IsFalsy() bool {
	return !o.value
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Bool) Equals(x Object) bool {
	return o == x
}

// BuiltinFunction represents a builtin function.
type BuiltinFunction struct {
	ObjectImpl
	Name  string
	Value CallableFunc
	// userType marks the validating wrapper returned by UserType.callFunc so
	// declared function types can be checked by identity.
	userType *UserType
}

// TypeName returns the name of the type.
func (o *BuiltinFunction) TypeName() string {
	return "builtin-function:" + o.Name
}

func (o *BuiltinFunction) String() string {
	return "<builtin-function>"
}

// Copy returns a copy of the type.
func (o *BuiltinFunction) Copy() Object {
	return &BuiltinFunction{Name: o.Name, Value: o.Value, userType: o.userType}
}

// Equals returns true if the value of the type is equal to the value of
// another object. Two BuiltinFunction instances are equal when they share
// the same non-empty name, which uniquely identifies a builtin in the registry.
// Equals compares builtin functions by name. This is deliberate: builtins
// are marshalled by name (a deserialised builtin is re-bound to the
// same-named entry in the builtin table), so equality must survive a
// bytecode round-trip. Consequence: the builtin name space is global -
// a host-injected BuiltinFunction{Name: "len"} compares equal to the
// stdlib len. Hosts must therefore use unique names for their own
// callables and never reuse the name of an existing builtin.
func (o *BuiltinFunction) Equals(x Object) bool {
	t, ok := x.(*BuiltinFunction)
	if !ok {
		return false
	}
	return o.Name != "" && o.Name == t.Name
}

// Call executes a builtin function.
func (o *BuiltinFunction) Call(ctx context.Context, args ...Object) (Object, error) {
	return o.Value(ctx, args...)
}

// CanCall returns whether the Object can be Called.
func (o *BuiltinFunction) CanCall() bool {
	return true
}

// BuiltinModule is an importable module that's written in Go.
type BuiltinModule struct {
	Attrs map[string]Object
}

// Import returns a Frozen map for the module.
func (m *BuiltinModule) Import(moduleName string) (interface{}, error) {
	return m.AsFrozenMap(moduleName), nil
}

// AsFrozenMap converts builtin module into a Frozen *Map carrying the
// given module name. The name "AsFrozenMap" is preserved for API
// compatibility - the returned map is now an ordinary *Map with its Frozen
// flag set.
func (m *BuiltinModule) AsFrozenMap(moduleName string) *Map {
	attrs := make(map[string]Object, len(m.Attrs))
	for k, v := range m.Attrs {
		attrs[k] = v.Copy()
	}
	return NewFrozenMap(attrs, moduleName)
}

// Bytes represents a byte array.
type Bytes struct {
	ObjectImpl
	Value []byte
}

func (o *Bytes) String() string {
	return string(o.Value)
}

// TypeName returns the name of the type.
func (o *Bytes) TypeName() string {
	return "bytes"
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *Bytes) BinaryOp(op token.Token, rhs Object) (Object, error) {
	switch op {
	case token.Add:
		switch rhs := rhs.(type) {
		case *Bytes:
			res := make([]byte, 0, len(o.Value)+len(rhs.Value))
			res = append(res, o.Value...)
			res = append(res, rhs.Value...)
			return &Bytes{Value: res}, nil
		}
	}
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *Bytes) Copy() Object {
	return &Bytes{Value: append([]byte{}, o.Value...)}
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Bytes) IsFalsy() bool {
	return len(o.Value) == 0
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Bytes) Equals(x Object) bool {
	t, ok := x.(*Bytes)
	if !ok {
		return false
	}
	return bytes.Equal(o.Value, t.Value)
}

// IndexGet returns an element (as Int) at a given index.
func (o *Bytes) IndexGet(index Object) (res Object, err error) {
	intIdx, ok := index.(*Int)
	if !ok {
		err = ErrInvalidIndexType
		return
	}
	idxVal := int(intIdx.Value)
	if idxVal < 0 || idxVal >= len(o.Value) {
		res = UndefinedValue
		return
	}
	res = NewInt(int64(o.Value[idxVal]))
	return
}

// IndexGet2 returns the byte and reports whether the index is in bounds.
func (o *Bytes) IndexGet2(index Object) (res Object, ok bool, err error) {
	intIdx, valid := index.(*Int)
	if !valid {
		return nil, false, ErrInvalidIndexType
	}
	idx := intIdx.Value
	if idx < 0 || idx >= int64(len(o.Value)) {
		return UndefinedValue, false, nil
	}
	return NewInt(int64(o.Value[int(idx)])), true, nil
}

// Iterate creates a bytes iterator over a snapshot of the current value.
// The snapshot prevents concurrent mutations of Value from affecting the
// in-flight iterator.
func (o *Bytes) Iterate() Iterator {
	cp := append([]byte(nil), o.Value...)
	return &BytesIterator{
		v:            cp,
		baseIterator: baseIterator{l: len(cp)},
	}
}

// CanIterate returns whether the Object can be Iterated.
func (o *Bytes) CanIterate() bool {
	return true
}

// Char represents a character value.
type Char struct {
	ObjectImpl
	Value rune
}

func (o *Char) String() string {
	return string(o.Value)
}

// TypeName returns the name of the type.
func (o *Char) TypeName() string {
	return "char"
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *Char) BinaryOp(op token.Token, rhs Object) (Object, error) {
	switch rhs := rhs.(type) {
	case *Char:
		switch op {
		case token.Add:
			r := o.Value + rhs.Value
			if r == o.Value {
				return o, nil
			}
			return &Char{Value: r}, nil
		case token.Sub:
			r := o.Value - rhs.Value
			if r == o.Value {
				return o, nil
			}
			return &Char{Value: r}, nil
		case token.Less:
			if o.Value < rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.Greater:
			if o.Value > rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.LessEq:
			if o.Value <= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.GreaterEq:
			if o.Value >= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	case *Int:
		switch op {
		case token.Add:
			r := o.Value + rune(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return &Char{Value: r}, nil
		case token.Sub:
			r := o.Value - rune(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return &Char{Value: r}, nil
		case token.Less:
			if int64(o.Value) < rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.Greater:
			if int64(o.Value) > rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.LessEq:
			if int64(o.Value) <= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.GreaterEq:
			if int64(o.Value) >= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	}
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *Char) Copy() Object {
	return &Char{Value: o.Value}
}

// IsFalsy returns true if the value of the type is falsy.
// Char is always truthy: the NUL character ('\x00') is still a valid character
// value, so the mere presence of a Char object means "I have a character".
func (o *Char) IsFalsy() bool {
	return false
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Char) Equals(x Object) bool {
	t, ok := x.(*Char)
	if !ok {
		return false
	}
	return o.Value == t.Value
}

// CompiledFunction represents a compiled function.
type CompiledFunction struct {
	ObjectImpl
	Instructions  []byte
	NumLocals     int // number of local variables (including function parameters)
	NumParameters int
	VarArgs       bool
	SourceMap     map[int]parser.Pos
	Free          []*ObjectPtr
	// ModulePath is set on compiled source-module entry functions so imports
	// can execute each module once per program.
	ModulePath string

	// spawnOnce guards the one-time computation of spawnAlias.
	// spawnAlias[i] = j means Free[i] and Free[j] reference the same
	// *ObjectPtr cell (j ≤ i); j == i means the slot is canonical (unique).
	// Cached so that isolateClosureFree avoids rebuilding the dedup map on
	// every goroutine spawn (issue 4.3).
	spawnOnce  sync.Once
	spawnAlias []int
}

// TypeName returns the name of the type.
func (o *CompiledFunction) TypeName() string {
	return "compiled-function"
}

func (o *CompiledFunction) String() string {
	return "<compiled-function>"
}

// Copy returns a copy of the type.
func (o *CompiledFunction) Copy() Object {
	return &CompiledFunction{
		Instructions:  append([]byte{}, o.Instructions...),
		NumLocals:     o.NumLocals,
		NumParameters: o.NumParameters,
		VarArgs:       o.VarArgs,
		SourceMap:     o.SourceMap,
		Free:          append([]*ObjectPtr{}, o.Free...), // DO NOT Copy() of elements; these are variable pointers
		ModulePath:    o.ModulePath,
	}
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *CompiledFunction) Equals(_ Object) bool {
	return false
}

// SourcePos returns the source position of the instruction at ip.
func (o *CompiledFunction) SourcePos(ip int) parser.Pos {
	for ip >= 0 {
		if p, ok := o.SourceMap[ip]; ok {
			return p
		}
		ip--
	}
	return parser.NoPos
}

// CanCall returns whether the Object can be Called.
func (o *CompiledFunction) CanCall() bool {
	return true
}

// Error represents an error value.
type Error struct {
	ObjectImpl
	Value Object
}

// TypeName returns the name of the type.
func (o *Error) TypeName() string {
	return "error"
}

// Error lets an Error value satisfy the Go error interface while preserving
// the VM object identity.
func (o *Error) Error() string {
	return o.String()
}

func (o *Error) String() string {
	if o.Value != nil {
		return fmt.Sprintf("error: %s", o.Value.String())
	}
	return "error"
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Error) IsFalsy() bool {
	return true // error is always false.
}

// Copy returns a copy of the type.
func (o *Error) Copy() Object {
	return &Error{Value: o.Value.Copy()}
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Error) Equals(x Object) bool {
	return o == x // pointer equality
}

// IndexGet returns an element at a given index.
func (o *Error) IndexGet(index Object) (res Object, err error) {
	if strIdx, _ := ToString(index); strIdx != "value" {
		err = ErrInvalidIndexOnError
		return
	}
	res = o.Value
	return
}

// Float32 represents a 32-bit floating point number value (maps to C float).
type Float32 struct {
	ObjectImpl
	Value float32
}

func (o *Float32) String() string {
	return strconv.FormatFloat(float64(o.Value), 'f', -1, 32)
}

// TypeName returns the name of the type.
func (o *Float32) TypeName() string {
	return "float32"
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *Float32) BinaryOp(op token.Token, rhs Object) (Object, error) {
	lv := float64(o.Value)
	switch rhs := rhs.(type) {
	case *Float32:
		rv := float64(rhs.Value)
		switch op {
		case token.Add:
			r := lv + rv
			if r == lv {
				return o, nil
			}
			return &Float32{Value: float32(r)}, nil
		case token.Sub:
			r := lv - rv
			if r == lv {
				return o, nil
			}
			return &Float32{Value: float32(r)}, nil
		case token.Mul:
			r := lv * rv
			if r == lv {
				return o, nil
			}
			return &Float32{Value: float32(r)}, nil
		case token.Quo:
			if rv == 0 {
				return nil, ErrDivisionByZero
			}
			r := lv / rv
			if r == lv {
				return o, nil
			}
			return &Float32{Value: float32(r)}, nil
		case token.Less:
			return boolObject(lv < rv), nil
		case token.Greater:
			return boolObject(lv > rv), nil
		case token.LessEq:
			return boolObject(lv <= rv), nil
		case token.GreaterEq:
			return boolObject(lv >= rv), nil
		}
	case *Float64:
		switch op {
		case token.Add:
			return &Float64{Value: lv + rhs.Value}, nil
		case token.Sub:
			return &Float64{Value: lv - rhs.Value}, nil
		case token.Mul:
			return &Float64{Value: lv * rhs.Value}, nil
		case token.Quo:
			if rhs.Value == 0 {
				return nil, ErrDivisionByZero
			}
			return &Float64{Value: lv / rhs.Value}, nil
		case token.Less:
			return boolObject(lv < rhs.Value), nil
		case token.Greater:
			return boolObject(lv > rhs.Value), nil
		case token.LessEq:
			return boolObject(lv <= rhs.Value), nil
		case token.GreaterEq:
			return boolObject(lv >= rhs.Value), nil
		}
	case *Int:
		rv := float64(rhs.Value)
		switch op {
		case token.Add:
			return &Float32{Value: float32(lv + rv)}, nil
		case token.Sub:
			return &Float32{Value: float32(lv - rv)}, nil
		case token.Mul:
			return &Float32{Value: float32(lv * rv)}, nil
		case token.Quo:
			if rv == 0 {
				return nil, ErrDivisionByZero
			}
			return &Float32{Value: float32(lv / rv)}, nil
		case token.Less:
			return boolObject(lv < rv), nil
		case token.Greater:
			return boolObject(lv > rv), nil
		case token.LessEq:
			return boolObject(lv <= rv), nil
		case token.GreaterEq:
			return boolObject(lv >= rv), nil
		}
	}
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *Float32) Copy() Object { return &Float32{Value: o.Value} }

// IsFalsy returns true if the value of the type is falsy.
// Both zero and NaN are considered falsy, consistent with Int where 0 is falsy.
func (o *Float32) IsFalsy() bool { return o.Value == 0 || math.IsNaN(float64(o.Value)) }

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Float32) Equals(x Object) bool {
	t, ok := x.(*Float32)
	if !ok {
		return false
	}
	return o.Value == t.Value
}

// Float64 represents a 64-bit floating point number value (maps to C double).
type Float64 struct {
	ObjectImpl
	Value float64
}

// Float is a backward-compatible alias for Float64.
type Float = Float64

func (o *Float64) String() string {
	return strconv.FormatFloat(o.Value, 'f', -1, 64)
}

// TypeName returns the name of the type.
func (o *Float64) TypeName() string {
	return "float64"
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *Float64) BinaryOp(op token.Token, rhs Object) (Object, error) {
	switch rhs := rhs.(type) {
	case *Float64:
		switch op {
		case token.Add:
			r := o.Value + rhs.Value
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Sub:
			r := o.Value - rhs.Value
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Mul:
			r := o.Value * rhs.Value
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Quo:
			if rhs.Value == 0 {
				return nil, ErrDivisionByZero
			}
			r := o.Value / rhs.Value
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Less:
			return boolObject(o.Value < rhs.Value), nil
		case token.Greater:
			return boolObject(o.Value > rhs.Value), nil
		case token.LessEq:
			return boolObject(o.Value <= rhs.Value), nil
		case token.GreaterEq:
			return boolObject(o.Value >= rhs.Value), nil
		}
	case *Float32:
		rv := float64(rhs.Value)
		switch op {
		case token.Add:
			return &Float64{Value: o.Value + rv}, nil
		case token.Sub:
			return &Float64{Value: o.Value - rv}, nil
		case token.Mul:
			return &Float64{Value: o.Value * rv}, nil
		case token.Quo:
			if rv == 0 {
				return nil, ErrDivisionByZero
			}
			return &Float64{Value: o.Value / rv}, nil
		case token.Less:
			return boolObject(o.Value < rv), nil
		case token.Greater:
			return boolObject(o.Value > rv), nil
		case token.LessEq:
			return boolObject(o.Value <= rv), nil
		case token.GreaterEq:
			return boolObject(o.Value >= rv), nil
		}
	case *Int:
		switch op {
		case token.Add:
			r := o.Value + float64(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Sub:
			r := o.Value - float64(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Mul:
			r := o.Value * float64(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Quo:
			if rhs.Value == 0 {
				return nil, ErrDivisionByZero
			}
			r := o.Value / float64(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return &Float64{Value: r}, nil
		case token.Less:
			return boolObject(o.Value < float64(rhs.Value)), nil
		case token.Greater:
			return boolObject(o.Value > float64(rhs.Value)), nil
		case token.LessEq:
			return boolObject(o.Value <= float64(rhs.Value)), nil
		case token.GreaterEq:
			return boolObject(o.Value >= float64(rhs.Value)), nil
		}
	}
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *Float64) Copy() Object {
	return &Float64{Value: o.Value}
}

// IsFalsy returns true if the value of the type is falsy.
// Both zero and NaN are considered falsy, consistent with Int where 0 is falsy.
func (o *Float64) IsFalsy() bool {
	return o.Value == 0 || math.IsNaN(o.Value)
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Float64) Equals(x Object) bool {
	t, ok := x.(*Float64)
	if !ok {
		return false
	}
	return o.Value == t.Value
}

// Int represents an integer value.
type Int struct {
	ObjectImpl
	Value int64
}

func (o *Int) String() string {
	return strconv.FormatInt(o.Value, 10)
}

// TypeName returns the name of the type.
func (o *Int) TypeName() string {
	return "int"
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *Int) BinaryOp(op token.Token, rhs Object) (Object, error) {
	switch rhs := rhs.(type) {
	case *Int:
		switch op {
		case token.Add:
			r := o.Value + rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Sub:
			r := o.Value - rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Mul:
			r := o.Value * rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Quo:
			if rhs.Value == 0 {
				return nil, ErrDivisionByZero
			}
			r := o.Value / rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Rem:
			if rhs.Value == 0 {
				return nil, ErrDivisionByZero
			}
			r := o.Value % rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.And:
			r := o.Value & rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Or:
			r := o.Value | rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Xor:
			r := o.Value ^ rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.AndNot:
			r := o.Value &^ rhs.Value
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Shl:
			r := o.Value << uint64(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Shr:
			r := o.Value >> uint64(rhs.Value)
			if r == o.Value {
				return o, nil
			}
			return NewInt(r), nil
		case token.Less:
			if o.Value < rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.Greater:
			if o.Value > rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.LessEq:
			if o.Value <= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.GreaterEq:
			if o.Value >= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	case *Float32:
		lv := float64(o.Value)
		rv := float64(rhs.Value)
		switch op {
		case token.Add:
			return &Float32{Value: float32(lv + rv)}, nil
		case token.Sub:
			return &Float32{Value: float32(lv - rv)}, nil
		case token.Mul:
			return &Float32{Value: float32(lv * rv)}, nil
		case token.Quo:
			return &Float32{Value: float32(lv / rv)}, nil
		case token.Less:
			return boolObject(lv < rv), nil
		case token.Greater:
			return boolObject(lv > rv), nil
		case token.LessEq:
			return boolObject(lv <= rv), nil
		case token.GreaterEq:
			return boolObject(lv >= rv), nil
		}
	case *Float64:
		switch op {
		case token.Add:
			return &Float64{Value: float64(o.Value) + rhs.Value}, nil
		case token.Sub:
			return &Float64{Value: float64(o.Value) - rhs.Value}, nil
		case token.Mul:
			return &Float64{Value: float64(o.Value) * rhs.Value}, nil
		case token.Quo:
			return &Float64{Value: float64(o.Value) / rhs.Value}, nil
		case token.Less:
			return boolObject(float64(o.Value) < rhs.Value), nil
		case token.Greater:
			return boolObject(float64(o.Value) > rhs.Value), nil
		case token.LessEq:
			return boolObject(float64(o.Value) <= rhs.Value), nil
		case token.GreaterEq:
			return boolObject(float64(o.Value) >= rhs.Value), nil
		}
	case *Char:
		switch op {
		case token.Add:
			return &Char{Value: rune(o.Value) + rhs.Value}, nil
		case token.Sub:
			return &Char{Value: rune(o.Value) - rhs.Value}, nil
		case token.Less:
			if o.Value < int64(rhs.Value) {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.Greater:
			if o.Value > int64(rhs.Value) {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.LessEq:
			if o.Value <= int64(rhs.Value) {
				return TrueValue, nil
			}
			return FalseValue, nil
		case token.GreaterEq:
			if o.Value >= int64(rhs.Value) {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	}
	return nil, ErrInvalidOperator
}

// Copy returns a copy of the type.
func (o *Int) Copy() Object {
	return NewInt(o.Value)
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Int) IsFalsy() bool {
	return o.Value == 0
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Int) Equals(x Object) bool {
	t, ok := x.(*Int)
	if !ok {
		return false
	}
	return o.Value == t.Value
}

// Map represents a map of objects.
type Map struct {
	ObjectImpl
	mu         sync.RWMutex
	Value      map[string]Object
	Frozen     bool
	moduleName string // set only by AsFrozenMap; non-empty only on Frozen maps

	// keyType and elemType describe a typed collection (`map[K]V`). Empty
	// strings mean a dynamic (untyped) map. Writes go through setTypes.
	keyType  string
	elemType string
}

// NewFrozenMap returns a Frozen *Map. moduleName may be empty for ordinary
// Frozen maps; module proxies set it to the imported module's name.
func NewFrozenMap(values map[string]Object, moduleName string) *Map {
	return &Map{Value: values, Frozen: true, moduleName: moduleName}
}

// Types returns the declared key and element types of a typed map
// (`map[string]int`); both are empty for a dynamic map.
func (o *Map) Types() (keyType, elemType string) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.keyType, o.elemType
}

// setTypes records the declared key and element types. It is a no-op when the
// map is already typed, so adopting an already-typed collection is idempotent.
func (o *Map) setTypes(keyType, elemType string) {
	if keyType == "" && elemType == "" {
		return
	}
	o.mu.Lock()
	if o.keyType == "" && o.elemType == "" {
		o.keyType = keyType
		o.elemType = elemType
	}
	o.mu.Unlock()
}

// ModuleName returns the module name associated with this map (only set on
// Frozen module proxies). Returns an empty string for user-constructed maps.
func (o *Map) ModuleName() string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.moduleName
}

// Freeze marks the map as immutable.
func (o *Map) Freeze() {
	o.mu.Lock()
	o.Frozen = true
	o.mu.Unlock()
}

// Melt makes the map mutable again.
func (o *Map) Melt() {
	o.mu.Lock()
	o.Frozen = false
	o.mu.Unlock()
}

// IsFrozen reports whether the map has been Frozen.
func (o *Map) IsFrozen() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.Frozen
}

// TypeName returns the name of the type.
func (o *Map) TypeName() string {
	return "map"
}

func (o *Map) String() string {
	return o.stringWithVisited(make(map[Object]bool))
}

func (o *Map) stringWithVisited(vis map[Object]bool) string {
	key := Object(o)
	if vis[key] {
		return "{...}"
	}
	vis[key] = true
	defer delete(vis, key)
	o.mu.RLock()
	snap := make(map[string]Object, len(o.Value))
	for k, v := range o.Value {
		snap[k] = v
	}
	o.mu.RUnlock()
	var pairs []string
	for k, v := range snap {
		pairs = append(pairs, fmt.Sprintf("%s: %s", k, elemString(v, vis)))
	}
	return fmt.Sprintf("{%s}", strings.Join(pairs, ", "))
}

// Copy returns a copy of the type.
func (o *Map) Copy() Object {
	return o.copyWithMemo(make(map[Object]Object))
}

func (o *Map) copyWithMemo(memo map[Object]Object) Object {
	key := Object(o)
	if existing, ok := memo[key]; ok {
		return existing
	}
	o.mu.RLock()
	snap := make(map[string]Object, len(o.Value))
	for k, v := range o.Value {
		snap[k] = v
	}
	keyType, elemType := o.keyType, o.elemType
	o.mu.RUnlock()
	c := &Map{
		Value:    make(map[string]Object, len(snap)),
		keyType:  keyType,
		elemType: elemType,
	}
	memo[key] = c // register before recursing to break cycles
	for k, v := range snap {
		c.Value[k] = copyElem(v, memo)
	}
	return c
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Map) IsFalsy() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return len(o.Value) == 0
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Map) Equals(x Object) bool {
	return o.equalsWithVisited(x, make(map[[2]Object]bool))
}

func (o *Map) equalsWithVisited(xObj Object, vis map[[2]Object]bool) bool {
	oPtr := Object(o)
	xMap, ok := xObj.(*Map)
	if !ok {
		return false
	}
	xPtr := Object(xMap)
	pairKey := [2]Object{oPtr, xPtr}
	if vis[pairKey] {
		return true // assume equal on cycle
	}
	vis[pairKey] = true
	o.mu.RLock()
	defer o.mu.RUnlock()
	if xMap != o {
		xMap.mu.RLock()
		defer xMap.mu.RUnlock()
	}
	xVal := xMap.Value
	if len(o.Value) != len(xVal) {
		return false
	}
	for k, v := range o.Value {
		if !equalsElem(v, xVal[k], vis) {
			return false
		}
	}
	return true
}

// IndexGet returns the value for the given key.
func (o *Map) IndexGet(index Object) (res Object, err error) {
	strIdx, ok := ToString(index)
	if !ok {
		err = ErrInvalidIndexType
		return
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	res, ok = o.Value[strIdx]
	if !ok {
		res = UndefinedValue
	}
	return
}

// IndexGet2 reports whether the key is present (even if its value is
// undefined).
func (o *Map) IndexGet2(index Object) (res Object, ok bool, err error) {
	strIdx, valid := ToString(index)
	if !valid {
		return nil, false, ErrInvalidIndexType
	}
	o.mu.RLock()
	res, ok = o.Value[strIdx]
	o.mu.RUnlock()
	if !ok {
		return UndefinedValue, false, nil
	}
	return res, true, nil
}

// Snapshot returns a shallow copy of the map taken under the lock. It lets host
// modules (for example std/js) read a consistent view without reaching into
// unexported locking state.
func (o *Map) Snapshot() map[string]Object {
	o.mu.RLock()
	defer o.mu.RUnlock()
	out := make(map[string]Object, len(o.Value))
	for k, v := range o.Value {
		out[k] = v
	}
	return out
}

// IndexSet sets the value for the given key.
func (o *Map) IndexSet(index, value Object) (err error) {
	strIdx, ok := ToString(index)
	if !ok {
		err = ErrInvalidIndexType
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Frozen {
		err = ErrNotIndexAssignable
		return
	}
	if err = o.checkElemType(strIdx, value); err != nil {
		return
	}
	o.Value[strIdx] = value
	return nil
}

// checkElemType rejects a value that does not match the map's declared element
// type. The caller must hold the write lock.
func (o *Map) checkElemType(key string, value Object) error {
	if o.elemType == "" || isOfType(o.elemType, value) {
		return nil
	}
	return fmt.Errorf("map[%s]%s: key %q: type mismatch: want %s, got %s",
		o.keyType, o.elemType, key, o.elemType, value.TypeName())
}

// Iterate creates a map iterator. It snapshots the current keys and values so
// the iterator is not affected by concurrent mutations.
func (o *Map) Iterate() Iterator {
	o.mu.RLock()
	keys := make([]string, 0, len(o.Value))
	vals := make([]Object, 0, len(o.Value))
	for k, v := range o.Value {
		keys = append(keys, k)
		vals = append(vals, v)
	}
	o.mu.RUnlock()
	return &MapIterator{
		k:            keys,
		s:            vals,
		baseIterator: baseIterator{l: len(keys)},
	}
}

// CanIterate returns whether the Object can be Iterated.
func (o *Map) CanIterate() bool {
	return true
}

// ObjectPtr represents a free variable.
type ObjectPtr struct {
	ObjectImpl
	Value *Object
}

func (o *ObjectPtr) String() string {
	return "free-var"
}

// TypeName returns the name of the type.
func (o *ObjectPtr) TypeName() string {
	return "<free-var>"
}

// Copy returns a new ObjectPtr cell whose contents are a deep copy of the
// original. Returning o (the same pointer) would cause two callers - e.g.
// two VMs importing the same BuiltinModule - to share a single mutable cell,
// making a write through one caller visible in the other.
func (o *ObjectPtr) Copy() Object {
	if o.Value == nil {
		return &ObjectPtr{}
	}
	val := (*o.Value).Copy()
	return &ObjectPtr{Value: &val}
}

// IsFalsy returns true if the value of the type is falsy.
func (o *ObjectPtr) IsFalsy() bool {
	return o.Value == nil
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *ObjectPtr) Equals(x Object) bool {
	return o == x
}

// String represents a string value.
type String struct {
	ObjectImpl
	Value   string
	runeStr atomic.Pointer[[]rune]
}

// TypeName returns the name of the type.
func (o *String) TypeName() string {
	return "string"
}

func (o *String) String() string {
	return strconv.Quote(o.Value)
}

// BinaryOp returns another object that is the result of a given binary
// operator and a right-hand side object.
func (o *String) BinaryOp(op token.Token, rhs Object) (Object, error) {
	switch op {
	case token.Add:
		switch rhs := rhs.(type) {
		case *String:
			if len(o.Value)+len(rhs.Value) > DefaultConfig.MaxStringLen {
				return nil, ErrStringLimit
			}
			return &String{Value: o.Value + rhs.Value}, nil
		default:
			rhsStr := rhs.String()
			if len(o.Value)+len(rhsStr) > DefaultConfig.MaxStringLen {
				return nil, ErrStringLimit
			}
			return &String{Value: o.Value + rhsStr}, nil
		}
	case token.Less:
		switch rhs := rhs.(type) {
		case *String:
			if o.Value < rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	case token.LessEq:
		switch rhs := rhs.(type) {
		case *String:
			if o.Value <= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	case token.Greater:
		switch rhs := rhs.(type) {
		case *String:
			if o.Value > rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	case token.GreaterEq:
		switch rhs := rhs.(type) {
		case *String:
			if o.Value >= rhs.Value {
				return TrueValue, nil
			}
			return FalseValue, nil
		}
	}
	return nil, ErrInvalidOperator
}

// IsFalsy returns true if the value of the type is falsy.
func (o *String) IsFalsy() bool {
	return len(o.Value) == 0
}

// Copy returns a copy of the type.
func (o *String) Copy() Object {
	c := &String{Value: o.Value}
	// Propagate the rune cache if it has already been computed so that
	// the work is not needlessly repeated (issue 4.9).
	if p := o.runeStr.Load(); p != nil {
		c.runeStr.Store(p)
	}
	return c
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *String) Equals(x Object) bool {
	t, ok := x.(*String)
	if !ok {
		return false
	}
	return o.Value == t.Value
}

// IndexGet returns a character at a given index, using the cached rune slice
// so repeated indexing (e.g. `for i := range s { s[i] }`) is amortised O(1)
// after the first decode instead of rescanning the UTF-8 string per access.
func (o *String) IndexGet(index Object) (res Object, err error) {
	intIdx, ok := index.(*Int)
	if !ok {
		err = ErrInvalidIndexType
		return
	}
	rs := o.runeSlice()
	idx := intIdx.Value
	if idx < 0 || idx >= int64(len(rs)) {
		return UndefinedValue, nil
	}
	return &Char{Value: rs[int(idx)]}, nil
}

// IndexGet2 returns the rune and reports whether the index is in bounds.
func (o *String) IndexGet2(index Object) (res Object, ok bool, err error) {
	intIdx, valid := index.(*Int)
	if !valid {
		return nil, false, ErrInvalidIndexType
	}
	rs := o.runeSlice()
	idx := intIdx.Value
	if idx < 0 || idx >= int64(len(rs)) {
		return UndefinedValue, false, nil
	}
	return &Char{Value: rs[int(idx)]}, true, nil
}

// Iterate creates a string iterator.
func (o *String) Iterate() Iterator {
	rs := o.runeSlice()
	return &StringIterator{
		v:            rs,
		baseIterator: baseIterator{l: len(rs)},
	}
}

// runeSlice returns the rune slice for the string, computing and caching it
// on first access in a lock-free, race-free manner (issue 4.9).
func (o *String) runeSlice() []rune {
	if p := o.runeStr.Load(); p != nil {
		return *p
	}
	rs := []rune(o.Value)
	if o.runeStr.CompareAndSwap(nil, &rs) {
		return rs
	}
	return *o.runeStr.Load()
}

// CanIterate returns whether the Object can be Iterated.
func (o *String) CanIterate() bool {
	return true
}

// Undefined represents an undefined value.
type Undefined struct {
	ObjectImpl
}

// TypeName returns the name of the type.
func (o *Undefined) TypeName() string {
	return "undefined"
}

func (o *Undefined) String() string {
	return "<undefined>"
}

// Copy returns a copy of the type.
func (o *Undefined) Copy() Object {
	return o
}

// IsFalsy returns true if the value of the type is falsy.
func (o *Undefined) IsFalsy() bool {
	return true
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (o *Undefined) Equals(x Object) bool {
	return o == x
}

// IndexGet returns an element at a given index.
func (o *Undefined) IndexGet(_ Object) (Object, error) {
	return UndefinedValue, nil
}

// Iterate creates a map iterator.
func (o *Undefined) Iterate() Iterator {
	return o
}

// CanIterate returns whether the Object can be Iterated.
func (o *Undefined) CanIterate() bool {
	return true
}

// Next returns true if there are more elements to iterate.
func (o *Undefined) Next() bool {
	return false
}

// Key returns the key or index value of the current element.
func (o *Undefined) Key() Object {
	return o
}

// Value returns the value of the current element.
func (o *Undefined) Value() Object {
	return o
}

// --- Cycle-detection helpers (issue 5.9) ---
//
// equalsElem, copyElem, and elemString propagate the per-call visited/memo
// maps into container types so that cyclic Array/Map structures do not cause
// infinite recursion in Equals, Copy, or String.

// equalsElem calls the cycle-safe equalsWithVisited for container types;
// for all other types it delegates to the normal Equals method.
func equalsElem(a, b Object, vis map[[2]Object]bool) bool {
	switch a := a.(type) {
	case *Array:
		return a.equalsWithVisited(b, vis)
	case *Map:
		return a.equalsWithVisited(b, vis)
	case *StructInstance:
		return a.equalsWithVisited(b, vis)
	}
	return a.Equals(b)
}

// copyElem calls the cycle-safe copyWithMemo for container types;
// for all other types it delegates to the normal Copy method.
func copyElem(o Object, memo map[Object]Object) Object {
	switch o := o.(type) {
	case *Array:
		return o.copyWithMemo(memo)
	case *Map:
		return o.copyWithMemo(memo)
	case *StructInstance:
		return o.copyWithMemo(memo)
	}
	return o.Copy()
}

// elemString calls the cycle-safe stringWithVisited for container types;
// for all other types it delegates to the normal String method.
func elemString(o Object, vis map[Object]bool) string {
	switch o := o.(type) {
	case *Array:
		return o.stringWithVisited(vis)
	case *Map:
		return o.stringWithVisited(vis)
	case *StructInstance:
		return o.stringWithVisited(vis)
	}
	return o.String()
}

// signedIntBinaryOp implements binary operators for signed integer types by
// upcasting both operands to int64. wrap converts the int64 result back into
// the appropriate concrete type. bits is the effective bit-width of the type
// (e.g. 8, 16, 32, 64); shift amounts outside [0, bits) return ErrInvalidOperator.
func signedIntBinaryOp(op token.Token, lv, rv int64, bits int, wrap func(int64) Object) (Object, error) {
	switch op {
	case token.Add:
		return wrap(lv + rv), nil
	case token.Sub:
		return wrap(lv - rv), nil
	case token.Mul:
		return wrap(lv * rv), nil
	case token.Quo:
		if rv == 0 {
			return nil, ErrDivisionByZero
		}
		return wrap(lv / rv), nil
	case token.Rem:
		if rv == 0 {
			return nil, ErrDivisionByZero
		}
		return wrap(lv % rv), nil
	case token.And:
		return wrap(lv & rv), nil
	case token.Or:
		return wrap(lv | rv), nil
	case token.Xor:
		return wrap(lv ^ rv), nil
	case token.AndNot:
		return wrap(lv &^ rv), nil
	case token.Shl:
		if rv < 0 || rv >= int64(bits) {
			return nil, ErrInvalidOperator
		}
		return wrap(lv << uint64(rv)), nil
	case token.Shr:
		if rv < 0 || rv >= int64(bits) {
			return nil, ErrInvalidOperator
		}
		return wrap(lv >> uint64(rv)), nil
	case token.Less:
		return boolObject(lv < rv), nil
	case token.Greater:
		return boolObject(lv > rv), nil
	case token.LessEq:
		return boolObject(lv <= rv), nil
	case token.GreaterEq:
		return boolObject(lv >= rv), nil
	}
	return nil, ErrInvalidOperator
}

// unsignedIntBinaryOp implements binary operators for unsigned integer types
// by upcasting both operands to uint64. bits is the effective bit-width of the
// type (e.g. 8, 16, 32, 64); shift amounts >= bits return ErrInvalidOperator.
func unsignedIntBinaryOp(op token.Token, lv, rv uint64, bits int, wrap func(uint64) Object) (Object, error) {
	switch op {
	case token.Add:
		return wrap(lv + rv), nil
	case token.Sub:
		return wrap(lv - rv), nil
	case token.Mul:
		return wrap(lv * rv), nil
	case token.Quo:
		if rv == 0 {
			return nil, ErrDivisionByZero
		}
		return wrap(lv / rv), nil
	case token.Rem:
		if rv == 0 {
			return nil, ErrDivisionByZero
		}
		return wrap(lv % rv), nil
	case token.And:
		return wrap(lv & rv), nil
	case token.Or:
		return wrap(lv | rv), nil
	case token.Xor:
		return wrap(lv ^ rv), nil
	case token.AndNot:
		return wrap(lv &^ rv), nil
	case token.Shl:
		if rv >= uint64(bits) {
			return nil, ErrInvalidOperator
		}
		return wrap(lv << rv), nil
	case token.Shr:
		if rv >= uint64(bits) {
			return nil, ErrInvalidOperator
		}
		return wrap(lv >> rv), nil
	case token.Less:
		return boolObject(lv < rv), nil
	case token.Greater:
		return boolObject(lv > rv), nil
	case token.LessEq:
		return boolObject(lv <= rv), nil
	case token.GreaterEq:
		return boolObject(lv >= rv), nil
	}
	return nil, ErrInvalidOperator
}

// Byte represents a byte value (signed 8-bit in rumo semantics; stored as Go byte).
type Byte struct {
	ObjectImpl
	Value byte
}

func (o *Byte) String() string       { return strconv.FormatInt(int64(int8(o.Value)), 10) }
func (o *Byte) TypeName() string     { return "byte" }
func (o *Byte) Copy() Object         { return &Byte{Value: o.Value} }
func (o *Byte) IsFalsy() bool        { return o.Value == 0 }
func (o *Byte) Equals(x Object) bool { t, ok := x.(*Byte); return ok && o.Value == t.Value }
func (o *Byte) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToInt64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return signedIntBinaryOp(op, int64(int8(o.Value)), rv, 8, func(r int64) Object { return &Byte{Value: byte(r)} })
}

// Int8 represents a signed 8-bit integer.
type Int8 struct {
	ObjectImpl
	Value int8
}

func (o *Int8) String() string       { return strconv.FormatInt(int64(o.Value), 10) }
func (o *Int8) TypeName() string     { return "int8" }
func (o *Int8) Copy() Object         { return &Int8{Value: o.Value} }
func (o *Int8) IsFalsy() bool        { return o.Value == 0 }
func (o *Int8) Equals(x Object) bool { t, ok := x.(*Int8); return ok && o.Value == t.Value }
func (o *Int8) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToInt64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return signedIntBinaryOp(op, int64(o.Value), rv, 8, func(r int64) Object { return &Int8{Value: int8(r)} })
}

// Uint8 represents an unsigned 8-bit integer.
type Uint8 struct {
	ObjectImpl
	Value uint8
}

func (o *Uint8) String() string       { return strconv.FormatUint(uint64(o.Value), 10) }
func (o *Uint8) TypeName() string     { return "uint8" }
func (o *Uint8) Copy() Object         { return &Uint8{Value: o.Value} }
func (o *Uint8) IsFalsy() bool        { return o.Value == 0 }
func (o *Uint8) Equals(x Object) bool { t, ok := x.(*Uint8); return ok && o.Value == t.Value }
func (o *Uint8) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToUint64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return unsignedIntBinaryOp(op, uint64(o.Value), rv, 8, func(r uint64) Object { return &Uint8{Value: uint8(r)} })
}

// Int16 represents a signed 16-bit integer.
type Int16 struct {
	ObjectImpl
	Value int16
}

func (o *Int16) String() string       { return strconv.FormatInt(int64(o.Value), 10) }
func (o *Int16) TypeName() string     { return "int16" }
func (o *Int16) Copy() Object         { return &Int16{Value: o.Value} }
func (o *Int16) IsFalsy() bool        { return o.Value == 0 }
func (o *Int16) Equals(x Object) bool { t, ok := x.(*Int16); return ok && o.Value == t.Value }
func (o *Int16) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToInt64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return signedIntBinaryOp(op, int64(o.Value), rv, 16, func(r int64) Object { return &Int16{Value: int16(r)} })
}

// Uint16 represents an unsigned 16-bit integer.
type Uint16 struct {
	ObjectImpl
	Value uint16
}

func (o *Uint16) String() string       { return strconv.FormatUint(uint64(o.Value), 10) }
func (o *Uint16) TypeName() string     { return "uint16" }
func (o *Uint16) Copy() Object         { return &Uint16{Value: o.Value} }
func (o *Uint16) IsFalsy() bool        { return o.Value == 0 }
func (o *Uint16) Equals(x Object) bool { t, ok := x.(*Uint16); return ok && o.Value == t.Value }
func (o *Uint16) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToUint64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return unsignedIntBinaryOp(op, uint64(o.Value), rv, 16, func(r uint64) Object { return &Uint16{Value: uint16(r)} })
}

// Int32 represents a signed 32-bit integer.
type Int32 struct {
	ObjectImpl
	Value int32
}

func (o *Int32) String() string       { return strconv.FormatInt(int64(o.Value), 10) }
func (o *Int32) TypeName() string     { return "int32" }
func (o *Int32) Copy() Object         { return &Int32{Value: o.Value} }
func (o *Int32) IsFalsy() bool        { return o.Value == 0 }
func (o *Int32) Equals(x Object) bool { t, ok := x.(*Int32); return ok && o.Value == t.Value }
func (o *Int32) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToInt64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return signedIntBinaryOp(op, int64(o.Value), rv, 32, func(r int64) Object { return &Int32{Value: int32(r)} })
}

// Uint represents an unsigned 32-bit integer (per rumo Type Mapping).
type Uint struct {
	ObjectImpl
	Value uint32
}

func (o *Uint) String() string       { return strconv.FormatUint(uint64(o.Value), 10) }
func (o *Uint) TypeName() string     { return "uint" }
func (o *Uint) Copy() Object         { return &Uint{Value: o.Value} }
func (o *Uint) IsFalsy() bool        { return o.Value == 0 }
func (o *Uint) Equals(x Object) bool { t, ok := x.(*Uint); return ok && o.Value == t.Value }
func (o *Uint) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToUint64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return unsignedIntBinaryOp(op, uint64(o.Value), rv, 32, func(r uint64) Object { return &Uint{Value: uint32(r)} })
}

// Uint64 represents an unsigned 64-bit integer.
type Uint64 struct {
	ObjectImpl
	Value uint64
}

func (o *Uint64) String() string       { return strconv.FormatUint(o.Value, 10) }
func (o *Uint64) TypeName() string     { return "uint64" }
func (o *Uint64) Copy() Object         { return &Uint64{Value: o.Value} }
func (o *Uint64) IsFalsy() bool        { return o.Value == 0 }
func (o *Uint64) Equals(x Object) bool { t, ok := x.(*Uint64); return ok && o.Value == t.Value }
func (o *Uint64) BinaryOp(op token.Token, rhs Object) (Object, error) {
	rv, ok := ToUint64(rhs)
	if !ok {
		return nil, ErrInvalidOperator
	}
	return unsignedIntBinaryOp(op, o.Value, rv, 64, func(r uint64) Object { return &Uint64{Value: r} })
}

// RangeObject is a lazy, iterable representation of an integer range produced
// by the built-in range(start, stop[, step]) function.  It does not allocate
// the individual element values until they are actually consumed by a for-loop
// or explicit iteration, avoiding O(N) memory usage for large ranges.
type RangeObject struct {
	ObjectImpl
	Start int64
	Stop  int64
	Step  int64 // always > 0
}

// rangeLen returns the number of elements the range produces.
func rangeLen(start, stop, step int64) int64 {
	if start == stop {
		return 0
	}
	if start < stop {
		// e.g. range(0, 5, 2) → 3 elements  ⌈(5-0)/2⌉
		return (stop - start + step - 1) / step
	}
	// e.g. range(0, -5, 2) → 3 elements  ⌈(0-(-5))/2⌉
	return (start - stop + step - 1) / step
}

// TypeName implements Object.
func (r *RangeObject) TypeName() string { return "range" }

// String implements Object.
func (r *RangeObject) String() string {
	return fmt.Sprintf("range(%d, %d, %d)", r.Start, r.Stop, r.Step)
}

// IsFalsy returns true when the range contains no elements.
func (r *RangeObject) IsFalsy() bool { return rangeLen(r.Start, r.Stop, r.Step) == 0 }

// Equals reports whether x is a RangeObject with identical parameters.
func (r *RangeObject) Equals(x Object) bool {
	o, ok := x.(*RangeObject)
	if !ok {
		return false
	}
	return r.Start == o.Start && r.Stop == o.Stop && r.Step == o.Step
}

// Copy returns a shallow copy of the RangeObject (all fields are value types).
func (r *RangeObject) Copy() Object {
	return &RangeObject{Start: r.Start, Stop: r.Stop, Step: r.Step}
}

// CanIterate always returns true.
func (r *RangeObject) CanIterate() bool { return true }

// Iterate returns a RangeIterator positioned before the first element.
func (r *RangeObject) Iterate() Iterator {
	return &RangeIterator{
		start: r.Start,
		stop:  r.Stop,
		step:  r.Step,
		len:   rangeLen(r.Start, r.Stop, r.Step),
		i:     0,
	}
}

// IndexGet returns the element at position index (0-based).
// Out-of-bounds access returns UndefinedValue (consistent with Array).
func (r *RangeObject) IndexGet(index Object) (Object, error) {
	idx, ok := index.(*Int)
	if !ok {
		return nil, ErrInvalidIndexType
	}
	i := idx.Value
	length := rangeLen(r.Start, r.Stop, r.Step)
	if i < 0 || i >= length {
		return UndefinedValue, nil
	}
	return NewInt(rangeValueAt(r.Start, r.Stop, r.Step, i)), nil
}

// rangeValueAt computes the i-th value of range(start, stop, step).
func rangeValueAt(start, stop, step, i int64) int64 {
	if start <= stop {
		return start + i*step
	}
	return start - i*step
}

// ---------------------------------------------------------------------------
// RangeIterator
// ---------------------------------------------------------------------------

// RangeIterator is a lazy iterator over a RangeObject.  It computes each
// element on demand, using O(1) memory regardless of range size.
type RangeIterator struct {
	ObjectImpl
	start int64
	stop  int64
	step  int64
	len   int64 // total number of elements
	i     int64 // 1-based current position (0 = before first Next())
}

// TypeName implements Object.
func (it *RangeIterator) TypeName() string { return "range-iterator" }

// String implements Object.
func (it *RangeIterator) String() string { return "<range-iterator>" }

// IsFalsy implements Object.
func (it *RangeIterator) IsFalsy() bool { return true }

// Equals implements Object.
func (it *RangeIterator) Equals(Object) bool { return false }

// Copy returns an independent copy of the iterator at the same position.
func (it *RangeIterator) Copy() Object {
	c := *it
	return &c
}

// Next advances the iterator and returns true if a value is available.
func (it *RangeIterator) Next() bool {
	it.i++
	return it.i <= it.len
}

// Key returns the 0-based index of the current element.
func (it *RangeIterator) Key() Object {
	return NewInt(it.i - 1)
}

// Value returns the current element without allocating the full range.
func (it *RangeIterator) Value() Object {
	return NewInt(rangeValueAt(it.start, it.stop, it.step, it.i-1))
}
