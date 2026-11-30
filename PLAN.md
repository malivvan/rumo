# rumo — complete implementation plan

> **Source backlog:** `IMPROVE.md` (112 items: V1–V6, P0-01–P0-13, P1-01–P1-56,
> P2-01–P2-30, P3-01–P3-07). The source file has been processed and removed;
> this document is the durable record.
> **Baseline:** commit `329233a` (IMPROVE.md added), on top of `476b278`
> (native FFI removal + binco migration).
> **Purpose:** an execution-ready plan for the coding agent. This document is
> planning only; no production code is changed here.
> **Pre-release policy:** rumo is pre-1.0. Breaking API, bytecode, and CLI
> changes are allowed. Do not preserve legacy format versions, deprecated
> aliases, or removed-feature plumbing unless an item explicitly says to.

## Progress log

- **Gate A (V1–V6) — complete.** `FormatVersion` is now `v1` with no history or
  migration paths; `Ptr`/`ptr`/`is_ptr`/`ToPtr` and unsafe-pointer reachability
  are removed; the `readline` build tag and `golint` are gone; version reporting
  uses the embedded `VERSION` file plus VCS build info; unused numeric aliases
  are removed. `go test ./...` and `go vet ./...` pass.
- **Gate B (bytecode foundation) — complete.** Added checked instruction
  construction/length helpers, `BYTC` + version headers, a structural and
  stack-depth verifier with dispatch backstops, bounded name/embed tables,
  panic-free source metadata, deterministic sorted map serialization, and
  canonical dedup hashing that keeps frozen and mutable maps distinct. New
  verifier/determinism/fuzz tests pass; `go test -race ./vm/...` passes.
- **Gate C (sandbox/permissions) — complete.** Added `AllowEnvRead` and
  `AllowFileStat`, a shared deny-by-default `PermissionsFromContext` and
  `ContextWithPermissions`, gated all privileged `std/os`/`std/sys` operations
  (including file-handle methods, open flags, and metadata), made direct
  builtin calls deny by default (`require.CallWithPermissions` for tests),
  removed unrestricted defaults from the js runtime, switched bytes/fmt/
  base64/hex/read_file/exec limits to the per-VM config, and added aggregate
  allocation accounting/limits. New os permission tests pass.
- **Gate D (crash/concurrency) — complete.** Fixed recursive-closure
  isolation by registering replacement cells before recursion; made `chan(-1)`
  and oversized buffers script errors; added send-on-closed prechecks/recover
  in `select`; made waits context-aware with stopped timers and overflow
  clamping; deep-copied clone globals/args/config with a shared locked output
  writer; isolated closures in `CallFunc`; prioritized abort over ready channel
  cases; bounded child-error history; added `MaxRoutines`; and cached channel
  method objects. `go test -race ./vm/...` passes, including new channel/select
  regression tests.
- **Gate E (language/compiler) — complete.** Literals now parse with the
  correct base/value/error (hex/binary/octal/hex-float/digit separators);
  compound-assignment and switch-tag operands evaluate once; select `=`
  assigns existing variables; labeled break/continue and continue-through-
  switch/select work; goto-over-declaration and module top-level return/defer
  are rejected; locals are zero-initialized; `_` is a true discard; tuple
  assignment, trailing commas, 3-index slices, expression map keys, and
  selector-chain type names are implemented; type declarations validate known
  field/parameter/result/underlying types. New language regression tests pass.
- **Gate F (API/lifecycle) — complete.** Stack sizes are honored with bounded
  growth; `Program.Clone`/`Bytecode()` return independent deep snapshots;
  `MaxBytesLen` is exposed and propagated; program limits are serialized, while
  embedded permissions are metadata only and never self-granted; compile-time
  limits come from the host config; `StatWithModules`/`CanRunWithModules` are
  available; module registries/export maps are locked/snapshotted; `Variable`
  error identity and fallible conversions are fixed; `SetImports(nil)` means
  the default registry; and `Script.Add` registration is sorted.
- **Gate G (stdlib) — complete.** JSON now enforces per-VM limits, overflow
  errors, and valid UTF-8; text signatures/formatting/substring/repeat/join/
  replace limits are hardened; rand rejects invalid inputs; time preserves
  fixed-zone offsets; `lookup_env` returns `[value,found]`; `exec.process`
  guards a nil process; source modules execute once per program via a runtime
  cache; module registration has checked APIs, new common signatures, correct
  wrapper metadata, int32 constants, and multi-output export parsing. Generated
  stdlib docs were refreshed.
- **Gate H (tests/CI/CLI/docs) — core complete.** REPL buffered input,
  help/aliases/`--`/version handling, web sample, `.gitignore`, CI vet/wasm/
  cross-build/freshness checks, release globs, `make docs`, compiled CLI tests,
  script stdin, JS argv/running-flag/postMessage fixes, JS run cancellation,
  WASM instantiation fallback, docs refresh, `sort`/`hash`/`url`/`path` modules,
  text/math/time/os gap functions, observer/state APIs, and benchmarks are in
  place. Browser harness tests, JS message-validation/leak sweeps, JS sandbox
  option plumbing, full CSV/encoding modules, and some deterministic CLI
  cancellation tests remain as follow-ups.
- **Gate I (performance/tooling) — partial.** Hot-path benchmarks are added;
  formatter/select/dedup/regex-cache/clone performance work and generated
  editor metadata remain follow-ups.

---

## 0. Execution guide

### 0.1 Traceability and completeness

This plan contains one section per backlog item. The item ID appears at the
start of every section and in the coverage matrix at the end. Before declaring
the whole backlog complete:

1. Every ID from `V1`–`V6`, `P0-01`–`P0-13`, `P1-01`–`P1-56`, `P2-01`–`P2-30`,
   and `P3-01`–`P3-07` must have a matching `### <ID>` section.
2. Every item's **Acceptance** checklist must be satisfied and recorded in the
   commit/PR description.
3. The final verification matrix in §0.5 must be green.

Line numbers in the source backlog are approximate. Locate code by symbol name
and file. If a referenced line no longer matches, use the symbol and update the
plan's own note rather than silently skipping the item.

### 0.2 Workstreams and recommended order

The backlog is priority-ordered, but several items share foundations. Implement
in this dependency order to avoid rework:

| Gate | Work | Items | Exit condition |
|---|---|---|---|
| A | Pre-release cleanup | V1–V6 | `go test ./...` passes after deleting version history, `Ptr`, `readline` tag, `golint`, legacy version helpers, unused aliases. |
| B | Bytecode foundation | P0-11, P1-16, P0-10, P0-12, P0-13, P1-14, P1-15 | Bytecode has one magic/version, safe instruction construction, a verifier, bounded counts, deterministic sorted map encoding, and canonical dedup hashing. |
| C | Sandbox and permission model | P0-01, P0-02, P0-03, P0-04, P0-05, P0-06, P1-31, P1-52, P1-53, P1-54, P1-55, P1-56 | Deny-by-default holds for every privileged path, including direct builtin calls and js/wasm; limit checks use per-VM config. |
| D | Crash and concurrency safety | P0-07, P0-08, P0-09, P1-18, P1-19, P1-20, P1-21, P1-22, P1-23, P1-24, P1-25 | No script-triggered `panic`/`fatal error`; waits observe cancellation; clones/routines isolate mutable state; routine count is capped. |
| E | Language and compiler correctness | P1-01–P1-11 | Literal values, evaluation order, labels, `_`, tuple assignment, trailing commas, slices, map keys, and compile-time types are implemented and tested. |
| F | Public API and program lifecycle | P1-26–P1-39 | Stack limits honored, `Clone`/`Bytecode()` safe, all limits/permissions round-trip, module registries race-free, variable conversions fallible. |
| G | Stdlib correctness and limits | P1-40–P1-56 | JSON/text/rand/time/os/sys behavior and limits are correct and covered by integration tests. |
| H | Tests, CI, CLI, docs | P2-01–P2-30 | CI covers race/wasm/cross-build/docs freshness; CLI/REPL/web behavior fixed; docs match reality. |
| I | Performance and tooling | P3-01–P3-07 | Benchmarks exist and the listed hot paths are improved or measured; editor metadata is generated from one source. |

A gate is not finished until `go test ./...` and its gate-specific tests pass.
Run `go test -race ./...` at the end of B, C, D, E, F, and G.

### 0.3 Branch and commit strategy

- Work on a branch named `improve-backlog` (or one branch per gate if the host
  prefers smaller PRs).
- One commit per backlog item or per tightly coupled group (e.g. P0-01/P0-02/
  P0-03/P0-04 may be one sandbox commit; P1-01/P1-02/P1-03 may be one compiler
  commit).
- Commit messages: `<ID>: <imperative summary>` followed by a short body naming
  behavior changes and tests.
- Never mix a behavior fix with a large unrelated refactor. If a refactor is
  required by an item (e.g. verifier), name it in the commit body.
- Regenerate generated files (`stdlib.go`, `doc/std-*.md`) in the same commit
  that changes their source definitions.

### 0.4 Verification commands

Run from the repository root. The host caps foreground commands at ~2 minutes;
use background jobs for the full race suite.

```bash
# Fast, required after every gate
go test ./...

# Full race matrix (background; may exceed 2 minutes)
go test -race ./...

# Target-specific checks required by AGENTS.md
GOOS=js GOARCH=wasm go vet ./cmd
GOOS=js GOARCH=wasm go build ./...
GOOS=linux GOARCH=386 go build ./...

# Repository scripts
make test                 # gotestsum + race + CLI e2e
make stdlib               # regenerate stdlib.go + doc/std-*.md
make js                   # wasm bundle
go run ./cmd vm/testdata/cli/test.rumo > /dev/null   # CLI e2e

# Hygiene
gofmt -l <changed files>
git diff --check
```

Security-focused test selection while working on gate C:

```bash
go test ./std/os ./std/sys ./vm ./... -run 'Permission|Sandbox|Deny|Limit'
```

Bytecode-focused selection while working on gate B:

```bash
go test ./vm/... -run 'Bytecode|Verify|Marshal|Unmarshal|Instruction|Deterministic'
```

### 0.5 Definition of done (per item)

An item is done only when all of the following are true:

- [ ] Code implements the described behavior, with no debug prints or dead
      scaffolding left behind.
- [ ] Unit tests cover the happy path, the error path, and the boundary values
      named in the item.
- [ ] Integration/script tests cover observable language or stdlib behavior.
- [ ] `go test ./...` passes; `go test -race` passes for concurrency changes.
- [ ] `go vet` adds no new findings (the existing `vm/vvm.go` unsafe.Pointer
      warning is tracked, not a new regression).
- [ ] `gofmt` is clean on touched files (pre-existing unformatted files may be
      left alone unless the item explicitly cleans them).
- [ ] Documentation and generated docs are updated when behavior, API, CLI, or
      module signatures change.
- [ ] The item's **Acceptance** checklist is fully checked.
- [ ] A regression test fails before the fix and passes after it, where
      practical.

### 0.6 Global constraints

- **Deny by default:** new privileged capabilities start denied; never restore
  an unrestricted fallback for a missing VM context.
- **Untrusted input must not panic:** parser, bytecode decoder, verifier, and
  VM dispatch must return errors for malformed input. `recover` is allowed only
  at the outer boundary (e.g. around `reflect.Select`); it must convert to a
  typed error.
- **Per-VM limits:** use `vm.ConfigFromContext(ctx)` inside builtins. Never use
  `vm.DefaultConfig` for runtime limit decisions.
- **Cycle-safe containers:** use the existing visited-set helpers for
  `Equals`/`Copy`/`String`/hashing. Never key visited sets by
  `uintptr(unsafe.Pointer(...))`.
- **No new cgo:** keep the core pure Go and js/wasm-compatible.
- **Determinism:** bytecode and hashes are stable across runs and insertion
  orders. Sort maps or use sorted serializers.
- **Generated docs:** edit `Func(...)`/`Const(...)` definitions in Go; run
  `make stdlib`; never hand-edit `doc/std-*.md`.

### 0.7 Risk register

| Risk | Mitigation |
|---|---|
| Bytecode verifier rejects valid compiler output | Build the verifier from the VM dispatch semantics; run it against every test fixture and a corpus of compiled stdlib modules; add an opt-out flag only if needed for debugging. |
| Removing `Ptr` breaks hidden host usage | Pre-release policy; search all tests/docs; if a host-provided opaque handle is still needed, do not remove `Ptr`—replace it with a documented token type and update V2 accordingly. The plan assumes removal. |
| Type checker changes semantics for valid scripts | Stage it as a warning-only pass first, then errors; use `any`/`undefined` escape hatches; run the full fixture corpus. |
| Sandbox gating breaks stdlib tests that call builtins directly | Add `vm.ContextWithPermissions`/`VM.Context()` and update test helpers to pass explicit permissions. |
| Deterministic serialization changes golden files | Update golden fixtures in the same commit; document the format change under V1/P1-14. |
| Module cache changes import side effects | Add tests for importing the same module from two modules and from two routines; cache per program/VM, reset on new run. |

---

## 1. Cross-cutting designs

These designs are referenced by multiple item sections. Implement them when the
first dependent item needs them, then reuse.

### 1.1 Sandbox capability model

Current state: `vm.Permissions` has only `AllowExec`, `AllowExit`,
`AllowEnvWrite`, `AllowChdir`, `AllowFileRead`, `AllowFileWrite`. `std/os` and
`std/sys` duplicate `permsFromCtx`, which falls back to
`vm.UnrestrictedPermissions()` when no VM is present.

Target model:

| Capability | Default | Grants |
|---|---|---|
| `AllowExec` | false | `os.exec`, `os.start_process`, `sys.kill`, process creation. |
| `AllowExit` | false | `os.exit`, `sys.exit`. |
| `AllowEnvRead` **(new)** | false | `environ`, `getenv`, `lookup_env`, `expand_env` in `std/os` and `std/sys`. |
| `AllowEnvWrite` | false | `setenv`, `unsetenv`, `clearenv`. |
| `AllowChdir` | false | `chdir`, `file.chdir`. |
| `AllowFileRead` | false | `read_file`, read-only `open`/`open_file`, `readlink` (path disclosure). |
| `AllowFileWrite` | false | `create`, write/read-write `open_file`, `chmod`, `chown`, `lchown`, `link`, `rename`, `symlink`, `mkdir`, `mkdir_all`, `remove`, `remove_all`, `truncate`, `file.chmod`. |
| `AllowFileStat` **(new)** | false | `stat` (metadata disclosure). |

Implementation rules:

- Add `vm.PermissionsFromContext(ctx) Permissions` in `vm/vvm.go`; return the
  zero `Permissions` when `VMFromContext` is absent. Delete the duplicated
  `permsFromCtx` functions in `std/os` and `std/sys`.
- Add `WithDenyEnvRead` and `WithDenyFileStat`; extend
  `UnrestrictedPermissions()`.
- Add `vm.ContextWithPermissions(ctx, perms)` (or `(*VM).Context()` plus a
  test helper) so direct builtin tests can supply explicit capabilities.
- `Exec`/`Exit` remain as-is except for audit.
- `AllowFileWrite` is the sole write-capability gate for metadata mutations;
  do not add a second "AllowChmod"-style flag unless a concrete need appears.
- Document the matrix in `doc/interop.md` and `vm/vvm.go`.

### 1.2 Bytecode v1, instruction safety, and verification

- **V1** collapses the format to version `1` and deletes migration history.
- **P0-11** gives `Bytecode.Marshal` its own `[4]BYTC [2]version` header. The
  outer `Program` header (`RUMO`, version, size, SHA-256) remains. `Bytecode` is
  also usable standalone by hosts/tests, so it must self-identify.
- **P1-16** centralizes instruction encoding:
  - Add `parser.InstructionLength(op) (int, bool)` and
    `parser.InstructionOperandWidths(op) ([]int, bool)` that bounds-check the
    opcode.
  - Add `vm.MakeInstructionChecked(op, operands...) ([]byte, error)`.
  - Keep `vm.MakeInstruction` as a test/compiler convenience that panics with a
    typed `ErrInvalidInstruction` only on programmer error; compiler paths must
    call the checked variant and return a compile error for:
    - missing operand values,
    - >255 for 1-byte operands,
    - >65535 for 2-byte operands.
  - Replace unchecked `parser.OpcodeOperands[op]` indexing in
    `collectBuiltinIndices`, `patchBuiltinIndices`, `updateConstIndexes`,
    `FormatInstructions`, and any disassembler with the checked helper.
- **P0-10** creates `vm/verify.go`:
  - `type VerifyOptions struct { GlobalsSize, StackSize, MaxFrames int; MaxStringLen, MaxBytesLen int }`
  - `func VerifyBytecode(b *Bytecode, opts VerifyOptions) error`
  - Structural pass: instruction widths, instruction-start offsets, operand
    ranges, constant/builtin/global/local/free indices, jump targets, function
    metadata, source-map positions.
  - Dataflow pass: per-function worklist over basic blocks; track stack depth
    and (where feasible) abstract stack types; reject negative depth, overflow,
    inconsistent merges, `OpMap` non-string keys, `OpIterator*` non-iterator
    operands where known.
  - Runtime backstops remain in the dispatch loop for values whose type is only
    known at run time; convert panics/assertions to
    `ErrInvalidBytecode`/`ErrInvalidArgumentType`.
  - Call it from `Bytecode.Unmarshal` (structural + default limits) and from
    `Program.UnmarshalWithModules` / `VM.RunCompiled` with actual globals and
    config. Cache the structural result on `Bytecode` if profiling shows it
    matters.
- **P0-12** hardens source metadata: empty file sets and out-of-range
  `Pos`/`SourceMap` entries return errors or `NoPos`, never panic.
- **P0-13** bounds decoded counts against remaining bytes before allocation.

### 1.3 Deterministic encoding and deduplication

- Use `bvalues.NewSortedMapSerializer` for every serialized Go map:
  - `vm/encoding.go`: `objectMapCodec`, `sourceMapCodec`.
  - `script.go`: `programGlobalIndicesCodec`.
- The sorted serializer sorts by encoded key bytes; this makes bytecode stable
  across Go map iteration and process restarts.
- `mapContentHash` must include:
  - a type/kind discriminator,
  - `Frozen` for maps,
  - a canonical sorted encoding of keys and nested values.
- Add a deterministic golden test: marshal the same logical `Bytecode` twice
  (and with maps built in different insertion orders) and compare bytes.
- Any format change caused by sorting is acceptable under V1; update fixtures.

### 1.4 Program metadata, limits, and cloning

- Add `maxBytesLen` to `Script` and `Program`, with
  `SetMaxBytesLen`/serialization and propagation to every `vm.NewVM`.
- Serialize, in order, after the `Program` header:
  `globalIndices`, `globals`, `maxAllocs`, `maxStringLen`, `maxBytesLen`,
  `permissions` (stable bitmask codec), then the `Bytecode` blob.
- **Security rule for embedded permissions:** a serialized program must never
  be able to grant itself privileges. `Program.Unmarshal` must ignore the
  embedded permission bits by default and keep the host/default (deny-all)
  permissions. The bits are metadata for inspection and for a trusted
  round-trip API (e.g. `UnmarshalWithOptions{TrustEmbeddedPermissions: true}`
  or an explicit `SetPermissions` after load). Document this rule in
  `doc/interop.md`. Resource limits may be restored subject to host policy;
  if a host wants to cap them, it can override after load.
- Add `vm.PermissionsCodec` (or equivalent) with a fixed bit order; do not rely
  on struct layout.
- `Program.Clone` copies `args`, `stdin`, `stdout`, `maxStringLen`,
  `maxBytesLen`, `maxAllocs`, `permissions`, and module state. Globals are
  deep-copied with `Object.Copy` (cycle-safe where the container type supports
  it); `Bytes` and `ObjectPtr` must be explicitly copied.
- `Program.Bytecode()` returns a deep immutable snapshot (copy instructions,
  constants, file set, embeds), or a documented read-only view that cannot
  mutate the running program.

### 1.5 Runtime isolation, cancellation, and routine limits

- `vm.Config` gains `MaxRoutines int` (safe default, e.g. 1024; `-1` =
  unlimited for trusted hosts). `addChild` rejects beyond the limit with a
  typed error.
- `routineVM.wait` becomes `wait(ctx, seconds)`; `waitTimeout` and `getRet`
  pass the caller's context. Wait on `doneChan`, a `time.Timer`, and
  `ctx.Done()`. Stop timers with `defer timer.Stop()`. Clamp/validate timeout
  multiplication to avoid `time.Duration` overflow.
- Abort priority: check `ctx.Err()` before and after channel/select operations;
  do not rely on Go's random selection among ready cases.
