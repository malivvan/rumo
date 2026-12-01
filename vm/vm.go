package vm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/token"
)

// Permissions controls which privileged operations in the os standard-library
// module are available to scripts. The zero value (all fields false) denies
// every operation - this is the safe, deny-by-default posture. Set individual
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
//   - MaxAllocs: 10 000 000 objects - prevents runaway allocation loops.
//   - MaxStringLen: 16 MiB - prevents huge string construction.
//   - MaxBytesLen: 16 MiB - prevents huge bytes construction.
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

// ToInt will try to convert object o to int value. A value that does not fit
// the host int — 32 bits wide on 386, arm and mips — is rejected instead of
// truncated, so a builtin sees the same argument error on every platform.
func ToInt(o Object) (v int, ok bool) {
	n, ok := ToInt64(o)
	if !ok {
		return 0, false
	}
	v = int(n)
	if int64(v) != n {
		return 0, false
	}
	return v, true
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

// contextKey is the unexported type for context keys used by the VM. The
// unexported type prevents other packages from forging the key and
// colliding with the VM entry stored in a context. Use VMFromContext to
// retrieve the running VM.
type contextKey string

const vmContextKey contextKey = "vm"

// VMFromContext returns the running VM stored in ctx, if any. Builtins and
// stdlib helpers must use this instead of reaching into the context with a
// forged key: it is safe to call with a context that has no VM and never
// panics.
func VMFromContext(ctx context.Context) (*VM, bool) {
	v, ok := ctx.Value(vmContextKey).(*VM)
	return v, ok && v != nil
}

// deferredCall holds a captured function and its arguments for a defer statement.
type deferredCall struct {
	fn   Object
	args []Object
}

// frame represents a function call frame.
type frame struct {
	fn          *CompiledFunction
	freeVars    []*ObjectPtr
	ip          int
	basePointer int
	modulePath  string         // non-empty for a source-module entry frame
	defers      []deferredCall // deferred calls (executed LIFO on return)
	deferRetVal Object         // saved return value while executing defers
	inDefer     bool           // true when executing deferred calls
}

type vmChildCtl struct {
	sync.WaitGroup
	sync.Mutex
	vmMap     map[*VM]struct{}
	nextToken uint64
	cancelFns map[uint64]context.CancelFunc // token-keyed so delChild can remove entries
	errors    []error
}

// VM is a virtual machine that executes the bytecode compiled by Compiler.
type VM struct {
	// aborting is accessed with the 64-bit atomics in this file. On 32-bit
	// hosts (386, arm, mips) a 64-bit atomic needs an 8-byte aligned address,
	// which is only guaranteed for the first word of the struct, so it stays
	// first: putting another field in front of it panics the runtime with
	// "unaligned 64-bit atomic operation".
	aborting    int64
	ctx         context.Context
	cancel      context.CancelFunc
	constants   []Object
	stack       []Object
	sp          int
	globals     []Object
	fileSet     *parser.SourceFileSet
	frames      []*frame
	framesIndex int
	curFrame    *frame
	curInsts    []byte
	ip          int
	trusted     bool // bytecode passed verification: skip the dispatch backstop
	// abortingLocal mirrors aborting for the run loop's own goroutine. It is
	// written only from that goroutine (cadence poll, builtin stop, builtin
	// error path) and read every instruction, so the cross-goroutine atomic
	// only has to be polled on the coarser cadence.
	abortingLocal bool
	inAbortUnwind bool // true while running deferred calls due to abort
	maxAllocs     int64
	allocs        int64
	err           error
	childCtl      vmChildCtl
	config        *Config
	writeMu       *sync.Mutex
	moduleCache   *sync.Map
	selScratch    []Object // reusable selector buffer for selector-set opcodes
	In            io.Reader
	Out           io.Writer
	Args          []string
}

// lockedWriter serializes writes to a shared VM output stream.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	if l == nil || l.w == nil {
		return len(p), nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

const (
	initialStackSize = 64
	initialFrames    = 16
)

// NewVM creates a VM. cfg sets limits (GlobalsSize, StackSize, MaxFrames,
// MaxAllocs); pass nil to use DefaultConfig. Zero fields in a non-nil cfg are
// filled from DefaultConfig.
func NewVM(ctx context.Context, bytecode *Bytecode, globals []Object, cfg *Config) *VM {
	var cfgCopy Config
	if cfg != nil {
		cfgCopy = *cfg
	}
	cfgCopy.eval()
	cfg = &cfgCopy
	if globals == nil {
		globals = make([]Object, cfg.GlobalsSize)
	}
	writeMu := new(sync.Mutex)
	v := &VM{
		constants:   bytecode.Constants,
		sp:          0,
		globals:     globals,
		fileSet:     bytecode.FileSet,
		frames:      make([]*frame, 0, initialFrames),
		framesIndex: 1,
		ip:          -1,
		trusted:     bytecode.IsVerified(),
		maxAllocs:   cfg.MaxAllocs,
		childCtl:    vmChildCtl{vmMap: make(map[*VM]struct{}), cancelFns: make(map[uint64]context.CancelFunc)},
		config:      cfg,
		writeMu:     writeMu,
		moduleCache: &sync.Map{},
		In:          os.Stdin,
		Out:         &lockedWriter{mu: writeMu, w: os.Stdout},
		Args:        nil, // callers must set Args explicitly; do not default to os.Args
	}
	v.ctx, v.cancel = context.WithCancel(context.WithValue(ctx, vmContextKey, v))
	frame := &frame{
		fn: bytecode.MainFunction,
		ip: -1,
	}
	v.frames = append(v.frames, frame)
	return v
}

// Event is a diagnostic event emitted by a VM when an Observer is configured.
type Event struct {
	Kind   string
	Detail any
}

// Observer receives optional execution events. Implementations must be
// non-blocking; the VM recovers from observer panics.
type Observer interface {
	Observe(Event)
}

// FrameState is a read-only snapshot of a call frame.
type FrameState struct {
	Function    string
	IP          int
	BasePointer int
}

// VMState is a read-only snapshot of VM execution state.
type VMState struct {
	Stack   []Object
	Globals []Object
	Frames  []FrameState
	SP      int
	IP      int
}

// emit sends an event to the configured observer, if any.
func (v *VM) emit(kind string, detail any) {
	if v == nil || v.config == nil || v.config.Observer == nil {
		return
	}
	defer func() { _ = recover() }()
	v.config.Observer.Observe(Event{Kind: kind, Detail: detail})
}

// State returns a snapshot of the VM's stack, globals, and frames. It is
// intended for debugging at a safe point (e.g. after a step or when the VM is
// paused); concurrent mutation of the VM is not synchronised.
func (v *VM) State() VMState {
	st := VMState{SP: v.sp, IP: v.ip}
	st.Stack = append([]Object(nil), v.stack[:min(v.sp, len(v.stack))]...)
	st.Globals = append([]Object(nil), v.globals...)
	for i := 0; i < v.framesIndex && i < len(v.frames); i++ {
		f := v.frames[i]
		name := ""
		if f != nil && f.fn != nil {
			name = f.fn.ModulePath
		}
		if f != nil {
			st.Frames = append(st.Frames, FrameState{Function: name, IP: f.ip, BasePointer: f.basePointer})
		}
	}
	return st
}

// Permissions returns the permission set configured for this VM.
func (v *VM) Permissions() Permissions {
	return v.config.Permissions
}

// Context returns the context that carries this VM, for direct builtin
// invocation by hosts and tests.
func (v *VM) Context() context.Context {
	return v.ctx
}

// Config returns a copy of the VM's configuration.
func (v *VM) Config() Config {
	return *v.config
}

// Run starts the execution.
func (v *VM) Run() (err error) {
	atomic.StoreInt64(&v.aborting, 0)
	v.abortingLocal = false
	_, err = v.RunCompiled(nil)
	if err == nil && atomic.LoadInt64(&v.aborting) == 1 {
		err = ErrVMAborted // root VM was aborted
	}
	return
}

func concatInsts(instructions ...[]byte) []byte {
	var concat []byte
	for _, i := range instructions {
		concat = append(concat, i...)
	}
	return concat
}

var emptyEntry = &CompiledFunction{
	Instructions: MakeInstruction(parser.OpSuspend),
}

// ShallowClone creates a shallow copy of the current VM, with separate stack,
// frame and globals. The copy shares constants with the original but gets its
// own snapshot of globals so that concurrent OpSetGlobal/OpGetGlobal operations
// in parent and child do not race on the same slice.
// ShallowClone is typically followed by RunCompiled to run user supplied compiled function.
func (v *VM) ShallowClone() *VM {
	// Deep-copy globals so mutable containers and closure cells are not shared
	// between parent and child VMs.
	globals := make([]Object, len(v.globals))
	for i, g := range v.globals {
		if g != nil {
			globals[i] = g.Copy()
		}
	}
	cfg := *v.config
	args := append([]string(nil), v.Args...)

	vClone := &VM{
		constants:   v.constants,
		sp:          0,
		globals:     globals,
		fileSet:     v.fileSet,
		frames:      make([]*frame, 0, initialFrames),
		framesIndex: 1,
		ip:          -1,
		maxAllocs:   v.maxAllocs,
		childCtl:    vmChildCtl{vmMap: make(map[*VM]struct{}), cancelFns: make(map[uint64]context.CancelFunc)},
		config:      &cfg,
		writeMu:     v.writeMu,
		moduleCache: v.moduleCache,
		In:          v.In,
		Out:         v.Out,
		Args:        args,
	}
	vClone.ctx, vClone.cancel = context.WithCancel(context.WithValue(v.ctx, vmContextKey, vClone))
	frame := &frame{
		fn: emptyEntry,
		ip: -1,
	}
	vClone.frames = append(vClone.frames, frame)
	return vClone
}

// constract wrapper function func(fn, ...args){ return fn(args...) }
var funcWrapper = &CompiledFunction{
	Instructions: concatInsts(
		MakeInstruction(parser.OpGetLocal, 0),
		MakeInstruction(parser.OpGetLocal, 1),
		MakeInstruction(parser.OpCall, 1, 1),
		MakeInstruction(parser.OpReturn, 1),
	),
	NumLocals:     2,
	NumParameters: 2,
	VarArgs:       true,
}

func (v *VM) releaseSpace() {
	v.stack = nil
	v.frames = append(make([]*frame, 0, initialFrames), v.frames[0])
}

// RunCompiled run the VM with user supplied function fn.
func (v *VM) RunCompiled(fn *CompiledFunction, args ...Object) (val Object, err error) {
	size := initialStackSize
	if v.config.StackSize > 0 && size > v.config.StackSize {
		size = v.config.StackSize
	}
	if size < 1 {
		size = 1
	}
	v.stack = make([]Object, size)
	if fn == nil { // normal Run
		// reset VM states
		v.sp = 0
	} else { // run user supplied function
		if 2+len(args) > size {
			v.err = ErrStackOverflow
			return nil, v.err
		}
		entry := &CompiledFunction{
			Instructions: concatInsts(
				MakeInstruction(parser.OpCall, 1+len(args), 0),
				MakeInstruction(parser.OpSuspend),
			),
		}
		v.stack[0] = funcWrapper
		v.stack[1] = fn
		for i, arg := range args {
			v.stack[i+2] = arg
		}
		v.sp = 2 + len(args)
		v.frames[0].fn = entry
	}

	v.curFrame = v.frames[0]
	v.curFrame.defers = v.curFrame.defers[:0]
	v.curFrame.inDefer = false
	v.curInsts = v.curFrame.fn.Instructions
	v.framesIndex = 1
	v.inAbortUnwind = false
	v.ip = -1
	v.allocs = v.maxAllocs + 1

	defer func() {
		if perr := recover(); perr != nil {
			v.err = ErrPanic{perr, debug.Stack()}
			v.Abort() // run time panic should trigger abort chain
		}
		v.childCtl.Wait() // waits for all child VMs to exit
		err = v.postRun()
		// Only extract the return value from the stack when there was no
		// error.  A stack-overflow (or any other run-time error) can leave
		// v.sp pointing beyond len(v.stack) - accessing v.stack[v.sp-1] in
		// that state panics with an index-out-of-range error, masking the
		// real ErrStackOverflow.
		if fn != nil && atomic.LoadInt64(&v.aborting) == 0 && v.err == nil {
			val = v.stack[v.sp-1]
		}
		v.releaseSpace()
	}()

	val = UndefinedValue
	v.run()
	return
}

// ErrPanic is an error where panic happended in the VM.
type ErrPanic struct {
	perr  interface{}
	stack []byte
}

func (e ErrPanic) Error() string {
	return fmt.Sprintf("panic: %v\n%s", e.perr, e.stack)
}

// maxChildErrors bounds the aggregate child-error history kept by a parent VM.
const maxChildErrors = 64

func (v *VM) addError(err error) {
	v.childCtl.Lock()
	v.childCtl.errors = append(v.childCtl.errors, err)
	if len(v.childCtl.errors) > maxChildErrors {
		v.childCtl.errors = append([]error(nil), v.childCtl.errors[len(v.childCtl.errors)-maxChildErrors:]...)
	}
	v.childCtl.Unlock()
}

// ChildErrors returns a snapshot of the parent VM's bounded child-error
// history.
func (v *VM) ChildErrors() []error {
	v.childCtl.Lock()
	defer v.childCtl.Unlock()
	return append([]error(nil), v.childCtl.errors...)
}

// Abort aborts the execution of current VM and all its descendant VMs.
// The CAS guarantees that exactly one goroutine transitions aborting 0→1
// and executes the abort body, eliminating the TOCTOU window that existed
// between the old atomic.Load check and the subsequent lock acquisition.
func (v *VM) Abort() {
	if !atomic.CompareAndSwapInt64(&v.aborting, 0, 1) {
		return
	}
	v.emit("abort", nil)
	v.childCtl.Lock()
	v.cancel()
	for cvm := range v.childCtl.vmMap {
		cvm.Abort()
	}
	// Cancel non-compiled children tracked by token. (Issue #8)
	for _, cancel := range v.childCtl.cancelFns {
		cancel()
	}
	v.childCtl.Unlock()
}

// addChild registers a child VM and/or a context cancel function with the
// parent. The returned token (> 0) identifies the cancel entry; pass it to
// delChild so the entry can be removed. A token of 0 means no cancel function
// was registered (cancelFn was nil).
func (v *VM) addChild(cvm *VM, cancelFn context.CancelFunc) (uint64, error) {
	v.childCtl.Lock()
	defer v.childCtl.Unlock()
	if atomic.LoadInt64(&v.aborting) != 0 {
		return 0, ErrVMAborted
	}
	if max := v.config.MaxRoutines; max >= 0 && len(v.childCtl.vmMap) >= max {
		return 0, ErrTooManyRoutines
	}
	v.childCtl.Add(1)
	if cvm != nil {
		v.childCtl.vmMap[cvm] = struct{}{}
	}
	var tok uint64
	if cancelFn != nil {
		v.childCtl.nextToken++ // start at 1; 0 means "no token"
		tok = v.childCtl.nextToken
		v.childCtl.cancelFns[tok] = cancelFn
	}
	return tok, nil
}

// delChild de-registers a child and immediately calls and removes the cancel
// function identified by cancelToken (if non-zero). The map stays bounded:
// entries are deleted rather than left as dead references.
func (v *VM) delChild(cvm *VM, cancelToken uint64) {
	v.childCtl.Lock()
	if cvm != nil {
		delete(v.childCtl.vmMap, cvm)
	}
	if cancelToken != 0 {
		if fn, ok := v.childCtl.cancelFns[cancelToken]; ok {
			fn()
			delete(v.childCtl.cancelFns, cancelToken)
		}
	}
	v.childCtl.Unlock()
	v.childCtl.Done()
}

func (v *VM) callers() (frames []frame) {
	curFrame := *v.curFrame
	curFrame.ip = v.ip - 1
	frames = append(frames, curFrame)
	for i := v.framesIndex - 1; i >= 1; i-- {
		curFrame = *v.frames[i-1]
		frames = append(frames, curFrame)
	}
	return frames
}

func (v *VM) callStack(frames []frame) string {
	if frames == nil {
		frames = v.callers()
	}

	var sb strings.Builder
	for _, f := range frames {
		filePos := v.fileSet.Position(f.fn.SourcePos(f.ip))
		fmt.Fprintf(&sb, "\n\tat %s", filePos)
	}
	return sb.String()
}

func (v *VM) postRun() (err error) {
	err = v.err
	// ErrVMAborted is user behavior thus it is not an actual runtime error
	if errors.Is(err, ErrVMAborted) {
		err = nil
	}
	if err != nil {
		if e, ok := errors.AsType[ErrPanic](err); ok {
			err = fmt.Errorf("\nRuntime Panic: %v%s\n%s", e.perr, v.callStack(nil), e.stack)
		} else {
			err = fmt.Errorf("\nRuntime Error: %w%s", err, v.callStack(nil))
		}
	}

	var sb strings.Builder
	for _, cerr := range v.childCtl.errors {
		fmt.Fprintf(&sb, "%v\n", cerr)
	}
	cerrs := sb.String()

	if err != nil && len(cerrs) != 0 {
		err = fmt.Errorf("%w\n%s", err, cerrs)
		return
	}
	if len(cerrs) != 0 {
		err = fmt.Errorf("%s", cerrs)
	}
	return
}

func (v *VM) run() {
	ctxCheck := 0
	for {
		// Periodically observe context cancellation so a host-side cancel
		// (e.g. an HTTP request context) aborts the VM even if nobody calls
		// Abort() from outside. Checking every 256 opcodes keeps the cost
		// negligible while bounding the abort latency of a hot loop.
		// Both cancellation and Abort are polled on the same 256-instruction
		// cadence: blocking operations observe ctx.Done() themselves, so the
		// worst case here is ~255 extra instructions before unwinding.
		ctxCheck++
		if ctxCheck&0xFF == 0 &&
			(v.ctx.Err() != nil || atomic.LoadInt64(&v.aborting) != 0) {
			v.Abort()
			v.abortingLocal = true
		}
		if v.abortingLocal && !v.inAbortUnwind { // Abort requested. Start executing
			// deferred calls across all pending frames before exiting.
			// handleReturn walks up the frame stack, running each frame's
			// defers in LIFO order.
			v.inAbortUnwind = true
			retVal := Object(UndefinedValue)
			if !v.handleReturn(&retVal) {
				return
			}
			// A compiled deferred function frame was set up. Continue the
			// run loop so its bytecode executes. When it returns, OpReturn
			// calls handleReturn which continues the unwinding chain.
		}
		v.ip++

		// Decode the operands into a stack array and validate the full
		// instruction up front, so a truncated or hand-crafted bytecode stream
		// produces a clean error instead of an out-of-range panic mid-dispatch.
		// Both steps are allocation-free: decoding into a fresh slice here used
		// to cost one allocation per instruction, which dominated the run time
		// of every loop.
		if v.ip >= len(v.curInsts) {
			v.err = ErrTruncatedBytecode
			return
		}
		op := parser.Opcode(v.curInsts[v.ip])
		layout := &parser.OpcodeLayouts[op]
		if layout.Size == 0 || v.ip+int(layout.Size) > len(v.curInsts) {
			v.err = ErrTruncatedBytecode
			return
		}
		// Bytecode that passed VerifyBytecode, or came from the compiler, has its
		// operand ranges, jump targets and stack depth already proven, so the
		// static backstop is skipped: it used to cost more than the instructions
		// it guarded. Bytecode assembled by hand keeps every check.
		if !v.trusted {
			// Decode both operands straight from the instruction bytes; -1 marks
			// an operand this opcode does not carry, which validation reports as
			// out of range. Everything here is an array load, so an instruction
			// costs no allocation and no loop.
			op0, op1 := -1, -1
			if layout.Count > 0 {
				if layout.Width0 == 1 {
					op0 = int(v.curInsts[v.ip+1])
				} else {
					op0 = int(v.curInsts[v.ip+2]) | int(v.curInsts[v.ip+1])<<8
				}
			}
			if layout.Count > 1 {
				at := v.ip + 1 + int(layout.Width0)
				if layout.Width1 == 1 {
					op1 = int(v.curInsts[at])
				} else {
					op1 = int(v.curInsts[at+1]) | int(v.curInsts[at])<<8
				}
			}
			if err := v.validateDispatch(op, op0, op1); err != nil {
				v.err = err
				return
			}
		}

		switch op {
		case parser.OpConstant:
			v.ip += 2
			cidx := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8

			v.stack[v.sp] = v.constants[cidx]
			v.sp++
		case parser.OpNull:
			v.stack[v.sp] = UndefinedValue
			v.sp++
		case parser.OpBinaryOp:
			v.ip++
			right := v.stack[v.sp-1]
			left := v.stack[v.sp-2]
			tok := token.Token(v.curInsts[v.ip])
			res, e := left.BinaryOp(tok, right)
			if e != nil {
				v.sp -= 2
				if e == ErrInvalidOperator {
					v.err = fmt.Errorf("invalid operation: %s %s %s",
						left.TypeName(), tok.String(), right.TypeName())
					return
				}
				v.err = e
				return
			}

			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}

			// Enforce the per-VM string/bytes size limits on every binary
			// operation result. The object methods guard against
			// DefaultConfig, but a VM configured with stricter limits must
			// be checked here so e.g. SetMaxStringLen(1<<10) cannot be
			// bypassed by concatenation.
			switch r := res.(type) {
			case *String:
				if v.config.MaxStringLen > 0 && len(r.Value) > v.config.MaxStringLen {
					v.err = ErrStringLimit
					return
				}
			case *Bytes:
				if v.config.MaxBytesLen > 0 && len(r.Value) > v.config.MaxBytesLen {
					v.err = ErrBytesLimit
					return
				}
			}

			v.stack[v.sp-2] = res
			v.sp--
		case parser.OpEqual:
			right := v.stack[v.sp-1]
			left := v.stack[v.sp-2]
			v.sp -= 2
			if left.Equals(right) {
				v.stack[v.sp] = TrueValue
			} else {
				v.stack[v.sp] = FalseValue
			}
			v.sp++
		case parser.OpNotEqual:
			right := v.stack[v.sp-1]
			left := v.stack[v.sp-2]
			v.sp -= 2
			if left.Equals(right) {
				v.stack[v.sp] = FalseValue
			} else {
				v.stack[v.sp] = TrueValue
			}
			v.sp++
		case parser.OpPop:
			v.sp--
		case parser.OpTrue:
			v.stack[v.sp] = TrueValue
			v.sp++
		case parser.OpFalse:
			v.stack[v.sp] = FalseValue
			v.sp++
		case parser.OpLNot:
			operand := v.stack[v.sp-1]
			v.sp--
			if operand.IsFalsy() {
				v.stack[v.sp] = TrueValue
			} else {
				v.stack[v.sp] = FalseValue
			}
			v.sp++
		case parser.OpBComplement:
			operand := v.stack[v.sp-1]
			v.sp--

			switch x := operand.(type) {
			case *Int:
				var res Object = NewInt(^x.Value)
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = res
				v.sp++
			default:
				v.err = fmt.Errorf("invalid operation: ^%s",
					operand.TypeName())
				return
			}
		case parser.OpMinus:
			operand := v.stack[v.sp-1]
			v.sp--

			switch x := operand.(type) {
			case *Int:
				var res Object = NewInt(-x.Value)
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = res
				v.sp++
			case *Float32:
				var res Object = &Float32{Value: -x.Value}
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = res
				v.sp++
			case *Float64:
				var res Object = &Float64{Value: -x.Value}
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = res
				v.sp++
			default:
				v.err = fmt.Errorf("invalid operation: -%s",
					operand.TypeName())
				return
			}
		case parser.OpJumpFalsy:
			v.ip += 2
			v.sp--
			if v.stack[v.sp].IsFalsy() {
				pos := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8
				v.ip = pos - 1
			}
		case parser.OpAndJump:
			v.ip += 2
			if v.stack[v.sp-1].IsFalsy() {
				pos := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8
				v.ip = pos - 1
			} else {
				v.sp--
			}
		case parser.OpOrJump:
			v.ip += 2
			if v.stack[v.sp-1].IsFalsy() {
				v.sp--
			} else {
				pos := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8
				v.ip = pos - 1
			}
		case parser.OpJump:
			pos := int(v.curInsts[v.ip+2]) | int(v.curInsts[v.ip+1])<<8
			v.ip = pos - 1
		case parser.OpSetGlobal:
			v.ip += 2
			v.sp--
			globalIndex := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8
			v.globals[globalIndex] = v.stack[v.sp]
		case parser.OpSetSelGlobal:
			v.ip += 3
			globalIndex := int(v.curInsts[v.ip-1]) | int(v.curInsts[v.ip-2])<<8
			numSelectors := int(v.curInsts[v.ip])

			// selectors and RHS value
			selectors := v.selectorScratch(numSelectors)
			val := v.stack[v.sp-numSelectors-1]
			v.sp -= numSelectors + 1
			e := indexAssign(v.globals[globalIndex], val, selectors)
			if e != nil {
				v.err = e
				return
			}
		case parser.OpGetGlobal:
			v.ip += 2
			globalIndex := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8
			val := v.globals[globalIndex]
			v.stack[v.sp] = val
			v.sp++
		case parser.OpArray:
			v.ip += 2
			numElements := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8

			elements := make([]Object, numElements)
			copy(elements, v.stack[v.sp-numElements:v.sp])
			v.sp -= numElements

			var arr Object = &Array{Value: elements}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}

			v.stack[v.sp] = arr
			v.sp++
		case parser.OpMap:
			v.ip += 2
			numElements := int(v.curInsts[v.ip]) | int(v.curInsts[v.ip-1])<<8
			// The key type is only known at run time, so it is checked here
			// rather than statically: a map built from dynamic values must fail
			// cleanly, never panic the host.
			start := v.sp - numElements
			if start < 0 || v.sp > len(v.stack) {
				v.err = dispatchError("map stack window out of range")
				return
			}
			kv := make(map[string]Object, numElements/2)
			for i := start; i < v.sp; i += 2 {
				key, ok := v.stack[i].(*String)
				if !ok {
					v.err = dispatchError("map key is not a string: %T", v.stack[i])
					return
				}
				kv[key.Value] = v.stack[i+1]
			}
			v.sp -= numElements

			var m Object = &Map{Value: kv}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}
			v.stack[v.sp] = m
			v.sp++
		case parser.OpError:
			value := v.stack[v.sp-1]
			var e Object = &Error{
				Value: value,
			}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}
			v.stack[v.sp-1] = e
		case parser.OpIndex:
			index := v.stack[v.sp-1]
			left := v.stack[v.sp-2]
			v.sp -= 2

			val, err := left.IndexGet(index)
			if err != nil {
				if err == ErrNotIndexable {
					v.err = fmt.Errorf("not indexable: %s", index.TypeName())
					return
				}
				if err == ErrInvalidIndexType {
					v.err = fmt.Errorf("invalid index type: %s",
						index.TypeName())
					return
				}
				v.err = err
				return
			}
			if val == nil {
				val = UndefinedValue
			}
			v.stack[v.sp] = val
			v.sp++
		case parser.OpIndex2:
			index := v.stack[v.sp-1]
			left := v.stack[v.sp-2]
			v.sp -= 2

			var (
				val Object
				ok  bool
			)
			var err error
			if ig, has := left.(indexGet2); has {
				val, ok, err = ig.IndexGet2(index)
			} else {
				val, err = left.IndexGet(index)
				ok = true
			}
			if err != nil {
				if err == ErrNotIndexable {
					v.err = fmt.Errorf("not indexable: %s", index.TypeName())
					return
				}
				if err == ErrInvalidIndexType {
					v.err = fmt.Errorf("invalid index type: %s",
						index.TypeName())
					return
				}
				v.err = err
				return
			}
			if val == nil {
				val = UndefinedValue
			}
			v.stack[v.sp] = val
			v.sp++
			if ok {
				v.stack[v.sp] = TrueValue
			} else {
				v.stack[v.sp] = FalseValue
			}
			v.sp++
		case parser.OpSliceIndex:
			high := v.stack[v.sp-1]
			low := v.stack[v.sp-2]
			left := v.stack[v.sp-3]
			v.sp -= 3

			switch left := left.(type) {
			case *Array:
				lo, hi, err := sliceIndices(low, high, int64(len(left.Value)))
				if err != nil {
					v.err = err
					return
				}
				left.mu.Lock()
				left.shared = true
				elemType := left.elemType
				left.mu.Unlock()
				var val Object = &Array{Value: left.Value[lo:hi], shared: true, elemType: elemType}
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = val
				v.sp++
			case *String:
				lo, hi, err := sliceIndices(low, high, int64(len(left.Value)))
				if err != nil {
					v.err = err
					return
				}
				var val Object = &String{Value: left.Value[lo:hi]}
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = val
				v.sp++
			case *Bytes:
				lo, hi, err := sliceIndices(low, high, int64(len(left.Value)))
				if err != nil {
					v.err = err
					return
				}
				var val Object = &Bytes{Value: left.Value[lo:hi]}
				v.allocs--
				if v.allocs == 0 {
					v.err = ErrObjectAllocLimit
					return
				}
				v.stack[v.sp] = val
				v.sp++
			default:
				v.err = fmt.Errorf("slice not supported for %s", left.TypeName())
				return
			}
		case parser.OpSliceIndexMax:
			maxObj := v.stack[v.sp-1]
			high := v.stack[v.sp-2]
			low := v.stack[v.sp-3]
			left := v.stack[v.sp-4]
			v.sp -= 4

			switch src := left.(type) {
			case *Array:
				lo, hi, max, err := sliceIndicesMax(low, high, maxObj, int64(len(src.Value)))
				if err != nil {
					v.err = err
					return
				}
				src.mu.Lock()
				src.shared = true
				elemType := src.elemType
				src.mu.Unlock()
				v.stack[v.sp] = &Array{Value: src.Value[lo:hi:max], shared: true, elemType: elemType}
			case *Bytes:
				lo, hi, max, err := sliceIndicesMax(low, high, maxObj, int64(len(src.Value)))
				if err != nil {
					v.err = err
					return
				}
				v.stack[v.sp] = &Bytes{Value: src.Value[lo:hi:max]}
			default:
				v.err = fmt.Errorf("3-index slice not supported for %s", left.TypeName())
				return
			}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}
			v.sp++
		case parser.OpCall:
			numArgs := int(v.curInsts[v.ip+1])
			spread := int(v.curInsts[v.ip+2])
			v.ip += 2

			value := v.stack[v.sp-1-numArgs]
			if !value.CanCall() {
				v.err = fmt.Errorf("not callable: %s", value.TypeName())
				return
			}

			if spread == 1 {
				v.sp--
				switch arr := v.stack[v.sp].(type) {
				case *Array:
					if !v.checkGrowStack(len(arr.Value)) {
						return
					}
					for _, item := range arr.Value {
						v.stack[v.sp] = item
						v.sp++
					}
					numArgs += len(arr.Value) - 1
				default:
					v.err = fmt.Errorf("not an array: %s", arr.TypeName())
					return
				}
			}

			if callee, ok := value.(*CompiledFunction); ok {
				if callee.VarArgs {
					// if the closure is variadic,
					// roll up all variadic parameters into an array
					realArgs := callee.NumParameters - 1
					varArgs := numArgs - realArgs
					if varArgs >= 0 {
						numArgs = realArgs + 1
						args := make([]Object, varArgs)
						spStart := v.sp - varArgs
						for i := spStart; i < v.sp; i++ {
							args[i-spStart] = v.stack[i]
						}
						v.stack[spStart] = &Array{Value: args}
						v.sp = spStart + 1
					}
				}
				if numArgs != callee.NumParameters {
					if callee.VarArgs {
						v.err = fmt.Errorf(
							"wrong number of arguments: want>=%d, got=%d",
							callee.NumParameters-1, numArgs)
					} else {
						v.err = fmt.Errorf(
							"wrong number of arguments: want=%d, got=%d",
							callee.NumParameters, numArgs)
					}
					return
				}

				if callee.ModulePath != "" {
					if cached, ok := v.moduleCache.Load(callee.ModulePath); ok {
						v.sp -= numArgs + 1
						v.stack[v.sp] = cached.(Object)
						v.sp++
						break
					}
				}

				// test if it's tail-call (disabled when defers are pending)
				if callee == v.curFrame.fn && len(v.curFrame.defers) == 0 { // recursion
					// Bounds-check the lookahead: the compiler always emits
					// OpReturn (or OpPop+OpReturn) after a self-call, but a
					// hand-crafted bytecode file may not. Degrade to a normal
					// call instead of panicking on a truncated stream.
					nextIdx := v.ip + 1
					tailCall := false
					if nextIdx < len(v.curInsts) {
						nextOp := v.curInsts[nextIdx]
						tailCall = nextOp == parser.OpReturn ||
							(nextOp == parser.OpPop &&
								nextIdx+1 < len(v.curInsts) &&
								v.curInsts[nextIdx+1] == parser.OpReturn)
					}
					if tailCall {
						for p := 0; p < numArgs; p++ {
							v.stack[v.curFrame.basePointer+p] =
								v.stack[v.sp-numArgs+p]
						}
						v.sp -= numArgs + 1
						v.ip = -1 // reset IP to beginning of the frame
						continue
					}
				}
				if v.framesIndex >= v.config.MaxFrames {
					v.err = ErrStackOverflow
					return
				}

				// update call frame
				v.curFrame.ip = v.ip // store current ip before call
				if v.framesIndex >= len(v.frames) {
					v.frames = append(v.frames, &frame{})
				}
				v.curFrame = v.frames[v.framesIndex]
				v.curFrame.fn = callee
				v.curFrame.freeVars = callee.Free
				v.curFrame.basePointer = v.sp - numArgs
				v.curFrame.defers = v.curFrame.defers[:0]
				v.curFrame.inDefer = false
				v.curFrame.modulePath = callee.ModulePath
				v.curInsts = callee.Instructions
				v.ip = -1
				v.framesIndex++
				v.sp = v.sp - numArgs + callee.NumLocals
				v.initLocals(numArgs)
			} else {
				callArgs := v.stack[v.sp-numArgs : v.sp]
				ret, e := value.Call(v.ctx, callArgs...)
				v.sp -= numArgs + 1

				// runtime error
				if e != nil {
					// Cancellation may make a blocking call fail before the
					// dispatch loop observes the abort and unwinds defers.
					if v.handleAbortError(e) {
						continue
					}
					if e == ErrWrongNumArguments {
						v.err = fmt.Errorf(
							"wrong number of arguments in call to '%s'",
							value.TypeName())
						return
					}
					if e, ok := e.(ErrInvalidArgumentType); ok {
						v.err = fmt.Errorf(
							"invalid type for argument '%s' in call to '%s': "+
								"expected %s, found %s",
							e.Name, value.TypeName(), e.Expected, e.Found)
						return
					}
					v.err = e
					return
				}

				// nil return -> undefined
				if ret == nil {
					ret = UndefinedValue
				}
				// Charge aggregate values built inside a builtin, not just one
				// object per call. Subtract allocations already reachable from
				// the arguments so identity/pass-through results stay cheap.
				// A scalar result always costs exactly one object, and no
				// argument subtraction can lower that, so skip the (locking)
				// aggregate walks for the common case.
				n := int64(1)
				if isAggregateObject(ret) {
					n = AggregateCost(ret)
					for _, a := range callArgs {
						n -= AggregateCost(a)
					}
					if n < 1 {
						n = 1
					}
				}
				if v.allocs > 0 {
					v.allocs -= n
					if v.allocs <= 0 {
						v.err = ErrObjectAllocLimit
						return
					}
				}
				v.stack[v.sp] = ret
				v.sp++
				// A builtin may have blocked until an abort was requested from
				// another goroutine (e.g. routine.stop). Force the cadence poll
				// on the next iteration so unwinding starts before more script
				// instructions run.
				ctxCheck = 0xFF
			}
		case parser.OpRoutine:
			numArgs := int(v.curInsts[v.ip+1])
			spread := int(v.curInsts[v.ip+2])
			v.ip += 2

			callee := v.stack[v.sp-1-numArgs]

			if spread == 1 {
				v.sp--
				switch arr := v.stack[v.sp].(type) {
				case *Array:
					if !v.checkGrowStack(len(arr.Value)) {
						return
					}
					for _, item := range arr.Value {
						v.stack[v.sp] = item
						v.sp++
					}
					numArgs += len(arr.Value) - 1
				default:
					v.err = fmt.Errorf("not an array: %s", arr.TypeName())
					return
				}
			}

			// Build args slice: [callee, arg0, arg1, ...]
			routineArgs := make([]Object, 1+numArgs)
			routineArgs[0] = callee
			for i := 0; i < numArgs; i++ {
				routineArgs[1+i] = v.stack[v.sp-numArgs+i]
			}
			v.sp -= numArgs + 1

			result, e := builtinStart(v.ctx, routineArgs...)
			if e != nil {
				v.err = e
				return
			}
			if result == nil {
				result = UndefinedValue
			}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}
			v.stack[v.sp] = result
			v.sp++
		case parser.OpDefer:
			numArgs := int(v.curInsts[v.ip+1])
			spread := int(v.curInsts[v.ip+2])
			v.ip += 2

			callee := v.stack[v.sp-1-numArgs]
			if !callee.CanCall() {
				v.err = fmt.Errorf("not callable: %s", callee.TypeName())
				return
			}

			if spread == 1 {
				v.sp--
				switch arr := v.stack[v.sp].(type) {
				case *Array:
					if !v.checkGrowStack(len(arr.Value)) {
						return
					}
					for _, item := range arr.Value {
						v.stack[v.sp] = item
						v.sp++
					}
					numArgs += len(arr.Value) - 1
				default:
					v.err = fmt.Errorf("not an array: %s", arr.TypeName())
					return
				}
			}

			// Capture function and arguments
			args := make([]Object, numArgs)
			for i := 0; i < numArgs; i++ {
				args[i] = v.stack[v.sp-numArgs+i]
			}
			v.curFrame.defers = append(v.curFrame.defers, deferredCall{
				fn:   callee,
				args: args,
			})

			// Pop function and args from stack (defer produces no value)
			v.sp -= numArgs + 1
		case parser.OpReturn:
			v.ip++
			var retVal Object
			if int(v.curInsts[v.ip]) == 1 {
				retVal = v.stack[v.sp-1]
			} else {
				retVal = UndefinedValue
			}
			if v.handleReturn(&retVal) {
				continue
			}
			if v.inAbortUnwind {
				// All pending defers have run; exit the run loop.
				return
			}
			v.stack[v.sp-1] = retVal
		case parser.OpDefineLocal:
			v.ip++
			localIndex := int(v.curInsts[v.ip])
			sp := v.curFrame.basePointer + localIndex

			// local variables can be mutated by other actions
			// so always store the copy of popped value
			val := v.stack[v.sp-1]
			v.sp--
			v.stack[sp] = val
		case parser.OpSetLocal:
			localIndex := int(v.curInsts[v.ip+1])
			v.ip++
			sp := v.curFrame.basePointer + localIndex

			// update pointee of v.stack[sp] instead of replacing the pointer
			// itself. this is needed because there can be free variables
			// referencing the same local variables.
			val := v.stack[v.sp-1]
			v.sp--
			if obj, ok := v.stack[sp].(*ObjectPtr); ok {
				*obj.Value = val
				val = obj
			}
			v.stack[sp] = val // also use a copy of popped value
		case parser.OpSetSelLocal:
			localIndex := int(v.curInsts[v.ip+1])
			numSelectors := int(v.curInsts[v.ip+2])
			v.ip += 2

			// selectors and RHS value
			selectors := v.selectorScratch(numSelectors)
			val := v.stack[v.sp-numSelectors-1]
			v.sp -= numSelectors + 1
			dst := v.stack[v.curFrame.basePointer+localIndex]
			if obj, ok := dst.(*ObjectPtr); ok {
				dst = *obj.Value
			}
			if e := indexAssign(dst, val, selectors); e != nil {
				v.err = e
				return
			}
		case parser.OpGetLocal:
			v.ip++
			localIndex := int(v.curInsts[v.ip])
			val := v.stack[v.curFrame.basePointer+localIndex]
			if obj, ok := val.(*ObjectPtr); ok {
				val = *obj.Value
			}
			v.stack[v.sp] = val
			v.sp++
		case parser.OpGetBuiltin:
			v.ip++
			builtinIndex := int(v.curInsts[v.ip])
			v.stack[v.sp] = builtinFuncs[builtinIndex]
			v.sp++
		case parser.OpClosure:
			v.ip += 3
			constIndex := int(v.curInsts[v.ip-1]) | int(v.curInsts[v.ip-2])<<8
			numFree := int(v.curInsts[v.ip])
			fn, ok := v.constants[constIndex].(*CompiledFunction)
			if !ok {
				v.err = fmt.Errorf("not function: %s", v.constants[constIndex].TypeName())
				return
			}
			free := make([]*ObjectPtr, numFree)
			for i := 0; i < numFree; i++ {
				switch freeVar := (v.stack[v.sp-numFree+i]).(type) {
				case *ObjectPtr:
					free[i] = freeVar
				default:
					free[i] = &ObjectPtr{
						Value: &v.stack[v.sp-numFree+i],
					}
				}
			}
			v.sp -= numFree
			cl := &CompiledFunction{
				Instructions:  fn.Instructions,
				NumLocals:     fn.NumLocals,
				NumParameters: fn.NumParameters,
				VarArgs:       fn.VarArgs,
				SourceMap:     fn.SourceMap,
				Free:          free,
			}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}
			v.stack[v.sp] = cl
			v.sp++
		case parser.OpGetFreePtr:
			v.ip++
			freeIndex := int(v.curInsts[v.ip])
			val := v.curFrame.freeVars[freeIndex]
			v.stack[v.sp] = val
			v.sp++
		case parser.OpGetFree:
			v.ip++
			freeIndex := int(v.curInsts[v.ip])
			val := *v.curFrame.freeVars[freeIndex].Value
			v.stack[v.sp] = val
			v.sp++
		case parser.OpSetFree:
			v.ip++
			freeIndex := int(v.curInsts[v.ip])
			*v.curFrame.freeVars[freeIndex].Value = v.stack[v.sp-1]
			v.sp--
		case parser.OpGetLocalPtr:
			v.ip++
			localIndex := int(v.curInsts[v.ip])
			sp := v.curFrame.basePointer + localIndex
			val := v.stack[sp]
			var freeVar *ObjectPtr
			if obj, ok := val.(*ObjectPtr); ok {
				freeVar = obj
			} else {
				freeVar = &ObjectPtr{Value: &val}
				v.stack[sp] = freeVar
			}
			v.stack[v.sp] = freeVar
			v.sp++
		case parser.OpSetSelFree:
			v.ip += 2
			freeIndex := int(v.curInsts[v.ip-1])
			numSelectors := int(v.curInsts[v.ip])

			// selectors and RHS value
			selectors := v.selectorScratch(numSelectors)
			val := v.stack[v.sp-numSelectors-1]
			v.sp -= numSelectors + 1
			e := indexAssign(*v.curFrame.freeVars[freeIndex].Value,
				val, selectors)
			if e != nil {
				v.err = e
				return
			}
		case parser.OpIteratorInit:
			var iterator Object
			dst := v.stack[v.sp-1]
			v.sp--
			if !dst.CanIterate() {
				v.err = fmt.Errorf("not iterable: %s", dst.TypeName())
				return
			}
			if ch, ok := dst.(*Chan); ok {
				// Inject the VM context so a blocked channel receive is
				// cancellable by Abort/context cancellation.
				iterator = &ChanIterator{core: ch.core, ctx: v.ctx, cur: UndefinedValue}
			} else {
				iterator = dst.Iterate()
			}
			v.allocs--
			if v.allocs == 0 {
				v.err = ErrObjectAllocLimit
				return
			}
			v.stack[v.sp] = iterator
			v.sp++
		case parser.OpIteratorNext:
			iterator, ok := v.stack[v.sp-1].(Iterator)
			if !ok {
				v.err = dispatchError("value is not an iterator: %T", v.stack[v.sp-1])
				return
			}
			v.sp--
			hasMore := iterator.Next()
			if ie, ok := iterator.(iteratorErr); ok {
				if err := ie.Err(); err != nil {
					// A cancelled blocked receive must unwind (so defers run)
					// rather than silently ending the loop.
					if v.handleAbortError(err) {
						continue
					}
					v.err = err
					return
				}
			}
			if hasMore {
				v.stack[v.sp] = TrueValue
			} else {
				v.stack[v.sp] = FalseValue
			}
			v.sp++
		case parser.OpIteratorKey:
			iterator, ok := v.stack[v.sp-1].(Iterator)
			if !ok {
				v.err = dispatchError("value is not an iterator: %T", v.stack[v.sp-1])
				return
			}
			v.sp--
			val := iterator.Key()
			v.stack[v.sp] = val
			v.sp++
		case parser.OpIteratorValue:
			iterator, ok := v.stack[v.sp-1].(Iterator)
			if !ok {
				v.err = dispatchError("value is not an iterator: %T", v.stack[v.sp-1])
				return
			}
			v.sp--
			val := iterator.Value()
			v.stack[v.sp] = val
			v.sp++
		case parser.OpSendChan:
			// stack: [chan, value] -> []
			val := v.stack[v.sp-1]
			chObj := v.stack[v.sp-2]
			v.sp -= 2
			ch, ok := chObj.(*Chan)
			if !ok {
				v.err = dispatchError("value is not a channel: %T", chObj)
				return
			}
			if err := ch.core.Send(v.ctx, val); err != nil {
				if v.handleAbortError(err) {
					continue
				}
				v.err = err
				return
			}
		case parser.OpRecvChan:
			// stack: [chan] -> [value]
			chObj := v.stack[v.sp-1]
			v.sp--
			ch, ok := chObj.(*Chan)
			if !ok {
				v.err = dispatchError("value is not a channel: %T", chObj)
				return
			}
			val, err := ch.core.Recv(v.ctx)
			if err != nil {
				if v.handleAbortError(err) {
					continue
				}
				v.err = err
				return
			}
			if val == nil {
				val = UndefinedValue
			}
			v.stack[v.sp] = val
			v.sp++
		case parser.OpRecvChan2:
			// stack: [chan] -> [value, ok]
			chObj := v.stack[v.sp-1]
			v.sp--
			ch, ok := chObj.(*Chan)
			if !ok {
				v.err = dispatchError("value is not a channel: %T", chObj)
				return
			}
			val, recvOk, err := ch.core.Recv2(v.ctx)
			if err != nil {
				if v.handleAbortError(err) {
					continue
				}
				v.err = err
				return
			}
			if val == nil {
				val = UndefinedValue
			}
			v.stack[v.sp] = val
			v.sp++
			if recvOk {
				v.stack[v.sp] = TrueValue
			} else {
				v.stack[v.sp] = FalseValue
			}
			v.sp++
		case parser.OpSuspend:
			return
		default:
			v.err = fmt.Errorf("unknown opcode: %d", v.curInsts[v.ip])
			return
		}
		if v.sp >= len(v.stack) && !v.checkGrowStack(0) {
			return
		}
	}
}

