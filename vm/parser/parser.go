package parser

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/malivvan/rumo/vm/token"
)

type bailout struct{}

var stmtStart = map[token.Token]bool{
	token.Break:    true,
	token.Continue: true,
	token.For:      true,
	token.Go:       true,
	token.Defer:    true,
	token.If:       true,
	token.Return:   true,
	token.Export:   true,
	token.Type:     true,
	token.Switch:   true,
	token.Select:   true,
	token.Goto:     true,
}

// Error represents a parser error.
type Error struct {
	Pos SourceFilePos
	Msg string
}

func (e Error) Error() string {
	if e.Pos.Filename != "" || e.Pos.IsValid() {
		return fmt.Sprintf("Parse Error: %s\n\tat %s", e.Msg, e.Pos)
	}
	return fmt.Sprintf("Parse Error: %s", e.Msg)
}

// ErrorList is a collection of parser errors.
type ErrorList []*Error

// Add adds a new parser error to the collection.
func (p *ErrorList) Add(pos SourceFilePos, msg string) {
	*p = append(*p, &Error{pos, msg})
}

// Len returns the number of elements in the collection.
func (p ErrorList) Len() int {
	return len(p)
}

func (p ErrorList) Swap(i, j int) {
	p[i], p[j] = p[j], p[i]
}

func (p ErrorList) Less(i, j int) bool {
	e := &p[i].Pos
	f := &p[j].Pos

	if e.Filename != f.Filename {
		return e.Filename < f.Filename
	}
	if e.Line != f.Line {
		return e.Line < f.Line
	}
	if e.Column != f.Column {
		return e.Column < f.Column
	}
	return p[i].Msg < p[j].Msg
}

// Sort sorts the collection.
func (p ErrorList) Sort() {
	sort.Sort(p)
}

func (p ErrorList) Error() string {
	switch len(p) {
	case 0:
		return "no errors"
	case 1:
		return p[0].Error()
	}
	return fmt.Sprintf("%s (and %d more errors)", p[0], len(p)-1)
}

// Err returns an error.
func (p ErrorList) Err() error {
	if len(p) == 0 {
		return nil
	}
	return p
}

// tokenInfo is one scanned-but-not-yet-consumed token, used by peekAt.
type tokenInfo struct {
	tok token.Token
	lit string
	pos Pos
}

// Parser parses the rumo source files. It's based on Go's parser
// implementation.
type Parser struct {
	file         *SourceFile
	errors       ErrorList
	scanner      *Scanner
	pos          Pos
	token        token.Token
	tokenLit     string
	exprLevel    int // < 0: in control clause, >= 0: in expression
	syncPos      Pos // last sync position
	syncCount    int // number of advance calls without progress
	trace        bool
	indent       int
	traceOut     io.Writer
	pendingEmbed []string // patterns from the most recent //embed directive

	// look-ahead buffer: tokens scanned by peekAt but not yet consumed.
	// peekIdx is the index of the next buffered token to consume.
	peekBuf []tokenInfo
	peekIdx int
}

// NewParser creates a Parser.
func NewParser(file *SourceFile, src []byte, trace io.Writer) *Parser {
	p := &Parser{
		file:     file,
		trace:    trace != nil,
		traceOut: trace,
	}
	p.scanner = NewScanner(p.file, src,
		func(pos SourceFilePos, msg string) {
			p.errors.Add(pos, msg)
		}, ScanComments)
	p.next()
	return p
}

// ParseFile parses the source and returns an AST file unit.
func (p *Parser) ParseFile() (file *File, err error) {
	defer func() {
		if e := recover(); e != nil {
			if _, ok := e.(bailout); !ok {
				panic(e)
			}
		}

		p.errors.Sort()
		err = p.errors.Err()
	}()

	if p.trace {
		defer untracep(tracep(p, "File"))
	}

	if p.errors.Len() > 0 {
		return nil, p.errors.Err()
	}

	stmts := p.parseStmtList()
	if p.errors.Len() > 0 {
		return nil, p.errors.Err()
	}

	file = &File{
		InputFile: p.file,
		Stmts:     stmts,
	}
	return
}

func (p *Parser) parseExpr() Expr {
	if p.trace {
		defer untracep(tracep(p, "Expression"))
	}

	expr := p.parseBinaryExpr(token.LowestPrec + 1)

	// ternary conditional expression
	if p.token == token.Question {
		return p.parseCondExpr(expr)
	}
	return expr
}

func (p *Parser) parseBinaryExpr(prec1 int) Expr {
	if p.trace {
		defer untracep(tracep(p, "BinaryExpression"))
	}

	x := p.parseUnaryExpr()

	for {
		op, prec := p.token, p.token.Precedence()
		if prec < prec1 {
			return x
		}

		pos := p.expect(op)

		y := p.parseBinaryExpr(prec + 1)

		x = &BinaryExpr{
			LHS:      x,
			RHS:      y,
			Token:    op,
			TokenPos: pos,
		}
	}
}

func (p *Parser) parseCondExpr(cond Expr) Expr {
	questionPos := p.expect(token.Question)
	trueExpr := p.parseExpr()
	colonPos := p.expect(token.Colon)
	falseExpr := p.parseExpr()

	return &CondExpr{
		Cond:        cond,
		True:        trueExpr,
		False:       falseExpr,
		QuestionPos: questionPos,
		ColonPos:    colonPos,
	}
}

func (p *Parser) parseUnaryExpr() Expr {
	if p.trace {
		defer untracep(tracep(p, "UnaryExpression"))
	}

	switch p.token {
	case token.Add, token.Sub, token.Not, token.Xor, token.Arrow:
		pos, op := p.pos, p.token
		p.next()
		x := p.parseUnaryExpr()
		return &UnaryExpr{
			Token:    op,
			TokenPos: pos,
			Expr:     x,
		}
	}
	return p.parsePrimaryExpr()
}

func (p *Parser) parsePrimaryExpr() Expr {
	if p.trace {
		defer untracep(tracep(p, "PrimaryExpression"))
	}

	x := p.parseOperand()

L:
	for {
		switch p.token {
		case token.Period:
			p.next()

			switch p.token {
			case token.Ident:
				x = p.parseSelector(x)
			default:
				pos := p.pos
				p.errorExpected(pos, "selector")
				p.advance(stmtStart)
				return &BadExpr{From: pos, To: p.pos}
			}
		case token.LBrack:
			x = p.parseIndexOrSlice(x)
		case token.LParen:
			x = p.parseCall(x)
		default:
			break L
		}
	}
	return x
}

func (p *Parser) parseCall(x Expr) *CallExpr {
	if p.trace {
		defer untracep(tracep(p, "Call"))
	}

	lparen := p.expect(token.LParen)
	p.exprLevel++

	var list []Expr
	var ellipsis Pos
	for p.token != token.RParen && p.token != token.EOF && !ellipsis.IsValid() {
		list = append(list, p.parseExpr())
		if p.token == token.Ellipsis {
			ellipsis = p.pos
			p.next()
		}
		if !p.expectComma(token.RParen, "call argument") {
			break
		}
	}

	p.exprLevel--
	rparen := p.expect(token.RParen)
	return &CallExpr{
		Func:     x,
		LParen:   lparen,
		RParen:   rparen,
		Ellipsis: ellipsis,
		Args:     list,
	}
}

func (p *Parser) expectComma(closing token.Token, want string) bool {
	if p.token == token.Comma {
		p.next()

		// A trailing comma before the closing token is allowed.
		if p.token == closing {
			return false
		}
		return true
	}

	if p.token == token.Semicolon && p.tokenLit == "\n" {
		p.next()
	}
	return false
}

