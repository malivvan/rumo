package vm

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/malivvan/rumo/vm/token"
)

// UserTypeKind identifies the form of a user-defined type.
type UserTypeKind int

const (
	// UserTypeStruct is declared with `type X struct { ... }`.
	UserTypeStruct UserTypeKind = iota + 1
	// UserTypeFunc is declared with `type X func(...)`.
	UserTypeFunc
	// UserTypeValue is declared with `type X Name` (alias / named value type).
	UserTypeValue
)

// UserType is the runtime representation of a user-defined type introduced by
// a `type` statement.
//
// A UserType is a callable value; invoking it constructs a value of the
// declared type:
//
//   - struct: returns a *StructInstance whose fields are initialised from
//     positional or keyword arguments, each value validated against the
//     declared field type.
//   - func:   wraps the given callable so subsequent invocations validate
//     their arguments (and return value) against the declared signature.
//   - value:  delegates to the underlying built-in converter (int, float,
//     string, bool, bytes, array, map, ...).
type UserType struct {
	ObjectImpl

	Name string
	Kind UserTypeKind

	// Struct metadata (UserTypeStruct). FieldTypes is parallel to Fields.
	Fields     []string
	FieldTypes []string

	// Func metadata (UserTypeFunc). ParamTypes is parallel to Params.
	Params     []string // parameter names (may be empty strings for unnamed)
	ParamTypes []string
	VarArgs    bool
	NumParams  int    // number of fixed parameters (excluding the varargs slot)
	Result     string // return type name; "" = no return

	// Value metadata (UserTypeValue). Underlying is the name of the base
	// type (e.g. "int", "string"). The converter is resolved lazily.
	Underlying string
}

// userTypeRegistry maps a user-declared type name to its runtime UserType.
// Type names are process-global (like builtin names), so the registry is
// package-level and survives across Program instances. The compiler registers
// every `type` declaration and the object codec registers decoded types.
var userTypeRegistry sync.Map // map[string]*UserType

// registerUserType records the runtime object for a declared type name. The
// latest registration wins; type names are a global namespace in rumo.
func registerUserType(ut *UserType) {
	if ut == nil || ut.Name == "" {
		return
	}
	userTypeRegistry.Store(ut.Name, ut)
}

// lookupUserType returns the registered UserType for name.
func lookupUserType(name string) (*UserType, bool) {
	v, ok := userTypeRegistry.Load(name)
	if !ok {
		return nil, false
	}
	return v.(*UserType), true
}

// userMethodTables maps a UserType to its runtime method table. Methods are
// registered when a method declaration executes; the table is shared by every
// instance (and by clones that share the type object) and guarded for
// concurrent runs.
var userMethodTables sync.Map // map[*UserType]*methodTable

type methodTable struct {
	mu      sync.RWMutex
	methods map[string]Object
}

// registerUserMethod records a method on a struct type. Field collisions are
// rejected; re-registration (for example when a Program is run again) replaces
// the entry.
func registerUserMethod(ut *UserType, name string, fn Object) error {
	if ut == nil || ut.Kind != UserTypeStruct {
		return fmt.Errorf("methods are only supported on struct types")
	}
	for _, f := range ut.Fields {
		if f == name {
			return fmt.Errorf("type %s: method %q collides with a field", ut.Name, name)
		}
	}
	tbl, _ := userMethodTables.LoadOrStore(ut, &methodTable{methods: make(map[string]Object)})
	t := tbl.(*methodTable)
	t.mu.Lock()
	t.methods[name] = fn
	t.mu.Unlock()
	return nil
}

// lookupUserMethod returns the registered method fn for name, if any.
func lookupUserMethod(ut *UserType, name string) (Object, bool) {
	tbl, ok := userMethodTables.Load(ut)
	if !ok {
		return nil, false
	}
	t := tbl.(*methodTable)
	t.mu.RLock()
	fn, ok := t.methods[name]
	t.mu.RUnlock()
	return fn, ok
}

