# rumo — Improvement Backlog

This file is the consolidated, prioritized backlog of implementable improvements for
rumo, produced from an in-depth review of the whole codebase (public API, VM core,
parser/compiler/bytecode, concurrency/runtime, sandbox/stdlib, module system, CLI,
js/wasm runtime, docs, and build/CI).

Everything here is actionable and file-referenced. Items are ordered by priority and
grouped by area so related fixes can be done together.

## How to read this

- **P0 — Critical.** Security/sandbox holes, process crashes, and panics reachable from
  untrusted scripts or crafted bytecode. Fix before anything else.
- **P1 — High.** Correctness bugs, resource-limit bypasses, API completeness, and
  hardening that change observable behavior or close gaps in the "secure by default"
  promise.
- **P2 — Medium.** UX, documentation drift, CI/build health, and clearly missing
  language/stdlib features.
- **P3 — Low.** Performance work, benchmarks, and tooling niceties.

Bugs (things that are *wrong today*) are marked **[bug]**; everything else is a
**[feature]**, **[hardening]**, **[perf]**, or **[docs]** improvement. Duplicate
findings from the review have been consolidated into a single entry.

---

## Release state & versioning cleanup (do first)

rumo is pre-release: API stability and format-versioning do not matter yet. Collapse the
versioning machinery to a single `v1` and delete migration/legacy code.

### V1. Collapse bytecode `FormatVersion` to `v1` — [cleanup]
- `script.go:24-58` currently declares `FormatVersion uint16 = 7` with two large
  version-history comment blocks ("Version history:" and "FormatVersion history:").
  Delete both history lists, set `const FormatVersion uint16 = 1`, and keep a single
  one-line comment ("current format version; bump on incompatible format change").
- `info.go:38,46,154-160,176` only needs to keep validating against the single constant;
  remove any wording that implies multiple supported versions.
- Remove any remaining version-migration paths or conditional decoding left over from
  formats 1–6 (there should be none after this collapse — verify `vm/bytecode.go`
  `Unmarshal` and `rumo/script.go` `UnmarshalWithModules` have no `switch ver { … }`).

### V2. Remove vestigial native-FFI leftovers — [cleanup]
The native FFI/purego loader was removed (commit `476b278`), but the pointer plumbing it
depended on is still present and half-broken (a `Ptr` cannot be serialized, so any program
containing one fails to marshal):
- `vm/numeric.go:274-303` — `Ptr` type built on `unsafe.Pointer`.
- `vm/vvm.go:391-395,519,542-543` — `ToPtr` and the `unsafe.Pointer` case in the
  conversion helpers.
- `vm/types.go:344-345,425-427` — `"ptr"` in `valueTypeConverter` and `isOfType`.
- `vm/encoding.go:241,671` — the `"Ptr cannot be serialised into bytecode"` panics.
- Remove the `ptr` builtin registration and its tests unless a replacement design for
  host-provided opaque handles is intended; if it is intended, design and document it
  instead of leaving `unsafe.Pointer` reachable from scripts.

### V3. Drop the no-op `readline` build tag — [cleanup]
`Makefile:55-64` passes `-tags=readline` on every release platform, but no Go file has a
`readline` build tag (the readline dependency was removed in `b03689d`). Remove the tag.

### V4. Remove/replace deprecated `golint` — [build]
`Makefile:26` installs `golang.org/x/lint/golint` (deprecated, frozen). Either delete the
`install` step or switch linting to `staticcheck` / `go vet`. CI never runs `make lint`
today anyway (see CI section).

### V5. Simplify version reporting — [build]
`rumo.go:18-37` `Version()`/`Commit()` read ldflag-injected vars and return `"unknown"`
when unset. `Makefile:3-6` leaves them empty on a dirty worktree. For pre-release either
remove the ldflags and the functions, or make them deterministic (e.g. read a `VERSION`
file) so release artifacts are reproducible.

### V6. Review the numeric aliases — [cleanup]
`vm/numeric.go:10-17` (`Double`, `Int64`, `Rune`) and `vm/objects.go:962-963` (`Float`)
are compatibility aliases. In a pre-release world, keep only the ones actually used by
code/tests and delete the rest.

---

## P0 — Critical

### Sandbox & permission enforcement

**P0-01. Complete `std/os` permission enforcement — [bug]**
`std/os` registers many privileged functions with no permission check, so a script with
deny-all `vm.Permissions` can still mutate the filesystem and read metadata. Gate every
mutating/metadata function: `chmod` (`std/os/os.go:59`), `chown`/`lchown` (`:60`, `:75`),
`link` (`:76`), `rename` (`:83`), `symlink` (`:85`), `mkdir`/`mkdir_all` (`:78-79`),
`remove`/`remove_all` (`:81-82`), `truncate` (`:87`), `stat` (`:96`, metadata read — gate
on `AllowFileRead` or add `AllowFileStat`), `readlink` (`:80`). Add per-capability
`Permissions` fields and a test matrix covering allowed/denied for each.

**P0-02. Gate environment *reads* (not just writes) — [bug][security]**
`vm.Permissions` (`vm/vvm.go:17-32`) has only `AllowEnvWrite`; there is no env-read
capability, so `environ`/`getenv`/`lookup_env`/`expand_env` leak the full host environment
(commonly containing secrets) to any script regardless of permissions:
- `std/os/os.go:62,64,66,77`
- `std/sys/sys.go:49,53,54,55`
Add `AllowEnvRead` (default denied) and gate all four functions in both modules.

**P0-03. Fix `file.chdir` / `file.chmod` bypasses — [bug][security]**
`makeOSFile` registers `file.Chdir` (`std/os/os.go:611`) and `file.chmod` (`:627-643`)
directly. A file handle obtained via read-only `open` with only `AllowFileRead` can still
change the process CWD (missing `AllowChdir` gate) and chmod the file (missing
`AllowFileWrite` gate). Route both through the same permission checks as the top-level
functions.