func (p *Parser) parseIndexOrSlice(x Expr) Expr {
	if p.trace {
		defer untracep(tracep(p, "IndexOrSlice"))
	}

	lbrack := p.expect(token.LBrack)
	p.exprLevel++

	var index [2]Expr
	if p.token != token.Colon {
		index[0] = p.parseExpr()
	}
	numColons := 0
	if p.token == token.Colon {
		numColons++
		p.next()

		if p.token != token.RBrack && p.token != token.EOF && p.token != token.Colon {
			index[1] = p.parseExpr()
		}
	}
	var maxExpr Expr
	if p.token == token.Colon {
		numColons++
		p.next()
		if p.token != token.RBrack && p.token != token.EOF {
			maxExpr = p.parseExpr()
		}
	}

	p.exprLevel--
	rbrack := p.expect(token.RBrack)

	if numColons > 0 {
		// slice expression
		return &SliceExpr{
			Expr:   x,
			LBrack: lbrack,
			RBrack: rbrack,
			Low:    index[0],
			High:   index[1],
			Max:    maxExpr,
		}
	}
	return &IndexExpr{
		Expr:   x,
		LBrack: lbrack,
		RBrack: rbrack,
		Index:  index[0],
	}
}

func (p *Parser) parseSelector(x Expr) Expr {
	if p.trace {
		defer untracep(tracep(p, "Selector"))
	}

	sel := p.parseIdent()
	return &SelectorExpr{Expr: x, Sel: &StringLit{
		Value:    sel.Name,
		ValuePos: sel.NamePos,
		Literal:  sel.Name,
	}}
}

func (p *Parser) parseOperand() Expr {
	if p.trace {
		defer untracep(tracep(p, "Operand"))
	}

	switch p.token {
	case token.Ident:
		// `map[K]V{...}` is a typed map literal; `map` alone stays the
		// builtin identifier.
		if p.tokenLit == "map" && p.peekAt(0).tok == token.LBrack && p.exprLevel >= 0 {
			return p.parseTypedMapLit()
		}
		ident := p.parseIdent()
		// `TypeName{...}` is a struct literal, but only inside an expression:
		// in a control-clause header a '{' opens the block instead.
		if p.token == token.LBrace && p.exprLevel >= 0 {
			return p.parseStructLit(ident)
		}
		return ident
	case token.Int:
		v, err := strconv.ParseInt(p.tokenLit, 0, 64)
		if err != nil {
			p.error(p.pos, fmt.Sprintf("invalid integer literal %q: %v", p.tokenLit, err))
		}
		x := &IntLit{
			Value:    v,
			ValuePos: p.pos,
			Literal:  p.tokenLit,
		}
		p.next()
		return x
	case token.Float:
		v, err := strconv.ParseFloat(p.tokenLit, 64)
		if err != nil {
			p.error(p.pos, fmt.Sprintf("invalid float literal %q: %v", p.tokenLit, err))
		}
		x := &FloatLit{
			Value:    v,
			ValuePos: p.pos,
			Literal:  p.tokenLit,
		}
		p.next()
		return x
	case token.Char:
		return p.parseCharLit()
	case token.String:
		v, err := strconv.Unquote(p.tokenLit)
		if err != nil {
			p.error(p.pos, fmt.Sprintf("invalid string literal: %v", err))
		}
		x := &StringLit{
			Value:    v,
			ValuePos: p.pos,
			Literal:  p.tokenLit,
		}
		p.next()
		return x
	case token.True:
		x := &BoolLit{
			Value:    true,
			ValuePos: p.pos,
			Literal:  p.tokenLit,
		}
		p.next()
		return x
	case token.False:
		x := &BoolLit{
			Value:    false,
			ValuePos: p.pos,
			Literal:  p.tokenLit,
		}
		p.next()
		return x
	case token.Undefined:
		x := &UndefinedLit{TokenPos: p.pos}
		p.next()
		return x
	case token.Import:
		return p.parseImportExpr()
	case token.Go:
		return p.parseGoExpr()
	case token.LParen:
		lparen := p.pos
		p.next()
		p.exprLevel++
		x := p.parseExpr()
		p.exprLevel--
		rparen := p.expect(token.RParen)
		return &ParenExpr{
			LParen: lparen,
			Expr:   x,
			RParen: rparen,
		}
	case token.LBrack: // array literal, or a typed `[]T{...}` literal
		if p.typedArrayLitAhead() {
			return p.parseTypedArrayLit()
		}
		return p.parseArrayLit()
	case token.LBrace: // map literal
		return p.parseMapLit()
	case token.Func: // function literal
		return p.parseFuncLit()
	case token.Error: // error expression
		return p.parseErrorExpr()
	}

	pos := p.pos
	p.errorExpected(pos, "operand")
	p.advance(stmtStart)
	return &BadExpr{From: pos, To: p.pos}
}

// parseImportStmt parses a Go-style import declaration. Grouped imports are
// not supported because `import ( "x" )` is the pre-existing expression form.
func (p *Parser) parseImportStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "ImportStmt"))
	}

	pos := p.expect(token.Import)

	var alias *Ident
	if p.token == token.Ident {
		alias = p.parseIdent()
	}

	if p.token != token.String {
		p.errorExpected(p.pos, "module name")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
	moduleName, err := strconv.Unquote(p.tokenLit)
	if err != nil {
		p.error(p.pos, fmt.Sprintf("invalid module name: %v", err))
	}
	p.next()
	p.expectSemi()

	return &ImportStmt{
		ImportPos:  pos,
		Alias:      alias,
		ModuleName: moduleName,
	}
}

func (p *Parser) parseImportExpr() Expr {
	pos := p.pos
	p.next()
	p.expect(token.LParen)
	if p.token != token.String {
		p.errorExpected(p.pos, "module name")
		p.advance(stmtStart)
		return &BadExpr{From: pos, To: p.pos}
	}

	// module name
	moduleName, _ := strconv.Unquote(p.tokenLit)
	expr := &ImportExpr{
		ModuleName: moduleName,
		Token:      token.Import,
		TokenPos:   pos,
	}

	p.next()
	p.expect(token.RParen)
	return expr
}

func (p *Parser) parseGoExpr() Expr {
	if p.trace {
		defer untracep(tracep(p, "GoExpr"))
	}

	pos := p.expect(token.Go)

	// Parse the callee expression (must result in a call)
	x := p.parsePrimaryExpr()
	callExpr, ok := x.(*CallExpr)
	if !ok {
		p.error(pos, "expression in go must be a function call")
		p.advance(stmtStart)
		return &BadExpr{From: pos, To: p.pos}
	}
	return &GoExpr{GoPos: pos, Call: callExpr}
}

func (p *Parser) parseCharLit() Expr {
	if n := len(p.tokenLit); n >= 3 {
		code, _, _, err := strconv.UnquoteChar(p.tokenLit[1:n-1], '\'')
		if err == nil {
			x := &CharLit{
				Value:    code,
				ValuePos: p.pos,
				Literal:  p.tokenLit,
			}
			p.next()
			return x
		}
	}

	pos := p.pos
	p.error(pos, "illegal char literal")
	p.next()
	return &BadExpr{
		From: pos,
		To:   p.pos,
	}
}

func (p *Parser) parseFuncLit() Expr {
	if p.trace {
		defer untracep(tracep(p, "FuncLit"))
	}

	funcPos := p.expect(token.Func)

	var typ *FuncType
	var typed *TypedFuncType
	if p.typedFuncAhead() {
		typed = p.parseTypedFuncSignature(funcPos)
		typ = funcTypeFromTyped(typed)
	} else {
		typ = &FuncType{FuncPos: funcPos, Params: p.parseIdentList()}
	}

	p.exprLevel++
	body := p.parseBody()
	p.exprLevel--
	return &FuncLit{
		Type:  typ,
		Typed: typed,
		Body:  body,
	}
}

func (p *Parser) parseArrayLit() Expr {
	if p.trace {
		defer untracep(tracep(p, "ArrayLit"))
	}

	lbrack := p.expect(token.LBrack)
	p.exprLevel++

	var elements []Expr
	for p.token != token.RBrack && p.token != token.EOF {
		elements = append(elements, p.parseExpr())

		if !p.expectComma(token.RBrack, "array element") {
			break
		}
	}

	p.exprLevel--
	rbrack := p.expect(token.RBrack)
	return &ArrayLit{
		Elements: elements,
		LBrack:   lbrack,
		RBrack:   rbrack,
	}
}

