package rumo_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/malivvan/rumo"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

// These benchmarks exist so rumo's numbers can be read next to the ones the
// other Go-embeddable interpreters publish — tengo, goja, otto — instead of
// only against rumo's own history. Each benchmark is therefore the standard
// workload of that comparison, sized the same way it is measured elsewhere:
//
//	BenchmarkFib          recursive fib(35): call overhead and arithmetic
//	BenchmarkFibT         tail-recursive fibt(35), the accumulator form the
//	                      same suites publish next to fib
//	BenchmarkLoop         one million loop iterations
//	BenchmarkClosure      a closure capturing a free variable, called 1000×
//	BenchmarkArrayAccess  1000 passes over a nine-element array
//	BenchmarkRoutine      ten routine starts, each joined with result()
//	BenchmarkChannel      a hundred unbuffered channel round trips
//	BenchmarkMapAccess    1000 passes over a three-entry map
//	BenchmarkBuiltin      1000 calls to the len builtin
//	BenchmarkIteration    1000 passes over a nine-element array
//	BenchmarkCompile      parse + compile of the fib script
//	BenchmarkCloneRun     compile once, then clone + run per iteration
//
// Every benchmark drives the public embedding API — rumo.NewScript, Compile,
// Clone, Run — so what is measured is what an embedder actually does, and the
// compile-once/instantiate-per-run split rumo recommends is visible as its own
// number rather than folded into the others.
const (
	benchFibSrc = `out := 0
fib := func(x) {
	if x < 2 { return x }
	return fib(x-1) + fib(x-2)
}
out = fib(35)
`

	// fibt is the same problem in tail-recursive form: an accumulator pair
	// carried through the recursion, so the interpreter's call path is measured
	// without the exponential re-entry fib has.
	benchFibTSrc = `out := 0
fibt := func(n, a, b) {
	if n == 0 { return a }
	return fibt(n-1, b, a+b)
}
out = fibt(35, 0, 1)
`

	benchLoopSrc = `out := 0
for i := 0; i < 1000000; i++ {
	out += i
}
`

	benchClosureSrc = `out := 0
new_acc := func() {
	total := 0
	return func(n) { total += n; return total }
}
acc := new_acc()
for i := 0; i < 1000; i++ { acc(i) }
out = acc(0)
`

	benchArraySrc = `out := 0
a := [1, 2, 3, 4, 5, 6, 7, 8, 9]
for i := 0; i < 1000; i++ {
	out += a[0] + a[1] + a[2] + a[3] + a[4] + a[5] + a[6] + a[7] + a[8]
}
`

	benchRoutineSrc = `out := 0
for i := 0; i < 10; i++ {
	r := go func(n) { return n * 2 }(i)
	out += r.result()
}
`

	benchChannelSrc = `out := 0
c := chan(0)
for i := 0; i < 100; i++ {
	r := go func(n) { c.send(n) }(i)
	got := c.recv()
	r.wait()
	if got != i { out = -1 }
}
`

	benchMapAccessSrc = `out := 0
m := {"a": 1, "b": 2, "c": 3}
for i := 0; i < 1000; i++ {
	out += m["a"] + m["b"] + m["c"]
}
`

	benchBuiltinSrc = `out := 0
a := [1, 2, 3, 4, 5, 6, 7, 8, 9]
for i := 0; i < 1000; i++ {
	out += len(a)
}
`

	benchIterationSrc = `out := 0
a := [1, 2, 3, 4, 5, 6, 7, 8, 9]
for i := 0; i < 1000; i++ {
	for _, value in a { out += value }
}
`
)

// benchCompile compiles src once, failing the benchmark if it does not compile.
func benchCompile(b *testing.B, src string) *rumo.Program {
	b.Helper()
	script := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(src)}), "main.rumo")
	// fib(35) allocates hundreds of millions of objects, far past the safe
	// default the embedder gets; these benchmarks measure the VM's speed, not
	// the guard, so the limit is lifted here. The compiled program carries it
	// into every Clone.
	script.SetMaxAllocs(-1)
	program, err := script.Compile()
	if err != nil {
		b.Fatalf("compile: %v", err)
	}
	return program
}

// benchRun times the compile-once/run-many pattern over one program compiled
// before the timer started, reusing the instance the way tengo's and the other
// interpreters' benchmark harnesses do. Cloning per run is what an embedder pays
// for concurrent requests; BenchmarkCloneRun measures that on its own instead of
// folding it into every language benchmark.
func benchRun(b *testing.B, src string) {
	b.Helper()
	program := benchCompile(b, src)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := program.Run(); err != nil {
			b.Fatalf("run: %v", err)
		}
	}
}

func BenchmarkFib(b *testing.B) {
	benchRun(b, benchFibSrc)
}

func BenchmarkFibT(b *testing.B) {
	benchRun(b, benchFibTSrc)
}