**P0-04. Fix `open_file` / `os.create` read/write flag handling — [bug][security]**
`std/os/os.go:277-287` gates on "write flag present → AllowFileWrite, else AllowFileRead".
A VM with `AllowFileWrite=true, AllowFileRead=false` can pass `O_RDWR` (or `O_RDWR|O_CREATE`)
and get a *readable* handle. `os.create` (`:236`) opens `O_RDWR`. Require **both**
`AllowFileRead` and `AllowFileWrite` when the effective flags include read bits, and make
`create` open `O_WRONLY|O_CREATE|O_TRUNC`.

**P0-05. Make direct builtin calls sandbox-safe — [bug][security]**
`permsFromCtx` falls back to `UnrestrictedPermissions()` when no VM is in the context
(`std/os/os.go:99-108`, `std/sys/sys.go:136-142`). Any direct invocation with
`context.Background()` (which `vm/require/require.go:156-173` does for every test) silently
gets unrestricted access, contradicting deny-by-default. Return a denied/default capability
set (or an explicit "no VM context" sentinel) instead, and isolate test helpers from
production builtins.

**P0-06. js/wasm runtime must be deny-by-default — [bug][security]**
`cmd/main_js.go:494` (`runSource`) and `:538` (`compileSource`) call
`SetPermissions(vm.UnrestrictedPermissions())`, letting browser-supplied scripts use
privileged `std/os`/`std/sys`. `runCompiled` (`:510-522`) does *not* set permissions, so
source-run and compiled-run have opposite defaults. Default both to deny-all and expose
permissions/limits configuration in the JS options (see P1-17).

### Process crashes / panics reachable from scripts

