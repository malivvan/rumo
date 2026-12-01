package parser

import (
	"strconv"
	"strings"

	"github.com/malivvan/rumo/vm/token"
)

// Stmt represents a statement in the AST.
type Stmt interface {
	Node
	stmtNode()
}

// AssignStmt represents an assignment statement.
type AssignStmt struct {
	LHS      []Expr
	RHS      []Expr
	Token    token.Token
	TokenPos Pos
}

func (s *AssignStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *AssignStmt) Pos() Pos {
	return s.LHS[0].Pos()
}

// End returns the position of first character immediately after the node.
func (s *AssignStmt) End() Pos {
	return s.RHS[len(s.RHS)-1].End()
}

func (s *AssignStmt) String() string {
	var lhs, rhs []string
	for _, e := range s.LHS {
		lhs = append(lhs, e.String())
	}
	for _, e := range s.RHS {
		rhs = append(rhs, e.String())
	}
	return strings.Join(lhs, ", ") + " " + s.Token.String() +
		" " + strings.Join(rhs, ", ")
}

// EmbedStmt represents a file embed statement (produced when an //embed
// directive comment precedes a := assignment).
type EmbedStmt struct {
	Patterns []string
	Assign   *AssignStmt
}

func (s *EmbedStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *EmbedStmt) Pos() Pos { return s.Assign.Pos() }

// End returns the position of first character immediately after the node.
func (s *EmbedStmt) End() Pos { return s.Assign.End() }

func (s *EmbedStmt) String() string { return s.Assign.String() }

// BadStmt represents a bad statement.
type BadStmt struct {
	From Pos
	To   Pos
}

func (s *BadStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *BadStmt) Pos() Pos {
	return s.From
}

// End returns the position of first character immediately after the node.
func (s *BadStmt) End() Pos {
	return s.To
}

func (s *BadStmt) String() string {
	return "<bad statement>"
}

// BlockStmt represents a block statement.
type BlockStmt struct {
	Stmts  []Stmt
	LBrace Pos
	RBrace Pos
}

func (s *BlockStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *BlockStmt) Pos() Pos {
	return s.LBrace
}

// End returns the position of first character immediately after the node.
func (s *BlockStmt) End() Pos {
	return s.RBrace + 1
}

func (s *BlockStmt) String() string {
	var list []string
	for _, e := range s.Stmts {
		list = append(list, e.String())
	}
	return "{" + strings.Join(list, "; ") + "}"
}

// BranchStmt represents a branch statement.
type BranchStmt struct {
	Token    token.Token
	TokenPos Pos
	Label    *Ident
}

func (s *BranchStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *BranchStmt) Pos() Pos {
	return s.TokenPos
}

// End returns the position of first character immediately after the node.
func (s *BranchStmt) End() Pos {
	if s.Label != nil {
		return s.Label.End()
	}

	return Pos(int(s.TokenPos) + len(s.Token.String()))
}

func (s *BranchStmt) String() string {
	var label string
	if s.Label != nil {
		label = " " + s.Label.Name
	}
	return s.Token.String() + label
}

// LabeledStmt represents a labeled statement (e.g. `L: stmt`).
type LabeledStmt struct {
	Label *Ident
	Colon Pos
	Stmt  Stmt
}

func (s *LabeledStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *LabeledStmt) Pos() Pos { return s.Label.Pos() }

// End returns the position of first character immediately after the node.
func (s *LabeledStmt) End() Pos { return s.Stmt.End() }

func (s *LabeledStmt) String() string {
	return s.Label.Name + ": " + s.Stmt.String()
}

// EmptyStmt represents an empty statement.
type EmptyStmt struct {
	Semicolon Pos
	Implicit  bool
}

func (s *EmptyStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *EmptyStmt) Pos() Pos {
	return s.Semicolon
}

// End returns the position of first character immediately after the node.
func (s *EmptyStmt) End() Pos {
	if s.Implicit {
		return s.Semicolon
	}
	return s.Semicolon + 1
}

func (s *EmptyStmt) String() string {
	return ";"
}

// SendStmt represents a channel send statement: `ch <- v`.
//
// Send is a statement, not an expression: it produces no value. Sending on a
// closed channel is a runtime error.
type SendStmt struct {
	Chan  Expr
	Arrow Pos
	Value Expr
}