- `ShallowClone` deep-copies globals via `Object.Copy`, copies `Args` and
  `config`, and wraps `Out` in a mutex-guarded writer (or documents that
  streams must be thread-safe). Share only immutable constants and the program
  module cache.
- `CallFunc` calls `isolateClosureFree` before `RunCompiled`.
- `childCtl.errors` becomes a bounded ring (or is summarized); expose/clear
  errors per `result()`.
- Cache channel `send`/`recv`/`close` `BuiltinFunction` objects on `*Chan`.

### 1.6 Module system

- Source module instance cache: imports of the same module path execute once
  per program run. Recommended design: add a new opcode
  `OpImportModule <constIndex>` whose constant is a `*CompiledFunction` with a
  `ModulePath` field (serialized), plus a per-VM `moduleCache` keyed by
  identifier. `OpImportModule` checks the cache, otherwise sets up a call frame
  with a "store result on return" hook. Child routines share the cache through
  `ShallowClone`.
  - Alternative if a new opcode is too invasive: introduce a
    `*ModuleInit` object whose `Call` runs the module function once and caches
    the result. Either design must preserve per-program isolation and the
    `Bytecode` verifier/encoder metadata.
- Module registries: add `sync.RWMutex` around `BuiltinModules`/
  `SourceModules` access. Provide `RegisterBuiltinModule`,
  `RegisterSourceModule`, and snapshot reads in `Modules()`, `Exports()`,
  `GetModuleMap`, `GetExportMap`, `AllModuleNames`. Document direct map writes
  as unsafe; if a stricter API is desired, move the maps behind an unexported
  registry type and return snapshots.
- `GetExportMap`/`Exports` return copies, not live maps.
- `StatWithModules` accepts a `*vm.ModuleMap` and uses it for module
  availability, so custom hosts get correct `Info.CanRun`.
- Module definition parsing returns errors instead of panicking; `module.Func`
  gains missing signatures (see P1-50) and fixes metadata names.

### 1.7 Compile-time type system

Add a semantic analysis pass that runs after parsing and before/during
lowering. Keep it intentionally smaller than Go:

- Descriptor: `Type{Kind, Name, Elem, Key, Params, Results, VarArgs}` with
  `KindAny`/`KindUnknown` escape hatches.
- Symbol table entries gain optional `Type` and `Declared` metadata. Builtins
  get signatures from a central table.
- Resolve `parser.Ident`, `parser.SelectorExpr` (`pkg.Type`), `*T`, `[]T`,
  `map[K]V`, typed struct fields, and typed func signatures into descriptors.
- Check:
  - duplicate/unknown type declarations and struct fields,
  - assignment/definition compatibility (`x := v` infers; `x: T = v` checks),
  - function call arity, varargs, parameter types, result use,
  - binary/unary operators against operand kinds,
  - indexing/slicing/selector use against array/map/struct kinds,
  - `return` values against the declared result,
  - range/key/value types.
- Unknown or `any` types are permissive; `undefined` is compatible with
  everything but cannot be used for arithmetic.
- Runtime coercion/checks remain as a backstop (especially for host values).
- Provide a `Compiler` option to report warnings instead of errors during the
  transition; the final state is compile errors for definite mismatches.

### 1.8 Stdlib limits, wrappers, and error model

- Add shared helpers in `vm` or `vm/module`:
  - `CheckString(ctx, s) error`
  - `CheckBytes(ctx, b) error`
  - `CheckAllocs(ctx, n) error` (where feasible)
- Update `module.Func` wrappers (`funcAYRS`, `funcARSs`, `funcASRSs`,
  `funcASSRSs`, `funcASSRI`, etc.) to use ctx-aware limits and correct argument
  names.
- Add a fallible conversion API on `Variable` (P1-37) and preserve error
  identity (P1-36).
- Prefer returning `*vm.Error`/`module.WrapError` for script-visible failures;
  reserve Go errors for host/VM boundary failures.

### 1.9 Testing strategy

- **Unit tests:** table-driven, in the package under test.
- **Script tests:** compile and run `.rumo` snippets through the real VM; assert
  globals, output, or typed errors.
- **Bytecode tests:** marshal → unmarshal → run equivalence; crafted/truncated
  payloads; deterministic bytes; verifier negative cases.
- **Security tests:** one table per capability: `allow`/`deny` for every
  privileged function, including file-handle methods and direct builtin calls.
- **Concurrency tests:** `-race`; abort/cancel tests with timeouts; routine
  limits; shared-global isolation.
- **Wasm tests:** compile/vet `./cmd`, and where possible run headless smoke
  tests (P2-06).
- **Golden tests:** docs and generated stdlib freshness, deterministic
  bytecode.

### 1.10 Documentation and generated artifacts

- `doc/*.md` is user-facing; update it whenever API or behavior changes.
- `doc/std-*.md` and `stdlib.go` are generated by `go run ./std`/`make stdlib`.
- Keep `README.md`, `doc/index.md`, `doc/builtins.md`, `doc/interop.md`,
  `doc/embed.md`, `doc/objects.md`, and `doc/cli.md` in sync.
- Update `AGENTS.md` when conventions or build/test commands change.

---

## 2. Coverage legend

- **Type:** `[cleanup]`, `[bug]`, `[feature]`, `[hardening]`, `[perf]`,
  `[docs]`, `[test]`, `[build]`, `[security]`.
- **Priority:** P0 (critical), P1 (high), P2 (medium), P3 (low).
- **Files:** primary files/functions, not an exhaustive call graph.
- **Dependencies:** other IDs that should land first.
- **Acceptance:** observable, testable completion criteria.

The item sections below follow the original backlog numbering and wording.

---

## 3. Pre-release cleanup (V1–V6)

### V1 — Collapse bytecode `FormatVersion` to `v1`
- **Type/priority:** `[cleanup]` / release blocker.
- **Files:** `script.go` (`FormatVersion` block), `info.go` (version wording),
  `vm/bytecode.go` (`Unmarshal`), `script_test.go`, docs mentioning versions.
- **Problem:** the code carries two long version-history blocks and a
  `FormatVersion = 7` even though rumo is pre-release. There are no migration
  paths, so the history is dead weight and invites accidental compatibility
  work.
- **Implementation steps:**
  1. Replace the entire `FormatVersion` comment block with one line:
     `// FormatVersion is the current bytecode format version; bump on incompatible format change.`
  2. Set `const FormatVersion uint16 = 1`.
  3. Audit `Program.UnmarshalWithModules` and `Bytecode.Unmarshal` for any
     version `switch`/legacy branch. There should only be an equality check
     against `FormatVersion`. Remove any “version 6+ embed table” heuristic
     comment/behavior; the embed table becomes mandatory in the v1 body.
  4. Update `info.go` comments/messages so they refer to “the format version”
     rather than a range of supported versions.
  5. Update tests:
     - `TestBytecodeIntegrity` currently downgrades the header to version `1`
       to test rejection. After this change version `1` is valid; use `0` or
       `FormatVersion+1` for the rejection case and rename the test/comments.
     - Any golden/compiled fixtures are regenerated (see P1-14 and P0-11).
  6. Delete version-history references from docs (`doc/cli.md`, `doc/interop.md`,
     `README.md` if present).
- **Tests:** `go test ./...`; add a test that a version-mismatched Program is
  rejected and a current version is accepted; `rumo info` reports version `1`.
- **Acceptance:** `FormatVersion == 1`; no version history blocks; no
  version-migration branches; all tests use the new constant rather than a
  hard-coded old value.

### V2 — Remove vestigial native-FFI `Ptr` plumbing
- **Type/priority:** `[cleanup]` / high.
- **Files:** `vm/numeric.go` (`Ptr`), `vm/vvm.go` (`ToPtr`, unsafe
  conversions), `vm/types.go` (`valueTypeConverter`, `isOfType`, `zeroForType`),
  `vm/builtins.go` / `vm/builtins_new.go` (`ptr`, `is_ptr`), `vm/encoding.go`
  (`_ptr` tag/panics), `vm/vm_test.go` (`TestPtr`), docs (`doc/types.md`,
  `doc/builtins.md`, generated `doc/std-*.md` if needed).
- **Problem:** `Ptr` exists only to support the removed FFI. It stores an
  `unsafe.Pointer` reachable from scripts, cannot be serialized, and creates
  special cases throughout conversion/type/encoding code. Any program holding a
  `Ptr` fails to marshal (panic), and the type is otherwise useless.
- **Implementation steps:**
  1. Remove the `Ptr` struct and all methods from `vm/numeric.go`; remove the
     `_ptr` object tag, `_typeMap` entry, `TypeOfObject` case, and all
     `SizeOfObject`/`Marshal`/`Unmarshal` cases. `_int32`/other tag numbers may
     stay as they are; the removed `_ptr` value must not be reused silently.
     Do **not** remove `OpGetFreePtr`/`OpGetLocalPtr`: those are closure
     free/local pointer opcodes operating on `*ObjectPtr` cells, not the
     script-visible `Ptr` type.
  2. Remove `ToPtr` from `vm/vvm.go` and the `*Ptr`, `uintptr`, and
     `unsafe.Pointer` cases from `ToObject`/`FromInterface` conversion helpers
     that only feed `Ptr`. Remove the `unsafe` import if no other use remains.
  3. Remove `"ptr"` from `valueTypeConverter`, `isOfType`, and `zeroForType`;
     remove `builtinPtr` and `builtinIsPtr` registrations and implementations.
  4. Remove `TestPtr`; replace it with a test that `ptr(...)` and `is_ptr(...)`
     are unresolved names, and that a script cannot construct an opaque pointer.
  5. Remove `ptr`/`is_ptr` from `doc/types.md`, `doc/builtins.md`, and any syntax
     highlighting/completion lists. Update `AGENTS.md` if it mentions pointers
     as a host escape hatch.
  6. If a host still needs opaque handles, stop and design a documented
     `Handle` token type with no raw address exposure. Do not keep
     `unsafe.Pointer` reachable from scripts as a compatibility shim.
- **Tests:** full suite plus a compile/run test for `ptr` being unknown; a
  bytecode round-trip test proving no `_ptr` tag is accepted; `go vet` no longer
  sees the `uintptr`/`unsafe.Pointer` conversion in `vvm.go`.
- **Acceptance:** no `Ptr` identifier in production code/docs except historical
  notes; no `unsafe` import in `vm/vvm.go` unless another justified use exists;
  every string/bytes/object round-trip still works.

### V3 — Drop the no-op `readline` build tag
- **Type/priority:** `[cleanup]` / low.
- **Files:** `Makefile` release target.
- **Problem:** every release platform passes `-tags=readline`, but no Go file
  has a `readline` build tag; the dependency was removed in `b03689d`.
- **Implementation steps:**
  1. Remove `readline` from every `$(call build,...)` argument in
     `make release`, preserving the empty tag slot:
     `$(call build,linux,386,-s -w,,rumo_linux_386)`.
  2. Search for any remaining `readline` tag/documentation and delete it.
  3. Keep the REPL’s `ReadlineFactory` API; that is a runtime abstraction, not a
     build tag.
- **Tests:** `make -n release` shows no `readline` tag; cross-build one target
  and run the REPL smoke test.
- **Acceptance:** `grep -R 'readline' Makefile` is empty (except prose about the
  REPL factory if any); all release targets build with no tags.

### V4 — Replace deprecated `golint`
- **Type/priority:** `[build]` / medium.
- **Files:** `Makefile` (`install/test`, `lint`), CI (`P2-09`).
- **Problem:** `golang.org/x/lint/golint` is deprecated/frozen; `make lint` is
  never run by CI.
- **Implementation steps:**
  1. Remove the `golint` install line from `install/test`.
  2. Rewrite `lint` to run `go vet ./...`; optionally run `staticcheck ./...`
     only when the binary is present, with a clear skip message.
  3. Fix or explicitly annotate the existing `vm/vvm.go` unsafe.Pointer vet
     finding; V2 should remove it. If another finding remains, fix it rather
     than suppressing globally.
  4. Wire `make lint` into the test workflow (P2-09).
- **Tests:** `make lint` exits 0; CI runs it.
- **Acceptance:** no `golint` install/reference; lint uses maintained tooling.

### V5 — Deterministic version reporting
- **Type/priority:** `[build]` / medium.
- **Files:** `rumo.go` (`version`, `commit`, `Version`, `Commit`), `Makefile`
  (`build` macro and `js` target), `cmd/main.go`, `cmd/main_js.go`,
  `cmd/main_test.go`, release docs.
- **Problem:** `Version()`/`Commit()` depend on `-X` ldflags that are omitted on
  a dirty worktree; artifacts are not reproducible and report `"unknown"`.
- **Implementation steps (chosen design):**
  1. Add a root `VERSION` file (e.g. `0.0.0-dev`) and a small `version.go`:
     embed it with `//go:embed VERSION`, trim whitespace in `Version()`.
  2. Keep `Commit()` but derive it from `runtime/debug.ReadBuildInfo()`’s
     `vcs.revision` setting; return `"unknown"` only when the build has no VCS
     metadata. Do not use `-X` for either value.
  3. Remove `-X github.com/malivvan/rumo.version=...` and `.commit=...` from
     every Makefile build path, including `js`.
  4. Update release documentation to say “bump `VERSION` before tagging”.
  5. Keep the CLI `version` output format stable (`rumo.Version()+"\n"`); update
     JS bindings to return the same values.
- **Tests:** `TestRunVersionUsesPackageVersion` still passes; add a test that
  `Version()` is non-empty and equal to the embedded value; `go build` with no
  ldflags reports the embedded version.
- **Acceptance:** no version/commit `-X` flags in the repo; a clean build and a
  dirty build report the same version; `Commit()` is non-empty when VCS metadata
  exists.

### V6 — Review numeric/type aliases
- **Type/priority:** `[cleanup]` / low.
- **Files:** `vm/numeric.go` (`Double`, `Int64`, `Rune`), `vm/objects.go`
  (`Float`), tests/docs.
- **Problem:** compatibility aliases accumulated around removed/renamed types;
  unused aliases make the public API look larger and confuse type switches.
- **Implementation steps:**
  1. Remove `Double`, `Int64`, and `Rune` aliases if `grep` confirms no
     production/test/doc use. Keep `Float` only if tests or documented host API
     use it; otherwise replace with `Float64` and remove it too.
  2. Update the builtin conversion names (`double`, `rune`) only if the language
     surface is being changed; these are value constructors, not Go aliases.
  3. Add a short “type names” table to `doc/types.md` listing canonical names
     and aliases that remain.
- **Tests:** `go test ./...`; compile-time absence of removed aliases is
  verified by the build.
- **Acceptance:** every remaining alias has at least one production/test/doc
  user; no stale alias comments.

---

## 4. P0 — Critical fixes

### P0-01 — Complete `std/os` permission enforcement
- **Type/priority:** `[bug][security]` / P0.
- **Files:** `std/os/os.go` (module registration and wrappers), `vm/vvm.go`
  (`Permissions`), new `std/os/os_permissions_test.go`, `doc/interop.md`.
- **Problem:** many privileged functions are registered directly with the Go
  `os` package or use wrappers without a `permsFromCtx` check. With deny-all
  permissions a script can still mutate the filesystem and read metadata.
- **Required capability mapping:**

  | Functions | Capability |
  |---|---|
  | `chmod`, `chown`, `lchown`, `link`, `rename`, `symlink`, `mkdir`, `mkdir_all`, `remove`, `remove_all`, `truncate` | `AllowFileWrite` |
  | `stat` | `AllowFileStat` (new; see P0-02) |
  | `readlink` | `AllowFileRead` |
  | `read_file`, `open` (read) | `AllowFileRead` |
  | `create`, `open_file` write modes | `AllowFileWrite` |

- **Implementation steps:**
  1. Add `AllowFileStat` to `vm.Permissions` (as part of the permission model
     in §1.1), extend `UnrestrictedPermissions`, and add `WithDenyFileStat`.
  2. In `std/os/os.go`, replace direct registrations:
     - `os.Chmod`, `os.Chown`, `os.Lchown`, `os.Link`, `os.Rename`,
       `os.Symlink`, `os.Mkdir`, `os.MkdirAll`, `os.Remove`, `os.RemoveAll`,
       `os.Truncate`, `os.Readlink`, `os.Stat` with ctx-aware functions that:
       validate arity/types first, check the required capability via
       `vm.PermissionsFromContext(ctx)`, then perform the syscall and wrap
       errors with `module.WrapError`.
  3. For `stat`, return `vm.ErrNotPermitted` before calling `os.Stat`; do not
     leak metadata in error strings.
  4. Ensure denied calls are side-effect free (check permission before any
     filesystem operation).
  5. Add script-level tests that run with zero permissions and assert
     `ErrNotPermitted` for every row in the table; then grant only the required
     capability and assert success on a temp directory.
  6. Add a regression test that attempts the operations with `AllowFileRead`
     only and verifies no file/directory is created/renamed/removed.
  7. Update `doc/interop.md` with the capability matrix and note that
     `stat`/metadata are denied by default.
- **Tests:** table-driven `TestOSPermissions` (allow/deny per function), race
  clean; tests must not leave temp files behind.
- **Acceptance:** every listed function is gated; no privileged `os.*` call is
  registered directly without a permission check; deny-all cannot mutate the
  filesystem or read metadata.

### P0-02 — Gate environment *reads*
- **Type/priority:** `[bug][security]` / P0.
- **Files:** `vm/vvm.go`, `std/os/os.go` (`environ`, `getenv`, `lookup_env`,
  `expand_env`), `std/sys/sys.go` (same functions), permission tests.
- **Problem:** `Permissions` has no env-read capability; any script can read the
  full host environment, which commonly contains secrets, regardless of
  `AllowEnvWrite`.
- **Implementation steps:**
  1. Add `AllowEnvRead bool` to `vm.Permissions`; add it to
     `UnrestrictedPermissions` and add `WithDenyEnvRead`.
  2. Use the shared `vm.PermissionsFromContext` helper (P0-05) in both modules.
  3. Gate before reading: `environ`, `getenv`, `lookup_env`, `expand_env`.
     `expand_env` must be denied before expansion even if the template is
     constant.
  4. Keep `AllowEnvWrite` for `setenv`/`unsetenv`/`clearenv`; write permission
     does not imply read permission.
  5. Tests: set a known env var in the test process, run a script with deny-all
     and assert `ErrNotPermitted`; grant `AllowEnvRead` and assert the value;
     grant only `AllowEnvWrite` and assert reads still fail.
  6. Update docs: list env read/write as separate capabilities.
- **Tests:** `TestEnvReadPermissions` in `std/os` and `std/sys`; script-level
  integration; no host environment leaked in errors.
- **Acceptance:** deny-all blocks all four read functions in both modules;
  `AllowEnvRead` alone allows them; `AllowEnvWrite` alone does not.

### P0-03 — Fix `file.chdir` / `file.chmod` bypasses
- **Type/priority:** `[bug][security]` / P0.
- **Files:** `std/os/os.go` (`makeOSFile`), `std/os/os_permissions_test.go`.
- **Problem:** a read-only file handle obtained with `AllowFileRead` exposes
  `file.Chdir` and `file.chmod` without checks; it can change the process CWD or
  change file permissions despite `AllowChdir`/`AllowFileWrite` being denied.
- **Implementation steps:**
  1. Replace `module.Func(file.Chdir)` with a ctx-aware closure that checks
     `AllowChdir`.
  2. Replace the existing custom `file.chmod` closure with a check for
     `AllowFileWrite` before `file.Chmod`.
  3. Audit every other method in `makeOSFile` and `makeOSExecCommand` for
     capabilities: `file.close`, `file.name`, `file.read`, `file.write`,
     `file.sync`, `file.stat`, `file.seek` should align with read/write/stat
     capabilities; at minimum fix the two named bypasses and document the
     remaining matrix.
  4. Add tests: open a file with `AllowFileRead` only, then call `file.chdir`
     and `file.chmod` in a script; both must return `ErrNotPermitted`. Grant
     `AllowChdir`/`AllowFileWrite` independently and assert success.
- **Tests:** script-level permission matrix; temp dir cleanup.
- **Acceptance:** file handles inherit the same capability gates as top-level
  functions; no handle method bypasses a denied capability.

### P0-04 — Fix `open_file` / `os.create` read/write flag handling
- **Type/priority:** `[bug][security]` / P0.
- **Files:** `std/os/os.go` (`osCreate`, `osOpenFile`), permission tests.
- **Problem:** the current logic checks only whether any write flag is present.
  With `AllowFileWrite=true, AllowFileRead=false`, `O_RDWR` (or
  `O_RDWR|O_CREATE`) yields a readable handle. `os.create` opens `O_RDWR`, so it
  also requires a read capability it should not need.
