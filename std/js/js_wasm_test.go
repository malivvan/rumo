//go:build js && wasm

package js_test

import (
	"strings"
	"sync"
	sysjs "syscall/js"
	"testing"

	"github.com/malivvan/rumo"
	rumojs "github.com/malivvan/rumo/std/js"
)

func TestAvailableTrueOnWasm(t *testing.T) {
	if !rumojs.Available {
		t.Fatal("rumojs.Available must be true on js/wasm")
	}
}

func TestModuleSurface(t *testing.T) {
	objs := rumojs.Module.Objects()
	for _, name := range []string{
		"global", "value_of", "null", "undefined", "func_of",
		"copy_bytes_to_go", "copy_bytes_to_js", "value_type",
	} {
		if objs[name] == nil {
			t.Errorf("module function %q is missing", name)
		}
	}
}

// TestInteropExampleLogs runs the playground's "js interop" example (kept in
// sync with cmd/web/index.html) twice over: console.log calls are captured by
// a Go callback and the rumo program's stdout is captured into a buffer, so the
// example fails the build if it stops producing output either way.
func TestInteropExampleLogs(t *testing.T) {
	var (
		mu   sync.Mutex
		logs [][]sysjs.Value
	)
	console := sysjs.Global().Get("console")
	callback := sysjs.FuncOf(func(this sysjs.Value, args []sysjs.Value) any {
		mu.Lock()
		logs = append(logs, append([]sysjs.Value(nil), args...))
		mu.Unlock()
		return sysjs.Undefined()
	})
	defer callback.Release()
	original := console.Get("log")
	console.Set("log", callback)
	defer console.Set("log", original)

	const code = `fmt := import("fmt")
js := import("js")

// This page runs inside a SharedWorker, so console.log goes to the browser
// devtools console (pick the worker context there), not to the panel below.
js.global().get("console").call("log", "hello from rumo (browser console)")

// fmt.println writes to the output panel.
fmt.println("hello from rumo")

userAgent := js.global().get("navigator").get("userAgent").string()
fmt.println("user agent: ", userAgent)
fmt.println("platform: ", js.global().get("navigator").get("platform").string())

values := js.value_of([1, 2, 3])
fmt.println("values length: ", values.length())
fmt.println("object value: ", js.value_of({a: 1, b: "two"}).get("b").string())
`

	s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(code)}), "main.rumo")
	s.SetImports(rumo.GetModuleMap("js", "fmt"))
	program, err := s.Compile()
	if err != nil {
		t.Fatalf("compiling the interop example: %v", err)
	}
	var stdout strings.Builder
	program.SetStdout(&stdout)
	if err := program.Run(); err != nil {
		t.Fatalf("running the interop example: %v", err)
	}

	mu.Lock()
	if len(logs) != 1 {
		mu.Unlock()
		t.Fatalf("console.log calls = %d, want 1", len(logs))
	}
	first := logs[0]
	mu.Unlock()
	if len(first) != 1 || first[0].String() != "hello from rumo (browser console)" {
		t.Errorf("console.log args = %v, want the greeting", first)
	}

	out := stdout.String()
	for _, want := range []string{
		"hello from rumo",
		"user agent:",
		"platform:",
		"values length: 3",
		"object value: two",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("program output %q does not contain %q", out, want)
		}
	}
}
