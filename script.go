package rumo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"testing/fstest"

	bscalar "github.com/malivvan/binco/pkg/byte/scalar"
	bvalues "github.com/malivvan/binco/pkg/byte/values"
	bvarint "github.com/malivvan/binco/pkg/byte/varint"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
)

// Magic is a magic number every encoded Program starts with.
// format: [4]MAGIC [2]VERSION [4]SIZE [N]DATA [32]SHA256(DATA)
const Magic = "RUMO"

// FormatVersion is the current program/bytecode format version; bump on
// incompatible format change.
const FormatVersion uint16 = vm.BytecodeVersion

var (
	programGlobalIndicesCodec = bvalues.NewSortedMapSerializer[string, int](bvalues.String, bvarint.Int, nil)
	programGlobalsCodec       = bvalues.NewSliceSerializer[vm.Object](vm.ObjectCodec{}, nil)
)

// Script can simplify compilation and execution of embedded scripts.
type Script struct {
	variables       map[string]*Variable
	modules         *vm.ModuleMap
	path            string // path of the entrypoint within fsys
	fsys            fs.FS  // filesystem; set by NewScript, never nil
	root            string // abs path of the FS root on disk; "" = determine from CWD at compile time
	maxAllocs       int64
	maxConstObjects int
	maxStringLen    int
	maxBytesLen     int
	permissions     vm.Permissions
}

// NewScript creates a Script that reads its entrypoint from fsys at path.
//
// If fsys is nil, the current working directory is used (via os.DirFS).
// When path is absolute and fsys is nil, the FS is rooted at the directory
// containing path and the entrypoint becomes its base name.
//
// By default, the script runs with:
//   - deny-all Permissions (no file I/O, exec, env write, or chdir allowed);
//     call SetPermissions(vm.UnrestrictedPermissions()) to opt in.
//   - bounded resource limits (MaxAllocs, MaxStringLen, MaxBytesLen from
//     vm.DefaultConfig); call SetMaxAllocs(-1) etc. or pass vm.UnlimitedConfig()
//     to disable limits for trusted scripts.
func NewScript(fsys fs.FS, path string) *Script {
	root := ""
	if fsys == nil {
		if filepath.IsAbs(path) {
			// Absolute path with nil FS: root the FS at the file's directory.
			root = filepath.Dir(path)
			path = filepath.Base(path)
			fsys = os.DirFS(root)
		} else {
			// Relative path: use the current working directory.
			fsys = os.DirFS(".")
		}
	}
	return &Script{
		fsys:            fsys,
		path:            path,
		root:            root,
		variables:       make(map[string]*Variable),
		maxAllocs:       0, // 0 = use DefaultConfig.MaxAllocs (bounded safe default)
		maxConstObjects: -1,
	}
}

// MapFS creates an fs.FS backed by the provided in-memory map of filename → content.
// It is a convenience wrapper for creating in-memory filesystems (e.g. for tests
// or scripts whose source is generated at runtime).
func MapFS(files map[string][]byte) fs.FS {
	m := make(fstest.MapFS, len(files))
	for name, data := range files {
		m[name] = &fstest.MapFile{Data: data}
	}
	return m
}

// Add adds a new variable or updates an existing variable to the script.
func (s *Script) Add(name string, value interface{}) error {
	obj, err := vm.FromInterface(value)
	if err != nil {
		return err
	}
	s.variables[name] = &Variable{
		name:  name,
		value: obj,
	}
	return nil
}

// Remove removes (undefines) an existing variable for the script. It returns
// false if the variable name is not defined.
func (s *Script) Remove(name string) bool {
	if _, ok := s.variables[name]; !ok {
		return false
	}
	delete(s.variables, name)
	return true
}

// SetImports sets import modules.
func (s *Script) SetImports(modules *vm.ModuleMap) {
	if modules == nil {
		s.modules = Modules()
		return
	}
	s.modules = modules
}

// SetMaxAllocs sets the maximum number of objects allocations during the run
// time. Compiled script will return ErrObjectAllocLimit error if it
// exceeds this limit.
func (s *Script) SetMaxAllocs(n int64) {
	s.maxAllocs = n
}

