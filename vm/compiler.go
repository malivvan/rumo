package vm

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/token"
)

// compilationScope represents a compiled instructions and the last two
// instructions that were emitted.
type compilationScope struct {
	Instructions []byte
	SymbolInit   map[string]bool
	SourceMap    map[int]parser.Pos
	hasDefer     bool // true if this scope emitted at least one OpDefer
	// fnName is the name the enclosing function literal was assigned to
	// ("" for anonymous literals). selfCall is set when the body calls a
	// function by that name - used to narrow the defer/TCO warning to
	// plausible self-recursion.
	fnName       string
	selfCall     bool
	labels       map[string]int
	pendingGotos map[string][]pendingGoto
	decls        []int // instruction offsets of user variable declarations
}

// pendingGoto records an unresolved goto jump waiting for its label.
type pendingGoto struct {
	pos  int
	node parser.Node
}

// CompilerWarning represents a non-fatal diagnostic emitted during compilation.
type CompilerWarning struct {
	FileSet *parser.SourceFileSet
	Node    parser.Node
	Message string
}

func (w *CompilerWarning) String() string {
	filePos := w.FileSet.Position(w.Node.Pos())
	return fmt.Sprintf("Compile Warning: %s\n\tat %s", w.Message, filePos)
}

// loop represents a loop construct that the compiler uses to track the current
// loop.
type loop struct {
	Continues       []int
	Breaks          []int
	ContinueAllowed bool
	Label           string
}

// switchCtx tracks state needed while compiling a switch statement so that
// nested `fallthrough` and `break` statements can patch the correct jump
// targets.
type switchCtx struct {
	// Fallthroughs is the list of jump-instruction positions emitted by
	// fallthrough statements inside the *current* case clause. The switch
	// compiler patches them to point at the next clause's body start.
	Fallthroughs []int
	// InLastClause is true while compiling the body of the final clause; a
	// fallthrough statement is then a compile error (Go semantics).
	InLastClause bool
}

// CompilerError represents a compiler error.
type CompilerError struct {
	FileSet *parser.SourceFileSet
	Node    parser.Node
	Err     error
}

func (e *CompilerError) Error() string {
	filePos := e.FileSet.Position(e.Node.Pos())
	return fmt.Sprintf("Compile Error: %s\n\tat %s", e.Err.Error(), filePos)
}

// Compiler compiles the AST into a bytecode.
type Compiler struct {
	file             *parser.SourceFile
	parent           *Compiler
	modulePath       string
	importDir        string
	importBase       string
	importEntryDir   string // directory of the entrypoint file; used as base for display paths in FileSet
	importFS         fs.FS  // virtualised filesystem for imports and embeds; nil falls back to os.*
	constants        []Object
	symbolTable      *SymbolTable
	scopes           []compilationScope
	scopeIndex       int
	modules          *ModuleMap
	compiledModules  map[string]*CompiledFunction
	allowFileImport  bool
	loops            []*loop
	loopIndex        int
	switches         []*switchCtx
	trace            io.Writer
	indent           int
	warnings         []*CompilerWarning
	embeds           []EmbedFile // files baked in via //embed directives
	pendingFnName    string      // name of the FuncLit about to be compiled ("" if anonymous)
	functionDepth    int         // >0 while compiling a function body
	tempCounter      int
	pendingLoopLabel string
	knownTypes       map[string]bool
	knownStructs     map[string]bool
	typeObjects      map[string]*UserType       // compiled `type` declarations
	structFieldCount map[string]int             // declared field count per struct type
	predeclaredFuncs map[string]*Symbol         // symbols defined by the file-level func pre-pass
	declaredMethods  map[string]map[string]bool // method names per type
	maxStringLen     int
	maxBytesLen      int
}

// Warnings returns all non-fatal diagnostics emitted during compilation.
// It collects warnings from child (module) compilers as well.
func (c *Compiler) Warnings() []*CompilerWarning {
	// Walk up to root so that warnings collected there are returned.
	root := c
	for root.parent != nil {
		root = root.parent
	}
	return root.warnings
}

// addWarning records a warning on the root compiler so that module-forked
// child compilers also surface warnings to the caller.
func (c *Compiler) addWarning(node parser.Node, format string, args ...interface{}) {
	root := c
	for root.parent != nil {
		root = root.parent
	}
	root.warnings = append(root.warnings, &CompilerWarning{
		FileSet: c.file.Set(),
		Node:    node,
		Message: fmt.Sprintf(format, args...),
	})
}

// SetLimits sets compile-time string/bytes limits. Zero uses DefaultConfig.
func (c *Compiler) SetLimits(maxStringLen, maxBytesLen int) {
	c.maxStringLen = maxStringLen
	c.maxBytesLen = maxBytesLen
}

func (c *Compiler) stringLimit() int {
	if c.maxStringLen != 0 {
		return c.maxStringLen
	}
	return DefaultConfig.MaxStringLen
}

func (c *Compiler) bytesLimit() int {
	if c.maxBytesLen != 0 {
		return c.maxBytesLen
	}
	return DefaultConfig.MaxBytesLen
}

// NewCompiler creates a Compiler.
func NewCompiler(file *parser.SourceFile, symbolTable *SymbolTable, constants []Object, modules *ModuleMap, trace io.Writer) *Compiler {
	mainScope := compilationScope{
		SymbolInit:   make(map[string]bool),
		SourceMap:    make(map[int]parser.Pos),
		labels:       make(map[string]int),
		pendingGotos: make(map[string][]pendingGoto),
	}

	// symbol table
	if symbolTable == nil {
		symbolTable = NewSymbolTable()
	}

	// add builtin functions to the symbol table
	for idx, fn := range builtinFuncs {
		symbolTable.DefineBuiltin(idx, fn.Name)
	}

	// builtin modules
	if modules == nil {
		modules = NewModuleMap()
	}

	return &Compiler{
		file:             file,
		symbolTable:      symbolTable,
		constants:        constants,
		scopes:           []compilationScope{mainScope},
		scopeIndex:       0,
		loopIndex:        -1,
		trace:            trace,
		modules:          modules,
		compiledModules:  make(map[string]*CompiledFunction),
		knownTypes:       make(map[string]bool),
		knownStructs:     make(map[string]bool),
		typeObjects:      make(map[string]*UserType),
		structFieldCount: make(map[string]int),
		predeclaredFuncs: make(map[string]*Symbol),
		declaredMethods:  make(map[string]map[string]bool),
	}
}

// instructionPanic carries an instruction-encoding error through the
// recursive Compile call stack. Compile recovers it and returns a normal
// compiler error.
type instructionPanic struct{ err error }

