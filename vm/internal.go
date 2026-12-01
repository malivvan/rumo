package vm

import (
	"context"
	"fmt"
	"sync"

	"github.com/malivvan/rumo/vm/parser"
)

// MakeInstructionChecked encodes an opcode and its operands, validating the
// opcode, operand count and operand widths.
func MakeInstructionChecked(opcode parser.Opcode, operands ...int) ([]byte, error) {
	widths, ok := parser.OpcodeOperandWidths(opcode)
	if !ok {
		return nil, fmt.Errorf("%w: unknown opcode %d", ErrInvalidInstruction, opcode)
	}
	if len(operands) != len(widths) {
		return nil, fmt.Errorf("%w: opcode %d wants %d operands, got %d",
			ErrInvalidInstruction, opcode, len(widths), len(operands))
	}

	totalLen := 1
	for _, w := range widths {
		totalLen += w
	}
	instruction := make([]byte, totalLen)
	instruction[0] = opcode

	offset := 1
	for i, o := range operands {
		width := widths[i]
		switch width {
		case 1:
			if o < 0 || o > 0xFF {
				return nil, fmt.Errorf("%w: operand %d=%d does not fit in 1 byte",
					ErrInvalidInstruction, i, o)
			}
			instruction[offset] = byte(o)
		case 2:
			if o < 0 || o > 0xFFFF {
				return nil, fmt.Errorf("%w: operand %d=%d does not fit in 2 bytes",
					ErrInvalidInstruction, i, o)
			}
			instruction[offset] = byte(o >> 8)
			instruction[offset+1] = byte(o)
		default:
			return nil, fmt.Errorf("%w: unsupported operand width %d", ErrInvalidInstruction, width)
		}
		offset += width
	}
	return instruction, nil
}

// MakeInstruction returns a bytecode for an opcode and the operands.
//
// It panics with ErrInvalidInstruction on programmer error. Compiler paths
// that consume untrusted source must use MakeInstructionChecked instead.
func MakeInstruction(opcode parser.Opcode, operands ...int) []byte {
	instruction, err := MakeInstructionChecked(opcode, operands...)
	if err != nil {
		panic(err)
	}
	return instruction
}

// FormatInstructions returns string representation of bytecode instructions.
func FormatInstructions(b []byte, posOffset int) []string {
	var out []string

	i := 0
	for i < len(b) {
		op := parser.Opcode(b[i])
		operands, read, err := parser.ReadOperandsChecked(op, b[i+1:])
		if err != nil {
			out = append(out, fmt.Sprintf("%04d %-7s <invalid: %v>",
				posOffset+i, "?", err))
			break
		}

		switch len(operands) {
		case 0:
			out = append(out, fmt.Sprintf("%04d %-7s",
				posOffset+i, parser.OpcodeNames[op]))
		case 1:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d",
				posOffset+i, parser.OpcodeNames[op], operands[0]))
		case 2:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d %-5d",
				posOffset+i, parser.OpcodeNames[op],
				operands[0], operands[1]))
		}
		i += 1 + read
	}
	return out
}

// FormatInstructionsChecked is like FormatInstructions but returns an error for
// malformed instruction streams.
func FormatInstructionsChecked(b []byte, posOffset int) ([]string, error) {
	var out []string
	i := 0
	for i < len(b) {
		op := parser.Opcode(b[i])
		operands, read, err := parser.ReadOperandsChecked(op, b[i+1:])
		if err != nil {
			return nil, fmt.Errorf("instruction at %d: %w", posOffset+i, err)
		}
		switch len(operands) {
		case 0:
			out = append(out, fmt.Sprintf("%04d %-7s",
				posOffset+i, parser.OpcodeNames[op]))
		case 1:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d",
				posOffset+i, parser.OpcodeNames[op], operands[0]))
		case 2:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d %-5d",
				posOffset+i, parser.OpcodeNames[op],
				operands[0], operands[1]))
		}
		i += 1 + read
	}
	return out, nil
}