- **Implementation steps:**
  1. Compute effective capabilities from flags:
     - `readable := flags&os.O_WRONLY == 0` (O_RDONLY is 0; O_RDWR includes
       read),
     - `writable := flags&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0`
       (or use `O_WRONLY|O_RDWR` as the intent bits; document the exact rule).
  2. Require `AllowFileRead` when `readable`, and `AllowFileWrite` when
     `writable`. Deny with `vm.ErrNotPermitted` before opening.
  3. Change `osCreate` to open `os.O_WRONLY|os.O_CREATE|os.O_TRUNC`
     (`0666`/existing perm) and require only `AllowFileWrite`.
  4. Add tests for flag combinations:
     - `O_RDONLY` + only write → denied,
     - `O_WRONLY` + only read → denied,
     - `O_RDWR` + only read → denied,
     - `O_RDWR` + only write → denied,
     - `O_RDWR` + both → allowed,
     - `O_RDWR|O_CREATE` + both → allowed,
     - `create` + only read → denied,
     - `create` + write → allowed.
  5. Ensure the returned handle’s methods are gated consistently (P0-03).
- **Tests:** `TestOpenFileFlagPermissions`; use `t.TempDir`; check no file is
  created on denied paths.
- **Acceptance:** read/write intent maps to the correct separate capabilities;
  `create` is write-only by intent; no flag combination grants an unintended
  capability.

### P0-05 — Make direct builtin calls sandbox-safe
- **Type/priority:** `[bug][security]` / P0.
- **Files:** `vm/vvm.go` (`PermissionsFromContext`, `ConfigFromContext`),
  `std/os/os.go`, `std/sys/sys.go`, `vm/require/require.go`, test helpers.
- **Problem:** `permsFromCtx` returns `UnrestrictedPermissions()` when no VM is
  in the context. `vm/require` calls every builtin with
  `context.Background()`, so direct calls silently bypass deny-by-default.
- **Implementation steps:**
  1. Add `func PermissionsFromContext(ctx context.Context) Permissions` in
     `vm`; return the zero value when no VM is present. Replace both
     `permsFromCtx` implementations with this helper.
  2. Add `func ContextWithPermissions(ctx context.Context, p Permissions) context.Context`
     (or a documented equivalent) that installs a minimal VM/config for direct
     builtin invocation. Prefer also exposing `(*VM).Context()`.
  3. Update `vm/require`:
     - add `CallWithContext(ctx, ...)` / `CallWithPermissions(perms, ...)`;
     - keep the default `Call` using a deny-all context so tests cannot
       accidentally gain privileges;
     - update privileged stdlib tests to pass explicit permissions.
  4. Audit every `context.Background()` call in builtin tests/helpers. Any
     direct call to a privileged function must either provide a VM context with
     the needed capability or assert denial.
  5. Add a test that calls `os.read_file`/`sys.getenv` directly with a bare
     `context.Background()` and gets `ErrNotPermitted`.
  6. Document that builtins are only safe to call through a VM context; hosts
     that call builtins directly must opt in.
- **Tests:** direct-call denial tests for at least one function per capability;
  `vm/require` tests updated.
- **Acceptance:** no `UnrestrictedPermissions()` fallback exists in std
  modules; a missing VM context always means deny; privileged tests explicitly
  grant capabilities.

### P0-06 — js/wasm runtime must be deny-by-default
- **Type/priority:** `[bug][security]` / P0.
- **Files:** `cmd/main_js.go` (`runSource`, `runCompiled`, `compileSource`),
  `cmd/main_js_test.go` if feasible, JS API docs.
- **Problem:** `runSource` and `compileSource` call
  `SetPermissions(vm.UnrestrictedPermissions())`, while `runCompiled` uses the
  default deny-all. Browser-supplied source can use privileged `std/os`/`sys`.
- **Implementation steps:**
  1. Remove both `SetPermissions(vm.UnrestrictedPermissions())` calls.
  2. Keep the default zero `Permissions` for source and compiled paths.
  3. Add `opts.permissions` (object of capability booleans) to the JS API and
     map it to `vm.Permissions`; add `opts.maxAllocs`, `opts.maxStringLen`,
     `opts.maxBytesLen`, `opts.maxRoutines` (P2-21). Defaults remain
     deny/default limits.
  4. Make `runCompiled` and `runSource` apply the same options and argv
     convention (also P2-16). `runCompiled` must not trust permissions embedded
     in the blob (P1-30): use host/default deny unless `opts.permissions`
     explicitly grants capabilities.
  5. Add a wasm-build test/check that greps/reflects no unrestricted call; if a
     headless browser test exists, run a source script that attempts
     `os.read_file` and assert an error.
- **Tests:** `GOOS=js GOARCH=wasm go build ./...`; `GOOS=js GOARCH=wasm go vet
  ./cmd`; unit test of option mapping; e2e browser smoke if available.
- **Acceptance:** no unrestricted permission defaults in the JS runtime; source
  and compiled execution share the same sandbox defaults.

### P0-07 — Fix recursive local closure `start` crash
- **Type/priority:** `[bug]` / P0.
- **Files:** `vm/routinevm.go` (`isolateClosureFreeRec`), new regression test in
  `vm/routinevm_test.go` or a subprocess test.
- **Problem:** `isolateClosureFreeRec` registers a new cell in `seen` after
  recursing. A self-referential captured closure causes unbounded recursion and
  a fatal stack overflow that kills the host process.
- **Implementation steps:**
  1. For each canonical free cell, allocate the replacement `*ObjectPtr` and
     store it in `seen` *before* recursing into an inner `*CompiledFunction`.
     Initialise its `Value` to `UndefinedValue` (or a safe placeholder) so a
     cycle that reads it during recursion does not nil-deref.
  2. Recurse, then assign the copied/recursed value into the placeholder. Ensure
     aliases (`spawnAlias`) still point at the same replacement cell.
  3. Add a separate `map[*CompiledFunction]bool` visited set if the placeholder
     approach cannot preserve aliasing for mutually recursive closures.
  4. Add a regression test that compiles a script with a self-recursive local
     closure and calls `start` on it. Because a pre-fix stack overflow is
     unrecoverable, run the reproduction in a subprocess with a timeout and
     assert exit status 0 and expected output; alternatively add a direct test
     once the fix is in place.
  5. Add a race test with two `start` calls sharing the closure to verify
     isolation.
- **Tests:** subprocess regression test; direct closure-isolation tests existing
  in `routinevm_test.go` must still pass under `-race`.
- **Acceptance:** no fatal stack overflow; captured values remain isolated
  between parent/sibling routines; cycles terminate and preserve identity.

### P0-08 — `chan(-1)` must error, not panic
- **Type/priority:** `[bug]` / P0.
- **Files:** `vm/routinevm.go` (`builtinChan`), `vm/chan.go`
  (`NewLocalChan`), tests.
- **Problem:** `builtinChan` validates type but not sign; a negative size reaches
  `make(chan Object, -1)` and panics.
- **Implementation steps:**
  1. In `builtinChan`, reject `size < 0` with `ErrInvalidArgumentType`
     (`Name: "first"`, `Expected: "non-negative int"` or a dedicated
     `ErrInvalidChanSize`).
  2. Defensively validate in `NewLocalChan`: either clamp to 0 with a documented
     note or add `NewLocalChanChecked(buf int) (*Chan, error)` and make the
     existing constructor panic with a typed error on negative input. Choose
     one and document it; do not leave a raw `make` panic.
  3. Consider a safe upper bound for the buffer size (e.g. based on
     `MaxAllocs`/a new `MaxChanBuffer`) so `chan(1<<40)` cannot OOM; return a
     typed limit error.
  4. Add tests: `chan(-1)` returns an error; `chan(0)` works; a direct
     `NewLocalChan(-1)` does not panic (error/clamp as documented); a huge
     buffer is rejected.
- **Tests:** script-level `expectError`; direct unit test; race clean.
- **Acceptance:** no panic for any integer input; negative sizes produce a
  script-visible error; buffer allocation is bounded.

### P0-09 — Prevent send-on-closed panic in `select`
- **Type/priority:** `[bug]` / P0.
- **Files:** `vm/select.go` (`builtinSelect`), `vm/routinevm.go`
  (`objchan.send`/`closeChan`), tests.
- **Problem:** `reflect.Select` panics with “send on closed channel” even when a
  default arm exists; the select path has no recover and only a TOCTOU check.
- **Implementation steps:**
  1. Before building/executing the select, inspect each send case’s
     `LocalChanCore`/`objchan`: if `atomic.LoadInt64(&oc.done) == 1`, return
     `ErrSendOnClosedChannel` (or consistently skip? Go panics; the VM should
     return an error).
  2. Wrap `reflect.Select` in a `defer recover` that converts a send-on-closed
     panic into `ErrSendOnClosedChannel`; convert other reflection panics into a
     typed VM error (never let them escape).
  3. Make close/select registration as race-free as practical: keep the atomic
     pre-check, and document that the recover is the authoritative guard for
     the close-after-check window. If a mutex is added, do not hold it across a
     blocking `reflect.Select`.
  4. Add tests:
     - `select { case c.send(1): }` on a closed channel returns the error;
     - with a `default` arm, the same returns the error (not a panic);
     - concurrent `close` + `select` under `-race`;
     - `objchan.send` still returns a clean error on closed.
- **Tests:** `TestSelectSendOnClosedDoesNotPanic`,
  `TestSelectCloseRace`; run with `-race`.
- **Acceptance:** no reflect panic can escape to the host; all send/select paths
  return typed errors on closed channels.

### P0-10 — Add full bytecode verification
- **Type/priority:** `[hardening][security]` / P0.
- **Files:** `vm/verify.go` (new), `vm/vm.go`, `vm/bytecode.go`,
  `vm/instructions.go`, `vm/parser/opcodes.go`, new tests/fuzz corpus.
- **Problem:** dispatch validates only opcode value and instruction width.
  Operands and stack effects are unchecked, so crafted bytecode panics the host
  at `OpConstant`, `OpGetBuiltin`, globals/locals, `OpMap`, iterator ops,
  `OpPop`, and `OpReturn`.
- **Implementation steps:**
  1. Implement the verifier described in §1.2:
     - structural pass over every `CompiledFunction`,
     - instruction-boundary set and jump-target validation,
     - operand/index range checks,
     - stack-depth dataflow with opcode effects,
     - function metadata validation.
  2. Add safe runtime checks in the dispatch loop for dynamic cases that cannot
     be proven statically:
     - constant/builtin/global/local/free indices,
     - `OpPop`/`OpReturn` stack underflow,
     - `OpMap` key type assertion,
     - iterator type assertions.
     Return `ErrInvalidBytecode` (new sentinel) with the function/offset.
  3. Call `VerifyBytecode` from `Bytecode.Unmarshal` (structural, default
     limits) and `VM.RunCompiled`/`Program.UnmarshalWithModules` (actual globals
     and config).
  4. Add negative tests for every panic site listed in the source backlog, and a fuzz
     test `FuzzBytecodeUnmarshal` that asserts no panic for arbitrary bytes.
  5. Add a test that compiles every `vm/testdata/**/*.rumo` fixture and runs the
     verifier, so valid compiler output is never rejected.
- **Tests:** table of crafted functions/instructions; fuzz; full suite.
- **Acceptance:** verifier rejects out-of-range constants/globals/builtins/
  locals/frees, bad jump targets, stack underflow/overflow, and malformed
  metadata with a typed error; no crafted payload panics the host.

### P0-11 — Add a bytecode magic + version header
- **Type/priority:** `[hardening]` / P0.
- **Files:** `vm/bytecode.go`, `vm/instructions.go` or new `vm/bytecode_header.go`,
  `script.go`, tests.
- **Problem:** `Bytecode.Marshal` writes no format identifier; `Unmarshal`
  assumes the layout and discovers the embed table heuristically. Crafted or
  future payloads are silently misparsed.
- **Implementation steps:**
  1. Define `const BytecodeMagic = "BYTC"` and a `vm.BytecodeVersion` constant
     (the `vm` package cannot import the root package). Make
     `rumo.FormatVersion = vm.BytecodeVersion` so there is one source of truth,
     and use it in both the `Program` and `Bytecode` headers.
  2. `Bytecode.Marshal` prepends `[4]magic [2]version`.
  3. `Bytecode.Unmarshal` validates length, magic, and version before decoding;
     return a clear `incompatible bytecode version` error.
  4. Make the embed table mandatory in the v1 body; remove trailing-byte
     heuristics.
  5. Update `Program.Marshal`/`Unmarshal` (the outer header remains), all tests
     that build raw bytecode blobs, and golden fixtures.
- **Tests:** magic/version mismatch; truncated header; round-trip; Program
  round-trip; verifier interplay.
- **Acceptance:** every serialized `Bytecode` starts with `BYTC` + version;
  mismatches are rejected before parsing; no heuristic embed detection.

### P0-12 — Harden decoded source/position metadata
- **Type/priority:** `[hardening]` / P0.
- **Files:** `vm/parser/source_file.go` (`SourceFileSet.file`,
  `SourceFileSet.Position`, `SourceFile.Position`), `vm/objects.go`
  (`CompiledFunction.SourcePos`), `vm/bytecode.go`, tests.
- **Problem:** `s.Files[len(s.Files)-1]` panics on an empty file list;
  `SourceFile.Position` panics on out-of-range positions; decoded `SourceMap`
  positions are attacker-controlled.
- **Implementation steps:**
  1. Guard `SourceFileSet.file` with `if len(s.Files) == 0 { return nil }`.
  2. Change `SourceFile.Position` to return a zero `SourceFilePos` (or a
     `(pos, ok)` variant) for invalid positions; update callers. Keep
     `SourceFileSet.Position` returning zero when no file matches.
  3. Validate or clamp `CompiledFunction.SourceMap` values in the verifier;
     `SourcePos` returns `parser.NoPos` when no valid entry is found.
  4. Audit every direct `.Position` call for assumptions; add tests for empty
     file sets, negative/huge positions, and a SourceMap with an out-of-range
     file index.
  5. Ensure error paths in `parser.UnmarshalFileSet` never dereference nil file
     entries (also relevant to P0-13).
- **Tests:** unit tests for empty/out-of-range metadata; crafted bytecode; no
  panic.
- **Acceptance:** malformed source metadata produces `NoPos`/an error, never a
  panic; valid metadata round-trips exactly.

### P0-13 — Fix weak length-bomb guards in unmarshalling
- **Type/priority:** `[hardening]` / P0.
- **Files:** `vm/bytecode.go` (`unmarshalBuiltinNameTable`,
  `unmarshalEmbedTable`), any decoder with `make([]T, count)`.
- **Problem:** the builtin table checks only `count > 256`, not remaining bytes;
  the embed table checks `count > len(data)-n`, but each entry needs at least
  two bytes, so the bound is too weak. A hostile count can force a large
  allocation before the first truncation error.
- **Implementation steps:**
  1. Bound counts against remaining bytes *before* allocating:
     - builtin table: `count >= 0 && count <= 256 && count <= (len(data)-n)/2`
       (index + at least a zero-length name prefix; use the real minimum entry
       size),
     - embed table: `count >= 0 && count <= (len(data)-n)/2` (name length + size
       varints),
     - any other decoded count: same pattern or `binco.AllocHint`.
  2. Use `binco` length validators (`bvalues.Config.LenValidator`) where a
     container decoder can accept one, rather than post-hoc checks.
  3. Audit `parser.UnmarshalFileSet`, `vm.UnmarshalObject` containers, and
     `Program.UnmarshalWithModules` for count-driven allocations.
  4. Add tests with 1–2 byte payloads claiming `1<<20`/`MaxInt` entries and
     measure allocations (similar to
     `TestUnmarshalSliceLengthBombDoesNotAllocate`).
- **Tests:** length-bomb tests for builtin/embed/file-set/program maps; no
  panic; bounded allocation.
- **Acceptance:** every decoded count is checked against the remaining input
  before allocation; hostile counts return `ErrTruncated`-style errors.

---

## 5. P1 — High-priority correctness and hardening

### P1-01 — Literal parsing must preserve values and report errors
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/parser/scanner.go` (`scanNumber`), `vm/parser/parser.go`
  (`parseOperand`, `parseCharLit`), `vm/parser/scanner_test.go`,
  `vm/parser/parser_test.go`, `vm/compiler_test.go`.
- **Problem:** the scanner accepts hex/octal literals, but the parser calls
  `strconv.ParseInt(lit, 10, 64)` and discards the error. `0xcafebabe` becomes
  `0`, `01234567` becomes decimal `1234567`, overflows become `0`. Float and
  string parse errors are also discarded.
- **Implementation steps:**
  1. Parse integers with the correct base: `strconv.ParseInt(lit, 0, 64)` for
     Go-style prefixes (`0x`, `0o`, `0b`, leading zero octal), or explicitly
     switch on the prefix. Preserve decimal behavior for plain numbers.
  2. On `err != nil`, report a parser error at the literal position with a
     precise message (`invalid integer literal`, `value out of range`) and
     return a literal node with a sentinel value only so parsing can continue;
     compilation must fail because the parser error list is non-empty.
  3. Parse floats with `strconv.ParseFloat` and report errors (including range
     errors) instead of ignoring them.
  4. Parse strings/chars with `strconv.Unquote`/existing char logic and report
     errors; do not silently produce an empty string or zero rune.
  5. Keep the scanner’s existing base/prefix validation; extend it only for
     P1-10’s new literal forms.
  6. Add tests that assert *values*, not just token kind/text:
     `0xcafebabe`, `0o755`, `0755`, max/min int64, overflow, `0x` with no
     digits, malformed float exponent, invalid escape, unterminated string.
- **Tests:** parser value tests; compile-error tests; fuzz the scanner/parser
  for panics.
- **Acceptance:** every accepted literal yields its mathematical value;
  malformed/overflowing literals fail compilation with a positioned error.

### P1-02 — Evaluate compound-assignment LHS operands once
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (`compileAssign`), new compiler temp-local helper,
  `vm/compiler_test.go`.
- **Problem:** for `a[f()] += 1`, the compiler emits the full LHS for the read
  and then compiles the selector expressions again for the write, so `f()` runs
  twice.
- **Implementation steps:**
  1. Add a compiler helper to allocate hidden locals (temporary slots) that
     increments the function’s `NumLocals` and emits `OpDefineLocal`/`OpGetLocal`
     with an internal name that cannot collide with user identifiers.
  2. Lower a compound assignment to:
     - evaluate the LHS base expression and each selector once, left-to-right,
       storing selectors (and the base if needed) in hidden locals;
     - read the current value using those locals;
     - compile the RHS once;
     - emit the binary operator;
     - write using the same stored base/selectors.
  3. Preserve Go-like evaluation order: LHS operands first, then RHS; for simple
     identifiers, no duplication is needed.
  4. Apply the helper to global/local/free selector paths and to nested
     selectors; ensure `OpSetSelGlobal`/`OpSetSelLocal`/`OpSetSelFree` receive
     the selectors from locals.
  5. Add tests with a counter function in a selector and in nested selectors,
     for arrays/maps, global/local variables, and side-effecting RHS.
- **Tests:** `TestCompoundAssignEvaluatesLHSOnce`; compile/runtime tests.
- **Acceptance:** every LHS operand expression is evaluated exactly once;
  results and side-effect order match the language’s documented semantics.

### P1-03 — Evaluate a switch tag once
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (`compileSwitchStmt`), `vm/compiler_test.go`.
- **Problem:** `node.Tag` is compiled inside the per-case loop, so
  `switch f() { case ... }` calls `f()` once per case expression.
- **Implementation steps:**
  1. If `node.Tag != nil`, compile it once before the case loop into a hidden
     local (use the P1-02 temp helper).
  2. For each comparison, push the stored tag from the local instead of
     recompiling `node.Tag`.
  3. Keep the no-tag (`switch { case cond: }`) path unchanged.
  4. Ensure `break`/`fallthrough`/defer interactions still use the same switch
     context.
  5. Add a test where the tag increments a counter; assert exactly one call and
     correct case selection with multiple cases.
- **Tests:** `TestSwitchTagEvaluatedOnce`; side-effect ordering.
- **Acceptance:** a switch tag expression is evaluated exactly once per switch
  execution, before any case expression.

### P1-04 — `select { case v = ch.recv(): }` must assign existing variables
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (`compileSelectStmt`, `parseSelectComm`),
  `vm/compiler_test.go`, `vm/select_test.go`.
- **Problem:** the compiler accepts `token.Assign` but unconditionally
  `Define`s each LHS identifier, shadowing an existing variable.
- **Implementation steps:**
  1. In the select-arm binding loop, branch on the original assignment token:
     - `:=`: define new symbols in the per-case scope (current behavior),
     - `=`: resolve each LHS in the enclosing scope; error if undefined; emit
       `OpSetGlobal`/`OpSetLocal`/`OpSetFree` instead of define,
     - `_`: discard as in P1-09.
  2. For two-value receive (`v, ok =`), apply the same rule to both identifiers.
  3. Ensure the hidden result-array value is loaded once and indexed for each
     LHS; no double evaluation.
  4. Add tests: existing global/local assigned; undefined `=` errors; `:=`
     creates a case-local binding; `_` ignored; mixed `v, ok`.
- **Tests:** `TestSelectAssignmentUsesAssign`; compile-error tests.
- **Acceptance:** `=` updates the existing variable; `:=` defines; no silent
  shadowing.

### P1-05 — Implement labeled `break`/`continue`
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/parser/parser.go` (`parseBranchStmt`), `vm/compiler.go`
  (branch/labeled-statement/loop/switch/select context), tests.