// Compile compiles the AST node.
func (c *Compiler) Compile(node parser.Node) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if ip, ok := r.(instructionPanic); ok {
				err = ip.err
				return
			}
			panic(r)
		}
	}()
	if c.trace != nil {
		if node != nil {
			defer untracec(tracec(c, node.String()))
		} else {
			defer untracec(tracec(c, "<nil>"))
		}
	}

	switch node := node.(type) {
	case *parser.File:
		c.collectTypeNames(node)
		c.collectFuncNames(node)
		for _, stmt := range node.Stmts {
			if err := c.Compile(stmt); err != nil {
				return err
			}
		}
		if err := c.checkPendingGotos(node); err != nil {
			return err
		}
	case *parser.ExprStmt:
		if err := c.Compile(node.Expr); err != nil {
			return err
		}
		c.emit(node, parser.OpPop)
	case *parser.IncDecStmt:
		op := token.AddAssign
		if node.Token == token.Dec {
			op = token.SubAssign
		}
		return c.compileAssign(node, []parser.Expr{node.Expr},
			[]parser.Expr{&parser.IntLit{Value: 1}}, op)
	case *parser.ParenExpr:
		if err := c.Compile(node.Expr); err != nil {
			return err
		}
	case *parser.BinaryExpr:
		if node.Token == token.LAnd || node.Token == token.LOr {
			return c.compileLogical(node)
		}
		if err := c.Compile(node.LHS); err != nil {
			return err
		}
		if err := c.Compile(node.RHS); err != nil {
			return err
		}

		switch node.Token {
		case token.Add:
			c.emit(node, parser.OpBinaryOp, int(token.Add))
		case token.Sub:
			c.emit(node, parser.OpBinaryOp, int(token.Sub))
		case token.Mul:
			c.emit(node, parser.OpBinaryOp, int(token.Mul))
		case token.Quo:
			c.emit(node, parser.OpBinaryOp, int(token.Quo))
		case token.Rem:
			c.emit(node, parser.OpBinaryOp, int(token.Rem))
		case token.Less:
			c.emit(node, parser.OpBinaryOp, int(token.Less))
		case token.LessEq:
			c.emit(node, parser.OpBinaryOp, int(token.LessEq))
		case token.Greater:
			c.emit(node, parser.OpBinaryOp, int(token.Greater))
		case token.GreaterEq:
			c.emit(node, parser.OpBinaryOp, int(token.GreaterEq))
		case token.Equal:
			c.emit(node, parser.OpEqual)
		case token.NotEqual:
			c.emit(node, parser.OpNotEqual)
		case token.And:
			c.emit(node, parser.OpBinaryOp, int(token.And))
		case token.Or:
			c.emit(node, parser.OpBinaryOp, int(token.Or))
		case token.Xor:
			c.emit(node, parser.OpBinaryOp, int(token.Xor))
		case token.AndNot:
			c.emit(node, parser.OpBinaryOp, int(token.AndNot))
		case token.Shl:
			c.emit(node, parser.OpBinaryOp, int(token.Shl))
		case token.Shr:
			c.emit(node, parser.OpBinaryOp, int(token.Shr))
		default:
			return c.errorf(node, "invalid binary operator: %s",
				node.Token.String())
		}
	case *parser.IntLit:
		c.emit(node, parser.OpConstant,
			c.addConstant(&Int{Value: node.Value}))
	case *parser.FloatLit:
		c.emit(node, parser.OpConstant,
			c.addConstant(&Float{Value: node.Value}))
	case *parser.BoolLit:
		if node.Value {
			c.emit(node, parser.OpTrue)
		} else {
			c.emit(node, parser.OpFalse)
		}
	case *parser.StringLit:
		if len(node.Value) > c.stringLimit() {
			return c.error(node, ErrStringLimit)
		}
		c.emit(node, parser.OpConstant,
			c.addConstant(&String{Value: node.Value}))
	case *parser.CharLit:
		c.emit(node, parser.OpConstant,
			c.addConstant(&Char{Value: node.Value}))
	case *parser.UndefinedLit:
		c.emit(node, parser.OpNull)
	case *parser.UnaryExpr:
		if err := c.Compile(node.Expr); err != nil {
			return err
		}

		switch node.Token {
		case token.Not:
			c.emit(node, parser.OpLNot)
		case token.Sub:
			c.emit(node, parser.OpMinus)
		case token.Xor:
			c.emit(node, parser.OpBComplement)
		case token.Arrow:
			// Receive: <-ch, produces the received value (or undefined when
			// the channel is closed).
			c.emit(node, parser.OpRecvChan)
		case token.Add:
			// do nothing?
		default:
			return c.errorf(node,
				"invalid unary operator: %s", node.Token.String())
		}
	case *parser.IfStmt:
		// open new symbol table for the statement
		c.symbolTable = c.symbolTable.Fork(true)
		defer func() {
			c.symbolTable = c.symbolTable.Parent(false)
		}()

		if node.Init != nil {
			if err := c.Compile(node.Init); err != nil {
				return err
			}
		}
		if err := c.Compile(node.Cond); err != nil {
			return err
		}

		// first jump placeholder
		jumpPos1 := c.emit(node, parser.OpJumpFalsy, 0)
		if err := c.Compile(node.Body); err != nil {
			return err
		}
		if node.Else != nil {
			// second jump placeholder
			jumpPos2 := c.emit(node, parser.OpJump, 0)

			// update first jump offset
			curPos := len(c.currentInstructions())
			c.changeOperand(jumpPos1, curPos)
			if err := c.Compile(node.Else); err != nil {
				return err
			}

			// update second jump offset
			curPos = len(c.currentInstructions())
			c.changeOperand(jumpPos2, curPos)
		} else {
			// update first jump offset
			curPos := len(c.currentInstructions())
			c.changeOperand(jumpPos1, curPos)
		}
	case *parser.ForStmt:
		return c.compileForStmt(node)
	case *parser.FuncDeclStmt:
		return c.compileFuncDecl(node)
	case *parser.MethodDeclStmt:
		return c.compileMethodDecl(node)
	case *parser.ForInStmt:
		return c.compileForInStmt(node)
	case *parser.ForRangeStmt:
		return c.compileForRangeStmt(node)
	case *parser.SwitchStmt:
		return c.compileSwitchStmt(node)
	case *parser.SelectStmt:
		return c.compileSelectStmt(node)
	case *parser.LabeledStmt:
		name := node.Label.Name
		scope := &c.scopes[c.scopeIndex]
		if _, dup := scope.labels[name]; dup {
			return c.errorf(node, "label '%s' already defined", name)
		}
		target := len(c.currentInstructions())
		scope.labels[name] = target
		// patch any pending forward gotos to this label
		if pending, ok := scope.pendingGotos[name]; ok {
			for _, pg := range pending {
				for _, decl := range scope.decls {
					if decl > pg.pos && decl <= target {
						return c.errorf(pg.node, "goto jumps over variable declaration")
					}
				}
				c.changeOperand(pg.pos, target)
			}
			delete(scope.pendingGotos, name)
		}
		switch node.Stmt.(type) {
		case *parser.ForStmt, *parser.SwitchStmt, *parser.SelectStmt:
			c.pendingLoopLabel = name
		}
		if err := c.Compile(node.Stmt); err != nil {
			return err
		}
		c.pendingLoopLabel = ""
	case *parser.BranchStmt:
		switch node.Token {
		case token.Break:
			var curLoop *loop
			if node.Label != nil {
				curLoop = c.findLoop(node.Label.Name, false)
				if curLoop == nil {
					return c.errorf(node, "label '%s' not found for break", node.Label.Name)
				}
			} else {
				curLoop = c.currentLoop()
			}
			if curLoop == nil {
				return c.errorf(node, "break not allowed outside loop")
			}
			pos := c.emit(node, parser.OpJump, 0)
			curLoop.Breaks = append(curLoop.Breaks, pos)
		case token.Continue:
			var curLoop *loop
			if node.Label != nil {
				curLoop = c.findLoop(node.Label.Name, true)
				if curLoop == nil {
					return c.errorf(node, "label '%s' not found for continue", node.Label.Name)
				}
			} else {
				curLoop = c.currentContinueLoop()
			}
			if curLoop == nil {
				return c.errorf(node, "continue not allowed outside loop")
			}
			pos := c.emit(node, parser.OpJump, 0)
			curLoop.Continues = append(curLoop.Continues, pos)
		case token.Fallthrough:
			if node.Label != nil {
				return c.errorf(node, "labeled fallthrough is not allowed")
			}
			sw := c.currentSwitch()
			if sw == nil {
				return c.errorf(node, "fallthrough not allowed outside switch")
			}
			if sw.InLastClause {
				return c.errorf(node, "cannot fallthrough final case in switch")
			}
			pos := c.emit(node, parser.OpJump, 0)
			sw.Fallthroughs = append(sw.Fallthroughs, pos)
		case token.Goto:
			if node.Label == nil {
				return c.errorf(node, "goto requires a label")
			}
			name := node.Label.Name
			scope := &c.scopes[c.scopeIndex]
			if target, ok := scope.labels[name]; ok {
				// backward jump to known label
				c.emit(node, parser.OpJump, target)
			} else {
				// forward jump: emit placeholder and record for patching
				pos := c.emit(node, parser.OpJump, 0)
				scope.pendingGotos[name] = append(
					scope.pendingGotos[name], pendingGoto{pos: pos, node: node})
			}
		default:
			panic(fmt.Errorf("invalid branch statement: %s",
				node.Token.String()))
		}
	case *parser.BlockStmt:
		if len(node.Stmts) == 0 {
			return nil
		}

		c.symbolTable = c.symbolTable.Fork(true)
		defer func() {
			c.symbolTable = c.symbolTable.Parent(false)
		}()

		for _, stmt := range node.Stmts {
			if err := c.Compile(stmt); err != nil {
				return err
			}
		}
	case *parser.AssignStmt:
		err := c.compileAssign(node, node.LHS, node.RHS, node.Token)
		if err != nil {
			return err
		}
	case *parser.EmbedStmt:
		return c.compileEmbed(node)
	case *parser.TypeStmt:
		return c.compileType(node)
	case *parser.VarStmt:
		return c.compileVarStmt(node)
	case *parser.VarGroupStmt:
		for _, stmt := range node.Stmts {
			if err := c.Compile(stmt); err != nil {
				return err
			}
		}
	case *parser.ConstStmt:
		return c.compileConstStmt(node)
	case *parser.ConstGroupStmt:
		for _, stmt := range node.Stmts {
			if err := c.Compile(stmt); err != nil {
				return err
			}
		}
	case *parser.Ident:
		symbol, _, ok := c.symbolTable.Resolve(node.Name, false)
		if !ok {
			return c.errorf(node, "unresolved reference '%s'", node.Name)
		}

		switch symbol.Scope {
		case ScopeGlobal:
			c.emit(node, parser.OpGetGlobal, symbol.Index)
		case ScopeLocal:
			c.emit(node, parser.OpGetLocal, symbol.Index)
		case ScopeBuiltin:
			c.emit(node, parser.OpGetBuiltin, symbol.Index)
		case ScopeFree:
			c.emit(node, parser.OpGetFree, symbol.Index)
		}
	case *parser.ArrayLit:
		if err := c.emitTypedLiteralPrefix(node, node.Type); err != nil {
			return err
		}
		for _, elem := range node.Elements {
			if err := c.Compile(elem); err != nil {
				return err
			}
		}
		c.emit(node, parser.OpArray, len(node.Elements))
		if err := c.emitTypedLiteralSuffix(node, node.Type); err != nil {
			return err
		}
	case *parser.MapLit:
		if err := c.emitTypedLiteralPrefix(node, node.Type); err != nil {
			return err
		}
		for _, elt := range node.Elements {
			// key
			if elt.KeyExpr != nil {
				if err := c.Compile(elt.KeyExpr); err != nil {
					return err
				}
			} else {
				if len(elt.Key) > c.stringLimit() {
					return c.error(node, ErrStringLimit)
				}
				c.emit(node, parser.OpConstant,
					c.addConstant(&String{Value: elt.Key}))
			}

			// value
			if err := c.Compile(elt.Value); err != nil {
				return err
			}
		}
		c.emit(node, parser.OpMap, len(node.Elements)*2)
		if err := c.emitTypedLiteralSuffix(node, node.Type); err != nil {
			return err
		}
	case *parser.StructLit:
		return c.compileStructLit(node)

	case *parser.SelectorExpr: // selector on RHS side
		if err := c.Compile(node.Expr); err != nil {
			return err
		}
		if err := c.Compile(node.Sel); err != nil {
			return err
		}
		c.emit(node, parser.OpIndex)
	case *parser.IndexExpr:
		if err := c.Compile(node.Expr); err != nil {
			return err
		}
		if err := c.Compile(node.Index); err != nil {
			return err
		}
		c.emit(node, parser.OpIndex)
	case *parser.SliceExpr:
		if err := c.Compile(node.Expr); err != nil {
			return err
		}
		if node.Low != nil {
			if err := c.Compile(node.Low); err != nil {
				return err
			}
		} else {
			c.emit(node, parser.OpNull)
		}
		if node.High != nil {
			if err := c.Compile(node.High); err != nil {
				return err
			}
		} else {
			c.emit(node, parser.OpNull)
		}
		if node.Max != nil {
			if err := c.Compile(node.Max); err != nil {
				return err
			}
			c.emit(node, parser.OpSliceIndexMax)
		} else {
			c.emit(node, parser.OpSliceIndex)
		}
	case *parser.FuncLit:
		// A typed literal is wrapped by its signature's UserType, so arguments
		// and the result are validated at call time (same wrapper used by
		// `var f func(...) R = ...`).
		if node.Typed != nil {
			ut, err := c.userTypeFromTypedFunc(node.Typed.String(), node.Typed)
			if err != nil {
				return c.errorf(node, "func: %v", err)
			}
			c.emit(node, parser.OpConstant, c.addConstant(ut))
		}
		c.enterScope()
		c.functionDepth++
		c.scopes[c.scopeIndex].fnName = c.pendingFnName
		c.pendingFnName = ""

		for _, p := range node.Type.Params.List {
			s := c.symbolTable.Define(p.Name)

			// function arguments is not assigned directly.
			s.LocalAssigned = true
		}

		if err := c.Compile(node.Body); err != nil {
			return err
		}

		if err := c.checkPendingGotos(node); err != nil {
			return err
		}

		// code optimization
		c.optimizeFunc(node)
		c.functionDepth--

		// Issue 5.2: warn when a defer in a function suppresses tail-call
		// optimisation.  The VM only performs TCO when there are no pending
		// defers (vm/vm.go: `len(v.curFrame.defers) == 0`), so a function
		// that both uses defer and contains a tail-call pattern will silently
		// consume stack frames on every recursive call, eventually causing a
		// stack-overflow.  We only warn when the body also contains a direct
		// self-recursive call by name (`selfCall`), so an unrelated
		// tail-position call does not trigger the warning.
		if c.scopes[c.scopeIndex].hasDefer &&
			c.scopes[c.scopeIndex].selfCall &&
			scopeHasTailCallPattern(c.scopes[c.scopeIndex].Instructions) {
			c.addWarning(node,
				"function uses 'defer' which disables tail-call optimisation; "+
					"deep recursion inside this function may cause a stack overflow")
		}

		freeSymbols := c.symbolTable.FreeSymbols()
		numLocals := c.symbolTable.MaxSymbols()
		instructions, sourceMap := c.leaveScope()

		for _, s := range freeSymbols {
			switch s.Scope {
			case ScopeLocal:
				if !s.LocalAssigned {
					// Here, the closure is capturing a local variable that's
					// not yet assigned its value. One example is a local
					// recursive function:
					//
					//   func() {
					//     foo := func(x) {
					//       // ..
					//       return foo(x-1)
					//     }
					//   }
					//
					// which translate into
					//
					//   0000 GETL    0
					//   0002 CLOSURE ?     1
					//   0006 DEFL    0
					//
					// . So the local variable (0) is being captured before
					// it's assigned the value.
					//
					// Solution is to transform the code into something like
					// this:
					//
					//   func() {
					//     foo := undefined
					//     foo = func(x) {
					//       // ..
					//       return foo(x-1)
					//     }
					//   }
					//
					// that is equivalent to
					//
					//   0000 NULL
					//   0001 DEFL    0
					//   0003 GETL    0
					//   0005 CLOSURE ?     1
					//   0009 SETL    0
					//
					c.emit(node, parser.OpNull)
					c.emit(node, parser.OpDefineLocal, s.Index)
					s.LocalAssigned = true
				}
				c.emit(node, parser.OpGetLocalPtr, s.Index)
			case ScopeFree:
				c.emit(node, parser.OpGetFreePtr, s.Index)
			}
		}

		compiledFunction := &CompiledFunction{
			Instructions:  instructions,
			NumLocals:     numLocals,
			NumParameters: len(node.Type.Params.List),
			VarArgs:       node.Type.Params.VarArgs,
			SourceMap:     sourceMap,
		}
		if len(freeSymbols) > 0 {
			c.emit(node, parser.OpClosure,
				c.addConstant(compiledFunction), len(freeSymbols))
		} else {
			c.emit(node, parser.OpConstant, c.addConstant(compiledFunction))
		}
		if node.Typed != nil {
			c.emit(node, parser.OpCall, 1, 0)
		}
	case *parser.ReturnStmt:
		if c.functionDepth == 0 {
			// outside the function
			return c.errorf(node, "return not allowed outside function")
		}

		if node.Result == nil {
			c.emit(node, parser.OpReturn, 0)
		} else {
			if err := c.Compile(node.Result); err != nil {
				return err
			}
			c.emit(node, parser.OpReturn, 1)
		}
	case *parser.CallExpr:
		if err := c.Compile(node.Func); err != nil {
			return err
		}
		// Remember direct self-recursive calls (`f` calling `f` by name)
		// so the defer/TCO warning below only fires for plausible
		// self-recursion instead of any tail-position call.
		if id, ok := node.Func.(*parser.Ident); ok {
			sc := &c.scopes[c.scopeIndex]
			if sc.fnName != "" && id.Name == sc.fnName {
				sc.selfCall = true
			}
		}
		for _, arg := range node.Args {
			if err := c.Compile(arg); err != nil {
				return err
			}
		}
		ellipsis := 0
		if node.Ellipsis.IsValid() {
			ellipsis = 1
		}
		c.emit(node, parser.OpCall, len(node.Args), ellipsis)
	case *parser.SendStmt:
		if err := c.Compile(node.Chan); err != nil {
			return err
		}
		if err := c.Compile(node.Value); err != nil {
			return err
		}
		c.emit(node, parser.OpSendChan)
	case *parser.DeferStmt:
		if c.functionDepth == 0 {
			return c.errorf(node, "defer not allowed outside function")
		}
		// Mark the current scope so we can warn about suppressed tail-call
		// optimisation later (see FuncLit compilation below).
		c.scopes[c.scopeIndex].hasDefer = true
		if err := c.Compile(node.Call.Func); err != nil {
			return err
		}
		for _, arg := range node.Call.Args {
			if err := c.Compile(arg); err != nil {
				return err
			}
		}
		ellipsis := 0
		if node.Call.Ellipsis.IsValid() {
			ellipsis = 1
		}
		c.emit(node, parser.OpDefer, len(node.Call.Args), ellipsis)
	case *parser.GoExpr:
		if err := c.Compile(node.Call.Func); err != nil {
			return err
		}
		for _, arg := range node.Call.Args {
			if err := c.Compile(arg); err != nil {
				return err
			}
		}
		ellipsis := 0
		if node.Call.Ellipsis.IsValid() {
			ellipsis = 1
		}
		c.emit(node, parser.OpRoutine, len(node.Call.Args), ellipsis)
	case *parser.ImportExpr:
		return c.compileImport(node, node.ModuleName)
	case *parser.ImportStmt:
		name, err := importBindingName(node)
		if err != nil {
			return c.errorf(node, "%v", err)
		}
		if _, depth, exists := c.symbolTable.Resolve(name, false); depth == 0 && exists {
			return c.errorf(node, "'%s' redeclared in this block", name)
		}
		symbol := c.symbolTable.Define(name)
		if err := c.compileImport(node, node.ModuleName); err != nil {
			return err
		}
		c.storeSymbol(node, symbol, true)
	case *parser.ExportStmt:
		// export statement must be in top-level scope
		if c.scopeIndex != 0 {
			return c.errorf(node, "export not allowed inside function")
		}

		// export statement is simply ignore when compiling non-module code
		if c.parent == nil {
			break
		}
		freezeIdx := -1
		for i, bf := range builtinFuncs {
			if bf.Name == "freeze" {
				freezeIdx = i
				break
			}
		}
		if freezeIdx < 0 {
			return c.errorf(node, "freeze builtin not registered")
		}
		c.emit(node, parser.OpGetBuiltin, freezeIdx)
		if err := c.Compile(node.Result); err != nil {
			return err
		}
		c.emit(node, parser.OpCall, 1, 0)
		c.emit(node, parser.OpReturn, 1)
	case *parser.ErrorExpr:
		if err := c.Compile(node.Expr); err != nil {
			return err
		}
		c.emit(node, parser.OpError)
	case *parser.CondExpr:
		if err := c.Compile(node.Cond); err != nil {
			return err
		}

		// first jump placeholder
		jumpPos1 := c.emit(node, parser.OpJumpFalsy, 0)
		if err := c.Compile(node.True); err != nil {
			return err
		}

		// second jump placeholder
		jumpPos2 := c.emit(node, parser.OpJump, 0)

		// update first jump offset
		curPos := len(c.currentInstructions())
		c.changeOperand(jumpPos1, curPos)
		if err := c.Compile(node.False); err != nil {
			return err
		}

		// update second jump offset
		curPos = len(c.currentInstructions())
		c.changeOperand(jumpPos2, curPos)
	}
	return nil
}

// Bytecode returns a compiled bytecode.
func (c *Compiler) Bytecode() *Bytecode {
	bytecode := &Bytecode{
		FileSet: c.file.Set(),
		MainFunction: &CompiledFunction{
			Instructions: append(c.currentInstructions(), parser.OpSuspend),
			SourceMap:    c.currentSourceMap(),
		},
		Constants: c.constants,
		Embeds:    c.embeds,
	}
	// The compiler emits instruction boundaries, operand ranges and stack
	// depths the dispatch backstop exists to catch, so its output runs without
	// that per-instruction re-check.
	bytecode.MarkVerified()
	return bytecode
}

// EnableFileImport enables or disables module loading from local files.
// Local file modules are disabled by default.
func (c *Compiler) EnableFileImport(enable bool) {
	c.allowFileImport = enable
}

// SetImportDir sets the initial import directory path for file imports.
// When no FS has been provided via SetImportFS, a default os.DirFS(dir) is
// created automatically so that all file reads are routed through the fs.FS
// abstraction.
func (c *Compiler) SetImportDir(dir string) {
	c.importDir = dir
	if c.importBase == "" {
		c.importBase = dir
		if c.importFS == nil {
			c.importFS = os.DirFS(dir)
		}
	} else if c.importEntryDir == "" {
		// Second call (importBase already set): record the entrypoint's directory
		// so that display paths in the FileSet are relative to where the script lives.
		c.importEntryDir = dir
	}
}

// SetImportFS sets a custom fs.FS implementation used to resolve import and
// embed paths.  The FS should be rooted at the same directory as importBase so
// that security containment checks (isPathWithinBase) still apply correctly.
// Call SetImportDir first so that importBase is established, then call
// SetImportFS to override the default os.DirFS with a virtualised filesystem.
// This enables sandboxed compilation (e.g. in WASM / wasip1 environments) where
// os.ReadFile is unavailable or restricted.
func (c *Compiler) SetImportFS(fsys fs.FS) {
	c.importFS = fsys
}

// fsReadFile reads the file at absPath. When importFS is configured, the path
// is translated to a path relative to importBase and read via the FS; otherwise
// os.ReadFile is used directly.
func (c *Compiler) fsReadFile(absPath string) ([]byte, error) {
	if c.importFS != nil && c.importBase != "" {
		rel, err := filepath.Rel(c.importBase, absPath)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		return fs.ReadFile(c.importFS, rel)
	}
	return os.ReadFile(absPath)
}

// fsGlob expands a glob pattern rooted at importDir. When importFS is
// configured the glob is evaluated against the FS and the matches are returned
// as absolute paths (importBase + rel match) so that callers need not change
// their path-handling logic; otherwise filepath.Glob is used directly.
func (c *Compiler) fsGlob(absPattern string) ([]string, error) {
	if c.importFS != nil && c.importBase != "" {
		relPattern, err := filepath.Rel(c.importBase, absPattern)
		if err != nil {
			return nil, err
		}
		relPattern = filepath.ToSlash(relPattern)
		relMatches, err := fs.Glob(c.importFS, relPattern)
		if err != nil {
			return nil, err
		}
		absMatches := make([]string, len(relMatches))
		for i, m := range relMatches {
			absMatches[i] = filepath.Join(c.importBase, filepath.FromSlash(m))
		}
		return absMatches, nil
	}
	return filepath.Glob(absPattern)
}