// CloneFileSet deep-copies a parser source file set.
func (b *Bytecode) Clone() *Bytecode {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	clone := &Bytecode{
		FileSet:      parser.CloneFileSet(b.FileSet),
		MainFunction: cloneCompiledFunction(b.MainFunction, make(map[Object]Object)),
		Embeds:       append([]EmbedFile(nil), b.Embeds...),
	}
	if b.IsVerified() {
		clone.MarkVerified()
	}
	if b.Constants != nil {
		clone.Constants = make([]Object, len(b.Constants))
		memo := make(map[Object]Object)
		for i, c := range b.Constants {
			clone.Constants[i] = cloneObject(c, memo)
		}
	}
	return clone
}

// ShallowClone returns a clone that shares the immutable compiled code with b
// (instructions, source maps, function metadata and the file set) while giving
// the caller independent closure cells and mutable constants. This is the
// cheap clone used by Program.Clone; use Clone when a fully independent copy
// is required (e.g. handing bytecode to external callers or serialization).
func (b *Bytecode) ShallowClone() *Bytecode {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	memo := make(map[Object]Object)
	clone := &Bytecode{
		FileSet:      b.FileSet,
		MainFunction: shallowCloneCompiledFunction(b.MainFunction, memo),
		Embeds:       append([]EmbedFile(nil), b.Embeds...),
	}
	if b.IsVerified() {
		clone.MarkVerified()
	}
	if b.Constants != nil {
		clone.Constants = make([]Object, len(b.Constants))
		for i, c := range b.Constants {
			switch v := c.(type) {
			case *CompiledFunction:
				clone.Constants[i] = shallowCloneCompiledFunction(v, memo)
			case *Array, *Map, *StructInstance, *Bytes:
				// Mutable payloads must not be shared between clones.
				clone.Constants[i] = cloneObject(v, memo)
			default:
				clone.Constants[i] = c
			}
		}
	}
	return clone
}

// shallowCloneCompiledFunction copies a compiled function's identity and
// closure cells while sharing its read-only instructions and source map.
func shallowCloneCompiledFunction(fn *CompiledFunction, memo map[Object]Object) *CompiledFunction {
	if fn == nil {
		return nil
	}
	if existing, ok := memo[fn]; ok {
		return existing.(*CompiledFunction)
	}
	cp := &CompiledFunction{
		Instructions:  fn.Instructions,
		NumLocals:     fn.NumLocals,
		NumParameters: fn.NumParameters,
		VarArgs:       fn.VarArgs,
		SourceMap:     fn.SourceMap,
		Free:          make([]*ObjectPtr, len(fn.Free)),
		ModulePath:    fn.ModulePath,
	}
	memo[fn] = cp
	for i, cell := range fn.Free {
		if cell == nil {
			continue
		}
		cp.Free[i] = cloneObject(cell, memo).(*ObjectPtr)
	}
	return cp
}

func cloneCompiledFunction(fn *CompiledFunction, memo map[Object]Object) *CompiledFunction {
	if fn == nil {
		return nil
	}
	if existing, ok := memo[fn]; ok {
		return existing.(*CompiledFunction)
	}
	cp := &CompiledFunction{
		Instructions:  append([]byte(nil), fn.Instructions...),
		NumLocals:     fn.NumLocals,
		NumParameters: fn.NumParameters,
		VarArgs:       fn.VarArgs,
		SourceMap:     make(map[int]parser.Pos, len(fn.SourceMap)),
		Free:          make([]*ObjectPtr, len(fn.Free)),
		ModulePath:    fn.ModulePath,
	}
	memo[fn] = cp
	for k, v := range fn.SourceMap {
		cp.SourceMap[k] = v
	}
	for i, cell := range fn.Free {
		if cell == nil {
			continue
		}
		cp.Free[i] = cloneObject(cell, memo).(*ObjectPtr)
	}
	return cp
}