// handleReturn processes the return from the current frame, executing any
// deferred calls. Returns true if a compiled deferred function frame was
// set up and the caller should continue the run loop. Returns false when
// the return is complete and retVal has been updated with the final value.
//
// When v.inAbortUnwind is true, the function walks up the entire frame stack
// (not just defer-mode frames), running each frame's defers in LIFO order so
// that cancelled routines still get their defers executed.
func (v *VM) handleReturn(retVal *Object) bool {
	thisFrame := v.frames[v.framesIndex-1]
	unwinding := v.inAbortUnwind

	// Start executing defers for this frame if it has any
	if len(thisFrame.defers) > 0 && !thisFrame.inDefer {
		thisFrame.deferRetVal = *retVal
		thisFrame.inDefer = true
		v.sp = thisFrame.basePointer
		if v.runNextDefer(thisFrame) {
			return true // compiled deferred function frame set up
		}
		if v.err != nil && !unwinding {
			return false
		}
		*retVal = thisFrame.deferRetVal
		thisFrame.inDefer = false
		thisFrame.deferRetVal = nil
	}

	// Pop frames, handling any parent defer chains
	for {
		returning := v.frames[v.framesIndex-1]
		if returning.modulePath != "" && !unwinding {
			v.moduleCache.Store(returning.modulePath, *retVal)
			returning.modulePath = ""
		}
		v.framesIndex--
		if v.framesIndex <= 0 {
			return false
		}
		v.curFrame = v.frames[v.framesIndex-1]
		v.curInsts = v.curFrame.fn.Instructions
		v.ip = v.curFrame.ip
		v.sp = v.frames[v.framesIndex].basePointer

		// In abort-unwind mode, also run defers on frames that weren't
		// yet in defer mode - they had their body interrupted by abort.
		if unwinding && !v.curFrame.inDefer && len(v.curFrame.defers) > 0 {
			v.curFrame.deferRetVal = *retVal
			v.curFrame.inDefer = true
			v.sp = v.curFrame.basePointer
		}

		if !v.curFrame.inDefer {
			if unwinding && v.framesIndex > 1 {
				// Keep unwinding through frames without defers.
				continue
			}
			return false
		}

		// Parent is in defer mode - we just returned from a deferred call
		if len(v.curFrame.defers) > 0 {
			if v.runNextDefer(v.curFrame) {
				return true
			}
			if v.err != nil && !unwinding {
				return false
			}
		}
		// All defers for this frame are done
		*retVal = v.curFrame.deferRetVal
		v.curFrame.inDefer = false
		v.curFrame.deferRetVal = nil
	}
}

