# rumo Codebase Improvement Plan

> Audience: a coding agent (Reasonix running deepseek-flash). This is the
> authoritative spec for improving the **existing** codebase along four axes:
> **efficiency** (fewer resources), **performance** (runs faster), **stability &
> reliability** (fewer races/panics), and **less code** (deduplicate +
> consolidate). It is the result of an in-depth read of the VM run loop, object
> model, builtins, compiler, verifier, serialization, concurrency, and host API.
>
> Each item is self-contained: **Location**, **Problem**, **Fix**, **Verify**.
> Items are grouped by the axis they primarily serve, but many overlap. They are
> ordered roughly by impact; landing them in separate commits is recommended.
> Prefer small, behaviour-preserving changes and run the gates in §6 after each.

## Implementation status

| Item | Status |
|------|--------|
| 1.1 Selector scratch buffer | ✅ landed |
| 1.2 `OpArray` pre-allocation | ✅ landed |
| 1.3 `OpMap` capacity | ✅ landed |
| 1.4 Abort poll cadence | ✅ landed (see note) |
| 1.5 Builtin alloc fast path | ✅ landed |
| 1.6 Channel send without recover | ✅ landed (see note) |
| 1.7 String indexing via rune cache | ✅ landed |
| 2.1 Shallow Program clone | ✅ landed |
| 2.2 MapIterator live-map removal | ✅ landed |
| 2.3 Array/Map single-pass copy | ⏸ deliberate no-op |
| 2.4 Routine-handle map reuse | ⏸ deferred |
| 3.1 `builtinLen` locking | ✅ landed |
| 3.2 `builtinAppend` locking/frozen/aliasing | ✅ landed (see note) |
| 3.3 3-index slice guards | ✅ landed |
| 3.4 Builtin lock/Frozen audit | ✅ landed (len/append fixed; delete/splice/array/map already correct) |
| 4.1 Numeric conversion table | ✅ landed |
| 4.2 `is_*` predicate table | ✅ landed |
| 4.3 Shared slice-index helper | ✅ landed |
| 4.4 Iterator boilerplate | ✅ landed |
| 5.1 Verifier decode slice | ✅ landed |
| 5.2 Verifier operand scratch | ⏸ deferred |

Notes / deviations found while implementing:

- **1.4 cadence needs a same-goroutine mirror.** Polling only every 256
  instructions let script code run after `stop()` and after a blocked builtin
  returned (the defer-on-stop tests caught this). The run loop now keeps a
  non-atomic `abortingLocal` flag set by same-goroutine abort sources (cadence
  poll, `stop()`, the blocked-builtin error path); it is checked every
  instruction. Cross-goroutine aborts are observed at the cadence, and a
  completed builtin forces the next poll (`ctxCheck = 0xFF`) so unwinding
  starts before more script runs.
- **1.6 a mutex across the send would deadlock close.** Holding a lock for the
  whole (possibly blocking) send would make `close()` wait for a sender that
  can only finish if the channel is closed. Instead, senders register in a
  `WaitGroup` under a short mutex (checked against `done`), and `closeChan`
  sets `done`/closes `doneCh`, waits for registered senders, then closes the
  underlying channel. A blocked sender wakes via `doneCh`, so no per-send
  `recover` is needed and close never blocks indefinitely.
- **2.1 keeps mutable constants and closure cells independent.** `Program.Clone`
  now uses `Bytecode.ShallowClone`, which shares instructions, source maps,
  function metadata and the file set, but deep-copies mutable constants
  (`Array`/`Map`/`StructInstance`/`Bytes`) and copies closure cells. Global
  closures are also isolated with `vm.IsolateClosureFree` (an exported form of
  the existing routine helper) because `CompiledFunction.Copy` shares capture
  cells by design; without this a cloned program would advance the original's
  counters. `Bytecode.Clone` remains the full deep copy for serialization and
  `Program.Bytecode()`.
- **2.3 no change.** The lock+snapshot in `Array`/`Map` copy is what makes the
  recursive deep copy safe under concurrent mutation; removing it would
  reintroduce a race. Kept deliberately.
- **2.4 deferred.** The routine handle is a documented language API object
  (map-based) and replacing it with a dedicated type would change its
  observable type while the per-call closures would still allocate. Low value
  versus the risk; left as-is.