// typedArrayLitAhead reports whether the current `[` starts a typed array
// literal (`[]int{...}`). A bare `[]` followed by anything other than a type
// is the empty array literal.
func (p *Parser) typedArrayLitAhead() bool {
	if p.token != token.LBrack || p.peekAt(0).tok != token.RBrack || p.exprLevel < 0 {
		return false
	}
	switch p.peekAt(1).tok {
	case token.Ident, token.LBrack, token.Func:
		return true
	}
	return false
}

// parseTypedArrayLit parses `[]T{elem, ...}` (the `[` is the current token).
func (p *Parser) parseTypedArrayLit() Expr {
	if p.trace {
		defer untracep(tracep(p, "TypedArrayLit"))
	}

	typ := p.parseArrayType()
	prevLevel := p.exprLevel
	p.exprLevel++

	p.expect(token.LBrace)
	var elements []Expr
	for p.token != token.RBrace && p.token != token.EOF {
		elements = append(elements, p.parseExpr())

		if !p.expectComma(token.RBrace, "array element") {
			break
		}
	}
	rbrace := p.expect(token.RBrace)
	p.exprLevel = prevLevel

	return &ArrayLit{
		Type:     typ,
		Elements: elements,
		LBrack:   typ.Pos(),
		RBrack:   rbrace,
	}
}

// parseTypedMapLit parses `map[K]V{elem, ...}` (the `map` identifier is the
// current token). The type prefix has already been validated by the caller's
// lookahead; the element list is the ordinary map literal grammar.
func (p *Parser) parseTypedMapLit() Expr {
	if p.trace {
		defer untracep(tracep(p, "TypedMapLit"))
	}

	typ := p.parseMapType()
	lit := p.parseMapLit()
	lit.Type = typ
	lit.MapPos = typ.Pos()
	return lit
}

func (p *Parser) parseErrorExpr() Expr {
	pos := p.pos

	p.next()
	lparen := p.expect(token.LParen)
	value := p.parseExpr()
	rparen := p.expect(token.RParen)
	return &ErrorExpr{
		ErrorPos: pos,
		Expr:     value,
		LParen:   lparen,
		RParen:   rparen,
	}
}

func (p *Parser) parseBody() *BlockStmt {
	if p.trace {
		defer untracep(tracep(p, "Body"))
	}

	lbrace := p.expect(token.LBrace)
	list := p.parseStmtList()
	rbrace := p.expect(token.RBrace)
	return &BlockStmt{
		LBrace: lbrace,
		RBrace: rbrace,
		Stmts:  list,
	}
}

func (p *Parser) parseStmtList() (list []Stmt) {
	if p.trace {
		defer untracep(tracep(p, "StatementList"))
	}

	for p.token != token.RBrace && p.token != token.EOF {
		list = append(list, p.parseStmt())
	}
	return
}

func (p *Parser) parseIdent() *Ident {
	pos := p.pos
	name := "_"

	if p.token == token.Ident {
		name = p.tokenLit
		p.next()
	} else {
		p.expect(token.Ident)
	}
	return &Ident{
		NamePos: pos,
		Name:    name,
	}
}

func (p *Parser) parseIdentList() *IdentList {
	if p.trace {
		defer untracep(tracep(p, "IdentList"))
	}

	var params []*Ident
	lparen := p.expect(token.LParen)
	isVarArgs := false
	if p.token != token.RParen {
		if p.token == token.Ellipsis {
			isVarArgs = true
			p.next()
		}

		params = append(params, p.parseIdent())
		for !isVarArgs && p.token == token.Comma {
			p.next()
			if p.token == token.Ellipsis {
				isVarArgs = true
				p.next()
			}
			params = append(params, p.parseIdent())
		}
	}

	rparen := p.expect(token.RParen)
	return &IdentList{
		LParen:  lparen,
		RParen:  rparen,
		VarArgs: isVarArgs,
		List:    params,
	}
}