// runNextDefer pops the last deferred call from f and executes it.
// For compiled functions, it sets up a new frame and returns true.
// For builtins, it calls them directly and recurses for remaining defers,
// returning false when done. Sets v.err on errors.
func (v *VM) runNextDefer(f *frame) bool {
	for len(f.defers) > 0 {
		d := f.defers[len(f.defers)-1]
		f.defers = f.defers[:len(f.defers)-1]

		if callee, ok := d.fn.(*CompiledFunction); ok {
			// Push args on stack
			for _, arg := range d.args {
				v.stack[v.sp] = arg
				v.sp++
			}
			numArgs := len(d.args)

			// Handle varargs
			if callee.VarArgs {
				realArgs := callee.NumParameters - 1
				varArgs := numArgs - realArgs
				if varArgs >= 0 {
					numArgs = realArgs + 1
					args := make([]Object, varArgs)
					spStart := v.sp - varArgs
					for i := spStart; i < v.sp; i++ {
						args[i-spStart] = v.stack[i]
					}
					v.stack[spStart] = &Array{Value: args}
					v.sp = spStart + 1
				}
			}

			if numArgs != callee.NumParameters {
				if callee.VarArgs {
					v.err = fmt.Errorf(
						"wrong number of arguments: want>=%d, got=%d",
						callee.NumParameters-1, numArgs)
				} else {
					v.err = fmt.Errorf(
						"wrong number of arguments: want=%d, got=%d",
						callee.NumParameters, numArgs)
				}
				return false
			}

			if v.framesIndex >= v.config.MaxFrames {
				v.err = ErrStackOverflow
				return false
			}

			v.curFrame.ip = v.ip
			if v.framesIndex >= len(v.frames) {
				v.frames = append(v.frames, &frame{})
			}
			v.curFrame = v.frames[v.framesIndex]
			v.curFrame.fn = callee
			v.curFrame.freeVars = callee.Free
			v.curFrame.basePointer = v.sp - numArgs
			v.curFrame.defers = v.curFrame.defers[:0]
			v.curFrame.inDefer = false
			v.curFrame.modulePath = callee.ModulePath
			v.curInsts = callee.Instructions
			v.ip = -1
			v.framesIndex++
			v.sp = v.sp - numArgs + callee.NumLocals
			v.initLocals(numArgs)
			return true
		}

		// Non-compiled callable: call directly, discard return value
		_, e := d.fn.Call(v.ctx, d.args...)
		if e != nil {
			v.err = e
			return false
		}
	}
	return false
}

