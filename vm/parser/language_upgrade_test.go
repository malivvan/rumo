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

// TestParseStructLit covers TypeName{...} struct literals.
func TestParseStructLit(t *testing.T) {
	file := parseFile(t, `Point{x: 1, y: 2}`)
	es, ok := file.Stmts[0].(*ExprStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ExprStmt", file.Stmts[0])
	}
	sl, ok := es.Expr.(*StructLit)
	if !ok {
		t.Fatalf("expression is %T, want *StructLit", es.Expr)
	}
	if sl.TypeName.Name != "Point" {
		t.Errorf("type = %q, want Point", sl.TypeName.Name)
	}
	if len(sl.Elements) != 2 {
		t.Fatalf("got %d elements, want 2", len(sl.Elements))
	}
	if sl.Elements[0].Key != "x" || sl.Elements[1].Key != "y" {
		t.Errorf("keys = %q, %q; want x, y", sl.Elements[0].Key, sl.Elements[1].Key)
	}
	if got, want := sl.String(), "Point{x: 1, y: 2}"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	// Empty literal.
	file = parseFile(t, `Point{}`)
	sl = file.Stmts[0].(*ExprStmt).Expr.(*StructLit)
	if len(sl.Elements) != 0 {
		t.Errorf("empty literal has %d elements", len(sl.Elements))
	}

	// Nested literal as a field value.
	file = parseFile(t, `Rect{tl: Point{x: 1}, br: Point{y: 2}}`)
	sl = file.Stmts[0].(*ExprStmt).Expr.(*StructLit)
	if _, ok := sl.Elements[0].Value.(*StructLit); !ok {
		t.Errorf("nested field value is %T, want *StructLit", sl.Elements[0].Value)
	}
}

// TestParseStructLitHeaders checks struct literals in init statements while
// `{` in conditions still opens the block.
func TestParseStructLitHeaders(t *testing.T) {
	file := parseFile(t, `if p := Point{x: 1}; p.x > 0 { }`)
	ifs, ok := file.Stmts[0].(*IfStmt)
	if !ok {
		t.Fatalf("statement is %T, want *IfStmt", file.Stmts[0])
	}
	as, ok := ifs.Init.(*AssignStmt)
	if !ok {
		t.Fatalf("init is %T, want *AssignStmt", ifs.Init)
	}
	if _, ok := as.RHS[0].(*StructLit); !ok {
		t.Errorf("init RHS is %T, want *StructLit", as.RHS[0])
	}

	file = parseFile(t, `for p := Point{x: 1}; p.x > 0; p = p { }`)
	fs, ok := file.Stmts[0].(*ForStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ForStmt", file.Stmts[0])
	}
	if _, ok := fs.Init.(*AssignStmt).RHS[0].(*StructLit); !ok {
		t.Errorf("for init RHS is %T, want *StructLit", fs.Init.(*AssignStmt).RHS[0])
	}

	// Regression: a bare identifier in a condition is not a struct literal.
	file = parseFile(t, `if x { }`)
	if ifs := file.Stmts[0].(*IfStmt); ifs.Cond == nil {
		t.Error("missing condition")
	}
	file = parseFile(t, `for x { }`)
	if fs := file.Stmts[0].(*ForStmt); fs.Cond == nil || fs.Body == nil {
		t.Error("for x { } did not parse as condition + block")
	}
	file = parseFile(t, `switch x { case 1: }`)
	if _, ok := file.Stmts[0].(*SwitchStmt); !ok {
		t.Errorf("statement is %T, want *SwitchStmt", file.Stmts[0])
	}
}