func (p *Parser) parseStmt() (stmt Stmt) {
	if p.trace {
		defer untracep(tracep(p, "Statement"))
	}

	switch p.token {
	case // simple statements
		token.Error, token.Ident, token.Int,
		token.Float, token.Char, token.String, token.True, token.False,
		token.Undefined, token.Go, token.LParen, token.LBrace,
		token.LBrack, token.Add, token.Sub, token.Mul, token.And, token.Xor,
		token.Not, token.Arrow:
		s := p.parseSimpleStmt(false)
		if _, isLabel := s.(*LabeledStmt); isLabel {
			// labeled statement already consumed its own terminator
			return s
		}
		p.expectSemi()
		return s
	case token.Import:
		// `import "name"` / `import alias "name"` bind the module to a
		// variable; `import("name")` remains an expression.
		if tok := p.peekAt(0).tok; tok == token.String || tok == token.Ident {
			return p.parseImportStmt()
		}
		s := p.parseSimpleStmt(false)
		p.expectSemi()
		return s
	case token.Func:
		// `func (r T) Name(...) { ... }` is a method declaration;
		// `func NAME(params) { ... }` is a named declaration; everything
		// else (`func(params) { ... }`) is an expression.
		if p.methodDeclAhead() {
			return p.parseMethodDecl()
		}
		if p.peekAt(0).tok == token.Ident {
			return p.parseFuncDecl()
		}
		s := p.parseSimpleStmt(false)
		p.expectSemi()
		return s
	case token.Return:
		return p.parseReturnStmt()
	case token.Defer:
		return p.parseDeferStmt()
	case token.Export:
		return p.parseExportStmt()
	case token.If:
		return p.parseIfStmt()
	case token.For:
		return p.parseForStmt()
	case token.Switch:
		return p.parseSwitchStmt()
	case token.Select:
		return p.parseSelectStmt()
	case token.Break, token.Continue, token.Fallthrough, token.Goto:
		return p.parseBranchStmt(p.token)
	case token.Type:
		return p.parseTypeStmt()
	case token.Var:
		return p.parseVarStmt()
	case token.Const:
		return p.parseConstStmt()
	case token.Semicolon:
		s := &EmptyStmt{Semicolon: p.pos, Implicit: p.tokenLit == "\n"}
		p.next()
		return s
	case token.RBrace:
		// semicolon may be omitted before a closing "}"
		return &EmptyStmt{Semicolon: p.pos, Implicit: true}
	case token.EOF:
		// allow a labeled statement to terminate the file with no body
		return &EmptyStmt{Semicolon: p.pos, Implicit: true}
	default:
		pos := p.pos
		p.errorExpected(pos, "statement")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
}

// parseFuncDecl parses a named function declaration:
//
//	func add(a, b) { return a + b }
//
// The parser only reaches here after seeing `func` followed by an identifier
// (see parseStmt); the anonymous `func(params) { ... }` expression form is
// still parsed by parseFuncLit.
func (p *Parser) parseFuncDecl() Stmt {
	if p.trace {
		defer untracep(tracep(p, "FuncDeclStmt"))
	}

	pos := p.expect(token.Func)
	name := p.parseIdent()

	var typ *FuncType
	var typed *TypedFuncType
	if p.typedFuncAhead() {
		typed = p.parseTypedFuncSignature(pos)
		typ = funcTypeFromTyped(typed)
	} else {
		typ = &FuncType{FuncPos: pos, Params: p.parseIdentList()}
	}

	prevLevel := p.exprLevel
	p.exprLevel = 0
	body := p.parseBody()
	p.exprLevel = prevLevel
	p.expectSemi()

	return &FuncDeclStmt{
		FuncPos: pos,
		Name:    name,
		Type:    typ,
		Typed:   typed,
		Body:    body,
	}
}

// tryParseForRange recognises the Go-style range clause forms:
//
//	for range xs
//	for k := range xs
//	for k, v := range xs
//	for k = range xs
//	for k, v = range xs
//
// It returns nil when the header is not a range clause. The bare `range`
// builtin call `range(...)` stays an ordinary expression because the clause
// requires the identifier not to be followed by '('.
func (p *Parser) tryParseForRange(pos Pos) *ForRangeStmt {
	if p.token != token.Ident {
		return nil
	}

	// for range xs { }
	if p.tokenLit == "range" {
		if p.peekAt(0).tok == token.LParen {
			return nil // range(...) call
		}
		p.next() // consume 'range'
		iterable := p.parseHeaderExpr()
		return &ForRangeStmt{ForPos: pos, Tok: token.Define, Iterable: iterable}
	}

	// for k := range xs { } / for k = range xs { }
	if n0 := p.peekAt(0); n0.tok == token.Define || n0.tok == token.Assign {
		n1 := p.peekAt(1)
		if n1.tok == token.Ident && n1.lit == "range" && p.peekAt(2).tok != token.LParen {
			key := p.parseIdent()
			tok := p.token
			p.next() // ':=' or '='
			p.next() // 'range'
			iterable := p.parseHeaderExpr()
			return &ForRangeStmt{
				ForPos:   pos,
				Key:      key,
				Tok:      tok,
				Iterable: iterable,
			}
		}
		return nil
	}

	// for k, v := range xs { } / for k, v = range xs { }
	if p.peekAt(0).tok == token.Comma {
		if p.peekAt(1).tok != token.Ident {
			return nil
		}
		if n2 := p.peekAt(2); n2.tok != token.Define && n2.tok != token.Assign {
			return nil
		}
		n3 := p.peekAt(3)
		if n3.tok != token.Ident || n3.lit != "range" {
			return nil
		}
		if p.peekAt(4).tok == token.LParen {
			return nil
		}
		key := p.parseIdent()
		p.expect(token.Comma)
		value := p.parseIdent()
		tok := p.token
		p.next() // ':=' or '='
		p.next() // 'range'
		iterable := p.parseHeaderExpr()
		return &ForRangeStmt{
			ForPos:   pos,
			Key:      key,
			Value:    value,
			Tok:      tok,
			Iterable: iterable,
		}
	}

	return nil
}

// parseHeaderExpr parses an expression in a control-clause position where a
// following '{' opens a block rather than a struct literal.
func (p *Parser) parseHeaderExpr() Expr {
	prev := p.exprLevel
	p.exprLevel = -1
	x := p.parseExpr()
	p.exprLevel = prev
	return x
}

// methodDeclAhead reports whether the tokens at the current `func` start a
// method declaration: `func ( recv Type ) Name (` where Type is an identifier
// or a selector.
func (p *Parser) methodDeclAhead() bool {
	if p.token != token.Func || p.peekAt(0).tok != token.LParen ||
		p.peekAt(1).tok != token.Ident {
		return false
	}
	if p.peekAt(2).tok == token.Period {
		return p.peekAt(3).tok == token.Ident &&
			p.peekAt(4).tok == token.RParen &&
			p.peekAt(5).tok == token.Ident &&
			p.peekAt(6).tok == token.LParen
	}
	return p.peekAt(2).tok == token.Ident &&
		p.peekAt(3).tok == token.RParen &&
		p.peekAt(4).tok == token.Ident &&
		p.peekAt(5).tok == token.LParen
}

// parseMethodDecl parses a method declaration (the `func` token is current).
func (p *Parser) parseMethodDecl() Stmt {
	if p.trace {
		defer untracep(tracep(p, "MethodDeclStmt"))
	}

	pos := p.expect(token.Func)
	p.expect(token.LParen)
	recv := p.parseIdent()
	recvType := p.parseTypeName()
	p.expect(token.RParen)
	name := p.parseIdent()

	var typ *FuncType
	var typed *TypedFuncType
	if p.typedFuncAhead() {
		typed = p.parseTypedFuncSignature(pos)
		typ = funcTypeFromTyped(typed)
	} else {
		typ = &FuncType{FuncPos: pos, Params: p.parseIdentList()}
	}

	prevLevel := p.exprLevel
	p.exprLevel = 0
	body := p.parseBody()
	p.exprLevel = prevLevel
	p.expectSemi()

	return &MethodDeclStmt{
		FuncPos:  pos,
		Recv:     recv,
		RecvType: recvType,
		Name:     name,
		Type:     typ,
		Typed:    typed,
		Body:     body,
	}
}

func (p *Parser) parseForStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "ForStmt"))
	}

	pos := p.expect(token.For)

	// for {}
	if p.token == token.LBrace {
		body := p.parseBlockStmt()
		p.expectSemi()

		return &ForStmt{
			ForPos: pos,
			Body:   body,
		}
	}

	// for k, v := range xs {} and friends.
	if r := p.tryParseForRange(pos); r != nil {
		r.Body = p.parseBlockStmt()
		p.expectSemi()
		return r
	}

	prevLevel := p.exprLevel
	if p.assignmentHeaderAhead() {
		p.exprLevel = 0
	} else {
		p.exprLevel = -1
	}

	var s1 Stmt
	if p.token != token.Semicolon { // skipping init
		s1 = p.parseSimpleStmt(true)
	}

	// Condition / post statements: a '{' opens the loop body.
	p.exprLevel = -1

	// for _ in seq {}            or
	// for value in seq {}        or
	// for key, value in seq {}
	if forInStmt, isForIn := s1.(*ForInStmt); isForIn {
		forInStmt.ForPos = pos
		p.exprLevel = prevLevel
		forInStmt.Body = p.parseBlockStmt()
		p.expectSemi()
		return forInStmt
	}

	// for init; cond; post {}
	var s2, s3 Stmt
	if p.token == token.Semicolon {
		p.next()
		if p.token != token.Semicolon {
			s2 = p.parseSimpleStmt(false) // cond
		}
		p.expect(token.Semicolon)
		if p.token != token.LBrace {
			s3 = p.parseSimpleStmt(false) // post
		}
	} else {
		// for cond {}
		s2 = s1
		s1 = nil
	}

	// body
	p.exprLevel = prevLevel
	body := p.parseBlockStmt()
	p.expectSemi()
	cond := p.makeExpr(s2, "condition expression")
	return &ForStmt{
		ForPos: pos,
		Init:   s1,
		Cond:   cond,
		Post:   s3,
		Body:   body,
	}
}

func (p *Parser) parseBranchStmt(tok token.Token) Stmt {
	if p.trace {
		defer untracep(tracep(p, "BranchStmt"))
	}

	pos := p.expect(tok)

	var label *Ident
	if p.token == token.Ident {
		label = p.parseIdent()
	} else if tok == token.Goto {
		p.errorExpected(p.pos, "label name")
	}
	p.expectSemi()
	return &BranchStmt{
		Token:    tok,
		TokenPos: pos,
		Label:    label,
	}
}

func (p *Parser) parseIfStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "IfStmt"))
	}

	pos := p.expect(token.If)
	init, cond := p.parseIfHeader()
	body := p.parseBlockStmt()

	var elseStmt Stmt
	if p.token == token.Else {
		p.next()

		switch p.token {
		case token.If:
			elseStmt = p.parseIfStmt()
		case token.LBrace:
			elseStmt = p.parseBlockStmt()
			p.expectSemi()
		default:
			p.errorExpected(p.pos, "if or {")
			elseStmt = &BadStmt{From: p.pos, To: p.pos}
		}
	} else {
		p.expectSemi()
	}
	return &IfStmt{
		IfPos: pos,
		Init:  init,
		Cond:  cond,
		Body:  body,
		Else:  elseStmt,
	}
}

func (p *Parser) parseSwitchStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "SwitchStmt"))
	}

	pos := p.expect(token.Switch)

	var init Stmt
	var tag Expr

	if p.token != token.LBrace {
		prevLevel := p.exprLevel
		if p.assignmentHeaderAhead() {
			p.exprLevel = 0
		} else {
			p.exprLevel = -1
		}

		var s1 Stmt
		if p.token != token.Semicolon {
			s1 = p.parseSimpleStmt(false)
		}
		p.exprLevel = -1
		if p.token == token.Semicolon {
			// init; tag
			p.next()
			init = s1
			if p.token != token.LBrace {
				s2 := p.parseSimpleStmt(false)
				tag = p.makeExpr(s2, "switch tag expression")
			}
		} else {
			// tag only
			tag = p.makeExpr(s1, "switch tag expression")
		}

		p.exprLevel = prevLevel
	}

	lbrace := p.expect(token.LBrace)
	var clauses []Stmt
	for p.token == token.Case || p.token == token.Default {
		clauses = append(clauses, p.parseCaseClause())
	}
	rbrace := p.expect(token.RBrace)
	p.expectSemi()

	return &SwitchStmt{
		SwitchPos: pos,
		Init:      init,
		Tag:       tag,
		Body: &BlockStmt{
			LBrace: lbrace,
			RBrace: rbrace,
			Stmts:  clauses,
		},
	}
}

