package rumo

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sort"
	"strings"

	bscalar "github.com/malivvan/binco/pkg/byte/scalar"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
	"github.com/malivvan/rumo/vm/parser"
)

// Modules returns a fresh module map containing all currently registered
// standard library modules. A new map is built on every call so that modules
// added to BuiltinModules or SourceModules after startup are always reflected.
// Callers that need a stable snapshot should capture the result once and reuse
// it; callers that want to pick up late-registered modules should call Modules
// each time they create a new Script or VM.
func Modules() *vm.ModuleMap {
	return GetModuleMap(AllModuleNames()...)
}

// Exports returns a fresh export map of all currently registered standard
// library modules. Like Modules, it is recomputed on every call so that
// modules added after startup are visible.
func Exports() map[string]map[string]*module.Export {
	return GetExportMap(AllModuleNames()...)
}

// CompileOnly compiles the script at inputFile and writes the compiled binary
// into outputFile.
func CompileOnly(inputFile, outputFile string) (err error) {
	program, err := compileSrc(inputFile)
	if err != nil {
		return
	}

	if outputFile == "" {
		outputFile = basename(inputFile) + ".out"
	}

	out, err := os.Create(outputFile)
	if err != nil {
		return
	}
	defer func() {
		if err != nil {
			_ = out.Close()
		} else {
			err = out.Close()
		}
	}()

	b, err := program.Marshal()
	if err != nil {
		return
	}
	_, err = out.Write(b)
	if err != nil {
		return fmt.Errorf("error writing to output file %s: %w", outputFile, err)
	}

	return
}

// CompileAndRun compiles the script at inputFile and executes it.
func CompileAndRun(ctx context.Context, inputFile string, args []string) (err error) {
	p, err := compileSrc(inputFile)
	if err != nil {
		return
	}
	p.SetArgs(args)
	err = p.RunContext(ctx)
	return
}

// RunCompiled reads the compiled binary from file and executes it.
func RunCompiled(ctx context.Context, data []byte, args []string) (err error) {
	return RunCompiledWithModules(ctx, data, args, Modules())
}

// RunCompiledWithModules reads the compiled binary and executes it using the
// provided module map for deserialization.  Use this variant when the compiled
// script imports custom builtin modules that are not part of the standard
// library; pass a ModuleMap that contains both the standard modules and any
// custom ones required by the bytecode.
func RunCompiledWithModules(ctx context.Context, data []byte, args []string, modules *vm.ModuleMap) (err error) {
	p := &Program{}
	err = p.UnmarshalWithModules(data, modules)
	if err != nil {
		return
	}
	p.SetArgs(args)
	err = p.RunContext(ctx)
	return
}

// Completer implements shell.AutoCompleter for the REPL, providing
// tab-completion for builtin functions, globally imported module names,
// user-defined symbols, and module member access (e.g. fmt.println).
type Completer struct {
	exports     map[string]map[string]*module.Export
	symbolTable *vm.SymbolTable
}

func (c *Completer) Do(line []rune, pos int) ([][]rune, int) {
	// Walk backwards from cursor to find the current token.
	start := pos
	for start > 0 && (isIdentChar(line[start-1]) || line[start-1] == '.') {
		start--
	}
	text := string(line[start:pos])

	// Module member completion (e.g. "fmt.pr" → "intln", "intf", …).
	if dotIdx := strings.LastIndex(text, "."); dotIdx >= 0 {
		modName := text[:dotIdx]
		memberPrefix := text[dotIdx+1:]
		exports, ok := c.exports[modName]
		if !ok {
			return nil, 0
		}
		var candidates [][]rune
		for name := range exports {
			if strings.HasPrefix(name, memberPrefix) {
				candidates = append(candidates, []rune(name[len(memberPrefix):]))
			}
		}
		sort.Slice(candidates, func(i, j int) bool {
			return string(candidates[i]) < string(candidates[j])
		})
		return candidates, len(memberPrefix)
	}

	// Top-level completion: symbol table contains builtins, globally imported
	// module names, and any user-defined variables from earlier REPL lines.
	prefix := text
	seen := make(map[string]bool)
	var candidates [][]rune
	for _, name := range c.symbolTable.Names() {
		if seen[name] || strings.HasPrefix(name, "__") {
			continue
		}
		if strings.HasPrefix(name, prefix) {
			seen[name] = true
			candidates = append(candidates, []rune(name[len(prefix):]))
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return string(candidates[i]) < string(candidates[j])
	})
	return candidates, len(prefix)
}