- **3.2 append uses copy-on-write ownership, not an unconditional copy.** A
  plain "always copy into a fresh slice" made `arr = append(arr, x)` O(n^2)
  (the 2,000,000-element unlimited-config test hung). `Array` now carries an
  unexported `shared` flag set when slicing produces a view; `append` copies
  only when the source is frozen or shared, and otherwise grows in place (Go's
  amortised growth). The returned array is exclusive, so the common
  `arr = append(arr, x)` loop stays fast while sliced views are never
  corrupted by writes into spare capacity.
- **3.3 error type.** The `low > high` guard reports a normal runtime error
  (`invalid slice index: %d > %d`), matching the existing 2-index opcode,
  rather than a `dispatchError` (which would label a valid script's bad indices
  as invalid bytecode). Crafted bytecode still fails cleanly instead of
  panicking.
- **4.1/4.2 registration order is unchanged.** The numeric constructors stay
  individually registered in `init()` (now from shared closures/vars), and the
  `is_*` table is iterated in exactly the previous order, so every builtin's
  `OpGetBuiltin` index is byte-for-byte stable.
- **4.4 iterators embed `baseIterator`, which embeds `ObjectImpl`.** Embedding
  both separately would make `IsFalsy`/`Equals` ambiguous (both are defined at
  the same depth). `baseIterator` therefore embeds `ObjectImpl` and overrides
  `IsFalsy`/`Equals`/`Next`; the concrete iterators only add their data plus
  `TypeName`, `String`, `Key`, `Value` and `Copy`. Each type keeps its own
  `String()` so the observable `"<array-iterator>"`-style names do not change.
- **5.1 single ordered slice + binary search.** `verifyFunction` now decodes
  instructions once into a `[]decodedInstr` in program order and `verifyStack`
  locates boundaries with `findInstr` (binary search) instead of two maps.
  This removes both per-function maps and makes operand verification iterate
  deterministically.
- **5.2 deferred.** `collectFreeRequirements` still uses
  `ReadOperandsChecked` (one small slice per instruction), but verification is
  decode-time only and is not on the run loop; inlining operand reads there
  would add duplicated decoding logic for no runtime benefit. Revisit only if
  profiling shows verifier allocations matter.

## Scope and ground rules

- **Do not change the language or its observable semantics** unless an item
  explicitly says so (this plan is about making existing behaviour cheaper and
  safer, not adding features).
- **The VM is security-sensitive.** Anything that touches the dispatch loop,
  opcode decoding, or slice/channel ops must preserve the invariant in
  `AGENTS.md`: *crafted or truncated bytecode must fail cleanly instead of
  panicking the host*. Items C2/C3 below are exactly this class.
- **Concurrency model**: `Array`/`Map`/`StructInstance` carry a `sync.RWMutex`
  and are safe for concurrent mutation; any builtin that reads or mutates them
  must hold the lock. Items C1/C2/C3 are violations of this.
- **Run the gates**: `go test ./...`, `go test -race ./vm/...`,
  `GOOS=js GOARCH=wasm go vet ./cmd`, `make lint`, and `make cross-quick` after
  anything touching `int`-for-size/index/atomic code.

---

## 1. Performance — VM run loop (hot path)

The dispatch loop in `vm/vm.go` (`func (v *VM) run()`, lines ~1184–2291) is the
single hottest code in the runtime. Every allocation removed here is a win on
every script, so these are the highest-value items.

### 1.1 Remove the per-instruction `[]Object` allocation in selector-set ops

- **Location**: `vm/vm.go` — `OpSetSelGlobal` (1433), `OpSetSelLocal` (2055),
  `OpSetSelFree` (2156). Each does `selectors := make([]Object, numSelectors)`.
- **Problem**: `a.b.c = v` (or `map["k"]["j"] = v`) executes this *every time* it
  runs, allocating a fresh slice per execution even though the compiler-emitted
  path proves the layout up front (the code already decodes operands
  allocation-free for this exact reason).
- **Fix**: add a reusable scratch buffer on the `VM` struct, e.g.
  `selScratch []Object`, grown lazily to `numSelectors` (selectors are bounded
  by instruction size; in practice 1–3). Populate it in place, call
  `indexAssign`, and let the buffer be overwritten next time. The scratch must
  be per-VM (not shared) because child VMs run concurrently; `ShallowClone`
  already copies everything the child needs, so give each VM its own buffer.
- **Verify**: existing selector-assignment tests still pass under
  `-race`; a `go test -bench` on a tight `a.b = c` loop shows no allocation
  growth (use `-benchmem`).

### 1.2 Pre-allocate the element slice in `OpArray`