// SetMaxConstObjects sets the maximum number of objects in the compiled
// constants.
func (s *Script) SetMaxConstObjects(n int) {
	s.maxConstObjects = n
}

// SetPermissions configures which privileged os-module operations the script is
// allowed to perform. The zero value of Permissions (default) denies all
// operations; use vm.UnrestrictedPermissions() to allow everything, or set
// individual Allow* fields to grant only the capabilities your script needs.
func (s *Script) SetPermissions(p vm.Permissions) {
	s.permissions = p
}

// SetMaxStringLen sets the maximum byte-length for string values produced
// during script execution. Zero (the default) defers to DefaultConfig.
func (s *Script) SetMaxStringLen(n int) {
	s.maxStringLen = n
}

// SetMaxBytesLen sets the maximum bytes length for the compiled script.
// Zero uses the VM default; -1 disables the limit for trusted scripts.
func (s *Script) SetMaxBytesLen(n int) {
	s.maxBytesLen = n
}

// resolveImportPaths returns the absolute (OS-level) importBase and importDir
// for this script. importBase is the security root of the FS; importDir is the
// directory of the entrypoint within that root.
func (s *Script) resolveImportPaths() (importBase, importDir string, err error) {
	base := s.root
	if base == "" {
		// Custom FS or nil FS with relative path: mount the FS at CWD when one
		// is available. On platforms without an OS-level working directory
		// (js/wasm, sandboxes), fall back to a synthetic absolute root so
		// imports remain resolvable against the script's fs.FS.
		if wd, werr := os.Getwd(); werr == nil {
			base = wd
		} else {
			base = "/"
		}
	}
	dir := filepath.Join(base, filepath.Dir(filepath.FromSlash(s.path)))
	return base, dir, nil
}

// Compile compiles the script with all the defined variables and returns Program object.
func (s *Script) Compile() (*Program, error) {
	symbolTable, globals, err := s.prepCompile()
	if err != nil {
		return nil, err
	}

	// Read the script source from the filesystem.
	rawInput, err := fs.ReadFile(s.fsys, s.path)
	if err != nil {
		return nil, fmt.Errorf("reading script %q: %w", s.path, err)
	}
	input := normalizeSource(rawInput)

	// Derive OS-level absolute paths for the compiler's import machinery.
	importBase, importDir, err := s.resolveImportPaths()
	if err != nil {
		return nil, err
	}

	// Use only the base filename as the source name so that SourceFile paths
	// in the FileSet (and thus Info.SourceFiles) are relative to the entrypoint
	// directory rather than the FS root.
	srcName := filepath.Base(filepath.FromSlash(s.path))

	fileSet := parser.NewFileSet()
	srcFile := fileSet.AddFile(srcName, -1, len(input))
	p := parser.NewParser(srcFile, input, nil)
	file, err := p.ParseFile()
	if err != nil {
		return nil, err
	}

	c := vm.NewCompiler(srcFile, symbolTable, nil, s.modules, nil)
	c.SetLimits(s.maxStringLen, s.maxBytesLen)
	c.EnableFileImport(true)
	// First call sets importBase; second call updates importDir without changing importBase.
	c.SetImportDir(importBase)
	c.SetImportFS(s.fsys)
	c.SetImportDir(importDir)
	if err := c.Compile(file); err != nil {
		return nil, err
	}

	// reduce globals size
	globals = globals[:symbolTable.MaxSymbols()+1]

	// global symbol names to indexes
	indices := make(map[string]int, len(globals))
	for _, name := range symbolTable.Names() {
		symbol, _, _ := symbolTable.Resolve(name, false)
		if symbol.Scope == vm.ScopeGlobal {
			indices[name] = symbol.Index
		}
	}

	// remove duplicates from constants
	bytecode := c.Bytecode()
	bytecode.RemoveDuplicates()

	// check the constant objects limit
	if s.maxConstObjects >= 0 {
		cnt := bytecode.CountObjects()
		if cnt > s.maxConstObjects {
			return nil, fmt.Errorf("exceeding constant objects limit: %d", cnt)
		}
	}
	return &Program{
		id:            programIDCounter.Add(1),
		globalIndices: indices,
		bytecode:      bytecode,
		globals:       globals,
		maxAllocs:     s.maxAllocs,
		maxStringLen:  s.maxStringLen,
		maxBytesLen:   s.maxBytesLen,
		permissions:   s.permissions,
	}, nil
}