// TestParseVarStmt covers the var declaration forms.
func TestParseVarStmt(t *testing.T) {
	tests := []struct {
		src    string
		names  []string
		typ    string // "" means nil
		values int    // -1 means nil values
	}{
		{"var x", []string{"x"}, "", -1},
		{"var x int", []string{"x"}, "int", -1},
		{"var x int = 1", []string{"x"}, "int", 1},
		{"var x = 1", []string{"x"}, "", 1},
		{"var a, b int = 1, 2", []string{"a", "b"}, "int", 2},
		{"var a, b = 1, 2", []string{"a", "b"}, "", 2},
	}
	for _, tt := range tests {
		file := parseFile(t, tt.src)
		vs, ok := file.Stmts[0].(*VarStmt)
		if !ok {
			t.Fatalf("%q: statement is %T, want *VarStmt", tt.src, file.Stmts[0])
		}
		if len(vs.Names) != len(tt.names) {
			t.Fatalf("%q: got %d names, want %d", tt.src, len(vs.Names), len(tt.names))
		}
		for i, want := range tt.names {
			if vs.Names[i].Name != want {
				t.Errorf("%q: name %d = %q, want %q", tt.src, i, vs.Names[i].Name, want)
			}
		}
		if tt.typ == "" {
			if vs.Type != nil {
				t.Errorf("%q: Type = %v, want nil", tt.src, vs.Type)
			}
		} else if vs.Type == nil || vs.Type.String() != tt.typ {
			t.Errorf("%q: Type = %v, want %q", tt.src, vs.Type, tt.typ)
		}
		if tt.values < 0 {
			if vs.Values != nil {
				t.Errorf("%q: Values = %v, want nil", tt.src, vs.Values)
			}
		} else if len(vs.Values) != tt.values {
			t.Errorf("%q: got %d values, want %d", tt.src, len(vs.Values), tt.values)
		}
		if vs.String() == "" {
			t.Errorf("%q: empty String()", tt.src)
		}
	}
}

// TestParseVarTypedFunc checks typed function annotations.
func TestParseVarTypedFunc(t *testing.T) {
	file := parseFile(t, `var f func(int) int = func(a) { return a }`)
	vs, ok := file.Stmts[0].(*VarStmt)
	if !ok {
		t.Fatalf("statement is %T, want *VarStmt", file.Stmts[0])
	}
	ft, ok := vs.Type.(*TypedFuncType)
	if !ok {
		t.Fatalf("Type is %T, want *TypedFuncType", vs.Type)
	}
	if len(ft.Params) != 1 || ft.Params[0].Type.String() != "int" {
		t.Errorf("params = %v", ft.Params)
	}
	if ft.Result == nil || ft.Result.String() != "int" {
		t.Errorf("result = %v, want int", ft.Result)
	}
	if _, ok := vs.Values[0].(*FuncLit); !ok {
		t.Errorf("initialiser is %T, want *FuncLit", vs.Values[0])
	}
}

// TestParseVarGroup covers grouped var declarations.
func TestParseVarGroup(t *testing.T) {
	file := parseFile(t, "var (\n\tx int\n\ty = 2\n\tz\n)")
	vg, ok := file.Stmts[0].(*VarGroupStmt)
	if !ok {
		t.Fatalf("statement is %T, want *VarGroupStmt", file.Stmts[0])
	}
	if len(vg.Stmts) != 3 {
		t.Fatalf("got %d entries, want 3", len(vg.Stmts))
	}
	x := vg.Stmts[0].(*VarStmt)
	if x.Names[0].Name != "x" || x.Type == nil || x.Type.String() != "int" || x.Values != nil {
		t.Errorf("first entry = %v", x)
	}
	y := vg.Stmts[1].(*VarStmt)
	if y.Names[0].Name != "y" || y.Type != nil || len(y.Values) != 1 {
		t.Errorf("second entry = %v", y)
	}
	z := vg.Stmts[2].(*VarStmt)
	if z.Names[0].Name != "z" || z.Type != nil || z.Values != nil {
		t.Errorf("third entry = %v", z)
	}
	if vg.String() == "" {
		t.Error("empty String()")
	}

	// Grouped names inside a group.
	file = parseFile(t, `var ( a, b int )`)
	vg = file.Stmts[0].(*VarGroupStmt)
	if len(vg.Stmts) != 1 {
		t.Fatalf("got %d entries, want 1", len(vg.Stmts))
	}
	ab := vg.Stmts[0].(*VarStmt)
	if len(ab.Names) != 2 || ab.Names[0].Name != "a" || ab.Names[1].Name != "b" {
		t.Errorf("grouped names = %v", ab.Names)
	}

	// A group inside a function body.
	file = parseFile(t, `func f() { var ( x int ) }`)
	fd := file.Stmts[0].(*FuncDeclStmt)
	if _, ok := fd.Body.Stmts[0].(*VarGroupStmt); !ok {
		t.Errorf("body statement is %T, want *VarGroupStmt", fd.Body.Stmts[0])
	}

	// Malformed entries are still parse errors.
	expectParseError(t, `var ( x int; = 2 )`)
}