- **Location**: `vm/vm.go` `OpArray` (1456), loop at 1461–1463 uses `append`.
- **Problem**: `append` reallocates the backing array several times for large
  literals. The final size is known (`numElements`) before the loop.
- **Fix**: `elements := make([]Object, numElements)` then
  `copy(elements, v.stack[v.sp-numElements:v.sp])` (one allocation, no growth).
- **Verify**: `[0,1,…,999]`-style literals allocate once (benchmem); array
  literals still behave identically (existing tests).

### 1.3 Size the map in `OpMap`

- **Location**: `vm/vm.go` `OpMap` (1475), `kv := make(map[string]Object)` (1486).
- **Problem**: a `{a:1, b:2, …, z:26}` literal grows the map through multiple
  rehashings.
- **Fix**: `kv := make(map[string]Object, numElements/2)` (`numElements` is the
  flat key+value count).
- **Verify**: map literal tests pass; `-benchmem` shows fewer allocs for large
  map literals.

### 1.4 Fold the per-instruction abort poll into the existing 256-op cadence

- **Location**: `vm/vm.go` run loop head (1185–1206).
- **Problem**: `atomic.LoadInt64(&v.aborting) != 0` runs **every** instruction,
  plus a separate `ctx.Err()` every 256 instructions. The atomic load adds a
  memory fence on every bytecode step of every loop.
- **Fix**: perform both checks on the same 256-op cadence:
  `if ctxCheck&0xFF == 0 && (v.ctx.Err() != nil || atomic.LoadInt64(&v.aborting) != 0) { v.Abort() }`.
  Blocking operations (`chan` send/recv, `select`, `routine.wait`) already
  observe cancellation via `ctx.Done()`, so the only cost is that a tight
  compute loop runs up to ~255 extra instructions before unwinding — negligible.
- **Verify**: the abort/cancel tests in `vm/vm_test.go` / `routine_test.go`
  still pass with unchanged latency bounds; run under `-race`.

### 1.5 Cheap fast path for builtin-call allocation accounting

- **Location**: `vm/vm.go` `OpCall` builtin branch (1908–1921).
- **Problem**: every builtin call computes `AggregateCost(ret)` and then
  `AggregateCost` for **each argument** to subtract pass-through costs. Each
  `AggregateCost` call takes an `RLock` on arrays/maps/structs (see
  `vm/internal.go:354`). For hot builtins (`len`, `is_*`, `append`) called in a
  loop with container args, this is avoidable lock churn.
- **Fix**: when `ret` is a scalar (not `*Array`/`*Map`/`*StructInstance`/`*Bytes`),
  its cost is 1 and no arg subtraction can matter (pass-through of a container
  is the only case where the subtraction changes the outcome), so skip the arg
  loop entirely: `n := 1; if aggregate { n = AggregateCost(ret); subtract args }`.
  Keep the existing `v.allocs > 0` guard.
- **Verify**: alloc-limit tests in `vm/internal_test.go`
  (`TestCountAllocsAndAggregateCost`) and any `SetMaxAllocs` fixtures still
  pass; benchmark a `len(arr)` loop.

### 1.6 Avoid the `defer recover()` on every channel send

- **Location**: `vm/routine.go` `objchan.send` (406–433).
- **Problem**: each send installs a `defer func(){ recover() }` to convert the
  close/send race into `ErrSendOnClosedChannel`. The defer itself is cheap but
  not free, and it runs on the hottest concurrency path.
- **Fix**: serialize `closeChan` and `send` with a short `sync.Mutex` so the
  send cannot race with close (close takes the lock, sets `done`, closes the
  channel, releases; send checks `done` under the same lock, then sends). The
  panic-recover becomes unreachable and can be removed. Keep behaviour
  identical (send-on-closed ⇒ `ErrSendOnClosedChannel`; double close ⇒
  `ErrChannelAlreadyClosed`).
- **Verify**: full `chan_test.go` + `routine_test.go` under `-race`; the
  `select` send-on-closed path still returns `ErrSendOnClosedChannel`.

### 1.7 Use the cached rune slice for repeated string indexing

- **Location**: `vm/objects.go` `String.IndexGet` (1651) vs `String.runeSlice`
  (1685, already used by `Iterate`).
- **Problem**: `IndexGet` rescans the UTF-8 string from the start for every
  index (O(n) per access). In a `for i := range s` loop this is O(n²).