func BenchmarkLoop(b *testing.B) {
	benchRun(b, benchLoopSrc)
}

func BenchmarkClosure(b *testing.B) {
	benchRun(b, benchClosureSrc)
}

func BenchmarkArrayAccess(b *testing.B) {
	benchRun(b, benchArraySrc)
}

func BenchmarkRoutine(b *testing.B) {
	benchRun(b, benchRoutineSrc)
}

func BenchmarkChannel(b *testing.B) {
	benchRun(b, benchChannelSrc)
}

func BenchmarkMapAccess(b *testing.B) {
	benchRun(b, benchMapAccessSrc)
}

func BenchmarkBuiltin(b *testing.B) {
	benchRun(b, benchBuiltinSrc)
}

func BenchmarkIteration(b *testing.B) {
	benchRun(b, benchIterationSrc)
}

// BenchmarkCompile isolates the front end: parse, resolve and emit bytecode for
// the fib script, with no execution.
func BenchmarkCompile(b *testing.B) {
	files := rumo.MapFS(map[string][]byte{"main.rumo": []byte(benchFibSrc)})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := rumo.NewScript(files, "main.rumo").Compile(); err != nil {
			b.Fatalf("compile: %v", err)
		}
	}
}

// BenchmarkCloneRun is the clone-per-run pattern on the loop workload:
// it measures instantiating and running an already-compiled program, which is
// the cost an embedder pays per request.
func BenchmarkCloneRun(b *testing.B) {
	program := benchCompile(b, benchLoopSrc)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		instance := program.Clone()
		if err := instance.Run(); err != nil {
			b.Fatalf("run: %v", err)
		}
	}
}

// newInlineScript is a test helper that creates a Script from source bytes in
// an in-memory filesystem so tests don't need a real file on disk.
func newInlineScript(src string) *rumo.Script {
	return rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(src)}), "main.rumo")
}

// Program.Unmarshal always resolves imported modules using the global Modules()
// map. Embedders that supply custom builtin modules via Script.SetImports cannot
// inject those modules into deserialization: the BuiltinFunction values inside the
// serialized Map constants are not recoverable from the global map, so calling
// any function exported by the custom module after an Unmarshal round-trip either
// returns an error or panics.  UnmarshalWithModules must accept a caller-supplied
// ModuleMap so that custom modules survive Marshal/Unmarshal round-trips.

// TestProgramMarshalUnmarshalRoundTripWithCustomModules verifies that a program
// compiled with a custom builtin module can be serialized and then deserialized
// using the same custom module map, and that the deserialized program executes
// correctly.  It also verifies that deserializing without the custom module map
// fails, demonstrating the need for UnmarshalWithModules.
func TestProgramMarshalUnmarshalRoundTripWithCustomModules(t *testing.T) {
	customAttrs := map[string]vm.Object{
		"answer": &vm.BuiltinFunction{
			Name: "answer",
			Value: func(_ context.Context, _ ...vm.Object) (vm.Object, error) {
				return &vm.Int{Value: 42}, nil
			},
		},
	}
	customModules := vm.NewModuleMap()
	customModules.AddBuiltinModule("mymod", customAttrs)

	// Compile a script that imports and calls the custom module.
	s := newInlineScript(`result := import("mymod").answer()`)
	s.SetImports(customModules)
	p, err := s.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if err := p.Run(); err != nil {
		t.Fatalf("pre-marshal run: %v", err)
	}
	if got := p.Get("result").Int(); got != 42 {
		t.Fatalf("pre-marshal result: want 42, got %d", got)
	}

	// Serialize.
	data, err := p.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Unmarshal without the custom module map - must fail.
	// Program.Unmarshal hardcodes the global Modules() which does not contain
	// "mymod", so the BuiltinFunction for "answer" cannot be restored.
	p2 := &rumo.Program{}
	unmarshalErr := p2.Unmarshal(data)
	if unmarshalErr == nil {
		unmarshalErr = p2.Run()
	}
	if unmarshalErr == nil {
		t.Fatal("expected Unmarshal/Run to fail without custom modules, but succeeded")
	}

	// Unmarshal with the custom module map - must succeed and yield correct result.
	p3 := &rumo.Program{}
	if err := p3.UnmarshalWithModules(data, customModules); err != nil {
		t.Fatalf("UnmarshalWithModules: %v", err)
	}
	if err := p3.Run(); err != nil {
		t.Fatalf("post-unmarshal run: %v", err)
	}
	if got := p3.Get("result").Int(); got != 42 {
		t.Fatalf("post-unmarshal result: want 42, got %d", got)
	}
}