// compileTupleAssign lowers a multi-variable assignment by evaluating every
// right-hand side once, left-to-right, then assigning left-to-right.
func (c *Compiler) compileTupleAssign(node parser.Node, lhs, rhs []parser.Expr, op token.Token) error {
	if len(lhs) != len(rhs) {
		return c.errorf(node, "assignment mismatch: %d variables but %d values", len(lhs), len(rhs))
	}
	if op != token.Assign && op != token.Define {
		return c.errorf(node, "operator %s not allowed in tuple assignment", op)
	}
	temps := make([]*Symbol, len(rhs))
	for i, expr := range rhs {
		if err := c.Compile(expr); err != nil {
			return err
		}
		t := c.newTemp()
		c.storeTemp(node, t)
		temps[i] = t
	}

	newDefs := 0
	for i, l := range lhs {
		if id, ok := l.(*parser.Ident); ok && id.Name == "_" {
			continue
		}
		ident, selectors := resolveAssignLHS(l)
		if op == token.Define && len(selectors) > 0 {
			return c.errorf(node, "operator ':=' not allowed with selector")
		}
		symbol, depth, exists := c.symbolTable.Resolve(ident, false)
		defined := false
		if op == token.Define {
			if depth == 0 && exists {
				// An existing name in this block is assigned when another name
				// is new (Go's mixed short-declaration rule).
				if err := c.checkConstAssignment(node, symbol, ident); err != nil {
					return err
				}
			} else {
				symbol = c.symbolTable.Define(ident)
				c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls, len(c.currentInstructions()))
				defined = true
				newDefs++
			}
		} else if !exists {
			return c.errorf(node, "unresolved reference '%s'", ident)
		} else if err := c.checkConstAssignment(node, symbol, ident); err != nil {
			return err
		}

		// Existing declared types are re-validated on both `=` and a mixed
		// `:=`; a name being defined has no declared type yet.
		if !defined && len(selectors) == 0 && symbol.DeclType != "" {
			idx, ok := c.coerceBuiltinIndex()
			if !ok {
				return c.errorf(node, "internal: __coerce builtin not found")
			}
			c.emit(node, parser.OpGetBuiltin, idx)
			c.emit(node, parser.OpConstant, c.addConstant(&String{Value: symbol.DeclType}))
			c.loadTemp(node, temps[i])
			c.emit(node, parser.OpCall, 2, 0)
		} else {
			c.loadTemp(node, temps[i])
		}
		if len(selectors) == 0 {
			switch symbol.Scope {
			case ScopeGlobal:
				c.emit(node, parser.OpSetGlobal, symbol.Index)
			case ScopeFree:
				c.emit(node, parser.OpSetFree, symbol.Index)
			default:
				if defined && !symbol.LocalAssigned {
					c.emit(node, parser.OpDefineLocal, symbol.Index)
				} else {
					c.emit(node, parser.OpSetLocal, symbol.Index)
				}
				symbol.LocalAssigned = true
			}
			continue
		}
		for j := len(selectors) - 1; j >= 0; j-- {
			if err := c.Compile(selectors[j]); err != nil {
				return err
			}
		}
		switch symbol.Scope {
		case ScopeGlobal:
			c.emit(node, parser.OpSetSelGlobal, symbol.Index, len(selectors))
		case ScopeLocal:
			c.emit(node, parser.OpSetSelLocal, symbol.Index, len(selectors))
			symbol.LocalAssigned = true
		case ScopeFree:
			c.emit(node, parser.OpSetSelFree, symbol.Index, len(selectors))
		default:
			return c.errorf(node, "invalid assignment variable scope: %s", symbol.Scope)
		}
	}
	if op == token.Define && newDefs == 0 {
		for _, l := range lhs {
			if id, ok := l.(*parser.Ident); ok && id.Name != "_" {
				return c.errorf(node, "'%s' redeclared in this block", id.Name)
			}
		}
		return c.errorf(node, "no new variables on left side of ':='")
	}
	return nil
}

// validateTwoResultTargets checks a two-result binding: '=' or ':=', and all
// targets are identifiers.
func (c *Compiler) validateTwoResultTargets(node parser.Node, lhs []parser.Expr, op token.Token, kind string) error {
	if op != token.Assign && op != token.Define {
		return c.errorf(node, "operator %s not allowed with a two-result %s", op, kind)
	}
	for _, l := range lhs {
		if _, ok := l.(*parser.Ident); !ok {
			return c.errorf(node, "two-result %s requires identifier targets", kind)
		}
	}
	return nil
}

// storeTwoResult binds lhs[0] to the value on the stack and lhs[1] to the flag
// parked in flagTemp. `_` discards a target; declared types are validated on
// the `=` form (and on both slots, since `ok` is normally an untyped bool).
func (c *Compiler) storeTwoResult(node parser.Node, lhs []parser.Expr, op token.Token, flagTemp *Symbol) error {
	newDefs := 0
	assign := func(i int, l parser.Expr) error {
		ident := l.(*parser.Ident)
		if ident.Name == "_" {
			if i == 0 {
				c.emit(node, parser.OpPop)
			}
			return nil
		}
		symbol, depth, exists := c.symbolTable.Resolve(ident.Name, false)
		defined := false
		if op == token.Define {
			if depth == 0 && exists {
				// Existing name: assigned when the other name is new.
				if err := c.checkConstAssignment(node, symbol, ident.Name); err != nil {
					return err
				}
			} else {
				symbol = c.symbolTable.Define(ident.Name)
				c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls,
					len(c.currentInstructions()))
				defined = true
				newDefs++
			}
		} else {
			if !exists {
				return c.errorf(node, "unresolved reference '%s'", ident.Name)
			}
			if err := c.checkConstAssignment(node, symbol, ident.Name); err != nil {
				return err
			}
		}
		if i == 1 {
			c.loadTemp(node, flagTemp)
		}
		if !defined && symbol.DeclType != "" {
			if err := c.coerceTop(node, symbol.DeclType); err != nil {
				return err
			}
		}
		switch symbol.Scope {
		case ScopeGlobal:
			c.emit(node, parser.OpSetGlobal, symbol.Index)
		case ScopeFree:
			c.emit(node, parser.OpSetFree, symbol.Index)
		default:
			if defined && !symbol.LocalAssigned {
				c.emit(node, parser.OpDefineLocal, symbol.Index)
			} else {
				c.emit(node, parser.OpSetLocal, symbol.Index)
			}
			symbol.LocalAssigned = true
		}
		return nil
	}
	if err := assign(0, lhs[0]); err != nil {
		return err
	}
	if err := assign(1, lhs[1]); err != nil {
		return err
	}
	if op == token.Define && newDefs == 0 {
		for _, l := range lhs {
			if id, ok := l.(*parser.Ident); ok && id.Name != "_" {
				return c.errorf(node, "'%s' redeclared in this block", id.Name)
			}
		}
		return c.errorf(node, "no new variables on left side of ':='")
	}
	return nil
}

// compileRecvTwo lowers `v, ok := <-ch` / `v, ok = <-ch`. The receive pushes
// the value and the open/closed flag; the flag is parked while the value is
// stored.
func (c *Compiler) compileRecvTwo(
	node parser.Node,
	lhs []parser.Expr,
	recv *parser.UnaryExpr,
	op token.Token,
) error {
	if err := c.validateTwoResultTargets(node, lhs, op, "receive"); err != nil {
		return err
	}
	if err := c.Compile(recv.Expr); err != nil {
		return err
	}
	c.emit(node, parser.OpRecvChan2)
	flagTemp := c.newTemp()
	c.storeTemp(node, flagTemp)
	return c.storeTwoResult(node, lhs, op, flagTemp)
}

// compileIndexTwo lowers `v, ok := x[k]` / `v, ok = x[k]`. The left side and
// the index are each evaluated once; OpIndex2 pushes [value, ok].
func (c *Compiler) compileIndexTwo(
	node parser.Node,
	lhs []parser.Expr,
	index *parser.IndexExpr,
	op token.Token,
) error {
	if err := c.validateTwoResultTargets(node, lhs, op, "index"); err != nil {
		return err
	}
	if err := c.Compile(index.Expr); err != nil {
		return err
	}
	if err := c.Compile(index.Index); err != nil {
		return err
	}
	c.emit(node, parser.OpIndex2)
	flagTemp := c.newTemp()
	c.storeTemp(node, flagTemp)
	return c.storeTwoResult(node, lhs, op, flagTemp)
}

func (c *Compiler) compileAssign(
	node parser.Node,
	lhs, rhs []parser.Expr,
	op token.Token,
) error {
	numLHS, numRHS := len(lhs), len(rhs)
	if numLHS == 2 && numRHS == 1 {
		if recv, ok := rhs[0].(*parser.UnaryExpr); ok && recv.Token == token.Arrow {
			return c.compileRecvTwo(node, lhs, recv, op)
		}
		if index, ok := rhs[0].(*parser.IndexExpr); ok {
			return c.compileIndexTwo(node, lhs, index, op)
		}
	}
	if numLHS > 1 || numRHS > 1 {
		return c.compileTupleAssign(node, lhs, rhs, op)
	}
	if id, ok := lhs[0].(*parser.Ident); ok && id.Name == "_" {
		if op != token.Assign && op != token.Define {
			return c.errorf(node, "operator %s not allowed with _", op)
		}
		for _, expr := range rhs {
			if err := c.Compile(expr); err != nil {
				return err
			}
			c.emit(node, parser.OpPop)
		}
		return nil
	}

	// resolve and compile left-hand side
	ident, selectors := resolveAssignLHS(lhs[0])
	numSel := len(selectors)

	if op == token.Define && numSel > 0 {
		// using selector on new variable does not make sense
		return c.errorf(node, "operator ':=' not allowed with selector")
	}

	symbol, depth, exists := c.symbolTable.Resolve(ident, false)
	if op == token.Define {
		if depth == 0 && exists {
			if err := c.checkConstAssignment(node, symbol, ident); err != nil {
				return err
			}
			return c.errorf(node, "'%s' redeclared in this block", ident)
		}
		symbol = c.symbolTable.Define(ident)
		c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls, len(c.currentInstructions()))
	} else {
		if !exists {
			return c.errorf(node, "unresolved reference '%s'", ident)
		}
		if err := c.checkConstAssignment(node, symbol, ident); err != nil {
			return err
		}
	}

	// +=, -=, *=, /=
	var selTemps []*Symbol
	if op != token.Assign && op != token.Define {
		if numSel == 0 {
			if err := c.Compile(lhs[0]); err != nil {
				return err
			}
		} else {
			// Evaluate each selector once, then read through the base symbol.
			for _, sel := range selectors {
				if err := c.Compile(sel); err != nil {
					return err
				}
				t := c.newTemp()
				c.storeTemp(node, t)
				selTemps = append(selTemps, t)
			}
			c.loadSymbol(node, symbol)
			for _, t := range selTemps {
				c.loadTemp(node, t)
				c.emit(node, parser.OpIndex)
			}
		}
	}

	// Remember the function name for `name := func() {...}` assignments so
	// the FuncLit compiler can record plausible self-recursive calls.
	if op == token.Define && len(rhs) == 1 && len(lhs) == 1 {
		if id, ok := lhs[0].(*parser.Ident); ok {
			if _, ok := rhs[0].(*parser.FuncLit); ok {
				c.pendingFnName = id.Name
			}
		}
	}

	// compile RHSs
	for _, expr := range rhs {
		if err := c.Compile(expr); err != nil {
			return err
		}
	}

	switch op {
	case token.AddAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Add))
	case token.SubAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Sub))
	case token.MulAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Mul))
	case token.QuoAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Quo))
	case token.RemAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Rem))
	case token.AndAssign:
		c.emit(node, parser.OpBinaryOp, int(token.And))
	case token.OrAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Or))
	case token.AndNotAssign:
		c.emit(node, parser.OpBinaryOp, int(token.AndNot))
	case token.XorAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Xor))
	case token.ShlAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Shl))
	case token.ShrAssign:
		c.emit(node, parser.OpBinaryOp, int(token.Shr))
	}

	// A typed variable re-validates the value on every assignment.
	if op != token.Define && numSel == 0 && symbol.DeclType != "" {
		if err := c.coerceTop(node, symbol.DeclType); err != nil {
			return err
		}
	}

	// compile/push selector expressions for the write (right to left, matching
	// the VM's selector stack order). For compound assignments the selectors
	// were evaluated once above and are reused from temps.
	if selTemps != nil {
		for i := len(selTemps) - 1; i >= 0; i-- {
			c.loadTemp(node, selTemps[i])
		}
	} else {
		for i := numSel - 1; i >= 0; i-- {
			if err := c.Compile(selectors[i]); err != nil {
				return err
			}
		}
	}

	switch symbol.Scope {
	case ScopeGlobal:
		if numSel > 0 {
			c.emit(node, parser.OpSetSelGlobal, symbol.Index, numSel)
		} else {
			c.emit(node, parser.OpSetGlobal, symbol.Index)
		}
	case ScopeLocal:
		if numSel > 0 {
			c.emit(node, parser.OpSetSelLocal, symbol.Index, numSel)
		} else {
			if op == token.Define && !symbol.LocalAssigned {
				c.emit(node, parser.OpDefineLocal, symbol.Index)
			} else {
				c.emit(node, parser.OpSetLocal, symbol.Index)
			}
		}

		// mark the symbol as local-assigned
		symbol.LocalAssigned = true
	case ScopeFree:
		if numSel > 0 {
			c.emit(node, parser.OpSetSelFree, symbol.Index, numSel)
		} else {
			c.emit(node, parser.OpSetFree, symbol.Index)
		}
	default:
		panic(fmt.Errorf("invalid assignment variable scope: %s",
			symbol.Scope))
	}
	return nil
}

// varTypeName canonicalises and validates the type annotation of a var
// declaration. It returns the declared type name and, for `func(...) R`
// annotations, the parsed signature.
func (c *Compiler) varTypeName(node parser.Node, typ parser.Expr) (string, *parser.TypedFuncType, error) {
	if typ == nil {
		return "", nil, nil
	}
	switch t := typ.(type) {
	case *parser.TypedFuncType:
		if _, err := c.userTypeFromTypedFunc(t.String(), t); err != nil {
			return "", nil, c.errorf(node, "var: %v", err)
		}
		return t.String(), t, nil
	case *parser.Ident:
		if !c.isKnownType(t.Name) {
			return "", nil, c.errorf(node, "var: unknown type %q", t.Name)
		}
		return t.Name, nil, nil
	case *parser.ArrayType, *parser.MapType:
		name, err := typeExprName(t)
		if err != nil {
			return "", nil, c.errorf(node, "var: %v", err)
		}
		if !c.isKnownType(name) {
			return "", nil, c.errorf(node, "var: unknown type %q", name)
		}
		return name, nil, nil
	case *parser.SelectorExpr:
		name, err := typeExprName(t)
		if err != nil {
			return "", nil, c.errorf(node, "var: %v", err)
		}
		return name, nil, nil
	}
	return "", nil, c.errorf(node, "var: unsupported type expression")
}

// compileVarStmt lowers a var declaration. Every name is defined before the
// initialisers are compiled so a function literal can refer to the variable
// being declared (`var f = func() { return f() }`).
func (c *Compiler) compileVarStmt(node *parser.VarStmt) error {
	if len(node.Names) == 0 {
		return c.errorf(node, "var: missing variable name")
	}
	typeName, funcType, err := c.varTypeName(node, node.Type)
	if err != nil {
		return err
	}
	if node.Values != nil && len(node.Values) != len(node.Names) {
		return c.errorf(node, "assignment mismatch: %d variables but %d values",
			len(node.Names), len(node.Values))
	}

	symbols := make([]*Symbol, len(node.Names))
	for i, id := range node.Names {
		if id.Name == "_" {
			continue
		}
		if _, depth, exists := c.symbolTable.Resolve(id.Name, false); depth == 0 && exists {
			return c.errorf(node, "'%s' redeclared in this block", id.Name)
		}
		symbol := c.symbolTable.Define(id.Name)
		symbol.DeclType = typeName
		c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls,
			len(c.currentInstructions()))
		symbols[i] = symbol
	}

	for i, id := range node.Names {
		symbol := symbols[i]
		if node.Values == nil {
			if symbol == nil {
				continue
			}
			if err := c.compileZeroValue(node, typeName); err != nil {
				return err
			}
			c.storeSymbol(node, symbol, true)
			continue
		}

		if _, isFunc := node.Values[i].(*parser.FuncLit); isFunc && id.Name != "_" {
			c.pendingFnName = id.Name
		}
		if err := c.compileVarInitializer(node, typeName, funcType, node.Values[i]); err != nil {
			c.pendingFnName = ""
			return err
		}
		c.pendingFnName = ""

		if symbol == nil {
			c.emit(node, parser.OpPop)
			continue
		}
		c.storeSymbol(node, symbol, true)
	}
	return nil
}