- **Fix**: route `IndexGet` through `runeSlice()` (which is lock-free and
  cached via `atomic.Pointer[[]rune]`) so repeated indexing is amortised O(1)
  after the first decode. This trades a small first-access cost for O(n²)→O(n)
  on loops; the cache already exists, so it is a one-line change.
- **Verify**: string indexing and iteration tests pass; benchmark `for i :=
  range long_string { s[i] }` before/after.

---

## 2. Efficiency — allocations & memory

### 2.1 Make `Program.Clone()` share immutable bytecode (high value)

- **Location**: `script.go` `Program.Clone` (644) → `vm/internal.go`
  `Bytecode.Clone` (127) / `cloneCompiledFunction` (151).
- **Problem**: `Clone()` is the documented per-request path for HTTP-handler
  scripts (`AGENTS.md`). Today it deep-copies the **entire bytecode** on every
  call: every `CompiledFunction`'s `Instructions` bytes, its `SourceMap`, and
  every constant, *plus* a deep copy of every global. For a non-trivial script
  this is O(program size) work and O(program size) garbage per request.
- **Fix**: compiled code is immutable after `Compile`. Split the clone into
  (a) **shared, read-only** parts — `Instructions`, `SourceMap`, constants,
  function metadata (`NumLocals`/`NumParameters`/`VarArgs`/`ModulePath`), the
  `FileSet` — which can be pointed at the parent's copies, and (b) **mutable,
  copied** parts — the `Free` cells (`*ObjectPtr`, which hold closure state)
  and the global slots. Concretely, add a `Bytecode.ShallowClone()` that reuses
  the `Instructions`/`SourceMap` slices and copies only `Free` cells and
  globals; keep `Bytecode.Clone()` (full deep copy) for the serialization path
  where isolation is required, and have `Program.Clone()` use the shallow form.
  `CompiledFunction` is already treated as immutable everywhere except its
  `Free` slice, so sharing its other fields is safe.
- **Verify**: add a test that mutating a clone's closure-captured variable and
  globals does **not** affect the original (or a sibling clone), and that
  re-running the clone with different `Set` inputs yields correct outputs. This
  is the key correctness invariant; also benchmark Clone before/after.

### 2.2 Drop the redundant live-map reference in `MapIterator`

- **Location**: `vm/internal.go` `MapIterator` (615) — field `v map[string]Object`.
- **Problem**: `Map.Iterate` (objects.go:1492) always populates `s` (the value
  snapshot) and `k`; `MapIterator.Value` (662) only falls back to `v[k]` when
  `s == nil`. In the only production caller `s` is always set, so `v` is dead
  weight (a whole live-map reference kept alive on the iterator for nothing).
- **Fix**: remove the `v` field; make `Value()` return `i.s[i.i-1]` directly.
  Update `Copy()` accordingly. Verify no caller constructs `MapIterator`
  without `s` (grep; `StructInstance.Iterate` already passes both `v` and `s`
  — align it to pass only `k`/`s`).
- **Verify**: `for k, v := range map` still iterates correctly; `go vet`
  confirms no dangling field use.

### 2.3 Single-pass copy for `Array`/`Map` (optional, low risk)

- **Location**: `vm/objects.go` `Array.copyWithMemo` (300) / `Map.copyWithMemo`
  (1395).
- **Problem**: each does a lock+snapshot into a temporary, then a second pass
  to deep-copy elements into the destination. The snapshot exists to release
  the lock before the (possibly recursive) deep copy, which is correct, but the
  two slices/maps could be merged where the element copy is cheap.
- **Fix**: keep the snapshot (it is what makes the copy safe under concurrency),
  but note it as a deliberate tradeoff; no change required unless profiling
  shows `copy()` on very large containers dominates. **Do not** remove the
  snapshot — that would reintroduce a race.

### 2.4 Reuse the routine-handle map in `builtinStart` (minor)

- **Location**: `vm/routine.go` `builtinStart` (125–130).
- **Problem**: each `go fn(...)` allocates a `map[string]Object` and three
  `BuiltinFunction`s for the returned handle.
- **Fix**: pre-allocate a single shared set of `BuiltinFunction` values (they
  are stateless wrappers around `gvm` methods, but each needs its own closure,
  so the closures still allocate) — or replace the map handle with a dedicated
  small `routineHandle` object type exposing `result`/`wait`/`stop` via
  `IndexGet`, removing the map + per-call map allocation. Low priority.
- **Verify**: routine tests pass; `go test -bench` on a `go`/`wait` loop.

---

## 3. Stability & reliability