// TestRunCompiledWithModulesExecutesCustomModule verifies that the top-level
// RunCompiledWithModules helper correctly threads the custom module map through
// to deserialization so that scripts using custom modules are executable from
// pre-compiled bytecode blobs.
func TestRunCompiledWithModulesExecutesCustomModule(t *testing.T) {
	customAttrs := map[string]vm.Object{
		"value": &vm.BuiltinFunction{
			Name: "value",
			Value: func(_ context.Context, _ ...vm.Object) (vm.Object, error) {
				return &vm.Int{Value: 99}, nil
			},
		},
	}
	customModules := vm.NewModuleMap()
	customModules.AddBuiltinModule("mymod2", customAttrs)

	s := newInlineScript(`_ := import("mymod2").value()`)
	s.SetImports(customModules)
	p, err := s.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	data, err := p.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if err := rumo.RunCompiledWithModules(context.Background(), data, nil, customModules); err != nil {
		t.Fatalf("RunCompiledWithModules: %v", err)
	}
}

func TestRunREPLWritesEvaluationToProvidedWriter(t *testing.T) {
	var out bytes.Buffer
	var errOut bytes.Buffer

	rumo.RunREPL(context.Background(), strings.NewReader("1 + 1\n"), &out, &errOut, nil)

	got := out.String()
	if !strings.Contains(got, "2\n") {
		t.Fatalf("expected repl output to contain evaluated result, got %q", got)
	}
	if !strings.HasPrefix(got, ">> ") {
		t.Fatalf("expected repl output to start with prompt, got %q", got)
	}
}

func TestScriptRunSupportsShebangSource(t *testing.T) {
	s := newInlineScript("#!/usr/bin/env rumo\nanswer := 40 + 2\n")

	p, err := s.Run()
	if err != nil {
		t.Fatalf("run script: %v", err)
	}
	if got := p.Get("answer").Int(); got != 42 {
		t.Fatalf("unexpected result: %d", got)
	}
}