// TestParseDefineStillWorks is a regression test for :=.
func TestParseDefineStillWorks(t *testing.T) {
	file := parseFile(t, `x := 1`)
	if _, ok := file.Stmts[0].(*AssignStmt); !ok {
		t.Errorf("statement is %T, want *AssignStmt", file.Stmts[0])
	}
}

// TestParseChannelOperators covers `ch <- v` and `<-ch`.
func TestParseChannelOperators(t *testing.T) {
	// Send statement.
	file := parseFile(t, `ch <- v`)
	send, ok := file.Stmts[0].(*SendStmt)
	if !ok {
		t.Fatalf("statement is %T, want *SendStmt", file.Stmts[0])
	}
	if id, ok := send.Chan.(*Ident); !ok || id.Name != "ch" {
		t.Errorf("chan = %v, want ch", send.Chan)
	}
	if id, ok := send.Value.(*Ident); !ok || id.Name != "v" {
		t.Errorf("value = %v, want v", send.Value)
	}
	if got, want := send.String(), "ch <- v"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	// Receive expression.
	file = parseFile(t, `x := <-ch`)
	as, ok := file.Stmts[0].(*AssignStmt)
	if !ok {
		t.Fatalf("statement is %T, want *AssignStmt", file.Stmts[0])
	}
	u, ok := as.RHS[0].(*UnaryExpr)
	if !ok || u.Token != token.Arrow {
		t.Fatalf("RHS = %v, want *UnaryExpr with <-", as.RHS[0])
	}

	// Receive as an expression statement (e.g. a select comm).
	file = parseFile(t, `<-ch`)
	es, ok := file.Stmts[0].(*ExprStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ExprStmt", file.Stmts[0])
	}
	if _, ok := es.Expr.(*UnaryExpr); !ok {
		t.Errorf("expression is %T, want *UnaryExpr", es.Expr)
	}

	// Chained send is not an expression: must be a parse error.
	expectParseError(t, `a <- b <- c`)
}

// TestParseSelectNewForms covers the Go-style comm clauses in select.
func TestParseSelectNewForms(t *testing.T) {
	file := parseFile(t, `select {
	case <-a:
	case b <- 1:
	case v := <-c:
	case x, ok := <-d:
	default:
	}`)
	sel, ok := file.Stmts[0].(*SelectStmt)
	if !ok {
		t.Fatalf("statement is %T, want *SelectStmt", file.Stmts[0])
	}
	if len(sel.Body.Stmts) != 5 {
		t.Fatalf("got %d clauses, want 5", len(sel.Body.Stmts))
	}
	kinds := []string{"recv", "send", "assign1", "assign2", "default"}
	for i, want := range kinds {
		cc := sel.Body.Stmts[i].(*CommClause)
		switch want {
		case "default":
			if cc.Comm != nil {
				t.Errorf("clause %d: Comm = %v, want nil", i, cc.Comm)
			}
		case "recv":
			es, ok := cc.Comm.(*ExprStmt)
			if !ok {
				t.Fatalf("clause %d: comm is %T, want *ExprStmt", i, cc.Comm)
			}
			if u, ok := es.Expr.(*UnaryExpr); !ok || u.Token != token.Arrow {
				t.Errorf("clause %d: expr is %v, want <-recv", i, es.Expr)
			}
		case "send":
			if _, ok := cc.Comm.(*SendStmt); !ok {
				t.Errorf("clause %d: comm is %T, want *SendStmt", i, cc.Comm)
			}
		default: // assignment forms
			as, ok := cc.Comm.(*AssignStmt)
			if !ok {
				t.Fatalf("clause %d: comm is %T, want *AssignStmt", i, cc.Comm)
			}
			u, ok := as.RHS[0].(*UnaryExpr)
			if !ok || u.Token != token.Arrow {
				t.Errorf("clause %d: RHS is %v, want <-recv", i, as.RHS[0])
			}
		}
	}
}