func (p *Parser) parseCaseClause() *CaseClause {
	if p.trace {
		defer untracep(tracep(p, "CaseClause"))
	}

	casePos := p.pos
	var list []Expr
	if p.token == token.Case {
		p.next()
		list = p.parseExprList()
		if len(list) == 0 {
			// `case:` with no expressions would pop a non-existent value
			// in the switch compiler; reject it like Go does.
			p.errorExpected(p.pos, "case expression")
		}
	} else {
		// default
		p.expect(token.Default)
	}
	colonPos := p.expect(token.Colon)

	var body []Stmt
	for p.token != token.Case && p.token != token.Default &&
		p.token != token.RBrace && p.token != token.EOF {
		body = append(body, p.parseStmt())
	}

	return &CaseClause{
		CasePos: casePos,
		List:    list,
		Colon:   colonPos,
		Body:    body,
	}
}

func (p *Parser) parseSelectStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "SelectStmt"))
	}

	pos := p.expect(token.Select)
	lbrace := p.expect(token.LBrace)
	var clauses []Stmt
	for p.token == token.Case || p.token == token.Default {
		clauses = append(clauses, p.parseCommClause())
	}
	rbrace := p.expect(token.RBrace)
	p.expectSemi()

	return &SelectStmt{
		SelectPos: pos,
		Body: &BlockStmt{
			LBrace: lbrace,
			RBrace: rbrace,
			Stmts:  clauses,
		},
	}
}

func (p *Parser) parseCommClause() *CommClause {
	if p.trace {
		defer untracep(tracep(p, "CommClause"))
	}

	casePos := p.pos
	var comm Stmt
	if p.token == token.Case {
		p.next()
		// Parse the comm: `<-ch`, `ch <- v`, or an assignment whose RHS is
		// `<-ch`. parseSimpleStmt handles all these forms; semicolons aren't
		// expected before ':'.
		prevLevel := p.exprLevel
		p.exprLevel = -1
		comm = p.parseSimpleStmt(false)
		p.exprLevel = prevLevel
	} else {
		// default
		p.expect(token.Default)
	}
	colonPos := p.expect(token.Colon)

	var body []Stmt
	for p.token != token.Case && p.token != token.Default &&
		p.token != token.RBrace && p.token != token.EOF {
		body = append(body, p.parseStmt())
	}

	return &CommClause{
		CasePos: casePos,
		Comm:    comm,
		Colon:   colonPos,
		Body:    body,
	}
}

func (p *Parser) parseBlockStmt() *BlockStmt {
	if p.trace {
		defer untracep(tracep(p, "BlockStmt"))
	}

	lbrace := p.expect(token.LBrace)
	list := p.parseStmtList()
	rbrace := p.expect(token.RBrace)
	return &BlockStmt{
		LBrace: lbrace,
		RBrace: rbrace,
		Stmts:  list,
	}
}

func (p *Parser) parseIfHeader() (init Stmt, cond Expr) {
	if p.token == token.LBrace {
		p.error(p.pos, "missing condition in if statement")
		cond = &BadExpr{From: p.pos, To: p.pos}
		return
	}

	outer := p.exprLevel
	if p.assignmentHeaderAhead() {
		// The header starts with an init statement; allow struct literals in
		// its right-hand side (`if p := Point{x: 1}; p.x > 0 { ... }`).
		p.exprLevel = 0
	} else {
		p.exprLevel = -1
	}
	if p.token == token.Semicolon {
		p.error(p.pos, "missing init in if statement")
		return
	}
	init = p.parseSimpleStmt(false)

	// The condition itself must not consume a '{' as a struct literal.
	p.exprLevel = -1

	var condStmt Stmt
	switch p.token {
	case token.LBrace:
		condStmt = init
		init = nil
	case token.Semicolon:
		p.next()

		condStmt = p.parseSimpleStmt(false)
	default:
		p.error(p.pos, "missing condition in if statement")
	}

	if condStmt != nil {
		cond = p.makeExpr(condStmt, "boolean expression")
	}
	if cond == nil {
		cond = &BadExpr{From: p.pos, To: p.pos}
	}
	p.exprLevel = outer
	return
}

func (p *Parser) makeExpr(s Stmt, want string) Expr {
	if s == nil {
		return nil
	}

	if es, isExpr := s.(*ExprStmt); isExpr {
		return es.Expr
	}

	found := "simple statement"
	if _, isAss := s.(*AssignStmt); isAss {
		found = "assignment"
	}
	p.error(s.Pos(), fmt.Sprintf("expected %s, found %s", want, found))
	return &BadExpr{From: s.Pos(), To: p.safePos(s.End())}
}

func (p *Parser) parseReturnStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "ReturnStmt"))
	}

	pos := p.pos
	p.expect(token.Return)

	var x Expr
	if p.token != token.Semicolon && p.token != token.RBrace {
		x = p.parseExpr()
	}
	p.expectSemi()
	return &ReturnStmt{
		ReturnPos: pos,
		Result:    x,
	}
}

func (p *Parser) parseDeferStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "DeferStmt"))
	}

	pos := p.expect(token.Defer)

	x := p.parsePrimaryExpr()
	callExpr, ok := x.(*CallExpr)
	if !ok {
		p.error(pos, "expression in defer must be a function call")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
	p.expectSemi()
	return &DeferStmt{
		DeferPos: pos,
		Call:     callExpr,
	}
}

func (p *Parser) parseExportStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "ExportStmt"))
	}

	pos := p.pos
	p.expect(token.Export)
	x := p.parseExpr()
	p.expectSemi()
	return &ExportStmt{
		ExportPos: pos,
		Result:    x,
	}
}

func (p *Parser) parseSimpleStmt(forIn bool) Stmt {
	if p.trace {
		defer untracep(tracep(p, "SimpleStmt"))
	}

	// Consume any pending embed directive (it may be cleared below if
	// the statement is not a := definition).
	pendingEmbed := p.pendingEmbed
	p.pendingEmbed = nil

	x := p.parseExprList()

	// Channel send: `ch <- v` (a statement, not an expression).
	if len(x) == 1 && p.token == token.Arrow {
		pos := p.pos
		p.next()
		value := p.parseExpr()
		return &SendStmt{Chan: x[0], Arrow: pos, Value: value}
	}

	// Labeled statement: `Ident: stmt`
	if !forIn && len(x) == 1 && p.token == token.Colon {
		if ident, ok := x[0].(*Ident); ok {
			colonPos := p.pos
			p.next()
			stmt := p.parseStmt()
			return &LabeledStmt{
				Label: ident,
				Colon: colonPos,
				Stmt:  stmt,
			}
		}
	}

	switch p.token {
	case token.Assign, token.Define: // assignment statement
		pos, tok := p.pos, p.token
		p.next()
		y := p.parseExprList()
		stmt := &AssignStmt{
			LHS:      x,
			RHS:      y,
			Token:    tok,
			TokenPos: pos,
		}
		if tok == token.Define && pendingEmbed != nil {
			return &EmbedStmt{Patterns: pendingEmbed, Assign: stmt}
		}
		return stmt
	case token.In:
		if forIn {
			p.next()
			y := p.parseExpr()

			var key, value *Ident
			var ok bool
			switch len(x) {
			case 1:
				key = &Ident{Name: "_", NamePos: x[0].Pos()}

				value, ok = x[0].(*Ident)
				if !ok {
					p.errorExpected(x[0].Pos(), "identifier")
					value = &Ident{Name: "_", NamePos: x[0].Pos()}
				}
			case 2:
				key, ok = x[0].(*Ident)
				if !ok {
					p.errorExpected(x[0].Pos(), "identifier")
					key = &Ident{Name: "_", NamePos: x[0].Pos()}
				}
				value, ok = x[1].(*Ident)
				if !ok {
					p.errorExpected(x[1].Pos(), "identifier")
					value = &Ident{Name: "_", NamePos: x[1].Pos()}
				}
			}
			return &ForInStmt{
				Key:      key,
				Value:    value,
				Iterable: y,
			}
		}
	}

	if len(x) > 1 {
		p.errorExpected(x[0].Pos(), "1 expression")
		// continue with first expression
	}

	switch p.token {
	case token.Define,
		token.AddAssign, token.SubAssign, token.MulAssign, token.QuoAssign,
		token.RemAssign, token.AndAssign, token.OrAssign, token.XorAssign,
		token.ShlAssign, token.ShrAssign, token.AndNotAssign:
		pos, tok := p.pos, p.token
		p.next()
		y := p.parseExpr()
		return &AssignStmt{
			LHS:      []Expr{x[0]},
			RHS:      []Expr{y},
			Token:    tok,
			TokenPos: pos,
		}
	case token.Inc, token.Dec:
		// increment or decrement statement
		s := &IncDecStmt{Expr: x[0], Token: p.token, TokenPos: p.pos}
		p.next()
		return s
	}
	return &ExprStmt{Expr: x[0]}
}