// bindMethod returns a callable that invokes a method with the receiver as the
// implicit first argument.
func bindMethod(recv *StructInstance, name string, fn Object) Object {
	return &BuiltinFunction{
		Name: recv.TypeName() + "." + name,
		Value: func(ctx context.Context, args ...Object) (Object, error) {
			callArgs := make([]Object, 0, len(args)+1)
			callArgs = append(callArgs, recv)
			callArgs = append(callArgs, args...)
			return CallFunc(ctx, fn, callArgs...)
		},
	}
}

// TypeName returns the name of the type.
func (t *UserType) TypeName() string {
	switch t.Kind {
	case UserTypeStruct:
		return "type:struct:" + t.Name
	case UserTypeFunc:
		return "type:func:" + t.Name
	case UserTypeValue:
		return "type:value:" + t.Name
	}
	return "type:" + t.Name
}

func (t *UserType) String() string {
	switch t.Kind {
	case UserTypeStruct:
		var parts []string
		for i, f := range t.Fields {
			parts = append(parts, f+" "+t.FieldTypes[i])
		}
		return "type " + t.Name + " struct { " + strings.Join(parts, "; ") + " }"
	case UserTypeFunc:
		return "type " + t.Name + " " + t.funcSignature()
	case UserTypeValue:
		return "type " + t.Name + " " + t.Underlying
	}
	return "type " + t.Name
}

// funcSignature returns the `func(...) R` form for UserTypeFunc.
func (t *UserType) funcSignature() string {
	parts := make([]string, len(t.Params))
	for i, p := range t.Params {
		typ := t.ParamTypes[i]
		if t.VarArgs && i == len(t.Params)-1 {
			typ = "..." + typ
		}
		if p == "" {
			parts[i] = typ
		} else {
			parts[i] = p + " " + typ
		}
	}
	sig := "func(" + strings.Join(parts, ", ") + ")"
	if t.Result != "" {
		sig += " " + t.Result
	}
	return sig
}

// Copy returns the same UserType. Type definitions are immutable, so sharing
// is safe.
func (t *UserType) Copy() Object { return t }

// Equals returns true if both receivers refer to the same UserType.
func (t *UserType) Equals(x Object) bool {
	other, ok := x.(*UserType)
	return ok && other == t
}

// IsFalsy - a type is never falsy.
func (t *UserType) IsFalsy() bool { return false }

// CanCall allows the VM to dispatch to this object via OpCall.
func (t *UserType) CanCall() bool { return true }

// Call constructs a value of this type from the given arguments.
func (t *UserType) Call(ctx context.Context, args ...Object) (Object, error) {
	switch t.Kind {
	case UserTypeStruct:
		return t.callStruct(args)
	case UserTypeFunc:
		return t.callFunc(args)
	case UserTypeValue:
		return t.callValue(ctx, args)
	}
	return nil, fmt.Errorf("type %q: invalid kind", t.Name)
}

func (t *UserType) callStruct(args []Object) (Object, error) {
	inst := &StructInstance{
		Type:   t,
		Values: make(map[string]Object, len(t.Fields)),
	}
	// Keyword-style construction: a single map maps field -> value.
	if len(args) == 1 {
		switch m := args[0].(type) {
		case *Map:
			m.mu.RLock()
			defer m.mu.RUnlock()
			return t.fillFromMap(inst, m.Value)
		}
	}

	if len(args) > len(t.Fields) {
		return nil, fmt.Errorf("type %s: too many arguments (want %d, got %d)",
			t.Name, len(t.Fields), len(args))
	}

	// Positional initialisation with zero-filling.
	for i, name := range t.Fields {
		declared := t.FieldTypes[i]
		if i < len(args) {
			v, err := coerceToDeclared(t.Name+"."+name, declared, args[i])
			if err != nil {
				return nil, err
			}
			inst.Values[name] = v
		} else {
			inst.Values[name] = zeroForType(declared)
		}
	}
	return inst, nil
}