**P0-07. `start` on a recursive local closure fatally crashes the process — [bug]**
`vm/routinevm.go:315-333` — `isolateClosureFreeRec` registers the cell in `seen` *after*
recursing (`isolateClosureFreeRec(inner, seen)` at `:328`, `seen[fv] = newFV` at `:332`).
For a self-referential captured closure (`fact := func(n){ … fact(n-1) … }` declared inside
another function) the closure's Free cell holds a value that is the closure itself, so the
recursion never terminates → `fatal error: stack overflow` (whole process dies, unrecoverable
by the VM's `recover`). Fix: register a placeholder cell in `seen` before recursing, or keep a
separate `map[*CompiledFunction]bool` visited set and break cycles. Add a regression test
(currently none exists — the crash happens before the goroutine is launched).

**P0-08. `chan(-1)` panics instead of erroring — [bug]**
`builtinChan` (`vm/routinevm.go:358-379`) validates type but not sign; `NewLocalChan(-1)` →
`make(chan Object, -1)` (`vm/chan.go:45`) panics. Reject `size < 0` with
`ErrInvalidArgumentType` in `builtinChan`, and defensively in `NewLocalChan`.

**P0-09. `select { case c.send(v): }` on a closed channel panics — [bug]**
`builtinSelect` reaches into `local.oc.ch` (`vm/select.go:61-69`) and calls `reflect.Select`
(`:99`) with no recover; Go's `reflect.Select` panics with "send on closed channel" even when
a `default` arm exists. Pre-check each send case with `oc.done`, and wrap `reflect.Select` in
a `recover` that converts a send-on-closed panic to `ErrSendOnClosedChannel` (the pre-check
alone has the same TOCTOU window as `objchan.send`). Serialize `close()` with select-case
registration to make the pre-check race-free.

### Bytecode robustness (crafted/truncated input must never panic)

**P0-10. Add full bytecode verification — [hardening][security]**
The dispatch loop validates only opcode value and instruction width (`vm/vm.go:421-445`).
Operands and stack effects are unchecked, so hand-crafted or corrupted bytecode panics the
host process instead of returning a clean error. Concrete panic sites:
- `OpConstant` `v.constants[cidx]` (`vm/vm.go:449`) — no range check.
- `OpGetBuiltin` `builtinFuncs[builtinIndex]` (`:1148`).
- `OpGetGlobal`/`OpSetGlobal`/`OpGetLocal`/`OpSetLocal` (`:616-641`, `:1101-1144`) — no
  bounds check against `len(globals)` / stack / frame locals.
- `OpMap` `kv[key.(*String).Value]` (`:670`) — unchecked type assertion.
- `OpIteratorNext/Key/Value` `iterator.(Iterator)` (`:1254,1264,1270`) — unchecked assertion.
- `OpPop` on an empty stack drives `v.sp` negative (`:517-519`); `OpReturn 1` on an empty
  stack indexes `v.stack[v.sp-1]` (`:1083-1090`).
Add a verification pass (validate constant/global/builtin/local/free indices, jump targets,
stack depth, map-key types, function metadata) run both at `Unmarshal` and before execution.
Reject invalid bytecode with `ErrTruncatedBytecode` or a new `ErrInvalidBytecode`.

**P0-11. Add a bytecode magic + version header — [hardening]**
`Bytecode.Marshal` (`vm/bytecode.go:250-271`) writes no format identifier; `Unmarshal`
(`:306-378`) assumes the current layout and detects the embed table only by trailing-byte
heuristics (`:348-354`, whose comment says "format version 6+" but no version is ever
written). Future/crafted payloads are silently misparsed. Prepend a magic + version (tied to
the new `FormatVersion = 1` from V1) and reject mismatches.

**P0-12. Harden decoded source/position metadata — [hardening]**
`vm/parser/source_file.go:120-124` does `s.Files[len(s.Files)-1]` without an empty check
(decoding an empty file list panics), and `SourceFile.Position` deliberately panics on
out-of-range positions (`:223-225`) while decoded `CompiledFunction.SourceMap` positions are
attacker-controlled. Return an error (or clamp) instead of panicking.

**P0-13. Fix weak length-bomb guards in unmarshalling — [hardening]**
`unmarshalBuiltinNameTable` checks `count > 256` but not `count` against remaining bytes
(`vm/bytecode.go:118-119`); `unmarshalEmbedTable` checks `count > len(data)-n` where each
entry needs ≥2 bytes (`:225-227`). Bound counts against remaining bytes before allocating.

---

## P1 — High

### Language semantics & compiler correctness

**P1-01. Integer/float/string literals silently mis-parse — [bug]**
`vm/parser/scanner.go:406-435` accepts hex (`0x…`) and octal (`0…`) literals and returns
`token.Int` with the raw text, but `vm/parser/parser.go:386-393` does
`strconv.ParseInt(p.tokenLit, 10, 64)` and ignores the error. Result: `0xcafebabe` → `0`,
`01234567` → decimal `1234567`, any overflow → `0`. Same ignored-error pattern for float
(`:394-402`) and string (`:406-413`) literals. Either parse the literal with the correct base
and propagate parse/range errors, or reject unsupported syntax. Add tests asserting literal
*values* (currently none — the scanner tests only check token kind/text, so this bug is
invisible).

**P1-02. Compound assignment evaluates index expressions twice — [bug]**
`vm/compiler.go:927-932` compiles the full LHS for the read (`+=`, `-=`, …), then
`:977-981` compiles the selectors again for the write. `a[f()] += 1` calls `f()` twice; Go
evaluates once. Lower the LHS to a temporary (index + selector list) and reuse it.

**P1-03. Switch tag is re-evaluated once per case — [bug]**
`vm/compiler.go:1607-1618` compiles `node.Tag` inside the per-case-expression loop, so
`switch f() { case 1: … case 2: … }` calls `f()` twice and interleaves tag/case side effects.
Evaluate the tag once into a temp before the case loop.

**P1-04. `select { case v = ch.recv(): … }` defines instead of assigns — [bug]**
`vm/compiler.go:1799-1801` accepts `token.Assign`, but `:1950-1967` unconditionally
`Define`s each LHS ident, shadowing an existing variable. Use `Assign` for existing symbols.

**P1-05. Labeled `break`/`continue` are parsed then ignored — [bug]**
`vm/parser/parser.go:805-807` attaches the label to `BranchStmt`, but
`vm/compiler.go:363-377` never reads `node.Label`: `break outer` behaves like unlabeled
`break`, and labeled `fallthrough` is silently accepted. Implement label resolution (reject
unknown labels, jump to the correct loop/switch/select target).

**P1-06. `continue` inside `switch`/`select` in a loop is rejected — [bug]**
`vm/compiler.go:1556-1558` and `:1865-1866` push a pseudo-loop that shadows the real
enclosing loop, and `:1712-1716` / `:1995-1998` then reject any collected `continue`.
`for { switch x { case 1: continue } }` should continue the outer loop (Go semantics).

**P1-07. `goto` does not check jumps over variable declarations — [bug]**
`vm/compiler.go:345-362` records label positions and `:388-402` patches gotos with no scope/
declaration check; frame locals are not zero-initialized on call (`vm/vm.go:950` sets `v.sp`
without clearing new local slots). Jumping forward over `x := 1` leaves `x` holding a stale
slot. Reject gotos that jump over declarations (Go rejects this), or zero-init new locals.

**P1-08. Module top-level `return`/`defer` are mis-accepted — [bug]**
"Inside a function" is detected by `c.symbolTable.Parent(true) == nil`
(`vm/compiler.go:614-618,651-654`), but module compilation uses `NewSymbolTable().Fork(false)`
(`:1439-1446`) whose parent is non-nil, so top-level `return`/`defer` in an imported module
compiles — and the top-level `defer` is never run (module `OpSuspend` does not run frame
defers). Reject top-level `return`/`defer` in module scope.

**P1-09. Blank identifier `_` is a real variable — [bug]**
`vm/parser/parser.go:625-639` parses `_` as a normal `Ident` and `vm/compiler.go:915-925`
defines it like any name (only `for-in` special-cases it at `:1330,1347`). `_ := 1` creates a
referenceable variable. Treat `_` as a discard everywhere (`_ := x`, `a, _ := …`,
`import _ "x"`).

**P1-10. Missing idiomatic language features — [feature]**
- Tuple/multiple assignment: parsed (`vm/parser/parser.go:1154-1168`) but rejected with
  "tuple assignment not allowed" (`vm/compiler.go:902-904`). Support `a, b = b, a`.
- Trailing commas in array/map/call literals: `expectComma` errors when a comma precedes the
  closing token (`vm/parser/parser.go:304-319`; call sites `:282-291,553-563,1281-1287`).
- Full slice expressions `a[low:high:max]` (`:321-362` handles only one colon).
- Map literal keys limited to identifier/string (`:1246-1270`); allow arbitrary constant keys.
- Binary literals `0b1010`, hex floats `0x1p2`, digit separators `1_000`
  (`vm/parser/scanner.go:388-462`).
- Selector-chain type names: `type Time time.Time` parses but `compileType` only handles
  `*parser.Ident` (`vm/compiler_type.go:75-83,108-112`); struct fields with `pkg.Type` fail
  the same way.

**P1-11. Implement the promised compile-time type checking — [feature]**
`compileType` records field/param type names but `compileAssign`, `BinaryExpr`, and `Call`
never validate them; `isOfType` is permissive for unknown names (`vm/types.go:376-449`),
so a typo like `type Point struct { x: intt }` silently accepts anything. The stated goal of
"compile-time type checking" is largely unimplemented. Either implement it or adjust the
stated goal and document the runtime-only checking.

### Formatter correctness & limits

**P1-12. `%x`/`%X` bypass `MaxStringLen` — [bug][security]**
`vm/formatter.go:431-455` appends hex bytes directly to `f.buf.data`, bypassing
`fmtbuf.Write`/`WriteString` which enforce the limit (`:629-641`). `format("%x", huge)` can
allocate unbounded output and ignores `ErrStringLimit`. Route through the limited writer.

**P1-13. `%#v`/`%+v` are ignored — [bug]**
`vm/formatter.go:963-970` returns early for verb `'v'` via `fmtS(arg.String())` before the
`sharpV`/`plusV` logic at `:1243-1249` runs; `%#v` on a String prints raw text instead of
Go-quoted syntax. Also `fmtBytes` (`:915-951`) has no `default:` bad-verb case, so
unsupported verbs on `Bytes` print nothing silently.

### Bytecode / encoding correctness

**P1-14. Bytecode marshalling is non-deterministic — [bug]**
`vm/encoding.go:80-84` builds `objectMapCodec` and `sourceMapCodec` with
`bvalues.NewMapSerializer` (unsorted in binco). `Bytecode.Marshal` (`vm/bytecode.go:250-271`)
therefore emits map constants and source maps in random Go-map order. Use
`bvalues.NewSortedMapSerializer` for reproducible bytecode, caches, and golden files.

**P1-15. `RemoveDuplicates` ignores `Frozen` and hashes nested maps non-canonically — [bug]**
`vm/bytecode.go:419-443` collapses maps by `mapContentHash`, but the hash
(`:542-568`) includes only keys+values — not `m.Frozen` — so a frozen and a non-frozen map
with equal contents can be merged, changing whether one rejects mutation. Nested `*Map`
values are marshaled by the *unsorted* map serializer (`vm/encoding.go:273`), so two equal
maps containing nested maps can hash differently across runs. Include `Frozen` in the hash and
use a canonical (sorted) encoding.

**P1-16. `MakeInstruction` panics/truncates on operand overflow — [bug][hardening]**
`vm/instructions.go:10-35` indexes `operands[i]` with no length check and casts operands to
`byte`/`uint16` with no range check. A function with >255 args or >65535 constants silently
corrupts bytecode. Return an error (or clamp + reject) and centralize truncation-safe
instruction iteration shared by dispatch, `RemoveDuplicates`, `FormatInstructions`, and
builtin discovery (the latter currently index `parser.OpcodeOperands[b[i]]` unchecked at
`vm/compiler.go:2285-2294`, `vm/bytecode.go:44-57`, `vm/instructions.go:38-59`).

**P1-17. Embed/import path containment is skipped when `importBase` is empty — [bug][security]**
`vm/compiler.go:1100-1110` (embed) and `:725-733` (file import) only call `isPathWithinBase`
when `c.importBase != ""`. A standalone `Compiler` with only `importDir` set rejects absolute
paths (`:1084-1086,712-714`) but permits `//embed ../../etc/passwd`. Enforce containment
relative to the actual import dir even when `importBase` is unset.

### Concurrency & runtime hardening

**P1-18. `wait`/`waitTimeout`/`getRet` do not observe the caller's context — [bug]**
`vm/routinevm.go:144-160` (`wait` has no ctx), `:165-185` (`waitTimeout` receives but ignores
ctx), `:207-223` (`getRet` calls `wait(-1)`). A VM blocked in `r.wait()`/`r.result()` on a
handle that is *not* a descendant (e.g. passed through a channel) never unblocks on abort or
host cancellation. Thread `ctx` into `wait` and select on `ctx.Done()`, returning
`ErrVMAborted`.

**P1-19. `wait` leaks timers and overflows duration — [bug]**
`vm/routinevm.go:155` uses `time.After` (never stopped → timer lingers until expiry), and
`time.Duration(seconds) * time.Second` overflows for large `seconds` (the `100 years` sentinel
at `:149-151` is also `3_153_600_000` which already overflows `time.Duration` on 64-bit when
multiplied). Use `time.NewTimer` + `defer timer.Stop()` and clamp/validate the timeout.

**P1-20. `ShallowClone` shares mutable globals and streams — [bug][race]**
`vm/vm.go:167-184` copies the globals slice shallowly: an `*Array`/`*Map`/`*Bytes`/`*ObjectPtr`
global is shared by reference between parent and child (documented as "snapshot of globals" but
only scalars are isolated). `*ObjectPtr` globals share an unprotected `Value *Object` cell
(`vm/objects.go:1504-1529`), and `Bytes.BinaryOp` does in-place `append(o.Value, …)`
(`:552`). `In`/`Out`/`Args`/`config` are also shared by reference (`vm/vm.go:181-184`).
Deep-copy global elements cycle-safely (as `Array.Copy` does), copy `Args`, copy `config`, and
wrap `Out` in a mutex-guarded writer (or document streams must be thread-safe).

**P1-21. `CallFunc` does not isolate closure `Free` cells — [bug][race]**
`vm/callfunc.go:21-29` clones the VM but runs the original `*CompiledFunction`, unlike
`builtinStart` which calls `isolateClosureFree` (`vm/routinevm.go:76`). Concurrent `CallFunc`
on a closure races on shared `*ObjectPtr` cells via `OpSetFree`. Call `isolateClosureFree(cfn)`
before `clone.RunCompiled`.

**P1-22. Abort is not prioritized over a ready channel op — [bug]**
`objchan.send`/`recv` use a two-way `select` (`vm/routinevm.go:398-419`) and `builtinSelect`
adds the ctx arm among equals (`vm/select.go:88-99`). Go selects are random among ready cases,
so after `Abort()` a ready send/recv/select case can still execute once before unwind. Check
`ctx.Err()` before and after the channel select if strict abort semantics are desired.

**P1-23. `childCtl.errors` grows without bound — [bug]**
`vm/vm.go:277-281` appends every child error to a slice only drained when the VM finishes
(`:382-386`). A long-lived parent that spawns many failing routines accumulates memory. Cap as
a ring, expose/clear per `result()`, or summarize.

**P1-24. No limit on the number of child routines — [feature][security]**
`addChild` (`vm/vm.go:307-324`) has no count limit; a script can spawn unbounded goroutines.
Add a `MaxRoutines` config field (with a safe default) checked in `addChild`.

**P1-25. Cache channel method objects — [perf]**
`Chan.IndexGet` allocates a fresh `BuiltinFunction` on every `c.send`/`c.recv`/`c.close`
access (`vm/chan.go:77-91`). Cache the three on the `Chan`.

### Public API completeness & correctness

**P1-26. Honor configured stack sizes — [bug][hardening]**
`vm/vm.go:215` allocates `initialStackSize` regardless of `config.StackSize`, and
`checkGrowStack` (`:1434-1443`) only rejects once `sp >= StackSize` — a VM with
`StackSize < 64` still starts with 64 slots and pushes past its configured limit. Allocate
`min(initialStackSize, StackSize)` and reject pushes beyond `StackSize` for all paths
(including VM arguments and routine initial stacks).

**P1-27. Make `Program.Clone()` complete — [bug]**
`script.go:600-620` copies globals deep but not `args`, `stdin`, `stdout`, `maxStringLen`, or
module state — a clone silently drops stdin/stdout/args configuration. Copy those fields and
add independent-mutation tests.

**P1-28. Return an immutable bytecode snapshot from `Bytecode()` — [hardening]**
`script.go:390-397` returns the live `*vm.Bytecode`; a caller can mutate the constants or
instructions of a running/marshaled/cloned program. Return a deep copy or an immutable view.

**P1-29. Add `MaxBytesLen` to the public `Script`/`Program` API — [feature]**
`MaxStringLen` is configurable on both, but `MaxBytesLen` is not. Add fields + setters, thread
them through every `vm.NewVM` config, and preserve them through clone/marshal/unmarshal.
(`script.go:525,563`, `vm/vvm.go:86-119`.)

**P1-30. Serialize permissions and `maxStringLen` (and `maxBytesLen`) with the program — [bug]**
`Program.Marshal` (`script.go:500-511`) writes only global indices/globals/`maxAllocs` +
bytecode; `UnmarshalWithModules` (`:424-462`) restores only those. A round-tripped program
silently loses its `permissions` and `maxStringLen`. Either serialize them or document (and
enforce) that they are host-supplied at load time — and make it consistent.

**P1-31. Fix `Bytes.BinaryOp` using the global default limit — [bug]**
`vm/objects.go:549` checks `DefaultConfig.MaxBytesLen`, not the per-VM config. A VM with a
*looser* `MaxBytesLen` still fails at the default, while a *stricter* one is caught only later
in the run loop (`vm/vm.go:488-493`). Object methods cannot see the VM config, so move the
limit check entirely into the run loop (or pass the limit in) for `Bytes`/`String`/container
ops so the semantics match the configured VM.

**P1-32. Apply compile-time limits to embedded data — [bug]**
`vm/compiler.go:1129-1161` consults `vm.DefaultConfig` for embed/byte/string/constant limits
instead of the host-configured limits. Thread `Script`'s limits into the compiler so a host
with `SetMaxConstObjects`/`SetMaxStringLen` actually constrains `//embed` payloads.

**P1-33. Add custom-module metadata to compiled-program inspection — [feature]**
`info.go:61-67,183-190` and `rumo.go:91-103` hardcode `Modules()`. Add `StatWithModules`
(accept a module map) and expose required-module metadata so `Info.CanRun()` can be answered
against a custom module set, not just the built-in stdlib.

**P1-34. Make module registries concurrency-safe — [feature][hardening]**
`BuiltinModules`/`SourceModules` (`stdlib.go:22-40`) are exported mutable maps read by
`Modules()`/`Exports()` (`rumo.go:39-53`); concurrent mutation/iteration races. Replace with a
registry API (RW-lock or immutable snapshot on read) while keeping the current accessors.

**P1-35. Protect export maps from mutation — [hardening]**
`GetExportMap`/`Exports` (`stdlib.go:218-226`, `rumo.go:52-54`) return the module's live export
map. Return copy-on-read snapshots and document the snapshot semantics.

**P1-36. Preserve error identity in `Variable.Error()` — [bug]**
`variable.go:121-128` returns `errors.New(err.String())`, discarding the original error and its
`errors.Is`/`Unwrap` chain. Return the underlying error (or a wrapper preserving identity).

**P1-37. Add fallible variable conversions — [feature]**
`variable.go:44-76` (`Int`, `Int64`, `Float`, `Char`, `Bool`, `Array`, `Map`, `String`, `Bytes`)
return zero/nil on conversion failure, indistinguishable from a legitimate zero. Add `TryInt`,
`TryBool`, `TryFloat`, `TryString`, etc. returning `(value, ok)`; keep the existing methods.

**P1-38. Make `SetImports(nil)` deterministic — [bug]**
`script.go:147-150` stores `nil`; a `Compile` with no module map produces confusing
"module not found" behavior for source imports. Define nil as the default module map or reject
it at compile with a clear error; add tests for nil and empty maps.

**P1-39. Sort `Script.Add` variable registration — [bug]**
`script.go:311-314` iterates `s.variables` in random order and assigns symbol indices in that
order (`:318-324`). Programs with multiple added variables marshal to different bytecode/
checksums across runs. Sort names before defining symbols.

### Stdlib correctness & limits

**P1-40. JSON encode/decode do not enforce per-VM limits — [bug][security]**
`jsonDecode` (`std/json/json.go:18-47`) calls `Decode` with no config/limits; `Decode`
(`std/json/decode.go:20-40`) has no limits parameter. `jsonEncode`/`jsonIndent`/`jsonHTMLEscape`
(`:49-134`) buffer unboundedly and return `*vm.Bytes` unchecked. Thread ctx + limits through
encode/decode/indent/escape and enforce `MaxStringLen`/`MaxBytesLen`/`MaxAllocs` before
allocation.

**P1-41. JSON number overflow becomes `±Inf` silently — [bug]**
`std/json/decode.go:220-234` (`:233` `n, _ := strconv.ParseFloat(s, 64)`) discards the range
error, so `json.decode("1e999")` returns `+Inf` without error and re-encoding then fails
(`encode.go:266-268`). Propagate the error.

**P1-42. JSON encoder emits invalid UTF-8 — [bug]**
`std/json/encode.go:346-355` fast path copies bytes >0x7F verbatim and `encodeStringSlowPath`
(`:369-405`) does not replace invalid UTF-8 with U+FFFD. `json.encode` of an invalid-UTF-8
string produces invalid JSON. Replace invalid sequences like `encoding/json`.

**P1-43. text module correctness bugs — [bug]**
- Wrong declared return types for slice-returning functions (`fields`, `split`, `split_after`,
  `split_after_n`, `split_n` declared `(ret string)`) at `std/text/text.go:28,39-42`.
- `re_find` shape inconsistency: no-count path wraps the match in an extra array
  (`:149-168`) vs count path (`:180-201`).
- `substr` uses byte indices not runes (`:396-457`, `:454`) — can split a UTF-8 rune.
- `format_float` panics on empty fmt string / invalid bits (`:713-743`).
- `format_int` panics on invalid base (`:748-776`).
- `repeat("", -1)` panics (`:585-618`).
- `doTextReplace` allocates the full result buffer before limit checks (`:909`) — multi-GB
  allocation for `old=""`, large `new`.
- `textJoin` length expression can be negative/overflow (`:639,660`).

**P1-44. rand module panics on invalid input — [bug]**
`std/rand/rand.go:18` maps `rand.Int63n` directly (panics for `n<=0`) and `:21` maps
`rand.Perm` (panics for `n<0`, OOMs for huge `n`). Validate like `crand.intn`
(`std/crand/crand.go:59`).

**P1-45. time module loses fixed-zone offset on round-trip — [bug]**
`TimeObject` stores only `t.Location().String()` (`std/time/time.go:66-67`); numeric-offset
zones have `String() == ""` and named fixed zones fail `time.LoadLocation` in `ToGoTime`
(`:112-118`), falling back to UTC. Wall-clock accessors (`hour`, `format`) are wrong after
round-trip. Store the offset explicitly (e.g. `__zone_offset`).

**P1-46. `lookup_env` return value is inconsistent — [bug]**
`std/os/os.go:315-335` and `std/sys/sys.go:170-171` return `FalseValue` as the *value* when not
found vs `*vm.String` when found (and the "found" half of the advertised `(value, found)` tuple
never exists). Return a consistent `(value, found)` via a two-element array or document the
single-value behavior.

**P1-47. `os.exec` returns a nil `Process` object — [bug]**
`makeOSExecCommand.process()` (`std/os/os.go:594-601`) returns `makeOSProcess(cmd.Process)` even
when `cmd.Process` is nil; `.kill()`/`.signal()` then nil-deref. Guard nil.

**P1-48. Source modules are re-executed at every import site — [bug]**
Each import emits `OpConstant <compiledModule>` + `OpCall 0,0`
(`vm/compiler.go:697-704,741-746`); `compiledModules` is only a compile-time cache of the
`*CompiledFunction`. Importing the same source module from two modules runs it twice (duplicate
side effects, distinct state). Add a runtime module-instance cache keyed by module path.

**P1-49. Module registration panics on malformed defs — [hardening]**
`vm/module/source.go:20-27` and `vm/module/export.go:52,57` panic on malformed module/export
definitions, so a bad *source* module crashes the host at registration. Return errors instead.

**P1-50. `module.Func` panics on unsupported signatures — [hardening]**
`vm/module/builtin.go:106-201` silently accepts `vm.CallableFunc` and panics for unsupported
signatures; it lacks common signatures (`func(string) ([]string, error)`,
`func([]byte) ([]byte, error)`, `func(int64) string`, …). Add the missing wrappers (or return
errors) so module authors don't hand-roll ad-hoc wrappers (e.g. `std/time/time.go:248-250`).

**P1-51. Module wrapper metadata bugs — [bug]**
`vm/module/builtin.go:779` reports the second arg as `first` in `funcASSRSs`; `:857` uses
`args[0]` instead of `args[1]` in `funcASSRI`; `:76-77` maps `int32` constants to `*vm.Char`;
`vm/module/export.go:130-147` cannot represent multi-return/typed-container defs (parses
`(n int, err error)` as one bogus type string).

### Stdlib resource-limit bypasses

**P1-52. `fmt.print`/`println` use the global default, not the per-VM limit — [bug]**
`getPrintArgs` uses `vm.DefaultConfig.MaxStringLen` (`std/fmt/fmt.go:131`); use
`vm.ConfigFromContext`. Also `fmtPrintf`'s no-args path (`:59-63`) writes the raw format with no
width/string-limit handling.

**P1-53. `base64.encode`/`hex.encode` outputs are unchecked — [bug]**
Both go through `module.Func`'s `funcAYRS` (`vm/module/builtin.go:1113-1129`), which returns
`&vm.String` without the length check all other string wrappers apply. With
`MaxStringLen < 4/3·MaxBytesLen` (or 2× for hex) the output exceeds the configured limit.

**P1-54. `os.read_file` reads the whole file before checking limits — [bug]**
`std/os/os.go:194-199` reads the entire file then checks `MaxBytesLen`. Use `io.LimitReader`
with an incremental check so a huge file can't exhaust memory first.

**P1-55. `exec` output is unbounded and uncancellable — [bug]**
`std/os/os.go:519-521` wraps `cmd.Output`/`CombinedOutput` via `module.Func`, which checks
`MaxBytesLen` only *after* the subprocess produced all output; the VM ctx is discarded. Stream
output with a limit and observe ctx cancellation.

**P1-56. Builtin-created aggregates don't count against `MaxAllocs` — [bug]**
The VM decrements `allocs` by exactly 1 for any builtin call result (`vm/vm.go:978-982`);
arrays/maps built inside stdlib functions (regexp `find`, `re_split`, `strings.split` wrappers)
are not recursively counted, and the module wrappers (`funcARSs`, `funcASRSs`, `funcASSRSs`,
`funcASSIRSs`, `funcAIRSsE`) impose no element-count/total-size limit.

---

## P2 — Medium

### Tests & CI

**P2-01. Add real stdlib integration coverage — [test]**
Enable/expand `TestModulesRun` (`stdlib_test.go:18-61`, currently a `// TODO`) to cover every
module export, denied permissions, blocking I/O, cancellation, malformed arguments, and
js/wasm behavior.

**P2-02. Re-enable compiled CLI regression tests — [test]**
`cmd/main_test.go:35-61` leaves `TestRunCompiledFileExecutesOnlyOnce` commented out and its
body still calls the old 3-arg `rumo.CompileOnly`. Restore compiled-file execution, exact
source/bytecode equivalence, argument forwarding, malformed-bytecode handling, and
output-path failures.

**P2-03. Fix and test WASM startup races — [bug]**
`cmd/web/worker.js:31-44` and `cmd/web/rumo.js:150-188`: replace immediate-connect loss with
queued-event forwarding, add a MIME-type fallback in `instantiateStreaming`, and add lifecycle
tests for cancellation and repeated operations.

**P2-04. Repair release & cross-platform CI — [bug]**
- `.github/workflows/release.yml:35-37` runs `make docs`, which does not exist (`Makefile` has
  no `docs` target), and `:42` reads `build/release.md` which is never produced.
- The upload glob `build/rumo-*` (`release.yml:52`) does not match artifacts named
  `build/rumo_*` (`Makefile:55-65`) — no binaries would upload.
- Cross-build every release target in CI and compile/vet `js && wasm`
  (`.github/workflows/test.yml:28-31` never builds wasm, so `cmd/main_js.go` can regress
  unnoticed).

**P2-05. Add generated-stdlib freshness checks — [build]**
Regenerate stdlib/docs in CI and fail on diffs (`Makefile:73-75`); prevent filtered module
generation from overwriting complete generated artifacts; test multiline declaration parsing
(`std/main.go:112-136,189-212,306-320`).

**P2-06. Add browser/WASM smoke tests — [test]**
Load the web runtime headlessly (`Makefile:77-92`), execute source and compiled programs,
verify output/cancellation/routine state, and test fallback WASM loading.

**P2-07. Deterministic CLI cancellation tests — [test]**
`cmd/main_test.go:109-117` uses fixed sleeps; replace with script/readiness signaling and
guaranteed cleanup; test malformed invocations and filesystem failures.

**P2-08. Fix `make stdlib` not regenerating source-module docs — [bug]**
`std/main.go:280-290` only writes `doc/std-*.md` for builtin module dirs; `enum` is a source
module, so `doc/std-enum.md` can drift.

**P2-09. Wire `go vet`/wasm-check into CI and drop unused `golint` — [build]**
Per `AGENTS.md`, `GOOS=js GOARCH=wasm go vet ./cmd` should run in CI; `make lint` (using the
deprecated `golint`) is never invoked.

### CLI & UX

**P2-10. REPL line reader drops piped input — [bug]**
`rumo.go:196-219` creates a fresh `bufio.NewReader(rl.stdin)` on every `ReadLine()` call
(`:201`), discarding any bytes buffered beyond the first `\n`, and returns `"", io.EOF` for a
final line without `\n` after writing it to the buffer (`:204-215`). Confirmed: 
`printf '1+1\n2+2\n' | go run ./cmd` prints only `2`. Keep one `*bufio.Reader` on the struct
and, on EOF, return the buffered line if non-empty.

**P2-11. Requested help should go to stdout — [bug]**
`cmd/main.go:36-38` routes `-h`/`--help`/`help` to `usage(stderr)`; convention is requested help
→ stdout with exit 0. `usage` (`:78`) also omits the bare `<file>` invocation and the no-arg
REPL.

**P2-12. `splitArgs` doesn't support `--` before the file — [bug]**
`cmd/main.go:109-118` treats `rumo run -- script.rumo` as file=`"--"`. Handle the `--` separator.

**P2-13. `version` ignores extra args — [bug]**
`cmd/main.go:39-41` prints version and exits 0 even for `rumo version junk`.

**P2-14. Add CLI aliases `compile`/`repl`/`stat` — [feature]**
Only `run`/`build`/`info`/`version`/`-o` exist (`cmd/main.go:35-74`). Add `stat` (alias for
`info`) and `compile` (alias for `build`) if intended.

**P2-15. Add script-side stdin support — [feature]**
`VM.In` is wired (`vm/vm.go:116,182`) and js plumbing exists (`cmd/main_js.go`), but no
builtin/module consumes `In`, so stdin options are inert. Add an `os.stdin`/read primitive.

### js/wasm runtime

**P2-16. js `runCompiled` passes empty `argv[0]` — [bug]**
`cmd/main_js.go:515` sets `append([]string{""}, args...)`; `runSource` uses the script path
(`:499`), and the CLI passes the file path (`cmd/main.go:89`). Make compiled and source runs
consistent.

**P2-17. `handlePortMessage` can panic on malformed messages — [bug]**
`cmd/main_js.go:1191,1197,1262,1266,1280,1302,1313` call `.String()`/`.Int()` without type/
existence checks; a missing/wrong-typed field raises a Go panic inside the handler.

**P2-18. vm-host `running` flag never resets — [bug]**
`cmd/main_js.go:1005-1008` sets `running` via CAS but nothing stores `false` after `runOneVM`
returns (`:1035-1094`), so a reused worker permanently answers "already running".

**P2-19. `portSpawn` completion `postMessage` lacks a recover — [bug]**
`cmd/main_js.go:1437-1448` calls `port.Call("postMessage", msg)` without `recover` (unlike
`onChunk` at `:1421-1426`); posting to a closed port can panic.

**P2-20. JS API leaks `js.FuncOf` callbacks — [bug]**
Per-`spawn` handle callbacks are `js.FuncOf`-wrapped and never `Release`d
(`cmd/main_js.go:765-822`); `monitorBus` ports/callbacks are append-only (`:329-358,841-847`);
`portStream` is unused dead code (`:1451-1464`).

**P2-21. Expose sandbox configuration in the JS API — [feature]**
`cmd/main_js.go:482-544` hardcodes unrestricted permissions and default limits; add
`opts.permissions`, `opts.maxAllocs`, `opts.maxStringLen` (see P0-06).

**P2-22. No `cancel` for `rumo.run` in the page API — [feature]**
`cmd/web/rumo.js:119-189` builds `handle.cancel` but `run()`/`runCompiled()` return only
`handle.done` (`:192-200`); expose `cancel` so long `rumo.run` can be interrupted.

### Missing stdlib modules & functions

**P2-23. Add commonly-expected stdlib modules — [feature]**
`sort`, `hash`/`hmac` (sha256/sha1/md5/hmac — security-significant for token/ID generation),
`url` (escape/unescape/parse), `csv`, `path`/`filepath` (join/basename/dir/clean/glob/walk),
and `encoding` beyond base64/hex/json. Also: `text` gaps (`index_byte`, `last_index_byte`,
UTF-8-correct substring), `time` gaps (`load_location`, `parse_in_location`, `unix_milli`/
`unix_micro`, RFC3339 constants, zone-offset accessor), `os` gaps (`write_file`/`append_file`,
`read_at`/`write_at`, dir walk/glob), `math` gaps (`round`, `round_to_even`, `fma`, `sincos`).

### Documentation & repo hygiene

**P2-24. Fix stale docs and API references — [docs]**
- `README.md:38` uses removed `rumo.NewScript([]byte(src))` (actual: `NewScript(fsys fs.FS,
  path string)`); `README.md:97-98` uses `go` instead of `start`; `README.md:7` badge points at
  the wrong repo.
- `doc/index.md:9-19` links to `stdlib-cli.md`/`stdlib-os.md` (files are named `std-*.md`);
  `stdlib-cli.md`/`stdlib.md` do not exist; `sys`/`crand` missing from the module list;
  `doc/index.md:248`, `doc/builtins.md:8,161` link to missing `runtime-types.md`/`formatting.md`.
- `doc/index.md:500-512` "Differences from Go" still claims no structs/channels/goroutines/
  switch/goto/defer — all now implemented.
- `doc/builtins.md` misses `int32`, `uint32`, `float32`, `float64`, `char`, `ptr`, `array`,
  `map`, `range`, `args`, `stop`, `chan`.
- `doc/interop.md`/`doc/embed.md`/`doc/objects.md` use removed `NewScript([]byte)`,
  `Script.EnableFileImport`, `rumo.Compiled`, `objects.ModuleMap`/`std.GetModuleMap`,
  `Script.SetImportDir` (none exist).
- `doc/cli.md` misses the `info` subcommand and script-args forwarding.

**P2-25. Fix the web playground default script — [bug]**
`cmd/web/index.html:142` imports `"times"` (the module is `"time"`) and `:147` uses
`go func() {...}()` (keyword is `start`). Both fail on load.

**P2-26. `.gitignore` misses generated syntax artifacts — [build]**
`Makefile:98-108` writes `bin/*.vsix`/`bin/*.zip`, which `.gitignore` does not ignore.

**P2-27. Improve cancellation for blocking stdlib operations — [feature]**
Ensure file/process APIs observe VM context cancellation (see P1-18, P1-55), and document which
operations have only cooperative cancellation (`script.go:572-583`).

### Diagnostics & observability

**P2-28. Add VM execution observability — [feature]**
Provide optional callback/trace events for instruction steps, allocations, routine/channel
transitions, and abort reasons to aid embedding diagnostics and debugging.

**P2-29. Add a VM state snapshot/debug API — [feature]**
Expose stack, frames, globals, active routines, and channels in a race-safe diagnostic view for
REPL and host debugging, without changing normal execution semantics.

**P2-30. Resolve the symbol-table duplicate-free-variable TODO — [bug][hardening]**
`vm/symbol_table.go:174-183` `defineFree` appends with no duplicate check; the comment at
`:175` flags it. Add duplicate handling and tests for closure capture order, duplicate names,
and nested closures (a duplicate shifts `ScopeFree` indices, corrupting free-variable
resolution).

---

## P3 — Low

### Performance

**P3-01. Benchmark VM hot paths — [perf][test]**
Add benchmarks for dispatch, allocations, container ops, `Clone()`, routine creation, channel
ops, and bytecode deserialization to catch regressions from bytecode/builtin-index changes.

**P3-02. Optimize formatter hot paths — [perf]**
`fmtBytes` `%v` writes one byte at a time with a limit check each (`vm/formatter.go:933-940`);
`encodeString` uses `bytes.NewBuffer` without preallocation (`std/json/encode.go:340-362`);
`doTextRegexpReplace` uses O(n²) string concatenation (`std/text/text.go:1165,1172`).

**P3-03. Avoid recompiling regexes on every call — [perf]**
`re_match`/`re_find`/`re_replace`/`re_split` recompile the pattern per call (documented at
`std/text/text.go:18-21`). Add a small LRU or cache keyed on pattern string.

**P3-04. Reduce `RemoveDuplicates` map-hashing cost — [perf]**
`mapContentHash` fully snapshots + marshals every non-module `*Map` per candidate
(`vm/bytecode.go:542-568`), O(total bytes) per map, with per-value buffers and sorted key
slices; expensive and repeated for large embedded maps.

**P3-05. Pool `select` case slices / cache reflect values — [perf]**
`builtinSelect` rebuilds `[]reflect.SelectCase` per call (`vm/select.go:41,99`). Cache
per-channel `reflect.Value` or pool the slice.

**P3-06. `ShallowClone` cost grows with deep-copy fix — [perf]**
O(GlobalsSize) per `start`; with the P1-20 deep-copy this grows. Consider copy-on-write if
globals are large and spawns are hot.

### Tooling

**P3-07. Generate editor metadata from one source of truth — [feature]**
Derive Vim/Neovim syntax (`vm/syntax/`), docs, and REPL completions from the language grammar
so keyword/builtin lists (`vm/token/token.go`, `rumo.go` completer) can't drift.

---

## Appendix — consolidated raw findings by area (quick index)

| Area | Highest-value items |
|---|---|
| Sandbox/security | P0-01…P0-06 (os/sys gates, env-read, file handle bypasses, deny-by-default), P1-12, P1-40 (format/json limits) |
| Process crash | P0-07 (recursive closure `start`), P0-08 (`chan(-1)`), P0-09 (select send-on-closed) |
| Bytecode robustness | P0-10…P0-13, P1-14…P1-17 |
| Language semantics | P1-01…P1-11 |
| Concurrency | P1-18…P1-25 |
| Public API | P1-26…P1-39 |
| Stdlib | P1-40…P1-56 |
| Tests/CI | P2-01…P2-09 |
| CLI/UX | P2-10…P2-15 |
| js/wasm | P2-16…P2-22 |
| Stdlib modules | P2-23 |
| Docs | P2-24…P2-27 |
| Diagnostics | P2-28…P2-30 |
| Performance | P3-01…P3-06 |
| Tooling | P3-07 |
| Pre-release cleanup | V1…V6 |