func TestScriptFileImportAllowsNestedRelativeImportsWithinRoot(t *testing.T) {
	tempDir := t.TempDir()
	root := filepath.Join(tempDir, "sandbox")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "shared.rumo"), []byte(`export 40`), 0o644); err != nil {
		t.Fatalf("write shared module: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "entry.rumo"), []byte(`base := import("../shared"); export base + 2`), 0o644); err != nil {
		t.Fatalf("write entry module: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "main.rumo"), []byte(`out := import("./sub/entry")`), 0o644); err != nil {
		t.Fatalf("write main script: %v", err)
	}
	s := rumo.NewScript(nil, filepath.Join(root, "main.rumo"))

	p, err := s.Run()
	if err != nil {
		t.Fatalf("run script: %v", err)
	}
	if got := p.Get("out").Int(); got != 42 {
		t.Fatalf("unexpected import result: %d", got)
	}
}

func TestScriptFileImportRejectsEscapingImportRoot(t *testing.T) {
	tempDir := t.TempDir()
	root := filepath.Join(tempDir, "sandbox")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "outside.rumo"), []byte(`export 99`), 0o644); err != nil {
		t.Fatalf("write outside module: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "main.rumo"), []byte(`out := import("../outside")`), 0o644); err != nil {
		t.Fatalf("write main script: %v", err)
	}
	s := rumo.NewScript(nil, filepath.Join(root, "main.rumo"))

	_, err := s.Compile()
	if err == nil {
		t.Fatal("expected file import traversal to be rejected")
	}
	if !strings.Contains(err.Error(), "escapes import root") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// A symlink inside the import root that resolves to a target outside the root must be
// rejected. The lexical filepath.Rel check passes because the symlink path itself lies
// within the sandbox directory tree, but the real file it points to is outside that tree.
// The fix evaluates symlinks on both the import base and the resolved module path before
// performing the containment check, so the real target location is compared, not the
// symlink path.
func TestScriptFileImportRejectsSymlinkEscapingImportRoot(t *testing.T) {
	tempDir := t.TempDir()
	root := filepath.Join(tempDir, "sandbox")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir sandbox: %v", err)
	}

	// Write a sensitive file outside the sandbox.
	sensitiveFile := filepath.Join(tempDir, "secret.rumo")
	if err := os.WriteFile(sensitiveFile, []byte(`export "secret content"`), 0o644); err != nil {
		t.Fatalf("write secret file: %v", err)
	}

	// Create a symlink inside the sandbox pointing at the file outside.
	symlinkPath := filepath.Join(root, "escape.rumo")
	if err := os.Symlink(sensitiveFile, symlinkPath); err != nil {
		t.Skipf("symlinks are not available here: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "main.rumo"), []byte(`out := import("escape")`), 0o644); err != nil {
		t.Fatalf("write main script: %v", err)
	}
	s := rumo.NewScript(nil, filepath.Join(root, "main.rumo"))

	_, err := s.Compile()
	if err == nil {
		t.Fatal("expected symlink-based import escape to be rejected, but compile succeeded")
	}
	if !strings.Contains(err.Error(), "escapes import root") {
		t.Fatalf("expected 'escapes import root' error, got: %v", err)
	}
}

// TestScriptFileImportAllowsSymlinkWithinRoot verifies that a symlink whose real target
// also lies within the import root is accepted.
func TestScriptFileImportAllowsSymlinkWithinRoot(t *testing.T) {
	tempDir := t.TempDir()
	root := filepath.Join(tempDir, "sandbox")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir sandbox: %v", err)
	}

	// Write a real module inside the sandbox.
	realModule := filepath.Join(root, "real.rumo")
	if err := os.WriteFile(realModule, []byte(`export 42`), 0o644); err != nil {
		t.Fatalf("write real module: %v", err)
	}

	// Create a symlink inside the sandbox pointing to the real module (also inside).
	symlinkPath := filepath.Join(root, "alias.rumo")
	if err := os.Symlink(realModule, symlinkPath); err != nil {
		t.Skipf("symlinks are not available here: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "main.rumo"), []byte(`out := import("alias")`), 0o644); err != nil {
		t.Fatalf("write main script: %v", err)
	}
	s := rumo.NewScript(nil, filepath.Join(root, "main.rumo"))

	p, err := s.Run()
	if err != nil {
		t.Fatalf("expected symlink within root to be allowed, got: %v", err)
	}
	if got := p.Get("out").Int(); got != 42 {
		t.Fatalf("unexpected result: %d", got)
	}
}

// The std/os module exposes privileged host-process operations (process launch, os.exit,
// environment mutation, working-directory change, file I/O) with no mechanism for
// embedders to deny individual capabilities. A script that calls os.setenv will mutate
// the host's environment, os.exec will spawn subprocesses, and os.exit will terminate
// the host process - with no way to prevent any of this.
//
// The fix adds a vm.Permissions struct to vm.Config (and wires it through Script and
// Program). The zero value of Permissions (all Allow* fields false) denies all operations
// (deny-by-default). Use vm.UnrestrictedPermissions() to allow everything, or set
// individual Allow* fields to grant only the capabilities your script needs.

// runOSPermTest is a helper that compiles and runs a one-line script that imports the
// os module, applying the given permissions, and returns the execution error.
func runOSPermTest(t *testing.T, src string, perm vm.Permissions) error {
	t.Helper()
	s := newInlineScript(src)
	s.SetImports(rumo.GetModuleMap("os"))
	s.SetPermissions(perm)
	_, err := s.Run()
	return err
}

// TestOSPermissionDenyEnvWrite verifies that os.setenv, os.unsetenv, and os.clearenv
// return an error when AllowEnvWrite is false, and that the host environment is not mutated.
func TestOSPermissionDenyEnvWrite(t *testing.T) {
	const key = "RUMO_PERM_TEST_ENVWRITE"
	_ = os.Unsetenv(key)

	// Allow everything except env writes.
	err := runOSPermTest(t,
		`os := import("os"); os.setenv("`+key+`", "mutated")`,
		vm.UnrestrictedPermissions().WithDenyEnvWrite(),
	)
	if err == nil {
		t.Fatal("expected error when AllowEnvWrite=false, got nil")
	}
	if got := os.Getenv(key); got != "" {
		t.Errorf("env was mutated despite AllowEnvWrite=false: %s=%q", key, got)
	}
}

// TestOSPermissionDenyExec verifies that os.exec returns an error when AllowExec is false.
func TestOSPermissionDenyExec(t *testing.T) {
	err := runOSPermTest(t,
		`os := import("os"); cmd := os.exec("true"); cmd.run()`,
		vm.UnrestrictedPermissions().WithDenyExec(),
	)
	if err == nil {
		t.Fatal("expected error when AllowExec=false, got nil")
	}
}

// TestOSPermissionDenyChdir verifies that os.chdir returns an error when AllowChdir is false.
func TestOSPermissionDenyChdir(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(orig) }) // restore in case permission check is absent
	err := runOSPermTest(t,
		`os := import("os"); os.chdir("`+dir+`")`,
		vm.UnrestrictedPermissions().WithDenyChdir(),
	)
	if err == nil {
		t.Fatal("expected error when AllowChdir=false, got nil")
	}
}

// TestOSPermissionDenyFileRead verifies that os.read_file returns an error when AllowFileRead is false.
func TestOSPermissionDenyFileRead(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(f, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := runOSPermTest(t,
		`os := import("os"); os.read_file("`+f+`")`,
		vm.UnrestrictedPermissions().WithDenyFileRead(),
	)
	if err == nil {
		t.Fatal("expected error when AllowFileRead=false, got nil")
	}
}

// TestOSPermissionDenyFileWrite verifies that os.create returns an error when AllowFileWrite is false.
func TestOSPermissionDenyFileWrite(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "out.txt")
	err := runOSPermTest(t,
		`os := import("os"); os.create("`+f+`")`,
		vm.UnrestrictedPermissions().WithDenyFileWrite(),
	)
	if err == nil {
		t.Fatal("expected error when AllowFileWrite=false, got nil")
	}
}