// TestParseImportStmt covers the Go-style import declaration.
func TestParseImportStmt(t *testing.T) {
	file := parseFile(t, `import "fmt"`)
	is, ok := file.Stmts[0].(*ImportStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ImportStmt", file.Stmts[0])
	}
	if is.ModuleName != "fmt" {
		t.Errorf("module = %q, want fmt", is.ModuleName)
	}
	if is.Alias != nil {
		t.Errorf("alias = %v, want nil", is.Alias)
	}

	file = parseFile(t, `import m "path/to/math"`)
	is = file.Stmts[0].(*ImportStmt)
	if is.Alias == nil || is.Alias.Name != "m" {
		t.Fatalf("alias = %v, want m", is.Alias)
	}
	if is.ModuleName != "path/to/math" {
		t.Errorf("module = %q, want path/to/math", is.ModuleName)
	}
	if got, want := is.String(), `import m "path/to/math"`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	// Multiple imports in one file.
	file = parseFile(t, "import \"a\"\nimport \"b\"")
	if len(file.Stmts) != 2 {
		t.Fatalf("got %d statements, want 2", len(file.Stmts))
	}
	if file.Stmts[0].(*ImportStmt).ModuleName != "a" ||
		file.Stmts[1].(*ImportStmt).ModuleName != "b" {
		t.Errorf("modules = %q, %q",
			file.Stmts[0].(*ImportStmt).ModuleName,
			file.Stmts[1].(*ImportStmt).ModuleName)
	}
}

// TestParseImportExprRegression checks that the expression form still parses.
func TestParseImportExprRegression(t *testing.T) {
	file := parseFile(t, `fmt := import("fmt")`)
	as, ok := file.Stmts[0].(*AssignStmt)
	if !ok {
		t.Fatalf("statement is %T, want *AssignStmt", file.Stmts[0])
	}
	ie, ok := as.RHS[0].(*ImportExpr)
	if !ok {
		t.Fatalf("RHS is %T, want *ImportExpr", as.RHS[0])
	}
	if ie.ModuleName != "fmt" {
		t.Errorf("module = %q, want fmt", ie.ModuleName)
	}

	// Standalone expression statement.
	file = parseFile(t, `import("fmt")`)
	es, ok := file.Stmts[0].(*ExprStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ExprStmt", file.Stmts[0])
	}
	if _, ok := es.Expr.(*ImportExpr); !ok {
		t.Errorf("expression is %T, want *ImportExpr", es.Expr)
	}
}