type ReadLine interface {
	ReadLine() (line string, err error)
}

type readLine struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	prompt string
	buffer bytes.Buffer
	reader *bufio.Reader
	eof    bool
}

// maxREPLLineLen caps how large a single REPL input line may grow. A longer
// line is rejected with an error instead of buffering gigabytes of input.
const maxREPLLineLen = 1 << 20

func (rl *readLine) ReadLine() (line string, err error) {
	_, err = rl.stdout.Write([]byte(rl.prompt))
	if err != nil {
		return "", err
	}
	if rl.reader == nil {
		rl.reader = bufio.NewReader(rl.stdin)
	}
	rl.buffer.Reset()
	for {
		part, readErr := rl.reader.ReadSlice('\n')
		rl.buffer.Write(part)
		if readErr == nil {
			break
		}
		if readErr == bufio.ErrBufferFull {
			if rl.buffer.Len() > maxREPLLineLen {
				return "", fmt.Errorf("input line exceeds %d bytes", maxREPLLineLen)
			}
			continue
		}
		if readErr == io.EOF {
			if rl.eof {
				return "", io.EOF
			}
			rl.eof = true
			line = strings.TrimRight(rl.buffer.String(), "\r\n")
			if line == "" {
				return "", io.EOF
			}
			return line, nil
		}
		return "", readErr
	}
	line = strings.TrimRight(rl.buffer.String(), "\r\n")
	return line, nil
}

// ReadlineFactory is the signature of a function that creates a ReadLine for
// the given prompt, streams and completer. Callers can replace the default
// line-reader with a richer implementation (e.g. one backed by a readline
// library) by calling SetReadlineFactory.
type ReadlineFactory func(prompt string, stdin io.Reader, stdout, stderr io.Writer) func(completer *Completer) (ReadLine, error)

var newReadline ReadlineFactory = func(prompt string, stdin io.Reader, stdout, stderr io.Writer) func(completer *Completer) (ReadLine, error) {
	return func(completer *Completer) (ReadLine, error) {
		return &readLine{stdin: stdin, stdout: stdout, stderr: stderr, prompt: prompt}, nil
	}
}

// SetReadlineFactory replaces the readline implementation used by RunREPL.
// Call this before RunREPL to provide a richer line-editor (history, tab
// completion, etc.).  Pass nil to restore the built-in fallback.
func SetReadlineFactory(f ReadlineFactory) {
	if f == nil {
		newReadline = func(prompt string, stdin io.Reader, stdout, stderr io.Writer) func(completer *Completer) (ReadLine, error) {
			return func(completer *Completer) (ReadLine, error) {
				return &readLine{stdin: stdin, stdout: stdout, stderr: stderr, prompt: prompt}, nil
			}
		}
		return
	}
	newReadline = f
}