func (t *UserType) fillFromMap(inst *StructInstance, src map[string]Object) (Object, error) {
	// Fields not mentioned in src take their zero value.
	for i, name := range t.Fields {
		if v, ok := src[name]; ok {
			vv, err := coerceToDeclared(t.Name+"."+name, t.FieldTypes[i], v)
			if err != nil {
				return nil, err
			}
			inst.Values[name] = vv
		} else {
			inst.Values[name] = zeroForType(t.FieldTypes[i])
		}
	}
	// Reject keys that do not correspond to any field.
	known := make(map[string]struct{}, len(t.Fields))
	for _, f := range t.Fields {
		known[f] = struct{}{}
	}
	for k := range src {
		if _, ok := known[k]; !ok {
			return nil, fmt.Errorf("type %s: unknown field %q", t.Name, k)
		}
	}
	return inst, nil
}

func (t *UserType) callFunc(args []Object) (Object, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("type %s: expected exactly 1 argument (a callable), got %d",
			t.Name, len(args))
	}
	fn := args[0]
	if !fn.CanCall() {
		return nil, fmt.Errorf("type %s: argument is not callable (%s)", t.Name, fn.TypeName())
	}
	// Validate declared arity against known callables.
	if cf, ok := fn.(*CompiledFunction); ok {
		if t.VarArgs {
			if cf.NumParameters < t.NumParams {
				return nil, fmt.Errorf("type %s: callable takes %d parameter(s), want at least %d",
					t.Name, cf.NumParameters, t.NumParams)
			}
		} else {
			want := t.NumParams
			if cf.VarArgs {
				if cf.NumParameters-1 > want {
					return nil, fmt.Errorf("type %s: callable fixed arity %d exceeds declared %d",
						t.Name, cf.NumParameters-1, want)
				}
			} else if cf.NumParameters != want {
				return nil, fmt.Errorf("type %s: callable takes %d parameter(s), want %d",
					t.Name, cf.NumParameters, want)
			}
		}
	}
	// Return a wrapper that validates argument (and return) types on every
	// invocation. The wrapper is a regular BuiltinFunction so it integrates
	// with the VM's existing dispatch machinery.
	typ := t
	return &BuiltinFunction{
		Name:     t.Name,
		userType: t,
		Value: func(ctx context.Context, callArgs ...Object) (Object, error) {
			if err := typ.validateCallArgs(callArgs); err != nil {
				return nil, err
			}
			res, err := CallFunc(ctx, fn, callArgs...)
			if err != nil {
				return nil, err
			}
			if res == nil {
				res = UndefinedValue
			}
			if typ.Result != "" {
				if !isOfType(typ.Result, res) {
					return nil, fmt.Errorf("type %s: return value type mismatch: want %s, got %s",
						typ.Name, typ.Result, res.TypeName())
				}
			}
			return res, nil
		},
	}, nil
}

func (t *UserType) validateCallArgs(args []Object) error {
	if t.VarArgs {
		if len(args) < t.NumParams {
			return fmt.Errorf("type %s: not enough arguments: want at least %d, got %d",
				t.Name, t.NumParams, len(args))
		}
		for i := 0; i < t.NumParams; i++ {
			if !isOfType(t.ParamTypes[i], args[i]) {
				return fmt.Errorf("type %s: arg %d (%s) type mismatch: want %s, got %s",
					t.Name, i, paramLabel(t.Params, i), t.ParamTypes[i], args[i].TypeName())
			}
		}
		tailType := t.ParamTypes[t.NumParams]
		for i := t.NumParams; i < len(args); i++ {
			if !isOfType(tailType, args[i]) {
				return fmt.Errorf("type %s: varargs element %d type mismatch: want %s, got %s",
					t.Name, i-t.NumParams, tailType, args[i].TypeName())
			}
		}
		return nil
	}

	if len(args) != t.NumParams {
		return fmt.Errorf("type %s: want %d argument(s), got %d",
			t.Name, t.NumParams, len(args))
	}
	for i := 0; i < t.NumParams; i++ {
		if !isOfType(t.ParamTypes[i], args[i]) {
			return fmt.Errorf("type %s: arg %d (%s) type mismatch: want %s, got %s",
				t.Name, i, paramLabel(t.Params, i), t.ParamTypes[i], args[i].TypeName())
		}
	}
	return nil
}