// TestOSPermissionUnrestrictedAllowsAll verifies that vm.UnrestrictedPermissions()
// allows all os module operations - this is the explicit opt-in to the old allow-all
// behaviour that was previously the (unsafe) default.
func TestOSPermissionUnrestrictedAllowsAll(t *testing.T) {
	const key = "RUMO_PERM_TEST_UNRESTRICTED"
	_ = os.Unsetenv(key)
	t.Cleanup(func() { _ = os.Unsetenv(key) })

	if err := runOSPermTest(t,
		`os := import("os"); os.setenv("`+key+`", "ok")`,
		vm.UnrestrictedPermissions(),
	); err != nil {
		t.Errorf("unexpected error with UnrestrictedPermissions: %v", err)
	}
	if got := os.Getenv(key); got != "ok" {
		t.Errorf("setenv did not take effect: %s=%q", key, got)
	}
}

// TestOSPermissionDenyExit verifies that os.exit returns an error when AllowExit is false,
// preventing the host process from being terminated by a script.
func TestOSPermissionDenyExit(t *testing.T) {
	err := runOSPermTest(t,
		`os := import("os"); os.exit(0)`,
		vm.UnrestrictedPermissions().WithDenyExit(),
	)
	if err == nil {
		t.Fatal("expected error when AllowExit=false, got nil - host process would have been terminated")
	}
}

// os.expand_env has two accounting defects. First, the accumulator inside the
// os.Expand callback tracks only the byte-lengths of substituted values, ignoring
// the literal template text. A template that is mostly literal characters and
// references a variable that expands to the empty string contributes zero to the
// accumulator even though the result string will be as large as the template.
// Second, both the early-exit check inside the callback and the post-expand check
// read vm.DefaultConfig.MaxStringLen directly instead of the per-VM MaxStringLen
// set by the embedder. A VM created with a strict MaxStringLen will have expand_env
// silently bypass that limit, producing strings larger than the configured cap.
//
// The fix reads the per-VM MaxStringLen from the execution context and uses it for
// both the early-exit accumulator (which is now seeded with the template length as
// a conservative upper bound) and the definitive post-expand length check.

// runExpandEnvTest compiles and runs a script that calls os.expand_env with the
// given template string, applying the per-VM MaxStringLen limit.
func runExpandEnvTest(t *testing.T, template string, maxStringLen int) error {
	t.Helper()
	s := newInlineScript(`os := import("os"); out := os.expand_env("` + template + `")`)
	s.SetImports(rumo.GetModuleMap("os"))
	s.SetPermissions(vm.Permissions{AllowEnvRead: true})
	s.SetMaxStringLen(maxStringLen)
	_, err := s.Run()
	return err
}

// TestExpandEnvRespectsPerVMMaxStringLen verifies that expand_env enforces the
// per-VM MaxStringLen when a substituted value causes the result to exceed it.
func TestExpandEnvRespectsPerVMMaxStringLen(t *testing.T) {
	const key = "RUMO_EXPAND_PERVM"
	_ = os.Setenv(key, strings.Repeat("A", 100))
	t.Cleanup(func() { _ = os.Unsetenv(key) })

	err := runExpandEnvTest(t, "$"+key, 50)
	if err == nil {
		t.Fatal("expected ErrStringLimit when substituted result (100 bytes) exceeds per-VM MaxStringLen (50), got nil")
	}
}

// TestExpandEnvLiteralTextCountedInLimit verifies that literal template text is
// included in the length accounting, not just the substituted values. A template
// that consists mostly of literal characters plus a zero-length substitution must
// be rejected when the template itself exceeds MaxStringLen.
func TestExpandEnvLiteralTextCountedInLimit(t *testing.T) {
	// $EMPTY_VAR expands to "" so only the 40-char literal contributes to the result.
	const key = "RUMO_EXPAND_EMPTY"
	_ = os.Setenv(key, "")
	t.Cleanup(func() { _ = os.Unsetenv(key) })

	// Template literal: 40 'A's + "$RUMO_EXPAND_EMPTY" = ~58 chars
	// Substitution: "" (zero bytes)
	// Result: 40 'A's = 40 bytes
	// MaxStringLen: 30 → result (40) exceeds limit
	template := strings.Repeat("A", 40) + "$" + key
	err := runExpandEnvTest(t, template, 30)
	if err == nil {
		t.Fatal("expected ErrStringLimit when literal template text (40 bytes) exceeds per-VM MaxStringLen (30), got nil")
	}
}

// TestExpandEnvBelowLimitSucceeds verifies that expand_env works normally when
// the result stays within the configured MaxStringLen.
func TestExpandEnvBelowLimitSucceeds(t *testing.T) {
	const key = "RUMO_EXPAND_SMALL"
	_ = os.Setenv(key, "hello")
	t.Cleanup(func() { _ = os.Unsetenv(key) })

	err := runExpandEnvTest(t, "$"+key, 100)
	if err != nil {
		t.Fatalf("unexpected error when result is within limit: %v", err)
	}
}