// initLocals initializes freshly allocated local slots after a call, preserving
// the argument slots.
func (v *VM) initLocals(numArgs int) {
	if v.curFrame == nil {
		return
	}
	for i := v.curFrame.basePointer + numArgs; i < v.sp && i < len(v.stack); i++ {
		v.stack[i] = UndefinedValue
	}
}

func (v *VM) checkGrowStack(added int) bool {
	should := v.sp + added
	if should < len(v.stack) {
		return true
	}
	if v.config.StackSize > 0 && should > v.config.StackSize {
		v.err = ErrStackOverflow
		return false
	}
	roundup := initialStackSize
	newSize := len(v.stack) * 2
	if should > newSize {
		newSize = (should + roundup) / roundup * roundup
	}
	if v.config.StackSize > 0 && newSize > v.config.StackSize {
		newSize = v.config.StackSize
	}
	new := make([]Object, newSize)
	copy(new, v.stack)
	v.stack = new
	return true
}

// IsStackEmpty tests if the stack is empty or not.
func (v *VM) IsStackEmpty() bool {
	return v.sp == 0
}

// clampSliceIndex clamps a slice index into [0, n].
func clampSliceIndex(i, n int64) int64 {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}

// sliceIndices resolves the low/high operands of a 2-index slice against a
// sequence of length n. Undefined means the default bound (0 and n); bounds are
// clamped to [0, n], and low > high is an error.
func sliceIndices(low, high Object, n int64) (lo, hi int64, err error) {
	if low != UndefinedValue {
		l, ok := low.(*Int)
		if !ok {
			return 0, 0, fmt.Errorf("invalid slice index type: %s", low.TypeName())
		}
		lo = l.Value
	}
	if high == UndefinedValue {
		hi = n
	} else {
		h, ok := high.(*Int)
		if !ok {
			return 0, 0, fmt.Errorf("invalid slice index type: %s", high.TypeName())
		}
		hi = h.Value
	}
	if lo > hi {
		return 0, 0, fmt.Errorf("invalid slice index: %d > %d", lo, hi)
	}
	return clampSliceIndex(lo, n), clampSliceIndex(hi, n), nil
}

