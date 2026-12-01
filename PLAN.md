# rumo Language Upgrades — Implementation Plan (round 2)

> Generated from the current `UPGRADE.md`. Audience: a coding agent (Reasonix
> running deepseek-flash). This is the authoritative spec for the **next** set of
> language upgrades, ordered to land the correctness prerequisites first, then
> the high-value syntax, and finally to evaluate the larger projects.
>
> Every item is self-contained: **Goal**, **Decisions**, **Parser**, **Compiler**,
> **Runtime**, **Serialization/Verifier**, **Tests**. Grouped `var`/`import` and
> typed collections/methods are treated as separate design projects and are only
> outlined (§6, §7, §8), not fully specified here.

## Implementation status

| Item | Status |
|------|--------|
| 0.1 Strict user-type validation | ✅ landed |
| 0.2 Typed receive/select coercion | ✅ landed |
| 0.3 Recursive struct zero values | ✅ landed |
| 1.1 Typed function declarations/literals | ✅ landed |
| 2 Map comma-ok lookup | ✅ landed |
| 3 Range over channels | ✅ landed |
| 4 Grouped var declarations | ✅ landed |
| 5 Positional struct literals | ✅ landed |
| 6 const declarations | ✅ landed |
| 7 cap/collection helpers | ✅ landed |
| 10 Semantic choices | ✅ landed |
| 8 Typed collections | ✅ design doc landed (implementation deferred by decision) |
| 9 Methods | ✅ design doc landed (implementation deferred by decision) |

Notes / deviations found while implementing:

- **0.1 registry.** A process-global `sync.Map` maps type name → `*UserType`.
  The compiler registers every `type` declaration and the object codec
  registers decoded types, so programs loaded from bytecode keep strict
  identity. `isOfType` now checks declared structs by `si.Type == ut`, func
  types by the wrapper's `userType` marker (set in `UserType.callFunc`), value
  aliases by delegating to the underlying type, and rejects unknown single
  names. Dotted names stay permissive.
- **0.1/0.3 alias zeros stay `undefined`.** `zeroForType` recursively
  materialises declared *struct* types only; delegating through value aliases
  would produce a `*StructInstance` during compilation, which cannot be a
  bytecode constant. `compileZeroValue` also defensively refuses to emit a
  struct instance as a constant. Self-referential structs are cycle-guarded
  (the recursive field zero is `undefined`).
- **0.3 lowering.** `var p Point` emits the exact `*UserType` object this
  compilation produced (tracked in `Compiler.typeObjects`) plus an empty map
  and the constructor call — i.e. `Point({})` — preserving instance identity.
  Forward-declared types fall back to loading the type symbol.
- **0.2 coverage.** Coercion applies to both receive targets and to select
  receive bindings on the `=` form. Tests currently use `=`; the mixed `:=`
  form becomes exercisable after Part 10.3.
- **Part 1 representation.** `FuncLit` and `FuncDeclStmt` gained an optional
  `Typed *TypedFuncType`; the existing `Type *FuncType` always holds the
  derived untyped parameter names so body compilation is unchanged. Unnamed
  typed parameters get hidden local names (`:argN`).
- **Part 1 disambiguation.** A parameter list is typed only if it contains an
  explicit `name Type`/`name ...Type` annotation or is followed by a result
  type. Bare identifier lists and a lone `...name` stay untyped, so
  `func(int) { ... }` (param named `int`) and `func(...xs) { ... }` keep their
  round-1 meaning. Grouped `a, b Type` is supported; a comma-separated list
  with no shared type remains a list of unnamed parameter types.
- **Part 1 validation model.** Typed declarations/literals compile their body
  and then call the signature's `UserType` wrapper (`UserType.callFunc`), so
  argument arity/types and the result are checked at call time. Recursive
  calls go through that wrapper, which re-validates each call.
- **Part 2 implementation.** `OpIndex2` (appended after `OpRecvChan2`) pops
  `[left, index]` and pushes `[value, ok]`; the verifier stack effect is 2→2.
  `*Map` reports presence with a two-value lookup (an explicit `undefined`
  value is `ok=true`), arrays/strings/bytes report bounds, and other
  indexables fall back to `IndexGet` with `ok=true`. The compiler shares the
  two-result binding helper with channel receives (`=`/`:=`, `_` targets,
  declared-type coercion) and evaluates the left side and index once. Mixed
  `:=` with an existing name still follows the current redeclaration rule
  until Part 10.3.
- **Part 3 implementation.** `*Chan` is iterable; `ChanIterator` receives with
  `Recv2` and both `Key()` and `Value()` return the received value.
  `OpIteratorInit` special-cases channels to inject the VM context (so a
  blocked receive is cancellable); `OpIteratorNext` propagates an iterator's
  recorded error and takes the abort-unwind path for `ErrVMAborted`, so defers
  run. A sent `undefined` is yielded; closure ends the loop.
- **Part 3 vs Part 10.4.** The plan's Part 10.4 mentions `for v, ok := range ch`
  as a comma-ok escape, but Part 3.1 explicitly decides that a two-position
  channel range yields the value in both slots. Part 3.1 governs here: the
  loop is not a comma-ok form. Use `v, ok := <-ch` inside the loop when the
  open/closed flag is needed. This note is the recorded resolution.
- **Abort unwinding and deferred channel ops.** A deferred function that sends
  on a channel cannot be used to observe unwinding: the routine's context is
  already cancelled, so the send fails with `ErrVMAborted`. Defer tests use the
  host `record` builtin instead.