// checkConstAssignment rejects writes to a constant symbol.
func (c *Compiler) checkConstAssignment(node parser.Node, symbol *Symbol, name string) error {
	if symbol != nil && symbol.IsConst {
		return c.errorf(node, "cannot assign to constant '%s'", name)
	}
	return nil
}

// compileConstStmt lowers a const declaration. Initializers are folded at
// compile time and must be literals, other constants, or unary/binary
// combinations of those.
func (c *Compiler) compileConstStmt(node *parser.ConstStmt) error {
	if len(node.Names) == 0 {
		return c.errorf(node, "const: missing name")
	}
	if len(node.Names) != len(node.Values) {
		return c.errorf(node, "const declaration mismatch: %d names but %d values",
			len(node.Names), len(node.Values))
	}

	values := make([]Object, len(node.Values))
	for i, expr := range node.Values {
		v, err := c.foldConst(expr)
		if err != nil {
			return err
		}
		values[i] = v
	}

	for i, id := range node.Names {
		if id.Name == "_" {
			continue
		}
		if _, depth, exists := c.symbolTable.Resolve(id.Name, false); depth == 0 && exists {
			return c.errorf(node, "'%s' redeclared in this block", id.Name)
		}
		symbol := c.symbolTable.Define(id.Name)
		symbol.IsConst = true
		symbol.ConstValue = values[i]
		c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls,
			len(c.currentInstructions()))
		if err := c.emitConstValue(node, values[i]); err != nil {
			return err
		}
		c.storeSymbol(node, symbol, true)
	}
	return nil
}

// emitConstValue pushes a folded constant value.
func (c *Compiler) emitConstValue(node parser.Node, v Object) error {
	switch x := v.(type) {
	case *Undefined:
		c.emit(node, parser.OpNull)
	case *Bool:
		if x.IsFalsy() {
			c.emit(node, parser.OpFalse)
		} else {
			c.emit(node, parser.OpTrue)
		}
	case *String:
		if len(x.Value) > c.stringLimit() {
			return c.error(node, ErrStringLimit)
		}
		c.emit(node, parser.OpConstant, c.addConstant(x))
	default:
		c.emit(node, parser.OpConstant, c.addConstant(v))
	}
	return nil
}

// foldConst evaluates a compile-time constant expression. The accepted surface
// is deliberately small: literals, other consts, parentheses, unary
// +,-,!,^ and binary operators over those values.
func (c *Compiler) foldConst(expr parser.Expr) (Object, error) {
	switch e := expr.(type) {
	case *parser.IntLit:
		return &Int{Value: e.Value}, nil
	case *parser.FloatLit:
		return &Float{Value: e.Value}, nil
	case *parser.StringLit:
		if len(e.Value) > c.stringLimit() {
			return nil, c.error(e, ErrStringLimit)
		}
		return &String{Value: e.Value}, nil
	case *parser.CharLit:
		return &Char{Value: e.Value}, nil
	case *parser.BoolLit:
		return boolObject(e.Value), nil
	case *parser.UndefinedLit:
		return UndefinedValue, nil
	case *parser.ParenExpr:
		return c.foldConst(e.Expr)
	case *parser.Ident:
		sym, _, ok := c.symbolTable.Resolve(e.Name, false)
		if !ok || !sym.IsConst || sym.ConstValue == nil {
			return nil, c.errorf(e, "const initializer: '%s' is not a constant", e.Name)
		}
		return sym.ConstValue, nil
	case *parser.UnaryExpr:
		v, err := c.foldConst(e.Expr)
		if err != nil {
			return nil, err
		}
		switch e.Token {
		case token.Add:
			return v, nil
		case token.Sub:
			switch x := v.(type) {
			case *Int:
				return &Int{Value: -x.Value}, nil
			case *Float:
				return &Float{Value: -x.Value}, nil
			case *Float32:
				return &Float32{Value: -x.Value}, nil
			}
			return nil, c.errorf(e, "const initializer: invalid operation: -%s", v.TypeName())
		case token.Not:
			if _, ok := v.(*Bool); ok {
				b, _ := ToBool(v)
				return boolObject(!b), nil
			}
			return nil, c.errorf(e, "const initializer: invalid operation: !%s", v.TypeName())
		case token.Xor:
			if i, ok := v.(*Int); ok {
				return &Int{Value: ^i.Value}, nil
			}
			return nil, c.errorf(e, "const initializer: invalid operation: ^%s", v.TypeName())
		}
		return nil, c.errorf(e, "const initializer: unsupported unary operator %s", e.Token)
	case *parser.BinaryExpr:
		left, err := c.foldConst(e.LHS)
		if err != nil {
			return nil, err
		}
		// Logical operators keep the VM's short-circuit value semantics (the
		// result is the last evaluated operand, not necessarily a bool).
		switch e.Token {
		case token.LAnd:
			if left.IsFalsy() {
				return left, nil
			}
			return c.foldConst(e.RHS)
		case token.LOr:
			if !left.IsFalsy() {
				return left, nil
			}
			return c.foldConst(e.RHS)
		}
		right, err := c.foldConst(e.RHS)
		if err != nil {
			return nil, err
		}
		switch e.Token {
		case token.Equal:
			return boolObject(left.Equals(right)), nil
		case token.NotEqual:
			return boolObject(!left.Equals(right)), nil
		}
		res, err := left.BinaryOp(e.Token, right)
		if err != nil {
			if err == ErrInvalidOperator {
				return nil, c.errorf(e, "const initializer: invalid operation: %s %s %s",
					left.TypeName(), e.Token.String(), right.TypeName())
			}
			return nil, c.errorf(e, "const initializer: %v", err)
		}
		if res == nil {
			return nil, c.errorf(e, "const initializer: unsupported operation %s", e.Token)
		}
		return res, nil
	}
	return nil, c.errorf(expr, "const initializer is not a constant expression")
}

// compileZeroValue emits the zero value for a declared type (undefined when
// the type has no canonical zero value).
func (c *Compiler) compileZeroValue(node parser.Node, typeName string) error {
	// A declared struct zero value is `Type({})`, which reuses the type's
	// constructor to zero-fill every field (recursively). Prefer the exact
	// UserType object this compilation emitted so instance identity matches
	// the type's own values.
	if c.knownStructs[typeName] {
		if ut, ok := c.typeObjects[typeName]; ok {
			c.emit(node, parser.OpConstant, c.addConstant(ut))
			c.emit(node, parser.OpMap, 0)
			c.emit(node, parser.OpCall, 1, 0)
			return nil
		}
		if symbol, _, ok := c.symbolTable.Resolve(typeName, false); ok {
			switch symbol.Scope {
			case ScopeGlobal:
				c.emit(node, parser.OpGetGlobal, symbol.Index)
			case ScopeLocal:
				c.emit(node, parser.OpGetLocal, symbol.Index)
			case ScopeBuiltin:
				c.emit(node, parser.OpGetBuiltin, symbol.Index)
			case ScopeFree:
				c.emit(node, parser.OpGetFree, symbol.Index)
			}
			c.emit(node, parser.OpMap, 0)
			c.emit(node, parser.OpCall, 1, 0)
			return nil
		}
	}
	// Typed collections have no constant representation: build an empty
	// container and attach its declared types through the __typed builtin.
	if isCollectionTypeName(typeName) {
		idx, ok := c.typedBuiltinIndex()
		if !ok {
			return c.errorf(node, "internal: __typed builtin not found")
		}
		c.emit(node, parser.OpGetBuiltin, idx)
		if _, _, isMap := mapTypesOf(typeName); isMap {
			c.emit(node, parser.OpMap, 0)
		} else {
			c.emit(node, parser.OpArray, 0)
		}
		c.emit(node, parser.OpConstant, c.addConstant(&String{Value: typeName}))
		c.emit(node, parser.OpCall, 2, 0)
		return nil
	}
	switch typeName {
	case "", "undefined", "any", "object":
		c.emit(node, parser.OpNull)
	case "bool":
		// Bool singletons are reached through opcodes, not constants.
		c.emit(node, parser.OpFalse)
	case "array":
		c.emit(node, parser.OpArray, 0)
	case "map":
		c.emit(node, parser.OpMap, 0)
	default:
		zero := zeroForType(typeName)
		switch zero.(type) {
		case *Undefined, *StructInstance:
			// Undefined has no constant representation, and a struct zero is
			// built by its constructor (handled above); never emit either as a
			// bytecode constant.
			c.emit(node, parser.OpNull)
		case *Array, *Map:
			// Containers are never bytecode constants; fall back to an empty
			// dynamic container.
			if _, isMap := zero.(*Map); isMap {
				c.emit(node, parser.OpMap, 0)
			} else {
				c.emit(node, parser.OpArray, 0)
			}
		default:
			c.emit(node, parser.OpConstant, c.addConstant(zero))
		}
	}
	return nil
}

// compileVarInitializer compiles one var initialiser, applying the declared
// type's validation: typed functions are wrapped by their UserType, and value
// types are checked by the hidden __coerce builtin.
func (c *Compiler) compileVarInitializer(node parser.Node, typeName string, funcType *parser.TypedFuncType, expr parser.Expr) error {
	if funcType != nil {
		ut, err := c.userTypeFromTypedFunc(funcType.String(), funcType)
		if err != nil {
			return c.errorf(node, "var: %v", err)
		}
		c.emit(node, parser.OpConstant, c.addConstant(ut))
		if err := c.Compile(expr); err != nil {
			return err
		}
		c.emit(node, parser.OpCall, 1, 0)
		return nil
	}
	if typeName == "" {
		return c.Compile(expr)
	}
	return c.compileCoerced(node, typeName, expr)
}

// coerceBuiltinIndex returns the builtin-table index of __coerce.
func (c *Compiler) coerceBuiltinIndex() (int, bool) {
	symbol, _, ok := c.symbolTable.Resolve("__coerce", false)
	if !ok {
		return 0, false
	}
	return symbol.Index, true
}

// coerceTop validates the value currently on top of the stack against
// typeName and leaves the coerced value in its place. It is used on assignment
// paths whose value has already been computed (typed assignment, receive,
// select).
func (c *Compiler) coerceTop(node parser.Node, typeName string) error {
	idx, ok := c.coerceBuiltinIndex()
	if !ok {
		return c.errorf(node, "internal: __coerce builtin not found")
	}
	t := c.newTemp()
	c.storeTemp(node, t)
	c.emit(node, parser.OpGetBuiltin, idx)
	c.emit(node, parser.OpConstant, c.addConstant(&String{Value: typeName}))
	c.loadTemp(node, t)
	c.emit(node, parser.OpCall, 2, 0)
	return nil
}

// typedBuiltinIndex returns the builtin-table index of __typed.
func (c *Compiler) typedBuiltinIndex() (int, bool) {
	symbol, _, ok := c.symbolTable.Resolve("__typed", false)
	if !ok {
		return 0, false
	}
	return symbol.Index, true
}

// emitTypedLiteralPrefix pushes the __typed builtin and, for a typed literal,
// the canonical collection type name. It is a no-op for dynamic literals.
func (c *Compiler) emitTypedLiteralPrefix(node parser.Node, typ parser.Expr) error {
	if typ == nil {
		return nil
	}
	idx, ok := c.typedBuiltinIndex()
	if !ok {
		return c.errorf(node, "internal: __typed builtin not found")
	}
	typeName, err := typeExprName(typ)
	if err != nil {
		return c.errorf(node, "typed literal: %v", err)
	}
	if !c.isKnownType(typeName) {
		return c.errorf(node, "typed literal: unknown type %q", typeName)
	}
	c.emit(node, parser.OpGetBuiltin, idx)
	return nil
}

// emitTypedLiteralSuffix validates the collection on top of the stack against
// the literal's declared type. The pushed builtin, the collection and its type
// name are consumed by the call.
func (c *Compiler) emitTypedLiteralSuffix(node parser.Node, typ parser.Expr) error {
	if typ == nil {
		return nil
	}
	typeName, err := typeExprName(typ)
	if err != nil {
		return c.errorf(node, "typed literal: %v", err)
	}
	c.emit(node, parser.OpConstant, c.addConstant(&String{Value: typeName}))
	c.emit(node, parser.OpCall, 2, 0)
	return nil
}

// compileCoerced compiles expr and validates/coerces its value against
// typeName via the hidden __coerce builtin.
func (c *Compiler) compileCoerced(node parser.Node, typeName string, expr parser.Expr) error {
	idx, ok := c.coerceBuiltinIndex()
	if !ok {
		return c.errorf(node, "internal: __coerce builtin not found")
	}
	c.emit(node, parser.OpGetBuiltin, idx)
	c.emit(node, parser.OpConstant, c.addConstant(&String{Value: typeName}))
	if err := c.Compile(expr); err != nil {
		return err
	}
	c.emit(node, parser.OpCall, 2, 0)
	return nil
}

// storeSymbol stores the stack top into a symbol. define selects DefineLocal
// for locals that have not been assigned yet.
func (c *Compiler) storeSymbol(node parser.Node, symbol *Symbol, define bool) {
	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpSetGlobal, symbol.Index)
	case ScopeLocal:
		if define && !symbol.LocalAssigned {
			c.emit(node, parser.OpDefineLocal, symbol.Index)
		} else {
			c.emit(node, parser.OpSetLocal, symbol.Index)
		}
		symbol.LocalAssigned = true
	case ScopeFree:
		c.emit(node, parser.OpSetFree, symbol.Index)
	default:
		panic(fmt.Errorf("invalid assignment variable scope: %s", symbol.Scope))
	}
}

// compileImport emits the value of a module on the stack. It is shared by the
// expression form `import("x")` and the declaration form `import "x"`.
func (c *Compiler) compileImport(node parser.Node, moduleName string) error {
	if moduleName == "" {
		return c.errorf(node, "empty module name")
	}

	if mod := c.modules.Get(moduleName); mod != nil {
		v, err := mod.Import(moduleName)
		if err != nil {
			return err
		}

		switch v := v.(type) {
		case []byte: // module written in rumo
			compiled, err := c.compileModule(node, moduleName, v, false)
			if err != nil {
				return err
			}
			c.emit(node, parser.OpConstant, c.addConstant(compiled))
			c.emit(node, parser.OpCall, 0, 0)
		case Object: // builtin module
			c.emit(node, parser.OpConstant, c.addConstant(v))
		default:
			panic(fmt.Errorf("invalid import value type: %T", v))
		}
		return nil
	}

	if !c.allowFileImport {
		return c.errorf(node, "module '%s' not found", moduleName)
	}

	if filepath.IsAbs(moduleName) {
		return c.errorf(node, "absolute file imports are not allowed: %s", moduleName)
	}
	if !strings.HasSuffix(moduleName, ".rumo") {
		moduleName += ".rumo"
	}

	modulePath, err := filepath.Abs(filepath.Join(c.importDir, moduleName))
	if err != nil {
		return c.errorf(node, "module file path error: %s", err.Error())
	}
	if c.importBase != "" {
		importAllowed, err := isPathWithinBase(c.importBase, modulePath)
		if err != nil {
			return c.errorf(node, "module file path error: %s", err.Error())
		}
		if !importAllowed {
			return c.errorf(node, "module file path escapes import root: %s", moduleName)
		}
	}

	moduleSrc, err := c.fsReadFile(modulePath)
	if err != nil {
		return c.errorf(node, "module file read error: %s", err.Error())
	}

	compiled, err := c.compileModule(node, modulePath, moduleSrc, true)
	if err != nil {
		return err
	}
	c.emit(node, parser.OpConstant, c.addConstant(compiled))
	c.emit(node, parser.OpCall, 0, 0)
	return nil
}

// importBindingName returns the identifier bound by an import declaration:
// the explicit alias, or the module path's last component (without a .rumo
// suffix).
func importBindingName(node *parser.ImportStmt) (string, error) {
	if node.Alias != nil {
		return node.Alias.Name, nil
	}
	name := node.ModuleName
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSuffix(name, ".rumo")
	if name == "" || !isImportIdent(name) {
		return "", fmt.Errorf("cannot derive a variable name from module path %q; use an explicit alias", node.ModuleName)
	}
	return name, nil
}

