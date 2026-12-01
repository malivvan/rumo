# Methods on user-defined types — design

> Status: **design only**. Methods are a separate project; this document records
> the intended design for a later pass. No code from this document is implemented
> yet.

## 1. Goal

Allow methods on declared user types, with the receiver as an implicit first
argument:

```golang
type Counter struct { n int }

func (c Counter) inc() { c.n += 1 }
func (c Counter) value() int { return c.n }

c := Counter{n: 0}
c.inc()
c.inc()
out = c.value() // 2
```

Methods are the coherent prerequisite for a later interface design; do not add
interfaces in the same pass.

## 2. Decisions

1. **Syntax**: `func (r Type) Name(params) [Result] { ... }` at statement
   position. The receiver type must be a user-declared type (struct, value
   alias, or func type). One receiver parameter, no `*T` pointer form: rumo
   objects are reference-typed, so the receiver is always **by reference** and
   mutations are visible to the caller (documented difference from Go's value
   receivers).
2. **Storage**: a method table on the `*UserType`:
   ```go
   type UserType struct {
       ...
       Methods map[string]Object // name -> compiled method (callable)
   }
   ```
   Tables are immutable after compilation and shared read-only across clones and
   routines. A method is a normal compiled function whose first parameter is the
   receiver.
3. **Binding**: a method value is a small bound callable (a
   `*BuiltinFunction` closure or a dedicated `Method` object) that prepends the
   receiver to the argument list and calls the compiled method. This reuses
   `CallFunc` and the existing call/selector machinery; no new opcode is needed.
4. **Dispatch**: `r.Name(...)` already lowers to selector (`OpIndex`) + call.
   `StructInstance.IndexGet` (and the `UserType`-backed value aliases) should
   check the method table when the requested name is not a field and return the
   bound method. Method/field name collisions are rejected at compile time for
   declared struct types so runtime precedence is never ambiguous.
5. **Identity**: methods belong to the exact `*UserType` object (Part 0.1's
   strict identity). A different type with the same name has no methods. Named
   value aliases delegate to their underlying type only if the alias itself
   declares the method; otherwise methods are not inherited implicitly.
6. **No method expressions / interfaces / embedding promotion** in this pass.
   They are separate design steps.

## 3. Parser

- `parseStmt`'s `token.Func` branch currently distinguishes named declarations
  (`func name(...)`) from literals. Add the receiver form: after `func`, if the
  next token is `(` and the token inside is an identifier followed by an
  identifier/`)` (receiver `(r T)`), parse a method declaration.
- Add `MethodDeclStmt { FuncPos; Recv *Ident; RecvType Expr; Name *Ident; Type
  *FuncType; Typed *TypedFuncType; Body *BlockStmt }` (typed signatures can
  reuse Part 1 later).
- Reject method declarations outside file scope? (Recommend: allow at statement
  position inside blocks for scripts, but the receiver type must be resolvable;
  document.)
- `String()` must render `func (r T) Name(params) { ... }`.

## 4. Compiler

- Validate the receiver type is a declared user type (via `knownTypes` /
  `typeObjects`), and that the method name is unique for that type and does not
  collide with a field of a struct type.
- Compile the body like a function with an extra implicit parameter (receiver):
  `compileMethod` builds a `FuncLit` with params `[receiver, params...]`, then
  registers the resulting callable in the type's method table. The type
  statement must have been compiled first (or use the same pre-pass mechanism as
  named functions for forward references).
- Registration: mutate the compile-time `*UserType` object (it is created by
  `compileType`). If methods are declared before the `type` statement, collect
  them in a pre-pass and apply after `compileType`; recommend requiring the type
  declaration first for the initial implementation and documenting it.
- Bound method creation at runtime: `StructInstance.IndexGet(name)` returns
  `&BuiltinFunction{Name: type.Name+"."+name, Value: bound}` where `bound`
  prepends the receiver. Cache the bound callable per (instance, method) only if
  profiling needs it; correctness does not require caching.
- Method calls on a value-alias receiver (`type MyInt int`) are supported only if
  the runtime value's type is the alias; recommend deferring value-receiver
  methods until struct methods are stable.

## 5. Serialization / clone / concurrency

- The `UserType` object codec must encode the method table (names + compiled
  functions), or the decoder must re-register method tables from a separate
  list. Prefer encoding them on the `UserType` so a decoded Program is
  self-contained; bump `FormatVersion` and add round-trip tests.
- Method tables are immutable; `ShallowClone`/`Program.Clone` share them
  read-only. Bound callables capture the receiver by reference (same as
  closures); receiver mutation follows the existing `RWMutex`/`Freeze` rules.
- Builtin methods (host-defined) cannot be serialized by value; if supported,
  serialize them by name like builtin functions and reject unknown names on
  decode.

## 6. Tests and gates

- Parser: method declaration forms, receiver validation, errors for bad
  receivers/method names; regression for `func name(...)` and anonymous literals.
- VM: calling methods on struct instances and aliases; mutation through the
  receiver; recursion; methods as values (`m := c.value; m()`); field/method
  collision errors; missing methods → clearly "no such method/field" errors.
- Typed integration: methods with typed signatures/returns (after Part 1),
  strict receiver identity (Part 0.1), user-type zero values (Part 0.3).
- Serialization: `Program.Clone`, bytecode round-trip, verification, and
  `-race` with concurrent receiver mutation.
- Gates: standard project matrix.

## 7. Open questions for the implementation pass

- Receiver semantics: always by reference (recommended, matches rumo's object
  model) vs adding an explicit pointer form for clarity.
- Method declaration order relative to the `type` statement: require the type
  first (recommended for the first pass) vs a pre-pass enabling forward
  references.
- Methods on value aliases and named func types: support immediately or defer.
- Method values: capture the receiver (recommended) or re-resolve by name.
- Collision policy: reject method/field collisions at compile time
  (recommended) vs methods shadow fields.
- Interfaces: explicitly out of scope until methods are stable.

## 8. Suggested implementation order

1. AST + parser for `func (r T) Name(...)` with tests and regressions.
2. Compile-time receiver validation and method registration on `UserType`.
3. Runtime bound-method dispatch through `StructInstance.IndexGet`.
4. Method values, mutation and recursion tests.
5. Codec/`FormatVersion` + clone/round-trip tests.
6. Docs (README "Methods" section + Go differences), limits and gates.