func cloneObject(o Object, memo map[Object]Object) Object {
	if o == nil {
		return nil
	}
	if existing, ok := memo[o]; ok {
		return existing
	}
	switch v := o.(type) {
	case *CompiledFunction:
		return cloneCompiledFunction(v, memo)
	case *Array:
		v.mu.RLock()
		values := append([]Object(nil), v.Value...)
		frozen := v.Frozen
		v.mu.RUnlock()
		cp := &Array{Value: make([]Object, len(values)), Frozen: frozen}
		memo[o] = cp
		for i, e := range values {
			cp.Value[i] = cloneObject(e, memo)
		}
		return cp
	case *Map:
		v.mu.RLock()
		values := make(map[string]Object, len(v.Value))
		for k, e := range v.Value {
			values[k] = e
		}
		frozen := v.Frozen
		mod := v.moduleName
		v.mu.RUnlock()
		cp := &Map{Value: make(map[string]Object, len(values)), Frozen: frozen, moduleName: mod}
		memo[o] = cp
		for k, e := range values {
			cp.Value[k] = cloneObject(e, memo)
		}
		return cp
	case *StructInstance:
		v.mu.RLock()
		values := make(map[string]Object, len(v.Values))
		for k, e := range v.Values {
			values[k] = e
		}
		frozen := v.Frozen
		v.mu.RUnlock()
		cp := &StructInstance{Type: v.Type, Values: make(map[string]Object, len(values)), Frozen: frozen}
		memo[o] = cp
		for k, e := range values {
			cp.Values[k] = cloneObject(e, memo)
		}
		return cp
	case *ObjectPtr:
		cp := &ObjectPtr{}
		memo[o] = cp
		if v.Value != nil {
			val := cloneObject(*v.Value, memo)
			cp.Value = &val
		}
		return cp
	case *Error:
		cp := &Error{}
		memo[o] = cp
		cp.Value = cloneObject(v.Value, memo)
		return cp
	case *RangeObject:
		cp := *v
		memo[o] = &cp
		return &cp
	case *UserType:
		cp := *v
		cp.Fields = append([]string(nil), v.Fields...)
		cp.FieldTypes = append([]string(nil), v.FieldTypes...)
		cp.Params = append([]string(nil), v.Params...)
		cp.ParamTypes = append([]string(nil), v.ParamTypes...)
		memo[o] = &cp
		return &cp
	case *Bytes:
		cp := &Bytes{Value: append([]byte(nil), v.Value...)}
		memo[o] = cp
		return cp
	default:
		cp := o.Copy()
		if cp == nil {
			return o
		}
		memo[o] = cp
		return cp
	}
}

// CallFunc invokes a rumo callback (compiled or builtin). For
// CompiledFunction values it extracts the parent VM from ctx, creates a
// shallow clone, and runs the function on the clone. For every other
// callable Object it falls back to Object.Call().
func CallFunc(ctx context.Context, fn Object, args ...Object) (Object, error) {
	if fn == nil {
		return nil, fmt.Errorf("cannot call nil function")
	}
	if cfn, ok := fn.(*CompiledFunction); ok {
		cfn = isolateClosureFree(cfn)
		parentVM, ok := VMFromContext(ctx)
		if !ok {
			return nil, fmt.Errorf("no VM in context to run compiled function")
		}
		clone := parentVM.ShallowClone()
		// Register the clone with the parent so that parentVM.Abort()
		// reaches this callback too (mirrors the routineVM pattern in
		// routine.go).
		if _, err := parentVM.addChild(clone, nil); err != nil {
			return nil, err
		}
		defer parentVM.delChild(clone, 0)
		return clone.RunCompiled(cfn, args...)
	}
	return fn.Call(ctx, args...)
}

// CountAllocs returns a conservative count of the object allocations reachable
// from o. It is used to charge aggregate values returned by builtins against
// MaxAllocs. Cycles are counted once.
func CountAllocs(o Object) int64 {
	seen := make(map[Object]bool)
	var count func(Object) int64
	count = func(o Object) int64 {
		if o == nil {
			return 1
		}
		if seen[o] {
			return 0
		}
		seen[o] = true

		n := int64(1)
		switch v := o.(type) {
		case *Array:
			v.mu.RLock()
			values := append([]Object(nil), v.Value...)
			v.mu.RUnlock()
			for _, e := range values {
				n += count(e)
			}
		case *Map:
			v.mu.RLock()
			values := make([]Object, 0, len(v.Value))
			for _, e := range v.Value {
				values = append(values, e)
			}
			v.mu.RUnlock()
			for _, e := range values {
				n += count(e)
			}
		case *StructInstance:
			v.mu.RLock()
			values := make([]Object, 0, len(v.Values))
			for _, e := range v.Values {
				values = append(values, e)
			}
			v.mu.RUnlock()
			for _, e := range values {
				n += count(e)
			}
		case *Error:
			n += count(v.Value)
		case *ObjectPtr:
			if v.Value != nil {
				n += count(*v.Value)
			}
		}
		return n
	}
	return count(o)
}