// RunREPL starts REPL. If modules is non-nil, each named module is imported
// globally (available as a top-level variable without an explicit import call).
func RunREPL(ctx context.Context, stdin io.Reader, stdout io.Writer, stderr io.Writer, modules []string) {
	fileSet := parser.NewFileSet()
	globals := make([]vm.Object, vm.DefaultConfig.GlobalsSize)
	symbolTable := vm.NewSymbolTable()
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symbolTable.DefineBuiltin(idx, fn.Name)
	}

	// import modules globally
	for _, name := range modules {
		if mod, ok := BuiltinModules[name]; ok {
			sym := symbolTable.Define(name)
			globals[sym.Index] = (&vm.BuiltinModule{Attrs: mod.Objects()}).AsFrozenMap(name)
		} else if _, ok := SourceModules[name]; ok {
			src := fmt.Sprintf(`__result__ := import("%s")`, name)
			s := NewScript(MapFS(map[string][]byte{"__repl_mod__.rumo": []byte(src)}), "__repl_mod__.rumo")
			s.SetImports(Modules())
			p, err := s.RunContext(ctx)
			if err == nil {
				sym := symbolTable.Define(name)
				globals[sym.Index] = p.Get("__result__").Object()
			}
		}
	}

	rl, err := newReadline(">> ", stdin, stdout, stderr)(&Completer{
		exports:     Exports(),
		symbolTable: symbolTable,
	})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		return
	}

	// embed println function
	symbol := symbolTable.Define("__repl_println__")
	globals[symbol.Index] = &vm.BuiltinFunction{
		Name: "println",
		Value: func(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
			var printArgs []interface{}
			for _, arg := range args {
				if _, isUndefined := arg.(*vm.Undefined); isUndefined {
					printArgs = append(printArgs, "<undefined>")
				} else {
					s, _ := vm.ToString(arg)
					printArgs = append(printArgs, s)
				}
			}
			printArgs = append(printArgs, "\n")
			_, _ = fmt.Fprint(stdout, printArgs...)
			return
		},
	}

	var constants []vm.Object
	for {
		if ctx.Err() != nil {
			return
		}
		line, readErr := rl.ReadLine()
		if readErr != nil {
			if strings.ToLower(readErr.Error()) == "interrupt" {
				continue
			}
			return // io.EOF or other error, exit REPL
		}

		srcFile := fileSet.AddFile("repl", -1, len(line))
		p := parser.NewParser(srcFile, []byte(line), nil)
		file, err := p.ParseFile()
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			continue
		}

		file = addPrints(file)
		c := vm.NewCompiler(srcFile, symbolTable, constants, Modules(), nil)
		if err := c.Compile(file); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			continue
		}

		bytecode := c.Bytecode()
		machine := vm.NewVM(ctx, bytecode, globals, nil)
		// Propagate the custom In/Out streams so that stdlib modules (e.g.
		// fmt.print/println) write to the provided writer instead of os.Stdout.
		machine.In = stdin
		machine.Out = stdout
		machine.Args = []string{} // REPL scripts have no args by default
		if err := machine.Run(); err != nil {
			// Runtime errors go to stderr; stdout carries script output.
			_, _ = fmt.Fprintln(stderr, err.Error())
			continue
		}
		constants = bytecode.Constants
	}
}

func addPrints(file *parser.File) *parser.File {
	var stmts []parser.Stmt
	for _, s := range file.Stmts {
		switch s := s.(type) {
		case *parser.ExprStmt:
			pos := s.Expr.Pos()
			stmts = append(stmts, &parser.ExprStmt{
				Expr: &parser.CallExpr{
					Func: &parser.Ident{
						Name:    "__repl_println__",
						NamePos: pos,
					},
					LParen: pos,
					Args:   []parser.Expr{s.Expr},
					RParen: s.Expr.End(),
				},
			})
		case *parser.AssignStmt:
			stmts = append(stmts, s)

			pos := s.Pos()
			stmts = append(stmts, &parser.ExprStmt{
				Expr: &parser.CallExpr{
					Func: &parser.Ident{
						Name:    "__repl_println__",
						NamePos: pos,
					},
					LParen: pos,
					Args:   s.LHS,
					RParen: s.End(),
				},
			})
		default:
			stmts = append(stmts, s)
		}
	}
	return &parser.File{
		InputFile: file.InputFile,
		Stmts:     stmts,
	}
}

func isIdentChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') || r == '_'
}

func compileSrc(inputFile string) (*Program, error) {
	s := NewScript(nil, inputFile)
	s.SetImports(Modules())
	return s.Compile()
}

func basename(s string) string {
	// Strip directory component.
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '/' || s[i] == '\\' {
			s = s[i+1:]
			break
		}
	}
	n := strings.LastIndexByte(s, '.')
	if n > 0 {
		return s[:n]
	}
	return s
}

// FileInfo describes a source file compiled into a bytecode blob.
type FileInfo struct {
	// Name is the filename or module name as recorded by the compiler's debug
	// FileSet (e.g. "(main)", "math", "/abs/path/to/helper.rumo").
	Name string
	// Size is the byte length of the source text that was compiled.
	Size int
}