- **Part 4 implementation.** `VarGroupStmt` holds the entries as statements
  (tolerating `BadStmt` on parse errors); the parser reads specs separated by
  semicolons/newlines and the compiler expands them in order. Grouped imports
  remain deferred (indistinguishable from `import("x")`), as documented in
  `README.md`.
- **Part 5 implementation.** `StructLit` gained `Positional`. Keyed elements
  are detected by `name:`/`"name":` or a parenthesised computed key (so the
  compiler still rejects computed keys precisely); mixing forms is a parse
  error. The compiler records declared field counts (`collectTypeNames` and
  `compileType`) and rejects positional literals whose arity differs, lowering
  valid ones to the constructor call (`Point(1, 2)`); keyed literals keep the
  map+zero-fill path. `README.md` now documents both forms.
- **Part 6 implementation.** The `const` keyword sits at the end of the keyword
  range. `ConstStmt`/`ConstGroupStmt` carry parallel name/value lists (a single
  `Value` field could not express `const a, b = 1, 2`). `Symbol.IsConst` and
  `ConstValue` hold the binding; free symbols copy both. Initializers are
  folded from literals, other consts, parentheses, unary `+ - ! ^` and binary
  operators (logical operators keep the VM's last-operand value semantics;
  equality uses `Equals`; others reuse `Object.BinaryOp`, surfacing division by
  zero/invalid operations/string limits as compile errors). Immutability is
  enforced on single, tuple, two-result, select and iterator-reassignment
  paths. `:=` on a const in the same block reports "cannot assign to constant";
  shadowing in an inner block defines a new variable (documented, Go-like).
- **Part 7 implementation.** `cap(x)` supports arrays (length: rumo arrays expose
  no spare capacity), strings/bytes (length) and channels (buffer capacity via
  a new `ChanCore.Cap`). `make` stays deferred until typed collections land;
  `copy` keeps its value-copy behaviour. Both are documented in `README.md`.
- **Part 10 implementation.**
  - 10.1/10.2 keep capture-by-reference and rune-index/byte-len strings; both
    are pinned by tests (`TestLoopCaptureByReference`,
    `TestStringRuneByteSemantics`) and documented in `README.md`.
  - 10.3 implements Go's mixed `:=`: tuple assignments and two-result
    bindings (`<-ch`, `x[k]`) assign existing names in the current block and
    require at least one newly defined name (`_` never counts). Existing
    declared types are re-validated on the assigned names. Single-name `:=`
    still rejects redeclaration.
  - 10.4 documents the comma-ok forms as the only two-value escapes; a parser
    test pins the single-return rule.
  - 10.5 records the routine-handle/isolated-state/cancellation model in the
    README differences.

## Suggested sequence (implement in this order)

1. **Part 0** — make type annotations dependable (correctness prerequisites).
2. **Part 1** — typed function declarations/literals + **Part 2** — map comma-ok.
3. **Part 3** — cancellable range over channels.
4. **Part 4** — grouped declarations; **Part 5** — positional struct literals.
5. **Part 6** — `const` declarations.
6. Evaluate **Part 7** (`make`/`len`/`cap` + collection helpers), **Part 8**
   (typed collections), **Part 9** (methods) as separate design projects.
7. **Part 10** — settle the semantic choices (loop capture, strings, short
   declarations, errors/returns, concurrency) and document them.

---

## Part 0 — Correctness prerequisites (do first)

These fix gaps where the *runtime-enforcement* claim is currently violated.
They are additive and low-risk; land them before any new typed syntax.

### 0.1 `isOfType` accepts unrelated values for user-defined type names

- **Location**: `vm/types.go` `isOfType` (ends with a permissive `return true` for
  any name not in the built-in switch and not matching a `*StructInstance`).
- **Problem**: `isOfType` is the gate behind `coerceToDeclared` → `__coerce` →
  `coerceToDeclared` (typed `var`/`=` validation), `UserType.callStruct`
  (`fillFromMap`) and `UserType.validateCallArgs`. Because unknown single names
  fall through to `true`, `var p Point; p = "hello"` and
  `var f func(int) int = func(a){...}; f = "nope"` currently succeed, despite the
  documentation's claim of runtime enforcement.