func paramLabel(names []string, i int) string {
	if i < len(names) && names[i] != "" {
		return names[i]
	}
	return fmt.Sprintf("#%d", i)
}

func (t *UserType) callValue(ctx context.Context, args []Object) (Object, error) {
	// Named collection types (`type Names []string`) validate and adopt their
	// argument; a call with no arguments yields the empty typed collection.
	if isCollectionTypeName(t.Underlying) {
		switch len(args) {
		case 0:
			return zeroForType(t.Underlying), nil
		case 1:
			return coerceTo("type "+t.Name, t.Underlying, args[0])
		default:
			return nil, ErrWrongNumArguments
		}
	}
	conv, ok := valueTypeConverter(t.Underlying)
	if !ok {
		return nil, fmt.Errorf("type %s: unknown underlying type %q", t.Name, t.Underlying)
	}
	return conv(ctx, args...)
}

// valueTypeConverter resolves a named underlying type to its built-in
// conversion function. The returned callable has the same semantics as the
// homonymous builtin - `int`, `float`, `string`, etc.
func valueTypeConverter(name string) (CallableFunc, bool) {
	switch name {
	case "int":
		return builtinInt, true
	case "int8":
		return builtinInt8, true
	case "int16":
		return builtinInt16, true
	case "int64":
		return builtinInt64, true
	case "uint":
		return builtinUint, true
	case "uint8":
		return builtinUint8, true
	case "uint16":
		return builtinUint16, true
	case "uint64":
		return builtinUint64, true
	case "byte":
		return builtinByte, true
	case "bool":
		return builtinBool, true
	case "float", "float32":
		return builtinFloat32, true
	case "float64", "double":
		return builtinFloat64, true
	case "char", "rune":
		return builtinChar, true
	case "string":
		return builtinString, true
	case "bytes":
		return builtinBytes, true
	case "error":
		return builtinError, true
	case "array":
		return builtinArray, true
	case "map":
		return builtinMap, true
	}
	return nil, false
}

// arrayElemTypeOf splits a typed array name (`[]int`, `[][]string`) into its
// element type name. The bool is false for non-array type names.
func arrayElemTypeOf(typeName string) (string, bool) {
	if !strings.HasPrefix(typeName, "[]") {
		return "", false
	}
	return typeName[2:], true
}

// mapTypesOf splits a typed map name (`map[string]int`) into its key and
// element type names. Keys are always `string` in rumo; the compiler rejects
// any other key type, so the caller only sees well-formed names here.
func mapTypesOf(typeName string) (key, elem string, ok bool) {
	if !strings.HasPrefix(typeName, "map[") {
		return "", "", false
	}
	rest := typeName[4:]
	i := strings.IndexByte(rest, ']')
	if i < 0 {
		return "", "", false
	}
	return rest[:i], rest[i+1:], true
}

// isCollectionTypeName reports whether name denotes a typed collection.
func isCollectionTypeName(name string) bool {
	if _, ok := arrayElemTypeOf(name); ok {
		return true
	}
	_, _, ok := mapTypesOf(name)
	return ok
}

