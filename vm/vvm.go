package vm

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// Permissions controls which privileged operations in the os standard-library
// module are available to scripts. The zero value (all fields false) denies
// every operation — this is the safe, deny-by-default posture. Set individual
// Allow* fields to true to grant the corresponding capability. Use
// UnrestrictedPermissions() to enable all capabilities at once (opt-in to the
// old allow-all behaviour).
type Permissions struct {
	// AllowExec permits os.exec and os.start_process to launch subprocesses.
	AllowExec bool
	// AllowExit permits os.exit to terminate the host process.
	AllowExit bool
	// AllowEnvRead permits reading the host environment (environ, getenv,
	// lookup_env, expand_env).
	AllowEnvRead bool
	// AllowEnvWrite permits os.setenv, os.unsetenv, and os.clearenv to mutate
	// the host process's environment.
	AllowEnvWrite bool
	// AllowChdir permits os.chdir to change the host process's working directory.
	AllowChdir bool
	// AllowFileRead permits os.read_file and read-only os.open to read files.
	AllowFileRead bool
	// AllowFileWrite permits os.create and write-mode os.open_file to create
	// or write files, and metadata mutations (chmod/chown/link/rename/...).
	AllowFileWrite bool
	// AllowFileStat permits reading file metadata via os.stat.
	AllowFileStat bool
}

// UnrestrictedPermissions returns a Permissions value that allows every
// privileged os-module operation. Pass this (or the result of its fluent
// With-methods) to Script.SetPermissions or Program.SetPermissions when the
// script is trusted and needs full host access.
func UnrestrictedPermissions() Permissions {
	return Permissions{
		AllowExec:      true,
		AllowExit:      true,
		AllowEnvRead:   true,
		AllowEnvWrite:  true,
		AllowChdir:     true,
		AllowFileRead:  true,
		AllowFileWrite: true,
		AllowFileStat:  true,
	}
}

// WithDenyExec returns a copy of p with AllowExec set to false.
func (p Permissions) WithDenyExec() Permissions { p.AllowExec = false; return p }

// WithDenyExit returns a copy of p with AllowExit set to false.
func (p Permissions) WithDenyExit() Permissions { p.AllowExit = false; return p }

// WithDenyEnvRead returns a copy of p with AllowEnvRead set to false.
func (p Permissions) WithDenyEnvRead() Permissions { p.AllowEnvRead = false; return p }

// WithDenyEnvWrite returns a copy of p with AllowEnvWrite set to false.
func (p Permissions) WithDenyEnvWrite() Permissions { p.AllowEnvWrite = false; return p }

// WithDenyChdir returns a copy of p with AllowChdir set to false.
func (p Permissions) WithDenyChdir() Permissions { p.AllowChdir = false; return p }

// WithDenyFileRead returns a copy of p with AllowFileRead set to false.
func (p Permissions) WithDenyFileRead() Permissions { p.AllowFileRead = false; return p }

// WithDenyFileWrite returns a copy of p with AllowFileWrite set to false.
func (p Permissions) WithDenyFileWrite() Permissions { p.AllowFileWrite = false; return p }

// WithDenyFileStat returns a copy of p with AllowFileStat set to false.
func (p Permissions) WithDenyFileStat() Permissions { p.AllowFileStat = false; return p }

// PermissionsFromContext returns the running VM's permissions, or the zero
// (deny-all) value when no VM is present.
func PermissionsFromContext(ctx context.Context) Permissions {
	if v, ok := VMFromContext(ctx); ok {
		return v.Permissions()
	}
	return Permissions{}
}

// ContextWithPermissions returns a context suitable for invoking builtins
// directly in tests and host integrations. It installs a minimal VM carrying
// the supplied permissions.
func ContextWithPermissions(ctx context.Context, perms Permissions) context.Context {
	if v, ok := VMFromContext(ctx); ok {
		return v.Context()
	}
	v := NewVM(ctx, &Bytecode{MainFunction: &CompiledFunction{}}, nil, &Config{Permissions: perms})
	return v.Context()
}