// EmbedInfo describes a single file baked into the bytecode by an //embed
// directive at compile time.
type EmbedInfo struct {
	// Name is the path of the file relative to the script's source directory,
	// using forward slashes (e.g. "assets/logo.png").
	Name string
	// Size is the byte length of the file content at compile time.
	Size int
}

// Info contains metadata extracted from a compiled rumo bytecode file.
type Info struct {
	// FormatVersion is the bytecode format version stored in the header.
	FormatVersion uint16
	// BodySize is the byte length of the encoded bytecode body (excludes the
	// 10-byte header and the 32-byte SHA-256 trailer).
	BodySize uint32
	// Checksum is the SHA-256 hex digest of the bytecode body.
	Checksum string
	// FileSize is the total size of the file on disk.
	FileSize int64

	// Modules is the sorted list of builtin module names the bytecode imports
	// (e.g. "math", "json").  Source modules compiled inline are reflected in
	// SourceFiles rather than here.
	Modules []string
	// SourceFiles lists every source file recorded in the compiler's debug
	// FileSet, in the order they were compiled.  This includes the main script
	// and any imported source-module files.
	SourceFiles []FileInfo
	// Embeds lists every file that was baked into the bytecode at compile time
	// via an //embed directive, in the order they were embedded.
	Embeds []EmbedInfo
}

// ModuleAvailable reports whether the named module is registered in the
// current interpreter's standard library (BuiltinModules or SourceModules).
func ModuleAvailable(name string) bool {
	if _, ok := BuiltinModules[name]; ok {
		return true
	}
	_, ok := SourceModules[name]
	return ok
}

// CanRun reports whether every requirement of the bytecode described by Info
// is satisfied by the current interpreter: every module in Modules must be
// available (ModuleAvailable returns true).
func (i *Info) CanRun() bool {
	return i.CanRunWithModules(Modules())
}

// CanRunWithModules reports whether every required module is present in the
// supplied module map.
func (i *Info) CanRunWithModules(modules *vm.ModuleMap) bool {
	for _, m := range i.Modules {
		if modules == nil ||
			(modules.GetBuiltinModule(m) == nil && modules.GetSourceModule(m) == nil) {
			return false
		}
	}
	return true
}

// String returns a human-readable summary of the Info suitable for display in
// a terminal.  Each required module is listed with a ✓ or ✗ availability
// mark, and a top-level "Can Run" line gives the overall verdict.
func (i *Info) String() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "File Size:       %d bytes\n", i.FileSize)
	fmt.Fprintf(&sb, "Format Version:  %d\n", i.FormatVersion)
	fmt.Fprintf(&sb, "Body Size:       %d bytes\n", i.BodySize)
	fmt.Fprintf(&sb, "Checksum:        %s\n", i.Checksum)
	fmt.Fprintf(&sb, "Can Run:         %s\n", boolMark(i.CanRun()))

	if len(i.Modules) > 0 {
		fmt.Fprintf(&sb, "Modules (%d):\n", len(i.Modules))
		for _, m := range i.Modules {
			fmt.Fprintf(&sb, "  %s %s\n", boolMark(ModuleAvailable(m)), m)
		}
	} else {
		fmt.Fprintf(&sb, "Modules:         (none)\n")
	}

	if len(i.SourceFiles) > 0 {
		fmt.Fprintf(&sb, "Source Files (%d):\n", len(i.SourceFiles))
		for _, f := range i.SourceFiles {
			fmt.Fprintf(&sb, "  %-40s  %d bytes\n", f.Name, f.Size)
		}
	} else {
		fmt.Fprintf(&sb, "Source Files:    (none)\n")
	}

	if len(i.Embeds) > 0 {
		fmt.Fprintf(&sb, "Embeds (%d):\n", len(i.Embeds))
		for _, e := range i.Embeds {
			fmt.Fprintf(&sb, "  %-40s  %d bytes\n", e.Name, e.Size)
		}
	} else {
		fmt.Fprintf(&sb, "Embeds:          (none)\n")
	}
	return sb.String()
}

// boolMark returns "✓" for true and "✗" for false.
func boolMark(v bool) string {
	if v {
		return "✓"
	}
	return "✗"
}

// Stat reads the compiled rumo bytecode at path, validates its header and
// checksum, and returns an Info struct describing the file's metadata,
// required modules, and embedded source files.
func Stat(path string) (*Info, error) {
	return StatWithModules(path, Modules())
}