// isImportIdent reports whether name can be bound as a script identifier.
func isImportIdent(name string) bool {
	for i, r := range name {
		switch {
		case r == '_':
		case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z':
		case '0' <= r && r <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return name != ""
}

// compileEmbed handles //embed directive statements. It resolves glob patterns,
// reads file contents at compile time, and emits a constant for the result.
// Supported placeholder types on the RHS of the := statement:
//
//	""          → single file embedded as string
//	bytes("")   → single file embedded as bytes
//	{}          → multiple files embedded as map[string]string
//	bytes({})   → multiple files embedded as map[string]bytes
func (c *Compiler) compileEmbed(node *parser.EmbedStmt) error {
	if c.importDir == "" {
		return c.errorf(node, "embed: file embed is not available (no source directory)")
	}
	if len(node.Patterns) == 0 {
		return c.errorf(node, "embed: no patterns specified")
	}
	if len(node.Assign.LHS) != 1 {
		return c.errorf(node, "embed: exactly one variable must be on the left-hand side")
	}
	if len(node.Assign.RHS) != 1 {
		return c.errorf(node, "embed: exactly one expression must be on the right-hand side")
	}

	// Determine desired output type from the RHS placeholder expression.
	type embedKind int
	const (
		embedString    embedKind = iota // single file as string
		embedBytes                      // single file as bytes
		embedMapString                  // multi-file as map[string]string
		embedMapBytes                   // multi-file as map[string]bytes
	)

	var kind embedKind
	rhs := node.Assign.RHS[0]
	switch rhs := rhs.(type) {
	case *parser.StringLit:
		// x := ""
		kind = embedString
	case *parser.MapLit:
		// x := {}
		if len(rhs.Elements) != 0 {
			return c.errorf(node, "embed: map placeholder must be empty ({})")
		}
		kind = embedMapString
	case *parser.CallExpr:
		// x := bytes("") or x := bytes({})
		fn, ok := rhs.Func.(*parser.Ident)
		if !ok || fn.Name != "bytes" {
			return c.errorf(node, "embed: unsupported placeholder expression; use \"\", bytes(\"\"), {}, or bytes({})")
		}
		if len(rhs.Args) != 1 {
			return c.errorf(node, "embed: bytes() placeholder must have exactly one argument")
		}
		switch rhs.Args[0].(type) {
		case *parser.StringLit:
			kind = embedBytes
		case *parser.MapLit:
			kind = embedMapBytes
		default:
			return c.errorf(node, "embed: bytes() placeholder argument must be \"\" or {}")
		}
	default:
		return c.errorf(node, "embed: unsupported placeholder expression; use \"\", bytes(\"\"), {}, or bytes({})")
	}

	// Resolve glob patterns.
	var matchedPaths []string
	for _, pattern := range node.Patterns {
		var globPattern string
		if filepath.IsAbs(pattern) {
			return c.errorf(node, "embed: absolute paths are not allowed: %s", pattern)
		}
		globPattern = filepath.Join(c.importDir, filepath.FromSlash(pattern))
		matches, err := c.fsGlob(globPattern)
		if err != nil {
			return c.errorf(node, "embed: invalid glob pattern %q: %s", pattern, err.Error())
		}
		if len(matches) == 0 {
			return c.errorf(node, "embed: no files matched pattern %q", pattern)
		}
		matchedPaths = append(matchedPaths, matches...)
	}

	// Security: verify every matched embed path is within importBase so that
	// patterns like "../../etc/passwd" cannot read files outside the root.
	if c.importBase != "" {
		for _, path := range matchedPaths {
			allowed, err := isPathWithinBase(c.importBase, path)
			if err != nil {
				return c.errorf(node, "embed: file path error: %s", err.Error())
			}
			if !allowed {
				return c.errorf(node, "embed: file path escapes import root: %s", path)
			}
		}
	}

	// For single-file embeds require exactly one match; for multi-file embeds
	// build a Map. In both cases record each file in c.embeds.
	if kind == embedString || kind == embedBytes {
		if len(matchedPaths) != 1 {
			return c.errorf(node, "embed: single-file embed matched %d files (expected 1)", len(matchedPaths))
		}
		data, err := c.fsReadFile(matchedPaths[0])
		if err != nil {
			return c.errorf(node, "embed: failed to read file %q: %s", matchedPaths[0], err.Error())
		}
		var obj Object
		if kind == embedString {
			if len(data) > c.stringLimit() {
				return c.error(node, ErrStringLimit)
			}
			obj = &String{Value: string(data)}
		} else {
			if len(data) > c.bytesLimit() {
				return c.error(node, ErrBytesLimit)
			}
			obj = &Bytes{Value: data}
		}
		// Record embed metadata.
		rel, _ := filepath.Rel(c.importDir, matchedPaths[0])
		rel = filepath.ToSlash(rel)
		c.embeds = append(c.embeds, EmbedFile{Name: rel, Size: len(data)})
		c.emit(node, parser.OpConstant, c.addConstant(obj))
	} else {
		// Multi-file embed: build a Map constant.
		mapObj := &Map{Value: make(map[string]Object, len(matchedPaths))}
		for _, path := range matchedPaths {
			data, err := c.fsReadFile(path)
			if err != nil {
				return c.errorf(node, "embed: failed to read file %q: %s", path, err.Error())
			}
			// Use the path relative to importDir as the map key.
			rel, err := filepath.Rel(c.importDir, path)
			if err != nil {
				rel = path
			}
			rel = filepath.ToSlash(rel) // normalize to forward slashes
			var valObj Object
			if kind == embedMapString {
				if len(data) > c.stringLimit() {
					return c.error(node, ErrStringLimit)
				}
				valObj = &String{Value: string(data)}
			} else {
				if len(data) > c.bytesLimit() {
					return c.error(node, ErrBytesLimit)
				}
				valObj = &Bytes{Value: data}
			}
			mapObj.Value[rel] = valObj
			// Record embed metadata.
			c.embeds = append(c.embeds, EmbedFile{Name: rel, Size: len(data)})
		}
		c.emit(node, parser.OpConstant, c.addConstant(mapObj))
	}

	// Now define and assign the LHS variable (reuse the logic from compileAssign).
	ident, _ := resolveAssignLHS(node.Assign.LHS[0])
	_, depth, exists := c.symbolTable.Resolve(ident, false)
	if depth == 0 && exists {
		return c.errorf(node, "'%s' redeclared in this block", ident)
	}
	symbol := c.symbolTable.Define(ident)
	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpSetGlobal, symbol.Index)
	case ScopeLocal:
		c.emit(node, parser.OpDefineLocal, symbol.Index)
		symbol.LocalAssigned = true
	default:
		panic(fmt.Errorf("embed: unexpected symbol scope: %s", symbol.Scope))
	}
	return nil
}

// collectTypeNames records type declarations before lowering so forward
// references in field/parameter types can be validated.
func (c *Compiler) collectTypeNames(file *parser.File) {
	for _, stmt := range file.Stmts {
		if ts, ok := stmt.(*parser.TypeStmt); ok && ts.Name != nil {
			c.knownTypes[ts.Name.Name] = true
			if st, isStruct := ts.Type.(*parser.StructType); isStruct {
				c.knownStructs[ts.Name.Name] = true
				c.structFieldCount[ts.Name.Name] = structFieldCount(st)
			}
		}
	}
}

// collectFuncNames pre-declares every top-level named function so that a body
// may reference a function declared later in the file (mutual recursion).
// compileFuncDecl consumes the pre-declared symbol instead of defining a new
// one; a second declaration of the same name still reports a redeclaration.
func (c *Compiler) collectFuncNames(file *parser.File) {
	for _, stmt := range file.Stmts {
		fd, ok := stmt.(*parser.FuncDeclStmt)
		if !ok || fd.Name == nil || fd.Name.Name == "" {
			continue
		}
		name := fd.Name.Name
		if _, depth, exists := c.symbolTable.Resolve(name, false); depth == 0 && exists {
			// Already a variable/builtin/type with this name; the declaration
			// itself will report the redeclaration.
			continue
		}
		c.predeclaredFuncs[name] = c.symbolTable.Define(name)
	}
}

// compileStructLit lowers `Point{x: 1, y: 2}` to the existing constructor call
// `Point({x: 1, y: 2})`, reusing UserType.callStruct for field validation,
// unknown-field rejection and zero-filling. Only declared struct types are
// accepted; anything else is a compile error.
// compileCollectionAliasLit lowers a literal for a named collection type
// (`type Names []string`): `Names{"a"}` is the array form and `Names{a: 1}`
// the map form, both routed through the type's constructor so the element
// types are validated and recorded.
func (c *Compiler) compileCollectionAliasLit(node *parser.StructLit, name string) error {
	symbol, _, ok := c.symbolTable.Resolve(name, false)
	if !ok {
		return c.errorf(node, "unresolved reference '%s'", name)
	}
	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpGetGlobal, symbol.Index)
	case ScopeLocal:
		c.emit(node, parser.OpGetLocal, symbol.Index)
	case ScopeBuiltin:
		c.emit(node, parser.OpGetBuiltin, symbol.Index)
	case ScopeFree:
		c.emit(node, parser.OpGetFree, symbol.Index)
	default:
		return c.errorf(node, "invalid symbol scope: %s", symbol.Scope)
	}

	if node.Positional {
		for _, elt := range node.Elements {
			if err := c.Compile(elt.Value); err != nil {
				return err
			}
		}
		c.emit(node, parser.OpArray, len(node.Elements))
		c.emit(node, parser.OpCall, 1, 0)
		return nil
	}

	for _, elt := range node.Elements {
		if elt.KeyExpr != nil {
			return c.errorf(elt, "map literal key must be an identifier or string, got %q", elt.KeyExpr.String())
		}
		if len(elt.Key) > c.stringLimit() {
			return c.error(elt, ErrStringLimit)
		}
		c.emit(elt, parser.OpConstant, c.addConstant(&String{Value: elt.Key}))
		if err := c.Compile(elt.Value); err != nil {
			return err
		}
	}
	c.emit(node, parser.OpMap, len(node.Elements)*2)
	c.emit(node, parser.OpCall, 1, 0)
	return nil
}

func (c *Compiler) compileStructLit(node *parser.StructLit) error {
	name := node.TypeName.Name
	if !c.knownTypes[name] {
		return c.errorf(node, "unresolved type '%s'", name)
	}
	if !c.knownStructs[name] {
		// A named collection type accepts the same literal form: positional
		// elements are the array form, keyed elements the map form. The
		// constructor validates and adopts the value.
		if ut, ok := c.typeObjects[name]; ok && ut.Kind == UserTypeValue &&
			isCollectionTypeName(ut.Underlying) {
			return c.compileCollectionAliasLit(node, name)
		}
		return c.errorf(node, "type '%s' is not a struct type", name)
	}
	symbol, _, ok := c.symbolTable.Resolve(name, false)
	if !ok {
		return c.errorf(node, "unresolved reference '%s'", name)
	}

	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpGetGlobal, symbol.Index)
	case ScopeLocal:
		c.emit(node, parser.OpGetLocal, symbol.Index)
	case ScopeBuiltin:
		c.emit(node, parser.OpGetBuiltin, symbol.Index)
	case ScopeFree:
		c.emit(node, parser.OpGetFree, symbol.Index)
	default:
		return c.errorf(node, "invalid symbol scope: %s", symbol.Scope)
	}

	if node.Positional {
		// Positional literals must supply every field (a skipped field would
		// otherwise be silently zero-filled); the constructor call keeps its
		// zero-filling behaviour.
		if want, known := c.structFieldCount[name]; known && len(node.Elements) != want {
			return c.errorf(node, "struct literal for %s wants %d values, got %d",
				name, want, len(node.Elements))
		}
		for _, elt := range node.Elements {
			if err := c.Compile(elt.Value); err != nil {
				return err
			}
		}
		c.emit(node, parser.OpCall, len(node.Elements), 0)
		return nil
	}

	for _, elt := range node.Elements {
		if elt.KeyExpr != nil {
			return c.errorf(elt, "struct literal field name must be an identifier or string, got %q", elt.KeyExpr.String())
		}
		if len(elt.Key) > c.stringLimit() {
			return c.error(node, ErrStringLimit)
		}
		c.emit(elt, parser.OpConstant, c.addConstant(&String{Value: elt.Key}))
		if err := c.Compile(elt.Value); err != nil {
			return err
		}
	}
	c.emit(node, parser.OpMap, len(node.Elements)*2)
	c.emit(node, parser.OpCall, 1, 0)
	return nil
}

func (c *Compiler) compileLogical(node *parser.BinaryExpr) error {
	// left side term
	if err := c.Compile(node.LHS); err != nil {
		return err
	}

	// jump position
	var jumpPos int
	if node.Token == token.LAnd {
		jumpPos = c.emit(node, parser.OpAndJump, 0)
	} else {
		jumpPos = c.emit(node, parser.OpOrJump, 0)
	}

	// right side term
	if err := c.Compile(node.RHS); err != nil {
		return err
	}

	c.changeOperand(jumpPos, len(c.currentInstructions()))
	return nil
}

// compileFuncDecl lowers `func NAME(params) { body }` to the same instruction
// sequence as `NAME := func(params) { body }`: define the symbol before
// compiling the literal, then store the resulting closure. The FuncLit
// compiler's free-symbol machinery makes recursion and mutual recursion work
// for nested declarations just like the `:=` form.
func (c *Compiler) compileFuncDecl(node *parser.FuncDeclStmt) error {
	name := node.Name.Name

	var symbol *Symbol
	if pre, ok := c.predeclaredFuncs[name]; ok {
		delete(c.predeclaredFuncs, name)
		symbol = pre
	} else {
		if _, depth, exists := c.symbolTable.Resolve(name, false); depth == 0 && exists {
			return c.errorf(node, "'%s' redeclared in this block", name)
		}
		symbol = c.symbolTable.Define(name)
	}
	if symbol == nil {
		return c.errorf(node, "internal: missing pre-declared function '%s'", name)
	}
	c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls,
		len(c.currentInstructions()))

	// Drive self-recursion detection and the defer/TCO warning exactly as the
	// `name := func` assignment path does.
	c.pendingFnName = name
	err := c.Compile(&parser.FuncLit{Type: node.Type, Typed: node.Typed, Body: node.Body})
	c.pendingFnName = ""
	if err != nil {
		return err
	}

	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpSetGlobal, symbol.Index)
	case ScopeLocal:
		if symbol.LocalAssigned {
			c.emit(node, parser.OpSetLocal, symbol.Index)
		} else {
			c.emit(node, parser.OpDefineLocal, symbol.Index)
		}
		symbol.LocalAssigned = true
	default:
		return c.errorf(node, "unexpected symbol scope: %s", symbol.Scope)
	}
	return nil
}

