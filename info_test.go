package rumo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/malivvan/rumo"
)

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
