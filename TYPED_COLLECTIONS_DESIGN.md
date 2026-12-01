# Typed collections (`[]T`, `map[K]V`) — design

> Status: **design only**. Per the round-2 plan, typed collections are a
> separate project; this document records the intended design so a later pass
> can implement it without re-deriving the decisions. No code from this document
> is implemented yet.

## 1. Goal

Add Go-shaped collection syntax with **runtime** element enforcement:

```golang
xs := []int{1, 2, 3}          // literal
ys := []int{}                 // empty
m  := map[string]int{a: 1}    // literal
var zs []int                  // zero value: empty typed array
var mm map[string]float       // zero value: empty typed map
type Names []string           // named collection type
func f(xs []int, m map[string]int) []int { ... }
```

This is syntax + runtime checks over the existing dynamic `*Array` / `*Map`
objects. It must **not** introduce Go slice/map identity, copying, zero-value or
key rules that the runtime cannot enforce (see Part 8.1 of the round-2 plan).

## 2. Decisions

1. **Backing types stay `*Array`/`*Map`.** No new VM object kinds. This keeps
   every builtin, iterator, selector, `len`/`cap`, `append`, `splice`, `freeze`
   and serialization path working unchanged. Typed data is metadata attached to
   the existing containers.
2. **Enforcement points** (all runtime, using the strict `isOfType` /
   `coerceToDeclared` from Part 0):
   - literal construction (`[]int{1, "x"}` → type mismatch);
   - `IndexSet` (`a[0] = "x"`);
   - `append`/`splice` element insertion;
   - assigning a whole collection to a typed `var`/parameter/field
     (`var xs []int = [1,2]`); a dynamic collection may be **adopted** (the
     metadata is attached/copied) if every element passes, otherwise rejected;
   - map values and keys on `IndexSet` and literal construction.
3. **Metadata lives on the container.** Add unexported fields:
   ```go
   type Array struct { ... elemType string }
   type Map   struct { ... keyType, elemType string }
   ```
   Empty string means dynamic/untyped. Reads take the existing lock where the
   field is mutable. A typed value keeps the metadata through `Copy` (deep
   copy), `snapshot`/iteration and `Program.Clone`.
4. **Maps remain string-keyed.** `map[K]V` currently accepts only `K == string`
   (the VM's `Map` has string keys); a non-string `K` is a compile error with a
   clear "map keys are strings" message. Supporting other key types is a
   separate runtime change and is out of scope.
5. **Zero values** are empty typed containers (`[]T` / `map[K]V`), not
   `undefined`; this follows Part 0.3's zero-value work.
6. **Nesting** is supported: `[][]int`, `map[string][]int`, `[]map[string]int`.
   Construction validates recursively; cycles in literals are impossible.
7. **Named collection types** (`type Names []string`) are aliases carrying the
   same metadata; `isOfType("Names", v)` delegates to the underlying typed
   collection shape (strict element type + array kind), following Part 0.1's
   alias rule.

## 3. Parser

- Extend `parseTypeExpr` (currently identifiers, selectors and `func(...)`)
  with:
  - `[` `]` Type        → array type
  - `[` `]` Type `{` … `}` → typed array literal
  - `map` `[` Key `]` Value → map type
  - `map` `[` Key `]` Value `{` … `}` → typed map literal
- **Ambiguity**: in expression position `[]` already starts an array literal
  (`[]` empty array) and `map` is a builtin identifier. Use the same
  `exprLevel` gate as struct literals: a type prefix is recognised only in
  expression/type positions; in control-clause headers `{` still opens the
  block. `map[string]int{}` is distinguishable from a call to the `map` builtin
  because the next token is `[`.
- Typed literals produce dedicated AST nodes (`TypedArrayLit`, `TypedMapLit`)
  carrying the type expression and elements, or reuse `ArrayLit`/`MapLit` with a
  `Type` field. Recommend dedicated fields to keep `String()`/positions clear.
- Type annotations in `var`, `type`, struct fields and typed function params use
  the same `parseTypeExpr` extension.

## 4. Compiler

- Resolve element/key types to canonical names (reuse `typeExprName`), validate
  with `isKnownType`, and reject unknown types at compile time.
- Lower literals to the existing `OpArray`/`OpMap` followed by an enforcement
  call: push the collection and its type names, call a hidden builtin
  `__typed` (append-only) that validates every element and returns the same
  collection with metadata set. This keeps coercion logic in Go (reusing
  `coerceToDeclared`) instead of emitting per-element checks.
- Typed `var`/parameter/field assignment: reuse the existing `__coerce` path;
  `coerceTo` gains typed-collection handling (adopt if all elements pass).
- `IndexSet`/`append`/`splice` enforcement happens in their runtime methods
  (builtins/`Array.IndexSet`/`Map.IndexSet`), which can read the metadata.
- Named types: build a `UserTypeValue` with an underlying type string like
  `[]int`; `isOfType`/`zeroForType` must understand the composite string. This
  extends the type-name grammar beyond identifiers for user types.

## 5. Serialization / verifier / limits

- `Array`/`Map` codecs gain optional metadata strings (format version bump; old
  bytecode has no metadata and stays dynamic). Constants that are collections
  (embed maps) remain untyped unless explicitly constructed as typed.
- `VerifyBytecode` is unchanged (no new opcodes if `__typed` is a builtin; the
  builtin table gains one appended entry, shifting nothing).
- Limits: validation happens under the existing `MaxAllocs`/`MaxStringLen`/
  `MaxBytesLen`; converting/adopting large collections walks them once and must
  not allocate unboundedly (reuse snapshots, no deep copy on adoption).
- Clone/routines: metadata is value-copied with the container; typed
  collections remain safe under the existing locks.

## 6. Tests and gates

- Parser: typed array/map literals and annotations, nesting, named types,
  errors for unknown types/keys; regressions for `[]`/`map(...)` builtins.
- VM: happy-path literals, zero values, element mismatches on construction,
  `IndexSet`, `append`, `splice`, map values and keys; adoption from dynamic
  collections; limits; `Program.Clone`/bytecode round-trip preserving
  metadata; `-race` with concurrent mutation.
- Gates per the project standard (`go test ./...`, `-race ./vm/...`,
  `GOOS=js GOARCH=wasm go vet ./cmd`, `make lint`, `make cross-quick`).

## 7. Open questions for the implementation pass

- Should `append(xs, v)` require `xs` to be typed, and what is the result type
  of appending to a dynamic array? (Recommend: typed stays typed; dynamic stays
  dynamic.)
- Are typed collections **adopted** on assignment (metadata attached to the same
  object) or **wrapped** (new container)? Adoption matches rumo's reference
  semantics and avoids copying; document aliasing.
- Should `type Names []string` be a value alias (recommended, Part 0.1 rule) or
  a distinct type requiring construction? Alias keeps `Names{...}` literals.
- Do typed maps allow `map[char]V`/`map[int]V` by stringifying keys? (Deferred:
  maps are string-keyed today.)
- How should typed collection metadata appear in `type_name`/`format` output?
  (Recommend: keep `array`/`map`; expose the element type only in errors.)

## 8. Suggested implementation order

1. Type-expression grammar + AST nodes + parser tests.
2. Metadata fields + `Copy`/snapshot plumbing + codec.
3. `__typed` validation builtin (append-only).
4. Literal lowering and typed `var` adoption.
5. Enforcement in `IndexSet`/`append`/`splice`/map assignment.
6. Named collection types and `zeroForType`.
7. Limits, clone/round-trip, `-race`, docs and gates.