// sliceIndicesMax resolves the low/high/max operands of a 3-index slice
// against a sequence of length n. Missing low means 0; a missing or negative
// high means n; max is raised to at least high and clamped to n. low > high is
// an error (the Go slice expression would panic otherwise).
func sliceIndicesMax(low, high, maxObj Object, n int64) (lo, hi, max int64, err error) {
	m, ok := maxObj.(*Int)
	if !ok {
		return 0, 0, 0, fmt.Errorf("invalid slice max type: %s", maxObj.TypeName())
	}
	max = m.Value

	if low != UndefinedValue {
		l, ok := low.(*Int)
		if !ok {
			return 0, 0, 0, fmt.Errorf("invalid slice index type: %s", low.TypeName())
		}
		lo = l.Value
	}
	if high == UndefinedValue {
		hi = n
	} else {
		h, ok := high.(*Int)
		if !ok {
			return 0, 0, 0, fmt.Errorf("invalid slice index type: %s", high.TypeName())
		}
		hi = h.Value
		if hi < 0 {
			hi = n
		}
	}
	lo = clampSliceIndex(lo, n)
	hi = clampSliceIndex(hi, n)
	if lo > hi {
		return 0, 0, 0, fmt.Errorf("invalid slice index: %d > %d", lo, hi)
	}
	if max < hi {
		max = hi
	}
	if max > n {
		max = n
	}
	return lo, hi, max, nil
}