// TestParseTypedFuncDecl covers typed named-function declarations.
func TestParseTypedFuncDecl(t *testing.T) {
	file := parseFile(t, `func add(a, b int) int { return a + b }`)
	fd, ok := file.Stmts[0].(*FuncDeclStmt)
	if !ok {
		t.Fatalf("statement is %T, want *FuncDeclStmt", file.Stmts[0])
	}
	if fd.Typed == nil {
		t.Fatal("typed declaration has nil Typed signature")
	}
	if len(fd.Typed.Params) != 2 {
		t.Fatalf("got %d typed params, want 2", len(fd.Typed.Params))
	}
	for i, want := range []string{"a", "b"} {
		p := fd.Typed.Params[i]
		if p.Name == nil || p.Name.Name != want {
			t.Errorf("param %d name = %v, want %q", i, p.Name, want)
		}
		if p.Type == nil || p.Type.String() != "int" {
			t.Errorf("param %d type = %v, want int", i, p.Type)
		}
	}
	if fd.Typed.Result == nil || fd.Typed.Result.String() != "int" {
		t.Errorf("result = %v, want int", fd.Typed.Result)
	}
	if fd.Type == nil || len(fd.Type.Params.List) != 2 {
		t.Errorf("derived untyped params = %v", fd.Type)
	}
	if got, want := fd.String(), `func add(a int, b int) int {return (a + b)}`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

// TestParseTypedFuncLit covers typed function literals.
func TestParseTypedFuncLit(t *testing.T) {
	file := parseFile(t, `f := func(a int) int { return a * 2 }`)
	as := file.Stmts[0].(*AssignStmt)
	fl, ok := as.RHS[0].(*FuncLit)
	if !ok {
		t.Fatalf("RHS is %T, want *FuncLit", as.RHS[0])
	}
	if fl.Typed == nil {
		t.Fatal("typed literal has nil Typed signature")
	}
	if len(fl.Typed.Params) != 1 || fl.Typed.Params[0].Type.String() != "int" {
		t.Errorf("params = %v", fl.Typed.Params)
	}
}

// TestParseTypedFuncGrouped covers grouped names in every typed position.
func TestParseTypedFuncGrouped(t *testing.T) {
	// Type statement position.
	file := parseFile(t, `type Handler func(a, b int) int`)
	ts := file.Stmts[0].(*TypeStmt)
	ft := ts.Type.(*TypedFuncType)
	if len(ft.Params) != 2 {
		t.Fatalf("grouped names: got %d params, want 2", len(ft.Params))
	}
	if ft.Params[0].Name.Name != "a" || ft.Params[1].Name.Name != "b" {
		t.Errorf("grouped names = %v, %v", ft.Params[0].Name, ft.Params[1].Name)
	}

	// Bare positional types must still parse as unnamed params.
	file = parseFile(t, `type F func(int, string) bool`)
	ft = file.Stmts[0].(*TypeStmt).Type.(*TypedFuncType)
	if len(ft.Params) != 2 {
		t.Fatalf("bare types: got %d params, want 2", len(ft.Params))
	}
	for i, want := range []string{"int", "string"} {
		if ft.Params[i].Name != nil {
			t.Errorf("bare type %d has name %v", i, ft.Params[i].Name)
		}
		if ft.Params[i].Type.String() != want {
			t.Errorf("bare type %d = %q, want %q", i, ft.Params[i].Type, want)
		}
	}
}

// TestParseFuncDisambiguation regressions: these must stay untyped.
func TestParseFuncDisambiguation(t *testing.T) {
	// Literal positions.
	for _, src := range []string{
		`func(a, b) { }`,
		`func(int) { }`,
		`func(...xs) { }`,
	} {
		file := parseFile(t, "x := "+src)
		as := file.Stmts[0].(*AssignStmt)
		fl, ok := as.RHS[0].(*FuncLit)
		if !ok {
			t.Fatalf("%q: RHS is %T, want *FuncLit", src, as.RHS[0])
		}
		if fl.Typed != nil {
			t.Errorf("%q parsed as a typed literal", src)
		}
	}
	// Declaration positions.
	for _, src := range []string{
		`func f(a, b) { }`,
		`func f(...xs) { }`,
	} {
		file := parseFile(t, src)
		if fd := file.Stmts[0].(*FuncDeclStmt); fd.Typed != nil {
			t.Errorf("%q parsed as a typed declaration", src)
		}
	}
}

// TestParseStructLitPositional covers positional struct literals and the
// keyed/positional distinction.
func TestParseStructLitPositional(t *testing.T) {
	file := parseFile(t, `Point{1, 2}`)
	sl := file.Stmts[0].(*ExprStmt).Expr.(*StructLit)
	if !sl.Positional {
		t.Fatal("positional literal not marked Positional")
	}
	if len(sl.Elements) != 2 {
		t.Fatalf("got %d elements, want 2", len(sl.Elements))
	}
	if got, want := sl.String(), "Point{1, 2}"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	// Keyed literals remain keyed.
	file = parseFile(t, `Point{x: 1}`)
	sl = file.Stmts[0].(*ExprStmt).Expr.(*StructLit)
	if sl.Positional {
		t.Fatal("keyed literal marked Positional")
	}

	// A parenthesised ternary is a positional value, not a computed key.
	file = parseFile(t, `Point{(c ? 1 : 2)}`)
	sl = file.Stmts[0].(*ExprStmt).Expr.(*StructLit)
	if sl.Positional != true {
		t.Fatal("parenthesised ternary should be positional")
	}

	// Computed parenthesised keys are still parsed as keyed so the compiler
	// can reject them precisely.
	file = parseFile(t, `Point{(k): 1}`)
	sl = file.Stmts[0].(*ExprStmt).Expr.(*StructLit)
	if sl.Positional {
		t.Fatal("computed key should be parsed as keyed")
	}

	// Mixing forms is a parse error.
	expectParseError(t, `Point{x: 1, 2}`)
	expectParseError(t, `Point{1, x: 2}`)
}

// TestParseConst covers const declarations and groups.
func TestParseConst(t *testing.T) {
	file := parseFile(t, `const x = 40 + 2`)
	cs, ok := file.Stmts[0].(*ConstStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ConstStmt", file.Stmts[0])
	}
	if len(cs.Names) != 1 || cs.Names[0].Name != "x" {
		t.Errorf("names = %v", cs.Names)
	}
	if len(cs.Values) != 1 {
		t.Fatalf("got %d values, want 1", len(cs.Values))
	}
	if got, want := cs.String(), `const x = (40 + 2)`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}

	// Parallel values.
	file = parseFile(t, `const a, b = 1, 2`)
	cs = file.Stmts[0].(*ConstStmt)
	if len(cs.Names) != 2 || len(cs.Values) != 2 {
		t.Fatalf("parallel const = %v / %v", cs.Names, cs.Values)
	}

	// Grouped constants.
	file = parseFile(t, "const (\n\ta = 1\n\tb = a + 1\n)")
	cg, ok := file.Stmts[0].(*ConstGroupStmt)
	if !ok {
		t.Fatalf("statement is %T, want *ConstGroupStmt", file.Stmts[0])
	}
	if len(cg.Stmts) != 2 {
		t.Fatalf("got %d entries, want 2", len(cg.Stmts))
	}
	if cg.String() == "" {
		t.Error("empty String()")
	}

	// An initializer is mandatory and type annotations are not supported.
	expectParseError(t, `const x`)
	expectParseError(t, `const x int = 1`)
}

