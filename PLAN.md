# rumo Language Upgrades — Implementation Plan

> Generated from the former `UPGRADE.md` issues table. Audience: a coding agent
> (Reasonix running deepseek-flash). Treat this document as the authoritative,
> step-by-step spec for implementing every language upgrade it describes.
>
> The six upgrades are independent of each other and can be landed in separate
> commits. They are ordered below in the recommended implementation sequence
> (**named functions → `range` → struct literals → typed signatures / `var` →
> channel operators → imports**), but each section is self-contained: it lists
> its own parser, compiler, runtime, serialization, verifier, and test changes.
> Implement and verify one section fully before starting the next.

## Implementation status (kept up to date while landing the plan)

| Section | Status |
|---------|--------|
| 1. Named functions | ✅ landed |
| 2. Go-style `range` | ✅ landed |
| 3. Struct literals | ✅ landed |
| 4. `var` / typed signatures | ✅ landed |
| 5. Channel operators | ✅ landed |
| 6. Go-style imports | ✅ landed |
| 7. Documentation | ✅ landed |

Notes / deviations found while implementing:

- **No AST binary codec exists.** `vm/parser/encoding.go` only encodes
  `SourceFile`/`SourceFileSet`/`Pos` (used for source-map metadata); statements
  and expressions are never serialised. Every "register the node in
  `vm/parser/encoding.go`" instruction below is therefore a no-op, and the
  "AST encoding round-trip" test items are satisfied by `String()` coverage
  plus the usual bytecode round-trip tests. Adding an AST codec is out of scope.
- **Top-level mutual recursion needs a pre-pass.** Identifiers are resolved at
  compile time, so `func f(){g()}` before `func g(){...}` would be an
  "unresolved reference" without help. `Compiler.collectFuncNames` pre-defines
  every top-level `FuncDeclStmt` symbol before the statement loop;
  `compileFuncDecl` consumes that symbol (and still reports redeclarations).
- **`range` clause vs `range(...)` builtin.** The clause is only recognised when
  the identifier `range` is not immediately followed by `(`; this keeps
  `for i := range(2, 5); i < 3; i++ { ... }` (C-style header with a builtin call
  as init) parsing exactly as before. The coexistence test therefore uses
  `for i, v := range range(2, 5)`, and its values are `(0,2),(1,3),(2,4)` -
  `RangeObject` iterates its 0-based index as the key, not the range value.
- **Struct literals in control-clause headers.** The plan asks for
  `if p := Point{x: 1}; p.x > 0 { }` and the equivalent `for` header to parse,
  while also gating `Ident {` on `exprLevel >= 0`. These two demands conflict
  for the condition (where `{` opens the block). Resolution: the header is
  parsed with `exprLevel = 0` **only when it begins with an assignment**
  (`a := ...` / `a, b = ...`), which can only be an init statement; the
  condition/tag is then parsed with the usual `-1` gate. Go itself rejects
  `if p := Point{1}; ...` without parentheses, so this is a deliberate
  additive extension. A struct literal as a bare condition (`if Point{x:1} {`)
  and as a range/for-in iterable still requires parentheses.
- **`var` implementation notes.**
  - Grouped `var ( ... )` is not supported (clear parse error), as allowed by
    the plan; every variable is declared separately.
  - Typed function variables are lowered by pushing the compile-time
    `*UserType` for the signature and calling it with the function value, so
    `UserType.callFunc`'s arity/argument/result validation is reused verbatim.
  - Value-type checks use a new hidden `__coerce` builtin (appended at the end
    of the deterministic builtin table). `Symbol.DeclType` drives re-validation
    on `=`/compound assignment and is copied into free symbols so closures keep
    the annotation.
  - `var b bool` zero values are emitted with `OpFalse` (bool singletons are
    not encodable as bytecode constants); arrays/maps get fresh empty objects,
    everything else uses `zeroForType`.
  - Expression-position `func(int) int` type literals were not added: the only
    needed position is the annotation after `var`/`type`, which
    `parseTypeExpr` now accepts.
- **Channel operator notes.** `<-` is a new operator token appended at the
  end of the operator range (existing token values are unchanged). Receive is
  a unary expression; send is a statement. The three new opcodes are appended
  after `OpSliceIndexMax`, with dispatch and verifier stack effects.
  `ChanCore.Recv2` reports the open/closed flag and is used by `OpRecvChan2`
  and by `select`'s existing `recvOk` path (`objchan.recv` now delegates to
  `recv2`).