// selectorScratch returns a per-VM buffer holding the numSelectors values at
// the top of the stack (the selector operands of a selector-set opcode). The
// VM is single-threaded, so the buffer can be reused for every execution
// instead of allocating a slice per assignment.
func (v *VM) selectorScratch(numSelectors int) []Object {
	if cap(v.selScratch) < numSelectors {
		v.selScratch = make([]Object, numSelectors)
	}
	selectors := v.selScratch[:numSelectors]
	base := v.sp - numSelectors
	for i := 0; i < numSelectors; i++ {
		selectors[i] = v.stack[base+i]
	}
	return selectors
}

func indexAssign(dst, src Object, selectors []Object) error {
	numSel := len(selectors)
	for sidx := numSel - 1; sidx > 0; sidx-- {
		next, err := dst.IndexGet(selectors[sidx])
		if err != nil {
			if err == ErrNotIndexable {
				return fmt.Errorf("not indexable: %s", dst.TypeName())
			}
			if err == ErrInvalidIndexType {
				return fmt.Errorf("invalid index type: %s",
					selectors[sidx].TypeName())
			}
			return err
		}
		dst = next
	}

	if err := dst.IndexSet(selectors[0], src); err != nil {
		if err == ErrNotIndexAssignable {
			return fmt.Errorf("not index-assignable: %s", dst.TypeName())
		}
		if err == ErrInvalidIndexValueType {
			return fmt.Errorf("invalid index value type: %s", src.TypeName())
		}
		return err
	}
	return nil
}