// Config holds the VM limits. Pass a *Config to NewVM to override the
// defaults. Passing nil selects DefaultConfig. Zero values in a non-nil
// Config are filled in from DefaultConfig by the eval method.
type Config struct {
	// GlobalsSize is the maximum number of global variables for a VM.
	GlobalsSize int

	// StackSize is the maximum stack size for a VM.
	StackSize int

	// MaxFrames is the maximum number of function frames for a VM.
	MaxFrames int

	// MaxAllocs is the maximum number of object allocations (-1 = unlimited).
	MaxAllocs int64

	// MaxRoutines is the maximum number of concurrently active child routines
	// (-1 = unlimited). Zero uses the default.
	MaxRoutines int

	// MaxStringLen is the maximum byte-length for string values.
	MaxStringLen int

	// MaxBytesLen is the maximum length for bytes values.
	MaxBytesLen int

	// MaxFormatWidth is the maximum width or precision allowed in a single
	// format verb (e.g. the "999999" in "%999999d").  Values above this limit
	// cause Format / FormatWithConfig to return ErrFormatWidthLimit instead of
	// allocating a potentially huge string.  0 is replaced by DefaultConfig's
	// value during eval(); set to -1 to disable the limit entirely.
	MaxFormatWidth int

	// Permissions restricts which privileged os-module operations are allowed.
	// The zero value of Permissions denies all operations (deny-by-default);
	// grant capabilities explicitly or use UnrestrictedPermissions().
	Permissions Permissions

	// Observer receives optional diagnostic events. Nil disables observability.
	Observer Observer
}

// defaultCfg holds the canonical default limits as a value type.
// DefaultConfig points at it for backward compatibility; prefer using
// ConfigFromContext inside builtin functions to honour per-VM overrides.
//
// Safe defaults:
//   - MaxAllocs: 10 000 000 objects — prevents runaway allocation loops.
//   - MaxStringLen: 16 MiB — prevents huge string construction.
//   - MaxBytesLen: 16 MiB — prevents huge bytes construction.
//
// Use vm.UnlimitedConfig() or Script.SetMaxAllocs(-1) / Script.SetMaxStringLen
// when the script is trusted and needs to handle larger data.
var defaultCfg = Config{
	GlobalsSize:    1024,
	StackSize:      2048,
	MaxFrames:      1024,
	MaxAllocs:      10_000_000,
	MaxRoutines:    1024,
	MaxStringLen:   16 * 1024 * 1024,
	MaxBytesLen:    16 * 1024 * 1024,
	MaxFormatWidth: 1000,
}

// UnlimitedConfig returns a Config with all resource limits disabled,
// equivalent to the pre-safe-defaults behaviour. Use it when the script is
// fully trusted and may need to process arbitrarily large data or perform a
// very large number of allocations.
func UnlimitedConfig() *Config {
	return &Config{
		GlobalsSize:    defaultCfg.GlobalsSize,
		StackSize:      defaultCfg.StackSize,
		MaxFrames:      defaultCfg.MaxFrames,
		MaxAllocs:      -1,
		MaxStringLen:   2147483647,
		MaxBytesLen:    2147483647,
		MaxFormatWidth: -1,
	}
}

// DefaultConfig is the Config used when nil is passed to NewVM.
// Treat it as read-only. Use ConfigFromContext(ctx) inside builtin
// functions to respect the running VM's per-instance configuration.
var DefaultConfig = &defaultCfg

// ConfigFromContext returns the configuration of the VM stored in ctx.
// If ctx does not contain a running VM (e.g. in tests that call builtin
// functions directly with context.Background()), DefaultConfig is returned
// as a fallback so existing behaviour is preserved.
func ConfigFromContext(ctx context.Context) *Config {
	if v, ok := VMFromContext(ctx); ok {
		return v.config
	}
	return DefaultConfig
}