func normalizeSource(input []byte) []byte {
	input = bytes.TrimPrefix(input, []byte{0xEF, 0xBB, 0xBF})
	if bytes.HasPrefix(input, []byte("#!")) {
		if idx := bytes.IndexByte(input, '\n'); idx >= 0 {
			return input[idx+1:]
		}
		return []byte{}
	}
	return input
}

// Run compiles and runs the scripts. Use returned compiled object to access
// global variables.
func (s *Script) Run() (program *Program, err error) {
	program, err = s.Compile()
	if err != nil {
		return
	}
	err = program.Run()
	return
}

// RunContext is like Run but includes a context.
func (s *Script) RunContext(ctx context.Context) (program *Program, err error) {
	program, err = s.Compile()
	if err != nil {
		return
	}
	err = program.RunContext(ctx)
	return
}

func (s *Script) prepCompile() (symbolTable *vm.SymbolTable, globals []vm.Object, err error) {
	var names []string
	for name := range s.variables {
		names = append(names, name)
	}
	sort.Strings(names)

	symbolTable = vm.NewSymbolTable()
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symbolTable.DefineBuiltin(idx, fn.Name)
	}

	globals = make([]vm.Object, vm.DefaultConfig.GlobalsSize)

	for idx, name := range names {
		symbol := symbolTable.Define(name)
		if symbol.Index != idx {
			panic(fmt.Errorf("wrong symbol index: %d != %d",
				idx, symbol.Index))
		}
		globals[symbol.Index] = s.variables[name].value
	}
	return
}

// Program is a compiled instance of the user script. Use Script.Compile() to
// create Compiled object.
// programIDCounter is incremented for every new Program to give it a
// stable, portable unique identity used for consistent lock ordering in
// Program.Equals (replacing the old unsafe.Pointer comparison).
var programIDCounter atomic.Int64

type Program struct {
	id            int64
	globalIndices map[string]int
	bytecode      *vm.Bytecode
	globals       []vm.Object
	maxAllocs     int64
	maxStringLen  int
	maxBytesLen   int
	args          []string
	permissions   vm.Permissions
	stdin         io.Reader
	stdout        io.Writer
	lock          sync.RWMutex
}

// SetStdin overrides the reader used for the script's standard input. When nil
// (the default), os.Stdin is used.
func (p *Program) SetStdin(r io.Reader) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.stdin = r
}

// SetStdout overrides the writer used for the script's standard output. When
// nil (the default), os.Stdout is used.
func (p *Program) SetStdout(w io.Writer) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.stdout = w
}

// SetArgs sets the argument list that will be visible to the script via args().
func (p *Program) SetArgs(args []string) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.args = args
}

// SetPermissions updates the permission policy for future Run/RunContext calls.
func (p *Program) SetPermissions(perm vm.Permissions) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.permissions = perm
}

// SetMaxStringLen updates the maximum string length for future Run/RunContext calls.
func (p *Program) SetMaxStringLen(n int) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.maxStringLen = n
}

// SetMaxBytesLen sets the maximum bytes length for the program.
func (p *Program) SetMaxBytesLen(n int) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.maxBytesLen = n
}

// Bytecode returns the compiled bytecode of the Program.
func (p *Program) Bytecode() *vm.Bytecode {
	p.lock.RLock()
	defer p.lock.RUnlock()
	if p.bytecode == nil {
		return nil
	}
	return p.bytecode.Clone()
}

// Unmarshal deserializes the Program from a byte slice.
// The global Modules() map is used to resolve imported builtin modules.
// Use UnmarshalWithModules to supply a custom module map (e.g. when the
// compiled script imports modules not present in the standard library).
func (p *Program) Unmarshal(b []byte) error {
	return p.UnmarshalWithModules(b, Modules())
}