func (p *Parser) parseExprList() (list []Expr) {
	if p.trace {
		defer untracep(tracep(p, "ExpressionList"))
	}

	list = append(list, p.parseExpr())
	for p.token == token.Comma {
		p.next()
		list = append(list, p.parseExpr())
	}
	return
}

func (p *Parser) parseMapElementLit() *MapElementLit {
	if p.trace {
		defer untracep(tracep(p, "MapElementLit"))
	}

	pos := p.pos
	name := ""
	var keyExpr Expr
	switch p.token {
	case token.Ident:
		name = p.tokenLit
		p.next()
	case token.String:
		v, err := strconv.Unquote(p.tokenLit)
		if err != nil {
			p.error(pos, fmt.Sprintf("invalid map key string: %v", err))
		}
		name = v
		p.next()
	default:
		keyExpr = p.parseExpr()
		if keyExpr != nil {
			name = keyExpr.String()
		}
	}
	colonPos := p.expect(token.Colon)
	valueExpr := p.parseExpr()
	return &MapElementLit{
		Key:      name,
		KeyExpr:  keyExpr,
		KeyPos:   pos,
		ColonPos: colonPos,
		Value:    valueExpr,
	}
}

func (p *Parser) parseMapLit() *MapLit {
	if p.trace {
		defer untracep(tracep(p, "MapLit"))
	}

	lbrace := p.expect(token.LBrace)
	p.exprLevel++

	var elements []*MapElementLit
	for p.token != token.RBrace && p.token != token.EOF {
		elements = append(elements, p.parseMapElementLit())

		if !p.expectComma(token.RBrace, "map element") {
			break
		}
	}

	p.exprLevel--
	rbrace := p.expect(token.RBrace)
	return &MapLit{
		LBrace:   lbrace,
		RBrace:   rbrace,
		Elements: elements,
	}
}

// parseStructLit parses the `{ key: value, ... }` tail of a struct literal.
// The type-name identifier has already been consumed. Elements reuse
// MapElementLit; the compiler rejects computed keys.
func (p *Parser) parseStructLit(typeName *Ident) Expr {
	if p.trace {
		defer untracep(tracep(p, "StructLit"))
	}

	lbrace := p.expect(token.LBrace)
	p.exprLevel++

	var elements []*MapElementLit
	positional := false
	for p.token != token.RBrace && p.token != token.EOF {
		keyed := p.structElementKeyed()
		if len(elements) == 0 {
			positional = !keyed
		} else if keyed == positional {
			p.error(p.pos, "cannot mix keyed and positional struct literal elements")
		}

		if positional {
			value := p.parseExpr()
			elements = append(elements, &MapElementLit{
				KeyPos: value.Pos(),
				Value:  value,
			})
		} else {
			elements = append(elements, p.parseMapElementLit())
		}

		if !p.expectComma(token.RBrace, "struct field") {
			break
		}
	}

	p.exprLevel--
	rbrace := p.expect(token.RBrace)
	return &StructLit{
		TypeName:   typeName,
		LBrace:     lbrace,
		RBrace:     rbrace,
		Elements:   elements,
		Positional: positional,
	}
}

// structElementKeyed reports whether the current struct-literal element is
// keyed (`name: value` or a computed `(expr): value` key) rather than a
// positional value. Computed keys are recognised only in the parenthesised
// form so the compiler can report them precisely; a ternary value is not
// mistaken for a key.
func (p *Parser) structElementKeyed() bool {
	switch p.token {
	case token.Ident, token.String:
		return p.peekAt(0).tok == token.Colon
	case token.LParen:
		depth := 1
		for i := 0; ; i++ {
			switch p.peekAt(i).tok {
			case token.LParen:
				depth++
			case token.RParen:
				depth--
				if depth == 0 {
					return p.peekAt(i+1).tok == token.Colon
				}
			case token.Comma, token.RBrace, token.EOF:
				return false
			}
		}
	}
	return false
}

// assignmentHeaderAhead reports whether the tokens starting at the current
// identifier form an assignment/short-declaration list (`a := ...`,
// `a, b = ...`) rather than an expression. In a control-clause header that
// pattern can only be an init statement, so the parser may allow composite
// and struct literals in its right-hand side while still treating a bare `{`
// in the condition as the block opener.
func (p *Parser) assignmentHeaderAhead() bool {
	if p.token != token.Ident {
		return false
	}
	off := 0 // peek offset of the token after the current identifier
	for {
		switch p.peekAt(off).tok {
		case token.Define, token.Assign:
			return true
		case token.Comma:
			off++
			if p.peekAt(off).tok != token.Ident {
				return false
			}
			off++
		default:
			return false
		}
	}
}

func (p *Parser) expect(token token.Token) Pos {
	pos := p.pos

	if p.token != token {
		p.errorExpected(pos, "'"+token.String()+"'")
	}
	p.next()
	return pos
}

func (p *Parser) expectSemi() {
	switch p.token {
	case token.RParen, token.RBrace:
		// semicolon is optional before a closing ')' or '}'
	case token.Comma:
		// permit a ',' instead of a ';' but complain
		p.errorExpected(p.pos, "';'")
		fallthrough
	case token.Semicolon:
		p.next()
	default:
		p.errorExpected(p.pos, "';'")
		p.advance(stmtStart)
	}
}

func (p *Parser) advance(to map[token.Token]bool) {
	for ; p.token != token.EOF; p.next() {
		if to[p.token] {
			if p.pos == p.syncPos && p.syncCount < 10 {
				p.syncCount++
				return
			}
			if p.pos > p.syncPos {
				p.syncPos = p.pos
				p.syncCount = 0
				return
			}
		}
	}
}

func (p *Parser) error(pos Pos, msg string) {
	filePos := p.file.Position(pos)

	n := len(p.errors)
	if n > 0 && p.errors[n-1].Pos.Line == filePos.Line {
		// discard errors reported on the same line
		return
	}
	if n > 10 {
		// too many errors; terminate early
		panic(bailout{})
	}
	p.errors.Add(filePos, msg)
}

func (p *Parser) errorExpected(pos Pos, msg string) {
	msg = "expected " + msg
	if pos == p.pos {
		// error happened at the current position: provide more specific
		switch {
		case p.token == token.Semicolon && p.tokenLit == "\n":
			msg += ", found newline"
		case p.token.IsLiteral():
			msg += ", found " + p.tokenLit
		default:
			msg += ", found '" + p.token.String() + "'"
		}
	}
	p.error(pos, msg)
}

func (p *Parser) next() {
	if p.trace && p.pos.IsValid() {
		s := p.token.String()
		switch {
		case p.token.IsLiteral():
			p.printTrace(s, p.tokenLit)
		case p.token.IsOperator(), p.token.IsKeyword():
			p.printTrace(`"` + s + `"`)
		default:
			p.printTrace(s)
		}
	}
	if p.peekIdx < len(p.peekBuf) {
		info := p.peekBuf[p.peekIdx]
		p.peekIdx++
		if p.peekIdx == len(p.peekBuf) {
			// Drop the consumed buffer so peekAt starts from scratch.
			p.peekBuf = p.peekBuf[:0]
			p.peekIdx = 0
		}
		p.token, p.tokenLit, p.pos = info.tok, info.lit, info.pos
		return
	}
	p.token, p.tokenLit, p.pos = p.scanRaw()
}