// eval replaces every zero-valued field with the corresponding value from
// DefaultConfig. Called internally by NewVM on a private copy of the caller's
// Config so that the original is never mutated.
func (c *Config) eval() {
	if c.GlobalsSize == 0 {
		c.GlobalsSize = DefaultConfig.GlobalsSize
	}
	if c.StackSize == 0 {
		c.StackSize = DefaultConfig.StackSize
	}
	if c.MaxFrames == 0 {
		c.MaxFrames = DefaultConfig.MaxFrames
	}
	if c.MaxAllocs == 0 {
		c.MaxAllocs = DefaultConfig.MaxAllocs
	}
	if c.MaxRoutines == 0 {
		c.MaxRoutines = DefaultConfig.MaxRoutines
	}
	if c.MaxStringLen == 0 {
		c.MaxStringLen = DefaultConfig.MaxStringLen
	}
	if c.MaxBytesLen == 0 {
		c.MaxBytesLen = DefaultConfig.MaxBytesLen
	}
	if c.MaxFormatWidth == 0 {
		c.MaxFormatWidth = DefaultConfig.MaxFormatWidth
	}
}

// CallableFunc is a function signature for the callable functions.
type CallableFunc = func(ctx context.Context, args ...Object) (ret Object, err error)

// CountObjects returns the number of objects that a given object o contains.
// For scalar value types, it will always be 1. For compound value types,
// this will include its elements and all of their elements recursively.
func CountObjects(o Object) (c int) {
	c = 1
	switch o := o.(type) {
	case *Array:
		for _, v := range o.Value {
			c += CountObjects(v)
		}
	case *Map:
		for _, v := range o.Value {
			c += CountObjects(v)
		}
	case *Error:
		c += CountObjects(o.Value)
	}
	return
}

// ToString will try to convert object o to string value.
func ToString(o Object) (v string, ok bool) {
	if o == UndefinedValue {
		return
	}
	ok = true
	if str, isStr := o.(*String); isStr {
		v = str.Value
	} else {
		v = o.String()
	}
	return
}

// ToInt will try to convert object o to int value.
func ToInt(o Object) (v int, ok bool) {
	n, ok := ToInt64(o)
	if ok {
		v = int(n)
	}
	return
}

// ToInt64 will try to convert object o to int64 value.
func ToInt64(o Object) (v int64, ok bool) {
	switch o := o.(type) {
	case *Int:
		v = o.Value
		ok = true
	case *Int8:
		v = int64(o.Value)
		ok = true
	case *Int16:
		v = int64(o.Value)
		ok = true
	case *Int32:
		v = int64(o.Value)
		ok = true
	case *Byte:
		v = int64(int8(o.Value))
		ok = true
	case *Uint8:
		v = int64(o.Value)
		ok = true
	case *Uint16:
		v = int64(o.Value)
		ok = true
	case *Uint:
		v = int64(o.Value)
		ok = true
	case *Uint64:
		v = int64(o.Value)
		ok = true
	case *Float32:
		v = int64(o.Value)
		ok = true
	case *Float64:
		v = int64(o.Value)
		ok = true
	case *Char:
		v = int64(o.Value)
		ok = true
	case *Bool:
		if o == TrueValue {
			v = 1
		}
		ok = true
	case *String:
		c, err := strconv.ParseInt(o.Value, 10, 64)
		if err == nil {
			v = c
			ok = true
		}
	}
	return
}