// UnmarshalWithModules deserializes the Program from a byte slice using the
// provided module map to resolve imported builtin modules.  Pass a ModuleMap
// that contains every builtin module referenced by the compiled bytecode;
// the global Modules() map is a sensible starting point for standard-library
// modules, and custom modules can be added via ModuleMap.AddBuiltinModule.
func (p *Program) UnmarshalWithModules(b []byte, modules *vm.ModuleMap) (err error) {
	p.lock.Lock()
	defer p.lock.Unlock()

	// header: [4]MAGIC [2]VERSION [4]SIZE = 10 bytes; tail: [32]SHA256
	if len(b) < 42 {
		return fmt.Errorf("invalid byte slice length: %d", len(b))
	}
	head := b[:10]
	body := b[10 : len(b)-32]
	tail := b[len(b)-32:]

	if string(head[:4]) != Magic {
		return fmt.Errorf("invalid magic number: %q", string(head[:4]))
	}
	ver, _, err := bscalar.Uint16.Unmarshal(head[4:6])
	if err != nil {
		return fmt.Errorf("invalid bytecode version: %w", err)
	}
	if ver != FormatVersion {
		return fmt.Errorf("incompatible bytecode version: got %d, want %d", ver, FormatVersion)
	}
	size, _, err := bscalar.Uint32.Unmarshal(head[6:10])
	if err != nil {
		return fmt.Errorf("invalid bytecode size: %w", err)
	}
	if size != uint32(len(body)) {
		return fmt.Errorf("invalid size: %d != %d", size, len(body))
	}
	wantSum := sha256.Sum256(body)
	if string(tail) != string(wantSum[:]) {
		return fmt.Errorf("invalid sha256 checksum: file may be corrupted or tampered")
	}

	n := 0
	var read int
	p.globalIndices, read, err = programGlobalIndicesCodec.Unmarshal(body[n:])
	n += read
	if err != nil {
		return err
	}
	p.globals, read, err = programGlobalsCodec.Unmarshal(body[n:])
	n += read
	if err != nil {
		return err
	}
	p.maxAllocs, read, err = bvarint.Int64.Unmarshal(body[n:])
	n += read
	if err != nil {
		return err
	}
	p.maxStringLen, read, err = bvarint.Int.Unmarshal(body[n:])
	n += read
	if err != nil {
		return err
	}
	p.maxBytesLen, read, err = bvarint.Int.Unmarshal(body[n:])
	n += read
	if err != nil {
		return err
	}
	var permBits uint32
	permBits, read, err = bvarint.Uint32.Unmarshal(body[n:])
	n += read
	if err != nil {
		return err
	}
	// Embedded permissions are metadata only: untrusted bytecode must never
	// grant itself capabilities. Hosts opt in explicitly via SetPermissions.
	_ = vm.DecodePermissions(permBits)
	p.permissions = vm.Permissions{}

	if modules == nil {
		modules = vm.NewModuleMap()
	}
	p.bytecode = &vm.Bytecode{}
	err = p.bytecode.Unmarshal(body[n:], modules)
	if err != nil {
		return err
	}

	if err := vm.VerifyBytecode(p.bytecode, vm.VerifyOptions{
		GlobalsSize: len(p.globals),
		StackSize:   vm.DefaultConfig.StackSize,
	}); err != nil {
		return err
	}

	return nil
}

// Marshal serializes the Program into a byte slice.
func (p *Program) Marshal() ([]byte, error) {
	p.lock.RLock()
	defer p.lock.RUnlock()

	code, err := p.bytecode.Marshal()
	if err != nil {
		return nil, err
	}

	n := 0
	data := make([]byte,
		programGlobalIndicesCodec.Size(p.globalIndices)+
			programGlobalsCodec.Size(p.globals)+
			bvarint.Int64.Size(p.maxAllocs)+
			bvarint.Int.Size(p.maxStringLen)+
			bvarint.Int.Size(p.maxBytesLen)+
			bvarint.Uint32.Size(vm.EncodePermissions(p.permissions)))
	n += programGlobalIndicesCodec.Marshal(p.globalIndices, data[n:])
	n += programGlobalsCodec.Marshal(p.globals, data[n:])
	n += bvarint.Int64.Marshal(p.maxAllocs, data[n:])
	n += bvarint.Int.Marshal(p.maxStringLen, data[n:])
	n += bvarint.Int.Marshal(p.maxBytesLen, data[n:])
	n += bvarint.Uint32.Marshal(vm.EncodePermissions(p.permissions), data[n:])
	if n != len(data) {
		return nil, fmt.Errorf("encoded length mismatch: %d != %d", n, len(data))
	}

	body := append(data, code...)

	var head [10]byte
	copy(head[0:4], Magic)
	bscalar.Uint16.Marshal(FormatVersion, head[4:6])
	bscalar.Uint32.Marshal(uint32(len(body)), head[6:10])

	var tail [32]byte
	sum := sha256.Sum256(body)
	copy(tail[:], sum[:])

	return append(append(head[:], body...), tail[:]...), nil
}