// compileMethodDecl registers a method on its receiver type. The body is
// compiled as a function whose first parameter is the receiver; registration
// happens at run time (through the hidden __method builtin) so it is shared by
// clones and survives bytecode round-trips without codec changes.
func (c *Compiler) compileMethodDecl(node *parser.MethodDeclStmt) error {
	typeName, err := typeExprName(node.RecvType)
	if err != nil {
		return c.errorf(node, "method receiver: %v", err)
	}
	ut, ok := c.typeObjects[typeName]
	if !ok {
		return c.errorf(node, "method receiver type '%s' must be declared before the method", typeName)
	}
	if ut.Kind != UserTypeStruct {
		return c.errorf(node, "methods are only supported on struct types, not '%s'", typeName)
	}
	name := node.Name.Name
	for _, f := range ut.Fields {
		if f == name {
			return c.errorf(node, "method '%s' collides with a field of type '%s'", name, typeName)
		}
	}
	if c.declaredMethods[typeName] == nil {
		c.declaredMethods[typeName] = make(map[string]bool)
	}
	if c.declaredMethods[typeName][name] {
		return c.errorf(node, "method '%s' already declared for type '%s'", name, typeName)
	}
	c.declaredMethods[typeName][name] = true

	// The compiled function takes the receiver followed by the declared params.
	params := &parser.IdentList{
		LParen:  node.Type.Params.LParen,
		RParen:  node.Type.Params.RParen,
		VarArgs: node.Type.Params.VarArgs,
	}
	params.List = append(params.List, node.Recv)
	params.List = append(params.List, node.Type.Params.List...)
	fnType := &parser.FuncType{FuncPos: node.FuncPos, Params: params}

	var typedSig *parser.TypedFuncType
	if node.Typed != nil {
		recvParam := &parser.FuncParam{
			Name: node.Recv,
			Type: &parser.Ident{Name: typeName, NamePos: node.RecvType.Pos()},
		}
		t := *node.Typed
		t.Params = append([]*parser.FuncParam{recvParam}, t.Params...)
		typedSig = &t
	}

	idxSym, _, ok := c.symbolTable.Resolve("__method", false)
	if !ok {
		return c.errorf(node, "internal: __method builtin not found")
	}
	symbol, _, ok := c.symbolTable.Resolve(typeName, false)
	if !ok {
		return c.errorf(node, "unresolved receiver type '%s'", typeName)
	}

	c.emit(node, parser.OpGetBuiltin, idxSym.Index)
	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpGetGlobal, symbol.Index)
	case ScopeLocal:
		c.emit(node, parser.OpGetLocal, symbol.Index)
	case ScopeBuiltin:
		c.emit(node, parser.OpGetBuiltin, symbol.Index)
	case ScopeFree:
		c.emit(node, parser.OpGetFree, symbol.Index)
	default:
		return c.errorf(node, "invalid receiver type scope: %s", symbol.Scope)
	}
	c.emit(node, parser.OpConstant, c.addConstant(&String{Value: name}))
	if err := c.Compile(&parser.FuncLit{Type: fnType, Typed: typedSig, Body: node.Body}); err != nil {
		return err
	}
	c.emit(node, parser.OpCall, 3, 0)
	c.emit(node, parser.OpPop)
	return nil
}

func (c *Compiler) compileForStmt(stmt *parser.ForStmt) error {
	c.symbolTable = c.symbolTable.Fork(true)
	defer func() {
		c.symbolTable = c.symbolTable.Parent(false)
	}()

	// init statement
	if stmt.Init != nil {
		if err := c.Compile(stmt.Init); err != nil {
			return err
		}
	}

	// pre-condition position
	preCondPos := len(c.currentInstructions())

	// condition expression
	postCondPos := -1
	if stmt.Cond != nil {
		if err := c.Compile(stmt.Cond); err != nil {
			return err
		}
		// condition jump position
		postCondPos = c.emit(stmt, parser.OpJumpFalsy, 0)
	}

	// enter loop
	loop := c.enterLoop()

	// body statement
	if err := c.Compile(stmt.Body); err != nil {
		c.leaveLoop()
		return err
	}

	c.leaveLoop()

	// post-body position
	postBodyPos := len(c.currentInstructions())

	// post statement
	if stmt.Post != nil {
		if err := c.Compile(stmt.Post); err != nil {
			return err
		}
	}

	// back to condition
	c.emit(stmt, parser.OpJump, preCondPos)

	// post-statement position
	postStmtPos := len(c.currentInstructions())
	if postCondPos >= 0 {
		c.changeOperand(postCondPos, postStmtPos)
	}

	// update all break/continue jump positions
	for _, pos := range loop.Breaks {
		c.changeOperand(pos, postStmtPos)
	}
	for _, pos := range loop.Continues {
		c.changeOperand(pos, postBodyPos)
	}
	return nil
}

// iterLoopVars describes the loop variables bound by an iterator-based loop.
// A nil identifier means the position is not bound.
type iterLoopVars struct {
	key    *parser.Ident
	value  *parser.Ident
	define bool // true for := (declare), false for = (reassign outer variables)
}

// compileIterFor lowers an iterator-based loop. Both `for k, v in xs` and the
// Go-style range forms compile to:
//
//	for :it := iterator(iterable); :it.next(); {
//	    k, v := :it.key()/:it.value()
//	    ... body ...
//	}
//
// ":it" is a local variable that cannot collide with user identifiers because
// ':' is not allowed in variable names.
func (c *Compiler) compileIterFor(
	node parser.Node,
	iterable parser.Expr,
	vars iterLoopVars,
	body *parser.BlockStmt,
) error {
	c.symbolTable = c.symbolTable.Fork(true)
	defer func() {
		c.symbolTable = c.symbolTable.Parent(false)
	}()

	// init: :it = iterator(iterable)
	itSymbol := c.symbolTable.Define(":it")
	if err := c.Compile(iterable); err != nil {
		return err
	}
	c.emit(node, parser.OpIteratorInit)
	if itSymbol.Scope == ScopeGlobal {
		c.emit(node, parser.OpSetGlobal, itSymbol.Index)
	} else {
		c.emit(node, parser.OpDefineLocal, itSymbol.Index)
	}

	loadIter := func() {
		if itSymbol.Scope == ScopeGlobal {
			c.emit(node, parser.OpGetGlobal, itSymbol.Index)
		} else {
			c.emit(node, parser.OpGetLocal, itSymbol.Index)
		}
	}

	// pre-condition position
	preCondPos := len(c.currentInstructions())

	// condition: :it.hasMore()
	loadIter()
	c.emit(node, parser.OpIteratorNext)

	// condition jump position
	postCondPos := c.emit(node, parser.OpJumpFalsy, 0)

	// enter loop
	loop := c.enterLoop()

	// bind one loop variable from the iterator key or value.
	bind := func(id *parser.Ident, op parser.Opcode) error {
		if id == nil || id.Name == "_" {
			return nil
		}
		var symbol *Symbol
		if vars.define {
			symbol = c.symbolTable.Define(id.Name)
		} else {
			var ok bool
			symbol, _, ok = c.symbolTable.Resolve(id.Name, false)
			if !ok {
				return c.errorf(id, "unresolved reference '%s'", id.Name)
			}
			if err := c.checkConstAssignment(node, symbol, id.Name); err != nil {
				return err
			}
		}
		loadIter()
		c.emit(node, op)
		switch symbol.Scope {
		case ScopeGlobal:
			c.emit(node, parser.OpSetGlobal, symbol.Index)
		case ScopeFree:
			c.emit(node, parser.OpSetFree, symbol.Index)
		default:
			if vars.define && !symbol.LocalAssigned {
				c.emit(node, parser.OpDefineLocal, symbol.Index)
			} else {
				c.emit(node, parser.OpSetLocal, symbol.Index)
			}
			symbol.LocalAssigned = true
		}
		return nil
	}

	if err := bind(vars.key, parser.OpIteratorKey); err != nil {
		c.leaveLoop()
		return err
	}
	if err := bind(vars.value, parser.OpIteratorValue); err != nil {
		c.leaveLoop()
		return err
	}

	// body statement
	if err := c.Compile(body); err != nil {
		c.leaveLoop()
		return err
	}

	c.leaveLoop()

	// post-body position
	postBodyPos := len(c.currentInstructions())

	// back to condition
	c.emit(node, parser.OpJump, preCondPos)

	// post-statement position
	postStmtPos := len(c.currentInstructions())
	c.changeOperand(postCondPos, postStmtPos)

	// update all break/continue jump positions
	for _, pos := range loop.Breaks {
		c.changeOperand(pos, postStmtPos)
	}
	for _, pos := range loop.Continues {
		c.changeOperand(pos, postBodyPos)
	}
	return nil
}

func (c *Compiler) compileForInStmt(stmt *parser.ForInStmt) error {
	return c.compileIterFor(stmt, stmt.Iterable,
		iterLoopVars{key: stmt.Key, value: stmt.Value, define: true}, stmt.Body)
}

func (c *Compiler) compileForRangeStmt(stmt *parser.ForRangeStmt) error {
	return c.compileIterFor(stmt, stmt.Iterable,
		iterLoopVars{key: stmt.Key, value: stmt.Value, define: stmt.Tok != token.Assign},
		stmt.Body)
}

func (c *Compiler) checkCyclicImports(node parser.Node, modulePath string) error {
	if c.modulePath == modulePath {
		return c.errorf(node, "cyclic module import: %s", modulePath)
	} else if c.parent != nil {
		return c.parent.checkCyclicImports(node, modulePath)
	}
	return nil
}

func (c *Compiler) compileModule(
	node parser.Node,
	modulePath string,
	src []byte,
	isFile bool,
) (*CompiledFunction, error) {
	if err := c.checkCyclicImports(node, modulePath); err != nil {
		return nil, err
	}

	compiledModule, exists := c.loadCompiledModule(modulePath)
	if exists {
		return compiledModule, nil
	}

	// Use a display name relative to the entrypoint directory (importEntryDir) for
	// portable, user-facing paths in the FileSet.  Fall back to importBase when
	// importEntryDir has not been set (e.g. standalone Compiler usage without Script).
	// We allow ".." in display paths (e.g. "../cli/one.rumo") because the security
	// containment check above already verified the path is within importBase; the
	// display name only needs to avoid leaking absolute OS paths.
	displayPath := modulePath
	displayBase := c.importEntryDir
	if displayBase == "" {
		displayBase = c.importBase
	}
	if displayBase != "" {
		if rel, err := filepath.Rel(displayBase, modulePath); err == nil {
			displayPath = rel
		}
	}

	modFile := c.file.Set().AddFile(displayPath, -1, len(src))
	p := parser.NewParser(modFile, src, nil)
	file, err := p.ParseFile()
	if err != nil {
		return nil, err
	}

	// inherit builtin functions
	symbolTable := NewSymbolTable()
	for _, sym := range c.symbolTable.BuiltinSymbols() {
		symbolTable.DefineBuiltin(sym.Index, sym.Name)
	}

	// no global scope for the module
	symbolTable = symbolTable.Fork(false)

	// compile module
	moduleCompiler := c.fork(modFile, modulePath, symbolTable, isFile)
	if err := moduleCompiler.Compile(file); err != nil {
		return nil, err
	}

	// code optimization
	moduleCompiler.optimizeFunc(node)
	compiledFunc := moduleCompiler.Bytecode().MainFunction
	compiledFunc.NumLocals = symbolTable.MaxSymbols()
	compiledFunc.ModulePath = modulePath
	c.storeCompiledModule(modulePath, compiledFunc)
	return compiledFunc, nil
}

func (c *Compiler) loadCompiledModule(modulePath string) (mod *CompiledFunction, ok bool) {
	if c.parent != nil {
		return c.parent.loadCompiledModule(modulePath)
	}
	mod, ok = c.compiledModules[modulePath]
	return
}

func (c *Compiler) storeCompiledModule(modulePath string, module *CompiledFunction) {
	if c.parent != nil {
		c.parent.storeCompiledModule(modulePath, module)
	}
	c.compiledModules[modulePath] = module
}

func (c *Compiler) enterLoop() *loop {
	loop := &loop{ContinueAllowed: true, Label: c.pendingLoopLabel}
	c.pendingLoopLabel = ""
	c.loops = append(c.loops, loop)
	c.loopIndex++
	if c.trace != nil {
		c.printTrace("LOOPE", c.loopIndex)
	}
	return loop
}

func (c *Compiler) leaveLoop() {
	if c.trace != nil {
		c.printTrace("LOOPL", c.loopIndex)
	}
	c.loops = c.loops[:len(c.loops)-1]
	c.loopIndex--
}

func (c *Compiler) currentLoop() *loop {
	if c.loopIndex >= 0 {
		return c.loops[c.loopIndex]
	}
	return nil
}

// currentContinueLoop returns the nearest real loop; switch/select break
// frames are skipped so `continue` reaches an enclosing loop.
func (c *Compiler) currentContinueLoop() *loop {
	for i := c.loopIndex; i >= 0; i-- {
		if c.loops[i].ContinueAllowed {
			return c.loops[i]
		}
	}
	return nil
}

// findLoop returns the nearest loop-like context with the given label. When
// forContinue is true, switch/select frames (break-only) are skipped.
func (c *Compiler) findLoop(label string, forContinue bool) *loop {
	for i := c.loopIndex; i >= 0; i-- {
		l := c.loops[i]
		if l.Label != label {
			continue
		}
		if forContinue && !l.ContinueAllowed {
			continue
		}
		return l
	}
	return nil
}

func (c *Compiler) enterSwitch() *switchCtx {
	sw := &switchCtx{}
	c.switches = append(c.switches, sw)
	return sw
}

func (c *Compiler) leaveSwitch() {
	c.switches = c.switches[:len(c.switches)-1]
}

func (c *Compiler) currentSwitch() *switchCtx {
	if n := len(c.switches); n > 0 {
		return c.switches[n-1]
	}
	return nil
}