// TestParseSingleReturnOnly pins that functions keep at most one return value.
func TestParseSingleReturnOnly(t *testing.T) {
	expectParseError(t, `f := func() { return 1, 2 }`)
}

// TestParseMethodDecl covers method declaration syntax and disambiguation.
func TestParseMethodDecl(t *testing.T) {
	file := parseFile(t, `func (c Counter) inc() { c.n += 1 }`)
	md, ok := file.Stmts[0].(*MethodDeclStmt)
	if !ok {
		t.Fatalf("statement is %T, want *MethodDeclStmt", file.Stmts[0])
	}
	if md.Recv.Name != "c" || md.RecvType.String() != "Counter" || md.Name.Name != "inc" {
		t.Errorf("method decl = %v", md)
	}
	if md.String() == "" {
		t.Error("empty String()")
	}

	// Typed method signature.
	file = parseFile(t, `func (c Counter) add(n int) int { return c.n + n }`)
	md = file.Stmts[0].(*MethodDeclStmt)
	if md.Typed == nil || md.Typed.Result == nil {
		t.Errorf("typed method not parsed: %+v", md.Typed)
	}

	// Regressions: anonymous and named functions are not methods.
	file = parseFile(t, `x := func(a, b) { return a + b }`)
	if _, ok := file.Stmts[0].(*AssignStmt); !ok {
		t.Errorf("anonymous function parsed as %T", file.Stmts[0])
	}
	file = parseFile(t, `func f(a, b) { return a + b }`)
	if _, ok := file.Stmts[0].(*FuncDeclStmt); !ok {
		t.Errorf("named function parsed as %T", file.Stmts[0])
	}
}