// Run executes the compiled script in the virtual machine.
func (p *Program) Run() error {
	// Snapshot program state under a brief read lock.
	p.lock.RLock()
	globals := make([]vm.Object, len(p.globals))
	copy(globals, p.globals)
	bytecode := p.bytecode
	maxAllocs := p.maxAllocs
	maxStringLen := p.maxStringLen
	maxBytesLen := p.maxBytesLen
	args := p.args
	permissions := p.permissions
	stdin := p.stdin
	stdout := p.stdout
	p.lock.RUnlock()

	v := vm.NewVM(context.Background(), bytecode, globals, &vm.Config{MaxAllocs: maxAllocs, MaxStringLen: maxStringLen, MaxBytesLen: maxBytesLen, Permissions: permissions})
	// Always override Args so the script never inherits os.Args from the VM default.
	// Default to an empty slice when the caller did not call SetArgs.
	if args == nil {
		args = []string{}
	}
	v.Args = args
	if stdin != nil {
		v.In = stdin
	}
	if stdout != nil {
		v.Out = stdout
	}
	err := v.Run()

	// Write back modified globals under a brief write lock.
	p.lock.Lock()
	copy(p.globals, globals)
	p.lock.Unlock()

	return err
}

// RunContext is like Run but includes a context.
func (p *Program) RunContext(ctx context.Context) (err error) {
	// Snapshot program state under a brief read lock.
	p.lock.RLock()
	globals := make([]vm.Object, len(p.globals))
	copy(globals, p.globals)
	bytecode := p.bytecode
	maxAllocs := p.maxAllocs
	maxStringLen := p.maxStringLen
	maxBytesLen := p.maxBytesLen
	args := p.args
	permissions := p.permissions
	stdin := p.stdin
	stdout := p.stdout
	p.lock.RUnlock()

	v := vm.NewVM(ctx, bytecode, globals, &vm.Config{MaxAllocs: maxAllocs, MaxStringLen: maxStringLen, MaxBytesLen: maxBytesLen, Permissions: permissions})
	// Always override Args so the script never inherits os.Args from the VM default.
	// Default to an empty slice when the caller did not call SetArgs.
	if args == nil {
		args = []string{}
	}
	v.Args = args
	if stdin != nil {
		v.In = stdin
	}
	if stdout != nil {
		v.Out = stdout
	}
	ch := make(chan error, 1)
	go func() {
		ch <- v.Run()
	}()

	select {
	case <-ctx.Done():
		v.Abort()
		// The run goroutine reports the abort error; callers need the
		// cancellation reason, so the value is intentionally discarded.
		<-ch //nolint:errcheck // deliberate discard of the abort error
		err = ctx.Err()
	case runErr := <-ch:
		// The run loop observes the same context, so when the deadline
		// expires it can return ErrVMAborted before this select runs. Both
		// cases are then ready and Go picks one at random, which used to
		// surface the abort error instead of the context error. Prefer the
		// context's error whenever the context is already done.
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		} else {
			err = runErr
		}
	}

	// Write back modified globals under a brief write lock.
	p.lock.Lock()
	copy(p.globals, globals)
	p.lock.Unlock()

	return
}