func (s *SendStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *SendStmt) Pos() Pos { return s.Chan.Pos() }

// End returns the position of first character immediately after the node.
func (s *SendStmt) End() Pos { return s.Value.End() }

func (s *SendStmt) String() string {
	return s.Chan.String() + " <- " + s.Value.String()
}

// ImportStmt represents a Go-style import declaration.
//
//	import "name"
//	import alias "path/to/module"
//
// The module is resolved through the module map (or the import filesystem
// when file imports are enabled), exactly like the expression form
// `name := import("name")`.
type ImportStmt struct {
	ImportPos  Pos
	Alias      *Ident // nil ⇒ bind the module's last path component
	ModuleName string
}

func (s *ImportStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ImportStmt) Pos() Pos { return s.ImportPos }

// End returns the position of first character immediately after the node.
func (s *ImportStmt) End() Pos {
	return Pos(int(s.ImportPos) + len(s.String()))
}

func (s *ImportStmt) String() string {
	if s.Alias != nil {
		return "import " + s.Alias.Name + " " + strconv.Quote(s.ModuleName)
	}
	return "import " + strconv.Quote(s.ModuleName)
}

// ExportStmt represents an export statement.
type ExportStmt struct {
	ExportPos Pos
	Result    Expr
}

func (s *ExportStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ExportStmt) Pos() Pos {
	return s.ExportPos
}

// End returns the position of first character immediately after the node.
func (s *ExportStmt) End() Pos {
	return s.Result.End()
}

func (s *ExportStmt) String() string {
	return "export " + s.Result.String()
}

// ExprStmt represents an expression statement.
type ExprStmt struct {
	Expr Expr
}

func (s *ExprStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ExprStmt) Pos() Pos {
	return s.Expr.Pos()
}

// End returns the position of first character immediately after the node.
func (s *ExprStmt) End() Pos {
	return s.Expr.End()
}

func (s *ExprStmt) String() string {
	return s.Expr.String()
}

// FuncDeclStmt represents a named function declaration.
//
//	func add(a, b) { return a + b }
//
// It is lowered by the compiler to the same code as
// `add := func(a, b) { ... }`, so recursion and closures behave identically.
type FuncDeclStmt struct {
	FuncPos Pos
	Name    *Ident
	Type    *FuncType      // shares FuncType with FuncLit (params + varargs)
	Typed   *TypedFuncType // non-nil when declared with type annotations
	Body    *BlockStmt
}

func (s *FuncDeclStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *FuncDeclStmt) Pos() Pos {
	return s.FuncPos
}

// End returns the position of first character immediately after the node.
func (s *FuncDeclStmt) End() Pos {
	return s.Body.End()
}

func (s *FuncDeclStmt) String() string {
	if s.Typed != nil {
		return "func " + s.Name.Name + strings.TrimPrefix(s.Typed.String(), "func") +
			" " + s.Body.String()
	}
	return "func " + s.Name.Name + s.Type.Params.String() + " " + s.Body.String()
}

// MethodDeclStmt represents a method declaration on a user-defined type:
//
//	func (r T) Name(params) { ... }
//
// The receiver is an implicit first argument and is passed by reference.
type MethodDeclStmt struct {
	FuncPos  Pos
	Recv     *Ident
	RecvType Expr
	Name     *Ident
	Type     *FuncType
	Typed    *TypedFuncType
	Body     *BlockStmt
}

func (s *MethodDeclStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *MethodDeclStmt) Pos() Pos { return s.FuncPos }

// End returns the position of first character immediately after the node.
func (s *MethodDeclStmt) End() Pos { return s.Body.End() }

func (s *MethodDeclStmt) String() string {
	params := s.Type.Params.String()
	if s.Typed != nil {
		params = strings.TrimPrefix(s.Typed.String(), "func")
	}
	return "func (" + s.Recv.Name + " " + s.RecvType.String() + ") " +
		s.Name.Name + params + " " + s.Body.String()
}

// ForInStmt represents a for-in statement.
type ForInStmt struct {
	ForPos   Pos
	Key      *Ident
	Value    *Ident
	Iterable Expr
	Body     *BlockStmt
}

func (s *ForInStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ForInStmt) Pos() Pos {
	return s.ForPos
}