- **Problem:** the parser attaches a label, but the compiler ignores
  `node.Label`; `break outer` behaves like unlabeled `break`, and labeled
  `fallthrough` is silently accepted.
- **Implementation steps:**
  1. Extend loop/switch/select compile contexts with a label and parent link.
     Labeled statements (`for`, `switch`, `select`) pass their label into the
     context; unlabeled contexts have an empty label.
  2. `break label`: search enclosing contexts (loop, switch, select) for the
     matching label; jump to that context’s break target; reject unknown labels.
  3. `continue label`: search only loop contexts (not switch/select); jump to
     the loop’s continue target; reject labels that name switch/select or are
     unknown; reject `continue` with no enclosing loop.
  4. `fallthrough label`: reject with a clear error (Go forbids labeled
     fallthrough).
  5. Decide and document label scope (function-scoped is Go-compatible); align
     `goto` label lookup with it.
  6. Add tests: nested loops with `break outer`/`continue outer`; labels on
     switch/select; unknown label; label shadowing; `fallthrough label` error.
- **Tests:** `TestLabeledBreakContinue`; nested contexts; compile errors.
- **Acceptance:** labeled branches target the correct construct; invalid labels
  fail compilation.

### P1-06 — Allow `continue` inside `switch`/`select` within a loop
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (`compileSwitchStmt`, `compileSelectStmt`,
  `enterLoop`/`currentLoop`/`leaveLoop`), tests.
- **Problem:** switch/select push a pseudo-loop to support `break`, shadowing
  the real enclosing loop; `continue` is then rejected.
- **Implementation steps:**
  1. Separate “breakable constructs” from “continuable loops”:
     - keep a stack of break targets for loops, switches, and selects;
     - keep a loop stack (or a flag) for `continue` that skips switch/select
       pseudo-frames;
     - when compiling switch/select, register a break target but not a
       continue target.
  2. Update `break` to use the nearest breakable construct; update `continue` to
     use the nearest real loop.
  3. Ensure `for` still supports both; ensure `break` inside switch/select
     remains correct.
  4. Integrate with P1-05 labels.
  5. Add tests: `for { switch ... continue }`, `for { select ... continue }`,
     `break` inside switch/select, nested combinations.
- **Tests:** `TestContinueInsideSwitchInLoop`,
  `TestContinueInsideSelectInLoop`; compile/runtime.
- **Acceptance:** `continue` reaches the outer loop; `break` still exits the
  nearest switch/select/loop correctly.

### P1-07 — `goto` jump-over-declaration checks and local zeroing
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (goto/label/declaration tracking),
  `vm/vm.go` (local initialization on call), tests.
- **Problem:** `goto` can jump over a variable declaration, leaving a frame
  local with a stale value because new locals are not zero-initialized.
- **Implementation steps:**
  1. Track declaration events (identifier, scope, instruction offset) while
     compiling each function.
  2. When resolving a forward `goto` target, reject jumps that cross a
     declaration of a variable that is in scope at the target (Go rule);
     reject a label that is not in scope. Keep backward jumps legal.
  3. On a compiled call, after `v.sp = basePointer + NumLocals`, initialize the
     new local slots (excluding arguments) to `UndefinedValue` (or the language’s
     zero/undefined value). Ensure this happens for normal calls, routines, and
     `RunCompiled` entry frames.
  4. Add tests: forward `goto` over `x := 1` fails; backward goto works; a
     function local is undefined on entry; repeated calls do not leak prior
     values; closures capturing locals still work.
- **Tests:** compiler error tests; VM local initialization tests.
- **Acceptance:** illegal jumps are compile errors; every new local slot has a
  defined initial value; no stale-slot reads.

### P1-08 — Reject module top-level `return`/`defer`
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (`compileReturnStmt`, `compileDeferStmt`, module
  compilation context), tests.
- **Problem:** “inside a function” is inferred from
  `c.symbolTable.Parent(true) == nil`; module compilation forks a symbol table
  whose parent is non-nil, so top-level `return`/`defer` in an imported module
  is accepted, and the module `defer` never runs.
- **Implementation steps:**
  1. Add an explicit compiler scope flag (`inFunction bool` or a scope kind)
     set when compiling a function body/literal and cleared for module top
     level, instead of relying on symbol-table parentage.
  2. `return` and `defer` outside a function produce clear compile errors.
  3. Decide main-script behavior explicitly (same rule: top-level return/defer
     rejected unless the language documents otherwise); document it.
  4. Add tests for main scripts and imported modules, including a module with
     top-level `defer` and a module with top-level `return`.
- **Tests:** compile-error tests; module import test.
- **Acceptance:** no top-level `return`/`defer` compiles in module scope; no
  silently skipped defers.

### P1-09 — Treat `_` as a true discard everywhere
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (`compileAssign`, select binding, range),
  `vm/parser/parser.go` as needed, tests.
- **Problem:** `_` parses as a normal identifier and the compiler defines it, so
  `_ := 1` creates a referenceable variable; only `for-in` special-cases it.
- **Implementation steps:**
  1. Centralize an `isBlank(expr)` helper.
  2. In assignment/definition and select bindings, skip `_` LHS entries after
     evaluating the corresponding RHS (side effects must still happen), and do
     not define a symbol.
  3. In multiple assignment/tuple assignment (P1-10), allow repeated `_` and
     mixed real/blank LHS.
  4. Ensure reading `_` as an expression is an unresolved-reference error (or
     parser error), and that `_` never appears in the symbol table.
  5. Add tests: `_ := 1` has no binding; `a, _ := f()`; `_ = x` evaluates x;
     `_` in select/range; `_` cannot be read.
- **Tests:** compile/runtime tests.
- **Acceptance:** blank identifier never creates a variable; side effects of
  RHS are preserved.

### P1-10 — Missing idiomatic language features
- **Type/priority:** `[feature]` / P1.
- **Files:** `vm/parser/parser.go`, `vm/parser/scanner.go`,
  `vm/parser/type.go`, `vm/compiler.go`, `vm/compiler_type.go`,
  `vm/parser/ast.go`, `vm/vm.go`/opcodes as needed, tests.
- **Problem:** several common Go-flavoured constructs are parsed partially or
  rejected.
- **Implementation steps and sub-items:**
  - **P1-10.1 Tuple/multiple assignment** — remove the
    `"tuple assignment not allowed"` rejection. Use the temp-local helper to
    evaluate all RHS expressions once, left-to-right, then assign LHS
    left-to-right. Support `a, b = b, a`, `a, b := ...`, mixed `_`, and
    existing/new variables. For RHS arity mismatch or a single multi-value call
    (the language has no multi-return functions), produce a clear compile
    error. Reuse the same mechanism in select and range where applicable.
  - **P1-10.2 Trailing commas** — change `expectComma` so a comma immediately
    before the closing token is accepted (no error), for array, map, and call
    argument lists. Ensure single-line and multi-line forms both work; preserve
    newline-as-semicolon behavior. Add parser tests with `[1,2,]`, `{a:1,}`,
    `f(1,2,)`.
  - **P1-10.3 Full slice expressions** — extend `SliceExpr` with `Max Expr`
    and support `a[low:high:max]` in `parseIndexOrSlice`. Lower to the slice
    opcode/runtime with capacity semantics; validate `low <= high <= max`,
    non-negative indices, and bounds. Update `Array`, `String`, and `Bytes`
    slicing. Add tests including omitted low/high and max constraints.
  - **P1-10.4 Arbitrary map literal keys** — allow constant/string-valued
    expressions as keys, not just identifiers/string literals. Compile keys and
    values in source order and emit `OpMap`; require string keys at compile time
    when statically known, and return a runtime `ErrInvalidArgumentType` (not a
    panic) otherwise. Add tests for string expressions, identifiers, and
    duplicate keys.
  - **P1-10.5 Binary/hex-float/digit-separator literals** — extend
    `scanNumber` for `0b`/`0B`, `0o`/`0O`, hex floats (`0x1p2`), and `_`
    separators; parse with the correct base/`ParseFloat`; report malformed
    forms. Add value tests.
  - **P1-10.6 Selector-chain type names** — extend `typeExprName` and
    `compileType` to accept `*parser.SelectorExpr` (`pkg.Type`) for struct
    fields, params, results, and `type X pkg.Type`; store the canonical dotted
    name. Update runtime type matching (`isOfType`/`zeroForType`) to handle
    dotted names permissively or via the type registry. Add tests.
- **Tests:** one focused test file per sub-item; full compiler/VM suite.
- **Acceptance:** all six sub-features work in scripts and have regression
  tests; unsupported forms produce clear compile errors.

### P1-11 — Implement the promised compile-time type checking
- **Type/priority:** `[feature]` / P1.
- **Files:** `vm/compiler_type.go`, `vm/compiler.go`, `vm/symbol_table.go`,
  `vm/types.go`, `vm/parser/type.go`, new `vm/typecheck.go` if separation is
  cleaner, tests.
- **Problem:** `compileType` records field/param type names but assignments,
  binary expressions, and calls never validate them; `isOfType` is permissive
  for unknown names, so a typo (`intt`) accepts anything. The stated
  compile-time type checking is largely unimplemented.
- **Implementation steps:**
  1. Introduce the type descriptor from §1.7: kinds for `any`, `undefined`,
     numeric types, bool, char, string, bytes, error, array, map, struct,
     function, range, chan, and user-defined names. Include element/key/param/
     result descriptors.
  2. Add `Type` metadata to symbols (`Symbol.Type`, `Symbol.Declared`) and a
     builtin signature table (arity, parameter types, result type, varargs).
  3. Resolve type expressions: identifiers, selector chains, pointer `*T`,
     array `[]T`/`[N]T` if supported, maps, struct literals, typed function
     signatures. Unknown type names are compile errors (except `any`/
     `undefined`).
  4. Semantic checks:
     - `type` declarations: duplicate names, unknown underlying/field/param
       types, void misuse, varargs placement;
     - definitions/assignments: infer `:=`; check declared `:` types;
     - binary/unary operators: operand kinds and result types; reject
       `string + int` unless the language explicitly coerces;
     - calls: arity, varargs, parameter types, result usage;
     - indexing/slicing/selectors: array/map/struct/string/bytes rules;
     - `return`: match declared result;
     - `range`: key/value types.
  5. Keep `any`/`undefined` permissive and retain runtime coercion as a
     backstop for host values. `isOfType` should no longer return true for
     unknown names; return false or an error unless the name is registered.
  6. Stage rollout: add a `Compiler` option for warning-only mode, run the
     entire fixture corpus, fix false positives, then make definite mismatches
     errors. Document the type system in `doc/types.md`.
  7. Add table-driven tests for valid programs and each error category, plus a
     corpus test that compiles every `vm/testdata` script.
- **Tests:** `vm/typecheck_test.go`, compiler tests, fixture corpus.
- **Acceptance:** unknown type names and definite mismatches fail compilation
  with positioned errors; valid typed programs compile and run; `any` remains a
  documented escape hatch.

### P1-12 — `%x`/`%X` must respect `MaxStringLen`
- **Type/priority:** `[bug][security]` / P1.
- **Files:** `vm/formatter.go` (`fmtSbx`, `fmtbuf`), formatter tests.
- **Problem:** `fmtSbx` appends hex bytes directly to `f.buf.data`, bypassing
  the limited writer, so `format("%x", huge)` allocates unbounded output and
  ignores `ErrStringLimit`.
- **Implementation steps:**
  1. Route every hex write (prefix, separators, each two-digit byte, padding)
     through the `fmtbuf` methods that enforce `MaxStringLen`/the formatter’s
     limit.
  2. Precompute the final width and check it before writing when possible;
     still check incrementally to handle min-width/padding and `%#x`.
  3. Return the formatter’s limit error through the existing error propagation
     path; do not leave partial output.
  4. Add tests with a string/bytes just below and above `MaxStringLen` for
     `%x`, `%X`, `%#x`, `% x`, and with large width/precision.
- **Tests:** formatter limit tests; no huge allocation.
- **Acceptance:** `%x`/`%X` cannot exceed the configured string limit; limits
  are enforced before/while writing.

### P1-13 — `%#v`/`%+v` semantics and bad verbs on `Bytes`
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/formatter.go` (`printArg`, `fmtBytes`, verb dispatch),
  formatter tests.
- **Problem:** `printArg` handles `'v'` early via `arg.String()`, before the
  `sharpV`/`plusV` handling, so `%#v` prints raw text instead of Go-quoted
  syntax. `fmtBytes` has no `default` branch, so unsupported verbs print
  nothing.
- **Implementation steps:**
  1. Move the `'v'` special case after the flag-aware setup, or pass
     `sharp`/`plus` into the string/bytes formatting path.
  2. Implement `%#v` for strings (quoted Go syntax), bytes, arrays/maps, and
     structs consistently with the language’s value formatting; implement
     `%+v` where meaningful.
  3. Add a `default: p.badVerb(verb)` branch to `fmtBytes` (and audit other
     format functions for silent defaults).
  4. Add tests for `%v`, `%#v`, `%+v` on strings, bytes, arrays, maps, errors,
     and unsupported verbs.
- **Tests:** formatter golden tests.
- **Acceptance:** `%#v`/`%+v` behave as documented; unsupported verbs produce a
  bad-verb error/output, not silence.

### P1-14 — Deterministic bytecode marshalling
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/encoding.go` (`objectMapCodec`, `sourceMapCodec`),
  `script.go` (`programGlobalIndicesCodec`), `vm/bytecode.go`,
  deterministic tests.
- **Problem:** `bvalues.NewMapSerializer` iterates Go maps in random order, so
  map constants and source maps produce different bytes across runs.
- **Implementation steps:**
  1. Replace `NewMapSerializer` with `NewSortedMapSerializer` for all
     serialized maps listed above.
  2. Confirm sorting uses encoded key bytes and is stable for string/int keys.
  3. Add a determinism test that marshals the same `Bytecode`/`Program`
     repeatedly (`-count=20`) and compares bytes, and one that builds maps with
     different insertion orders.
  4. Update golden fixtures/generated bytecode in the same commit.
- **Tests:** `TestMarshalDeterministic`, insertion-order test, golden update.
- **Acceptance:** identical logical programs serialize to identical bytes
  across runs and map orders.

### P1-15 — `RemoveDuplicates` must account for `Frozen` and canonicalize nested maps
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/bytecode.go` (`RemoveDuplicates`, `mapContentHash`),
  `vm/encoding.go`, tests.
- **Problem:** `mapContentHash` includes only keys/values, not `Frozen`, so a
  frozen and mutable map with equal contents can be merged, changing mutation
  semantics. Nested maps are hashed with the unsorted serializer, so equal
  nested maps can hash differently.
- **Implementation steps:**
  1. Include `Frozen` (and any other semantic map metadata such as module name
     policy) in the hash.
  2. Use the deterministic sorted map serializer for nested values in the hash,
     or hash a canonical recursive representation with explicit type tags.
  3. Include array/bytes/tag discriminators as needed to avoid collisions
     between different object types with equal payloads.
  4. Add tests: frozen vs mutable same-content maps are not merged; nested maps
     with different insertion orders hash/merge consistently; module maps keep
     their existing separate handling.
- **Tests:** dedup tests; deterministic hash tests.
- **Acceptance:** dedup never changes mutability/semantics; equal nested
  structures hash identically across runs.

### P1-16 — Safe instruction construction and operand bounds
- **Type/priority:** `[bug][hardening]` / P1.
- **Files:** `vm/instructions.go`, `vm/parser/opcodes.go`,
  `vm/compiler.go` (`emit`, jump patching), `vm/bytecode.go`
  (`updateConstIndexes`, builtin discovery), tests.
- **Problem:** `MakeInstruction` indexes `operands[i]` without checking count
  and truncates operands to byte/uint16; functions with too many arguments or
  constants silently corrupt bytecode.
- **Implementation steps:**
  1. Add checked helpers in `parser`:
     - `OperandWidths(op) ([]int, bool)`,
     - `InstructionLength(op) (int, bool)`,
     - `ReadOperandsChecked(op, ins) ([]int, error)`.
  2. Add `vm.MakeInstructionChecked(op, operands...) ([]byte, error)` that:
     validates the opcode, operand count, and width ranges; returns a typed
     error for overflow/missing operands.
  3. Keep `MakeInstruction` as a test/internal convenience that panics with
     `ErrInvalidInstruction` only for programmer errors; compiler paths must
     use the checked variant and propagate errors.
  4. Update `emit`, `changeOperand`, `updateConstIndexes`, builtin/constant
     discovery, and `FormatInstructions` to use checked helpers and to avoid
     indexing `OpcodeOperands[op]` without a bounds check.
  5. Enforce compiler limits before emitting: max constants (`65535` for
     2-byte indices), max locals/free/builtin/global indices, max arguments for
     1-byte operands. Return a compile error, not corruption.
  6. Add tests: >255 args, >65535 constants, missing operands, invalid opcode,
     jump patching over a boundary; fuzz instruction iteration.
- **Tests:** `TestMakeInstructionChecked`, compiler limit tests, fuzz.
- **Acceptance:** no silent truncation; oversized programs fail compilation with
  a precise error; all instruction iteration is bounds-checked.

### P1-17 — Enforce embed/import path containment when `importBase` is empty
- **Type/priority:** `[bug][security]` / P1.
- **Files:** `vm/compiler.go` (`compileEmbed`, file import path resolution,
  `isPathWithinBase`), tests.
- **Problem:** containment is checked only when `c.importBase != ""`; a
  standalone `Compiler` with only `importDir` rejects absolute paths but allows
  `//embed ../../etc/passwd`.
- **Implementation steps:**
  1. Define one canonical import root: use `importBase` when set, otherwise
     make `importDir` absolute and use it as the containment root.
  2. Apply `isPathWithinBase` to both embed and file-import paths unconditionally
     (including relative paths after cleaning/`filepath.Abs`).
  3. Resolve symlinks where possible (`filepath.EvalSymlinks`) and re-check
     containment; document any platform limitation.
  4. Reject absolute paths and paths escaping the root before opening files.
  5. Add tests with a compiler configured only with `importDir`: `//embed
     ../../etc/passwd`, absolute path, symlink escape, valid sibling path.
- **Tests:** compiler path tests; Windows path handling where relevant.
- **Acceptance:** no embed/import can read outside the configured root,
  regardless of which compiler fields are set.

### P1-18 — `wait`/`waitTimeout`/`getRet` must observe caller context
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/routinevm.go` (`wait`, `waitTimeout`, `getRet`, `stop`),
  concurrency tests.
- **Problem:** `wait` has no context, `waitTimeout` ignores its context, and
  `getRet` calls `wait(-1)`. A VM blocked on a handle that is not a descendant
  never unblocks on abort or host cancellation.
- **Implementation steps:**
  1. Change `routineVM.wait` to `wait(ctx context.Context, seconds int64) (bool, error)`
     and select on `doneChan`, a timer (P1-19), and `ctx.Done()`.
  2. `waitTimeout` passes its `ctx`; return `ErrVMAborted` on cancellation.
  3. `getRet` passes its `ctx` and propagates the cancellation error.
  4. Audit all callers (`builtinStop`, routine result/wait map construction,
     `CallFunc`) for the new signature.
  5. Add a test that passes a routine handle through a channel to another VM,
     blocks in `wait`/`result`, cancels the caller context, and expects
     `ErrVMAborted` within a timeout.
- **Tests:** `TestWaitObservesContext`; race; no goroutine leaks.
- **Acceptance:** all waits unblock on context cancellation/abort; no
  indefinite block on non-descendant routines.

### P1-19 — Fix wait timers and duration overflow
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/routinevm.go` (`wait`, `waitTimeout`), tests.
- **Problem:** `time.After` leaks a timer until expiry; `time.Duration(seconds)
  * time.Second` overflows for large values; the 100-year sentinel itself can
  overflow.
