package parser_test

import (
	"testing"

	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/token"
)

// TestASTNodePositions exercises the positional and rendering methods of every
// AST node type. Each node must report a start/end pair in order and a
// non-empty String() rendering; these methods back error messages and the
// `-trace` output.
func TestASTNodePositions(t *testing.T) {
	ident := &parser.Ident{Name: "x", NamePos: 1}
	list := &parser.IdentList{LParen: 1, RParen: 3, List: []*parser.Ident{ident}}
	block := &parser.BlockStmt{LBrace: 20, RBrace: 30, Stmts: []parser.Stmt{
		&parser.ExprStmt{Expr: ident},
	}}
	exprStmt := &parser.ExprStmt{Expr: ident}

	nodes := []parser.Node{
		// Expressions.
		ident,
		list,
		&parser.IntLit{Value: 42, ValuePos: 1, Literal: "42"},
		&parser.FloatLit{Value: 1.5, ValuePos: 1, Literal: "1.5"},
		&parser.CharLit{Value: 'a', ValuePos: 1, Literal: "'a'"},
		&parser.StringLit{Value: "s", ValuePos: 1, Literal: `"s"`},
		&parser.BoolLit{Value: true, ValuePos: 1, Literal: "true"},
		&parser.UndefinedLit{TokenPos: 1},
		&parser.BadExpr{From: 1, To: 2},
		&parser.ArrayLit{LBrack: 1, RBrack: 4, Elements: []parser.Expr{ident}},
		&parser.ArrayLit{
			Type:     &parser.ArrayType{LBrack: 1, RBrack: 2, Elem: ident},
			LBrack:   1,
			RBrack:   6,
			Elements: []parser.Expr{ident},
		},
		&parser.MapLit{LBrace: 1, RBrace: 8, Elements: []*parser.MapElementLit{
			{Key: "k", KeyPos: 2, ColonPos: 3, Value: ident},
		}},
		&parser.MapLit{
			Type:   &parser.MapType{MapPos: 1, LBrack: 4, Key: ident, RBrack: 5, Value: ident},
			MapPos: 1, LBrace: 7, RBrace: 9,
		},
		&parser.StructLit{TypeName: ident, LBrace: 2, RBrace: 8, Elements: []*parser.MapElementLit{
			{Key: "k", KeyPos: 3, ColonPos: 4, Value: ident},
		}},
		&parser.ParenExpr{LParen: 1, RParen: 3, Expr: ident},
		&parser.SelectorExpr{Expr: ident, Sel: &parser.StringLit{Value: "f", ValuePos: 3, Literal: `"f"`}},
		&parser.IndexExpr{Expr: ident, LBrack: 2, Index: ident, RBrack: 4},
		&parser.SliceExpr{Expr: ident, LBrack: 2, Low: ident, High: ident, RBrack: 6},
		&parser.UnaryExpr{Expr: ident, Token: token.Sub, TokenPos: 1},
		&parser.BinaryExpr{LHS: ident, RHS: ident, Token: token.Add, TokenPos: 3},
		&parser.CondExpr{Cond: ident, True: ident, False: ident, QuestionPos: 3, ColonPos: 5},
		&parser.CallExpr{Func: ident, LParen: 2, Args: []parser.Expr{ident}, RParen: 4},
		&parser.ErrorExpr{ErrorPos: 1, LParen: 6, Expr: ident, RParen: 8},
		&parser.FuncLit{Type: &parser.FuncType{FuncPos: 1, Params: list}, Body: block},
		&parser.FuncType{FuncPos: 1, Params: list},
		&parser.GoExpr{GoPos: 1, Call: &parser.CallExpr{Func: ident, LParen: 4, RParen: 6}},
		&parser.ImportExpr{ModuleName: "fmt", Token: token.Import, TokenPos: 1},

		// Type expressions.
		&parser.ArrayType{LBrack: 1, RBrack: 2, Elem: ident},
		&parser.MapType{MapPos: 1, LBrack: 4, Key: ident, RBrack: 5, Value: ident},
		&parser.StructType{StructPos: 1, LBrace: 2, RBrace: 9, Fields: []*parser.StructField{
			{Names: []*parser.Ident{ident}, Type: ident},
		}},
		&parser.FuncParam{Name: ident, Type: ident},
		&parser.TypedFuncType{FuncPos: 1, LParen: 5, RParen: 8,
			Params: []*parser.FuncParam{{Name: ident, Type: ident}}},
		&parser.TypeStmt{TypePos: 1, Name: ident, Type: ident},

		// Statements.
		&parser.BadStmt{From: 1, To: 2},
		&parser.EmptyStmt{Semicolon: 1},
		exprStmt,
		block,
		&parser.AssignStmt{LHS: []parser.Expr{ident}, RHS: []parser.Expr{ident},
			Token: token.Assign, TokenPos: 3},
		&parser.IncDecStmt{Expr: ident, Token: token.Inc, TokenPos: 3},
		&parser.ReturnStmt{ReturnPos: 1, Result: ident},
		&parser.ReturnStmt{ReturnPos: 1},
		&parser.BranchStmt{Token: token.Break, TokenPos: 1},
		&parser.BranchStmt{Token: token.Continue, TokenPos: 1, Label: ident},
		&parser.LabeledStmt{Label: ident, Colon: 2, Stmt: exprStmt},
		&parser.VarStmt{VarPos: 1, Names: []*parser.Ident{ident}, Type: ident,
			Values: []parser.Expr{ident}},
		&parser.ConstStmt{ConstPos: 1, Names: []*parser.Ident{ident},
			Values: []parser.Expr{ident}},
		&parser.IfStmt{IfPos: 1, Cond: ident, Body: block, Else: exprStmt},
		&parser.ForStmt{ForPos: 1, Cond: ident, Body: block},
		&parser.ForInStmt{ForPos: 1, Key: ident, Iterable: ident, Body: block},
		&parser.ForInStmt{ForPos: 1, Key: ident, Value: ident, Iterable: ident, Body: block},
		&parser.ForRangeStmt{ForPos: 1, Key: ident, Tok: token.Define, Iterable: ident, Body: block},
		&parser.ForRangeStmt{ForPos: 1, Key: ident, Value: ident, Tok: token.Assign,
			Iterable: ident, Body: block},
		&parser.ForRangeStmt{ForPos: 1, Tok: token.Define, Iterable: ident, Body: block},
		&parser.FuncDeclStmt{FuncPos: 1, Name: ident,
			Type: &parser.FuncType{FuncPos: 1, Params: list}, Body: block},
		&parser.MethodDeclStmt{FuncPos: 1, Recv: ident, RecvType: ident, Name: ident,
			Type: &parser.FuncType{FuncPos: 2, Params: list}, Body: block},
		&parser.SwitchStmt{SwitchPos: 1, Tag: ident, Body: block},
		&parser.CaseClause{CasePos: 1, List: []parser.Expr{ident}, Colon: 8,
			Body: []parser.Stmt{exprStmt}},
		&parser.SelectStmt{SelectPos: 1, Body: block},
		&parser.CommClause{CasePos: 1, Colon: 8, Body: []parser.Stmt{exprStmt}},
		&parser.SendStmt{Chan: ident, Arrow: 3, Value: ident},
		&parser.ImportStmt{ImportPos: 1, ModuleName: "fmt"},
		&parser.ImportStmt{ImportPos: 1, Alias: ident, ModuleName: "fmt"},
		&parser.ExportStmt{ExportPos: 1, Result: ident},
		&parser.DeferStmt{DeferPos: 1, Call: &parser.CallExpr{Func: ident, LParen: 7, RParen: 9}},
		&parser.VarGroupStmt{VarPos: 1, LParen: 5, RParen: 9, Stmts: []parser.Stmt{exprStmt}},
		&parser.ConstGroupStmt{ConstPos: 1, LParen: 5, RParen: 9, Stmts: []parser.Stmt{exprStmt}},
		&parser.EmbedStmt{Patterns: []string{"a.txt"}, Assign: &parser.AssignStmt{
			LHS: []parser.Expr{ident}, RHS: []parser.Expr{ident},
			Token: token.Assign, TokenPos: 3,
		}},
	}

	for _, node := range nodes {
		pos, end := node.Pos(), node.End()
		if end < pos {
			t.Errorf("%T: End=%d before Pos=%d", node, end, pos)
		}
		if got := node.String(); got == "" {
			t.Errorf("%T: String() is empty", node)
		}
	}
}

