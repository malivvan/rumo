package parser_test

import (
	"testing"

	. "github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/token"
)

// TestParseFuncDecl covers the named-function declaration form.
func TestParseFuncDecl(t *testing.T) {
	file := parseFile(t, `func add(a, b) { return a + b }`)
	if len(file.Stmts) != 1 {
		t.Fatalf("got %d statements, want 1", len(file.Stmts))
	}
	fd, ok := file.Stmts[0].(*FuncDeclStmt)
	if !ok {
		t.Fatalf("statement is %T, want *FuncDeclStmt", file.Stmts[0])
	}
	if fd.Name.Name != "add" {
		t.Errorf("name = %q, want add", fd.Name.Name)
	}
	if fd.Type == nil || fd.Type.Params == nil {
		t.Fatal("missing function type/params")
	}
	if len(fd.Type.Params.List) != 2 {
		t.Fatalf("got %d params, want 2", len(fd.Type.Params.List))
	}
	if fd.Type.Params.List[0].Name != "a" || fd.Type.Params.List[1].Name != "b" {
		t.Errorf("params = %s, %s; want a, b",
			fd.Type.Params.List[0].Name, fd.Type.Params.List[1].Name)
	}
	if fd.Body == nil || len(fd.Body.Stmts) != 1 {
		t.Fatalf("body = %+v", fd.Body)
	}
	if _, ok := fd.Body.Stmts[0].(*ReturnStmt); !ok {
		t.Errorf("body statement is %T, want *ReturnStmt", fd.Body.Stmts[0])
	}
}

// TestParseFuncDeclNested checks that a named function can be declared inside
// another function body.
func TestParseFuncDeclNested(t *testing.T) {
	file := parseFile(t, `func outer() { func inner() { return 1 }; return inner() }`)
	fd, ok := file.Stmts[0].(*FuncDeclStmt)
	if !ok {
		t.Fatalf("statement is %T, want *FuncDeclStmt", file.Stmts[0])
	}
	if fd.Name.Name != "outer" {
		t.Fatalf("name = %q, want outer", fd.Name.Name)
	}
	if len(fd.Body.Stmts) != 2 {
		t.Fatalf("body has %d statements, want 2", len(fd.Body.Stmts))
	}
	if inner, ok := fd.Body.Stmts[0].(*FuncDeclStmt); !ok || inner.Name.Name != "inner" {
		t.Errorf("first body statement = %T, want inner *FuncDeclStmt", fd.Body.Stmts[0])
	}
}

// TestParseFuncLitStillAssignment is a regression test: the anonymous form
// `x := func(...) {...}` must keep parsing as an assignment.
func TestParseFuncLitStillAssignment(t *testing.T) {
	file := parseFile(t, `x := func(a, b) { return a + b }`)
	as, ok := file.Stmts[0].(*AssignStmt)
	if !ok {
		t.Fatalf("statement is %T, want *AssignStmt", file.Stmts[0])
	}
	if _, ok := as.RHS[0].(*FuncLit); !ok {
		t.Errorf("RHS is %T, want *FuncLit", as.RHS[0])
	}
}

// TestParseFuncLitExprStmt checks that an immediately-invoked anonymous
// function still parses as an expression statement.
func TestParseFuncLitExprStmt(t *testing.T) {
	file := parseFile(t, `func() { }()`)
	es, ok := file.Stmts[0].(*ExprStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ExprStmt", file.Stmts[0])
	}
	if _, ok := es.Expr.(*CallExpr); !ok {
		t.Errorf("expression is %T, want *CallExpr", es.Expr)
	}
}