- **Implementation steps:**
  1. Use `time.NewTimer` and `defer timer.Stop()` for finite timeouts.
  2. For “wait forever” (`seconds < 0`), do not create a timer; select only on
     `doneChan` and `ctx.Done()`.
  3. Validate/clamp finite seconds against
     `math.MaxInt64/int64(time.Second)`; reject or clamp values that overflow.
  4. Ensure the timer path does not leak on early completion/cancellation.
  5. Add tests for huge timeouts, negative timeouts, early completion, and
     cancellation; use `runtime.NumGoroutine`/timer behavior if practical.
- **Tests:** wait timeout tests; race.
- **Acceptance:** no timer leak; large timeouts do not overflow/panic; negative
  means “no timeout” consistently.

### P1-20 — `ShallowClone` must isolate mutable globals and configuration
- **Type/priority:** `[bug][race]` / P1.
- **Files:** `vm/vm.go` (`ShallowClone`), `vm/objects.go` (`Copy` methods),
  `vm/vm_test.go`, `vm/routinevm_test.go`.
- **Problem:** `ShallowClone` copies the globals slice shallowly; arrays, maps,
  bytes, and `ObjectPtr` cells are shared between parent and child. `In`, `Out`,
  `Args`, and `config` are shared by reference. A child routine can mutate
  parent state or race.
- **Implementation steps:**
  1. Add a cycle-safe `deepCopyObject` helper (or use `Object.Copy` with a
     visited map) for globals: arrays, maps, structs, errors, object pointers,
     bytes; scalars can be shared/immutable.
  2. Copy `Args` into a new slice; copy `*Config` into a new value; keep
     immutable `constants`/`fileSet` shared.
  3. Streams: wrap `Out` in a mutex-guarded writer (or document that streams
     must be thread-safe and still wrap by default). Decide whether `In` needs a
     mutex/reader wrapper; document.
  4. Share the module cache intentionally (P1-48) via a pointer, but not mutable
     globals.
  5. Ensure `ObjectPtr` free cells are isolated where required; distinguish
     closure cells from global variables.
  6. Add tests: child mutates array/map/bytes/global; parent unchanged; clone
     args/config independent; concurrent `start` with `-race`.
- **Tests:** `TestShallowCloneIsolation`, existing closure tests, race.
- **Acceptance:** parent and child never share mutable object state; config and
  arguments are independent; streams are safe or explicitly documented.

### P1-21 — `CallFunc` must isolate closure `Free` cells
- **Type/priority:** `[bug][race]` / P1.
- **Files:** `vm/callfunc.go`, `vm/routinevm.go` (`isolateClosureFree`),
  `vm/callfunc_test.go`, `vm/routinevm_test.go`.
- **Problem:** `CallFunc` clones the VM but runs the original
  `*CompiledFunction`; unlike `start`/`builtinStart`, it does not call
  `isolateClosureFree`. Concurrent `CallFunc` on a closure races on shared
  `*ObjectPtr` cells mutated by `OpSetFree`.
- **Implementation steps:**
  1. In `CallFunc`, when the target is a `*CompiledFunction` with free
     variables, call `isolateClosureFree(cfn)` before
     `clone.RunCompiled`.
  2. Avoid double-isolating when the caller already isolated; add a cheap
     marker/flag or accept the idempotent copy cost and document it.
  3. Ensure `NumLocals`, `NumParameters`, `VarArgs`, and `SourceMap` are
     preserved by the isolation copy.
  4. Add a test with two concurrent `CallFunc` invocations on the same closure
     that mutate a free counter; assert isolated results and run under `-race`.
- **Tests:** `TestCallFuncClosureIsolation`; race.
- **Acceptance:** concurrent `CallFunc` does not race on free-variable cells;
  behavior matches `start`.

### P1-22 — Prioritize abort over ready channel/select cases
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/routinevm.go` (`objchan.send`, `objchan.recv`),
  `vm/select.go` (`builtinSelect`), concurrency tests.
- **Problem:** Go selects randomly among ready cases, so after `Abort()` a
  ready send/recv/select case can still execute once before unwinding.
- **Implementation steps:**
  1. In `objchan.send`/`recv`, check `ctx.Err()` immediately before the select
     and immediately after a successful operation; if canceled, return
     `ErrVMAborted` (document the best-effort side-effect caveat for an
     operation that already happened).
  2. In `builtinSelect`, check `ctx.Err()` before `reflect.Select`; if chosen is
     a user case but the context is canceled, prefer `ErrVMAborted`. Include the
     context arm as today, but do not rely on random selection.
  3. Add a deterministic test using a pre-canceled context and a ready channel;
     assert `ErrVMAborted`. Add a race test for cancel during blocking.
  4. Document that abort is cooperative and that an in-flight send may have
     taken effect before cancellation is observed.
- **Tests:** `TestAbortPriorityChannel`, `TestAbortPrioritySelect`; race.
- **Acceptance:** canceled/aborted VMs cannot execute a user channel case after
  the abort is observed; behavior is documented.

### P1-23 — Bound `childCtl.errors`
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/vm.go` (`childCtl`, `addChild`, `result`, finish paths),
  tests.
- **Problem:** every child error is appended to a slice drained only when the
  parent finishes; a long-lived parent spawning failing routines accumulates
  unbounded memory.
- **Implementation steps:**
  1. Replace the unbounded slice with a bounded ring (default e.g. 64 entries)
     or a counter plus the first/last N errors.
  2. Preserve error visibility: `result()`/wait still returns the child’s
     error; the ring is for aggregate diagnostics.
  3. Optionally expose `ChildErrors()`/`ChildErrorCount()` in the VM API and
     clear on drain.
  4. Add a test that spawns many failing routines in a loop and asserts memory
     stays bounded (or at least the error slice length is capped).
- **Tests:** `TestChildErrorsBounded`; no lost individual result error.
- **Acceptance:** error storage has a fixed cap; individual routine errors are
  still reported through the handle.

### P1-24 — Add `MaxRoutines` limit
- **Type/priority:** `[feature][security]` / P1.
- **Files:** `vm/vvm.go` (`Config`), `vm/vm.go` (`addChild`, child completion),
  `script.go`/`rumo.go` if exposed, tests.
- **Problem:** `addChild` has no count limit; a script can spawn unbounded
  goroutines.
- **Implementation steps:**
  1. Add `MaxRoutines int` to `vm.Config` (default e.g. 1024; `-1` unlimited for
     trusted hosts); fill zero with the default in `eval`.
  2. Track active descendants on the parent (atomic counter or `len(vmMap)` under
     the existing mutex); reject in `addChild` with
     `ErrTooManyRoutines` when the limit would be exceeded.
  3. Decrement when a child completes/cancels, including abort paths.
  4. Ensure the limit is inherited by child VMs and preserved through
     `Program`/`Script` config if exposed.
  5. Add tests: spawn up to the limit, then one more fails; completed routines
     free slots; recursive `start` cannot exhaust the host; `-race`.
- **Tests:** `TestMaxRoutines`; bounded goroutine count.
- **Acceptance:** active routine count never exceeds the configured limit;
  errors are script-visible; slots are released reliably.

### P1-25 — Cache channel method objects
- **Type/priority:** `[perf]` / P1.
- **Files:** `vm/chan.go` (`Chan`, `IndexGet`, constructors),
  `vm/chan_test.go`.
- **Problem:** `Chan.IndexGet` allocates a new `BuiltinFunction` for
  `send`/`recv`/`close` on every access.
- **Implementation steps:**
  1. Add three cached `*BuiltinFunction` fields to `Chan` (or a small immutable
     method map).
  2. Initialize them once when the channel is created (local and remote
     constructors); `IndexGet` returns the cached object.
  3. Ensure the cached functions bind to the correct `Chan`/core and remain
     valid after `Copy` (channels are reference-typed).
  4. Add an identity/allocation test (`AllocsPerRun` or repeated `IndexGet`
     checks); run `-race`.
- **Tests:** `TestChanMethodCache`; benchmarks.
- **Acceptance:** repeated `c.send`/`c.recv`/`c.close` property reads allocate
  no new callable objects.

### P1-26 — Honor configured stack sizes
- **Type/priority:** `[bug][hardening]` / P1.
- **Files:** `vm/vm.go` (`RunCompiled`, `checkGrowStack`, initial stack),
  `vm/routinevm.go` (routine stacks), tests.
- **Problem:** `RunCompiled` allocates `initialStackSize` regardless of
  `config.StackSize`; `checkGrowStack` only rejects once `sp >= StackSize`, so a
  VM with a small `StackSize` starts with more slots and can push past the
  configured limit.
- **Implementation steps:**
  1. Allocate `min(initialStackSize, max(1, config.StackSize))` for the initial
     stack (and for routine/entry stacks).
  2. Define the limit precisely: `sp + added > config.StackSize` is a
     `ErrStackOverflow`; adjust `checkGrowStack` to use `>` and the configured
     limit, not the current length.
  3. Validate `StackSize` in `Config.eval` (e.g. at least 1; reject negative or
     zero with a sensible default).
  4. Audit `RunCompiled` argument setup: if `2+len(args) > StackSize`, return a
     clean error instead of writing past the stack.
  5. Add tests with `StackSize` 1/8/64, deep expressions, calls, varargs, and
     routines; assert `ErrStackOverflow` and no panic/corruption.
- **Tests:** `TestStackSizeHonored`; race.
- **Acceptance:** no VM ever uses more than `StackSize` slots; all stack pushes
  are checked; initial allocation respects the config.

### P1-27 — Complete `Program.Clone()`
- **Type/priority:** `[bug]` / P1.
- **Files:** `script.go` (`Program`, `Clone`, setters), tests.
- **Problem:** `Clone` copies globals deeply but drops `args`, `stdin`,
  `stdout`, `maxStringLen`, and (after P1-29) `maxBytesLen`; module state may
  also be lost.
- **Implementation steps:**
  1. Copy every `Program` field that affects execution:
     `globalIndices` (new map), `bytecode` (immutable/snapshot; see P1-28),
     `globals` (cycle-safe deep copy), `maxAllocs`, `maxStringLen`,
     `maxBytesLen`, `permissions`, `args` (copy), `stdin`, `stdout`, and any
     module map/registry state.
  2. Preserve `id` uniqueness via `programIDCounter`.
  3. Ensure the clone does not share mutable `globalIndices` maps or bytecode
     instructions.
  4. Add tests: mutate clone args/stdout/globals; original unchanged; both can
     run independently; clone preserves limits/permissions.
- **Tests:** `TestProgramCloneCompleteness`, concurrent clone/run.
- **Acceptance:** a clone behaves as an independent program with the same
  configuration; no field is silently dropped.

### P1-28 — Return an immutable bytecode snapshot from `Bytecode()`
- **Type/priority:** `[hardening]` / P1.
- **Files:** `script.go` (`Program.Bytecode`), `vm/bytecode.go` (clone helper),
  `info.go`/tests.
- **Problem:** `Program.Bytecode()` returns the live `*vm.Bytecode`; a caller
  can mutate constants/instructions of a running or marshaled program.
- **Implementation steps:**
  1. Add `func (b *Bytecode) Clone() *Bytecode` that deep-copies:
     - `FileSet` (files/lines/set links),
     - `MainFunction` instructions (and metadata),
     - `Constants` recursively (including compiled functions),
     - `Embeds`.
  2. Make `Program.Bytecode()` return `p.bytecode.Clone()` under the lock.
  3. Update internal callers that only inspect metadata (`info.go`) to use the
     snapshot; avoid extra copies in hot paths if needed by adding a private
     accessor.
  4. Add a test that mutates the returned bytecode and verifies the program’s
     constants/instructions/output are unchanged; marshal before/after.
- **Tests:** `TestBytecodeSnapshotIsolation`; performance smoke.
- **Acceptance:** external callers cannot mutate a live program through
  `Bytecode()`.

### P1-29 — Add `MaxBytesLen` to the public `Script`/`Program` API
- **Type/priority:** `[feature]` / P1.
- **Files:** `script.go` (fields, setters, `Compile`, `Run`, `RunContext`,
  `Clone`, marshal), `vm/vvm.go` (config already has the field), tests, docs.
- **Problem:** `MaxStringLen` is configurable, but `MaxBytesLen` is not exposed
  or propagated, so hosts cannot tune bytes limits per script.
- **Implementation steps:**
  1. Add `maxBytesLen` to `Script` and `Program`; add `SetMaxBytesLen(int)`.
  2. In `Script.Compile`/`Program.Run`/`RunContext`/`Clone`/`Marshal`/`Unmarshal`,
     pass the value into `vm.Config` and preserve it.
  3. Define `0` as “use default”, consistent with `maxStringLen`.
  4. Update docs/examples and any config summary output.
  5. Add tests: a script that builds bytes above a small limit fails with
     `ErrBytesLimit`; clone/marshal round-trip preserves the value; `0` uses the
     default.
- **Tests:** `TestMaxBytesLenAPIControl`.
- **Acceptance:** hosts can set bytes limits at script/program level; they take
  effect at runtime and survive clone/serialization.

### P1-30 — Serialize permissions, `maxStringLen`, and `maxBytesLen`
- **Type/priority:** `[bug]` / P1.
- **Files:** `script.go` (`Program.Marshal`, `UnmarshalWithModules`),
  `vm/vvm.go`/new codec, tests.
- **Problem:** `Program.Marshal` writes only globals/indices/`maxAllocs` plus
  bytecode; a round-trip silently loses `permissions` and `maxStringLen` (and
  the new `maxBytesLen`).
- **Implementation steps:**
  1. Add a stable `vm.PermissionsCodec` (bitmask with a fixed field order) or
     explicit marshal/unmarshal helpers. Include all capability bits, including
     `AllowEnvRead`/`AllowFileStat`.
  2. Define the v1 body order:
     `globalIndices`, `globals`, `maxAllocs`, `maxStringLen`, `maxBytesLen`,
     `permissions`, `bytecode`.
  3. `Program.UnmarshalWithModules` restores the limits but **does not apply
     embedded permissions by default** (see §1.4): keep the host/default
     deny-all posture. Add an explicit trusted-load option (e.g.
     `UnmarshalWithOptions{TrustEmbeddedPermissions: true}`) or require a
     post-load `SetPermissions` call. `Program.Marshal` may write the bits for
     inspection/trusted round-trips.
  4. Update `Program.Run*` to pass the effective permissions (host-controlled)
     and restored limits.
  5. Ensure `Stat`/`Info` remains compatible (it calls `UnmarshalWithModules`)
     and reports the embedded bits as metadata without enabling them.
  6. Add tests: set non-default permissions/limits, marshal/unmarshal, verify
     embedded bits are visible but not active by default, verify trusted-load
     restores them, and run a script that depends on limits; malformed/truncated
     body returns an error.
  7. Document the trust rule: untrusted bytecode never grants itself
     capabilities.
- **Tests:** `TestProgramMetadataRoundTrip`,
  `TestProgramPermissionsNotSelfGranted`; truncated body.
- **Acceptance:** a marshaled program preserves all permissions/limits as
  metadata; defaults remain deny/default; only an explicit host opt-in applies
  embedded permissions.

### P1-31 — `Bytes.BinaryOp` must use per-VM limits
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/objects.go` (`Bytes.BinaryOp`, `String.BinaryOp`),
  `vm/vm.go` (binary-op limit checks), tests.
- **Problem:** object methods consult `DefaultConfig.MaxBytesLen`, not the
  per-VM config; a looser VM fails early, a stricter one is caught only later.
- **Implementation steps:**
  1. Remove or demote object-level `DefaultConfig` limit checks; enforce limits
     consistently in the VM dispatch after `BinaryOp` returns (the run loop
     already checks `String`/`Bytes`; extend to all result types that can grow).
  2. If an object method must pre-check to avoid allocating, pass the limit in
     or provide a config-aware variant; do not read the global default.
  3. Audit `String.BinaryOp`, `Bytes.BinaryOp`, array/map concatenation, and
     other container ops for `DefaultConfig` usage.
  4. Ensure `Bytes.BinaryOp` append does not mutate shared backing arrays
     (copy-on-write or always allocate a new result), supporting P1-20.
  5. Add tests with `MaxBytesLen` above and below `DefaultConfig`, for `+`,
     `+=`, and `append`/concat operations.
- **Tests:** `TestBytesLimitUsesVMConfig`; shared-buffer test.
- **Acceptance:** every limit check reflects the running VM’s config; no
  object-level global-default checks remain on hot paths.

### P1-32 — Apply host-configured limits during compilation
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (embed/byte/string/constant limits),
  `script.go` (`Compile`, setters), tests.
- **Problem:** compile-time limits use `vm.DefaultConfig`; a host’s
  `SetMaxStringLen`/`SetMaxConstObjects` does not constrain `//embed` payloads
  or large constants.
- **Implementation steps:**
  1. Add explicit limit fields/options to `Compiler` (max string length, max
     bytes length, max const objects, max allocs where applicable) and use them
     in embed/constant checks.
  2. Thread the values from `Script` into the compiler when compiling; preserve
     defaults when zero.
  3. Ensure compile-time checks match runtime semantics (bytes vs string,
     embedded file size).
  4. Add tests: a host sets a small limit and an `//embed`/large literal exceeds
     it; compilation fails with the expected error; defaults still compile.
- **Tests:** compiler/script embed limit tests.
- **Acceptance:** host-configured limits apply at compile time; no
  `DefaultConfig` reads in compile-time limit decisions.

### P1-33 — Add module-aware program inspection
- **Type/priority:** `[feature]` / P1.
- **Files:** `info.go` (`Stat`, `Info`, `CanRun`), `rumo.go`/`stdlib.go`,
  tests/docs.
- **Problem:** `Stat` and `Info.CanRun` hardcode the global `Modules()`; a host
  with custom modules cannot ask whether a program can run against its own
  module set.
- **Implementation steps:**
  1. Add `StatWithModules(path string, modules *vm.ModuleMap) (*Info, error)`;
     make `Stat` call it with `Modules()`.
  2. Add `Info.CanRunWithModules(modules *vm.ModuleMap) bool` (or a
     `CanRunAgainst` variant); keep `CanRun()` as the default.
  3. Ensure required-module metadata is already exposed (`Info.Modules`) and
     document how to use it.
  4. Update `cmd info` to optionally accept a module configuration if the CLI
     grows one; otherwise document the library API.
  5. Add tests with a custom `ModuleMap` containing a fake module and a program
     importing it.
- **Tests:** `TestStatWithModules`; `CanRunWithModules`.
- **Acceptance:** hosts can evaluate program compatibility against their own
  module registry; default behavior is unchanged.

### P1-34 — Make module registries concurrency-safe
- **Type/priority:** `[feature][hardening]` / P1.
- **Files:** `stdlib.go` (`BuiltinModules`, `SourceModules`),
  `rumo.go` (`Modules`, `Exports`, `AllModuleNames`), `vm/modules.go`, tests.
- **Problem:** exported mutable maps are read by `Modules()`/`Exports()`;
  concurrent mutation/iteration races.
- **Implementation steps:**
  1. Introduce a registry with `sync.RWMutex` (or immutable snapshots) for
     builtin and source modules. Provide:
     - `RegisterBuiltinModule(name, *module.BuiltinModule)`,
     - `RegisterSourceModule(name, *module.SourceModule)`,
     - `RemoveBuiltinModule`/`RemoveSourceModule`,
     - snapshot readers used by `Modules`, `Exports`, `GetModuleMap`,
       `GetExportMap`, `AllModuleNames`.
  2. Decide the public surface: pre-release allows replacing the exported maps
     with registry functions. If keeping `BuiltinModules`/`SourceModules`,
     document them as deprecated read-only snapshots and never read them
     internally; preferably move to unexported maps plus accessors.
  3. Update `stdlib.go` initialization and all tests/call sites.
  4. Ensure `ModuleMap` itself (already mutex-protected) remains safe.
  5. Add `-race` tests that concurrently register/read/iterate modules and
     export maps.
- **Tests:** `TestModuleRegistryConcurrent`; `TestModulesSnapshot`.
- **Acceptance:** no data race on module registries; readers see a consistent
  snapshot; registration is explicit and documented.

### P1-35 — Protect module export maps from mutation
- **Type/priority:** `[hardening]` / P1.
- **Files:** `vm/module/builtin.go` (`Exports`, `Objects`, `Export`),
  `vm/module/source.go`, `stdlib.go` (`GetExportMap`), `rumo.go` (`Exports`),
  tests.
- **Problem:** `GetExportMap`/`Exports` return live maps; callers can mutate
  module metadata.