// TestParseTypedCollections covers the collection type grammar (`[]T`,
// `map[K]V`) and typed literals, plus regressions for the bare array literal
// and the `map()` builtin call.
func TestParseTypedCollections(t *testing.T) {
	// Typed array literal, including nesting.
	file := parseFile(t, `xs := []int{1, 2, 3}`)
	assign := file.Stmts[0].(*AssignStmt)
	lit := assign.RHS[0].(*ArrayLit)
	if lit.Type == nil || lit.Type.String() != "[]int" {
		t.Fatalf("typed array literal type = %v", lit.Type)
	}
	if len(lit.Elements) != 3 {
		t.Errorf("elements = %d, want 3", len(lit.Elements))
	}
	if lit.String() != "[]int{1, 2, 3}" {
		t.Errorf("String() = %q", lit.String())
	}

	file = parseFile(t, `xs := [][]int{[]int{1}, []int{2}}`)
	outer := file.Stmts[0].(*AssignStmt).RHS[0].(*ArrayLit)
	if outer.Type.String() != "[][]int" {
		t.Errorf("nested element type = %q", outer.Type.String())
	}

	// Typed map literal.
	file = parseFile(t, `m := map[string]int{a: 1}`)
	mlit := file.Stmts[0].(*AssignStmt).RHS[0].(*MapLit)
	if mlit.Type == nil || mlit.Type.String() != "map[string]int" {
		t.Fatalf("typed map literal type = %v", mlit.Type)
	}
	if len(mlit.Elements) != 1 {
		t.Errorf("elements = %d, want 1", len(mlit.Elements))
	}

	// Type annotations: var, type statements, struct fields, typed params.
	file = parseFile(t, `var xs []int; var m map[string][]int`)
	varStmt := file.Stmts[0].(*VarStmt)
	if varStmt.Type == nil || varStmt.Type.String() != "[]int" {
		t.Errorf("var type = %v", varStmt.Type)
	}
	if got := file.Stmts[1].(*VarStmt).Type.String(); got != "map[string][]int" {
		t.Errorf("var map type = %q", got)
	}

	file = parseFile(t, `type Names []string`)
	ts := file.Stmts[0].(*TypeStmt)
	if ts.Type.String() != "[]string" {
		t.Errorf("type statement = %q", ts.Type.String())
	}

	file = parseFile(t, `type Row struct { xs []int; m map[string]float }`)
	st := file.Stmts[0].(*TypeStmt).Type.(*StructType)
	if got := st.Fields[0].Type.String(); got != "[]int" {
		t.Errorf("field type = %q", got)
	}
	if got := st.Fields[1].Type.String(); got != "map[string]float" {
		t.Errorf("field type = %q", got)
	}

	file = parseFile(t, `func f(xs []int, m map[string]int) []int { return xs }`)
	fd := file.Stmts[0].(*FuncDeclStmt)
	if fd.Typed == nil || len(fd.Typed.Params) != 2 {
		t.Fatalf("typed signature = %+v", fd.Typed)
	}
	if got := fd.Typed.Params[0].Type.String(); got != "[]int" {
		t.Errorf("param type = %q", got)
	}
	if got := fd.Typed.Result.String(); got != "[]int" {
		t.Errorf("result type = %q", got)
	}

	// Regressions: a bare `[]` is still the empty array literal and `map(...)`
	// is still the builtin call.
	file = parseFile(t, `xs := []`)
	empty := file.Stmts[0].(*AssignStmt).RHS[0].(*ArrayLit)
	if empty.Type != nil || len(empty.Elements) != 0 {
		t.Errorf("empty array literal = %v", empty)
	}
	file = parseFile(t, `m := map([["a", 1]])`)
	if _, ok := file.Stmts[0].(*AssignStmt).RHS[0].(*CallExpr); !ok {
		t.Errorf("map(...) parsed as %T", file.Stmts[0].(*AssignStmt).RHS[0])
	}
}