// adoptTypedCollection validates v against a collection type name and records
// the declared element types on the container, so later writes are checked
// too. Containers are adopted (the same object is returned); this matches
// rumo's reference semantics and avoids copying.
func adoptTypedCollection(subject, typeName string, v Object) (Object, error) {
	if elemType, ok := arrayElemTypeOf(typeName); ok {
		arr, ok := v.(*Array)
		if !ok {
			return nil, fmt.Errorf("%s: type mismatch: want %s, got %s",
				subject, typeName, v.TypeName())
		}
		if err := validateArrayElements(typeName, elemType, arr); err != nil {
			return nil, fmt.Errorf("%s: %w", subject, err)
		}
		arr.setElemType(elemType)
		return arr, nil
	}
	if keyType, elemType, ok := mapTypesOf(typeName); ok {
		m, ok := v.(*Map)
		if !ok {
			return nil, fmt.Errorf("%s: type mismatch: want %s, got %s",
				subject, typeName, v.TypeName())
		}
		if keyType != "string" {
			return nil, fmt.Errorf("%s: type mismatch: want %s, got map", subject, typeName)
		}
		if err := validateMapElements(typeName, elemType, m); err != nil {
			return nil, fmt.Errorf("%s: %w", subject, err)
		}
		m.setTypes(keyType, elemType)
		return m, nil
	}
	return nil, fmt.Errorf("%s: type mismatch: want %s, got %s",
		subject, typeName, v.TypeName())
}

// validateArrayElements reports the first element that does not match
// elemType. Elements are read under the array lock.
func validateArrayElements(typeName, elemType string, arr *Array) error {
	arr.mu.RLock()
	snap := append([]Object(nil), arr.Value...)
	arr.mu.RUnlock()
	for i, elem := range snap {
		if !isOfType(elemType, elem) {
			return fmt.Errorf("%s: element %d: type mismatch: want %s, got %s",
				typeName, i, elemType, elem.TypeName())
		}
	}
	return nil
}

// validateMapElements reports the first value that does not match elemType.
func validateMapElements(typeName, elemType string, m *Map) error {
	m.mu.RLock()
	snap := make(map[string]Object, len(m.Value))
	for k, v := range m.Value {
		snap[k] = v
	}
	m.mu.RUnlock()
	for _, k := range sortedKeys(snap) {
		v := snap[k]
		if !isOfType(elemType, v) {
			return fmt.Errorf("%s: key %q: type mismatch: want %s, got %s",
				typeName, k, elemType, v.TypeName())
		}
	}
	return nil
}

// sortedKeys returns the keys of m in deterministic order so validation
// errors are stable across runs.
func sortedKeys(m map[string]Object) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// coerceToDeclared ensures that v is acceptable for a field/parameter of the
// given declared type. Values already of the declared type pass through.
// The special sentinel `undefined` is replaced with the declared zero value
// so that `Point({y: 2})` leaves `x` as `0` (for `x int`). Anything else is
// rejected with a precise error.
func coerceToDeclared(label, typeName string, v Object) (Object, error) {
	return coerceTo("field "+label, typeName, v)
}

// coerceTo is the shared implementation behind declared-type validation. The
// subject names what is being validated ("field Point.x", "variable", ...) so
// error messages stay precise.
func coerceTo(subject, typeName string, v Object) (Object, error) {
	if typeName == "" {
		return v, nil
	}
	if _, isUndef := v.(*Undefined); isUndef {
		return zeroForType(typeName), nil
	}
	if isCollectionTypeName(typeName) {
		return adoptTypedCollection(subject, typeName, v)
	}
	if isOfType(typeName, v) {
		return v, nil
	}
	return nil, fmt.Errorf("%s: type mismatch: want %s, got %s",
		subject, typeName, v.TypeName())
}

// isOfType returns true if v's runtime type matches the named declared type.
// Built-in names use the structural switch; declared user types are resolved
// through the process-global registry and checked strictly by identity.
func isOfType(typeName string, v Object) bool {
	return isOfTypeSeen(typeName, v, nil)
}