- **Implementation steps:**
  1. Return copies of export maps (`map[string]*module.Export`) and, for
     `Objects()`, a copy of the object map. Object values themselves may be
     shared if they are immutable builtins; document that.
  2. If `Export` is a pointer, copy the struct value to avoid mutation.
  3. Update `GetExportMap`/`Exports`/`Modules` to use snapshots.
  4. Add tests: mutate a returned map/export; the module’s internal
     maps/objects are unchanged.
- **Tests:** `TestExportMapSnapshot`.
- **Acceptance:** callers cannot mutate module definitions through returned
  maps.

### P1-36 — Preserve error identity in `Variable.Error()`
- **Type/priority:** `[bug]` / P1.
- **Files:** `variable.go` (`Error`), `vm/objects.go` (`Error`),
  `vm/module/builtin.go` (`WrapError`), tests.
- **Problem:** `Variable.Error()` returns `errors.New(err.String())`,
  discarding the original error and its `errors.Is`/`Unwrap` chain.
- **Implementation steps:**
  1. Add an unexported `cause error` to `*vm.Error` (or a wrapper type) and set
     it in `module.WrapError`/`WrapError` and other places that convert Go
     errors to VM errors.
  2. Add `func (e *Error) Unwrap() error` or `Cause() error`; ensure `Copy`
     preserves it.
  3. Make `Variable.Error()` return the cause when present; otherwise return a
     wrapper that preserves the `*vm.Error` value and string. Do not create a
     fresh `errors.New` for the cause.
  4. Ensure serialization ignores the cause (runtime-only) and that equality is
     unaffected.
  5. Add tests with a sentinel Go error passed through a builtin/`Variable`;
     assert `errors.Is` succeeds.
- **Tests:** `TestVariableErrorIdentity`.
- **Acceptance:** `errors.Is`/`Unwrap` work across the VM boundary where a
  cause exists.

### P1-37 — Add fallible variable conversions
- **Type/priority:** `[feature]` / P1.
- **Files:** `variable.go`, tests/docs.
- **Problem:** `Int`, `Int64`, `Float`, `Char`, `Bool`, `Array`, `Map`,
  `String`, `Bytes` return zero/nil on conversion failure, indistinguishable
  from a legitimate zero.
- **Implementation steps:**
  1. Add `TryInt() (int, bool)`, `TryInt64`, `TryFloat`, `TryChar`, `TryBool`,
     `TryString`, `TryArray`, `TryMap`, `TryBytes`, and `TryError` as needed.
  2. Implement the existing methods in terms of the `Try*` variants to avoid
     divergent behavior.
  3. Document that the old methods are convenience zero-on-failure APIs; add
     examples showing `Try*`.
  4. Add table-driven tests for success, failure, and genuine zero values.
- **Tests:** `TestVariableTryConversions`.
- **Acceptance:** callers can distinguish conversion failure from zero; existing
  methods keep their documented behavior.

### P1-38 — Make `SetImports(nil)` deterministic
- **Type/priority:** `[bug]` / P1.
- **Files:** `script.go` (`SetImports`, `Compile`), tests/docs.
- **Problem:** `SetImports(nil)` stores nil; compilation with source imports then
  behaves confusingly (“module not found”).
- **Implementation steps:**
  1. Define nil as “use the default module map” (`Modules()`), or reject it at
     compile with a clear error. Choose one and document it; recommended:
     nil means default, an explicitly empty `ModuleMap` means no modules.
  2. Apply the same normalization in `Compile`/`CompileAndRun`/`RunREPL` and
     `Program` construction.
  3. Add tests: nil imports can import a stdlib module; an empty map cannot;
     error messages are clear.
- **Tests:** `TestSetImportsNilSemantics`.
- **Acceptance:** nil/empty behavior is explicit, consistent, and tested.

### P1-39 — Sort `Script.Add` variable registration
- **Type/priority:** `[bug]` / P1.
- **Files:** `script.go` (`Script.variables`, `prepCompile`), tests.
- **Problem:** `prepCompile` iterates the variable map in random order and
  assigns symbol indices in that order, so programs with multiple added
  variables marshal differently across runs.
- **Implementation steps:**
  1. Collect variable names and `sort.Strings` before defining symbols (or use
     a deterministic ordered structure).
  2. Use the same sorted order everywhere variables are enumerated (compile,
     globals initialization, marshal).
  3. Remove the `panic` invariant or keep it as a defensive check with a clear
     message.
  4. Add a determinism test: add variables in different orders, compile and
     marshal, compare bytes and global index mappings.
- **Tests:** `TestScriptAddDeterministic`; `-count=20`.
- **Acceptance:** variable registration order is deterministic; bytecode is
  stable regardless of `Add` call order.

### P1-40 — Enforce per-VM limits in JSON encode/decode
- **Type/priority:** `[bug][security]` / P1.
- **Files:** `std/json/json.go` (`jsonDecode`, `jsonEncode`, `jsonIndent`,
  `jsonHTMLEscape`), `std/json/decode.go`, `std/json/encode.go`, tests.
- **Problem:** decode has no config/limits; encode/indent/escape buffer
  unboundedly and return `*vm.Bytes` unchecked. A script can bypass
  `MaxStringLen`/`MaxBytesLen`/`MaxAllocs`.
- **Implementation steps:**
  1. Thread `context.Context` and the per-VM config into encode/decode helpers;
     add a `Limits`/`Config` parameter to internal `Decode`/`Encode` APIs.
  2. Enforce:
     - input size against `MaxBytesLen`/`MaxStringLen` before parsing,
     - output growth via a limit-checking writer,
     - string lengths and allocation counts during decode.
  3. Make `jsonEncode`/`jsonIndent`/`jsonHTMLEscape` return an error if the
     output exceeds the limit; wrap it as a VM error.
  4. Keep the public Go API usable: provide a default-limits wrapper for
     non-VM callers, but builtins must use the ctx-aware path.
  5. Add tests for huge input/output, deeply nested input (depth), large
     strings, and allocation limits; assert clean errors, not OOM.
- **Tests:** `std/json` limit tests; script-level tests.
- **Acceptance:** all JSON builtins honor per-VM limits; no unbounded buffering
  from script input.

### P1-41 — JSON number overflow must be an error
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/json/decode.go` (number parsing), `std/json/json_test.go`.
- **Problem:** `strconv.ParseFloat` range errors are discarded, so
  `json.decode("1e999")` returns `+Inf` without error; re-encoding then fails.
- **Implementation steps:**
  1. Check and propagate `ParseFloat` errors, including `ErrRange`, with the
     JSON path/offset.
  2. Ensure `-0`, subnormals, and max finite values still decode correctly.
  3. Add tests for `1e999`, `-1e999`, `1e-999`, and maximal finite values;
     assert a VM-visible error, not `Inf`.
- **Tests:** decoder range tests; round-trip valid numbers.
- **Acceptance:** out-of-range JSON numbers fail decode with a clear error; no
  silent `±Inf`.

### P1-42 — JSON encoder must emit valid UTF-8
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/json/encode.go` (fast path, `encodeStringSlowPath`),
  `std/json/json_test.go`.
- **Problem:** bytes >0x7F are copied verbatim and invalid UTF-8 is not replaced
  with U+FFFD, producing invalid JSON.
- **Implementation steps:**
  1. Validate strings/bytes with `utf8.ValidString`/`utf8.DecodeRune`; replace
     invalid sequences with U+FFFD, matching `encoding/json`.
  2. Apply the same rule to escaped and fast paths; ensure `\u` escapes remain
     valid.
  3. Add tests with lone continuation bytes, truncated sequences, overlong
     encodings, and valid multi-byte text; compare with `encoding/json` where
     appropriate.
- **Tests:** encoder UTF-8 tests.
- **Acceptance:** `json.encode` always emits valid UTF-8 JSON.

### P1-43 — Fix `std/text` correctness bugs
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/text/text.go` (and generated `doc/std-text.md`), tests.
- **Problem/sub-items and steps:**
  - **P1-43.1 Slice-returning signatures:** change the `Func(...)` signature
    strings for `fields`, `split`, `split_after`, `split_after_n`, `split_n`
    from `(ret string)` to the correct array type. Run `make stdlib` to
    regenerate docs.
  - **P1-43.2 `re_find` shape:** make the no-count and count paths return the
    same structure (recommended: an array of match records/arrays consistently;
    document the shape). Add tests with and without a count argument.
  - **P1-43.3 `substr` rune indices:** convert byte offsets to rune indices or
    reject non-boundary offsets; define whether indices are bytes or runes and
    document it. Add multi-byte tests (e.g. `"héllo"`, emoji).
  - **P1-43.4 `format_float` validation:** validate the format string and
    bit-size argument; return a VM error instead of panicking on empty/invalid
    input.
  - **P1-43.5 `format_int` base validation:** validate base range; return an
    error instead of panicking.
  - **P1-43.6 `repeat("", -1)`:** validate non-negative count and bound the
    result length before allocation; return an error for negative/oversized.
  - **P1-43.7 `doTextReplace` allocation:** compute/check the maximum result
    size against `MaxStringLen`/`MaxBytesLen` before allocating; use a
    limit-aware builder, especially for `old=""`.
  - **P1-43.8 `textJoin` length overflow:** check each length and the total for
    negative/overflow before allocating; return an error.
  1. For every sub-item, add a script-level test that fails before and passes
     after.
  2. Regenerate `doc/std-text.md` after signature/description changes.
- **Tests:** `std/text` table-driven tests; UTF-8 and limit tests.
- **Acceptance:** no panic on user input; documented return shapes/types are
  correct; limits are enforced before large allocations.

### P1-44 — `std/rand` must validate inputs
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/rand/rand.go`, `std/rand/rand_test.go`.
- **Problem:** `rand.Int63n` panics for `n<=0`; `rand.Perm` panics for `n<0`
  and can OOM for huge `n`.
- **Implementation steps:**
  1. Validate `n` like `std/crand.intn`: reject non-positive for `Int63n`/
     `Intn`, reject negative and enforce a bound for `Perm`.
  2. Use the per-VM config for allocation limits where possible.
  3. Add tests for `0`, `-1`, huge values, and normal operation.
- **Tests:** `std/rand` tests.
- **Acceptance:** invalid input returns a VM error; no panic/OOM.

### P1-45 — Preserve fixed-zone offsets in `std/time`
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/time/time.go` (`TimeObject`, `ToGoTime`, constructors),
  `std/time/time_test.go`, generated docs if signatures change.
- **Problem:** `TimeObject` stores only `t.Location().String()`; numeric-offset
  zones have an empty name and named fixed zones fail `LoadLocation`, so
  wall-clock accessors are wrong after round-trip.
- **Implementation steps:**
  1. Store an explicit offset (e.g. `__zone_offset` seconds) alongside the zone
     name.
  2. In `ToGoTime`, if the zone name is empty or cannot be loaded but an offset
     exists, reconstruct `time.FixedZone(name, offset)`.
  3. Preserve the offset through any object copy/serialization used by the time
     module; ensure `format`/`hour`/etc. use the reconstructed location.
  4. Add tests with `time.FixedZone`, numeric offsets, named zones, UTC, and
     round-trip through module constructors/accessors.
- **Tests:** fixed-zone round-trip tests.
- **Acceptance:** wall-clock components and formatting survive round-trip for
  fixed-offset zones.

### P1-46 — Make `lookup_env` return shape consistent
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/os/os.go`, `std/sys/sys.go`, generated docs/tests.
- **Problem:** `lookup_env` returns `FalseValue` when absent and `*vm.String`
  when found; the advertised `(value, found)` pair is not representable.
- **Implementation steps:**
  1. Choose a single shape. Recommended: return a two-element array
     `[value, found]` (`value` = string or `undefined`), with signature
     `lookup_env(key string) (result array(string))`; document it.
  2. Alternatively keep a single value (string or `undefined`) and remove the
     `found` claim from the signature/docs. Do not return `false` as a value.
  3. Update both modules, tests, docs, and any sample scripts.
  4. Add tests for present/absent/empty-value environment variables.
- **Tests:** `lookup_env` shape tests in both modules.
- **Acceptance:** present/absent cases have one documented, consistent shape;
  no boolean-as-value sentinel.

### P1-47 — Guard nil `cmd.Process` in `os.exec`
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/os/os.go` (`makeOSExecCommand`, `process`), tests.
- **Problem:** `process()` returns `makeOSProcess(cmd.Process)` even when
  `cmd.Process` is nil; `.kill()`/`.signal()` then nil-deref.
- **Implementation steps:**
  1. Check `cmd.Process == nil` and return `undefined`/an error map from
     `process()`; do not construct a process wrapper around nil.
  2. Guard `makeOSProcess` against nil and ensure its methods return a clean
     error.
  3. Add tests: call `process()` before `start()`/after a failed start; call
     `kill`/`signal` on the returned value and assert a VM error, not a panic.
- **Tests:** `std/os` exec process tests.
- **Acceptance:** no nil dereference from process handles; failures are
  script-visible errors.

### P1-48 — Execute source modules once per program
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/compiler.go` (module import lowering, `compiledModules`),
  `vm/vm.go`/opcodes/encoding (module cache), `vm/bytecode.go`, tests.
- **Problem:** each import emits `OpConstant <compiledModule>` + `OpCall 0,0`;
  importing the same source module from two modules runs it twice, duplicating
  side effects and state.
- **Implementation steps:**
  1. Choose the module-cache design from §1.6. Recommended: add a
     `ModulePath` field to `CompiledFunction` (serialized) and an
     `OpImportModule` opcode whose operand points to the module function
     constant; VM keeps a per-program `moduleCache` keyed by a stable module id.
  2. Compiler emits `OpImportModule` for source imports (and deduplicates the
     module function constant as today). Builtin modules continue to use their
     existing maps.
  3. On first import, run the module function and store the exported map; on
     later imports, push the cached value without re-executing. Track an
     “in-progress” state to detect/break import cycles at runtime and return a
     clear import-cycle error instead of recursing forever; compile-time cycle
     detection remains the primary guard.
  4. Share the cache between the root VM and routines via `ShallowClone`; reset
     per `Program` run and per clone as appropriate.
  5. Add tests: two modules import the same source module and observe a single
     side effect; two routines import it; re-running a `Program` resets state;
     marshal/unmarshal preserves module paths and works.
- **Tests:** module-instance cache tests; `-race`.
- **Acceptance:** each source module executes at most once per program run and
  the same instance is shared by all import sites.

### P1-49 — Module registration must return errors, not panic
- **Type/priority:** `[hardening]` / P1.
- **Files:** `vm/module/source.go`, `vm/module/export.go`, `vm/module/builtin.go`,
  tests/docs.
- **Problem:** malformed module/export definitions panic at registration, so a
  bad source module crashes the host.
- **Implementation steps:**
  1. Add fallible constructors/parsers: `NewSourceChecked`, `ParseExportSafe`,
     `Register...` returning `error`; retain panicking variants only for
     programmer-facing literals if documented.
  2. Validate names, duplicate exports, types, and multi-return definitions;
     return positioned/descriptive errors.
  3. Update internal callers to handle errors at startup or fail with a clear
     message.
  4. Add tests with malformed definitions (empty names, duplicates, bad types,
     unbalanced signatures) and assert errors.
- **Tests:** module registration tests.
- **Acceptance:** malformed module definitions cannot crash the host through the
  registration API.

### P1-50 — Extend and harden `module.Func` signatures
- **Type/priority:** `[hardening][feature]` / P1.
- **Files:** `vm/module/builtin.go` (signature switch/wrappers), tests.
- **Problem:** `module.Func` panics for unsupported signatures and lacks common
  shapes, forcing stdlib authors to hand-roll wrappers.
- **Implementation steps:**
  1. Add a checked registration path (`TryFunc`) that returns an error for
     unsupported signatures; keep `Func` as a convenience that panics only on
     programmer errors with a clear message.
  2. Add missing wrappers at minimum:
     `func(string) ([]string, error)`, `func([]byte) ([]byte, error)`,
     `func(int64) string`, `func(int) string`, `func(string) (int, error)`,
     `func([]byte) error`, `func() ([]byte, error)`, and ctx-aware variants.
  3. Ensure every wrapper enforces `MaxStringLen`/`MaxBytesLen`/element counts
     via `ConfigFromContext` when constructing VM objects.
  4. Add a table test that registers each supported signature and checks
     argument conversion/results/errors; test unsupported signatures return
     clear errors via `TryFunc`.
- **Tests:** module wrapper suite.
- **Acceptance:** common Go signatures are supported; unsupported signatures
  fail cleanly; wrappers enforce limits.

### P1-51 — Fix module wrapper metadata bugs
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/module/builtin.go`, `vm/module/export.go`, tests.
- **Problem/sub-items and steps:**
  - **P1-51.1 `funcASSRSs`:** the second argument error uses `Name: "first"`;
    change to `"second"`.
  - **P1-51.2 `funcASSRI`:** the second conversion appears to use `args[0]`;
    use `args[1]` and return the correct error name.
  - **P1-51.3 int32 constants:** `builtin.go` maps `int32` constants to
    `*vm.Char`; map them to `*vm.Int32` (or the correct object) and update
    tests.
  - **P1-51.4 export definition parsing:** `export.go` cannot represent
    multi-return/typed-container definitions (`(n int, err error)` becomes one
    bogus type). Extend the `Export` model/parser to represent results
    (name/type list) correctly, or reject unsupported shapes with a clear
    error. Update generated docs/tests.
  1. Add tests for two-argument wrapper error names, int32 constants, and
     multi-return export definitions.
- **Tests:** module metadata tests.
- **Acceptance:** error names, constant types, and export metadata match the
  registered signatures.

### P1-52 — `fmt.print`/`println` must use per-VM limits
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/fmt/fmt.go` (`getPrintArgs`, `fmtPrintf`), tests.
- **Problem:** `getPrintArgs` uses `vm.DefaultConfig.MaxStringLen`; `fmtPrintf`
  without args writes the raw format without width/string-limit handling.
- **Implementation steps:**
  1. Replace `DefaultConfig` with `vm.ConfigFromContext(ctx)` in argument
     rendering.
  2. Route the no-args `printf` path through the formatter so width/precision
     and `MaxStringLen` are enforced (or explicitly document raw output and
     enforce the limit).
  3. Add tests with a stricter `MaxStringLen` and large width/precision/format
     strings; expect limit errors.
- **Tests:** `std/fmt` limit tests.
- **Acceptance:** all print/println/printf paths honor the running VM’s limits.

### P1-53 — `base64.encode`/`hex.encode` outputs must be limited
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/module/builtin.go` (`funcAYRS`), `std/base64/base64.go`,
  `std/hex/hex.go`, tests.
- **Problem:** both use `funcAYRS`, which returns `*vm.String` without the
  length check applied by other string wrappers; encoded output can exceed
  `MaxStringLen`.
- **Implementation steps:**
  1. Add the `MaxStringLen` check to `funcAYRS` (and any string-returning
     wrapper that lacks it).
  2. Alternatively, register base64/hex with a ctx-aware wrapper that checks the
     encoded length before allocation.
  3. Add tests with `MaxStringLen` smaller than the encoded size for both
     modules; assert `ErrStringLimit`.
- **Tests:** `std/base64`/`std/hex` limit tests.
- **Acceptance:** encoded output never exceeds the configured string limit.

### P1-54 — `os.read_file` must enforce limits while reading
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/os/os.go` (`osReadFile`), tests.
- **Problem:** it calls `os.ReadFile` and checks `MaxBytesLen` afterward; a huge
  file exhausts memory first.
- **Implementation steps:**
  1. Use `os.Open` + `io.LimitReader`/a sized read loop that stops at
     `MaxBytesLen+1`.
  2. Return `ErrBytesLimit` as soon as the limit is crossed; do not allocate the
     full file.
  3. Preserve file-close error handling and permission checks.
  4. Add a test with a temp file just below and just above the limit; assert the
     error and bounded allocation (if measurable).
- **Tests:** `std/os` read-file limit tests.
- **Acceptance:** oversized files fail without reading/allocating the whole
  file.

### P1-55 — Bound and cancel `exec` output
- **Type/priority:** `[bug]` / P1.
- **Files:** `std/os/os.go` (`makeOSExecCommand`, `osExec`), module helpers,
  tests.
- **Problem:** `cmd.Output`/`CombinedOutput` are wrapped by `module.Func`; the
  VM checks `MaxBytesLen` only after all output is produced, and the VM context
  is discarded.