// AggregateCost returns the top-level allocation cost of an aggregate without
// walking its elements. It is used for cheap per-builtin-call accounting.
// isAggregateObject reports whether o is a container whose allocation cost can
// exceed one object. Scalars are always charged exactly one.
func isAggregateObject(o Object) bool {
	switch o.(type) {
	case *Array, *Map, *StructInstance, *Bytes:
		return true
	}
	return false
}

func AggregateCost(o Object) int64 {
	if o == nil {
		return 1
	}
	switch v := o.(type) {
	case *Array:
		v.mu.RLock()
		n := int64(len(v.Value))
		v.mu.RUnlock()
		return 1 + n
	case *Map:
		v.mu.RLock()
		n := int64(len(v.Value))
		v.mu.RUnlock()
		return 1 + n
	case *StructInstance:
		v.mu.RLock()
		n := int64(len(v.Values))
		v.mu.RUnlock()
		return 1 + n
	case *Bytes:
		return 1
	default:
		return 1
	}
}

// Importable interface represents importable module instance.
type Importable interface {
	// Import should return either an Object or module source code ([]byte).
	Import(moduleName string) (interface{}, error)
}

// ModuleMap represents a set of named modules. Use NewModuleMap to create a
// new module map. It is safe for concurrent use: reads and writes are
// guarded by an internal RWMutex, so an embedder may keep registering
// modules while compiled programs are being loaded.
type ModuleMap struct {
	mu sync.RWMutex
	m  map[string]Importable
}

// NewModuleMap creates a new module map.
func NewModuleMap() *ModuleMap {
	return &ModuleMap{
		m: make(map[string]Importable),
	}
}

// Add adds an import module.
func (m *ModuleMap) Add(name string, module Importable) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[name] = module
}

// AddBuiltinModule adds a builtin module.
func (m *ModuleMap) AddBuiltinModule(name string, attrs map[string]Object) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[name] = &BuiltinModule{Attrs: attrs}
}

// AddSourceModule adds a source module.
func (m *ModuleMap) AddSourceModule(name string, src []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[name] = &SourceModule{Src: src}
}

// Remove removes a named module.
func (m *ModuleMap) Remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, name)
}

// Get returns an import module identified by name. It returns if the name is
// not found.
func (m *ModuleMap) Get(name string) Importable {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.m[name]
}

// GetBuiltinModule returns a builtin module identified by name. It returns
// if the name is not found or the module is not a builtin module.
func (m *ModuleMap) GetBuiltinModule(name string) *BuiltinModule {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mod, _ := m.m[name].(*BuiltinModule)
	return mod
}

// GetSourceModule returns a source module identified by name. It returns if
// the name is not found or the module is not a source module.
func (m *ModuleMap) GetSourceModule(name string) *SourceModule {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mod, _ := m.m[name].(*SourceModule)
	return mod
}

// Copy creates a copy of the module map.
func (m *ModuleMap) Copy() *ModuleMap {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c := &ModuleMap{
		m: make(map[string]Importable),
	}
	for name, mod := range m.m {
		c.m[name] = mod
	}
	return c
}

// Each iterates over all named modules and applies the given function to each of them.
func (m *ModuleMap) Each(f func(name string, mod Importable)) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for name, mod := range m.m {
		f(name, mod)
	}
}

// Len returns the number of named modules.
func (m *ModuleMap) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.m)
}

// AddMap adds named modules from another module map.
func (m *ModuleMap) AddMap(o *ModuleMap) {
	o.mu.RLock()
	m.mu.Lock()
	for name, mod := range o.m {
		m.m[name] = mod
	}
	m.mu.Unlock()
	o.mu.RUnlock()
}

// SourceModule is an importable module that's written in vm.
type SourceModule struct {
	Src []byte
}

// Import returns a module source code.
func (m *SourceModule) Import(_ string) (interface{}, error) {
	return m.Src, nil
}

// Iterator represents an iterator for underlying data type.
type Iterator interface {
	Object

	// Next returns true if there are more elements to iterate.
	Next() bool

	// Key returns the key or index value of the current element.
	Key() Object

	// Value returns the value of the current element.
	Value() Object
}