func isOfTypeSeen(typeName string, v Object, seen map[string]bool) bool {
	switch typeName {
	case "":
		return true
	case "int", "int64":
		_, ok := v.(*Int)
		return ok
	case "int8":
		_, ok := v.(*Int8)
		return ok
	case "int16":
		_, ok := v.(*Int16)
		return ok
	case "uint":
		_, ok := v.(*Uint)
		return ok
	case "uint8":
		_, ok := v.(*Uint8)
		return ok
	case "uint16":
		_, ok := v.(*Uint16)
		return ok
	case "uint64":
		_, ok := v.(*Uint64)
		return ok
	case "byte":
		_, ok := v.(*Byte)
		return ok
	case "bool":
		_, ok := v.(*Bool)
		return ok
	case "float", "float64", "double":
		_, ok := v.(*Float64)
		return ok
	case "float32":
		_, ok := v.(*Float32)
		return ok
	case "char", "rune":
		_, ok := v.(*Char)
		return ok
	case "string":
		_, ok := v.(*String)
		return ok
	case "bytes":
		_, ok := v.(*Bytes)
		return ok
	case "error":
		_, ok := v.(*Error)
		return ok
	case "array":
		_, ok := v.(*Array)
		return ok
	case "map":
		_, ok := v.(*Map)
		return ok
	case "undefined":
		_, ok := v.(*Undefined)
		return ok
	case "any", "object":
		return true
	}
	// Typed collections: the container kind and every element must match.
	if elemType, ok := arrayElemTypeOf(typeName); ok {
		arr, ok := v.(*Array)
		if !ok {
			return false
		}
		return validateArrayElements(typeName, elemType, arr) == nil
	}
	if keyType, elemType, ok := mapTypesOf(typeName); ok {
		if keyType != "string" {
			return false
		}
		m, ok := v.(*Map)
		if !ok {
			return false
		}
		return validateMapElements(typeName, elemType, m) == nil
	}
	// Typed function variables are declared with a `func(...) R` signature.
	// A wrapper created for the same signature carries it as its marker; host
	// callables without one are accepted (they are validated when called).
	if strings.HasPrefix(typeName, "func(") {
		return v.CanCall()
	}
	// Declared user types: strict identity by kind.
	if ut, ok := lookupUserType(typeName); ok {
		switch ut.Kind {
		case UserTypeStruct:
			si, ok := v.(*StructInstance)
			return ok && si.Type == ut
		case UserTypeFunc:
			fn, ok := v.(*BuiltinFunction)
			return ok && fn.userType == ut
		case UserTypeValue:
			if seen == nil {
				seen = make(map[string]bool)
			}
			if seen[typeName] {
				return false
			}
			seen[typeName] = true
			return isOfTypeSeen(ut.Underlying, v, seen)
		}
		return false
	}
	// Dotted names are host-provided external types the compiler treats
	// permissively. Anything else unknown is rejected.
	if strings.Contains(typeName, ".") {
		return true
	}
	return false
}

// zeroForType returns the Go-like zero value for a named declared type.
// Declared struct types recursively zero-fill their fields; unknown types
// default to undefined.
func zeroForType(typeName string) Object {
	return zeroForTypeSeen(typeName, nil)
}