- **Implementation steps:**
  1. Use `exec.CommandContext` with the VM context so cancellation kills the
     child.
  2. Stream stdout/stderr through a limit-aware writer that returns
     `ErrBytesLimit` when `MaxBytesLen` is exceeded; avoid buffering the whole
     output.
  3. Preserve `Output`/`CombinedOutput` return semantics for successful runs;
     define behavior on limit/context errors (kill process, drain/close pipes).
  4. Ensure `run`/`start`/`wait` observe context where practical.
  5. Add tests with a child that emits more than the limit, and with a
     cancellable long-running child; assert bounded memory and cancellation.
- **Tests:** `std/os` exec limit/cancel tests (skip if no shell/platform).
- **Acceptance:** exec output is bounded by the VM limit and can be canceled
  through the VM context.

### P1-56 — Count builtin-created aggregates and limit wrapper outputs
- **Type/priority:** `[bug]` / P1.
- **Files:** `vm/vm.go` (builtin call allocation accounting),
  `vm/module/builtin.go` (array/slice wrappers), stdlib modules that build
  aggregates, tests.
- **Problem:** the VM decrements `allocs` by exactly 1 for a builtin result;
  arrays/maps built inside stdlib functions (regexp find/split, strings.split)
  are not recursively counted. Module wrappers impose no element-count/total
  size limit.
- **Implementation steps:**
  1. Add a cycle-safe `CountAllocs(Object)`/`CountNewObjects` helper that counts
     aggregate elements/containers created by a builtin result.
  2. After a builtin call, decrement `v.allocs` by the counted amount (and
     enforce `MaxAllocs`) instead of 1; avoid double-counting objects already
     reachable from existing globals/constants where feasible—document the
     conservative model.
  3. Add element-count/total-byte limits to `funcARSs`, `funcASRSs`,
     `funcASSRSs`, `funcASSIRSs`, `funcAIRSsE`, and similar wrappers, using
     `ConfigFromContext`.
  4. Add tests: regexp/string split producing huge arrays under a small
     `MaxAllocs` or element limit; builtin-returned nested maps count toward
     the limit.
- **Tests:** allocation-accounting tests; limit tests.
- **Acceptance:** builtin-created aggregates are accounted for; wrapper-created
  arrays respect count/size limits; no unbounded memory from stdlib results.

---

## 6. P2 — Medium-priority tests, CI, CLI, and docs

### P2-01 — Add real stdlib integration coverage
- **Type/priority:** `[test]` / P2.
- **Files:** `stdlib_test.go` (enable `TestModulesRun`), new per-module
  integration tests, `vm/require`.
- **Problem:** `TestModulesRun` is a `// TODO`; most module exports lack
  end-to-end coverage.
- **Implementation steps:**
  1. Build a table of module exports from `GetExportMap`/`Exports` and add a
     coverage test that fails when an exported name has no integration test
     (allow an explicit skip list for platform-specific functions).
  2. Enable and modernize `TestModulesRun`: temp directories, no fixed relative
     paths, cleanup, permission-aware contexts.
  3. Cover each module: success paths, denied permissions, malformed arguments,
     blocking I/O/cancellation, and limit errors.
  4. Add a wasm-tagged smoke subset where behavior is platform-independent.
  5. Use `require.Module`/script helpers rather than direct builtin calls where
     possible (see P0-05).
- **Tests:** module integration suite; `-race`; wasm build.
- **Acceptance:** no `// TODO` module test; every exported module function has
  at least one integration test or a documented skip.

### P2-02 — Re-enable compiled CLI regression tests
- **Type/priority:** `[test]` / P2.
- **Files:** `cmd/main_test.go`.
- **Problem:** `TestRunCompiledFileExecutesOnlyOnce` is commented out and its
  body uses the old 3-argument `CompileOnly`; compiled-file execution is
  untested.
- **Implementation steps:**
  1. Restore the test using the current `rumo.CompileOnly(input, output)`
     signature.
  2. Add cases for: compiled file executes exactly once, source/bytecode output
     equivalence, script argument forwarding, malformed/truncated bytecode
     returns a clean error, missing input/output path failures.
  3. Ensure the test runs the compiled file through the same `run()` entry point
     as users.
- **Tests:** compiled CLI suite; no fixed sleeps.
- **Acceptance:** compiled execution has full regression coverage and passes on
  all supported platforms.