- **Fix**:
  1. Add a process-global **user-type registry** in `vm/types.go` (a guarded
     `map[string]*UserType` or `sync.Map`), with `registerUserType(*UserType)` and
     `lookupUserType(name) (*UserType, bool)`. Call `registerUserType` from
     `compileType` (`vm/compiler.go`) when it builds the `*UserType` constant.
     Type names are process-global (like builtin names), so a package-level
     registry is correct and survives across `Program` instances.
  2. Rewrite `isOfType`:
     - built-in names → existing switch (unchanged);
     - dotted names (`strings.Contains(name, ".")`) → keep `true` (host-provided
       external types that the compiler already treats permissively);
     - registered `*UserType` → **strict identity**:
       - `UserTypeStruct`: `v` must be `*StructInstance` with `si.Type == ut`
         (pointer identity, not just a matching `Name`);
       - `UserTypeFunc`: `v` must be the validating wrapper for `ut` (store a
         marker on the wrapper — e.g. give the `*BuiltinFunction` returned by
         `UserType.callFunc` a way to compare back to `ut`, or compare its `Name`
         plus re-validate arity via `ut`);
       - `UserTypeValue`: delegate to `isOfType(ut.Underlying, v)`;
     - any other unknown single name → return **false** (safe-by-default; the
       compiler's `isKnownType` should already have rejected it at compile time).
  3. No change needed at call sites — `coerceToDeclared`, `__coerce`,
     `validateCallArgs`, and `fillFromMap` inherit the strict behavior.
- **Tests**: `type Point struct { x, y int }; var p Point; p = "str"` → runtime
  type-mismatch; `p = Point{x:1}` → ok; `p = Point{x:1, y:2}` → ok;
  `type Alias Point; var a Alias; a = p` → per the identity rule; a dotted type
  (`pkg.T`) remains permissive; typed-func reassignment `f = "x"` now errors.

### 0.2 `compileRecvTwo` (and `select` receive) bypass declared-type validation

- **Location**: `vm/compiler.go` `compileRecvTwo` (1053–1123); the receive
  binding in `compileSelectStmt`; contrast with `compileAssign` (1002) which
  emits `__coerce` when `symbol.DeclType != ""`.
- **Problem**: `var v int; v, ok := <-ch` stores the received value directly into
  `v` without the `__coerce` validation that ordinary `=` assignments apply. The
  same gap exists for `case v = <-ch:` (assign form) in `select`.
- **Fix**:
  1. In `compileRecvTwo.assigned` for the **value** target (`i == 0`), after
     resolving the symbol, if `symbol.DeclType != ""` (only reachable when
     `op == token.Assign`, since `:=` defines an untyped local), emit the same
     `__coerce` sequence as `compileAssign` (push builtin, push the `DeclType`
     string constant, load the value, `OpCall 2 0`) before the store. The `ok`
     target (`i == 1`) is always a bool; leave it (or validate as `bool` if a
     declared type is present, for symmetry).
  2. In `compileSelectStmt`'s per-case recv binding, add the same `DeclType`
     check when `inf.define == false` and the resolved symbol has a declared type.
  3. **Audit every assignment path** and record the result in a comment/checklist:
     - `compileAssign` single-name (1002) — covered;
     - `compileTupleAssign` (1242) — covered;
     - `compileRecvTwo` — **fix (this item)**;
     - `compileSelectStmt` recv binding — **fix (this item)**;
     - `compileIterFor` (for-in / for-range) — loop variables are `:=`-declared
       and untyped, so `DeclType` is empty; document that typed loop variables
       are out of scope;
     - closures/free vars — `compileAssign`'s check runs before the scope switch,
       so free (closure-captured) typed reassignment is already covered; add a test.
- **Tests**: `var v int; v, ok := <-ch` with an int sent → ok; with a string sent
  → runtime type-mismatch; `select { case v = <-ch: ... }` with a typed `v`;
  closure `var v int; f := func() { v = "x" }` → error.

### 0.3 User-defined struct zero values are `undefined`, not recursive zero

- **Location**: `vm/types.go` `zeroForType` (default returns `UndefinedValue`);
  `vm/compiler.go` `compileZeroValue` (1395) emits `OpNull` when the zero is
  `Undefined`.
- **Problem**: `var p Point` yields `undefined`, not a struct whose fields are
  all zero. Nested struct fields zero-filled by `fillFromMap` have the same gap
  (`zeroForType("Inner")` → `undefined`).
- **Fix**:
  1. **Compiler** (`compileZeroValue`): when `typeName` names a registered
     **struct** type, emit the type's `*UserType` constant, then `OpMap 0`, then
     `OpCall 1 0` — i.e. lower `var p Point` to `Point({})`, which reuses
     `UserType.callStruct`→`fillFromMap` to zero-fill every field.
  2. **Runtime** (`zeroForType` + `fillFromMap`): consult the registry from 0.1 so
     that a struct-typed field zero-fills recursively. `zeroForType(name)` for a
     registered struct type returns `&StructInstance{Type: ut, Values: allZero}`,
     where each `Values[f] = zeroForType(FieldTypes[f])` (recursive). This keeps
     `Point({y: 2})` correct and makes nested structs zero-fill properly.
  3. Keep the existing `OpFalse`/`OpArray`/`OpMap` special cases in
     `compileZeroValue` for `bool`/`array`/`map` (singletons and fresh objects).
- **Tests**: `type Inner struct { n int }; type Outer struct { a, b Inner };
  var o Outer; o.a.n == 0 && o.b.n == 0`; `type Point struct { x, y int };
  var p Point; p.x == 0 && p.y == 0`; `Point({y:2}).x == 0` still holds.

---

## Part 1 — Typed function declarations and literals

**Goal.** Add `func add(a, b int) int { ... }` (typed named functions) and typed
function *literals* in expression position, reusing the existing typed-function
type machinery (`TypedFuncType`, `UserTypeFunc`, `UserType.callFunc`) rather than
inventing new validation.

**Value / scope.** High; medium–large.

### 1.1 Decisions

1. **Checks are runtime, not static.** A typed function is compiled to its body
   wrapped by the same validating callable `UserType.callFunc` produces for
   `var f func(...) R = ...` and `type Handler func(...)`. This is the existing
   runtime model; do not imply Go-style static typing.
2. **Grouped parameters are supported**: `func add(a, b int) int` means `a int, b
   int`. This requires extending `parseTypedParamList` (below), which currently
   rejects grouped names.
3. **Single result only.** Functions keep returning at most one value (see
   §10.4). The optional `R` result type is validated on return.
4. **Disambiguation rule**: a parameter list is **typed** if and only if it
   contains at least one explicit type annotation (a `name Type` pair, a bare
   `Type` position, a `...Type` vararg, or a grouped `names Type`) **or** there
   is a return type. A bare-ident list with no return type stays an untyped
   `FuncLit`-style declaration (unchanged from round 1). Variadics
   `func f(xs ...int) int` are supported.

### 1.2 Parser

Files: `vm/parser/parser.go`, `type.go`, `stmt.go`.

1. Extend `parseTypedParamList` (`parser.go:1623`) to accept **grouped names**:
   `a, b int` → two `FuncParam`s sharing the type. After parsing the first
   identifier, if the next token is `,`, keep collecting identifiers; the first
   non-comma token is the shared type (or `...type`). Preserve the existing
   `name Type`, bare `Type`, and `name ...Type` forms.
2. Add a look-ahead-free disambiguation in `parseFuncDecl` (the named-function
   parser from round 1): after `func name`, attempt to parse a **typed** param
   list + optional result via `parseTypedFuncType`; if the list ends up with
   **zero type annotations and no result**, fall back to the untyped
   `parseIdentList` + `parseBody` path. Concretely, snapshot/re-parse is
   acceptable, or inspect the first parameter: a bare ident followed by `)` or
   `,` (and then eventually `)`) with no type token in the whole list ⇒ untyped.
3. Add a `Typed *TypedFuncType` field (nil = untyped) to `FuncDeclStmt` in
   `stmt.go` (alongside the existing `Type *FuncType`), and update its `String()`.
4. **Typed function literals** in expression position: extend `parseOperand`'s
   `token.Func` branch to decide between `FuncLit` (has a `{` body) and a
   `TypedFuncType` (no body). Since round 1 added type-position parsing only,
   this is the new expression-position case; use the same "no body ⇒ type"
   rule. (Required only if typed literals must be first-class expressions; the
   `var`/`type`/declaration positions can reuse it.)

### 1.3 Compiler

File: `vm/compiler.go`.

1. In `compileFuncDecl`, when `node.Typed != nil`, wrap the compiled body: build
   the `*UserType` from the signature (reuse `userTypeFromTypedFunc`, already
   used by `compileVarInitializer`), emit its constant, compile the `FuncLit`
   body, then `OpCall 1 0` — so the stored symbol holds the validating wrapper.
   Keep the existing `collectFuncNames` pre-pass (recursion/forward refs still
   work: the pre-pass defines the symbol, the wrapper is installed after the body
   is compiled).
2. No VM/opcode change: validation lives in `UserType.callFunc` /
   `validateCallArgs` (which 0.1 will make strict).

### 1.4 Serialization / verifier

- `FuncDeclStmt` is not serialized (there is no AST codec; see round-1 notes).
  Only `String()` and compile-time behaviour matter.

### 1.5 Tests

- `func add(a, b int) int { return a + b }; add(2, 3)` → `5`.
- `func add(a, b int) int { ... }; add(2, "x")` → arg type-mismatch.
- Grouped `func f(a, b int) {}` parses as two `int` params.
- Untyped `func f(a, b) { return a + b }` still works (regression).
- Variadic `func sum(xs ...int) int { ... }; sum(1,2,3)`.
- Return-type mismatch `func f() int { return "x" }` → error at call.
- Recursion + typed: `func fib(n int) int { ... }`.
- `var h func(int) int = add` then `h(4)`.

---

## Part 2 — Map comma-ok lookup (`v, ok := m[k]`)

**Goal.** Distinguish an absent key from a key that explicitly holds `undefined`,
while preserving single-result lookup. The two-result receive (`compileRecvTwo`)
is the prior art to mirror.

**Value / scope.** High; medium.

### 2.1 Decisions

1. `v, ok := m[k]` sets `ok == true` when the key is present (even if its value
   is `undefined`), `false` when absent. Single-result `v := m[k]` is unchanged
   (`undefined` for a missing key).
2. `:=` declares both; `=` reuses existing variables; `_` discards either
   position; a **typed** `v` is validated via `__coerce` exactly like ordinary
   assignment (ties into Part 0.2 — reuse the same helper).
3. The map expression and the key are each evaluated **once** (no double
   `IndexGet`).
4. Scope: only maps get a meaningful `ok`. For arrays/strings/bytes, `ok` =
   in-bounds (useful and cheap); for user-defined indexables, `ok` defaults to
   `true` (or the operation is `ErrNotIndexable`).

### 2.2 Runtime

File: `vm/vm.go`, `vm/objects.go`, `vm/parser/opcodes.go`, `vm/verify.go`.

1. New opcode **`OpIndex2`** (append after `OpRecvChan2` in `opcodes.go`; update
   `OpcodeNames`/`OpcodeOperands`/auto-generated `OpcodeLayouts`, the `vm.go`
   dispatch, and `verify.go` `instructionStackEffect` = pops 2, pushes 2).
2. In the dispatch: pop `index` and `left`. If `left` implements an internal
   `indexGet2` interface (`IndexGet2(index) (Object, bool, error)`), call it and
   push `[value, ok]` (normalising a nil value to `UndefinedValue`). Otherwise
   fall back to `IndexGet` and push `[value, true]` (missing ⇒ `undefined`,
   `ok == true`, matching "user indexables report ok=true").
3. Implement `IndexGet2` on:
   - `*Map` (`vm/objects.go`): presence via two-value map lookup — `v, ok :=
     o.Value[key]`, returning `UndefinedValue` when `!ok`, holding `RLock`.
   - `*Array` / `*Bytes` / `*String`: in-bounds check → `(value, true)` or
     `(undefined, false)`.
   (Keep `IndexGet` unchanged for the existing single-result `OpIndex`.)

### 2.3 Compiler

File: `vm/compiler.go`.

1. Add `case *parser.IndexExpr:` two-result detection in `compileAssign` (next
   to the `compileRecvTwo` detection at 1131): when `len(lhs) == 2 && len(rhs) ==
   1 && rhs[0].(*parser.IndexExpr)`, route to a new `compileIndexTwo`.
2. `compileIndexTwo` mirrors `compileRecvTwo`: compile `IndexExpr.Expr` then
   `IndexExpr.Index`, emit `OpIndex2` (pushes `[value, ok]`), park `ok` in a
   hidden temp, then store the value (with the Part 0.2 `__coerce` when
   `symbol.DeclType != ""` and `op == token.Assign`) and the `ok` flag.
3. `_` targets pop the corresponding slot; `ok` is always a `bool`.

### 2.4 Tests

- `m := {a: 1, u: undefined}; v, ok := m["a"]` → `(1, true)`;
  `v, ok := m["u"]` → `(undefined, true)`; `v, ok := m["missing"]` → `(undefined, false)`.
- Single-result regression: `v := m["missing"]` → `undefined`.
- `=` form reuses existing variables; `_` on either side.
- Typed target: `var v int; v, ok := m["a"]` with a non-int value → type error.
- Array: `a := [10,20]; x, ok := a[0]` → `(10, true)`; `a[9]` → `(undefined, false)`.
- The map/key are evaluated once (use a side-effecting key expression and assert
  it runs once).

---

## Part 3 — Range over channels (`for v := range ch { ... }`)

**Goal.** Allow iterating a channel, receiving values until it is closed, while
keeping blocked receives cancellable. Preserve the existing `range` semantics for
arrays/maps/strings (single variable = **key**).

**Value / scope.** High; medium.

### 3.1 Decisions

1. **One variable is the received value** (Go semantics), unlike `for k := range
   arr` where one variable is the key. To make this work with the existing
   `compileIterFor` (which reads `Key()` for the single-variable `range` form and
   `Value()` for the `in` form) with **zero compiler change**, a channel iterator
   returns the received value from **both** `Key()` and `Value()`. Consequences,
   documented in `README.md`:
   - `for v := range ch` → `v` is the received value;
   - `for v in ch` → `v` is the received value;
   - `for k, v := range ch` → both `k` and `v` are the value (a two-position
     channel range is not meaningful; Go has none either).
2. **Stop on close**; a sent `undefined` value is still yielded (it is a value),
   while closure terminates the loop — distinguished via the channel's
   open/closed flag (`ChanCore.Recv2` already reports it).
3. **Cancellable**: the iterator performs the receive with the VM's context, so a
   blocked receive unblocks on `Abort`/cancel. Because the `Iterator` interface
   has no context, the VM injects its context when creating the iterator (below).

### 3.2 Runtime

Files: `vm/chan.go`, `vm/vm.go`.

1. Add to `*Chan` (`vm/chan.go`): `CanIterate() bool { return true }` and
   `Iterate() Iterator { return &ChanIterator{core: c.core} }`.
2. Add `ChanIterator` (new small type): fields `core ChanCore`, `ctx
   context.Context`, `err error`, `cur Object`. `Next()` calls
   `core.Recv2(ctx)`; on `ErrVMAborted`/any error it records `err` and returns
   false; otherwise stores the value and returns the `ok` flag (false ⇒ closed).
   `Key()` and `Value()` both return `cur` (normalising nil to `UndefinedValue`).
3. In `vm/vm.go` `OpIteratorInit` (currently `iterator = dst.Iterate()`):
   special-case `*Chan` to inject the context —
   `if ch, ok := dst.(*Chan); ok { iterator = &ChanIterator{core: ch.core, ctx: v.ctx} }`.
   This is the only place the context is threaded in.
4. After a channel-range loop ends, the VM must surface a stored `err` from the
   iterator (e.g. when a receive aborted): have `OpIteratorNext` check for and
   propagate `it.err` before consuming the `Next()` result, so a cancelled
   receive fails the loop cleanly instead of silently truncating.

### 3.3 Compiler / serialization

- No compiler change (reuse `compileIterFor`). No new opcodes. No verifier
  change. `ChanIterator` follows the existing iterator `Copy`/`String`/
  `Equals`/`IsFalsy` boilerplate (see §7 of the codebase plan for a shared base).

### 3.4 Tests

- `ch := chan(3); ch <- 1; ch <- 2; close(ch); for v := range ch { ... }` collects
  `[1, 2]` in order.
- A sent `undefined`: `ch <- undefined; close(ch); for v := range ch { ... }`
  yields one iteration with `undefined` (distinguishes value from closure).
- `for v in ch` also receives values (regression for the new iterator).
- Cancellation: a `go` routine blocked on an empty channel, then `stop()` (or
  context cancel) — the loop terminates and defers run (reuse `routine_test.go`
  abort coverage); assert no goroutine leak under `-race`.

---

## Part 4 — Grouped declarations (`var ( ... )`; grouped imports)

**Goal.** Add `var ( ... )` groups; handle grouped imports explicitly (they are
ambiguous with the `import("x")` expression).

**Value / scope.** Medium; small–medium.

### 4.1 Decisions

1. **`var ( ... )` is unambiguous and supported**: it is pure sugar for a
   sequence of `VarStmt`s.
2. **Grouped imports are deferred**: `import ( "x" )` is byte-identical to the
   pre-existing expression form `import("x")` (the lexer discards whitespace), so
   no parser rule can tell them apart cheaply. Keep `import "x"` (single
   declaration) and `import("x")` (expression) as the supported forms; document
   `import "a"; import "b"` as the grouping idiom. (Round 1 already recorded this
   limitation.) If grouped imports become necessary later, they need a
   distinguishing delimiter (e.g. `import { ... }`) — out of scope here.

### 4.2 Parser

Files: `vm/parser/parser.go`, `stmt.go`.

1. In `parseStmt`'s `token.Var` branch → `parseVarStmt`: if the token after `var`
   is `(`, consume it, parse one or more `VarStmt`-shaped entries (name list +
   optional type + optional `= expr`) separated by `;`/newline until `)`, and
   return them. Since `parseStmtList` returns `[]Stmt`, either flatten the group
   into the statement list (simplest: `parseVarStmt` returns a single synthetic
   node the compiler expands, or emit multiple `VarStmt`s) — recommend a
   `VarGroupStmt { Stmts []*VarStmt }` node whose compiler case iterates, or
   simply have the parser push each `VarStmt` onto the enclosing list.
2. No grouped-import change (see 4.1).

### 4.3 Compiler / serialization

- The compiler already has `compileVarStmt`; a group lowers to calling it per
  entry. No VM/verifier change.

### 4.4 Tests

- `var ( x int; y = 2; z )` declares three variables with the expected
  zero/values; `var ( a, b int )` groups names inside a group.
- `var ( ... )` nested only at statement position; errors inside a group are
  reported with positions.
- `import "a"; import "b"` works (regression).

---

## Part 5 — Positional struct literals (`Point{1, 2}`)

**Goal.** Allow constructing a struct by position in addition to the keyed
literal from round 1.

**Value / scope.** Medium; small–medium.

### 5.1 Decisions

1. **Positional literals require exactly `len(Fields)` values** (Go's rule),
   because a positional literal has no way to say "skip this field". Keyed
   literals keep zero-fill, and the existing **constructor** `Point(1, 2)` keeps
   its positional zero-fill (that is an explicit call, not a literal). This
   avoids silently zero-filling a value the user never wrote.
2. **Lowering**: `Point{1, 2}` → `Point(1, 2)` (push the `*UserType`, push each
   positional element, `OpCall n 0`), reusing `UserType.callStruct`'s positional
   path. Field types are still validated/coerced by `callStruct`.

### 5.2 Parser

File: `vm/parser/expr.go`, `parser.go`.

1. Extend `StructLit` (or add a sibling) to allow elements without keys. In
   `parseStructLit`, accept `Expr` (no `key:`) entries; a mix of keyed and
   positional elements is a parse error.
2. `Point{1, 2}` → `StructLit{TypeName: Point, Elements: [1, 2]}` with a
   `Positional bool` (or `Keys nil` per element). Reuse the existing literal
   parse loop.

### 5.3 Compiler

File: `vm/compiler.go`.

1. In the `StructLit` case, when positional: resolve the type symbol, push it,
   compile each element, `OpCall n 0` (positional constructor). When keyed, keep
   the existing map+call lowering.
2. Compile-time check (reuse the struct-kind tracking from round 1) so a
   positional literal of a non-struct type is a clear error; the arity error
   ("too many/few arguments") comes from `callStruct` at runtime — consider a
   compile-time arity check against the declared `Fields` length for a better
   message.

### 5.4 Tests

- `type Point struct { x, y int }; p := Point{1, 2}; p.x == 1 && p.y == 2`.
- `Point{1}` → compile error (not zero-fill); `Point{1, 2, 3}` → error.
- Mixed `Point{x: 1, 2}` → parse error.
- Keyed literal `Point{x: 1}` still zero-fills `y` (regression).
- Constructor `Point(1)` still zero-fills (regression).
- Nested `Rect{Point{0,0}, Point{1,1}}`.

---

## Part 6 — `const` declarations

**Goal.** Add immutable scalar bindings with a clear expression rule, without
claiming Go's full compile-time-constant semantics.

**Value / scope.** Medium; medium.

### 6.1 Decisions

1. **`const name = expr`** (and grouped `const ( ... )`) binds a name to a value
   that the compiler refuses to reassign. An initializer is mandatory (no zero
   value for `const`).
2. **Not Go constants**: no `iota`, no arbitrary-precision integers, no typed
   constant folding beyond what already happens for literals. A `const` initializer
   must be a compile-time-evaluable expression: a literal, an identifier
   referring to another `const`, or a simple unary/binary combination of those
   (evaluated once at compile time via constant folding of literals). Anything
   else is a compile error.
3. **Immutability is a compile-time rule** (reject `=`, `:=`, `+=` etc. and
   `++`/`--` targeting a const); the runtime value is a plain object (use
   `freeze` only if the value itself must also be immutable — keep these concepts
   distinct and document the difference).

### 6.2 Parser

Files: `vm/token/token.go`, `vm/parser/parser.go`, `stmt.go`.

1. Add the `const` keyword (`token.Const`) in `vm/token/token.go` (keyword range;
   auto-registered).
2. Add `ConstStmt { ConstPos Pos; Names []*Ident; Value Expr }` in `stmt.go`, and
   a `parseConstStmt` supporting `const name = expr`, `const a, b = 1, 2`
   (parallel), and grouped `const ( ... )` (mirroring §4's `var` group).

### 6.3 Compiler

File: `vm/compiler.go`, `vm/symbols.go`.

1. Add `IsConst bool` to `Symbol` (compiler-side, alongside `DeclType`).
2. `compileConstStmt`: constant-fold the initializer (or compile it once), define
   the symbol with `IsConst = true`, store the value. Reject `IsConst` symbols in
   `compileAssign`/`compileTupleAssign`/`IncDecStmt` with
   `"cannot assign to constant '%s'"`.
3. A `const` used as a type annotation is an error (consts are values).

### 6.4 Tests

- `const x = 40 + 2; x == 42`; `const s = "a" + "b"; s == "ab"`.
- `x = 1` and `x := 1` and `x++` on a const → compile error.
- `const x` (no value) → compile error; `const x = someCall()` → compile error
  (not constant-foldable).
- Grouped `const ( a = 1; b = a + 1 )`.

---

## Part 7 — `make`, `len`/`cap`, and collection helpers (outline)

**Value / scope.** Medium; medium–large. Only introduce for well-defined types.

### 7.1 Decisions

1. **`cap(x)`** — add a `cap` builtin: `*Array` → `len(Value)` (rumo arrays are
   dynamic slices with no exposed spare capacity), `*Chan` → the buffer capacity
   it was created with, `*String`/`*Bytes` → `len` (or reject — recommend `len`).
   Other types → `ErrInvalidArgumentType`.
2. **Channel capacity** requires storing the buffer size: add a `Cap()` to
   `ChanCore` and a `cap int` field on `*Chan` (set in `NewLocalChan`), so `cap(ch)`
   is O(1) and correct after `chan(n)`.
3. **`make(...)` is deferred** until typed collections land (§8): `make([]int, n)`
   needs the typed-collection syntax. `chan(n)` already constructs channels, so
   there is no gap for channels today.
4. **`copy(x)` stays an object copy** (unlike Go's `copy(dst, src)`). Do not
   change it — it is a breaking change to existing scripts. Document the
   difference in `README.md`; the deep-copy behaviour already exists via
   `copy()`/`Object.Copy`.

### 7.2 Tests

- `cap([1,2,3]) == 3`; `ch := chan(5); cap(ch) == 5`; `cap(chan()) == 0`.
- `copy(x)` behaviour unchanged (regression).

---

## Part 8 — Go-shaped collection types and literals (separate design project)

**Value / scope.** High familiarity; large. **Outline only** — evaluate after
Parts 0–2 so the runtime annotation model is stable.

### 8.1 Decisions to make (do not implement in this pass)

1. **Typed annotations, not new runtime types.** `[]int{1,2}` and
   `map[string]int{...}` should be syntax that enforces element/key/value types
   at runtime (coerce on construction and on `IndexSet`), backed by the existing
   dynamic `*Array`/`*Map`. Do **not** introduce Go slice/map identity, copy,
   zero-value, or key rules the runtime cannot enforce.
2. **Parser**: `[]T{...}` and `map[K]V{...}` literal forms, plus `[]T` / `map[K]V`
   type annotations in `var`/`type`. This needs the type-expression parser to
   accept composite types (currently only identifiers/selectors — see
   `parseTypeExpr`).
3. **Enforcement**: a typed array/map wraps its element/coerce check in
   `IndexSet`/`append`/literals. Reuse `coerceToDeclared`/`isOfType` (made strict
   in Part 0.1).
4. **Limits & bytecode**: respect `MaxAllocs`/`MaxStringLen`/`MaxBytesLen` and
   keep everything portable — no new Go types leak into bytecode.
5. Record the outcome as its own plan before implementing.

---

## Part 9 — Methods on user-defined types (separate design project)

**Value / scope.** Medium; large. **Outline only.** This is the more coherent
prerequisite for interfaces (do methods before interfaces).

### 9.1 Decisions to make (do not implement in this pass)

1. **Syntax**: `func (r ReceiverType) Name(params) { ... }` method declarations,
   with the receiver as an implicit first argument.
2. **Lookup & dispatch**: a per-`*UserType` method table (name → callable);
   `r.Name(...)` resolves through the receiver's runtime type, not lexical scope.
   Decide value vs pointer receiver (rumo objects are reference-typed, so a
   single "by-reference" receiver is simplest).
3. **Type identity**: methods must respect `UserType` identity (see Part 0.1) so
   a method on `Point` is not callable on an unrelated struct with a field named
   `Name`.
4. **Serialization, clone, concurrency**: methods must survive bytecode
   round-trip and `Program.Clone` (method tables are code — share them read-only);
   receiver mutation goes through the existing `RWMutex`/`Freeze` rules.
5. Record the outcome as its own plan before implementing; do not add interfaces
   until methods are stable.

---

## Part 10 — Semantic choices (settle + document explicitly)

These are compatibility decisions, not features. Settle each one, document it in
`README.md`, and add a regression test that pins the chosen behaviour.

### 10.1 Loop capture

- **Decision**: keep rumo's current **capture-by-reference** for `for`/`range`/`in`
  loop variables. Changing it to Go 1.22's per-iteration semantics is breaking.
- **Action**: document the current behaviour; if per-iteration capture is ever
  wanted, add it as an **opt-in, versioned** mode (e.g. a language-version pragma),
  never a silent change. Add a test that demonstrates the by-reference behaviour
  (e.g. collecting closures over `i`) so it is pinned.

### 10.2 Strings (rune vs byte indexing)

- **Decision**: retain rumo's model — `s[i]` and `for … in/range s` iterate by
  **rune** position, while `len(s)` and slicing use **bytes**. Do not silently
  switch to Go's byte-based indexing.
- **Action**: document precisely (including the `"éa"` example where the second
  rune's index differs from its byte offset), and note that a Go-compatible model
  would be an opt-in language-version change, not a default.

### 10.3 Short declarations (`:=` with a mixture of new and existing names)

- **Decision**: **implement** Go's rule: `a, b := x, y` is valid when **at least
  one** of the left-hand names is new in the current block; new names are
  declared, existing names are assigned. This is the highest-value compatibility
  change of the five and is additive (no currently-valid script changes meaning).
- **Implementation**: in `compileTupleAssign` (and the single-name `compileAssign`
  `Define` path), per LHS identifier: resolve; if it exists at depth 0 in the
  current block, treat that name as an assignment (including `__coerce` when it
  has a `DeclType`); otherwise define it. Require at least one newly defined name,
  else keep the existing "redeclared in this block" error. Preserve shadowing
  (defining in the current block hides an outer name).
- **Verify**: `x := 1; x, y := 2, 3` → `x == 2`, `y == 3`; `x := 1; x := 2` still
  errors; `var v int; v, y := 5, 6` assigns and validates `v`; shadowing and
  closure-capture cases pass.

### 10.4 Errors and returns (multiple values)

- **Decision**: keep **at most one return value** for ordinary functions. Go-style
  `(value, error)` is a language + host-API redesign, not syntax sugar.
- **Action**: document that the comma-ok forms (`v, ok := m[k]`, `v, ok := <-ch`,
  and `for v, ok := range ch` from §3) are the sanctioned two-value escapes, and
  that `WrapError(nil) == true` is the existing error convention. If `(value,
  error)` ever becomes necessary, it must be a deliberate redesign — defer.

### 10.5 Concurrency

- **Decision**: keep rumo's deliberate differences — `go` returns a routine handle
  (`wait`/`result`/`stop`), child VMs isolate captured/global state, and channels +
  cancellation are the interoperability surface. Do **not** adopt Go's
  shared-memory goroutine model.
- **Action**: document this as a deliberate difference (already largely recorded);
  ensure §3's channel-range cancellation honours the existing `stop()`/`Abort`
  semantics.

---

## Addenda (beyond the round-2 language plan)

- **`prand` removed.** The math/rand-based module is gone; the crypto-backed
  `rand` module remains. `stdlib.go` and docs are regenerated.
- **`js` module added (js/wasm only).** `std/js` mirrors Go's `syscall/js`
  (full Value/callback/copy-bytes surface), is registered from the
  build-tagged `stdlib_js.go`, and is absent on every other target.
- **Parts 8/9 implemented.** The typed-collection and method designs are no
  longer documents: `[]T` / `map[K]V` with runtime element enforcement and
  `func (r T) Name(...)` methods on struct types are implemented, documented in
  the README and covered by tests. Their design documents were removed once the
  work landed.

## Final verification (round-2 implementation + addenda)

All gates pass at HEAD:

- `go test ./...`
- `go test -race ./vm/...`
- `GOOS=js GOARCH=wasm go vet ./cmd ./std/js`
- `make lint` (0 issues)
- `make cross-quick` (test-compiles every listed target, including js/wasm)
- `make wasm` (build/web is produced and contains the `js` interop example)
- `gofmt -l .` (clean)

Stress note: the channel-op abort fix is covered by running
`TestDeferOnStop*` 300 times without failure.

## Part 11 — Cross-cutting test matrix & final gates

For every part, cover: **parsing** (positive + negative + regression of the old
spelling), **execution** (happy path + edge + error), **bytecode round-trip**
(`Bytecode` encode/decode via `vm/bytecode.go`/`vm/codec.go`, and
`VerifyBytecode` accepts compiler output and rejects hand-crafted bad operands for
any new opcode), **limits** (`MaxStringLen`/`MaxBytesLen`/`MaxAllocs`/`MaxFrames`),
and **cancellation** (blocked channel ops and long loops).

| Part | Extra verification focus |
|------|--------------------------|
| 0.1 | typed reassignment mismatches now error; user-type identity; dotted types stay permissive |
| 0.2 | `compileRecvTwo`, `select`, closures, typed reassignment all coerce |
| 0.3 | recursive struct zero values; `var p Point` is a zero struct, not `undefined` |
| 1 | grouped params; runtime arg/result checks; recursion with typed signature |
| 2 | `OpIndex2` verifier stack effect (2→2); map presence vs `undefined` value; single-evaluation of map+key |
| 3 | channel-range close detection; sent `undefined` yielded; cancellable blocked receive; `-race` no goroutine leak |
| 4 | `var ( ... )` groups; grouped imports deferred (documented) |
| 5 | positional literal arity; no zero-fill for positional; keyed/constructor regression |
| 6 | const reassignment rejected; const not constant-foldable → error; grouped const |
| 7 | `cap` for array/chan; `copy` unchanged |
| 8–9 | (separate projects — no implementation in this pass) |

**Final gates** (after each part and at the end):

```bash
go test ./...
go test -race ./vm/...
GOOS=js GOARCH=wasm go vet ./cmd
make lint
make cross-quick            # after anything touching int-for-size/index/atomic
```

- Every item keeps existing syntax working (additive) and documents its
  **differences from Go** in `README.md`.
- No scratch files or debug output remain; `PLAN.md` is the only new/edited doc.