func zeroForTypeSeen(typeName string, seen map[string]bool) Object {
	switch typeName {
	case "int", "int64":
		return &Int{}
	case "int8":
		return &Int8{}
	case "int16":
		return &Int16{}
	case "uint":
		return &Uint{}
	case "uint8":
		return &Uint8{}
	case "uint16":
		return &Uint16{}
	case "uint64":
		return &Uint64{}
	case "byte":
		return &Byte{}
	case "bool":
		return FalseValue
	case "float", "float64", "double":
		return &Float64{}
	case "float32":
		return &Float32{}
	case "char", "rune":
		return &Char{}
	case "string":
		return &String{}
	case "bytes":
		return &Bytes{}
	case "array":
		return &Array{}
	case "map":
		return &Map{Value: make(map[string]Object)}
	}
	if elemType, ok := arrayElemTypeOf(typeName); ok {
		return &Array{Value: []Object{}, elemType: elemType}
	}
	if keyType, elemType, ok := mapTypesOf(typeName); ok {
		return &Map{
			Value:    make(map[string]Object),
			keyType:  keyType,
			elemType: elemType,
		}
	}
	if ut, ok := lookupUserType(typeName); ok {
		switch ut.Kind {
		case UserTypeStruct:
			if seen == nil {
				seen = make(map[string]bool)
			}
			// A self-referential struct cannot be zero-filled infinitely.
			if seen[typeName] {
				return UndefinedValue
			}
			seen[typeName] = true
			inst := &StructInstance{
				Type:   ut,
				Values: make(map[string]Object, len(ut.Fields)),
			}
			for i, f := range ut.Fields {
				inst.Values[f] = zeroForTypeSeen(ut.FieldTypes[i], seen)
			}
			delete(seen, typeName)
			return inst
		}
	}
	if ut, ok := lookupUserType(typeName); ok {
		// Collection aliases (`type Names []string`) zero to the empty typed
		// collection; other value aliases keep their historical undefined zero
		// value, because materialising one would need its underlying
		// constructor at compile time.
		if ut.Kind == UserTypeValue && isCollectionTypeName(ut.Underlying) {
			if seen == nil {
				seen = make(map[string]bool)
			}
			if seen[typeName] {
				return UndefinedValue
			}
			seen[typeName] = true
			zero := zeroForTypeSeen(ut.Underlying, seen)
			delete(seen, typeName)
			return zero
		}
	}
	return UndefinedValue
}

// StructInstance is a single value of a user-defined struct type. It supports
// indexed access by field name (`.x` and `["x"]`), iteration over fields, and
// equality against other instances of the same type.
type StructInstance struct {
	ObjectImpl

	Type   *UserType
	mu     sync.RWMutex
	Values map[string]Object
	Frozen bool
}

// Freeze marks the struct instance as immutable.
func (s *StructInstance) Freeze() {
	s.mu.Lock()
	s.Frozen = true
	s.mu.Unlock()
}

// Melt makes the struct instance mutable again.
func (s *StructInstance) Melt() {
	s.mu.Lock()
	s.Frozen = false
	s.mu.Unlock()
}

// IsFrozen reports whether the struct instance has been Frozen.
func (s *StructInstance) IsFrozen() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Frozen
}

// TypeName returns the name of the type.
func (s *StructInstance) TypeName() string {
	if s.Type != nil {
		return s.Type.Name
	}
	return "struct"
}

func (s *StructInstance) String() string {
	return s.stringWithVisited(make(map[Object]bool))
}

func (s *StructInstance) stringWithVisited(vis map[Object]bool) string {
	key := Object(s)
	if vis[key] {
		return s.TypeName() + "{...}"
	}
	vis[key] = true
	defer delete(vis, key)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var parts []string
	if s.Type != nil {
		for _, f := range s.Type.Fields {
			parts = append(parts, fmt.Sprintf("%s: %s", f, elemString(s.Values[f], vis)))
		}
	} else {
		for k, v := range s.Values {
			parts = append(parts, fmt.Sprintf("%s: %s", k, elemString(v, vis)))
		}
	}
	name := "struct"
	if s.Type != nil {
		name = s.Type.Name
	}
	return name + "{" + strings.Join(parts, ", ") + "}"
}

// Copy returns a deep copy of the instance.
func (s *StructInstance) Copy() Object {
	return s.copyWithMemo(make(map[Object]Object))
}