### P2-03 — Fix and test WASM startup races
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/web/worker.js`, `cmd/web/rumo.js`, `cmd/main_js.go`,
  `cmd/web/index.html`, tests/CI.
- **Problem:** immediate-connect messages can be lost; `instantiateStreaming`
  has no MIME fallback; lifecycle/cancellation is untested.
- **Implementation steps:**
  1. Queue events until the worker/host connection is ready; forward them in
     order after connect.
  2. Add a fallback from `instantiateStreaming` to `instantiate` for servers
     with incorrect/absent WASM MIME types.
  3. Define lifecycle states (idle/running/ready/error) and reset them on
     completion/error; expose consistent promises.
  4. Add headless browser tests (P2-06) for startup, repeated runs,
     cancellation, and fallback loading.
- **Tests:** browser smoke tests; manual `make serve/js` checklist.
- **Acceptance:** no lost startup messages; loading works without
  `application/wasm`; repeated runs/cancel behave predictably.

### P2-04 — Repair release and cross-platform CI
- **Type/priority:** `[bug]` / P2.
- **Files:** `.github/workflows/release.yml`, `.github/workflows/test.yml`,
  `Makefile`.
- **Problem/sub-items and steps:**
  - **P2-04.1 Missing `make docs`:** `release.yml` runs `make docs`, but no
    such target exists, and `build/release.md` is never produced. Either add a
    `docs` target that builds `build/docs` and `build/release.md`, or remove
    the steps. Recommended: add a deterministic docs target.
  - **P2-04.2 Upload glob:** `build/rumo-*` does not match
    `build/rumo_*`; fix the glob and verify artifacts.
  - **P2-04.3 Cross-build/wasm CI:** add a CI job that cross-builds every
    release target (or a representative matrix) and runs
    `GOOS=js GOARCH=wasm go vet ./cmd`/`go build ./...`. Wire `make lint`.
  1. Validate the workflow locally with `act` or a dry-run where possible.
  2. Ensure release versions come from V5’s deterministic source.
- **Tests:** CI green; artifact names match; wasm compile/vet job.
- **Acceptance:** release workflow can run end-to-end; no missing targets/globs;
  wasm compilation is covered in CI.

### P2-05 — Generated-stdlib freshness checks
- **Type/priority:** `[build]` / P2.
- **Files:** `Makefile` (`stdlib`), `std/main.go`, CI.
- **Problem:** generated `stdlib.go`/`doc/std-*.md` can drift; filtered module
  generation can overwrite complete artifacts; multiline declaration parsing is
  untested.
- **Implementation steps:**
  1. Add a CI step that runs `make stdlib`, then `git diff --exit-code`.
  2. Make generation write all modules atomically; do not let a filtered run
     overwrite a complete `stdlib.go` with a partial one (or document a
     `--partial` flag).
  3. Add tests for multiline `Func(...)`/`Const(...)` declaration parsing and
     for source-module docs (P2-08).
  4. Add a `make stdlib-check` target for local use.
- **Tests:** CI diff check; generator unit tests.
- **Acceptance:** CI fails on stale generated files; filtered generation is
  safe.

### P2-06 — Add browser/WASM smoke tests
- **Type/priority:** `[test]` / P2.
- **Files:** `cmd/web/*`, `Makefile` (`serve/js`), CI, new test harness.
- **Problem:** no automated browser coverage for the web runtime.
- **Implementation steps:**
  1. Add a headless browser harness (Playwright or a Go/JS driver already
     available) that serves `build/web` and exercises:
     source run, compiled run, output capture, cancellation, routine/channel
     state, and the `instantiateStreaming` fallback.
  2. Keep the harness optional in local development, required in CI where
     possible.
  3. Add deterministic fixtures and timeouts; no fixed sleeps.
- **Tests:** smoke suite; `make js`.
- **Acceptance:** browser runtime behavior is covered automatically or by a
  documented, runnable harness.

### P2-07 — Deterministic CLI cancellation tests
- **Type/priority:** `[test]` / P2.
- **Files:** `cmd/main_test.go`.
- **Problem:** cancellation tests use fixed sleeps; cleanup is not guaranteed;
  malformed invocations/filesystem failures are under-tested.
- **Implementation steps:**
  1. Replace sleeps with explicit readiness signaling (child writes
     “started”, test waits on a pipe/channel).
  2. Use `t.Cleanup` to kill processes and remove temp files.
  3. Add tests for malformed subcommands, missing files, unwritable output
     paths, and cancellation before/after start.
- **Tests:** CLI suite; no flaky sleeps.
- **Acceptance:** cancellation tests are deterministic and cleanup-safe.

### P2-08 — `make stdlib` must regenerate source-module docs
- **Type/priority:** `[bug]` / P2.
- **Files:** `std/main.go`, `Makefile`, `doc/std-enum.md`, tests.
- **Problem:** generation writes `doc/std-*.md` only for builtin module
  directories; `enum` is a source module, so its doc can drift.
- **Implementation steps:**
  1. Enumerate both builtin and source modules when writing docs.
  2. Generate `doc/std-enum.md` (and any future source modules) from the same
     source-of-truth declarations.
  3. Add the freshness check (P2-05).
- **Tests:** generator tests; CI diff.
- **Acceptance:** every std module has an up-to-date generated doc.

### P2-09 — Wire `go vet`/wasm checks into CI and drop `golint`
- **Type/priority:** `[build]` / P2.
- **Files:** `.github/workflows/test.yml`, `Makefile`.
- **Problem:** CI never runs `make lint`; wasm is not compiled; `golint` is
  deprecated.
- **Implementation steps:**
  1. Add CI steps: `go vet ./...`, `make lint`,
     `GOOS=js GOARCH=wasm go vet ./cmd`,
     `GOOS=js GOARCH=wasm go build ./...`, and the 32-bit build.
  2. Remove `golint` per V4.
  3. Cache tool installs; fail fast with clear logs.
- **Tests:** CI green.
- **Acceptance:** vet/lint/wasm/32-bit checks run on every push.

### P2-10 — Fix REPL buffered input handling
- **Type/priority:** `[bug]` / P2.
- **Files:** `rumo.go` (`readLine`, `RunREPL`), REPL tests.
- **Problem:** `ReadLine` creates a new `bufio.Reader` on every call, discarding
  buffered bytes beyond the first newline; a final line without `\n` is lost.
- **Implementation steps:**
  1. Store one `*bufio.Reader` on the `readLine`/REPL state for its lifetime.
  2. On EOF, return the buffered non-empty line before reporting EOF.
  3. Preserve `maxREPLLineLen` behavior and prompt output.
  4. Add tests: `printf '1+1\n2+2\n' | rumo` prints both results; a final line
     without newline is evaluated; overlong lines error.
- **Tests:** REPL piped-input tests.
- **Acceptance:** piped input is never dropped; EOF with a partial line works.

### P2-11 — Requested help goes to stdout
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main.go` (`run`, `usage`), tests.
- **Problem:** `-h`/`--help`/`help` write to stderr; usage omits the bare
  `<file>` invocation and no-arg REPL.
- **Implementation steps:**
  1. For explicit help requests, write usage to stdout and exit 0.
  2. On invalid invocations, write usage/errors to stderr and exit non-zero.
  3. Expand usage to include `rumo <file> [args...]` and the no-arg REPL.
  4. Add tests capturing stdout/stderr/exit codes.
- **Tests:** CLI help tests.
- **Acceptance:** requested help is on stdout; errors stay on stderr; usage is
  complete.

### P2-12 — `splitArgs` must handle `--` before the file
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main.go` (`splitArgs`, `run`), tests.
- **Problem:** `rumo run -- script.rumo` treats `--` as the file.
- **Implementation steps:**
  1. In `run`, strip a leading `--` before selecting the file; in `splitArgs`,
     treat `--` as the separator between file and script args.
  2. Preserve the case where `--` is the first script argument (`file -- arg`).
  3. Add tests for `run -- file`, `file -- args`, and bare invocation.
- **Tests:** CLI argument parsing tests.
- **Acceptance:** `--` is handled correctly in all positions.

### P2-13 — `version` must reject extra args
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main.go` (`version` case), tests.
- **Problem:** `rumo version junk` prints the version and exits 0.
- **Implementation steps:**
  1. Require exactly one argument (`version`); otherwise print a usage error to
     stderr and return non-zero.
  2. Add tests for no args/extra args.
- **Tests:** CLI version tests.
- **Acceptance:** extra args produce a usage error.

### P2-14 — Add CLI aliases `compile`/`repl`/`stat`
- **Type/priority:** `[feature]` / P2.
- **Files:** `cmd/main.go` (`run`, `usage`), tests/docs.
- **Problem:** only `run`/`build`/`info`/`version`/`-o` exist; users may expect
  aliases.
- **Implementation steps:**
  1. Add `compile` as an alias for `build`, `stat` as an alias for `info`, and
     `repl` as an explicit no-arg REPL command.
  2. Update usage/help and `doc/cli.md`.
  3. Add tests for each alias and forwarding of arguments/output.
- **Tests:** CLI alias tests.
- **Acceptance:** aliases behave identically to their targets and are documented.

### P2-15 — Add script-side stdin support
- **Type/priority:** `[feature]` / P2.
- **Files:** `std/os` (new `stdin`/read primitive), `vm/vm.go` (`In`),
  `cmd/main_js.go`, docs/tests.
- **Problem:** `VM.In` is wired and JS plumbing exists, but no builtin consumes
  it, so stdin options are inert.
- **Implementation steps:**
  1. Add an `os.stdin()`/`os.read_stdin([n])` primitive (or a `std/io` module)
     that reads from `VMFromContext(ctx).In`, with `MaxBytesLen`/timeout
     cancellation.
  2. Define EOF/empty behavior and return types (`string` vs `bytes`).
  3. Wire JS stdin if applicable; document platform behavior.
  4. Add tests with piped input, EOF, limits, and cancellation.
- **Tests:** stdin integration tests.
- **Acceptance:** scripts can read stdin; limits/cancellation are honored.

### P2-16 — js `runCompiled` argv[0] consistency
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main_js.go` (`runCompiled`, `runSource`), tests.
- **Problem:** compiled runs set `argv[0]=""` while source runs use the script
  path and the CLI uses the file path.
- **Implementation steps:**
  1. Pass the compiled file/path label (or a stable `"compiled"`/provided path)
     as `argv[0]`; make source and compiled conventions consistent.
  2. Update JS API docs and tests.
- **Tests:** js argv test where possible.
- **Acceptance:** `args()[0]` is stable and meaningful for both run modes.

### P2-17 — `handlePortMessage` must validate message fields
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main_js.go` (`handlePortMessage` and helpers), tests.
- **Problem:** `.String()`/`.Int()` calls on missing/wrong-typed fields panic
  inside the handler.
- **Implementation steps:**
  1. Add helpers `jsString(obj,key) (string,bool)`, `jsInt(...)`, etc. that
     check `Type()`/existence.
  2. Validate required fields; return/reply with a structured error for
     malformed messages instead of panicking.
  3. Add unit tests for missing/wrong-typed fields.
- **Tests:** JS message validation tests.
- **Acceptance:** malformed port messages never panic the host; errors are
  reported to the caller.

### P2-18 — Reset the vm-host `running` flag
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main_js.go` (`vm-host` running flag, `runOneVM`), tests.
- **Problem:** `running` is set via CAS but never cleared, so a reused worker
  permanently reports “already running”.
- **Implementation steps:**
  1. Set `running=false` in a `defer` covering all `runOneVM` exits, including
     compile/runtime errors and cancellation.
  2. Ensure the flag is checked/set atomically.
  3. Add a test that runs two jobs sequentially on the same worker.
- **Tests:** js host lifecycle tests.
- **Acceptance:** a worker can be reused after a run.

### P2-19 — `portSpawn` completion `postMessage` must recover
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main_js.go` (`portSpawn`), tests.
- **Problem:** posting to a closed port can panic; `onChunk` has a recover but
  the completion path does not.
- **Implementation steps:**
  1. Wrap `port.Call("postMessage", msg)` in a recover (or check port state)
     and report/ignore the closed-port error consistently with `onChunk`.
  2. Add a test that closes the port before completion.
- **Tests:** js port lifecycle tests.
- **Acceptance:** completion posting cannot panic the host.

### P2-20 — Fix JS API callback/port leaks
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/main_js.go` (spawn handle callbacks, `monitorBus`,
  `portStream`), tests.
- **Problem:** per-spawn `js.FuncOf` callbacks are never `Release`d; monitor bus
  ports/callbacks are append-only; `portStream` is unused dead code.
- **Implementation steps:**
  1. Track every `js.FuncOf` created for a handle and `Release` it on
     completion/error/cancel.
  2. Cap or clean up monitor bus registrations; remove closed ports/callbacks.
  3. Delete `portStream` or implement/use it; add a comment if intentionally
     reserved.
  4. Add lifecycle tests that create/destroy many jobs and check no unbounded
     growth (where measurable).
- **Tests:** js lifecycle/leak smoke tests.
- **Acceptance:** callbacks/ports are released; no dead code paths.

### P2-21 — Expose sandbox configuration in the JS API
- **Type/priority:** `[feature]` / P2.
- **Files:** `cmd/main_js.go` (options parsing), `cmd/web/rumo.js` (options
  passthrough), docs/tests.
- **Problem:** the JS API hardcodes permissions/limits.
- **Implementation steps:**
  1. Accept `opts.permissions` (booleans matching `vm.Permissions`),
     `opts.maxAllocs`, `opts.maxStringLen`, `opts.maxBytesLen`,
     `opts.maxRoutines`.
  2. Default to deny/default limits; validate types and unknown keys.
  3. Apply options consistently in `runSource`, `runCompiled`, `compileSource`,
     and spawn/routine paths (P0-06).
  4. Document the JS option schema with examples.
  5. Add mapping tests.
- **Tests:** JS option tests; wasm build.
- **Acceptance:** callers can configure the sandbox without changing Go code;
  defaults remain safe.

### P2-22 — Expose `cancel` for `rumo.run`
- **Type/priority:** `[feature]` / P2.
- **Files:** `cmd/web/rumo.js`, `cmd/main_js.go`, docs/tests.
- **Problem:** the page API builds `handle.cancel` but `run()`/`runCompiled()`
  return only `handle.done`, so long runs cannot be interrupted.
- **Implementation steps:**
  1. Return an object containing `done`, `cancel`, and any other useful handle
     fields (without breaking existing `done` usage; document the shape).
  2. Ensure `cancel` is idempotent and maps to VM abort/context cancellation.
  3. Add browser/JS tests for cancellation of a long loop.
- **Tests:** web API cancellation.
- **Acceptance:** long `rumo.run` calls can be canceled from the page.

### P2-23 — Add commonly expected stdlib modules/functions
- **Type/priority:** `[feature]` / P2.
- **Files:** new `std/sort`, `std/hash` (and `hmac`), `std/url`, `std/csv`,
  `std/path`/`filepath`, `std/encoding`; `std/text`, `std/time`, `std/math`,
  `std/os`; `stdlib.go`/docs generation; tests.
- **Problem:** the standard library is missing common modules and functions.
- **Implementation steps (per module/group):**
  - **P2-23.1 `sort`:** ints/floats/strings, stable sort, search; register
    `sort` in `stdlib.go`; tests and `doc/std-sort.md`.
  - **P2-23.2 `hash`/`hmac`:** sha256/sha1/md5 and HMAC over string/bytes with
    explicit encodings; document security use; test known vectors.
  - **P2-23.3 `url`:** escape/unescape and parse/query helpers; return maps
    consistently; validate input; tests.
  - **P2-23.4 `csv`:** read/write with limits and configurable delimiter;
    stream-friendly; tests.
  - **P2-23.5 `path`/`filepath`:** join/base/dir/clean/ext/glob/walk; gate
    filesystem traversal with permissions; tests.
  - **P2-23.6 `encoding`:** evaluate what belongs here beyond base64/hex/json;
    do not duplicate binco’s role; add only script-facing formats with tests.
  - **P2-23.7 `text` gaps:** `index_byte`, `last_index_byte`, UTF-8-correct
    substring (coordinate P1-43).
  - **P2-23.8 `time` gaps:** `load_location`, `parse_in_location`, `unix_milli`,
    `unix_micro`, RFC3339 constants, zone-offset accessor (coordinate P1-45).
  - **P2-23.9 `os` gaps:** `write_file`/`append_file`, `read_at`/`write_at`,
    walk/glob; permission gates and limits (coordinate P0-01/P1-54).
  - **P2-23.10 `math` gaps:** `round`, `round_to_even`, `fma`, `sincos`;
    platform/float edge tests.
  1. For every module/function: add `Func(...)` definitions, regenerate
     `stdlib.go`/docs, add integration tests and permission/limit tests where
     applicable.
- **Tests:** per-module suites; `make stdlib` diff; CI.
- **Acceptance:** the listed modules/functions exist, are documented/generated,
  and are covered by tests.

### P2-24 — Fix stale documentation and API references
- **Type/priority:** `[docs]` / P2.
- **Files:** `README.md`, `doc/index.md`, `doc/builtins.md`, `doc/interop.md`,
  `doc/embed.md`, `doc/objects.md`, `doc/cli.md`, new link-check test.
- **Problem/sub-items and steps:**
  - **P2-24.1 README:** replace removed `rumo.NewScript([]byte(src))` with the
    current `NewScript(fsys, path)` API; replace `go` with `start`; fix the
    badge repository URL.
  - **P2-24.2 doc/index links:** rename `stdlib-*.md` links to actual
    `std-*.md` files; remove links to non-existent
    `stdlib-cli.md`/`stdlib.md`/`runtime-types.md`/`formatting.md`; add
    `sys`/`crand` to the module list; ensure every link resolves.
  - **P2-24.3 “Differences from Go”:** update the stale claim that
    structs/channels/goroutines/switch/goto/defer are absent.
  - **P2-24.4 doc/builtins:** add missing `int32`, `uint32`, `float32`,
    `float64`, `char`, `array`, `map`, `range`, `args`, `stop`, `chan`; remove
    `ptr` if V2 removes it.
  - **P2-24.5 Removed APIs:** fix `doc/interop.md`/`doc/embed.md`/
    `doc/objects.md` references to `NewScript([]byte)`,
    `Script.EnableFileImport`, `rumo.Compiled`,
    `objects.ModuleMap`/`std.GetModuleMap`, `Script.SetImportDir`; use current
    APIs.
  - **P2-24.6 doc/cli:** add the `info` subcommand, aliases, `--` handling, and
    script-argument forwarding.
  - **P2-24.7 Automation:** add a docs link checker (relative `.md` links and
    anchors) to CI; fail on broken links.
  1. Update permissions/limits/module docs alongside the corresponding items.
- **Tests:** docs link checker; manual review of examples.
- **Acceptance:** no broken links or removed-API references; examples compile
  and run.

### P2-25 — Fix the web playground default script
- **Type/priority:** `[bug]` / P2.
- **Files:** `cmd/web/index.html` (default `<textarea>`), `cmd/web/rumo.js`,
  tests.
- **Problem:** the sample imports `"times"` (module is `"time"`) and uses
  `go func() {...}()` (keyword is `start`).
- **Implementation steps:**
  1. Change `"times"` to `"time"` and `go` to `start`.
  2. Run the default script in a browser smoke test (P2-06) or a build-time
     extraction test.
  3. Check other sample snippets in HTML/JS for stale syntax.
- **Tests:** default-script smoke; `make js`.
- **Acceptance:** the playground loads and runs its default program.

### P2-26 — Ignore generated syntax artifacts
- **Type/priority:** `[build]` / P2.
- **Files:** `.gitignore`, `Makefile` syntax targets.
- **Problem:** `make syntax/*` writes `bin/*.vsix`/`bin/*.zip`; these are not
  ignored.
- **Implementation steps:**
  1. Add `bin/`, `*.vsix`, `*.zip` (or the exact generated paths) to
     `.gitignore`.
  2. Verify `git status` stays clean after each syntax target.
- **Tests:** run syntax targets and check status.
- **Acceptance:** generated editor artifacts never appear as untracked files.

### P2-27 — Improve cancellation for blocking stdlib operations
- **Type/priority:** `[feature]` / P2.
- **Files:** `std/os` (file/process), `std/sys`, `vm/routinevm.go`,
  `script.go` docs.
- **Problem:** some file/process APIs ignore VM context cancellation; users do
  not know which operations are cooperative.
- **Implementation steps:**
  1. Thread ctx into long-running file/process operations (`read_file` P1-54,
     `exec` P1-55, waits P1-18, channel ops P1-22).
  2. Use context-aware OS APIs (`exec.CommandContext`) and streaming loops that
     check `ctx.Err()`.
  3. Document which operations are interruptible and the expected latency;
     `RunContext` cancellation remains the primary boundary.
  4. Add tests with canceled contexts and long operations.
- **Tests:** cancellation integration tests.
- **Acceptance:** blocking stdlib operations observe cancellation where the
  platform permits; limitations are documented.

### P2-28 — Add VM execution observability
- **Type/priority:** `[feature]` / P2.
- **Files:** `vm/vm.go`, `vm/vvm.go`, new `vm/observer.go`, docs.
- **Problem:** embedders have no structured trace of instruction steps,
  allocations, routine/channel transitions, or abort reasons.
- **Implementation steps:**
  1. Define an optional `Observer` interface/callback with events:
     instruction step (opt-in, sampling-friendly), allocation, routine
     start/stop, channel send/recv/close, abort reason.
  2. Keep the default nil observer zero-cost; avoid formatting unless enabled.
  3. Add a `Config.Observer`/`VM.SetObserver` API; ensure callbacks are not
     called while holding locks and cannot panic the VM (recover at boundary).
  4. Document performance and security implications (observers may see script
     data).
  5. Add tests with a recording observer and a disabled-observer benchmark.
- **Tests:** observer event tests; benchmark.
- **Acceptance:** embedders can observe execution without changing semantics;
  nil observer has negligible overhead.

### P2-29 — Add a VM state snapshot/debug API
- **Type/priority:** `[feature]` / P2.
- **Files:** `vm/vm.go`, new `vm/state.go`, REPL/CLI/debug integration, docs.
- **Problem:** no race-safe view of stack/frames/globals/routines/channels for
  debugging.
- **Implementation steps:**
  1. Define `VMState`/`FrameState` snapshots with copied stack/globals/frame
     metadata and active routine/channel summaries.
  2. Acquire the VM’s locks (or the appropriate snapshot point) to avoid races;
     copy objects or use read-only descriptors as needed.
  3. Expose `(*VM).State()` and use it in the REPL/debug tooling.
  4. Add tests under concurrent execution.
- **Tests:** state snapshot tests; `-race`.
- **Acceptance:** debug views are race-safe and do not mutate execution.

### P2-30 — Resolve symbol-table duplicate free-variable handling
- **Type/priority:** `[bug][hardening]` / P2.
- **Files:** `vm/symbol_table.go` (`defineFree`), tests.
- **Problem:** `defineFree` appends without a duplicate check; the TODO notes
  that duplicates shift `ScopeFree` indices and corrupt free-variable
  resolution.
- **Implementation steps:**
  1. Add duplicate detection: return the existing free index when the same name
     is captured again, or reject with a compile error if the language requires
     unique captures.
  2. Preserve closure capture order and nested closure semantics.
  3. Add tests for duplicate captures, nested closures, capture order, and
     shadowing.
- **Tests:** symbol-table/compiler tests.
- **Acceptance:** free-variable indices are stable; no duplicate entries; all
  closure tests pass.

---

## 7. P3 — Low-priority performance and tooling

### P3-01 — Benchmark VM hot paths
- **Type/priority:** `[perf][test]` / P3.
- **Files:** `vm/*_test.go` (`Benchmark*`), `vm/bench_test.go` if new.
- **Steps:** add benchmarks for dispatch, object allocation, container ops,
  `Program.Clone`, `Bytecode.Unmarshal`, routine creation, channel send/recv,
  and select. Establish baselines; run with `-benchmem`; document how to compare.
- **Acceptance:** benchmarks run in CI or a documented `make bench`; no
  regressions hidden by missing coverage.

### P3-02 — Optimize formatter hot paths
- **Type/priority:** `[perf]` / P3.
- **Files:** `vm/formatter.go`, `std/json/encode.go`, `std/text/text.go`.
- **Steps:** replace per-byte limited writes with chunked writes that still
  enforce limits; preallocate JSON output buffers; replace quadratic string
  concatenation in regexp replacement with a builder. Add benchmarks and limit
  tests.
- **Acceptance:** measurable improvement without weakening limits/correctness.

### P3-03 — Cache compiled regexes
- **Type/priority:** `[perf]` / P3.
- **Files:** `std/text/text.go` (`re_match`, `re_find`, `re_replace`,
  `re_split`).
- **Steps:** add a bounded LRU/concurrent cache keyed by pattern (and flags),
  preferably per-VM or process-wide with a cap; invalidate/evict safely; add
  benchmarks and correctness tests. Coordinate with per-VM limits.
- **Acceptance:** repeated calls with the same pattern do not recompile; cache
  is bounded and race-free.

### P3-04 — Reduce `RemoveDuplicates` hashing cost
- **Type/priority:** `[perf]` / P3.
- **Files:** `vm/bytecode.go` (`mapContentHash`, `RemoveDuplicates`).
- **Steps:** avoid repeated snapshots/marshals per candidate; hash once, use a
  streaming deterministic writer, and cache sub-hashes where safe. Keep
  correctness (P1-15). Add benchmarks with large embedded maps.
- **Acceptance:** dedup remains correct and materially faster on large maps.

### P3-05 — Pool select cases / cache reflect values
- **Type/priority:** `[perf]` / P3.
- **Files:** `vm/select.go`, `vm/chan.go`.
- **Steps:** cache per-channel `reflect.Value` (or channel refs), pool
  `[]reflect.SelectCase` for common case counts, avoid allocations when no
  default/context arm. Keep P0-09 safety. Add benchmarks.
- **Acceptance:** select allocations reduced; race/closed-channel tests pass.

### P3-06 — Manage `ShallowClone` cost after deep-copy
- **Type/priority:** `[perf]` / P3.
- **Files:** `vm/vm.go`.
- **Steps:** measure clone cost with P1-20 deep copies; add copy-on-write or
  immutable sharing for large read-only globals if spawns are hot; document
  trade-offs. Ensure isolation semantics remain.
- **Acceptance:** spawn benchmarks show acceptable cost; no shared mutable
  state.

### P3-07 — Generate editor metadata from one source of truth
- **Type/priority:** `[feature]` / P3.
- **Files:** `vm/token/token.go`, `rumo.go` completer, `vm/syntax/*`,
  `Makefile`.
- **Steps:** create a generator that emits Vim/Neovim keyword lists,
  builtin/completer lists, and (optionally) docs from the grammar/builtin
  tables; wire it into `make syntax` and CI freshness checks.
- **Acceptance:** keyword/builtin lists cannot drift; generated files are
  reproducible.

---

## 8. Coverage matrix

Every ID from the source backlog is listed here. Use it as a checklist; mark each
item done only after its section's acceptance criteria pass.

| ID | Short title | Gate |
|---|---|---|
| V1 | Collapse `FormatVersion` to v1 | A |
| V2 | Remove vestigial `Ptr` plumbing | A |
| V3 | Drop no-op `readline` tag | A |
| V4 | Replace deprecated `golint` | A |
| V5 | Deterministic version reporting | A |
| V6 | Review numeric/type aliases | A |
| P0-01 | Complete `std/os` permission enforcement | C |
| P0-02 | Gate environment reads | C |
| P0-03 | Fix `file.chdir`/`file.chmod` bypasses | C |
| P0-04 | Fix `open_file`/`create` flag handling | C |
| P0-05 | Make direct builtin calls sandbox-safe | C |
| P0-06 | js/wasm deny-by-default | C |
| P0-07 | Recursive closure `start` crash | D |
| P0-08 | `chan(-1)` must error | D |
| P0-09 | Select send-on-closed panic | D |
| P0-10 | Full bytecode verification | B |
| P0-11 | Bytecode magic + version header | B |
| P0-12 | Harden source/position metadata | B |
| P0-13 | Length-bomb guards | B |
| P1-01 | Literal values/errors | E |
| P1-02 | Compound-assignment LHS once | E |
| P1-03 | Switch tag once | E |
| P1-04 | Select `=` assignment | E |
| P1-05 | Labeled break/continue | E |
| P1-06 | Continue in switch/select | E |
| P1-07 | Goto declaration checks/local zeroing | E |
| P1-08 | Module top-level return/defer | E |
| P1-09 | Blank identifier discard | E |
| P1-10 | Missing language features | E |
| P1-11 | Compile-time type checking | E |
| P1-12 | `%x`/`%X` limits | F/G |
| P1-13 | `%#v`/`%+v` and bad verbs | G |
| P1-14 | Deterministic bytecode | B |
| P1-15 | Dedup Frozen/canonical hash | B |
| P1-16 | Instruction operand bounds | B |
| P1-17 | Path containment | C/E |
| P1-18 | Wait observes context | D |
| P1-19 | Wait timers/overflow | D |
| P1-20 | ShallowClone isolation | D |
| P1-21 | CallFunc closure isolation | D |
| P1-22 | Abort priority | D |
| P1-23 | Bound child errors | D |
| P1-24 | MaxRoutines limit | D |
| P1-25 | Cache channel methods | D |
| P1-26 | Honor stack sizes | F |
| P1-27 | Complete Program.Clone | F |
| P1-28 | Immutable Bytecode() snapshot | F |
| P1-29 | Public MaxBytesLen | F |
| P1-30 | Serialize permissions/limits | F |
| P1-31 | Bytes.BinaryOp per-VM limits | C/F |
| P1-32 | Compile-time host limits | C/F |
| P1-33 | StatWithModules | F |
| P1-34 | Concurrent module registries | F |
| P1-35 | Protected export maps | F |
| P1-36 | Variable error identity | F |
| P1-37 | Fallible variable conversions | F |
| P1-38 | SetImports(nil) semantics | F |
| P1-39 | Deterministic Script.Add | F |
| P1-40 | JSON per-VM limits | C/G |
| P1-41 | JSON number overflow | G |
| P1-42 | JSON valid UTF-8 | G |
| P1-43 | text correctness bugs | G |
| P1-44 | rand input validation | G |
| P1-45 | time fixed-zone offset | G |
| P1-46 | lookup_env shape | G |
| P1-47 | os.exec nil Process | G |
| P1-48 | Source module single execution | F |
| P1-49 | Module registration errors | F |
| P1-50 | module.Func signatures | F |
| P1-51 | Module wrapper metadata | F |
| P1-52 | fmt per-VM limits | C/G |
| P1-53 | base64/hex output limits | C/G |
| P1-54 | os.read_file streaming limit | C/G |
| P1-55 | exec bounded/cancellable | C/G |
| P1-56 | Builtin aggregate alloc counting | C/G |
| P2-01 | Stdlib integration coverage | H |
| P2-02 | Compiled CLI regression tests | H |
| P2-03 | WASM startup races | H |
| P2-04 | Release/cross-platform CI | H |
| P2-05 | Generated stdlib freshness | H |
| P2-06 | Browser/WASM smoke tests | H |
| P2-07 | Deterministic CLI cancellation tests | H |
| P2-08 | Source-module docs generation | H |
| P2-09 | CI vet/wasm, drop golint | H |
| P2-10 | REPL buffered input | H |
| P2-11 | Help to stdout | H |
| P2-12 | splitArgs `--` | H |
| P2-13 | version extra args | H |
| P2-14 | CLI aliases | H |
| P2-15 | Script stdin | H |
| P2-16 | JS argv[0] consistency | H |
| P2-17 | JS message validation | H |
| P2-18 | JS running flag reset | H |
| P2-19 | JS postMessage recover | H |
| P2-20 | JS callback/port leaks | H |
| P2-21 | JS sandbox options | H |
| P2-22 | JS cancel handle | H |
| P2-23 | Missing stdlib modules | G/H |
| P2-24 | Documentation drift | H |
| P2-25 | Web default script | H |
| P2-26 | Ignore syntax artifacts | H |
| P2-27 | Blocking stdlib cancellation | C/G/H |
| P2-28 | VM observability | I/H |
| P2-29 | VM state snapshot | I/H |
| P2-30 | Duplicate free variables | E |
| P3-01 | VM hot-path benchmarks | I |
| P3-02 | Formatter hot paths | I |
| P3-03 | Regex cache | I |
| P3-04 | RemoveDuplicates cost | I |
| P3-05 | Select pooling/reflect cache | I |
| P3-06 | ShallowClone cost | I |
| P3-07 | Generated editor metadata | I |

---

## 9. Final execution checklist

Use this as the master gate before closing the backlog:

- [ ] Gate A complete: V1–V6; `go test ./...`; release build without tags and
      without `-X` metadata flags.
- [ ] Gate B complete: bytecode has magic/version, verifier, safe instruction
      construction, bounded counts, deterministic sorted maps, canonical dedup;
      fuzz tests run.
- [ ] Gate C complete: every privileged `std/os`/`std/sys` path gated; env-read
      and file-stat capabilities; direct builtin calls deny by default; js/wasm
      deny by default; per-VM limits in fmt/base64/hex/json/os paths.
- [ ] Gate D complete: no script-triggered crash (recursive closure, `chan(-1)`,
      select send-on-closed); waits cancel; clones isolate globals/config;
      `CallFunc` isolates closures; abort priority; bounded child errors;
      `MaxRoutines`; channel method cache.
- [ ] Gate E complete: literal values/errors, single-evaluation LHS/tag,
      select assignment, labeled branches, continue-in-switch/select, goto
      safety/local zeroing, module return/defer rules, `_`, tuple assignment,
      trailing commas, full slices, map keys, literal extensions,
      selector type names, compile-time type checking.
- [ ] Gate F complete: stack sizes honored, `Program.Clone` complete,
      immutable `Bytecode()`, `MaxBytesLen`, permissions/limits serialization,
      per-VM bytes limits, compile-time limits, module-aware `Stat`, concurrent
      registries, protected exports, error identity, fallible conversions,
      `SetImports` semantics, deterministic `Script.Add`, single-execution
      modules, safe module registration/wrappers.
- [ ] Gate G complete: JSON limits/overflow/UTF-8, text bugs, rand validation,
      time fixed zones, lookup_env shape, exec nil process, wrapper limits,
      streaming limits, builtin allocation accounting.
- [ ] Gate H complete: integration/stdlib tests, compiled CLI tests, wasm
      startup/smoke tests, release/CI repair, generated freshness, deterministic
      CLI cancellation, source-module docs, CI vet/wasm, REPL/help/splitArgs/
      version/aliases/stdin, JS argv/validation/flag/recover/leaks/options/
      cancel, missing stdlib modules, docs, web sample, gitignore, cancellation
      docs.
- [ ] Gate I complete: benchmarks, formatter/regex/dedup/select/clone
      performance work, generated editor metadata.
- [ ] `go test ./...` green.
- [ ] `go test -race ./...` green (run in background).
- [ ] `GOOS=js GOARCH=wasm go vet ./cmd` and `go build ./...` green.
- [ ] `GOOS=linux GOARCH=386 go build ./...` green.
- [ ] `make test` green (or equivalent gotestsum/race/CLI e2e).
- [ ] `make stdlib` produces no diff; docs link checker green.
- [ ] `git diff --check` clean; no scratch artifacts committed.
- [ ] `IMPROVE.md` removed; `PLAN.md` is the single backlog record.

---

## Appendix A — Suggested test file map

| Area | Suggested tests |
|---|---|
| Permissions/sandbox | `std/os/os_permissions_test.go`, `std/sys/sys_permissions_test.go`, script integration in `stdlib_test.go` |
| Bytecode/verifier | `vm/verify_test.go`, `vm/bytecode_test.go`, `vm/instruction_test.go`, `FuzzBytecodeUnmarshal` |
| Determinism | `vm/bytecode_test.go` (`TestMarshalDeterministic`), `script_test.go` |
| Language/compiler | `vm/parser/parser_test.go`, `vm/compiler_test.go`, `vm/typecheck_test.go` |
| Concurrency | `vm/routinevm_test.go`, `vm/select_test.go`, `vm/chan_test.go`, `vm/vm_test.go` |
| API/lifecycle | `script_test.go`, `variable_test.go`, `info_test.go`, `stdlib_test.go` |
| Stdlib | `std/*/*_test.go` |
| CLI | `cmd/main_test.go` |
| JS/wasm | `cmd/main_js_test.go` (build tag `js && wasm`), `cmd/web` browser harness |
| Docs | `doc/linkcheck_test.go` or a CI script |
| Performance | `vm/bench_test.go`, `std/*` benchmarks |

## Appendix B — Commit/PR template

```
<ID>: <imperative summary>

What changed:
- ...

Behavior/format/API changes:
- ...

Tests:
- go test ./...
- go test -race ./... (if concurrency)
- GOOS=js GOARCH=wasm go vet ./cmd (if cmd/wasm)
- make stdlib diff (if std docs/stdlib)

Acceptance:
- [ ] item checklist
- [ ] no new vet/gofmt issues
- [ ] docs/generated files updated
```

End of plan.