- **Channel methods were removed (supersedes §5's compatibility note).**
  Follow-up decision: the old `ch.send(v)` / `ch.recv()` / `ch.close()` method
  surface is gone. Channels expose only the operator API, `select` accepts only
  `case <-ch`, `case v := <-ch`, `case v, ok := <-ch` and `case ch <- v`, and a
  new `close(ch)` builtin (appended to the builtin table) replaces
  `ch.close()`. `Chan.IndexGet` now falls through to `ErrNotIndexable`.
- **Recorded language decisions (kept deliberately, not removed).** The `go`
  statement keeps returning a routine-API object (`wait`, `result`, `stop`)
  rather than a channel or a bare call, and functions keep returning at most
  one value (no Go-style multiple returns; use an array/map/struct instead).
  Both are documented as language features in `README.md`.
- **Import declaration notes.** `import "x"` binds the module's last path
  component (a `.rumo` suffix is stripped); `import alias "path"` overrides it.
  Grouped imports are not supported because `import ( "x" )` is exactly the
  pre-existing expression form `import("x")`; use multiple single imports.
  Imported names follow the existing `:=` rule (no redeclaration and no
  shadowing of builtins), and module resolution is shared with the expression
  form via `Compiler.compileImport`.


---

## 0. Global execution rules (read first)

These apply to **every** upgrade below. Do not skip them.

### 0.1 File map (where everything lives)

| Area | Files |
|------|-------|
| Lexer / scanner | `vm/parser/scanner.go`, `vm/token/token.go` |
| Parser | `vm/parser/parser.go`, `stmt.go`, `expr.go`, `type.go`, `file.go` |
| AST binary encoding | `vm/parser/encoding.go` |
| Opcode table | `vm/parser/opcodes.go` |
| Compiler | `vm/compiler.go` |
| Symbol table | `vm/symbols.go` |
| VM run loop | `vm/vm.go` |
| Bytecode verifier | `vm/verify.go` |
| Bytecode marshalling/dedup | `vm/bytecode.go` |
| Object (value) codecs | `vm/codec.go` |
| Builtins | `vm/builtins.go` |
| Channels / `select` | `vm/chan.go`, `vm/routine.go` |
| User types / structs | `vm/types.go` |
| Runtime objects | `vm/objects.go` |
| Module map / imports | `vm/internal.go`, `vm/module/*.go` |
| Standard library | `std/<name>/*.go`, generated `stdlib.go` (repo root) |
| Host API | `rumo.go`, `script.go`, `variable.go`, `info.go` |
| Docs | `README.md`, `cmd/README.md` |

### 0.2 Verification commands (always run)

```bash
go test ./...                              # after any change
go test -race ./vm/...                     # after touching VM / concurrency
GOOS=js GOARCH=wasm go vet ./cmd           # after touching anything used by cmd/
make cross-quick                           # after touching int-for-sizes/indices/atomics
make lint                                  # go vet ./... (before finishing)
```

### 0.3 Invariants that every change must preserve

1. **New tokens** must be added in `vm/token/token.go`:
   - insert the constant inside the correct bracket range (`_operatorBeg.._operatorEnd`
     or `_keywordBeg.._keywordEnd`), add its string to the `tokens` array, and (for
     keywords) it is picked up automatically by the `init()` map. Operators composed
     of two characters must also be recognised in `scanner.go` `switch2`/`switch3`/
     `switch4`. Never reorder existing token constants — the numeric value is part of
     the serialized AST.
2. **New opcodes** must be added in `vm/parser/opcodes.go` in all four tables:
   `const (...)` list, `OpcodeNames`, `OpcodeOperands`, and (auto-generated via
   `init()` from `OpcodeOperands`) `OpcodeLayouts`. Keep `MaxOperands == 2` unless you
   also update `vm/vm.go` dispatch and `vm/verify.go`. Then add the dispatch `case` in
   `vm/vm.go` and the width/operand check in `vm/verify.go`.
3. **Builtins** are a deterministic table in `vm/builtins.go` `init()`. Adding a
   builtin changes bytecode indices and is a **bytecode-breaking** change. Only append
   new builtins at the end of `init()`; never reorder. If a new builtin is needed,
   prefer reusing existing machinery (e.g. `__select`) or adding a helper rather than a
   new user-visible builtin.
4. **New or changed AST nodes** must be updated in `vm/parser/encoding.go` (AST
   encode/decode) and their `String()`/`Pos()`/`End()` methods in the `ast.go`/
   `stmt.go`/`expr.go`/`type.go` files.
5. **Bytecode format** is not stable across releases (see `FormatVersion`), so no
   migration code is needed — but every new opcode/AST field must still round-trip
   through `vm/bytecode.go` / `vm/codec.go` / `vm/parser/encoding.go` and be accepted
   by `vm/verify.go` (both at decode time and before `RunCompiled`).
6. **Sandbox**: deny-by-default permissions and per-VM limits
   (`MaxStringLen`/`MaxBytesLen`/`MaxAllocs`/`MaxFrames`) must keep working. Any new
   privileged operation needs a permission gate; any new allocation must go through the
   existing alloc accounting. `vm.VMFromContext(ctx)` / `vm.ConfigFromContext(ctx)`
   are the only sanctioned ways to reach the VM/config from a builtin helper.
7. **Cycle-safe containers**: new code that implements `Equals`/`Copy`/`String` on
   arrays/maps/struct instances must use the visited-set helpers in `vm/objects.go`
   (`equalsElem`, `copyElem`, `elemString`, `stringWithVisited`, …), never raw
   recursion, and never `uintptr(unsafe.Pointer(...))` keys.

### 0.4 Style / compatibility policy

- **Every upgrade keeps the existing syntax working.** New syntax is additive. Where a
  spelling collides (e.g. `range`, `import "x"`), resolve it so the old form still
  parses with the same meaning.
- Document **semantic differences** from Go explicitly in `README.md` for each new
  feature (rumo is Go-flavoured, not Go-compatible; see AGENTS.md non-goals).
- Add tests at every layer: parser (`vm/parser/*_test.go`), compiler
  (`vm/compiler_test.go`), VM (`vm/vm_test.go`), plus `vm/testing/*.rumo` fixtures for
  end-to-end runs, and (where relevant) serialization/limit/cancellation cases.

---

## 1. Named functions — `func add(a, b) { ... }`

**Goal.** Let users declare a function with a name at statement position, instead of
only `add := func(a, b) { ... }`. Recursion, forward references, and nested functions
must work; existing closures must be preserved; typed signatures are deferred to
section 4.

**Value / scope.** High; small–medium.

### 1.1 Design decisions (make these explicit)

1. **Grammar**: `func NAME(params) { body }` where `NAME` is a plain identifier.
   Keep the anonymous expression form `func(params) { body }` (a `FuncLit`) unchanged.
   Allow named functions **anywhere a statement is allowed** (top level and inside
   blocks), not just at file scope — this preserves rumo's scripting character and
   nested closures.
2. **Lowering (recursion)**: a named function is lowered to *exactly* the pattern the
   compiler already uses for `NAME := func(params) { body }`, i.e. **define the symbol
   first, then compile the `FuncLit`, then store the closure**. This reuses the
   existing self-reference capture machinery in `vm/compiler.go` (`compileAssign` +
   the `FuncLit` free-symbol handling around lines 593–703) and needs **no new opcode**.
3. **Forward/mutual recursion** falls out for free:
   - *Top level*: `NAME` becomes a `ScopeGlobal` symbol; the body reads the global at
     call time (after all top-level declarations have run), so `func f(){ g() }; func
     g(){ f() }` works.
   - *Nested*: the name is a `ScopeLocal` in the enclosing scope, so the function body
     (a child scope) resolves it as a **free variable**; the existing `OpNull` /
     `OpDefineLocal` / `OpGetLocalPtr` capture path binds it. This is the same code
     path that already makes `f := func(){ g() }; g := func(){ f() }` work.

### 1.2 Parser changes

File: `vm/parser/parser.go`, `vm/parser/stmt.go`, `vm/parser/encoding.go`.

1. Add a new statement node in `stmt.go`:

   ```go
   // FuncDeclStmt represents a named function declaration.
   // Syntax: func Name(params) { body }
   type FuncDeclStmt struct {
       FuncPos Pos
       Name    *Ident
       Type    *FuncType   // shares FuncType with FuncLit (params + varargs)
       Body    *BlockStmt
   }
   ```

   Implement `stmtNode()`, `Pos()`, `End()`, `String()` (e.g. `"func add(a, b) { ... }"`).

2. In `parseStmt()` (around line 698) the `token.Func` case currently falls through to
   `parseSimpleStmt(false)` (which parses a `FuncLit` expression). Change the dispatch
   so that when the statement starts with `func` **and the following token is an
   `Ident`** it is parsed as a declaration. Because the parser has no general token
   look-ahead (see `Parser` struct at `parser.go:101`), do this inside a small helper:

   ```go
   func (p *Parser) parseFuncDecl() Stmt
   ```

   Implementation sketch: call `p.expect(token.Func)`, then:
   - if `p.token == token.Ident`, parse the name via `p.parseIdent()`, then
     `params := p.parseIdentList()`, `body := p.parseBody()`, and return
     `&FuncDeclStmt{FuncPos: pos, Name: name, Type: &FuncType{FuncPos: pos, Params: params}, Body: body}`.
   - otherwise (no name) fall back to the existing expression path: treat the `func`
     as the start of a `FuncLit` (re-parse via `parseFuncLit`) and return an
     `ExprStmt`. The cleanest way is to **not consume `func` eagerly**: only commit to
     the declaration branch after seeing `func` + `Ident`; otherwise delegate to
     `parseSimpleStmt(false)`.
   - Then call `p.expectSemi()` (statement terminator) exactly like `parseStmt` does
     for simple statements.

   Add `token.Func` handling to `parseStmt`: route `token.Func` through a check —
   `func` + `Ident` ⇒ `parseFuncDecl`, else the existing `parseSimpleStmt(false)` path.

   **Look-ahead**: the parser has `p.token` (current) and the scanner has a byte-level
   `peek() byte` (`scanner.go:267`). To decide "is the next token `Ident`" you need a
   one-token look-ahead. Simplest: scan one token ahead by calling the scanner's
   `Scan()` and stashing it, or add a small `p.peek()` that caches the next token.
   This is the only place in this upgrade that needs look-ahead. Alternatively, avoid
   look-ahead entirely by parsing `func` + optional name unconditionally in
   `parseStmt` and falling back to `FuncLit` when the name is absent (see sketch
   above), which is unambiguous because `func { ... }` (no name, no params) is not a
   valid declaration.

3. Register `FuncDeclStmt` in `vm/parser/encoding.go` (AST node encode/decode), and add
   round-trip coverage in `vm/parser/encoding_test.go`.

### 1.3 Compiler changes

File: `vm/compiler.go`.

1. Add `case *parser.FuncDeclStmt:` to the `Compile(node)` type switch (near the other
   statement cases) that calls a new helper `c.compileFuncDecl(node)`.

2. `compileFuncDecl` mirrors the `:=` path of `compileAssign` (lines 1095–1209) but for
   a guaranteed-new symbol:

   ```go
   func (c *Compiler) compileFuncDecl(node *parser.FuncDeclStmt) error {
       name := node.Name.Name
       // redeclaration check in the current block, same rule as ':=':
       if _, depth, exists := c.symbolTable.Resolve(name, false); depth == 0 && exists {
           return c.errorf(node, "'%s' redeclared in this block", name)
       }
       symbol := c.symbolTable.Define(name)
       c.scopes[c.scopeIndex].decls = append(c.scopes[c.scopeIndex].decls,
           len(c.currentInstructions()))
       // drive self-recursion detection + defer/TCO warning:
       c.pendingFnName = name

       // compile the function body as a FuncLit (params → locals, body, closures).
       if err := c.Compile(&parser.FuncLit{Type: node.Type, Body: node.Body}); err != nil {
           return err
       }
       c.pendingFnName = ""

       switch symbol.Scope {
       case ScopeGlobal:
           c.emit(node, parser.OpSetGlobal, symbol.Index)
       case ScopeLocal:
           if symbol.LocalAssigned {         // set by the FuncLit capture path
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
   ```

   Notes / gotchas:
   - Reusing `c.Compile(&parser.FuncLit{...})` is fine because `FuncLit` compilation
     does not depend on being reached via `compileAssign`; it only uses
     `c.pendingFnName` (already set) and the surrounding symbol table.
   - `symbol.LocalAssigned` may become `true` inside the `FuncLit` capture path when the
     function body self-references `name` (nested case); handle both branches as above.
   - The `decls` bookkeeping keeps `goto`-over-declaration checks (see `LabeledStmt`
     handling, `compiler.go:400`) correct.

3. Verify the `collectTypeNames` forward-reference pass (`compiler.go:1400`) does not
   need changes: named functions are values, not types.

### 1.4 Runtime / serialization / verifier

- **No new opcodes, no VM changes, no verifier changes.** `FuncDeclStmt` compiles into
  existing `OpConstant`/`OpClosure` + `OpSetGlobal`/`OpDefineLocal`/`OpSetLocal`.
- AST encoding (section 1.2.3) is the only serialization change.

### 1.5 Tests

Parser (`vm/parser/parser_test.go`):
- `func add(a, b) { return a + b }` parses to `*FuncDeclStmt` with name `add`, two
  params, and a body.
- Anonymous `x := func(a, b) { return a + b }` still parses as `AssignStmt` whose RHS is
  `*FuncLit` (regression).
- `func(){ ... }` at statement position (no name) still compiles as an expression
  statement (regression), or errors clearly if disallowed — pick and test one.
- Nested `func outer() { func inner() { return 1 }; return inner() }`.

Compiler / VM (`vm/compiler_test.go`, `vm/vm_test.go`, `vm/testing/*.rumo`):
- Top-level `func fib(n) { if n < 2 { return n }; return fib(n-1) + fib(n-2) }; fib(10)`.
- Mutual recursion at top level (`f`↔`g`).
- Nested named function with closure capture of an outer local; verify the captured
  variable is shared (mutate and observe).
- Named function used as a value (assign `h := add`, pass to another func).
- Recursion that runs deep enough to prove TCO still applies (compare with the existing
  `name := func` TCO test) and a case proving the `defer`+self-recursion warning still
  fires for the named form.

Serialization: add a `FuncDeclStmt` to the AST encoding round-trip test.

---

## 2. Go-style `range` iteration — `for i, v := range xs { ... }`

**Goal.** Add Go-style `range` loops while keeping the existing `for … in …` form and
the `range(...)` builtin fully working.

**Value / scope.** High; medium. Reuse the existing iterator machinery in
`vm/compiler.go` (`compileForInStmt`, lines 1497–1605).

### 2.1 Design decisions (make these explicit)

1. **Key/value semantics differ from `in`, and that is the point.**
   - Existing `for v in xs` yields the **value** (parser synthesises `key = "_"`,
     `value = v`).
   - New `for k, v := range xs` yields **key, value**.
   - New `for k := range xs` yields the **key** only (single loop variable is the key).
   - New `for range xs` discards both.
   These must be preserved as distinct behaviours — do not unify the single-variable
   semantics.

2. **`range` is not a new keyword.** Keep `range` a plain identifier so `range(start,
   stop[, step])` (the builtin in `vm/builtins.go:299`, returning a `RangeObject`) keeps
   working everywhere. The `range` clause is only recognised **in a `for` header** after
   `:=`/`=` and only when the token is the bare identifier `range` (see parser notes).
   This is unambiguous because the current grammar has no `:=`/`=` in a for-header (the
   `in` form uses no assignment token), so `for i := range(1,5)` can still be read as
   "iterate a `range(...)` call" if we check for a following `(`.

3. **Assignment vs declaration.**
   - `for k, v := range xs` declares `k`/`v` in the loop scope (same as `in` today:
     `compileForInStmt` does `c.symbolTable.Define(...)` inside a forked scope).
   - `for k, v = range xs` reuses existing outer variables (assignment form).
   - Closure capture follows the existing rule: each iteration's loop variable is
     captured by reference (same behaviour as `for … in …` today) — document this, do
     not change it unless explicitly requested. (Go 1.22+ per-iteration semantics are
     **out of scope** for this plan; keep rumo's existing capture model.)

4. **Reuse `OpIteratorInit`/`OpIteratorNext`/`OpIteratorKey`/`OpIteratorValue`.** The
   `RangeObject`, arrays, maps, strings, and struct instances are already `Iterable`;
   no new runtime type is needed. `range(…)` returns a `RangeObject` which already
   iterates as key=index/step values.

### 2.2 Parser changes

Files: `vm/parser/parser.go`, `vm/parser/stmt.go`, `vm/parser/encoding.go`.

1. Extend `ForInStmt` (in `stmt.go`, lines 231–259) OR add a new node. **Recommended:
   add a new `ForRangeStmt` node** to avoid disturbing the `in` path and to keep the
   two grammars' semantics visibly distinct:

   ```go
   // ForRangeStmt represents a Go-style range loop.
   //   for k, v := range xs { ... }
   //   for k := range xs     { ... }   // Value == nil
   //   for range xs          { ... }   // Key == nil, Value == nil
   //   for k, v = range xs   { ... }   // Tok == token.Assign
   type ForRangeStmt struct {
       ForPos   Pos
       Key      *Ident   // nil ⇒ discard key
       Value    *Ident   // nil ⇒ discard value (single-var form)
       Tok      token.Token // token.Define or token.Assign
       Iterable Expr
       Body     *BlockStmt
   }
   ```

   Implement `stmtNode()`, `Pos()`, `End()`, `String()`. Register in
   `vm/parser/encoding.go`.

2. In `parseForStmt()` (`parser.go:748`), after consuming `for` and before the existing
   `for {}` / `for … in …` / C-style handling, detect the range form. Approach:

   - If the header matches `[idents] (:=|=) range`, parse a `ForRangeStmt`.
   - Concretely: parse the LHS identifier list with the existing `parseSimpleStmt(true)`
     machinery is **not** sufficient because it would treat `range` as a callable
     identifier. Instead, write a dedicated `parseForRangeClause()`:

     ```
     after 'for':
       if token is Ident and next token is Comma or Define/Assign:
           parse key/optional value idents and the ':=' / '=' token
       else if token is Define/Assign and next is 'range':
           parse 'for range xs' (both nil)
       expect identifier 'range' (check token == Ident && tokenLit == "range" &&
           NOT followed by '('  — see look-ahead below)
       iterable := parseExpr()
       body := parseBlockStmt(); expectSemi()
     ```

   - The **look-ahead** to distinguish `range` (clause) from `range(...)` (call): the
     scanner exposes byte-level `peek() byte` (`scanner.go:267`) but not token-level
     look-ahead. Add a minimal one-token look-ahead to the parser (a cached next token
     field populated via the scanner's `Scan()`), or equivalently check that the
     identifier `range` is not immediately followed by `(` (skipping whitespace). Use
     this only in the for-header. If the parser already cannot look ahead, prefer the
     "bare `range` not followed by `(`" byte check to avoid a larger refactor.

   - Keep the existing `for {}`, `for … in …`, and C-style `for init; cond; post {}`
     branches untouched. The `in` branch is triggered by `parseSimpleStmt(true)`
     returning a `*ForInStmt` (existing code at `parser.go:777`); ensure the new range
     branch is checked **before** that so `for i, v := range xs` is not misparsed.

3. If you choose to extend `ForInStmt` instead of a new node, add a `Tok token.Token`
   field and a `Range bool` field, and update every existing `ForInStmt` construction
   site (there is one in `parseSimpleStmt`, `parser.go:1215`) plus the `String()` and
   encoding. The new-node approach is preferred for clarity.

### 2.3 Compiler changes

File: `vm/compiler.go`.

1. Add `case *parser.ForRangeStmt:` to the `Compile` switch (next to `ForInStmt`,
   line 384) routing to `c.compileForRangeStmt(node)`.

2. `compileForRangeStmt` is a near-copy of `compileForInStmt` (lines 1497–1605) with
   three differences:

   - It must handle **`Key == nil`** (discard key) and **`Value == nil`** (single-var
     form ⇒ discard value), instead of synthesising `"_"`. When `Key == nil` or
     `Value == nil`, skip the corresponding `OpIteratorKey`/`OpIteratorValue` emit block
     entirely.
   - For `Tok == token.Assign` (reassignment form), resolve the existing `Key`/`Value`
     symbols with `c.symbolTable.Resolve(name, false)` and emit `OpSetLocal`/
     `OpSetGlobal`/`OpSetFree` instead of `Define`. For `Tok == token.Define`, use
     `Define` exactly like today.
   - Keep the hidden `:it` iterator symbol, the `OpIteratorInit`/`OpIteratorNext`
     sequence, `enterLoop`/`leaveLoop`, and break/continue patching **identical** to
     `compileForInStmt`.

   To avoid duplicating ~110 lines, extract the shared body of `compileForInStmt` into a
   helper (e.g. `compileIterFor(stmt, key, value, define, iterable, body)`) and have
   both callers use it. This is the recommended refactor; if you prefer minimal churn,
   duplicate and clearly comment the two functions.

### 2.4 Runtime / serialization / verifier

- No new opcodes, no VM changes, no verifier changes. Only the AST node (encoding) is
  new.

### 2.5 Tests

Parser:
- `for k, v := range xs {}` → `*ForRangeStmt` with Key=`k`, Value=`v`, Tok=Define.
- `for k := range xs {}` → Value nil.
- `for range xs {}` → Key and Value nil.
- `for k, v = range xs {}` → Tok=Assign.
- `for v in xs {}` still → `*ForInStmt` (regression).
- `xs := range(1, 5)` still parses `range` as a builtin call (regression).
- `for v in range(1, 5) {}` still works (regression).

Compiler / VM (fixtures in `vm/testing/*.rumo` + `vm/vm_test.go`):
- `for i, v := range [10, 20, 30] { … }` yields `(0,10),(1,20),(2,30)` in order.
- `for i := range [10, 20, 30] { … }` yields keys `0,1,2` only.
- `for k, v := range {a:1, b:2} { … }` (map) yields both key and value.
- `for range [1,2,3] { … }` runs the body exactly `len` times.
- `for i := range(2, 5)` iterates the `RangeObject` keys `2,3,4` (proves the builtin and
  the new clause coexist).
- Reassignment form `for i, v = range xs` over existing variables updates them.
- Break/continue inside the range loop; a nested loop to prove `continue` targets the
  right loop.

---

## 3. Struct literals — `Point{x: 1, y: 2}`

**Goal.** Allow constructing a user-defined struct value with an explicit literal
`Point{...}` instead of only `Point(...)` or `Point({...})`. Reuse the existing
constructor validation (`vm/types.go`: `UserType.Call` → `callStruct` →
`fillFromMap` / positional zero-fill).

**Value / scope.** High; medium.

### 3.1 Design decisions (make these explicit)

1. **Only named (`keyword`) fields, never positional, and every field is optional.**
   The existing constructor accepts either a single map (`Point({x:1})`) or positional
   args with zero-fill. For the literal, choose **named fields only** and treat missing
   fields as their **zero value** — this matches rumo's existing constructor rules
   (`fillFromMap` zero-fills missing fields) and avoids inventing Go's positional
   field-count rules, which would contradict the existing constructor semantics.
   Rationale: `Point{x: 1}` must be valid and set `y` to its zero value.
   (Go's own `Point{1, 2}` positional form is explicitly **out of scope**.)

2. **A struct literal is only valid for a declared `type X struct { ... }`.** The
   compiler must resolve `Point` to a known struct type (via the `collectTypeNames`
   pre-pass and the `UserType` metadata already emitted by `compileType`,
   `vm/compiler.go:2679`). If `Point` is not a known struct type, fall back to the
   existing map-literal interpretation **only where that is unambiguous**; otherwise
   report a clear error. See 3.2 for the parsing ambiguity.

3. **Lowering.** A struct literal compiles to: push the `UserType` value for `Point`
   (a constant), push a single `Map` built from the field entries (via existing
   `OpMap`), then `OpCall` with 1 argument — i.e. it lowers to `Point({x: 1, y: 2})`.
   This reuses `UserType.callStruct`'s single-map path **exactly**, including field
   validation, unknown-field rejection, and zero-fill. No new opcode.

### 3.2 Parser changes

Files: `vm/parser/parser.go`, `vm/parser/expr.go`, `vm/parser/encoding.go`.

1. Add a node in `expr.go`:

   ```go
   // StructLit represents a struct literal: TypeName{ key: value, ... }.
   type StructLit struct {
       TypeName *Ident
       LBrace   Pos
       Elements []*MapElementLit // reuse the map element node (key/value pairs)
       RBrace   Pos
   }
   ```

   Implement `exprNode()`, `Pos()`, `End()`, `String()`. Register in
   `vm/parser/encoding.go`. (Reusing `MapElementLit` keeps encoding simple.)

2. **Parsing ambiguity.** `Point{...}` is syntactically identical to a *map literal
   whose key is an identifier* `Point{...}`? No — a map literal is `{ k: v }` with no
   leading identifier. The ambiguity is: in expression position, `Ident {` is currently
   impossible (identifiers are not followed by a block), so the parser can **unambiguously
   recognise `Ident` + `{`** as a struct literal. The real ambiguity the UPGRADE file
   flags is inside **control-clause headers** (`if`, `for`, `switch`), where `{` can
   also start a block:

   - `if x { ... }` — `{` starts the block, not a struct literal.
   - `x := T{a:1}; if x.a > 0 { ... }` is fine.
   - The parser already tracks `exprLevel` (`< 0` in a control clause, `>= 0` in an
     expression — see `parser.go:108` and its use in `parseForStmt`/`parseSwitchStmt`).
     Use it: **only** treat `Ident {` as a struct literal when `p.exprLevel >= 0`
     (i.e. we are inside an expression context, not a bare control-clause header).

   Implementation: in `parseOperand` (the `token.Ident` branch, `parser.go:392`), after
   parsing the identifier, if the next token is `{` and `p.exprLevel >= 0`, parse a
   `StructLit`; otherwise return the `Ident` as today. Add a helper `parseStructLit(typeName *Ident)`.

   - Parse the body with the existing `parseMapElementLit()` loop logic (key `:`
     value, comma-separated), reusing `MapElementLit`. Do **not** allow a trailing
     comma-less extra `}` semantics to differ from map literals.

3. **Blocks vs literals in headers**: because struct literals are gated on
   `p.exprLevel >= 0`, existing `if x { }`, `for { }`, and `switch { }` headers are
   unaffected. Add explicit parser tests for `if p := Point{x: 1}; p.x > 0 { }` and
   `for p := Point{x: 1}; p.x > 0; p = p { }`.

### 3.3 Compiler changes

File: `vm/compiler.go`.

1. Add `case *parser.StructLit:` to the `Compile` switch. Compile as:

   ```
   // resolve the type name to the UserType constant.
   // (collectTypeNames already ran; the type must exist.)
   resolve 'Point' via c.symbolTable.Resolve(node.TypeName.Name, false)
       -> must be a known struct type; error otherwise.
   emit OpGetGlobal/OpGetLocal/OpGetFree/OpGetBuiltin for the type symbol
   // build the field map
   for each element: compile key (constant string), compile value
   emit OpMap, len(elements)*2
   emit OpCall, 1, 0        // Point(map)
   ```

   The type symbol already holds the `*UserType` object (emitted as a constant +
   `OpSetGlobal`/`OpDefineLocal` by `compileType`, `compiler.go:2770`). To validate
   that it is a **struct** type, you may either:
   - (compile-time) look the name up in `c.knownTypes` and additionally record
     struct-ness in a compiler-side map (extend `collectTypeNames` to record
     `UserTypeKind`), or
   - (run-time) let `Point(map)` fail naturally if `Point` is not a struct type
     (`callStruct` vs `callFunc` vs `callValue`).
   Recommended: do the **compile-time check** by recording struct type names during
   `collectTypeNames`/`compileType`, and emit a clear compile error for non-struct
   types. Unknown identifiers should still be a compile error ("unresolved reference")
   via the normal `Resolve` failure.

2. If the compiler cannot resolve the type name (it is not a declared type), fall back
   to compiling the literal as a plain `MapLit` **only** if you decide map literals
   `Ident{...}` should be supported — but they are not currently valid, so the safe
   default is a **compile error** rather than a silent map literal. Document the choice.

### 3.4 Runtime / serialization / verifier

- No new opcodes, no VM changes, no verifier changes. `UserType.callStruct` (the map
  path) already performs field validation, unknown-field rejection, and zero-fill.
- AST encoding for `StructLit` in `vm/parser/encoding.go`.

### 3.5 Tests

Parser:
- `Point{x: 1, y: 2}` → `*StructLit` with two elements; `String()` round-trips.
- `Point{x: 1}` (missing field) parses; VM zero-fills `y`.
- `if x { }` and `for { }` still parse (block, not struct literal) — regression.
- `if p := Point{x: 1}; p.x > 0 { }` parses (header init statement + struct literal).

Compiler / VM (`vm/vm_test.go`, `vm/testing/*.rumo`):
- `type Point struct { x, y int }; p := Point{x: 1, y: 2}; p.x` → `1`, `p.y` → `2`.
- `Point{x: 1}` → `y` is zero (`0`).
- `Point{x: 1, z: 3}` → compile or run-time error about unknown field `z`.
- `Point{x: "s"}` → type mismatch error (field `x` wants `int`).
- Nested struct: `type Rect struct { tl, br Point }; Rect{tl: Point{x: 1, y: 2}, br: Point{x: 3}}`.
- `p := Point{x: 1, y: 2}; q := Point{x: 1, y: 2}; p == q` → true (instance equality).
- Non-struct type in literal (`MyInt{...}`) → clear compile error.

---

## 4. Typed function literals and `var` declarations

**Goal.** Add `var` declarations with optional type annotations, and typed function
literals (`func(int) int`) usable as `var` initializers. Existing typed *function
types* (`type Handler func(int) int`) and their runtime validation in
`vm/type_test.go` / `vm/types.go` are the starting point.

**Value / scope.** Medium–high; medium–large.

### 4.1 Design decisions (make these explicit)

1. **Annotations enforce types at runtime, not compile time.** This matches the
   existing model: function wrappers validate arguments/results at run time
   (`UserType.callFunc`, `vm/types.go:200`), and dynamic variables remain available.
   The compiler performs **structural** checks only (a `var` of unknown type is a
   compile error; a function type with unknown param/result types is a compile error),
   not value-flow checking. Update `README.md` wording accordingly (see section 7).

2. **`var` grammar (additive, Go-flavoured but relaxed):**
   - `var x`              — declare, zero value `undefined`.
   - `var x = expr`       — declare, infer (identical to `x := expr`).
   - `var x Type`         — declare, **typed zero value** (reuse `zeroForType`,
     `vm/types.go:446`).
   - `var x Type = expr`  — declare, **coerce/validate** `expr` to `Type` (reuse
     `coerceToDeclared`, `vm/types.go:357`).
   - `var x func(int) int = func(a) { return a }` — typed **function** variable: wrap
     the callable with runtime arg/result validation (reuse `UserType.callFunc`
     wrapping, or extract that wrapping into a shared helper).
   - Grouped `var ( x int; y = 2 )` — optional; support it only if cheap, otherwise
     defer (document that it is not yet supported).
   - Multiple names `var x, y int` — support (names share the type, mirroring the
     struct-field parser). `var x, y = a, b` without a type — support via existing
     tuple assign.

3. **Reassignment re-validates.** `var x int = 1; x = 2` must check `2` is an `int` on
   reassignment. This requires remembering a variable's declared type. Extend the
   symbol table (`vm/symbols.go`) with an optional `DeclType string` field on `Symbol`
   (empty = untyped). On any `=` assignment to a symbol whose `DeclType` is set, the
   compiler emits a validation (see 4.3). `:=` may not redeclare a typed var in the
   same block (existing redeclare rule already covers it).

4. **Scope of this section (recommended split).** Land in two sub-steps:
   - **4a.** `var` with value types (`int`, `int64`, `float`/`float64`, `string`,
     `bool`, `bytes`, `char`, `array`, `map`, …) + typed zero values + reassignment
     validation.
   - **4b.** Typed function variables `var f func(...) R = func(...) { ... }` and
     typed function literals as `var` initializers (parse `func(...) R` in expression
     position, wrap with validation).
   Each sub-step is independently testable and shippable.

### 4.2 Parser changes

Files: `vm/token/token.go`, `vm/parser/scanner.go`, `vm/parser/parser.go`,
`vm/parser/stmt.go`, `vm/parser/type.go`, `vm/parser/encoding.go`.

1. **Token**: add `Var` keyword in `vm/token/token.go` (inside `_keywordBeg.._keywordEnd`),
   string `"var"`, and it is auto-registered by `init()`. The scanner picks up keywords
   from `Lookup`, so no scanner change is needed for the identifier itself (only if a
   two-char operator is added — none here).

2. **AST**: add a statement node in `stmt.go`:

   ```go
   // VarStmt represents a var declaration.
   //   var name Type        (Type may be nil ⇒ untyped / infer)
   //   var name Type = expr
   //   var name = expr
   //   var a, b Type
   type VarStmt struct {
       VarPos  Pos
       Names   []*Ident      // one or more names sharing the same Type/init
       Type    Expr          // nil ⇒ infer / untyped
       Values  []Expr        // nil ⇒ zero value; len==0 or len==len(Names)
   }
   ```

   Implement `stmtNode()`, `Pos()`, `End()`, `String()`. Register in
   `vm/parser/encoding.go`.

3. **Parsing**: add `case token.Var:` in `parseStmt()` (`parser.go:698`) routing to
   `parseVarStmt()`. `parseVarStmt`:
   - consume `var`, parse one or more comma-separated identifiers;
   - if next is `Ident`/`Func`/`Struct` (a type expression), parse the type via the
     existing `parseTypeExpr()` — but **extend `parseTypeExpr`** to also accept a
     `func(...) R` signature via `parseTypedFuncType()` (currently `parseTypeExpr`
     only accepts identifiers, `parser.go:1677`). Add a `token.Func` branch that
     returns the `*TypedFuncType`.
   - if next is `=`/`:=`, parse the initializer expression list (reuse `parseExprList`).
   - `expectSemi()`.
   - Grouped `var ( ... )`: if the token after `var` is `(` and you chose to support
     it, parse repeated `VarStmt`s until `)`. Otherwise emit a clear "not supported"
     error.

   **Typed function literal in expression position** (sub-step 4b): `parseOperand`'s
   `token.Func` branch (`parser.go:472`) currently always calls `parseFuncLit()`
   (anonymous `func(params){body}`). For a *type-only* signature `func(int) int` with
   no body, `parseFuncLit` would fail at the body. Add a check: when the token after
   `func` is `(` and the parameter list is typed (matches `parseTypedParamList`) and
   there is **no `{` body**, parse a `TypedFuncType` (expression). The existing
   `parseTypedFuncType` already does this; expose it for expression position, or add a
   look-ahead that decides between `FuncLit` (has a body) and `TypedFuncType` (no body).
   Because `FuncLit` params are untyped identifiers and `TypedFuncType` params carry
   types, the two grammars are distinguishable by whether the parameter list contains
   types.

4. **Type name resolution** stays as today: `compileType`/`collectTypeNames` +
   `isKnownType` (`compiler.go:2812`) validate that type names are known at compile
   time; dotted names (`pkg.Type`) are accepted permissively.

### 4.3 Compiler changes

File: `vm/compiler.go` (+ `vm/symbols.go` for the `DeclType` field).

1. `Symbol.DeclType string` in `vm/symbols.go`; default empty.

2. Add `case *parser.VarStmt:` to `Compile`, routing to `c.compileVarStmt(node)`.

   `compileVarStmt` behaviour:
   - Resolve the type name to a canonical string (reuse `typeExprName`,
     `compiler.go:2792`); validate with `c.isKnownType`.
   - Define each name via `c.symbolTable.Define(name)` (with redeclare check, same as
     `compileAssign` `:=`), set `symbol.DeclType = typeName` (empty if no type).
   - If there is **no initializer** (`Values == nil`): emit the typed zero value
     constant (call `zeroForType(typeName)` and `c.addConstant`) — or `OpNull` for
     untyped `var x`. Then store (`OpSetGlobal`/`OpDefineLocal`).
   - If there **is** an initializer:
     - `var x = expr` (no type): identical to `x := expr` — reuse `compileAssign`
       logic.
     - `var x Type = expr`: compile `expr`, then **validate/coerce** to `Type` at
       runtime. Reuse the existing coercion by emitting a call to a hidden helper or by
       generating the check inline. Recommended: reuse `coerceToDeclared` through a new
       internal builtin or by having `compileVarStmt` emit `OpCall` to a small
       `*BuiltinFunction` constant that wraps `coerceToDeclared(typeName, v)`. Prefer a
       hidden builtin (append-only in `builtins.go init()`, e.g. `__coerce`) so the
       logic lives in Go and stays consistent with struct-field coercion.
     - `var f func(...) R = func(...) {...}` (sub-step 4b): compile the `FuncLit`,
       then wrap it in a validating `*BuiltinFunction` (extract the wrapping from
       `UserType.callFunc`, `vm/types.go:200`, into a reusable helper like
       `wrapTypedFunc(typeName, params, result, fn)`), and store the wrapper.
   - Multi-name tuple `var a, b = x, y` / `var a, b int = x, y`: reuse
     `compileTupleAssign` with per-name validation.

3. **Reassignment validation** (in `compileAssign`, `compiler.go:1064`): after
   resolving the LHS symbol for `token.Assign` (and compound assigns that produce a
   value), if `symbol.DeclType != ""`, emit the same `__coerce` validation before the
   store. Skip for `Define` (that is `var`/`:=` territory, handled above). For
   selector writes (`a.b = x` where `a` is a struct instance), the existing
   `StructInstance.IndexSet` already validates field types — no change needed there.

4. `collectTypeNames` / `isKnownType` already validate type names used in struct/func
   declarations; ensure `var` type annotations go through the same validation path so
   `var x NotAType` is a compile error.

### 4.4 Runtime / serialization / verifier

- New hidden builtin `__coerce` (append-only) with signature
  `__coerce(typeName:string, value:object) -> object` (returns coerced value or a
  runtime error). Add to `vm/builtins.go init()` **at the end** and note the bytecode
  index change.
- Extract `wrapTypedFunc` from `UserType.callFunc` so both `type X func(...)` and
  `var f func(...) R = ...` share it. No new opcodes.
- `Symbol.DeclType` is compiler-side only (not serialized into bytecode beyond the
  emitted validation instructions), so no verifier/serialization change beyond the AST
  `VarStmt` encoding.

### 4.5 Tests

Parser:
- `var x int`, `var x int = 1`, `var x = 1`, `var x` parse to `*VarStmt` with the right
  `Names`/`Type`/`Values`.
- `var a, b int = 1, 2` parses (multi-name).
- `var f func(int) int = func(a) { return a }` parses (typed function literal).
- Existing `:=` still parses (regression).

Compiler / VM (`vm/vm_test.go`, `vm/type_test.go`, `vm/testing/*.rumo`):
- `var x int` → `x == 0`; `var s string` → `s == ""`; `var b bool` → `b == false`.
- `var x int = 5; x = "no"` → runtime type-mismatch error on reassignment.
- `var x int = 5; x = 7` → ok.
- `var f func(int) int = func(a) { return a * 2 }; f(21)` → `42`.
- `var f func(int) int = func(a) { return a * 2 }; f("x")` → arg type-mismatch error.
- Typed func with a result type mismatch → runtime error.
- Unknown type annotation `var x Bogus` → compile error.
- Dynamic variables still work untyped (`y := anything`).

---

## 5. Go-style channel operators — `ch <- v`, `<-ch`

**Goal.** Add Go-style send (`ch <- v`) and receive (`<-ch`) operators alongside the
existing `ch.send(v)` / `ch.recv()` / `ch.close()` surface and `select`. Especially
useful together with `select`, which must recognise the new forms.

**Value / scope.** Medium–high; medium–large. Not just parsing — decide result/error
semantics.

### 5.1 Design decisions (make these explicit)

1. **`<-` is a single new operator token** (`token.Arrow` or `token.LArrow`), added to
   the operator range in `vm/token/token.go` and recognised in `scanner.go`
   `switch2`/`switch3` (be careful it does not collide with `<`, `<=`, `<<`, `<<=`).
   It is used as **unary receive** in expression position and **send** in statement
   position, exactly as in Go.

2. **Send `ch <- v` is a statement, not an expression.** It produces no value. This
   avoids silently discarding the send result. Compile to a new `OpSendChan` opcode.
   On a closed channel, raise a **runtime error** (`ErrSendOnClosedChannel`, already
   used by `select` and `objchan`); this matches Go's panic-on-closed-send and rumo's
   existing `objchan.send` semantics. The old `ch.send(v)` **expression** form stays
   unchanged (it remains available for callers who want an error value / explicit
   handling).

3. **Receive `<-ch` is a unary expression** producing the received value, or
   `undefined` when the channel is closed (matching `ch.recv()`'s current behaviour in
   `chan.go:118`). Compile to a new `OpRecvChan` opcode.

4. **Two-result receive `v, ok := <-ch`** reports whether the value came from an open
   channel: `ok == true` when received from an open channel, `false` when the channel
   is closed and empty (Go semantics, and consistent with `select`'s `recvOk`). Compile
   to a new `OpRecvChan2` opcode that pushes `value` then `ok`; bind both via the
   existing tuple-assignment path (`compileTupleAssign`, `compiler.go:993`). This is the
   only way to distinguish a received `undefined` value from a closed channel.

5. **`select` must recognise both spellings.** Extend `parseSelectComm`
   (`compiler.go:2012`) so each `case` accepts: `case <-ch:`, `case v := <-ch:`,
   `case v, ok := <-ch:`, `case ch <- v:`, in addition to the existing
   `case ch.recv():` / `case ch.send(v):` method forms. Both lower to the same
   `selectCommInfo` (op 0 recv / op 1 send) consumed by `compileSelectStmt`/`__select`
   — the runtime `__select` helper already returns `[chosenIdx, recvValue, recvOk]`, so
   no runtime change is needed there.

6. **Statement vs expression results**: statement-send discards the result by design
   (decision 2). Do **not** silently ignore receive errors — `<-ch` never errors on a
   closed channel (it returns `undefined`); any other channel error (abort/cancel) is a
   runtime error propagated by the VM. Document this clearly.

### 5.2 Parser / token changes

Files: `vm/token/token.go`, `vm/parser/scanner.go`, `vm/parser/parser.go`,
`vm/parser/expr.go`, `vm/parser/stmt.go`, `vm/parser/encoding.go`.

1. **Token**: add `Arrow` (`<-`) in the operator range; add its string. Update the
   scanner `switch2`/`switch3`/`switch4` to produce `Arrow` for `<-` (and keep `<=`,
   `<<`, `<<=`, `<` distinct).

2. **AST**:
   - Reuse `UnaryExpr` for receive: `&UnaryExpr{Token: token.Arrow, Expr: ch}`.
   - Add a send statement node in `stmt.go`:

     ```go
     // SendStmt represents a channel send statement: ch <- v
     type SendStmt struct {
         Chan  Expr
         Arrow Pos
         Value Expr
     }
     ```
     Implement `stmtNode()`, `Pos()`, `End()`, `String()`. Register in encoding.

3. **Parsing**:
   - In `parseUnaryExpr` (`parser.go:220`), add a `token.Arrow` case that consumes the
     arrow and parses the operand (receive `<-ch`). Precedence: same as other unary
     operators (highest).
   - In `parseSimpleStmt` / statement dispatch, recognise `expr <- expr`. Because `<-`
     now tokens, `ch <- v` will be parsed by `parseExprList` → `parseBinaryExpr`? No:
     give `Arrow` **no binary precedence** (`Precedence()` returns `LowestPrec`, or
     exclude it), so `ch <- v` does not parse as a binary expression. Instead, handle it
     as a **statement**: after `parseExprList()` in `parseSimpleStmt`, if the current
     token is `Arrow`, parse a `SendStmt` (consume arrow, parse the value expression).
     This mirrors how `IncDecStmt` is detected (`parser.go:1242`).
   - In `parseCommClause` (`parser.go:985`), the `case` comm is parsed via
     `parseSimpleStmt(false)`; ensure `case ch <- v:` and `case <-ch:` flow through the
     new send/receive parsing and are recognised by the compiler's `parseSelectComm`
     (see 5.3).

### 5.3 Compiler changes

File: `vm/compiler.go`, `vm/parser/opcodes.go`, `vm/vm.go`, `vm/verify.go`.

1. **New opcodes** in `vm/parser/opcodes.go` (all zero-operand, stack-based):

   ```
   OpSendChan   // stack: [chan, value] -> []            (send, no result)
   OpRecvChan   // stack: [chan]          -> [value]      (receive)
   OpRecvChan2  // stack: [chan]          -> [value, ok]  (two-result receive)
   ```

   Update `OpcodeNames` (`"SENDCHAN"`, `"RECVCHAN"`, `"RECVCHAN2"`), `OpcodeOperands`
   (`{}` for all three), and let `OpcodeLayouts` regenerate from `init()`.

2. **Compiler cases**:
   - `*parser.SendStmt`: compile `Chan`, compile `Value`, emit `OpSendChan`.
   - `*parser.UnaryExpr` with `Token == token.Arrow`: compile `Expr`, emit `OpRecvChan`.
   - Two-result receive: in `compileAssign`/`compileTupleAssign`, when `len(lhs) == 2`
     and the single RHS is `*parser.UnaryExpr{Token: token.Arrow}` and `len(rhs) == 1`,
     compile the channel and emit `OpRecvChan2` instead of `OpRecvChan`, then bind both
     LHS identifiers from the two pushed values (verify the pop order against
     `compileTupleAssign`, `compiler.go:993`). Single-result contexts emit `OpRecvChan`.
   - Extend `parseSelectComm` to recognise the new forms and return the same
     `selectCommInfo` (op 0 with optional lhs for recv; op 1 with valExpr for send).
     Specifically add: `ExprStmt` wrapping `*UnaryExpr{Arrow}` → recv (no lhs); `ExprStmt`
     wrapping `*SendStmt` → send; `AssignStmt` whose RHS is `*UnaryExpr{Arrow}` → recv
     with lhs (1 or 2 identifiers).

3. **VM dispatch** (`vm/vm.go`): implement the three opcodes in the run loop:
   - `OpSendChan`: pop value, pop channel; require `*Chan`; call
     `chan.core.Send(ctx, value)`; propagate error (e.g. `ErrSendOnClosedChannel`); push
     nothing.
   - `OpRecvChan`: pop channel; require `*Chan`; call `chan.core.Recv(ctx)`; push
     `UndefinedValue` if the returned value is nil, else the value.
   - `OpRecvChan2`: as `OpRecvChan`, but also push `TrueValue`/`FalseValue` for the
     open/closed `ok`. (The `ChanCore.Recv` currently returns `(Object, error)` with a
     nil/`undefined` sentinel for closed; to compute `ok` faithfully you must know
     whether the channel was closed — see `LocalChanCore`/`objchan.recv` in
     `routine.go` and add a small "closed" signal if `Recv` does not already expose it.
     The `select` path already computes `recvOk` via `reflect.Select`; mirror that
     closed-detection in `objchan.recv` or return an explicit ok from a new
     `Recv2(ctx)`.)

4. **Verifier** (`vm/verify.go`): add the three opcodes to the known-opcode/width check
   (zero operands) and any stack-depth analysis used during verification.

### 5.4 Serialization

- Opcodes are already covered by the opcode table (section 0.3.2). The `SendStmt` AST
  node needs encoding in `vm/parser/encoding.go`. `UnaryExpr` already encodes `Token`
  (an `int`), so no change there beyond ensuring the token value round-trips.

### 5.5 Tests

Parser:
- `ch <- v` → `*SendStmt`; `<-ch` → `*UnaryExpr{Arrow}`.
- `select { case <-ch: …; case ch <- 1: …; default: … }` parses.
- `case v := <-ch:` and `case v, ok := <-ch:` parse in a select.
- `a <- b <- c` is a parse error (send is a statement, not chainable) or a clear error.
- `<=`, `<<`, `<<=` still tokenise correctly (scanner regression).

Compiler / VM (`vm/chan_test.go`, `vm/vm_test.go`, `vm/testing/*.rumo`):
- Buffered chan: `c := chan(1); c <- 42; v := <-c; v == 42`.
- Unbuffered handoff between two `go` routines using `<-` and `ch <-`.
- Closed chan receive: `c := chan(1); c <- 1; c.close(); <-c` → `1` then `undefined`
  (two receives after close).
- Two-result: `c := chan(1); c <- 7; c.close(); v, ok := <-c` → `v == 7, ok == true`;
  next `v2, ok2 := <-c` → `ok2 == false`.
- Send on closed channel → runtime error `ErrSendOnClosedChannel`.
- `select` with the new forms: `select { case v := <-c: …; case c <- x: …; default: … }`
  behaves identically to the method-form select (compare against existing tests).
- Cancellation: a blocked `<-c` unblocks on `Abort`/context cancel (reuse the existing
  `routine_test.go` abort coverage).

---

## 6. Go-style imports — `import "fmt"` / grouped imports

**Goal.** Add Go-style `import "name"` (and optionally grouped) declarations while
keeping the expression form `import("name")` working. Bind names through the existing
module map and source filesystem; do **not** imply Go packages, automatic stdlib
access, or exported-name rules.

**Value / scope.** Medium; medium.

### 6.1 Design decisions (make these explicit)

1. **`import "name"` binds the module value to an identifier.** The imported module's
   exported value becomes a variable in the current scope whose name is the module name
   (the string between quotes). For `import "fmt"`, the name `fmt` is bound — exactly
   what a user today writes as `fmt := import("fmt")`. For dotted/relative names
   (e.g. `"path/to/mod"`), the bound identifier is the last path component (`mod`), or
   an explicit alias when `import mod "path/to/mod"` / `import "path/to/mod" as mod` is
   supported (pick one spelling and document it; recommend Go's `import alias "path"`).

2. **No Go package semantics.** The string is resolved through `ModuleMap` (builtin and
   source modules) and, if enabled, the source filesystem (the `allowFileImport` /
   `importDir` / `importBase` path in `vm/compiler.go:800`), exactly like
   `import("...")` today. No automatic stdlib access — the host still opts in via
   `Script.SetImports` / `rumo.GetModuleMap(...)`.

3. **Lowering.** A Go-style import is a statement that lowers to the same code the
   expression form emits: `name := import("name")`. To reuse logic without duplicating
   the whole `ImportExpr` branch (compiler `case *parser.ImportExpr`, `compiler.go:775`),
   factor that branch into a helper `compileImportExpr(moduleName, node)` that both the
   expression and the declaration call. The declaration then emits the module value and
   stores it into the freshly defined symbol (global or local).

4. **Grouped imports** `import ( "fmt"; "json"; m "math" )` are sugar for a sequence of
   single declarations. Support them if cheap; otherwise document them as unsupported.
   Multiple single `import "x"` statements at file scope are the primary form.

5. **Cycle/scope safety**: imports at file scope define **global** symbols; imports
   inside a block define **local** symbols (allowed, though unusual). Reuse the existing
   cyclic-import check (`checkCyclicImports`, `compiler.go:1607`) — it keys off
   `modulePath`, which is unaffected by the new statement form.

### 6.2 Parser changes

Files: `vm/parser/parser.go`, `vm/parser/stmt.go`, `vm/parser/encoding.go`.

1. **AST** node in `stmt.go`:

   ```go
   // ImportStmt represents a Go-style import declaration.
   //   import "name"
   //   import alias "name"
   type ImportStmt struct {
       ImportPos Pos
       Alias     *Ident   // nil ⇒ bind the module's last path component
       ModuleName string  // unquoted module name
   }
   ```

   Implement `stmtNode()`, `Pos()`, `End()`, `String()`. Register in encoding.

2. **Parsing**: `parseStmt()` currently has `token.Import` in the "simple statements"
   list (which parses `import("name")` via `parseImportExpr`). Change the dispatch so
   `token.Import` is handled by a new `parseImportStmt()` when the token **after**
   `import` is a `String` (declaration form), and falls back to the expression form
   (`parseImportExpr`) when it is `(`. Requires the same one-token look-ahead introduced
   in section 1.2 (or the byte-peek technique). `parseImportStmt`:
   - consume `import`;
   - optional alias: if `p.token == token.Ident`, parse it as `Alias`;
   - expect a `String` literal, unquote via `strconv.Unquote` (same as `parseImportExpr`,
     `parser.go:495`);
   - `expectSemi()`.

   Grouped form: if after `import` the token is `(`, parse `String`/alias entries until
   `)` and return a `BlockStmt`-like sequence of `ImportStmt`s (or a single
   `ImportStmt` list node if you add one). Recommend a simple loop that emits multiple
   `ImportStmt` nodes into the statement list to avoid a new grouping node.

### 6.3 Compiler changes

File: `vm/compiler.go`.

1. Factor the body of `case *parser.ImportExpr:` (`compiler.go:775`) into
   `func (c *Compiler) compileImport(moduleName string, node parser.Node) error` that
   emits the module value (builtin/source/FS) on the stack. The `ImportExpr` case then
   just calls it. This avoids duplicated module resolution.

2. Add `case *parser.ImportStmt:`:
   - compute `name := node.Alias.Name` if `Alias != nil`, else the last path component
     of `node.ModuleName` (split on `/`; if the result is empty, error).
   - redeclare-check + `Define(name)` (same as `compileVarStmt`/`compileAssign`).
   - `c.compileImport(node.ModuleName, node)` → pushes the module value.
   - store: `OpSetGlobal`/`OpDefineLocal` by `symbol.Scope`, set `LocalAssigned = true`
     for locals.

3. No changes to `compileModule`, `checkCyclicImports`, or the module map (`vm/internal.go`).

### 6.4 Runtime / serialization / verifier

- No new opcodes, no VM/verifier changes. AST `ImportStmt` encoding only.

### 6.5 Tests

Parser:
- `import "fmt"` → `*ImportStmt{ModuleName:"fmt"}`.
- `import m "math"` → `*ImportStmt{Alias:"m", ModuleName:"math"}`.
- `import("fmt")` (expression) still parses to `*ImportExpr` (regression).
- Grouped `import ( "fmt"; "json" )` if supported.

Compiler / VM (fixtures + `vm/vm_test.go`, using `SourceModule`/`ModuleMap`):
- `import "math"; a := math.abs(-5)` with `math` in the module map → `5`.
- Source module: add `double` source module; `import "double"; double(21)` → `42`.
- Alias: `import m "math"; m.abs(-3)` → `3`.
- Missing module → the same "module not found" error as `import("...")`.
- File import (when `allowFileImport` is on) resolves the same as the expression form.
- Cyclic import between two source modules → "cyclic module import" error.

---

## 7. Documentation clarification (do last, alongside the shipped features)

**Goal.** Fix the wording that UPGRADE.md flags: “compile-time type checking” must not
suggest that ordinary dynamic variables or typed-function calls receive Go-like static
checking.

Files: `README.md` (and any docstring in `rumo.go`/`info.go` mentioning "compile-time
type checking").

1. Rephrase to something like: *rumo is dynamically typed by default; the type system
   provides **compile-time structural checks** (e.g. `type`/`var` declarations validate
   that type names are known and signatures are well-formed) plus **runtime type
   checks** (typed function wrappers and `var Type` annotations validate argument/
   result/value types when the code runs). It is not Go-style static type checking.*

2. For each new feature shipped (named functions, `range`, struct literals, `var`,
   channel operators, imports), add a short **“Differences from Go”** note in the
   language reference, e.g.:
   - `for k, v := range xs` yields **key** for a single variable, unlike `for v in xs`
     which yields the **value**.
   - `ch <- v` is a statement (not an expression); `<-ch` returns `undefined` on a
     closed channel; use `v, ok := <-ch` for the open/closed flag.
   - `Point{x: 1}` uses named fields only and zero-fills the rest (no positional
     literals).
   - `import "x"` binds through the module map only (no Go package path rules).

3. Update `cmd/README.md` (CLI reference) only if it lists language syntax; otherwise
   leave it.

---

## 8. Cross-cutting test matrix & final verification

Before declaring the whole plan done, run this matrix once per feature and once at the
end:

| Dimension | Cases to include |
|-----------|------------------|
| Parsing | positive + negative + regression (old spelling still parses) |
| Execution | happy path + edge cases + error paths |
| Serialization | AST encoding round-trip for every new/changed node; bytecode round-trip; verify `VerifyBytecode` accepts compiler output and rejects hand-crafted bad operands for the new opcodes |
| Limits | `MaxStringLen`/`MaxBytesLen`/`MaxAllocs`/`MaxFrames` still enforced (e.g. struct literal with huge field values, deep recursion via named functions, `var` of large aggregates) |
| Cancellation | `Abort`/`RunContext`/context cancel still unblocks blocked `select`/`<-ch` and long loops (`range` over a large iterable, recursion) |
| Concurrency | `go test -race ./vm/...` (named-function recursion, `range` over a shared map, `ch <-`/`<-ch` handoffs) |
| Portability | `GOOS=js GOARCH=wasm go vet ./cmd`; `make cross-quick` after any `int`-for-size/index/atomic change |

**Final gate**: `go test ./...`, `go test -race ./vm/...`, `GOOS=js GOARCH=wasm go vet
./cmd`, `make lint`, and `make cross-quick` all pass; `README.md` reflects the new
syntax and its Go differences; no scratch files or debug output remain in the
repository.