func (s *StructInstance) copyWithMemo(memo map[Object]Object) Object {
	key := Object(s)
	if existing, ok := memo[key]; ok {
		return existing
	}
	s.mu.RLock()
	snap := make(map[string]Object, len(s.Values))
	for k, v := range s.Values {
		snap[k] = v
	}
	Frozen := s.Frozen
	s.mu.RUnlock()
	c := &StructInstance{Type: s.Type, Values: make(map[string]Object, len(snap)), Frozen: Frozen}
	memo[key] = c
	for k, v := range snap {
		c.Values[k] = copyElem(v, memo)
	}
	return c
}

// Equals returns true if s and x are instances of the same user type and
// every field compares equal.
func (s *StructInstance) Equals(x Object) bool {
	return s.equalsWithVisited(x, make(map[[2]Object]bool))
}

func (s *StructInstance) equalsWithVisited(xObj Object, vis map[[2]Object]bool) bool {
	other, ok := xObj.(*StructInstance)
	if !ok {
		return false
	}
	if s.Type != other.Type {
		return false
	}
	sPtr := Object(s)
	oPtr := Object(other)
	pairKey := [2]Object{sPtr, oPtr}
	if vis[pairKey] {
		return true
	}
	vis[pairKey] = true
	s.mu.RLock()
	defer s.mu.RUnlock()
	if other != s {
		other.mu.RLock()
		defer other.mu.RUnlock()
	}
	if len(s.Values) != len(other.Values) {
		return false
	}
	for k, v := range s.Values {
		ov, ok := other.Values[k]
		if !ok || !equalsElem(v, ov, vis) {
			return false
		}
	}
	return true
}

// IsFalsy returns true if all field values are falsy.
func (s *StructInstance) IsFalsy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, v := range s.Values {
		if !v.IsFalsy() {
			return false
		}
	}
	return true
}

// IndexGet returns the value of the given field.
func (s *StructInstance) IndexGet(index Object) (Object, error) {
	key, ok := ToString(index)
	if !ok {
		return nil, ErrInvalidIndexType
	}
	s.mu.RLock()
	v, known := s.Values[key]
	s.mu.RUnlock()
	if known {
		return v, nil
	}
	if s.Type != nil {
		if fn, ok := lookupUserMethod(s.Type, key); ok {
			return bindMethod(s, key, fn), nil
		}
	}
	return nil, fmt.Errorf("type %s: no such field %q", s.TypeName(), key)
}

// IndexSet assigns a value to an existing field, validating the declared
// type. Unknown fields are rejected.
func (s *StructInstance) IndexSet(index, value Object) error {
	key, ok := ToString(index)
	if !ok {
		return ErrInvalidIndexType
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Frozen {
		return ErrNotIndexAssignable
	}
	if _, known := s.Values[key]; !known {
		return fmt.Errorf("type %s: no such field %q", s.TypeName(), key)
	}
	if s.Type != nil {
		for i, f := range s.Type.Fields {
			if f == key {
				coerced, err := coerceToDeclared(s.Type.Name+"."+key, s.Type.FieldTypes[i], value)
				if err != nil {
					return err
				}
				s.Values[key] = coerced
				return nil
			}
		}
	}
	s.Values[key] = value
	return nil
}

// Iterate produces (fieldName, value) pairs in declared order.
func (s *StructInstance) Iterate() Iterator {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var keys []string
	if s.Type != nil {
		keys = append(keys, s.Type.Fields...)
	} else {
		for k := range s.Values {
			keys = append(keys, k)
		}
	}
	vals := make([]Object, len(keys))
	for i, k := range keys {
		v := s.Values[k]
		if v == nil {
			v = UndefinedValue
		}
		vals[i] = v
	}
	return &MapIterator{k: keys, s: vals, baseIterator: baseIterator{l: len(keys)}}
}

// CanIterate returns true; struct instances iterate as (name, value) pairs.
func (s *StructInstance) CanIterate() bool { return true }

// BinaryOp supports only equality/inequality via Equals elsewhere. Structs
// have no arithmetic operators.
func (s *StructInstance) BinaryOp(op token.Token, rhs Object) (Object, error) {
	return nil, ErrInvalidOperator
}