// End returns the position of first character immediately after the node.
func (s *ForInStmt) End() Pos {
	return s.Body.End()
}

func (s *ForInStmt) String() string {
	if s.Value != nil {
		return "for " + s.Key.String() + ", " + s.Value.String() +
			" in " + s.Iterable.String() + " " + s.Body.String()
	}
	return "for " + s.Key.String() + " in " + s.Iterable.String() +
		" " + s.Body.String()
}

// ForRangeStmt represents a Go-style range loop.
//
//	for k, v := range xs { ... }
//	for k := range xs     { ... }   // Value == nil
//	for range xs          { ... }   // Key == nil, Value == nil
//	for k, v = range xs   { ... }   // Tok == token.Assign
//
// Unlike `for v in xs` (which yields the value), a single loop variable here
// is the key. The two forms deliberately keep distinct semantics.
type ForRangeStmt struct {
	ForPos   Pos
	Key      *Ident      // nil ⇒ discard key
	Value    *Ident      // nil ⇒ discard value (single-variable form)
	Tok      token.Token // token.Define or token.Assign
	Iterable Expr
	Body     *BlockStmt
}

func (s *ForRangeStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ForRangeStmt) Pos() Pos {
	return s.ForPos
}

// End returns the position of first character immediately after the node.
func (s *ForRangeStmt) End() Pos {
	return s.Body.End()
}

func (s *ForRangeStmt) String() string {
	var head string
	switch {
	case s.Key != nil && s.Value != nil:
		head = "for " + s.Key.String() + ", " + s.Value.String()
	case s.Key != nil:
		head = "for " + s.Key.String()
	default:
		head = "for"
	}
	assign := " := "
	if s.Tok == token.Assign {
		assign = " = "
	}
	if s.Key == nil {
		return head + " range " + s.Iterable.String() + " " + s.Body.String()
	}
	return head + assign + "range " + s.Iterable.String() + " " + s.Body.String()
}

// ForStmt represents a for statement.
type ForStmt struct {
	ForPos Pos
	Init   Stmt
	Cond   Expr
	Post   Stmt
	Body   *BlockStmt
}

func (s *ForStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ForStmt) Pos() Pos {
	return s.ForPos
}

// End returns the position of first character immediately after the node.
func (s *ForStmt) End() Pos {
	return s.Body.End()
}

func (s *ForStmt) String() string {
	var init, cond, post string
	if s.Init != nil {
		init = s.Init.String()
	}
	if s.Cond != nil {
		cond = s.Cond.String() + " "
	}
	if s.Post != nil {
		post = s.Post.String()
	}

	if init != "" || post != "" {
		return "for " + init + " ; " + cond + " ; " + post + s.Body.String()
	}
	return "for " + cond + s.Body.String()
}

// IfStmt represents an if statement.
type IfStmt struct {
	IfPos Pos
	Init  Stmt
	Cond  Expr
	Body  *BlockStmt
	Else  Stmt // else branch; or nil
}

func (s *IfStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *IfStmt) Pos() Pos {
	return s.IfPos
}

// End returns the position of first character immediately after the node.
func (s *IfStmt) End() Pos {
	if s.Else != nil {
		return s.Else.End()
	}
	return s.Body.End()
}

func (s *IfStmt) String() string {
	var initStmt, elseStmt string
	if s.Init != nil {
		initStmt = s.Init.String() + "; "
	}
	if s.Else != nil {
		elseStmt = " else " + s.Else.String()
	}
	return "if " + initStmt + s.Cond.String() + " " +
		s.Body.String() + elseStmt
}

// IncDecStmt represents increment or decrement statement.
type IncDecStmt struct {
	Expr     Expr
	Token    token.Token
	TokenPos Pos
}

func (s *IncDecStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *IncDecStmt) Pos() Pos {
	return s.Expr.Pos()
}

// End returns the position of first character immediately after the node.
func (s *IncDecStmt) End() Pos {
	return Pos(int(s.TokenPos) + 2)
}

func (s *IncDecStmt) String() string {
	return s.Expr.String() + s.Token.String()
}

// DeferStmt represents a defer statement.
type DeferStmt struct {
	DeferPos Pos
	Call     *CallExpr
}

func (s *DeferStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *DeferStmt) Pos() Pos {
	return s.DeferPos
}

