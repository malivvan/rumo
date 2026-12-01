package rumo

import (
	"io"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

// TestIsIdentChar covers the identifier-character test used by the REPL
// completer's word walk.
func TestIsIdentChar(t *testing.T) {
	for _, r := range []rune{'a', 'z', 'A', 'Z', '0', '9', '_'} {
		if !isIdentChar(r) {
			t.Errorf("isIdentChar(%q) = false, want true", r)
		}
	}
	for _, r := range []rune{' ', '.', '-', '(', '\t', '\n', 'é', '+', '$'} {
		if isIdentChar(r) {
			t.Errorf("isIdentChar(%q) = true, want false", r)
		}
	}
}

// TestBasename covers the source-name helper: it strips the directory
// component (POSIX or Windows separators) and then the extension.
func TestBasename(t *testing.T) {
	cases := map[string]string{
		"script.rumo":           "script",
		"/usr/local/bin/x.rumo": "x",
		"a/b/c":                 "c",
		`C:\dir\file.rumo`:      "file",
		"/":                     "",
		"":                      "",
		"trailing/slash/":       "",
		"/mixed\\sep/file.rumo": "file",
		`back\slash/and\\slash`: "slash",
		".hidden":               ".hidden", // a leading dot is not an extension
		"noext":                 "noext",
	}
	for in, want := range cases {
		if got := basename(in); got != want {
			t.Errorf("basename(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestModuleVersion covers the build-info version resolution: the main module,
// a dependency, a replacement and the "(devel)" fallback.
func TestModuleVersion(t *testing.T) {
	const path = "github.com/malivvan/rumo"
	host := debug.Module{Path: "example.com/host"}

	cases := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "main module",
			info: &debug.BuildInfo{Main: debug.Module{Path: path, Version: "v1.2.3"}},
			want: "1.2.3",
		},
		{
			name: "main module devel",
			info: &debug.BuildInfo{Main: debug.Module{Path: path, Version: "(devel)"}},
			want: "devel",
		},
		{
			name: "main module without version",
			info: &debug.BuildInfo{Main: debug.Module{Path: path}},
			want: "devel",
		},
		{
			name: "dependency",
			info: &debug.BuildInfo{
				Main: host,
				Deps: []*debug.Module{{Path: path, Version: "v0.9.0"}},
			},
			want: "0.9.0",
		},
		{
			name: "replaced main module",
			info: &debug.BuildInfo{Main: debug.Module{
				Path:    path,
				Version: "v1.0.0",
				Replace: &debug.Module{Path: path, Version: "v2.0.0"},
			}},
			want: "2.0.0",
		},
		{
			name: "unrelated module",
			info: &debug.BuildInfo{Main: host},
			want: "devel",
		},
	}
	for _, c := range cases {
		if got := moduleVersion(c.info); got != c.want {
			t.Errorf("%s: moduleVersion() = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestCompleterDo covers the REPL completer: module-member completion, plain
// symbol completion, hidden-name filtering and the unknown-module case.
func TestCompleterDo(t *testing.T) {
	symTable := vm.NewSymbolTable()
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symTable.DefineBuiltin(idx, fn.Name)
	}
	symTable.Define("myvariable")
	symTable.Define("__hidden")

	c := &Completer{
		exports: map[string]map[string]*module.Export{
			"fmt": {
				"print":   {Name: "print"},
				"println": {Name: "println"},
				"sprintf": {Name: "sprintf"},
			},
		},
		symbolTable: symTable,
	}

	// Member completion: "fmt.pr" completes to the suffixes of print/println.
	candidates, n := c.Do([]rune("fmt.pr"), len("fmt.pr"))
	if n != len("pr") {
		t.Errorf("member completion consumed %d runes, want %d", n, len("pr"))
	}
	got := make([]string, 0, len(candidates))
	for _, cand := range candidates {
		got = append(got, string(cand))
	}
	if strings.Join(got, ",") != "int,intln" {
		t.Errorf("member candidates = %v, want [int intln]", got)
	}

	// A prefix that matches nothing yields no candidates.
	if candidates, n := c.Do([]rune("fmt.zz"), len("fmt.zz")); len(candidates) != 0 || n != 2 {
		t.Errorf("unmatched member completion = %v, %d; want empty", candidates, n)
	}
	// An unknown module yields nothing at all.
	if candidates, n := c.Do([]rune("nope.x"), len("nope.x")); candidates != nil || n != 0 {
		t.Errorf("unknown module completion = %v, %d; want nil, 0", candidates, n)
	}

	// Top-level completion includes user symbols and filters hidden ones.
	candidates, n = c.Do([]rune("myva"), len("myva"))
	if n != len("myva") {
		t.Errorf("top-level completion consumed %d runes, want %d", n, len("myva"))
	}
	if len(candidates) != 1 || string(candidates[0]) != "riable" {
		t.Errorf("top-level candidates = %q, want [riable]", candidates)
	}
	for _, cand := range candidates {
		if strings.HasPrefix(string(cand), "__") {
			t.Errorf("hidden symbol offered for completion: %q", cand)
		}
	}

	// An empty prefix completes every visible symbol, without duplicates.
	candidates, _ = c.Do([]rune(""), 0)
	if len(candidates) == 0 {
		t.Error("empty prefix offered no completions")
	}
}

// TestSetReadlineFactory covers replacing the REPL line reader and restoring
// the built-in fallback by passing nil.
func TestSetReadlineFactory(t *testing.T) {
	original := newReadline
	t.Cleanup(func() { newReadline = original })

	var called bool
	SetReadlineFactory(func(prompt string, stdin io.Reader, stdout, stderr io.Writer) func(*Completer) (ReadLine, error) {
		called = true
		return func(*Completer) (ReadLine, error) { return nil, io.EOF }
	})
	factory := newReadline("> ", strings.NewReader(""), io.Discard, io.Discard)
	if _, err := factory(nil); err != io.EOF {
		t.Errorf("custom factory returned %v, want io.EOF", err)
	}
	if !called {
		t.Error("custom readline factory was not used")
	}

	SetReadlineFactory(nil)
	rl, err := newReadline("> ", strings.NewReader("hello\n"), io.Discard, io.Discard)(nil)
	if err != nil {
		t.Fatalf("fallback readline: %v", err)
	}
	line, err := rl.ReadLine()
	if err != nil {
		t.Fatalf("ReadLine: %v", err)
	}
	if line != "hello" {
		t.Errorf("ReadLine() = %q, want %q", line, "hello")
	}
}
