package parser_test

import (
	"testing"

	. "github.com/malivvan/rumo/vm/parser"
)

func parseFile(t *testing.T, src string) *File {
	t.Helper()
	fileSet := NewFileSet()
	f := fileSet.AddFile("test", -1, len(src))
	p := NewParser(f, []byte(src), nil)
	file, err := p.ParseFile()
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return file
}

// TestStatementStringForms parses one of each statement form and renders the
// AST, which exercises the String() methods of every statement node.
func TestStatementStringForms(t *testing.T) {
	cases := []string{
		"x := 1",
		"x = 2",
		"x += 3",
		"x++",
		"x--",
		"_ = 1",
		"a, b := 1, 2",
		"return",
		"return 1",
		"break",
		"continue",
		"goto L\nL:",
		"L: x := 1",
		"if x { }",
		"if x { } else { }",
		"if x := 1; x { }",
		"for { }",
		"for i := 0; i < 1; i++ { }",
		"for x < 1 { }",
		"for k, v in m { }",
		"for v in m { }",
		"switch x { case 1: }",
		"switch { default: }",
		"switch x { case 1: fallthrough; default: }",
		"select { case c.recv(): }",
		"select { default: }",
		"defer f()",
		"export 1",
		"type P struct { x int }",
		"type F func(a int) int",
		"[1, 2]",
		"m.k",
	}
	for _, src := range cases {
		file := parseFile(t, src)
		if len(file.Stmts) == 0 {
			t.Fatalf("%q parsed no statements", src)
		}
		if got := file.String(); got == "" {
			t.Fatalf("%q has an empty File.String()", src)
		}
		for _, st := range file.Stmts {
			if st.String() == "" {
				t.Fatalf("%q: %T has an empty String()", src, st)
			}
			if st.Pos() != NoPos && st.End() < st.Pos() {
				t.Fatalf("%q: %T has End() before Pos()", src, st)
			}
		}
	}
}

func TestBlockAndEmptyStatements(t *testing.T) {
	file := parseFile(t, ";;")
	if len(file.Stmts) == 0 {
		t.Fatal("empty statements were dropped")
	}
	for _, st := range file.Stmts {
		if _, ok := st.(*EmptyStmt); !ok {
			t.Fatalf("got %T, want *EmptyStmt", st)
		}
		if st.String() == "" {
			t.Fatal("EmptyStmt.String() is empty")
		}
	}

	// A block statement only appears as a body, not at the top level (where
	// a leading brace starts a map literal).
	ifStmt := parseFile(t, "if true { x := 1 }").Stmts[0].(*IfStmt)
	if ifStmt.Body == nil || ifStmt.Body.String() == "" {
		t.Fatal("BlockStmt body is missing or renders empty")
	}
	for _, st := range ifStmt.Body.Stmts {
		if st.String() == "" {
			t.Fatalf("%T inside a block renders empty", st)
		}
	}
}