// TestFuncDeclString exercises FuncDeclStmt.String.
func TestFuncDeclString(t *testing.T) {
	file := parseFile(t, `func add(a, b) { return a + b }`)
	got := file.Stmts[0].String()
	want := `func add(a, b) {return (a + b)}`
	if got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

// TestParseForRange covers the Go-style range clause forms.
func TestParseForRange(t *testing.T) {
	tests := []struct {
		src      string
		key      string // "" means nil
		value    string // "" means nil
		define   bool
		iterable string
	}{
		{"for k, v := range xs { }", "k", "v", true, "xs"},
		{"for k := range xs { }", "k", "", true, "xs"},
		{"for range xs { }", "", "", true, "xs"},
		{"for k, v = range xs { }", "k", "v", false, "xs"},
		{"for _, v := range xs { }", "_", "v", true, "xs"},
	}
	for _, tt := range tests {
		file := parseFile(t, tt.src)
		if len(file.Stmts) != 1 {
			t.Fatalf("%q: got %d statements", tt.src, len(file.Stmts))
		}
		fr, ok := file.Stmts[0].(*ForRangeStmt)
		if !ok {
			t.Fatalf("%q: statement is %T, want *ForRangeStmt", tt.src, file.Stmts[0])
		}
		if tt.key == "" {
			if fr.Key != nil {
				t.Errorf("%q: Key = %v, want nil", tt.src, fr.Key)
			}
		} else if fr.Key == nil || fr.Key.Name != tt.key {
			t.Errorf("%q: Key = %v, want %q", tt.src, fr.Key, tt.key)
		}
		if tt.value == "" {
			if fr.Value != nil {
				t.Errorf("%q: Value = %v, want nil", tt.src, fr.Value)
			}
		} else if fr.Value == nil || fr.Value.Name != tt.value {
			t.Errorf("%q: Value = %v, want %q", tt.src, fr.Value, tt.value)
		}
		if got := fr.Tok == token.Define; got != tt.define {
			t.Errorf("%q: define = %v, want %v", tt.src, got, tt.define)
		}
		if fr.Iterable.String() != tt.iterable {
			t.Errorf("%q: iterable = %q, want %q", tt.src, fr.Iterable.String(), tt.iterable)
		}
		if fr.Body == nil {
			t.Errorf("%q: missing body", tt.src)
		}
	}
}

// TestParseForRegressions checks that the old `in` form, the range() builtin
// and C-style for headers still parse the way they did.
func TestParseForRegressions(t *testing.T) {
	file := parseFile(t, `for v in xs { }`)
	if _, ok := file.Stmts[0].(*ForInStmt); !ok {
		t.Errorf("for-in statement is %T, want *ForInStmt", file.Stmts[0])
	}

	file = parseFile(t, `for k, v in xs { }`)
	if _, ok := file.Stmts[0].(*ForInStmt); !ok {
		t.Errorf("for-in statement is %T, want *ForInStmt", file.Stmts[0])
	}

	file = parseFile(t, `xs := range(1, 5)`)
	as, ok := file.Stmts[0].(*AssignStmt)
	if !ok {
		t.Fatalf("statement is %T, want *AssignStmt", file.Stmts[0])
	}
	call, ok := as.RHS[0].(*CallExpr)
	if !ok {
		t.Fatalf("RHS is %T, want *CallExpr", as.RHS[0])
	}
	if id, ok := call.Func.(*Ident); !ok || id.Name != "range" {
		t.Errorf("callee = %v, want range", call.Func)
	}

	// range(...) as a for-header init must remain C-style, not a range clause.
	file = parseFile(t, `for i := range(2, 5); i < 3; i++ { }`)
	if _, ok := file.Stmts[0].(*ForStmt); !ok {
		t.Errorf("statement is %T, want *ForStmt", file.Stmts[0])
	}

	// range(...) as the iterable of an `in` loop still works.
	file = parseFile(t, `for v in range(1, 5) { }`)
	if _, ok := file.Stmts[0].(*ForInStmt); !ok {
		t.Errorf("statement is %T, want *ForInStmt", file.Stmts[0])
	}
}

// TestForRangeStringForm exercises ForRangeStmt.String.
func TestForRangeStringForm(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"for k, v := range xs { }", "for k, v := range xs {}"},
		{"for k := range xs { }", "for k := range xs {}"},
		{"for range xs { }", "for range xs {}"},
		{"for k = range xs { }", "for k = range xs {}"},
	} {
		file := parseFile(t, tt.src)
		if got := file.Stmts[0].String(); got != tt.want {
			t.Errorf("%q: String() = %q, want %q", tt.src, got, tt.want)
		}
	}
}