// ToUint64 will try to convert object o to uint64 value.
func ToUint64(o Object) (v uint64, ok bool) {
	switch o := o.(type) {
	case *Uint64:
		v = o.Value
		ok = true
	case *Uint:
		v = uint64(o.Value)
		ok = true
	case *Uint16:
		v = uint64(o.Value)
		ok = true
	case *Uint8:
		v = uint64(o.Value)
		ok = true
	case *Int:
		v = uint64(o.Value)
		ok = true
	case *Int8:
		v = uint64(o.Value)
		ok = true
	case *Int16:
		v = uint64(o.Value)
		ok = true
	case *Int32:
		v = uint64(o.Value)
		ok = true
	case *Byte:
		v = uint64(o.Value)
		ok = true
	case *Float32:
		v = uint64(o.Value)
		ok = true
	case *Float64:
		v = uint64(o.Value)
		ok = true
	case *Char:
		v = uint64(o.Value)
		ok = true
	case *Bool:
		if o == TrueValue {
			v = 1
		}
		ok = true
	case *String:
		c, err := strconv.ParseUint(o.Value, 10, 64)
		if err == nil {
			v = c
			ok = true
		}
	}
	return
}

// ToFloat32 will try to convert object o to float32 value.
func ToFloat32(o Object) (v float32, ok bool) {
	f, ok := ToFloat64(o)
	if ok {
		v = float32(f)
	}
	return
}

// ToFloat64 will try to convert object o to float64 value.
func ToFloat64(o Object) (v float64, ok bool) {
	switch o := o.(type) {
	case *Int:
		v = float64(o.Value)
		ok = true
	case *Int8:
		v = float64(o.Value)
		ok = true
	case *Int16:
		v = float64(o.Value)
		ok = true
	case *Int32:
		v = float64(o.Value)
		ok = true
	case *Byte:
		v = float64(int8(o.Value))
		ok = true
	case *Uint8:
		v = float64(o.Value)
		ok = true
	case *Uint16:
		v = float64(o.Value)
		ok = true
	case *Uint:
		v = float64(o.Value)
		ok = true
	case *Uint64:
		v = float64(o.Value)
		ok = true
	case *Float32:
		v = float64(o.Value)
		ok = true
	case *Float64:
		v = o.Value
		ok = true
	case *String:
		c, err := strconv.ParseFloat(o.Value, 64)
		if err == nil {
			v = c
			ok = true
		}
	}
	return
}

// ToBool will try to convert object o to bool value.
func ToBool(o Object) (v bool, ok bool) {
	// ok is always true: every Object has a well-defined truthiness
	// (IsFalsy). Callers must not use ok as a conversion-failure signal.
	ok = true
	v = !o.IsFalsy()
	return
}

// ToRune will try to convert object o to rune value.
func ToRune(o Object) (v rune, ok bool) {
	switch o := o.(type) {
	case *Int:
		v = rune(o.Value)
		ok = true
	case *Char:
		v = o.Value
		ok = true
	}
	return
}

// ToByteSlice will try to convert object o to []byte value.
func ToByteSlice(o Object) (v []byte, ok bool) {
	switch o := o.(type) {
	case *Bytes:
		v = o.Value
		ok = true
	case *String:
		v = []byte(o.Value)
		ok = true
	}
	return
}

// ToInterface attempts to convert an object o to an interface{} value
func ToInterface(o Object) (res interface{}) {
	return toInterfaceWithMemo(o, make(map[Object]interface{}))
}

func toInterfaceWithMemo(o Object, memo map[Object]interface{}) (res interface{}) {
	switch o := o.(type) {
	case *Int:
		res = o.Value
	case *Int8:
		res = o.Value
	case *Int16:
		res = o.Value
	case *Int32:
		res = o.Value
	case *Byte:
		res = o.Value
	case *Uint8:
		res = o.Value
	case *Uint16:
		res = o.Value
	case *Uint:
		res = o.Value
	case *Uint64:
		res = o.Value
	case *String:
		res = o.Value
	case *Float32:
		res = o.Value
	case *Float64:
		res = o.Value
	case *Bool:
		res = o == TrueValue
	case *Char:
		res = o.Value
	case *Bytes:
		res = o.Value
	case *Array:
		key := Object(o)
		if existing, ok := memo[key]; ok {
			return existing
		}
		sl := make([]interface{}, len(o.Value))
		memo[key] = sl
		for i, val := range o.Value {
			sl[i] = toInterfaceWithMemo(val, memo)
		}
		res = sl
	case *Map:
		key := Object(o)
		if existing, ok := memo[key]; ok {
			return existing
		}
		m := make(map[string]interface{})
		memo[key] = m
		for k, v := range o.Value {
			m[k] = toInterfaceWithMemo(v, memo)
		}
		res = m
	case *Error:
		res = errors.New(o.String())
	case *Undefined:
		res = nil
	case Object:
		return o
	}
	return
}