// TestIdentListNumFields covers the nil receiver, empty list and populated
// cases used by signature handling.
func TestIdentListNumFields(t *testing.T) {
	var nilList *parser.IdentList
	if got := nilList.NumFields(); got != 0 {
		t.Errorf("nil IdentList NumFields() = %d, want 0", got)
	}
	empty := &parser.IdentList{}
	if got := empty.NumFields(); got != 0 {
		t.Errorf("empty NumFields() = %d, want 0", got)
	}
	if empty.Pos() != parser.NoPos || empty.End() != parser.NoPos {
		t.Errorf("empty IdentList Pos/End = %d/%d, want NoPos", empty.Pos(), empty.End())
	}
	one := &parser.IdentList{List: []*parser.Ident{{Name: "a", NamePos: 3}}}
	if got := one.NumFields(); got != 1 {
		t.Errorf("NumFields() = %d, want 1", got)
	}
	if one.Pos() != 3 || one.End() != 4 {
		t.Errorf("Pos/End = %d/%d, want 3/4", one.Pos(), one.End())
	}
	bounded := &parser.IdentList{LParen: 1, RParen: 5, List: []*parser.Ident{{Name: "a", NamePos: 2}}}
	if bounded.Pos() != 1 || bounded.End() != 6 {
		t.Errorf("bounded IdentList Pos/End = %d/%d, want 1/6", bounded.Pos(), bounded.End())
	}
}
