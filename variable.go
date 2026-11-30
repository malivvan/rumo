package rumo

import (
	"github.com/malivvan/rumo/vm"
)

// Variable is a user-defined variable for the script.
type Variable struct {
	name  string
	value vm.Object
}

// NewVariable creates a Variable.
func NewVariable(name string, value interface{}) (*Variable, error) {
	obj, err := vm.FromInterface(value)
	if err != nil {
		return nil, err
	}
	return &Variable{
		name:  name,
		value: obj,
	}, nil
}

// Name returns the name of the variable.
func (v *Variable) Name() string {
	return v.name
}

// Value returns an empty interface of the variable value.
func (v *Variable) Value() interface{} {
	return vm.ToInterface(v.value)
}

// ValueType returns the name of the value type.
func (v *Variable) ValueType() string {
	return v.value.TypeName()
}

// TryInt returns the int value and whether the conversion succeeded.
func (v *Variable) TryInt() (int, bool) { return vm.ToInt(v.value) }

// Int returns int value of the variable value.
// It returns 0 if the value is not convertible to int.
func (v *Variable) Int() int {
	c, _ := v.TryInt()
	return c
}

// TryInt64 returns the int64 value and whether the conversion succeeded.
func (v *Variable) TryInt64() (int64, bool) { return vm.ToInt64(v.value) }

// Int64 returns int64 value of the variable value. It returns 0 if the value
// is not convertible to int64.
func (v *Variable) Int64() int64 {
	c, _ := v.TryInt64()
	return c
}

// TryFloat returns the float64 value and whether the conversion succeeded.
func (v *Variable) TryFloat() (float64, bool) { return vm.ToFloat64(v.value) }

// Float returns float64 value of the variable value. It returns 0.0 if the
// value is not convertible to float64.
func (v *Variable) Float() float64 {
	c, _ := v.TryFloat()
	return c
}

// TryChar returns the rune value and whether the conversion succeeded.
func (v *Variable) TryChar() (rune, bool) { return vm.ToRune(v.value) }

// Char returns rune value of the variable value. It returns 0 if the value is
// not convertible to rune.
func (v *Variable) Char() rune {
	c, _ := v.TryChar()
	return c
}

// TryBool returns the bool value and whether the conversion succeeded.
func (v *Variable) TryBool() (bool, bool) { return vm.ToBool(v.value) }

// Bool returns bool value of the variable value. It returns false if the value
// is not convertible to bool.
func (v *Variable) Bool() bool {
	c, _ := v.TryBool()
	return c
}

// TryArray returns the []interface value and whether the value is an array.
func (v *Variable) TryArray() ([]interface{}, bool) {
	val, ok := v.value.(*vm.Array)
	if !ok {
		return nil, false
	}
	arr := make([]interface{}, 0, len(val.Value))
	for _, e := range val.Value {
		arr = append(arr, vm.ToInterface(e))
	}
	return arr, true
}

// Array returns []interface value of the variable value. It returns nil if the
// value is not convertible to []interface.
func (v *Variable) Array() []interface{} {
	c, _ := v.TryArray()
	return c
}

// TryMap returns the map value and whether the value is a map.
func (v *Variable) TryMap() (map[string]interface{}, bool) {
	val, ok := v.value.(*vm.Map)
	if !ok {
		return nil, false
	}
	kv := make(map[string]interface{}, len(val.Value))
	for mk, mv := range val.Value {
		kv[mk] = vm.ToInterface(mv)
	}
	return kv, true
}

// Map returns map[string]interface{} value of the variable value. It returns
// nil if the value is not convertible to map[string]interface{}.
func (v *Variable) Map() map[string]interface{} {
	c, _ := v.TryMap()
	return c
}

// TryString returns the string value and whether the conversion succeeded.
func (v *Variable) TryString() (string, bool) { return vm.ToString(v.value) }

// String returns string value of the variable value. It returns an empty
// string if the value is not convertible to string.
func (v *Variable) String() string {
	c, _ := v.TryString()
	return c
}

// TryBytes returns the byte slice and whether the conversion succeeded.
func (v *Variable) TryBytes() ([]byte, bool) { return vm.ToByteSlice(v.value) }

// Bytes returns a byte slice of the variable value. It returns nil if the
// value is not convertible to byte slice.
func (v *Variable) Bytes() []byte {
	c, _ := v.TryBytes()
	return c
}

// TryError returns the underlying error and whether the value is an error.
func (v *Variable) TryError() (error, bool) {
	if err, ok := v.value.(*vm.Error); ok {
		return err, true
	}
	return nil, false
}

// Error returns an error if the underlying value is error object. If not,
// this returns nil.
func (v *Variable) Error() error {
	c, _ := v.TryError()
	return c
}

// Object returns an underlying Object of the variable value. Note that
// returned Object is the live VM object. Modifying it may cause unexpected side effects.
func (v *Variable) Object() vm.Object {
	return v.value
}

// IsUndefined returns true if the underlying value is undefined.
func (v *Variable) IsUndefined() bool {
	return v.value == vm.UndefinedValue
}