// ArrayIterator is an iterator for an array.
type ArrayIterator struct {
	ObjectImpl
	v []Object
	i int
	l int
}

// TypeName returns the name of the type.
func (i *ArrayIterator) TypeName() string {
	return "array-iterator"
}

func (i *ArrayIterator) String() string {
	return "<array-iterator>"
}

// IsFalsy returns true if the value of the type is falsy.
func (i *ArrayIterator) IsFalsy() bool {
	return true
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (i *ArrayIterator) Equals(Object) bool {
	return false
}

// Copy returns a copy of the type.
func (i *ArrayIterator) Copy() Object {
	return &ArrayIterator{v: i.v, i: i.i, l: i.l}
}

// Next returns true if there are more elements to iterate.
func (i *ArrayIterator) Next() bool {
	i.i++
	return i.i <= i.l
}

// Key returns the key or index value of the current element.
func (i *ArrayIterator) Key() Object {
	return NewInt(int64(i.i - 1))
}

// Value returns the value of the current element.
func (i *ArrayIterator) Value() Object {
	return i.v[i.i-1]
}

// BytesIterator represents an iterator for a string.
type BytesIterator struct {
	ObjectImpl
	v []byte
	i int
	l int
}

// TypeName returns the name of the type.
func (i *BytesIterator) TypeName() string {
	return "bytes-iterator"
}

func (i *BytesIterator) String() string {
	return "<bytes-iterator>"
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (i *BytesIterator) Equals(Object) bool {
	return false
}

// Copy returns a copy of the type.
func (i *BytesIterator) Copy() Object {
	return &BytesIterator{v: i.v, i: i.i, l: i.l}
}

// Next returns true if there are more elements to iterate.
func (i *BytesIterator) Next() bool {
	i.i++
	return i.i <= i.l
}

// Key returns the key or index value of the current element.
func (i *BytesIterator) Key() Object {
	return NewInt(int64(i.i - 1))
}

// Value returns the value of the current element.
func (i *BytesIterator) Value() Object {
	return NewInt(int64(i.v[i.i-1]))
}

// MapIterator represents an iterator for the map.
type MapIterator struct {
	ObjectImpl
	k []string
	s []Object // snapshot of values, parallel to k
	i int
	l int
}

// TypeName returns the name of the type.
func (i *MapIterator) TypeName() string {
	return "map-iterator"
}

func (i *MapIterator) String() string {
	return "<map-iterator>"
}

// IsFalsy returns true if the value of the type is falsy.
func (i *MapIterator) IsFalsy() bool {
	return true
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (i *MapIterator) Equals(Object) bool {
	return false
}

// Copy returns a copy of the type.
func (i *MapIterator) Copy() Object {
	return &MapIterator{k: i.k, s: i.s, i: i.i, l: i.l}
}

// Next returns true if there are more elements to iterate.
func (i *MapIterator) Next() bool {
	i.i++
	return i.i <= i.l
}

// Key returns the key or index value of the current element.
func (i *MapIterator) Key() Object {
	k := i.k[i.i-1]
	return &String{Value: k}
}

// Value returns the value of the current element.
func (i *MapIterator) Value() Object {
	return i.s[i.i-1]
}

// StringIterator represents an iterator for a string.
type StringIterator struct {
	ObjectImpl
	v []rune
	i int
	l int
}

// TypeName returns the name of the type.
func (i *StringIterator) TypeName() string {
	return "string-iterator"
}

func (i *StringIterator) String() string {
	return "<string-iterator>"
}

// IsFalsy returns true if the value of the type is falsy.
func (i *StringIterator) IsFalsy() bool {
	return true
}

// Equals returns true if the value of the type is equal to the value of
// another object.
func (i *StringIterator) Equals(Object) bool {
	return false
}

// Copy returns a copy of the type.
func (i *StringIterator) Copy() Object {
	return &StringIterator{v: i.v, i: i.i, l: i.l}
}

// Next returns true if there are more elements to iterate.
func (i *StringIterator) Next() bool {
	i.i++
	return i.i <= i.l
}

// Key returns the key or index value of the current element.
func (i *StringIterator) Key() Object {
	return NewInt(int64(i.i - 1))
}

// Value returns the value of the current element.
func (i *StringIterator) Value() Object {
	return &Char{Value: i.v[i.i-1]}
}