// FromInterface will attempt to convert an interface{} v to a vm Object
func FromInterface(v interface{}) (Object, error) {
	switch v := v.(type) {
	case nil:
		return UndefinedValue, nil
	case string:
		if len(v) > DefaultConfig.MaxStringLen {
			return nil, ErrStringLimit
		}
		return &String{Value: v}, nil
	case int64:
		return NewInt(v), nil
	case int:
		return NewInt(int64(v)), nil
	case int8:
		return &Int8{Value: v}, nil
	case int16:
		return &Int16{Value: v}, nil
	case uint:
		return &Uint{Value: uint32(v)}, nil
	case uint8:
		return &Uint8{Value: v}, nil
	case uint16:
		return &Uint16{Value: v}, nil
	case uint32:
		return &Uint{Value: v}, nil
	case uint64:
		return &Uint64{Value: v}, nil
	case bool:
		if v {
			return TrueValue, nil
		}
		return FalseValue, nil
	case rune:
		return &Char{Value: v}, nil
	case float32:
		return &Float32{Value: v}, nil
	case float64:
		return &Float64{Value: v}, nil
	case []byte:
		if len(v) > DefaultConfig.MaxBytesLen {
			return nil, ErrBytesLimit
		}
		return &Bytes{Value: v}, nil
	case error:
		return &Error{Value: &String{Value: v.Error()}}, nil
	case map[string]Object:
		return &Map{Value: v}, nil
	case map[string]interface{}:
		kv := make(map[string]Object)
		for vk, vv := range v {
			vo, err := FromInterface(vv)
			if err != nil {
				return nil, err
			}
			kv[vk] = vo
		}
		return &Map{Value: kv}, nil
	case []Object:
		return &Array{Value: v}, nil
	case []interface{}:
		arr := make([]Object, len(v))
		for i, e := range v {
			vo, err := FromInterface(e)
			if err != nil {
				return nil, err
			}
			arr[i] = vo
		}
		return &Array{Value: arr}, nil
	case Object:
		return v, nil
	case CallableFunc:
		return &BuiltinFunction{Value: v}, nil
	}
	return nil, fmt.Errorf("cannot convert to object: %T", v)
}

// EncodePermissions returns a stable bitmask for p.
func EncodePermissions(p Permissions) uint32 {
	var bits uint32
	if p.AllowExec {
		bits |= 1 << 0
	}
	if p.AllowExit {
		bits |= 1 << 1
	}
	if p.AllowEnvRead {
		bits |= 1 << 2
	}
	if p.AllowEnvWrite {
		bits |= 1 << 3
	}
	if p.AllowChdir {
		bits |= 1 << 4
	}
	if p.AllowFileRead {
		bits |= 1 << 5
	}
	if p.AllowFileWrite {
		bits |= 1 << 6
	}
	if p.AllowFileStat {
		bits |= 1 << 7
	}
	return bits
}

// DecodePermissions decodes a bitmask produced by EncodePermissions.
func DecodePermissions(bits uint32) Permissions {
	return Permissions{
		AllowExec:      bits&(1<<0) != 0,
		AllowExit:      bits&(1<<1) != 0,
		AllowEnvRead:   bits&(1<<2) != 0,
		AllowEnvWrite:  bits&(1<<3) != 0,
		AllowChdir:     bits&(1<<4) != 0,
		AllowFileRead:  bits&(1<<5) != 0,
		AllowFileWrite: bits&(1<<6) != 0,
		AllowFileStat:  bits&(1<<7) != 0,
	}
}