// handleAbortError reports whether err is a cancellation that should start the
// abort-unwind path (running defers) instead of terminating the run loop. It is
// used by blocking operations whose receive/send may observe ctx.Done() before
// the dispatch loop's periodic poll does.
func (v *VM) handleAbortError(err error) bool {
	if v.inAbortUnwind || !errors.Is(err, ErrVMAborted) {
		return false
	}
	if v.ctx.Err() == nil && atomic.LoadInt64(&v.aborting) == 0 {
		return false
	}
	v.Abort()
	v.abortingLocal = true
	return true
}

// dispatchError reports a bytecode backstop failure: crafted or truncated
// bytecode must produce a clean error, never a panic in the host.
func dispatchError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidBytecode, fmt.Sprintf(format, args...))
}

// The helpers below are methods rather than closures so the dispatch loop does
// not allocate a function value for each of them on every instruction.

func (v *VM) needStack(n int) error {
	if v.sp < n {
		return dispatchError("stack underflow: depth %d, need %d", v.sp, n)
	}
	return nil
}

func (v *VM) checkDispatchLocal(idx int) error {
	if v.curFrame == nil || v.curFrame.fn == nil ||
		idx < 0 || idx >= v.curFrame.fn.NumLocals ||
		v.curFrame.basePointer+idx >= len(v.stack) {
		return dispatchError("local index %d out of range", idx)
	}
	return nil
}

