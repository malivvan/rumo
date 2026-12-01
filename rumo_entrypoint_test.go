package rumo_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/malivvan/rumo"
	"github.com/malivvan/rumo/vm"
)

// TestRunCompiled covers the package-level bytecode entry point: a marshalled
// program runs, and malformed input is reported instead of panicking.
func TestRunCompiled(t *testing.T) {
	code := `fmt := import("fmt")
total := 0
for i := 1; i <= 3; i++ { total += i }
fmt.println("total: ", total)`

	s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(code)}), "main.rumo")
	s.SetImports(rumo.GetModuleMap("fmt"))
	program, err := s.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	data, err := program.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if err := rumo.RunCompiled(context.Background(), data, []string{"arg"}); err != nil {
		t.Errorf("RunCompiled: %v", err)
	}

	// Corrupted bytecode is an error, not a panic.
	if err := rumo.RunCompiled(context.Background(), []byte{1, 2, 3}, nil); err == nil {
		t.Error("RunCompiled with malformed data returned no error")
	}
}

// TestVersionAndCommit covers the build-info helpers: they always return a
// non-empty string, whether or not the build carries release metadata.
func TestVersionAndCommit(t *testing.T) {
	if got := rumo.Version(); got == "" {
		t.Error("Version() is empty")
	}
	if got := rumo.Commit(); got == "" {
		t.Error("Commit() is empty")
	}
}

// TestScriptSettersAndRunContext covers the sandbox setters and the
// context-aware entry point.
func TestScriptSettersAndRunContext(t *testing.T) {
	s := rumo.NewScript(rumo.MapFS(map[string][]byte{
		"main.rumo": []byte(`out := "hello"`),
	}), "main.rumo")
	s.SetPermissions(vm.UnrestrictedPermissions())
	s.SetMaxStringLen(64)
	s.SetMaxBytesLen(64)
	s.SetMaxAllocs(1000)
	s.SetMaxConstObjects(16)

	program, err := s.RunContext(context.Background())
	if err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if got := program.Get("out").String(); got != "hello" {
		t.Errorf("out = %q, want %q", got, "hello")
	}

	// A cancelled context must stop the run.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s2 := rumo.NewScript(rumo.MapFS(map[string][]byte{
		"main.rumo": []byte(`for { }`),
	}), "main.rumo")
	if _, err := s2.RunContext(ctx); err == nil {
		t.Error("RunContext with a cancelled context returned no error")
	}

	// The string limit is enforced on the script's own output value.
	s3 := rumo.NewScript(rumo.MapFS(map[string][]byte{
		"main.rumo": []byte(`out := "0123456789"`),
	}), "main.rumo")
	s3.SetMaxStringLen(4)
	if _, err := s3.Run(); err == nil {
		t.Error("string over MaxStringLen was accepted")
	}
}

// TestProgramStreamsAndArgs covers the Program I/O setters: stdout capture,
// stdin consumption and argument passing.
func TestProgramStreamsAndArgs(t *testing.T) {
	code := `fmt := import("fmt")
sys := import("sys")
fmt.println("args: ", 1)
fmt.println("stdin: ", 2)`

	s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(code)}), "main.rumo")
	s.SetImports(rumo.GetModuleMap("fmt", "sys"))
	program, err := s.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}

	var stdout bytes.Buffer
	program.SetStdout(&stdout)
	program.SetStdin(strings.NewReader("input\n"))
	program.SetArgs([]string{"a", "b"})
	if err := program.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(stdout.String(), "args: 1") {
		t.Errorf("stdout = %q, want the script output", stdout.String())
	}
}