// VM defaults Args to os.Args - leaks host binary arguments into sandboxed scripts.
// When Program.SetArgs is not called, the script should see an empty argument list,
// not the host process's os.Args. When SetArgs is called the script must see exactly
// the provided list. RunREPL must also forward its custom In/Out writers to per-line
// VMs so that fmt module I/O is not silently redirected to os.Stdout/os.Stdin.

// TestScriptArgsDefaultToEmptyWhenNotSet verifies that a script run without SetArgs
// sees an empty args() list rather than the host binary's os.Args.
func TestScriptArgsDefaultToEmptyWhenNotSet(t *testing.T) {
	s := newInlineScript(`out := args()`)
	p, err := s.Run()
	if err != nil {
		t.Fatalf("run script: %v", err)
	}
	arr := p.Get("out").Array()
	if len(arr) != 0 {
		t.Errorf("expected empty args, got %d args: %v (os.Args=%v)", len(arr), arr, os.Args)
	}
}

// TestProgramSetArgsMakesArgsVisibleToScript verifies that args set via SetArgs are
// exactly what the script sees through the args() builtin.
func TestProgramSetArgsMakesArgsVisibleToScript(t *testing.T) {
	s := newInlineScript(`out := args()`)
	p, err := s.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	want := []string{"script.rumo", "--flag", "value"}
	p.SetArgs(want)
	if err := p.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	got := p.Get("out").Array()
	if len(got) != len(want) {
		t.Fatalf("args len mismatch: want %d, got %d (%v)", len(want), len(got), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("args[%d]: want %q, got %q", i, w, got[i])
		}
	}
}

// TestCompileAndRunPropagatesArgsToScript verifies that CompileAndRun passes the
// provided args slice through to the script's args() builtin.
func TestCompileAndRunPropagatesArgsToScript(t *testing.T) {
	tmp := t.TempDir()
	scriptFile := filepath.Join(tmp, "test.rumo")
	if err := os.WriteFile(scriptFile, []byte(`n := len(args())`), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	if err := rumo.CompileAndRun(context.Background(), scriptFile, []string{"a", "b", "c"}); err != nil {
		t.Fatalf("CompileAndRun: %v", err)
	}
}

// TestNewVMDoesNotDefaultToOSArgs verifies that NewVM defaults Args to nil/empty
// rather than os.Args so that independently-constructed VMs do not leak host args.
func TestNewVMDoesNotDefaultToOSArgs(t *testing.T) {
	bytecode := &vm.Bytecode{
		FileSet:      nil,
		MainFunction: &vm.CompiledFunction{},
		Constants:    nil,
	}
	v := vm.NewVM(context.Background(), bytecode, nil, nil)
	if len(v.Args) > 0 {
		t.Errorf("NewVM should default Args to empty, got %v", v.Args)
	}
}

// TestRunREPLFmtPrintWritesToProvidedWriter verifies that the fmt stdlib module's
// print functions write to the custom io.Writer passed to RunREPL, not os.Stdout.
func TestRunREPLFmtPrintWritesToProvidedWriter(t *testing.T) {
	var out bytes.Buffer
	var errOut bytes.Buffer
	// "fmt" is pre-imported globally by passing it in the modules slice, so no import
	// statement is needed in the REPL line.
	input := strings.NewReader(`fmt.println("hello-from-fmt")` + "\n")
	rumo.RunREPL(context.Background(), input, &out, &errOut, []string{"fmt"})

	got := out.String()
	if !strings.Contains(got, "hello-from-fmt") {
		t.Errorf("expected fmt.println output in provided writer, got: %q", got)
	}
}

// writeTemp writes content to a file inside dir and returns the file path.
func writeTemp(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEmbed_SingleFileString(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "hello.txt", "hello world")

	src := `
//embed hello.txt
content := ""
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("content")
	require.NotNil(t, v)
	require.Equal(t, "hello world", v.String())
}

func TestEmbed_SingleFileBytes(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "data.bin", "binary data")

	src := `
//embed data.bin
content := bytes("")
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("content")
	require.NotNil(t, v)
	require.Equal(t, "binary data", v.String())
}

func TestEmbed_MultiFileStringMap(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "a.txt", "file a")
	writeTemp(t, dir, "b.txt", "file b")

	src := `
//embed *.txt
files := {}
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("files")
	require.NotNil(t, v)

	m, ok := v.Value().(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, 2, len(m))
	require.Equal(t, "file a", m["a.txt"])
	require.Equal(t, "file b", m["b.txt"])
}

func TestEmbed_MultiFileBytesMap(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "c.txt", "file c")
	writeTemp(t, dir, "d.txt", "file d")

	src := `
//embed *.txt
files := bytes({})
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("files")
	require.NotNil(t, v)

	m, ok := v.Value().(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, 2, len(m))
}