### 3.1 `builtinLen` reads `Array`/`Map` length without holding the lock

- **Location**: `vm/builtins.go` `builtinLen` (283).
- **Problem**: `len(arg.Value)` on `*Array`/`*Map` reads the backing slice/map
  without `arg.mu`. With the concurrency model (routines mutate shared arrays/
  maps), this is a genuine data race and can also read a torn length during
  reallocation.
- **Fix**: acquire `RLock` for the `*Array` and `*Map` cases (as `String`/
  `Bytes` need no lock — immutable). Keep the fast `RangeObject` case.
- **Verify**: `go test -race ./vm/...` with a test that `go`s a writer and
  `len`s in a loop; previously racy, now clean.

### 3.2 `builtinAppend` mutates arrays without the lock and ignores `Frozen`

- **Location**: `vm/builtins.go` `builtinAppend` (565).
- **Problem**: two bugs in one line
  `return &Array{Value: append(arg.Value, args[1:]...)}, nil`:
  (1) it reads/writes `arg.Value` with no `arg.mu` (data race); (2) when the
  source array has spare capacity, `append` writes into the **same** backing
  array — so `append(frozen_array, x)` silently mutates a frozen array, and
  `y := append(a, x)` can corrupt `a` by aliasing its tail.
- **Fix**: hold `arg.mu.Lock()`; if `arg.Frozen`, copy first (like `builtinArray`
  does) and append into a fresh slice; otherwise `append` into a
  `make([]Object, 0, len(arg.Value)+len(args)-1)` copy to guarantee no aliasing
  of the original. Mirror the guard style of `builtinSplice` (already correct).
- **Verify**: new tests: `a := freeze([1,2]); b := append(a, 3)` leaves `a`
  unchanged and `b == [1,2,3]`; concurrent `append`+`len` under `-race`.

### 3.3 `OpSliceIndexMax` can panic the host on crafted bytecode

- **Location**: `vm/vm.go` `OpSliceIndexMax` (1670–1754).
- **Problem**: the 2-index `OpSliceIndex` (1540) rejects `low > high` with a
  clean error, but the 3-index path clamps `low`/`high`/`max` independently and
  then evaluates `src.Value[lowIdx:highIdx:maxVal]` with **no low≤high guard**.
  Hand-assembled bytecode `arr[3:1:5]` therefore reaches a Go slice panic —
  violating the "crafted bytecode must fail cleanly" invariant (the same class
  of bug `AGENTS.md` warns about).
- **Fix**: after clamping, return
  `dispatchError("invalid slice index: %d > %d", lowIdx, highIdx)` when
  `lowIdx > highIdx` (and reject `lowIdx > maxVal`, `maxVal > n` consistently
  with the 2-index semantics). Add these guards to **both** the `Array` and
  `Bytes` branches, and factor the clamping into the shared helper from §4.3 so
  the two opcodes can't drift again.
- **Verify**: a test that assembles `arr[3:1:5]` bytecode by hand and asserts a
  clean error (not a panic); extend `verify`/dispatch tests accordingly.

### 3.4 Builtins that mutate/read containers should audit lock + `Frozen` coverage

- **Location**: all `builtin*` touching `Array`/`Map`/`StructInstance` in
  `vm/builtins.go` (`builtinDelete` is correct; `builtinSplice` is correct;
  `builtinAppend` is not — see 3.2; `builtinArray`/`builtinMap` are correct).
- **Fix**: do a one-pass audit and ensure every read takes `RLock` and every
  write takes `Lock` + `Frozen` check. Add a `go vet`/review checklist entry so
  new builtins keep this invariant.
- **Verify**: `-race` across the builtin tests.

---

## 4. Less code — deduplicate & consolidate

### 4.1 Table-drive the numeric conversion builtins

- **Location**: `vm/builtins.go` (713–867): `builtinInt8/16/32/64`, `Uint/8/16/64`,
  `Byte`, `Float32/64`, `Double`, `Char`, `Rune`, plus `builtinString/Int/Float/
  Bool/Char/Bytes` (410–562) share the same shape.
- **Problem**: ~16 functions are byte-for-byte the same modulo (target type
  predicate, converter, result constructor). Adding a type means copying the
  whole body, and bugs drift between copies.
- **Fix**: one generic helper
  `func numericConvert[T any](name string, isAlready func(Object) bool, to func(Object)(T, bool), wrap func(T) Object, ctx context.Context, args ...Object) (Object, error)`
  (or a non-generic variant using small closures) that implements the
  1-or-2-arg / already-that-type / convert / fallback logic once. Register each
  builtin as a thin closure in `init()`. Keep the exact error strings so tests
  don't churn.