// Clone creates a new copy of Compiled. Cloned copies are safe for concurrent
// use by multiple goroutines.
func (p *Program) Clone() *Program {
	p.lock.RLock()
	defer p.lock.RUnlock()

	clone := &Program{
		id:            programIDCounter.Add(1),
		globalIndices: make(map[string]int, len(p.globalIndices)),
		bytecode:      p.bytecode.ShallowClone(),
		globals:       make([]vm.Object, len(p.globals)),
		maxAllocs:     p.maxAllocs,
		maxStringLen:  p.maxStringLen,
		maxBytesLen:   p.maxBytesLen,
		permissions:   p.permissions,
		args:          append([]string(nil), p.args...),
		stdin:         p.stdin,
		stdout:        p.stdout,
	}
	for k, v := range p.globalIndices {
		clone.globalIndices[k] = v
	}
	// deep-copy global objects so mutations in the clone do not affect
	// the original (or vice versa). (Issue #10)
	for idx, g := range p.globals {
		if g == nil {
			continue
		}
		// Compiled functions need their captured variable cells isolated too:
		// Copy shares the *ObjectPtr cells by design (they are variable
		// pointers), which would leak closure state between clones.
		if fn, ok := g.(*vm.CompiledFunction); ok {
			clone.globals[idx] = vm.IsolateClosureFree(fn)
			continue
		}
		clone.globals[idx] = g.Copy()
	}
	return clone
}

// IsDefined returns true if the variable name is defined (has value) before or
// after the execution.
func (p *Program) IsDefined(name string) bool {
	p.lock.RLock()
	defer p.lock.RUnlock()

	idx, ok := p.globalIndices[name]
	if !ok {
		return false
	}
	v := p.globals[idx]
	if v == nil {
		return false
	}
	return v != vm.UndefinedValue
}

// Get returns a variable identified by the name.
func (p *Program) Get(name string) *Variable {
	p.lock.RLock()
	defer p.lock.RUnlock()

	value := vm.UndefinedValue
	if idx, ok := p.globalIndices[name]; ok {
		value = p.globals[idx]
		if value == nil {
			value = vm.UndefinedValue
		}
	}
	return &Variable{
		name:  name,
		value: value,
	}
}

// GetAll returns all the variables that are defined by the compiled script.
func (p *Program) GetAll() []*Variable {
	p.lock.RLock()
	defer p.lock.RUnlock()

	var vars []*Variable
	for name, idx := range p.globalIndices {
		value := p.globals[idx]
		if value == nil {
			value = vm.UndefinedValue
		}
		vars = append(vars, &Variable{
			name:  name,
			value: value,
		})
	}
	return vars
}

// Set replaces the value of a global variable identified by the name. An error
// will be returned if the name was not defined during compilation.
func (p *Program) Set(name string, value interface{}) error {
	p.lock.Lock()
	defer p.lock.Unlock()

	obj, err := vm.FromInterface(value)
	if err != nil {
		return err
	}
	idx, ok := p.globalIndices[name]
	if !ok {
		return fmt.Errorf("'%s' is not defined", name)
	}
	p.globals[idx] = obj
	return nil
}

// Equals compares two Program objects for equality.
func (p *Program) Equals(other *Program) bool {
	// Short-circuit: a program always equals itself.
	if p == other {
		p.lock.RLock()
		defer p.lock.RUnlock()
		return true
	}

	// Acquire locks in a consistent order (by stable integer ID) to avoid
	// deadlock when two goroutines call a.Equals(b) and b.Equals(a)
	// concurrently.  Using integer IDs instead of pointer addresses avoids
	// undefined behaviour under moving GCs (issue 6.3).
	first, second := &p.lock, &other.lock
	if p.id > other.id {
		first, second = second, first
	}
	first.RLock()
	defer first.RUnlock()
	second.RLock()
	defer second.RUnlock()

	if len(p.globalIndices) != len(other.globalIndices) {
		return false
	}
	for k, v := range p.globalIndices {
		if ov, ok := other.globalIndices[k]; !ok || v != ov {
			return false
		}
	}
	if len(p.globals) != len(other.globals) {
		return false
	}
	for i, v := range p.globals {
		if ov := other.globals[i]; v != ov {
			return false
		}
	}
	if p.maxAllocs != other.maxAllocs {
		return false
	}
	if !p.bytecode.Equals(other.bytecode) {
		return false
	}
	return true
}