func (v *VM) checkDispatchGlobal(idx int) error {
	if idx < 0 || idx >= len(v.globals) {
		return dispatchError("global index %d out of range", idx)
	}
	return nil
}

func (v *VM) checkDispatchFree(idx int) error {
	if v.curFrame == nil || idx < 0 || idx >= len(v.curFrame.freeVars) {
		return dispatchError("free index %d out of range", idx)
	}
	return nil
}

// validateDispatch performs the runtime backstop checks that protect the
// dispatch loop from malformed bytecode. The static verifier runs before
// execution; this covers bytecode mutated or constructed by a host after
// verification.
func (v *VM) validateDispatch(op parser.Opcode, op0, op1 int) error {
	switch op {
	case parser.OpConstant:
		if idx := op0; idx < 0 || idx >= len(v.constants) {
			return dispatchError("constant index %d out of range", idx)
		}
	case parser.OpGetBuiltin:
		if idx := op0; idx < 0 || idx >= len(builtinFuncs) {
			return dispatchError("builtin index %d out of range", idx)
		}
	case parser.OpGetGlobal, parser.OpSetGlobal, parser.OpSetSelGlobal:
		if err := v.checkDispatchGlobal(op0); err != nil {
			return err
		}
		switch op {
		case parser.OpSetSelGlobal:
			if err := v.needStack(op1 + 1); err != nil {
				return err
			}
		case parser.OpSetGlobal:
			if err := v.needStack(1); err != nil {
				return err
			}
		}
	case parser.OpGetLocal, parser.OpSetLocal, parser.OpDefineLocal, parser.OpGetLocalPtr:
		if err := v.checkDispatchLocal(op0); err != nil {
			return err
		}
		if op != parser.OpGetLocal && op != parser.OpGetLocalPtr {
			if err := v.needStack(1); err != nil {
				return err
			}
		}
	case parser.OpSetSelLocal:
		if err := v.checkDispatchLocal(op0); err != nil {
			return err
		}
		if err := v.needStack(op1 + 1); err != nil {
			return err
		}
	case parser.OpGetFree, parser.OpSetFree, parser.OpGetFreePtr:
		if err := v.checkDispatchFree(op0); err != nil {
			return err
		}
		if op == parser.OpSetFree {
			if err := v.needStack(1); err != nil {
				return err
			}
		}
	case parser.OpSetSelFree:
		if err := v.checkDispatchFree(op0); err != nil {
			return err
		}
		if err := v.needStack(op1 + 1); err != nil {
			return err
		}
	case parser.OpClosure:
		if idx := op0; idx < 0 || idx >= len(v.constants) {
			return dispatchError("closure constant index %d out of range", idx)
		}
		if err := v.needStack(op1); err != nil {
			return err
		}
	case parser.OpPop, parser.OpMinus, parser.OpBComplement, parser.OpLNot, parser.OpError,
		parser.OpIteratorInit, parser.OpJumpFalsy, parser.OpAndJump, parser.OpOrJump:
		if err := v.needStack(1); err != nil {
			return err
		}
	case parser.OpEqual, parser.OpNotEqual, parser.OpBinaryOp, parser.OpIndex, parser.OpIndex2:
		if err := v.needStack(2); err != nil {
			return err
		}
	case parser.OpSliceIndex:
		if err := v.needStack(3); err != nil {
			return err
		}
	case parser.OpSliceIndexMax:
		if err := v.needStack(4); err != nil {
			return err
		}
	case parser.OpSendChan:
		if err := v.needStack(2); err != nil {
			return err
		}
	case parser.OpRecvChan, parser.OpRecvChan2:
		if err := v.needStack(1); err != nil {
			return err
		}
	case parser.OpArray, parser.OpMap:
		if err := v.needStack(op0); err != nil {
			return err
		}
		if op == parser.OpMap {
			n := op0
			for i := v.sp - n; i < v.sp; i += 2 {
				if i < 0 || i >= len(v.stack) {
					return dispatchError("map key stack index %d out of range", i)
				}
				if _, ok := v.stack[i].(*String); !ok {
					return dispatchError("map key is not a string: %T", v.stack[i])
				}
			}
		}
	case parser.OpCall, parser.OpRoutine, parser.OpDefer:
		if err := v.needStack(op0 + 1); err != nil {
			return err
		}
		if s := op1; s != 0 && s != 1 {
			return dispatchError("invalid spread flag %d", s)
		}
	case parser.OpReturn:
		if op0 == 1 {
			if err := v.needStack(1); err != nil {
				return err
			}
		}
	case parser.OpJump:
		target := op0
		if target < 0 || target >= len(v.curInsts) {
			return dispatchError("jump target %d out of range", target)
		}
	case parser.OpIteratorNext, parser.OpIteratorKey, parser.OpIteratorValue:
		if err := v.needStack(1); err != nil {
			return err
		}
		if _, ok := v.stack[v.sp-1].(Iterator); !ok {
			return dispatchError("value is not an iterator: %T", v.stack[v.sp-1])
		}
	}
	return nil
}