// compileSwitchStmt compiles a switch statement using only existing opcodes
// (OpEqual, OpJumpFalsy, OpJump). Each case is auto-break (no implicit
// fallthrough); explicit `fallthrough` jumps to the next clause's body, and
// `break` exits the switch (handled via the loop break stack).
func (c *Compiler) compileSwitchStmt(node *parser.SwitchStmt) error {
	// Outer scope for Init.
	c.symbolTable = c.symbolTable.Fork(true)
	defer func() {
		c.symbolTable = c.symbolTable.Parent(false)
	}()

	if node.Init != nil {
		if err := c.Compile(node.Init); err != nil {
			return err
		}
	}

	hasTag := node.Tag != nil
	var tagSym *Symbol
	if hasTag {
		if err := c.Compile(node.Tag); err != nil {
			return err
		}
		tagSym = c.newTemp()
		c.storeTemp(node, tagSym)
	}

	// Separate clauses into cases and an optional default.
	clauses := node.Body.Stmts
	var defaultClause *parser.CaseClause
	defaultIdx := -1
	for i, st := range clauses {
		cc, ok := st.(*parser.CaseClause)
		if !ok {
			return c.errorf(st, "non-case statement in switch body")
		}
		if cc.List == nil {
			if defaultClause != nil {
				return c.errorf(cc, "multiple default clauses in switch")
			}
			defaultClause = cc
			defaultIdx = i
		}
	}

	// Use the existing loop stack so `break` inside switch works without any
	// VM/compiler changes. We reject `continue` collected on this frame.
	br := c.enterLoop()
	br.ContinueAllowed = false
	sw := c.enterSwitch()

	// Build an ordered list of non-default cases (preserving textual order)
	// plus the default at the end.
	type caseInfo struct {
		clause       *parser.CaseClause
		matchJumps   []int // OpJumpFalsy slots that jump to next case match
		bodyStart    int
		fallthroughs []int // jump slots emitted via `fallthrough` in this body
	}
	var cases []*caseInfo
	for i, st := range clauses {
		if i == defaultIdx {
			continue
		}
		cc := st.(*parser.CaseClause)
		if len(cc.List) == 0 {
			return c.errorf(cc, "case clause must have at least one expression")
		}
		cases = append(cases, &caseInfo{clause: cc})
	}

	// caseEndJumps collects unconditional jumps to the switch end emitted
	// after each (non-fallthrough) case body finishes.
	var caseEndJumps []int

	// Compile case-match preambles + bodies sequentially. The match preamble
	// for case i ends with an OpJumpFalsy whose target is patched to the
	// match-start of case i+1 (or default-start, or switch end).
	for idx, ci := range cases {
		// Patch previous case's "no match" jumps to point here.
		if idx > 0 {
			prev := cases[idx-1]
			here := len(c.currentInstructions())
			for _, jp := range prev.matchJumps {
				c.changeOperand(jp, here)
			}
		}

		// Match preamble: emit comparisons.
		// Each comparison pushes a bool. We use OpJumpFalsy (which pops the
		// value on both paths) to skip to the next comparison on a miss, and
		// an unconditional OpJump to the body on a hit. The final
		// comparison's OpJumpFalsy targets the next case's match start
		// (recorded in matchJumps).
		nExprs := len(ci.clause.List)
		var trueJumps []int // unconditional jumps to body when match succeeds
		for k, expr := range ci.clause.List {
			if hasTag {
				c.loadTemp(expr, tagSym)
				if err := c.Compile(expr); err != nil {
					c.leaveSwitch()
					c.leaveLoop()
					return err
				}
				c.emit(expr, parser.OpEqual)
			} else {
				if err := c.Compile(expr); err != nil {
					c.leaveSwitch()
					c.leaveLoop()
					return err
				}
			}
			if k < nExprs-1 {
				// On miss, skip to next comparison; on hit, jump to body.
				nextCmpJ := c.emit(expr, parser.OpJumpFalsy, 0)
				bodyJ := c.emit(expr, parser.OpJump, 0)
				trueJumps = append(trueJumps, bodyJ)
				// Patch the OpJumpFalsy to land on the next iteration (i.e.
				// after the OpJump we just emitted).
				c.changeOperand(nextCmpJ, len(c.currentInstructions()))
			}
		}
		// Final comparison: if false, jump to next case match start.
		mj := c.emit(ci.clause, parser.OpJumpFalsy, 0)
		ci.matchJumps = append(ci.matchJumps, mj)

		// Patch all "match-true" short-circuit jumps to land here (body start).
		bodyStart := len(c.currentInstructions())
		ci.bodyStart = bodyStart
		for _, jp := range trueJumps {
			c.changeOperand(jp, bodyStart)
		}

		// Compile body in a fresh lexical scope.
		c.symbolTable = c.symbolTable.Fork(true)
		sw.InLastClause = (idx == len(cases)-1) && defaultClause == nil
		// Save and reset per-clause fallthroughs so they only collect from
		// statements compiled in *this* clause's body.
		sw.Fallthroughs = nil
		for _, st := range ci.clause.Body {
			if err := c.Compile(st); err != nil {
				c.symbolTable = c.symbolTable.Parent(false)
				c.leaveSwitch()
				c.leaveLoop()
				return err
			}
		}
		ci.fallthroughs = sw.Fallthroughs
		sw.Fallthroughs = nil
		c.symbolTable = c.symbolTable.Parent(false)

		// After body: emit jump-to-end (unless last stmt was fallthrough,
		// indicated by ci.fallthroughs being non-empty AND being the very
		// last instruction; we conservatively always emit a jump-to-end and
		// also patch fallthroughs separately to next clause body start).
		endJ := c.emit(ci.clause, parser.OpJump, 0)
		caseEndJumps = append(caseEndJumps, endJ)
	}

	// After all non-default cases, patch the *last* case's matchJumps so
	// that on no-match we either fall to the default body or to switch end.
	noMatchPos := len(c.currentInstructions())
	if len(cases) > 0 {
		last := cases[len(cases)-1]
		for _, jp := range last.matchJumps {
			c.changeOperand(jp, noMatchPos)
		}
	}

	// Default clause body, if any.
	defaultBodyStart := -1
	if defaultClause != nil {
		defaultBodyStart = len(c.currentInstructions())
		c.symbolTable = c.symbolTable.Fork(true)
		sw.InLastClause = true
		sw.Fallthroughs = nil
		for _, st := range defaultClause.Body {
			if err := c.Compile(st); err != nil {
				c.symbolTable = c.symbolTable.Parent(false)
				c.leaveSwitch()
				c.leaveLoop()
				return err
			}
		}
		// fallthrough from default is illegal; sw.Fallthroughs should be
		// empty (validated when the statement is encountered).
		c.symbolTable = c.symbolTable.Parent(false)
	}

	// Switch end position.
	switchEnd := len(c.currentInstructions())

	// Patch end-of-body jumps to switchEnd.
	for _, jp := range caseEndJumps {
		c.changeOperand(jp, switchEnd)
	}

	// Patch break statements to switchEnd.
	if len(br.Continues) > 0 {
		c.leaveSwitch()
		c.leaveLoop()
		return c.errorf(node, "continue not allowed inside switch")
	}
	for _, jp := range br.Breaks {
		c.changeOperand(jp, switchEnd)
	}

	// Patch fallthrough jumps: each fallthrough goes to the next clause's
	// body start (or default body start when emitted from the last
	// non-default case).
	for idx, ci := range cases {
		if len(ci.fallthroughs) == 0 {
			continue
		}
		var target int
		if idx+1 < len(cases) {
			target = cases[idx+1].bodyStart
		} else if defaultBodyStart >= 0 {
			target = defaultBodyStart
		} else {
			// Should have been caught at compile time (InLastClause).
			c.leaveSwitch()
			c.leaveLoop()
			return c.errorf(ci.clause, "cannot fallthrough final case in switch")
		}
		for _, jp := range ci.fallthroughs {
			c.changeOperand(jp, target)
		}
	}

	c.leaveSwitch()
	c.leaveLoop()
	return nil
}

// selectCommInfo holds the validated, compiler-friendly representation of a
// single non-default `case` clause in a select statement.
type selectCommInfo struct {
	cc       *parser.CommClause
	op       int           // 0 = recv, 1 = send
	chanExpr parser.Expr   // expression evaluating to the *Chan
	valExpr  parser.Expr   // for send: value expression
	lhs      []parser.Expr // for recv-with-assignment: 1 (`v`) or 2 (`v, ok`) idents
	define   bool          // true for :=, false for =
}

// parseSelectComm decodes the Comm statement of a CommClause into structured
// information.  Returns an error if the case is malformed.
func (c *Compiler) parseSelectComm(cc *parser.CommClause) (*selectCommInfo, error) {
	switch s := cc.Comm.(type) {
	case *parser.SendStmt:
		// case ch <- v:
		return &selectCommInfo{cc: cc, op: 1, chanExpr: s.Chan, valExpr: s.Value}, nil
	case *parser.ExprStmt:
		// case <-ch:
		if u, ok := s.Expr.(*parser.UnaryExpr); ok && u.Token == token.Arrow {
			return &selectCommInfo{cc: cc, op: 0, chanExpr: u.Expr}, nil
		}
		return nil, c.errorf(cc, "select case must be a channel operation (use <-ch or ch <- v)")
	case *parser.AssignStmt:
		if s.Token != token.Define && s.Token != token.Assign {
			return nil, c.errorf(cc, "select case: only '=' or ':=' allowed")
		}
		if len(s.RHS) != 1 {
			return nil, c.errorf(cc, "select case: assignment RHS must be a single receive")
		}
		u, ok := s.RHS[0].(*parser.UnaryExpr)
		if !ok || u.Token != token.Arrow {
			return nil, c.errorf(cc, "select case: assignment RHS must be a channel receive (<-ch)")
		}
		if len(s.LHS) < 1 || len(s.LHS) > 2 {
			return nil, c.errorf(cc, "select case: assignment must have 1 or 2 LHS identifiers")
		}
		for _, l := range s.LHS {
			if _, ok := l.(*parser.Ident); !ok {
				return nil, c.errorf(cc, "select case: assignment LHS must be identifiers")
			}
		}
		return &selectCommInfo{cc: cc, op: 0, chanExpr: u.Expr, lhs: s.LHS, define: s.Token == token.Define}, nil
	}
	return nil, c.errorf(cc, "select case: invalid comm statement")
}

// compileSelectStmt compiles a Go-style select statement.  It defers the
// blocking choice of a ready case to the hidden builtin `__select`, which
// uses reflect.Select on the underlying Go channels.
func (c *Compiler) compileSelectStmt(node *parser.SelectStmt) error {
	// Separate cases and (at most one) default.
	var cases []*parser.CommClause
	var defaultClause *parser.CommClause
	for _, st := range node.Body.Stmts {
		cc, ok := st.(*parser.CommClause)
		if !ok {
			return c.errorf(st, "non-case statement in select body")
		}
		if cc.Comm == nil {
			if defaultClause != nil {
				return c.errorf(cc, "multiple default clauses in select")
			}
			defaultClause = cc
		} else {
			cases = append(cases, cc)
		}
	}

	// Validate every case up front so we can compile its parts later.
	infos := make([]*selectCommInfo, 0, len(cases))
	for _, cc := range cases {
		inf, err := c.parseSelectComm(cc)
		if err != nil {
			return err
		}
		infos = append(infos, inf)
	}

	// Outer scope for the (hidden) result variable.  Per-case scopes are
	// opened separately so case-local bindings (`v`, `ok`) don't leak.
	c.symbolTable = c.symbolTable.Fork(true)
	defer func() {
		c.symbolTable = c.symbolTable.Parent(false)
	}()

	// Reuse the loop break stack so `break` exits the select, but `continue`
	// must target an enclosing real loop.
	br := c.enterLoop()
	br.ContinueAllowed = false

	// Resolve hidden runtime helper.
	selSym, _, ok := c.symbolTable.Resolve("__select", false)
	if !ok {
		c.leaveLoop()
		return c.errorf(node, "internal: __select builtin not found")
	}

	// Emit the call: __select(cases_array, hasDefault)
	c.emit(node, parser.OpGetBuiltin, selSym.Index)
	for _, inf := range infos {
		// op constant
		c.emit(node, parser.OpConstant,
			c.addConstant(&Int{Value: int64(inf.op)}))
		// channel expression
		if err := c.Compile(inf.chanExpr); err != nil {
			c.leaveLoop()
			return err
		}
		// value (sends only)
		if inf.op == 1 {
			if err := c.Compile(inf.valExpr); err != nil {
				c.leaveLoop()
				return err
			}
		} else {
			c.emit(node, parser.OpNull)
		}
		c.emit(node, parser.OpArray, 3)
	}
	c.emit(node, parser.OpArray, len(infos))
	if defaultClause != nil {
		c.emit(node, parser.OpTrue)
	} else {
		c.emit(node, parser.OpFalse)
	}
	c.emit(node, parser.OpCall, 2, 0)

	// Store the [chosenIdx, recvValue, recvOk] result array in a hidden local.
	resSym := c.symbolTable.Define(":selres")
	switch resSym.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpSetGlobal, resSym.Index)
	default:
		c.emit(node, parser.OpDefineLocal, resSym.Index)
		resSym.LocalAssigned = true
	}

	loadResult := func() {
		switch resSym.Scope {
		case ScopeGlobal:
			c.emit(node, parser.OpGetGlobal, resSym.Index)
		default:
			c.emit(node, parser.OpGetLocal, resSym.Index)
		}
	}

	// Dispatch: compare result[0] against each case index and jump into
	// the matching body.  defaultClause's index is len(infos).
	var endJumps []int
	totalArms := len(infos)
	if defaultClause != nil {
		totalArms++
	}
	for i := 0; i < totalArms; i++ {
		// load chosen index
		loadResult()
		c.emit(node, parser.OpConstant,
			c.addConstant(&Int{Value: 0}))
		c.emit(node, parser.OpIndex)
		c.emit(node, parser.OpConstant,
			c.addConstant(&Int{Value: int64(i)}))
		c.emit(node, parser.OpEqual)
		nextJ := c.emit(node, parser.OpJumpFalsy, 0)

		// per-case scope
		c.symbolTable = c.symbolTable.Fork(true)

		var bodyStmts []parser.Stmt
		if i < len(infos) {
			inf := infos[i]
			bodyStmts = inf.cc.Body
			// recv-with-assignment bindings
			if inf.op == 0 && len(inf.lhs) > 0 {
				for idx, l := range inf.lhs {
					ident := l.(*parser.Ident)
					if ident.Name == "_" {
						continue
					}
					var sym *Symbol
					if inf.define {
						sym = c.symbolTable.Define(ident.Name)
					} else {
						var ok bool
						sym, _, ok = c.symbolTable.Resolve(ident.Name, false)
						if !ok {
							c.symbolTable = c.symbolTable.Parent(false)
							c.leaveLoop()
							return c.errorf(ident, "unresolved reference '%s'", ident.Name)
						}
						if err := c.checkConstAssignment(node, sym, ident.Name); err != nil {
							c.symbolTable = c.symbolTable.Parent(false)
							c.leaveLoop()
							return err
						}
					}
					loadResult()
					c.emit(node, parser.OpConstant,
						c.addConstant(&Int{Value: int64(idx + 1)}))
					c.emit(node, parser.OpIndex)
					if !inf.define && sym.DeclType != "" {
						if err := c.coerceTop(node, sym.DeclType); err != nil {
							c.symbolTable = c.symbolTable.Parent(false)
							c.leaveLoop()
							return err
						}
					}
					switch sym.Scope {
					case ScopeGlobal:
						c.emit(node, parser.OpSetGlobal, sym.Index)
					case ScopeFree:
						c.emit(node, parser.OpSetFree, sym.Index)
					default:
						if inf.define && !sym.LocalAssigned {
							c.emit(node, parser.OpDefineLocal, sym.Index)
						} else {
							c.emit(node, parser.OpSetLocal, sym.Index)
						}
						sym.LocalAssigned = true
					}
				}
			}
		} else {
			bodyStmts = defaultClause.Body
		}

		for _, st := range bodyStmts {
			if err := c.Compile(st); err != nil {
				c.symbolTable = c.symbolTable.Parent(false)
				c.leaveLoop()
				return err
			}
		}
		c.symbolTable = c.symbolTable.Parent(false)

		endJ := c.emit(node, parser.OpJump, 0)
		endJumps = append(endJumps, endJ)

		// Patch the per-arm "no match" jump to fall through to the next arm.
		c.changeOperand(nextJ, len(c.currentInstructions()))
	}

	end := len(c.currentInstructions())
	for _, j := range endJumps {
		c.changeOperand(j, end)
	}

	if len(br.Continues) > 0 {
		c.leaveLoop()
		return c.errorf(node, "continue not allowed inside select")
	}
	for _, j := range br.Breaks {
		c.changeOperand(j, end)
	}
	c.leaveLoop()
	return nil
}

func (c *Compiler) currentInstructions() []byte {
	return c.scopes[c.scopeIndex].Instructions
}

// checkPendingGotos returns an error if the current scope still has any
// unresolved forward gotos (the labels were never defined).
func (c *Compiler) checkPendingGotos(node parser.Node) error {
	scope := &c.scopes[c.scopeIndex]
	for name, pending := range scope.pendingGotos {
		if len(pending) == 0 {
			continue
		}
		return c.errorf(pending[0].node, "label '%s' not defined", name)
	}
	return nil
}

func (c *Compiler) currentSourceMap() map[int]parser.Pos {
	return c.scopes[c.scopeIndex].SourceMap
}

func (c *Compiler) enterScope() {
	scope := compilationScope{
		SymbolInit:   make(map[string]bool),
		SourceMap:    make(map[int]parser.Pos),
		labels:       make(map[string]int),
		pendingGotos: make(map[string][]pendingGoto),
	}
	c.scopes = append(c.scopes, scope)
	c.scopeIndex++
	c.symbolTable = c.symbolTable.Fork(false)
	if c.trace != nil {
		c.printTrace("SCOPE", c.scopeIndex)
	}
}

func (c *Compiler) leaveScope() (instructions []byte, sourceMap map[int]parser.Pos) {
	instructions = c.currentInstructions()
	sourceMap = c.currentSourceMap()
	c.scopes = c.scopes[:len(c.scopes)-1]
	c.scopeIndex--
	c.symbolTable = c.symbolTable.Parent(true)
	if c.trace != nil {
		c.printTrace("SCOPL", c.scopeIndex)
	}
	return
}

func (c *Compiler) fork(file *parser.SourceFile, modulePath string, symbolTable *SymbolTable, isFile bool) *Compiler {
	child := NewCompiler(file, symbolTable, nil, c.modules, c.trace)
	child.modulePath = modulePath // module file path
	child.parent = c              // parent to set to current compiler
	child.allowFileImport = c.allowFileImport
	child.importDir = c.importDir
	child.importBase = c.importBase
	child.importEntryDir = c.importEntryDir // propagate entrypoint dir for consistent display paths
	child.importFS = c.importFS             // propagate virtualised filesystem to child
	if isFile && c.importDir != "" {
		child.importDir = filepath.Dir(modulePath)
	}
	return child
}

func isPathWithinBase(base, target string) (bool, error) {
	// Resolve symlinks where possible; fall back to lexical clean paths for
	// virtual FS targets that do not exist on the real filesystem.
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		realBase = filepath.Clean(base)
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		realTarget = filepath.Clean(target)
	}
	rel, err := filepath.Rel(realBase, realTarget)
	if err != nil {
		return false, err
	}
	if rel == "." {
		return true, nil
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, nil
	}
	return true, nil
}