// scanRaw returns the next non-comment token, recording //embed directives.
func (p *Parser) scanRaw() (token.Token, string, Pos) {
	for {
		tok, lit, pos := p.scanner.Scan()
		if tok != token.Comment {
			return tok, lit, pos
		}
		// Capture //embed directives; discard all other comments.
		if strings.HasPrefix(lit, "//embed ") {
			p.pendingEmbed = strings.Fields(lit[len("//embed "):])
		}
	}
}

// peekAt returns the look-ahead token n positions after the current token
// (peekAt(0) is the token that next() would install). It never consumes the
// current token, so callers can branch on what follows before committing to a
// parse path.
func (p *Parser) peekAt(n int) tokenInfo {
	for len(p.peekBuf)-p.peekIdx <= n {
		tok, lit, pos := p.scanRaw()
		p.peekBuf = append(p.peekBuf, tokenInfo{tok: tok, lit: lit, pos: pos})
	}
	return p.peekBuf[p.peekIdx+n]
}

func (p *Parser) printTrace(a ...interface{}) {
	const (
		dots = ". . . . . . . . . . . . . . . . . . . . . . . . . . . . . . . "
		n    = len(dots)
	)

	filePos := p.file.Position(p.pos)
	_, _ = fmt.Fprintf(p.traceOut, "%5d: %5d:%3d: ", p.pos, filePos.Line,
		filePos.Column)
	i := 2 * p.indent
	for i > n {
		_, _ = fmt.Fprint(p.traceOut, dots)
		i -= n
	}
	_, _ = fmt.Fprint(p.traceOut, dots[0:i])
	_, _ = fmt.Fprintln(p.traceOut, a...)
}

func (p *Parser) safePos(pos Pos) Pos {
	fileBase := p.file.Base
	fileSize := p.file.Size

	if int(pos) < fileBase || int(pos) > fileBase+fileSize {
		return Pos(fileBase + fileSize)
	}
	return pos
}

func tracep(p *Parser, msg string) *Parser {
	p.printTrace(msg, "(")
	p.indent++
	return p
}

func untracep(p *Parser) {
	p.indent--
	p.printTrace(")")
}

// parseVarStmt parses a var declaration:
//
//	var name
//	var name Type
//	var name = expr
//	var name Type = expr
//	var a, b Type = expr1, expr2
//	var ( ... )   // grouped declarations
func (p *Parser) parseVarStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "VarStmt"))
	}

	pos := p.expect(token.Var)

	// Grouped declarations: var ( ... ).
	if p.token == token.LParen {
		lparen := p.pos
		p.next()
		var stmts []Stmt
		for p.token != token.RParen && p.token != token.EOF {
			if p.token == token.Semicolon {
				p.next()
				continue
			}
			stmts = append(stmts, p.parseVarSpec(pos))
			p.expectSemi()
		}
		rparen := p.expect(token.RParen)
		p.expectSemi()
		return &VarGroupStmt{
			VarPos: pos,
			LParen: lparen,
			RParen: rparen,
			Stmts:  stmts,
		}
	}

	spec := p.parseVarSpec(pos)
	p.expectSemi()
	return spec
}

// parseVarSpec parses one declaration entry (without its terminator).
func (p *Parser) parseVarSpec(pos Pos) Stmt {
	if p.token != token.Ident {
		p.errorExpected(p.pos, "variable name")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
	names := []*Ident{p.parseIdent()}
	for p.token == token.Comma {
		p.next()
		names = append(names, p.parseIdent())
	}

	var typ Expr
	switch p.token {
	case token.Ident, token.Func, token.LBrack:
		typ = p.parseTypeExpr()
	}

	var values []Expr
	if p.token == token.Assign {
		p.next()
		values = p.parseExprList()
	}

	return &VarStmt{
		VarPos: pos,
		Names:  names,
		Type:   typ,
		Values: values,
	}
}

// parseConstStmt parses a const declaration:
//
//	const name = expr
//	const a, b = 1, 2
//	const ( ... )
func (p *Parser) parseConstStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "ConstStmt"))
	}

	pos := p.expect(token.Const)

	if p.token == token.LParen {
		lparen := p.pos
		p.next()
		var stmts []Stmt
		for p.token != token.RParen && p.token != token.EOF {
			if p.token == token.Semicolon {
				p.next()
				continue
			}
			stmts = append(stmts, p.parseConstSpec(pos))
			p.expectSemi()
		}
		rparen := p.expect(token.RParen)
		p.expectSemi()
		return &ConstGroupStmt{
			ConstPos: pos,
			LParen:   lparen,
			RParen:   rparen,
			Stmts:    stmts,
		}
	}

	spec := p.parseConstSpec(pos)
	p.expectSemi()
	return spec
}