// StatWithModules is Stat with an explicit module map for compatibility checks.
func StatWithModules(path string, modules *vm.ModuleMap) (*Info, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("stat: read %q: %w", path, err)
	}

	// Header layout: [4]MAGIC [2]VERSION [4]SIZE = 10 bytes
	// Trailer:       [32]SHA-256
	// Minimum valid file: 42 bytes.
	if len(data) < 42 {
		return nil, fmt.Errorf("stat: file too small (%d bytes)", len(data))
	}

	head := data[:10]
	body := data[10 : len(data)-32]
	tail := data[len(data)-32:]

	if string(head[:4]) != Magic {
		return nil, fmt.Errorf("stat: not a rumo bytecode file (bad magic %q)", string(head[:4]))
	}

	ver, _, err := bscalar.Uint16.Unmarshal(head[4:6])
	if err != nil {
		return nil, fmt.Errorf("stat: invalid bytecode version: %w", err)
	}
	if ver != FormatVersion {
		return nil, fmt.Errorf("stat: incompatible bytecode version: got %d, want %d", ver, FormatVersion)
	}

	size, _, err := bscalar.Uint32.Unmarshal(head[6:10])
	if err != nil {
		return nil, fmt.Errorf("stat: invalid bytecode size: %w", err)
	}
	if size != uint32(len(body)) {
		return nil, fmt.Errorf("stat: body size mismatch: header says %d, actual %d", size, len(body))
	}

	wantSum := sha256.Sum256(body)
	if string(tail) != string(wantSum[:]) {
		return nil, fmt.Errorf("stat: SHA-256 checksum mismatch; file may be corrupted or tampered")
	}

	info := &Info{
		FormatVersion: ver,
		BodySize:      size,
		Checksum:      hex.EncodeToString(wantSum[:]),
		FileSize:      int64(len(data)),
	}

	// Fully deserialize the program so we can inspect constants and the
	// source file set.  Use the full standard-library module map so that
	// builtin-module BuiltinFunction constants can be resolved correctly.
	p := &Program{}
	if err := p.UnmarshalWithModules(data, modules); err != nil {
		return nil, fmt.Errorf("stat: decode: %w", err)
	}

	bc := p.Bytecode()

	// Collect source files from the debug FileSet.
	if bc.FileSet != nil {
		for _, sf := range bc.FileSet.Files {
			info.SourceFiles = append(info.SourceFiles, FileInfo{
				Name: sf.Name,
				Size: sf.Size,
			})
		}
	}

	// Scan constants for imported builtin modules (Frozen Map with a
	// non-empty module name).
	modSet := make(map[string]struct{})
	for _, c := range bc.Constants {
		if obj, ok := c.(*vm.Map); ok {
			if name := obj.ModuleName(); name != "" {
				modSet[name] = struct{}{}
			}
		}
	}

	for name := range modSet {
		info.Modules = append(info.Modules, name)
	}
	sort.Strings(info.Modules)

	// Copy embed records from the bytecode.
	for _, e := range bc.Embeds {
		info.Embeds = append(info.Embeds, EmbedInfo{Name: e.Name, Size: e.Size})
	}

	return info, nil
}

// version is set by the build for tagged releases.
var version string

// Version returns the release version, the module version when available, or
// "devel" for builds without version information.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "devel"
	}
	return moduleVersion(info)
}

func moduleVersion(info *debug.BuildInfo) string {
	const modulePath = "github.com/malivvan/rumo"
	mod := &info.Main
	if mod.Path != modulePath {
		mod = nil
		for _, dep := range info.Deps {
			if dep.Path == modulePath {
				mod = dep
				break
			}
		}
	}
	if mod != nil && mod.Replace != nil {
		mod = mod.Replace
	}
	if mod != nil && mod.Version != "" && mod.Version != "(devel)" {
		return strings.TrimPrefix(mod.Version, "v")
	}
	return "devel"
}

// Commit returns the VCS revision the binary was built from, or "unknown"
// when the build carries no VCS metadata.
func Commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			return setting.Value
		}
	}
	return "unknown"
}
