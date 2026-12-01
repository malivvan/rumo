package parser_test

import (
	"testing"

	. "github.com/malivvan/rumo/vm/parser"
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