// parseConstSpec parses one const declaration (without its terminator).
func (p *Parser) parseConstSpec(pos Pos) Stmt {
	if p.token != token.Ident {
		p.errorExpected(p.pos, "constant name")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
	names := []*Ident{p.parseIdent()}
	for p.token == token.Comma {
		p.next()
		names = append(names, p.parseIdent())
	}

	if p.token != token.Assign {
		p.errorExpected(p.pos, "'=' (const initializer is required)")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
	p.next()
	values := p.parseExprList()

	return &ConstStmt{
		ConstPos: pos,
		Names:    names,
		Values:   values,
	}
}

// parseTypeStmt parses a Go-style `type Name <underlying>` statement.
// The underlying may be one of:
//   - `struct { ... }`      -> *StructType
//   - `func(p1, p2, ...)`   -> *FuncType
//   - any identifier chain  -> alias / named value type (kept as-is)
func (p *Parser) parseTypeStmt() Stmt {
	if p.trace {
		defer untracep(tracep(p, "TypeStmt"))
	}

	pos := p.expect(token.Type)

	if p.token != token.Ident {
		p.errorExpected(p.pos, "type name")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}
	name := p.parseIdent()

	var underlying Expr
	switch p.token {
	case token.Struct:
		underlying = p.parseStructType()
	case token.Func:
		underlying = p.parseTypedFuncType()
	case token.Ident, token.LBrack:
		// Named/alias value type or a collection type. parseTypeExpr accepts a
		// qualified selector chain (`type MyInt int`, `type Time time.Time`),
		// `[]T` and `map[K]V`, but no calls - those are not type expressions.
		underlying = p.parseTypeExpr()
	default:
		p.errorExpected(p.pos, "type expression (struct, func, or identifier)")
		p.advance(stmtStart)
		return &BadStmt{From: pos, To: p.pos}
	}

	p.expectSemi()
	return &TypeStmt{
		TypePos: pos,
		Name:    name,
		Type:    underlying,
	}
}

// parseStructType parses a `struct { name Type; name1, name2 Type; ... }`
// type literal. Fields are Go-style: one or more names followed by a shared
// type expression. Declarations are separated by semicolons or newlines.
func (p *Parser) parseStructType() *StructType {
	if p.trace {
		defer untracep(tracep(p, "StructType"))
	}

	pos := p.expect(token.Struct)
	lbrace := p.expect(token.LBrace)

	var fields []*StructField
	seen := make(map[string]bool)
	for p.token != token.RBrace && p.token != token.EOF {
		if p.token == token.Semicolon {
			p.next()
			continue
		}
		if p.token != token.Ident {
			p.errorExpected(p.pos, "field name")
			p.advance(map[token.Token]bool{token.RBrace: true, token.Semicolon: true})
			continue
		}
		// One or more comma-separated names, then the shared type.
		var names []*Ident
		for {
			id := p.parseIdent()
			if seen[id.Name] {
				p.error(id.Pos(), "duplicate field name: "+id.Name)
			} else {
				seen[id.Name] = true
				names = append(names, id)
			}
			if p.token != token.Comma {
				break
			}
			p.next()
			if p.token != token.Ident {
				p.errorExpected(p.pos, "field name")
				break
			}
		}
		fieldType := p.parseTypeExpr()
		if _, bad := fieldType.(*BadExpr); bad {
			break
		}
		fields = append(fields, &StructField{Names: names, Type: fieldType})

		if p.token == token.Semicolon {
			p.next()
		} else if p.token != token.RBrace {
			p.errorExpected(p.pos, "';' or newline")
			break
		}
	}

	rbrace := p.expect(token.RBrace)
	return &StructType{
		StructPos: pos,
		LBrace:    lbrace,
		Fields:    fields,
		RBrace:    rbrace,
	}
}

// parseTypedFuncType parses a typed function signature:
//
//	func(a int, b int) int
//	func(string) bool
//	func(xs ...int) int
//	func()
func (p *Parser) parseTypedFuncType() *TypedFuncType {
	if p.trace {
		defer untracep(tracep(p, "TypedFuncType"))
	}
	pos := p.expect(token.Func)
	return p.parseTypedFuncSignature(pos)
}

// parseTypedFuncSignature parses `(params) [result]` after the `func` keyword
// has been consumed. It is shared by type statements, typed declarations and
// typed function literals.
func (p *Parser) parseTypedFuncSignature(funcPos Pos) *TypedFuncType {
	lparen := p.expect(token.LParen)

	var params []*FuncParam
	varArgs := false
	if p.token != token.RParen {
		params, varArgs = p.parseTypedParamList()
	}

	rparen := p.expect(token.RParen)

	// Optional single return type: an identifier chain, `[]T` or `map[K]V`.
	// A statement boundary or block opener means there is none.
	var result Expr
	if p.token == token.Ident || p.token == token.LBrack {
		result = p.parseTypeExpr()
	}

	return &TypedFuncType{
		FuncPos: funcPos,
		LParen:  lparen,
		Params:  params,
		VarArgs: varArgs,
		RParen:  rparen,
		Result:  result,
	}
}

// typedFuncAhead reports whether the parameter list starting at the current
// '(' is a typed signature: it contains an explicit annotation (name Type or
// name ...Type) or is followed by a result type. Bare identifier lists -
// including a lone `...name` vararg - stay untyped so existing syntax keeps
// its meaning.
func (p *Parser) typedFuncAhead() bool {
	if p.token != token.LParen {
		return false
	}
	depth := 1
	identInParam := false
	namedEllipsis := false
	typed := false

	for i := 0; ; i++ {
		info := p.peekAt(i)
		switch info.tok {
		case token.LParen:
			depth++
		case token.RParen:
			depth--
			if depth == 0 {
				next := p.peekAt(i + 1).tok
				return typed || next == token.Ident || next == token.LBrack
			}
		case token.Comma:
			if depth == 1 {
				identInParam = false
				namedEllipsis = false
			}
		case token.Ellipsis:
			if depth == 1 && identInParam {
				namedEllipsis = true
				typed = true
			}
		case token.Ident, token.Func:
			if depth == 1 && identInParam && !namedEllipsis {
				typed = true
			}
			if depth == 1 && info.tok == token.Ident {
				identInParam = true
			}
		}
	}
}

// funcTypeFromTyped derives the untyped parameter list used to compile the
// body of a typed function. Unnamed parameters get hidden names (`:argN`)
// that cannot collide with script identifiers.
func funcTypeFromTyped(sig *TypedFuncType) *FuncType {
	params := &IdentList{
		LParen:  sig.LParen,
		RParen:  sig.RParen,
		VarArgs: sig.VarArgs,
	}
	for i, param := range sig.Params {
		name := fmt.Sprintf(":arg%d", i)
		if param.Name != nil {
			name = param.Name.Name
		}
		params.List = append(params.List, &Ident{Name: name, NamePos: param.Pos()})
	}
	return &FuncType{FuncPos: sig.FuncPos, Params: params}
}

// parseTypedParamList parses a comma-separated list of typed function params.
// Grammar accepted (per entry):
//
//	name Type           - named parameter
//	a, b Type           - grouped names sharing a type
//	Type                - unnamed (positional-only) parameter
//	name ...Type        - named varargs (must be last)
//	...Type             - unnamed varargs (must be last)
//
// A comma-separated identifier list with no shared type is interpreted as
// unnamed positional types (`func(int, string)`), preserving the original
// grammar. A group only becomes names when a type follows it.
func (p *Parser) parseTypedParamList() ([]*FuncParam, bool) {
	var params []*FuncParam
	varArgs := false

	for {
		// `...T` - unnamed varargs.
		if p.token == token.Ellipsis {
			p.next()
			typ := p.parseTypeExpr()
			params = append(params, &FuncParam{Type: typ})
			varArgs = true
			break
		}

		if p.token != token.Ident {
			p.errorExpected(p.pos, "parameter name or type")
			return params, varArgs
		}
		first := p.parseIdent()
		names := []*Ident{first}

		// Collect grouped names: `a, b Type`. Only consume a comma when
		// another identifier follows it, so `a, ...int` keeps its old meaning.
		for p.token == token.Comma && p.peekAt(0).tok == token.Ident {
			p.next() // comma
			names = append(names, p.parseIdent())
		}

		switch p.token {
		case token.Ident, token.Func, token.LBrack:
			typ := p.parseTypeExpr()
			for _, name := range names {
				params = append(params, &FuncParam{Name: name, Type: typ})
			}
		case token.Ellipsis:
			p.next()
			typ := p.parseTypeExpr()
			for _, name := range names {
				params = append(params, &FuncParam{Name: name, Type: typ})
			}
			varArgs = true
		default:
			// No shared type follows: the identifiers are unnamed positional
			// types (`func(int, string)`).
			for _, name := range names {
				params = append(params, &FuncParam{Type: name})
			}
		}

		if varArgs || p.token != token.Comma {
			break
		}
		p.next()
	}

	return params, varArgs
}

// parseTypeExpr parses a type expression used on the RHS of a type statement
// or inside a struct / func signature. Supported forms:
//   - Identifier chain: `int`, `pkg.Type`
//   - Typed function: `func(a int) string`
//   - Array type: `[]T`, `[][]T`
//   - Map type: `map[K]V` (K must be `string`; checked by the compiler)
func (p *Parser) parseTypeExpr() Expr {
	switch p.token {
	case token.Ident:
		if p.tokenLit == "map" && p.peekAt(0).tok == token.LBrack {
			return p.parseMapType()
		}
		return p.parseTypeName()
	case token.Func:
		return p.parseTypedFuncType()
	case token.LBrack:
		return p.parseArrayType()
	}
	p.errorExpected(p.pos, "type name")
	return &BadExpr{From: p.pos, To: p.pos}
}

// parseArrayType parses `[]T` (the `[` is the current token).
func (p *Parser) parseArrayType() Expr {
	lbrack := p.expect(token.LBrack)
	rbrack := p.expect(token.RBrack)
	return &ArrayType{
		LBrack: lbrack,
		RBrack: rbrack,
		Elem:   p.parseTypeExpr(),
	}
}

// parseMapType parses `map[K]V` (the `map` identifier is the current token).
func (p *Parser) parseMapType() Expr {
	mapPos := p.pos
	p.next() // map
	lbrack := p.expect(token.LBrack)
	key := p.parseTypeExpr()
	rbrack := p.expect(token.RBrack)
	return &MapType{
		MapPos: mapPos,
		LBrack: lbrack,
		Key:    key,
		RBrack: rbrack,
		Value:  p.parseTypeExpr(),
	}
}

// parseTypeName parses an identifier used as a type (for `type X <name>`).
// Selector chains like `pkg.Type` are accepted for future use.
func (p *Parser) parseTypeName() Expr {
	var x Expr = p.parseIdent()
	for p.token == token.Period {
		p.next()
		if p.token != token.Ident {
			p.errorExpected(p.pos, "selector")
			return x
		}
		sel := p.parseIdent()
		x = &SelectorExpr{Expr: x, Sel: &StringLit{
			Value:    sel.Name,
			ValuePos: sel.NamePos,
			Literal:  sel.Name,
		}}
	}
	return x
}