// End returns the position of first character immediately after the node.
func (s *DeferStmt) End() Pos {
	return s.Call.End()
}

func (s *DeferStmt) String() string {
	return "defer " + s.Call.String()
}

// VarStmt represents a var declaration.
//
//	var name              // declare; zero value undefined
//	var name Type         // declare with a typed zero value
//	var name = expr       // declare and infer (like :=)
//	var name Type = expr  // declare and validate/coerce the value
//	var a, b Type         // names share the declared type
type VarStmt struct {
	VarPos Pos
	Names  []*Ident
	Type   Expr   // nil ⇒ infer / untyped
	Values []Expr // nil ⇒ zero value
}

func (s *VarStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *VarStmt) Pos() Pos { return s.VarPos }

// End returns the position of first character immediately after the node.
func (s *VarStmt) End() Pos {
	if n := len(s.Values); n > 0 {
		return s.Values[n-1].End()
	}
	if s.Type != nil {
		return s.Type.End()
	}
	if n := len(s.Names); n > 0 {
		return s.Names[n-1].End()
	}
	return s.VarPos + 3
}

func (s *VarStmt) String() string {
	var names []string
	for _, n := range s.Names {
		names = append(names, n.Name)
	}
	out := "var " + strings.Join(names, ", ")
	if s.Type != nil {
		out += " " + s.Type.String()
	}
	if s.Values != nil {
		var vals []string
		for _, v := range s.Values {
			vals = append(vals, v.String())
		}
		out += " = " + strings.Join(vals, ", ")
	}
	return out
}

// VarGroupStmt represents a grouped var declaration: var ( ... ).
// It is sugar for a sequence of VarStmt declarations; Stmts holds the entries
// (BadStmt on parse errors).
type VarGroupStmt struct {
	VarPos Pos
	LParen Pos
	RParen Pos
	Stmts  []Stmt
}

func (s *VarGroupStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *VarGroupStmt) Pos() Pos { return s.VarPos }

// End returns the position of first character immediately after the node.
func (s *VarGroupStmt) End() Pos { return s.RParen + 1 }

func (s *VarGroupStmt) String() string {
	var parts []string
	for _, st := range s.Stmts {
		parts = append(parts, strings.TrimPrefix(st.String(), "var "))
	}
	return "var (" + strings.Join(parts, "; ") + ")"
}

// ConstStmt represents a const declaration.
//
//	const name = expr
//	const a, b = 1, 2
//
// An initializer is mandatory; the value must be compile-time constant.
type ConstStmt struct {
	ConstPos Pos
	Names    []*Ident
	Values   []Expr
}

func (s *ConstStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ConstStmt) Pos() Pos { return s.ConstPos }

// End returns the position of first character immediately after the node.
func (s *ConstStmt) End() Pos {
	if n := len(s.Values); n > 0 {
		return s.Values[n-1].End()
	}
	if n := len(s.Names); n > 0 {
		return s.Names[n-1].End()
	}
	return s.ConstPos + 5
}

func (s *ConstStmt) String() string {
	var names, values []string
	for _, n := range s.Names {
		names = append(names, n.Name)
	}
	for _, v := range s.Values {
		values = append(values, v.String())
	}
	return "const " + strings.Join(names, ", ") + " = " + strings.Join(values, ", ")
}

// ConstGroupStmt represents a grouped const declaration: const ( ... ).
type ConstGroupStmt struct {
	ConstPos Pos
	LParen   Pos
	RParen   Pos
	Stmts    []Stmt
}

func (s *ConstGroupStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ConstGroupStmt) Pos() Pos { return s.ConstPos }

// End returns the position of first character immediately after the node.
func (s *ConstGroupStmt) End() Pos { return s.RParen + 1 }

func (s *ConstGroupStmt) String() string {
	var parts []string
	for _, st := range s.Stmts {
		parts = append(parts, strings.TrimPrefix(st.String(), "const "))
	}
	return "const (" + strings.Join(parts, "; ") + ")"
}

// ReturnStmt represents a return statement.
type ReturnStmt struct {
	ReturnPos Pos
	Result    Expr
}

func (s *ReturnStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *ReturnStmt) Pos() Pos {
	return s.ReturnPos
}