func (c *Compiler) error(node parser.Node, err error) error {
	return &CompilerError{
		FileSet: c.file.Set(),
		Node:    node,
		Err:     err,
	}
}

func (c *Compiler) errorf(node parser.Node, format string, args ...interface{}) error {
	return &CompilerError{
		FileSet: c.file.Set(),
		Node:    node,
		Err:     fmt.Errorf(format, args...),
	}
}

// newTemp defines a hidden symbol in the current scope for lowering multiple
// assignment, switch tags, and compound-assignment selectors.
func (c *Compiler) newTemp() *Symbol {
	c.tempCounter++
	return c.symbolTable.Define(fmt.Sprintf("__tmp%d", c.tempCounter))
}

// storeTemp pops the top of the stack into a temp symbol.
func (c *Compiler) storeTemp(node parser.Node, sym *Symbol) {
	switch sym.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpSetGlobal, sym.Index)
	default:
		if !sym.LocalAssigned {
			c.emit(node, parser.OpDefineLocal, sym.Index)
			sym.LocalAssigned = true
		} else {
			c.emit(node, parser.OpSetLocal, sym.Index)
		}
	}
}

// loadTemp pushes a temp symbol's value onto the stack.
func (c *Compiler) loadTemp(node parser.Node, sym *Symbol) {
	switch sym.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpGetGlobal, sym.Index)
	case ScopeFree:
		c.emit(node, parser.OpGetFree, sym.Index)
	default:
		c.emit(node, parser.OpGetLocal, sym.Index)
	}
}

// loadSymbol pushes a named symbol's value onto the stack.
func (c *Compiler) loadSymbol(node parser.Node, sym *Symbol) {
	c.loadTemp(node, sym)
}

func (c *Compiler) addConstant(o Object) int {
	if c.parent != nil {
		// module compilers will use their parent's constants array
		return c.parent.addConstant(o)
	}
	c.constants = append(c.constants, o)
	if c.trace != nil {
		c.printTrace(fmt.Sprintf("CONST %04d %s", len(c.constants)-1, o))
	}
	return len(c.constants) - 1
}

func (c *Compiler) addInstruction(b []byte) int {
	posNewIns := len(c.currentInstructions())
	c.scopes[c.scopeIndex].Instructions = append(
		c.currentInstructions(), b...)
	return posNewIns
}

func (c *Compiler) replaceInstruction(pos int, inst []byte) {
	copy(c.currentInstructions()[pos:], inst)
	if c.trace != nil {
		c.printTrace(fmt.Sprintf("REPLC %s",
			FormatInstructions(
				c.scopes[c.scopeIndex].Instructions[pos:], pos)[0]))
	}
}

func (c *Compiler) changeOperand(opPos int, operand ...int) {
	op := c.currentInstructions()[opPos]
	inst, err := MakeInstructionChecked(op, operand...)
	if err != nil {
		panic(instructionPanic{c.instructionError(nil, err)})
	}
	c.replaceInstruction(opPos, inst)
}

// instructionError wraps an instruction-encoding failure as a compiler error.
func (c *Compiler) instructionError(node parser.Node, err error) error {
	if node != nil {
		return c.errorf(node, "%v", err)
	}
	return fmt.Errorf("%w: %w", ErrInvalidInstruction, err)
}

// optimizeFunc performs some code-level optimization for the current function
// instructions. It also removes unreachable (dead code) instructions and adds
// "returns" instruction if needed.
func (c *Compiler) optimizeFunc(node parser.Node) {
	// any instructions between RETURN and the function end
	// or instructions between RETURN and jump target position
	// are considered as unreachable.

	// pass 1. identify all jump destinations
	dsts := make(map[int]bool)
	iterateInstructions(c.scopes[c.scopeIndex].Instructions,
		func(pos int, opcode parser.Opcode, operands []int) bool {
			switch opcode {
			case parser.OpJump, parser.OpJumpFalsy,
				parser.OpAndJump, parser.OpOrJump:
				dsts[operands[0]] = true
			}
			return true
		})

	// pass 2. eliminate dead code
	var newInsts []byte
	posMap := make(map[int]int) // old position to new position
	var dstIdx int
	var deadCode bool
	iterateInstructions(c.scopes[c.scopeIndex].Instructions,
		func(pos int, opcode parser.Opcode, operands []int) bool {
			switch {
			case opcode == parser.OpReturn:
				if deadCode {
					return true
				}
				deadCode = true
			case dsts[pos]:
				dstIdx++
				deadCode = false
			case deadCode:
				return true
			}
			posMap[pos] = len(newInsts)
			newInsts = append(newInsts,
				MakeInstruction(opcode, operands...)...)
			return true
		})

	// pass 3. update jump positions
	var lastOp parser.Opcode
	var appendReturn bool
	endPos := len(c.scopes[c.scopeIndex].Instructions)
	newEndPost := len(newInsts)
	iterateInstructions(newInsts,
		func(pos int, opcode parser.Opcode, operands []int) bool {
			switch opcode {
			case parser.OpJump, parser.OpJumpFalsy, parser.OpAndJump,
				parser.OpOrJump:
				newDst, ok := posMap[operands[0]]
				if ok {
					copy(newInsts[pos:],
						MakeInstruction(opcode, newDst))
				} else if endPos == operands[0] {
					// there's a jump instruction that jumps to the end of
					// function compiler should append "return".
					copy(newInsts[pos:],
						MakeInstruction(opcode, newEndPost))
					appendReturn = true
				} else {
					panic(fmt.Errorf("invalid jump position: %d", newDst))
				}
			}
			lastOp = opcode
			return true
		})
	if lastOp != parser.OpReturn {
		appendReturn = true
	}

	// pass 4. update source map
	newSourceMap := make(map[int]parser.Pos)
	for pos, srcPos := range c.scopes[c.scopeIndex].SourceMap {
		newPos, ok := posMap[pos]
		if ok {
			newSourceMap[newPos] = srcPos
		}
	}
	c.scopes[c.scopeIndex].Instructions = newInsts
	c.scopes[c.scopeIndex].SourceMap = newSourceMap

	// append "return"
	if appendReturn {
		c.emit(node, parser.OpReturn, 0)
	}
}

func (c *Compiler) emit(node parser.Node, opcode parser.Opcode, operands ...int) int {
	filePos := parser.NoPos
	if node != nil {
		filePos = node.Pos()
	}

	inst, err := MakeInstructionChecked(opcode, operands...)
	if err != nil {
		panic(instructionPanic{c.instructionError(node, err)})
	}
	pos := c.addInstruction(inst)
	c.scopes[c.scopeIndex].SourceMap[pos] = filePos
	if c.trace != nil {
		c.printTrace(fmt.Sprintf("EMIT  %s",
			FormatInstructions(
				c.scopes[c.scopeIndex].Instructions[pos:], pos)[0]))
	}
	return pos
}

func (c *Compiler) printTrace(a ...interface{}) {
	const (
		dots = ". . . . . . . . . . . . . . . . . . . . . . . . . . . . . . . "
		n    = len(dots)
	)

	i := 2 * c.indent
	for i > n {
		_, _ = fmt.Fprint(c.trace, dots)
		i -= n
	}
	_, _ = fmt.Fprint(c.trace, dots[0:i])
	_, _ = fmt.Fprintln(c.trace, a...)
}

func resolveAssignLHS(expr parser.Expr) (name string, selectors []parser.Expr) {
	switch term := expr.(type) {
	case *parser.SelectorExpr:
		name, selectors = resolveAssignLHS(term.Expr)
		selectors = append(selectors, term.Sel)
		return
	case *parser.IndexExpr:
		name, selectors = resolveAssignLHS(term.Expr)
		selectors = append(selectors, term.Index)
	case *parser.Ident:
		name = term.Name
	}
	return
}

func iterateInstructions(b []byte, fn func(pos int, opcode parser.Opcode, operands []int) bool) {
	for i := 0; i < len(b); {
		op := parser.Opcode(b[i])
		operands, read, err := parser.ReadOperandsChecked(op, b[i+1:])
		if err != nil {
			return
		}
		if !fn(i, op, operands) {
			return
		}
		i += 1 + read
	}
}

// scopeHasTailCallPattern reports whether the instruction slice contains any
// tail-call shaped sequence:
//
//	OpCall … OpReturn
//	OpCall … OpPop OpReturn
//
// This mirrors the exact pattern checked by the VM at runtime when deciding
// whether to apply tail-call optimisation.
func scopeHasTailCallPattern(insts []byte) bool {
	found := false
	iterateInstructions(insts,
		func(pos int, opcode parser.Opcode, operands []int) bool {
			if opcode != parser.OpCall {
				return true
			}
			// Size of OpCall instruction: 1 (opcode) + sum of operand widths
			callSize := 1
			for _, w := range parser.OpcodeOperands[parser.OpCall] {
				callSize += w
			}
			next := pos + callSize
			if next >= len(insts) {
				return true
			}
			nextOp := parser.Opcode(insts[next])
			if nextOp == parser.OpReturn {
				found = true
				return false // stop early
			}
			if nextOp == parser.OpPop {
				popSize := 1
				for _, w := range parser.OpcodeOperands[parser.OpPop] {
					popSize += w
				}
				afterPop := next + popSize
				if afterPop < len(insts) && parser.Opcode(insts[afterPop]) == parser.OpReturn {
					found = true
					return false
				}
			}
			return true
		})
	return found
}

func tracec(c *Compiler, msg string) *Compiler {
	c.printTrace(msg, "{")
	c.indent++
	return c
}

func untracec(c *Compiler) {
	c.indent--
	c.printTrace("}")
}

// compileType lowers a `type Name <underlying>` statement into a single
// constant push + variable bind. The constant is a *UserType that carries
// enough metadata to construct (and, for func types, wrap) values at runtime.
// userTypeFromTypedFunc builds the runtime UserType metadata for a typed
// function signature. It validates every parameter and result type against
// the known type names.
func (c *Compiler) userTypeFromTypedFunc(name string, t *parser.TypedFuncType) (*UserType, error) {
	ut := &UserType{Name: name, Kind: UserTypeFunc, VarArgs: t.VarArgs}
	for _, p := range t.Params {
		if p == nil || p.Type == nil {
			continue
		}
		typeName, err := typeExprName(p.Type)
		if err != nil {
			return nil, err
		}
		if !c.isKnownType(typeName) {
			return nil, fmt.Errorf("unknown parameter type %q", typeName)
		}
		pname := ""
		if p.Name != nil {
			pname = p.Name.Name
		}
		ut.Params = append(ut.Params, pname)
		ut.ParamTypes = append(ut.ParamTypes, typeName)
	}
	ut.NumParams = len(ut.Params)
	if ut.VarArgs && ut.NumParams > 0 {
		ut.NumParams--
	}
	if t.Result != nil {
		res, err := typeExprName(t.Result)
		if err != nil {
			return nil, err
		}
		if !c.isKnownType(res) {
			return nil, fmt.Errorf("unknown result type %q", res)
		}
		ut.Result = res
	}
	return ut, nil
}

func (c *Compiler) compileType(node *parser.TypeStmt) error {
	if node.Name == nil || node.Name.Name == "" {
		return c.errorf(node, "type: missing name")
	}
	name := node.Name.Name

	ut := &UserType{Name: name}

	switch t := node.Type.(type) {
	case *parser.StructType:
		ut.Kind = UserTypeStruct
		seen := make(map[string]struct{})
		for _, group := range t.Fields {
			if group == nil || group.Type == nil {
				continue
			}
			typeName, err := typeExprName(group.Type)
			if err != nil {
				return c.errorf(node, "type %s: %v", name, err)
			}
			if !c.isKnownType(typeName) {
				return c.errorf(node, "type %s: unknown field type %q", name, typeName)
			}
			for _, id := range group.Names {
				if id == nil || id.Name == "" {
					continue
				}
				if _, dup := seen[id.Name]; dup {
					return c.errorf(node, "type %s: duplicate field %q", name, id.Name)
				}
				seen[id.Name] = struct{}{}
				ut.Fields = append(ut.Fields, id.Name)
				ut.FieldTypes = append(ut.FieldTypes, typeName)
			}
		}

	case *parser.TypedFuncType:
		built, err := c.userTypeFromTypedFunc(name, t)
		if err != nil {
			return c.errorf(node, "type %s: %v", name, err)
		}
		ut = built

	case *parser.Ident:
		ut.Kind = UserTypeValue
		ut.Underlying = t.Name
		if !c.isKnownType(t.Name) {
			return c.errorf(node, "type %s: unknown underlying type %q", name, t.Name)
		}
	case *parser.ArrayType, *parser.MapType:
		typeName, err := typeExprName(t)
		if err != nil {
			return c.errorf(node, "type %s: %v", name, err)
		}
		if !c.isKnownType(typeName) {
			return c.errorf(node, "type %s: unknown underlying type %q", name, typeName)
		}
		ut.Kind = UserTypeValue
		ut.Underlying = typeName
	case *parser.SelectorExpr:
		typeName, err := typeExprName(t)
		if err != nil {
			return c.errorf(node, "type %s: %v", name, err)
		}
		ut.Kind = UserTypeValue
		ut.Underlying = typeName

	default:
		return c.errorf(node, "type %s: unsupported underlying expression", name)
	}

	c.knownTypes[name] = true
	if ut.Kind == UserTypeStruct {
		c.knownStructs[name] = true
		c.structFieldCount[name] = len(ut.Fields)
	}
	c.typeObjects[name] = ut
	registerUserType(ut)
	c.emit(node, parser.OpConstant, c.addConstant(ut))

	_, depth, exists := c.symbolTable.Resolve(name, false)
	if depth == 0 && exists {
		return c.errorf(node, "'%s' redeclared in this block", name)
	}
	symbol := c.symbolTable.Define(name)
	switch symbol.Scope {
	case ScopeGlobal:
		c.emit(node, parser.OpSetGlobal, symbol.Index)
	case ScopeLocal:
		c.emit(node, parser.OpDefineLocal, symbol.Index)
		symbol.LocalAssigned = true
	default:
		return c.errorf(node, "type: unexpected symbol scope: %s", symbol.Scope)
	}
	return nil
}

// structFieldCount returns the number of declared names in a struct type.
func structFieldCount(st *parser.StructType) int {
	n := 0
	for _, group := range st.Fields {
		if group != nil {
			n += len(group.Names)
		}
	}
	return n
}

// typeExprName returns the canonical string form of a type expression used
// inside a type statement (for struct fields or func parameters/results).
// Currently only identifiers are supported.
func typeExprName(e parser.Expr) (string, error) {
	switch t := e.(type) {
	case *parser.Ident:
		return t.Name, nil
	case *parser.ArrayType:
		elem, err := typeExprName(t.Elem)
		if err != nil {
			return "", err
		}
		return "[]" + elem, nil
	case *parser.MapType:
		key, err := typeExprName(t.Key)
		if err != nil {
			return "", err
		}
		if key != "string" {
			return "", fmt.Errorf("map keys are strings, not %s", key)
		}
		elem, err := typeExprName(t.Value)
		if err != nil {
			return "", err
		}
		return "map[" + key + "]" + elem, nil
	case *parser.FuncType:
		return t.String(), nil
	case *parser.SelectorExpr:
		left, err := typeExprName(t.Expr)
		if err != nil {
			return "", err
		}
		sel, ok := t.Sel.(*parser.StringLit)
		if !ok {
			return "", fmt.Errorf("unsupported selector in type expression %q", e.String())
		}
		return left + "." + sel.Value, nil
	}
	return "", fmt.Errorf("unsupported type expression %q", e.String())
}

// isKnownType reports whether a simple type name is a builtin or a declared
// user type. Dotted names (pkg.Type) are accepted without resolution.
func (c *Compiler) isKnownType(name string) bool {
	if name == "" || strings.Contains(name, ".") {
		return true
	}
	if elem, ok := arrayElemTypeOf(name); ok {
		return elem != "" && c.isKnownType(elem)
	}
	if key, elem, ok := mapTypesOf(name); ok {
		return key == "string" && elem != "" && c.isKnownType(elem)
	}
	if _, ok := valueTypeConverter(name); ok {
		return true
	}
	switch name {
	case "any", "object", "undefined":
		return true
	}
	return c.knownTypes[name]
}