- **Verify**: `go test ./vm/...` (the builtin tests are comprehensive);
  `builtins_test.go` unchanged.

### 4.2 Table-drive the `is_*` type predicates

- **Location**: `vm/builtins.go` (123–280 and 971+): `builtinIsInt8/16/32/64`,
  `IsUint*/IsByte/IsFloat*/IsDouble/IsString/…` — ~24 near-identical functions.
- **Problem**: same shape repeated 24 times (`len(args)!=1` guard + one type
  assertion returning `TrueValue`/`FalseValue`).
- **Fix**: register them from a table in `init()`:
  `for name, pred := range map[string]func(Object) bool { ... } { addBuiltinFunction(name, makeIsBuiltin(pred)) }`
  with `makeIsBuiltin` returning the single shared body. (Order matters — build
  the table as an ordered slice, not a map, to preserve deterministic indices.)
- **Verify**: predicate tests pass unchanged.

### 4.3 Extract the slice-index clamping shared by four branches

- **Location**: `vm/vm.go` `OpSliceIndex` (Array/String/Bytes, 1557–1669) and
  `OpSliceIndexMax` (Array/Bytes, 1700–1744).
- **Problem**: five near-identical copies of "resolve low/high from `Int` or
  `UndefinedValue`, clamp to `[0, n]`, reject `low > high`".
- **Fix**: a single helper, e.g.
  `func sliceIndices(low, high Object, n int64) (lo, hi int64, err error)`
  that returns the error for bad types and out-of-order bounds, plus a
  `clampSliceIndex`. Use it in both opcodes (this also fixes 3.3 in one place).
- **Verify**: the extensive slice tests in `vm/vm_test.go` (array, string,
  bytes, 3-index) pass unchanged.

### 4.4 Consolidate iterator boilerplate (low priority)

- **Location**: `vm/internal.go` `ArrayIterator`/`BytesIterator`/`StringIterator`/
  `MapIterator` (521–717).
- **Problem**: each repeats `String()`, `Equals`, `IsFalsy`, `Next`, `Copy` with
  only `Key`/`Value`/`TypeName` differing.
- **Fix**: embed a shared `baseIterator{i, l int}` providing `Next`, `IsFalsy`,
  `Equals`, `String`, and let each type implement `TypeName`/`Key`/`Value`/`Copy`.
  Behaviour-preserving; low risk but modest payoff.
- **Verify**: iterator tests pass.

---

## 5. Verifier & serialization housekeeping

### 5.1 Replace the two decode maps with a single instruction slice

- **Location**: `vm/verify.go` `verifyFunction` (138–149) builds
  `decoded map[int]decodedInstr` **and** `starts map[int]bool`, then iterates
  the map (nondeterministic order).
- **Problem**: two map allocations per function and nondeterministic iteration
  order during verification; a `[]decodedInstr` indexed by `ip` (or a single
  slice in decode order) is simpler, cheaper, and deterministic.
- **Fix**: build `instrs := make([]decodedInstr, 0, len(fn.Instructions)/2)` and
  an index slice `starts` (or fold "is an instruction start" into
  `decodedInstr` with a `valid bool`). Update `verifyStack` to take the slice.
- **Verify**: `verify_test.go` passes; crafted-bytecode rejection tests unchanged.

### 5.2 (Optional) Reuse a scratch operand buffer in `collectFreeRequirements`

- **Location**: `vm/verify.go` `collectFreeRequirements` (71–99) calls
  `ReadOperandsChecked` which allocates a `[]int` per instruction.
- **Problem**: verification is decode-time only (not the run loop), so this is
  low priority, but it is avoidable garbage for large programs.
- **Fix**: inline operand reads (as the run loop already does) or reuse a
  buffer. Only if profiling shows verify allocs matter.
- **Verify**: unchanged verifier behaviour.

---

## 6. Final gates (run after each commit and at the end)

```bash
go test ./...
go test -race ./vm/...
GOOS=js GOARCH=wasm go vet ./cmd
make lint
make cross-quick            # after anything touching int-for-size/index/atomic
```

- No public API or language behaviour changes beyond the items that explicitly
  state them.
- `go test -bench=. -benchmem ./vm` before/after §1 items to confirm the
  allocation reductions are real, not just moved.
- No scratch files, debug prints, or `TODO` markers left in the tree.