// End returns the position of first character immediately after the node.
func (s *ReturnStmt) End() Pos {
	if s.Result != nil {
		return s.Result.End()
	}
	return s.ReturnPos + 6
}

func (s *ReturnStmt) String() string {
	if s.Result != nil {
		return "return " + s.Result.String()
	}
	return "return"
}

// SwitchStmt represents a switch statement.
//
//	switch [init;] [tag] { case ... ; case ... ; default ... }
//
// When Tag is nil, each case expression is evaluated as a boolean condition
// (Go-style "switch true"). Body.Stmts contains *CaseClause nodes only.
type SwitchStmt struct {
	SwitchPos Pos
	Init      Stmt       // optional
	Tag       Expr       // optional; nil ⇒ boolean cases
	Body      *BlockStmt // contains *CaseClause statements
}

func (s *SwitchStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *SwitchStmt) Pos() Pos { return s.SwitchPos }

// End returns the position of first character immediately after the node.
func (s *SwitchStmt) End() Pos { return s.Body.End() }

func (s *SwitchStmt) String() string {
	var parts []string
	parts = append(parts, "switch")
	if s.Init != nil {
		parts = append(parts, s.Init.String()+";")
	}
	if s.Tag != nil {
		parts = append(parts, s.Tag.String())
	}
	parts = append(parts, s.Body.String())
	return strings.Join(parts, " ")
}

// CaseClause represents a case or default clause in a switch statement.
// List is nil for the default clause.
type CaseClause struct {
	CasePos Pos
	List    []Expr // nil ⇒ default
	Colon   Pos
	Body    []Stmt
}

func (s *CaseClause) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *CaseClause) Pos() Pos { return s.CasePos }

// End returns the position of first character immediately after the node.
func (s *CaseClause) End() Pos {
	if n := len(s.Body); n > 0 {
		return s.Body[n-1].End()
	}
	return s.Colon + 1
}

func (s *CaseClause) String() string {
	var head string
	if s.List == nil {
		head = "default:"
	} else {
		var exprs []string
		for _, e := range s.List {
			exprs = append(exprs, e.String())
		}
		head = "case " + strings.Join(exprs, ", ") + ":"
	}
	var stmts []string
	for _, b := range s.Body {
		stmts = append(stmts, b.String())
	}
	if len(stmts) == 0 {
		return head
	}
	return head + " " + strings.Join(stmts, "; ")
}

// SelectStmt represents a select statement (Go-style).
//
//	select { case ... ; case ... ; default ... }
//
// Body.Stmts contains *CommClause nodes only.
type SelectStmt struct {
	SelectPos Pos
	Body      *BlockStmt // contains *CommClause statements
}

func (s *SelectStmt) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *SelectStmt) Pos() Pos { return s.SelectPos }

// End returns the position of first character immediately after the node.
func (s *SelectStmt) End() Pos { return s.Body.End() }

func (s *SelectStmt) String() string {
	return "select " + s.Body.String()
}

// CommClause represents a `case` or `default` clause inside a select
// statement.  When Comm is nil, the clause is the `default` clause; otherwise
// Comm is one of:
//
//   - *ExprStmt    wrapping `<-ch` (receive and discard)
//   - *SendStmt    `ch <- v`
//   - *AssignStmt  whose RHS is `<-ch` and whose LHS is one or two identifiers
//     (`v := <-ch` or `v, ok := <-ch`)
type CommClause struct {
	CasePos Pos
	Comm    Stmt // nil ⇒ default
	Colon   Pos
	Body    []Stmt
}

func (s *CommClause) stmtNode() {}

// Pos returns the position of first character belonging to the node.
func (s *CommClause) Pos() Pos { return s.CasePos }

// End returns the position of first character immediately after the node.
func (s *CommClause) End() Pos {
	if n := len(s.Body); n > 0 {
		return s.Body[n-1].End()
	}
	return s.Colon + 1
}

func (s *CommClause) String() string {
	var head string
	if s.Comm == nil {
		head = "default:"
	} else {
		head = "case " + s.Comm.String() + ":"
	}
	var stmts []string
	for _, b := range s.Body {
		stmts = append(stmts, b.String())
	}
	if len(stmts) == 0 {
		return head
	}
	return head + " " + strings.Join(stmts, "; ")
}