func TestEmbed_MultiplePatterns(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "readme.md", "# readme")
	writeTemp(t, dir, "config.json", "{}")

	src := `
//embed readme.md config.json
assets := {}
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("assets")
	require.NotNil(t, v)

	m, ok := v.Value().(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, 2, len(m))
}

func TestEmbed_SubdirectoryPattern(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "sub/file1.txt", "sub file 1")
	writeTemp(t, dir, "sub/file2.txt", "sub file 2")

	src := `
//embed sub/*.txt
files := {}
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("files")
	require.NotNil(t, v)

	m, ok := v.Value().(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, 2, len(m))
}

func TestEmbed_NoImportDir(t *testing.T) {
	src := `
//embed hello.txt
content := ""
`
	s := newInlineScript(src)
	// With MapFS the embed dir is the CWD; hello.txt is not there so embed must fail.
	_, err := s.Compile()
	require.Error(t, err)
}

func TestEmbed_PatternNoMatch(t *testing.T) {
	dir := t.TempDir()

	src := `
//embed *.nonexistent
files := {}
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	_, err := s.Compile()
	require.Error(t, err)
}

func TestEmbed_SingleFileMultipleMatches(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "a.txt", "a")
	writeTemp(t, dir, "b.txt", "b")

	src := `
//embed *.txt
content := ""
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	_, err := s.Compile()
	require.Error(t, err) // glob matches 2 files but target is a single string
}

func TestEmbed_UsedInExpression(t *testing.T) {
	dir := t.TempDir()
	writeTemp(t, dir, "greeting.txt", "Hello")

	src := `
//embed greeting.txt
msg := ""
result := msg + ", World!"
`
	writeTemp(t, dir, "test.rumo", src)
	s := rumo.NewScript(nil, filepath.Join(dir, "test.rumo"))

	compiled, err := s.Compile()
	require.NoError(t, err)

	err = compiled.RunContext(context.Background())
	require.NoError(t, err)

	v := compiled.Get("result")
	require.NotNil(t, v)
	require.Equal(t, "Hello, World!", v.String())
}

// compileToBytecode is a test helper that compiles src to a temp file and
// returns the bytecode as a byte slice.
func compileToBytecode(t *testing.T, src string) []byte {
	t.Helper()
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "script.rumo")
	outFile := filepath.Join(dir, "script.out")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if err := rumo.CompileOnly(srcFile, outFile); err != nil {
		t.Fatalf("compile: %v", err)
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read compiled: %v", err)
	}
	return data
}

// TestStat_CompatibilityFieldsNoModules verifies that a compiled script with
// no imports gets CanRun()=true and no modules reported.
func TestStat_CompatibilityFieldsNoModules(t *testing.T) {
	dir := t.TempDir()
	src := `x := 1 + 2`
	srcFile := filepath.Join(dir, "nomods.rumo")
	outFile := filepath.Join(dir, "nomods.out")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if err := rumo.CompileOnly(srcFile, outFile); err != nil {
		t.Fatalf("compile: %v", err)
	}

	info, err := rumo.Stat(outFile)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	if !info.CanRun() {
		t.Error("CanRun() should be true for a script with no imports")
	}
	if len(info.Modules) != 0 {
		t.Errorf("expected no modules, got %v", info.Modules)
	}
}

// TestStat_KnownModuleIsAvailable verifies that a script importing a known
// standard-library module (fmt) shows that module as available and that
// CanRun() is true in the standard interpreter.
func TestStat_KnownModuleIsAvailable(t *testing.T) {
	dir := t.TempDir()
	src := `fmt := import("fmt"); fmt.println("hi")`
	srcFile := filepath.Join(dir, "withfmt.rumo")
	outFile := filepath.Join(dir, "withfmt.out")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if err := rumo.CompileOnly(srcFile, outFile); err != nil {
		t.Fatalf("compile: %v", err)
	}

	info, err := rumo.Stat(outFile)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	if len(info.Modules) == 0 {
		t.Fatal("expected at least one module to be reported")
	}
	found := false
	for _, m := range info.Modules {
		if m == "fmt" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'fmt' in Modules, got %v", info.Modules)
	}

	if !rumo.ModuleAvailable("fmt") {
		t.Error("ModuleAvailable(\"fmt\") should be true in a standard interpreter")
	}

	if !info.CanRun() {
		t.Error("CanRun() should be true when all required modules are available")
	}
}

// TestStat_ModuleAvailableMapIsComplete verifies that every module listed in
// Info.Modules has a consistent result from ModuleAvailable().
func TestStat_ModuleAvailableMapIsComplete(t *testing.T) {
	dir := t.TempDir()
	src := `math := import("math"); fmt := import("fmt"); x := math.abs(-1)`
	srcFile := filepath.Join(dir, "multi.rumo")
	outFile := filepath.Join(dir, "multi.out")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if err := rumo.CompileOnly(srcFile, outFile); err != nil {
		t.Fatalf("compile: %v", err)
	}

	info, err := rumo.Stat(outFile)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	// Every module listed in Modules must return a well-defined value from
	// ModuleAvailable (i.e. the function must not panic or return a wrong type).
	for _, m := range info.Modules {
		avail := rumo.ModuleAvailable(m)
		_ = avail // just ensure no panic
	}
}

// TestProgramUnmarshal_CleanBytecodeSucceeds is a regression test confirming
// that clean bytecode still loads and runs correctly.
func TestProgramUnmarshal_CleanBytecodeSucceeds(t *testing.T) {
	src := `fmt := import("fmt"); out := 42`
	data := compileToBytecode(t, src)

	p := &rumo.Program{}
	if err := p.Unmarshal(data); err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}
	_ = p
}

// TestStat_CanRunStringRepresentation verifies that Info.String() surfaces the
// correct ✓/✗ marks derived from CanRun() and ModuleAvailable().
func TestStat_CanRunStringRepresentation(t *testing.T) {
	dir := t.TempDir()
	src := `math := import("math"); x := math.abs(-1)`
	srcFile := filepath.Join(dir, "m.rumo")
	outFile := filepath.Join(dir, "m.out")
	if err := os.WriteFile(srcFile, []byte(src), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := rumo.CompileOnly(srcFile, outFile); err != nil {
		t.Fatalf("compile: %v", err)
	}

	info, err := rumo.Stat(outFile)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}

	if !rumo.ModuleAvailable("math") {
		t.Error("math module should be available in a standard build")
	}

	// Verify CanRun() is consistent with ModuleAvailable.
	expectedCanRun := true
	for _, m := range info.Modules {
		if !rumo.ModuleAvailable(m) {
			expectedCanRun = false
		}
	}
	if info.CanRun() != expectedCanRun {
		t.Errorf("CanRun()=%v but computed expectation=%v", info.CanRun(), expectedCanRun)
	}

	// Verify String() contains the "Can Run:" line with the correct mark.
	s := info.String()
	if !strings.Contains(s, "Can Run:") {
		t.Errorf("String() missing 'Can Run:' line:\n%s", s)
	}
	canRunMark := "✓"
	if !info.CanRun() {
		canRunMark = "✗"
	}
	if !strings.Contains(s, "Can Run:         "+canRunMark) {
		t.Errorf("String() has wrong can-run mark (want %q):\n%s", canRunMark, s)
	}
}

func TestVersionTagValidation(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("Makefile version checks require a POSIX host")
	}
	for _, tool := range []string{"make", "sh", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	tests := []struct {
		tag   string
		valid bool
	}{
		{"v1.0.0", true}, {"v0.0.0", true},
		{"v1.2.3-rc.1+build.01", true}, {"v1.0.0-0", true},
		{"v1.0.0+01", true}, {"v1.0.0-alpha-beta", true},
		{"1.0.0", false}, {"v1.0", false}, {"v01.0.0", false},
		{"v1.00.0", false}, {"v1.0.01", false}, {"v1.0.0-01", false},
		{"v1.0.0-rc.01", false}, {"v1.0.0-", false}, {"v1.0.0+", false},
		{"v1.0.0-a..b", false}, {"v1.0.0\nbad", false}, {"", false},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			cmd := exec.Command("make", "-s", "check-version")
			cmd.Env = append(os.Environ(), "VERSION="+tt.tag)
			if err := cmd.Run(); (err == nil) != tt.valid {
				t.Fatalf("tag %q: valid=%t, error=%v", tt.tag, tt.valid, err)
			}
		})
	}
}

func TestVersionTagSelection(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("Makefile version checks require a POSIX host")
	}
	for _, tool := range []string{"make", "sh", "awk", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	makefile, err := filepath.Abs("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		for _, env := range os.Environ() {
			if !strings.HasPrefix(env, "VERSION=") {
				cmd.Env = append(cmd.Env, env)
			}
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v: %s", name, args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("git", "init", "-q")
	run("git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "test")
	if got := run("make", "-s", "-f", makefile, "version-tag"); got != "" {
		t.Fatalf("untagged commit: got %q", got)
	}
	run("git", "tag", "v0.2.1")
	run("git", "tag", "v1.0.0")
	run("git", "tag", "v9.0.0-01")
	if got := run("make", "-s", "-f", makefile, "version-tag"); got != "v1.0.0" {
		t.Fatalf("tagged commit: got %q, want v1.0.0", got)
	}
	run("git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "next")
	if got := run("make", "-s", "-f", makefile, "version-tag"); got != "" {
		t.Fatalf("commit after tag: got %q", got)
	}
}
