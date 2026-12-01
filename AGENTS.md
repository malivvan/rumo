# AGENTS.md

Guide for AI agents (and humans) working on the rumo codebase.

## What rumo is

rumo is a secure, lightweight, embeddable scripting language for Go hosts.
The primary goal is a language that **feels a lot like golang without
compromising its scripting-language character**: closures, first-class
functions, maps/arrays/structs, routines and channels, `defer`, `switch`,
`select`, `goto`, type system with compile-time type checking, and a
batteries-included standard library.

The runtime is a **bytecode-interpreted VM** (no JIT, no cgo for the core):
scripts are compiled to portable bytecode once and then executed by the VM.

## Goals

1. **Secure by default.** Untrusted scripts must be safe to run with the
   default configuration: deny-by-default permissions for privileged
   `std/os` operations (`vm.Permissions`, opt-in via
   `UnrestrictedPermissions()`), safe default resource limits
   (`MaxStringLen` / `MaxBytesLen` / `MaxAllocs` / `MaxFrames` / stack).
2. **Embeddable and interruptable.** A script acting as an HTTP handler can
   be compiled to bytecode first and then **cloned / instantiated per
   request** (`Program.Clone()`); the running VM can be interrupted
   (`Abort`, `RunContext` + context cancellation, `routine.stop()`) when
   the request is cancelled, for optimal resource/performance management.
   The VM observes context cancellation from the run loop.
3. **Binary serialization via binco.** Bytecode and program payloads are
   encoded with `github.com/malivvan/binco`; there is no in-tree codec
   package, and ad-hoc `encoding/binary` use for the bytecode format is not
   allowed.
4. **Go-style concurrency.** `go fn(...)` launches routines (goroutine-
   backed child VMs) and `chan(n)` creates channels usable from `select`.
   Channel and routine implementations live in `vm/routine.go`,
   `vm/chan.go` (channels and `select`).
5. **Configurable standard library.** Hosts can compile with a subset of
   the standard library (pick modules via `rumo.GetModuleMap("fmt",
   "json", ...)`) to fine-tune space requirements, and can restrict a
   script to a subset of the available modules for security/sandboxing
   purposes (module maps are per-`Script`/`Program`).
6. **No platform limitations.** Do not impose constraints like wazero's
   "usable speed on 64-bit only". The VM is pure Go and runs everywhere Go
   runs, including `js/wasm` and 32-bit platforms. The `js/wasm` build is
   an ordinary Go wasm binary: it behaves like `GOMAXPROCS=1` - routines
   are in-process goroutines; do **not** reintroduce webworker-based
   concurrency or worker-specific IPC into the VM core.

## Non-goals

- **Not a Go compiler / not Go-compatible.** The syntax is Go-flavoured but
  the semantics are rumo's own (e.g. `stop()`
  instead of cancel, string-keyed maps). Do not chase 100% Go spec
  conformance.
- **No JIT / no native code generation for scripts.** Performance work
  belongs in the bytecode VM.
- **No cross-process or cross-worker object migration.** Channels and VMs
  are single-process objects. `js/wasm` runs a normal single-wasm runtime;
  SharedWorkers may host separate VM instances, but the VM core must not
  grow IPC machinery (a previous webworker attempt was removed for this
  reason).
- **No stable bytecode format guarantees** across releases (see
  `FormatVersion`); bytecode is an optimisation, not a public API.

## Repository layout

- `rumo.go`, `script.go`, `stdlib.go`, `variable.go`, `info.go` - public
  host API (`Script`, `Program`, `Modules`, REPL).
- `vm/` - the interpreter: `parser/` (lexer/parser/AST), `compiler*.go`,
  `bytecode.go` (marshalling/dedup), `verify.go` (bytecode verifier),
  `vm.go` (run loop), `objects.go` / `types.go` (value types), `encoding.go`
  (object codecs), `builtins.go` (builtin table), `routine.go` + `chan.go`
  (concurrency), `module/` (Go-module helpers). Bytecode/object encoding uses
  `github.com/malivvan/binco`.
- `std/` - standard library modules. `stdlib.go` at the repo root is
  **generated**: run `go run ./std` (or `make stdlib`) after adding a
  module under `std/<name>/`; `Func("name(params) (ret) description")`
  strings feed the generated `std/<name>/README.md`. `std/js` is the
  `js/wasm`-only browser interop module (mirrors `syscall/js`); the generator
  intentionally excludes it from `stdlib.go` and it is registered from
  `stdlib_js.go` under the `js && wasm` build tag.
- `cmd/` - CLI (`main.go`) and the js/wasm runtime (`main_js.go`, build
  tag `js && wasm`, plus `cmd/web/` glue: `index.html`, `rumo.js`,
  `worker.js`, and `sw.js` for cross-origin isolation).
- `README.md` - the user guide: language reference, types, operators,
  builtins, standard library. Light and dark logos are stored in `res/`.
- `cmd/README.md` - CLI reference (bundled into the docs bundle as CLI.md).
- `vm/testing/` - `.rumo` fixtures used by tests.

## Build & test

```bash
go test ./...                 # default build
make test                     # gotestsum + race + coverage + e2e CLI run
make lint                     # go vet ./...
make stdlib                   # regenerate stdlib.go + std/*/README.md
make wasm                     # GOOS=js GOARCH=wasm build + web bundle
GOOS=js GOARCH=wasm go vet ./cmd   # quick wasm-target compile check
make cross-quick              # fast portability check (test-compile a few targets)
make cross                    # build included Go targets, test-compile the cross-section
make bench                    # run the benchmarks (BENCH=Fib, BENCH_COUNT=3)
make report             # render the last bench run as a Markdown table
```

`make test` writes an atomic coverage profile to `build/coverage.out`, which CI
uploads to Codecov.

`make cross` builds every package for each included pair in `go tool dist list`;
CI runs those builds in parallel via `make cross-build`. Locally, test files are
compiled (`go test -exec=/bin/true`, never executed) on a cross-section covering
32-bit hosts, Windows, the BSDs and both wasm environments. Android, iOS,
illumos, AIX, DragonFly, Solaris and plan9 are excluded, along with selected
Linux and NetBSD architectures listed in the Makefile. It has
already caught an unaligned 64-bit atomic and an `int`-truncating conversion
that only break where `int` is 32 bits, so run `make cross-quick` after touching
anything that uses `int` for sizes, indices or atomics.

Always run `go test ./...` after touching the VM; run the wasm check after
touching anything used by `cmd/`. Concurrency work must pass
`go test -race ./vm/...`.

## Conventions and cautions

- **Builtin indices are a deterministic table**: all builtins register in
  `builtins.go` `init()`; adding/removing builtins
  changes bytecode indices.
- **Use `vm.VMFromContext(ctx)`** (never forge a context key or panic-cast
  `ctx.Value(...)`); builtin helpers without a VM should degrade gracefully
  (error, `ErrNoVM`, or documented fallback).
- **Respect per-VM limits**: helpers must read limits via
  `vm.ConfigFromContext(ctx)`, not `vm.DefaultConfig`; the run loop
  re-checks string/bytes limits on `OpBinaryOp` results.
- **Keep the VM sandbox intact**: deny-by-default permissions and limits;
  any new privileged stdlib function needs a permission gate.
- **Cycle-safe container operations**: `Equals`/`Copy`/`String` on
  `Array`/`Map`/`StructInstance` must use the visited-set helpers; never
  key visited sets with `uintptr(unsafe.Pointer(...))` - use typed object
  keys.
- **Untrusted bytecode is verified before it runs**: `vm.VerifyBytecode`
  (`vm/verify.go`) checks instruction widths, operand/index ranges, jump
  targets and stack depth on decode and again before `RunCompiled`. Passing
  verification marks the bytecode (`Bytecode.MarkVerified`), and the dispatch
  loop skips its per-instruction static backstop for marked bytecode — which
  includes everything the compiler emits — because re-checking those invariants
  per instruction cost more than the instructions they guard. Bytecode assembled
  by hand stays unmarked and gets the full backstop. Values whose type is only
  known at run time (map keys, iterator operands) are checked where they are
  used, so truncated or crafted bytecode still fails cleanly instead of
  panicking the host.
- **Channels are typed `*Chan`** wrapping a local Go channel. The script
  surface is the operator API: `ch <- v` (send statement), `<-ch` (receive
  expression), `v, ok := <-ch` (two-result receive) and the `close(ch)`
  builtin. There are no send/recv/close methods. `select` accepts only these
  operator forms.
- **Methods are registered on the runtime `UserType`.** `func (r T) Name(...)`
  compiles to an ordinary function whose first parameter is the receiver and is
  registered through the hidden `__method` builtin (appended last in
  `builtins.go`, so no index shifts). The method table
  (`vm/types.go:userMethodTables`) is keyed by the `*UserType` object, not the
  type name, so two programs declaring the same type name never share methods.
  Receivers are always by reference, method/field collisions and duplicate
  methods are compile-time errors, and only struct types may have methods.
- **Typed collections keep their metadata on the container.** `[]T` and
  `map[K]V` are not new object kinds: `*Array` carries `elemType`, `*Map`
  carries `keyType`/`elemType` (unexported, guarded by each container's `mu`;
  read through `ElemType()`/`Types()`, write through `setElemType`/`setTypes`).
  Enforcement lives in `Array.IndexSet`, `Map.IndexSet`, `append`, `splice`,
  array `+` and slicing - if you add another write path, validate through
  `isOfType(elemType, v)` too. Literals and assignments go through the hidden
  `__typed` builtin (`vm/builtins.go`, appended last so no index shifts) and
  `coerceTo`, which adopts a dynamic collection when every element passes.
  Constants encode the metadata strings, which bumped `BytecodeVersion` to 2;
  typed collections are never bytecode constants (build them with `OpArray`/
  `OpMap` plus `__typed`).
- **Docs are generated for std modules** - edit the `Func(...)` signature
  strings in the Go source, not `std/*/README.md` directly.
- **`js` is wasm-only.** Keep `import("js")` unknown outside `js && wasm`
  builds: `stdlib.go` must not import `std/js`, and registration belongs in
  `stdlib_js.go`. The non-wasm `std/js` stub only reports `Available == false`.
- **Release versions come from Git tags.** Tags must be valid `v`-prefixed
  semantic versions. The release workflow validates its triggering tag and
  passes it to the build, which injects it into `rumo.Version()`; untagged
  builds use module build information or report `devel`.

## Host embedding

### Using scripts

Embedding and executing the rumo code in Go is very easy. At a high level,
this process is like:

- create a [Script](https://pkg.go.dev/github.com/malivvan/rumo#Script) instance with
your code,
- _optionally_ add some
[Script Variables](https://pkg.go.dev/github.com/malivvan/rumo#Variable) to Script,
- compile or directly run the script,
- retrieve _output_ values from the
[Program](https://pkg.go.dev/github.com/malivvan/rumo#Program) instance.

The following is an example where a rumo script is compiled and run with no
input/output variables.

```golang
import "github.com/malivvan/rumo"

var code = `
fmt := import("fmt")

reduce := func(seq, fn) {
    s := 0
    for x in seq { fn(x, s) }
    return s
}

fmt.print(reduce([1, 2, 3], func(x, s) { s += x }))
`

func main() {
    s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(code)}), "main.rumo")
    if _, err := s.Run(); err != nil {
        panic(err)
    }
}
```

Here's another example where an input variable is added to the script, and, an
output variable is accessed through
[Variable.Int](https://pkg.go.dev/github.com/malivvan/rumo#Variable.Int) function:

```golang
import (
    "fmt"

    "github.com/malivvan/rumo"
)

func main() {
    s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(`a := b + 20`)}), "main.rumo")

    // define variable 'b'
    _ = s.Add("b", 10)

    // compile the source
    c, err := s.Compile()
    if err != nil {
        panic(err)
    }

    // run the compiled bytecode
    // a compiled bytecode 'c' can be executed multiple times without re-compiling it
    if err := c.Run(); err != nil {
        panic(err)
    }

    // retrieve value of 'a'
    a := c.Get("a")
    fmt.Println(a.Int())           // prints "30"

    // re-run after replacing value of 'b'
    if err := c.Set("b", 20); err != nil {
        panic(err)
    }
    if err := c.Run(); err != nil {
        panic(err)
    }
    fmt.Println(c.Get("a").Int())  // prints "40"
}
```

A variable `b` is defined by the user before compilation using
[Script.Add](https://pkg.go.dev/github.com/malivvan/rumo#Script.Add) function. Then a
compiled bytecode `c` is used to execute the bytecode and get the value of
global variables. In this example, the value of global variable `a` is read
using [Program.Get](https://pkg.go.dev/github.com/malivvan/rumo#Program.Get)
function. See
[documentation](https://pkg.go.dev/github.com/malivvan/rumo#Variable) for the
full list of variable value functions.

Value of the global variables can be replaced using
[Program.Set](https://pkg.go.dev/github.com/malivvan/rumo#Program.Set) function.
But it will return an error if you try to set the value of un-defined global
variables _(e.g. trying to set the value of `x` in the example)_.  

#### Type conversion table

When adding a Variable
_([Script.Add](https://pkg.go.dev/github.com/malivvan/rumo#Script.Add))_, Script
converts Go values into rumo values based on the following conversion table.

| Go Type | Rumo Type | Note |
| :--- |:--- | :--- |
|`nil`| `Undefined` | |
|`string`| `String` | bounded by the script's `MaxStringLen` |
|`int`, `int64`| `Int` | |
|`int8`| `Int8` | |
|`int16`| `Int16` | |
|`uint`, `uint32`| `Uint` | |
|`uint8`, `byte`| `Uint8` | |
|`uint16`| `Uint16` | |
|`uint64`| `Uint64` | |
|`rune` (and `int32`)| `Char` | |
|`float32`| `Float32` | |
|`float64`| `Float64` | |
|`bool`| `Bool` | |
|`[]byte`| `Bytes` | bounded by the script's `MaxBytesLen` |
|`error`| `Error{String}` | uses `error.Error()` as the String value |
|`map[string]Object`| `Map` | |
|`map[string]interface{}`| `Map` | elements converted individually |
|`[]Object`| `Array` | |
|`[]interface{}`| `Array` | elements converted individually |
|`Object`| `Object` | no conversion performed |
|`vm.CallableFunc`| `BuiltinFunction` | |

Any other Go type cannot be converted and makes `Script.Add` return an error.

#### User types

Users can add and use a custom user type in rumo code by implementing
[Object](https://pkg.go.dev/github.com/malivvan/rumo/vm#Object) interface. rumo runtime
will treat the user types in the same way it does to the runtime types with no
performance overhead. See
[Object Types](#custom-object-types) for
more details.

### Sandbox environments

To securely compile and execute _potentially_ unsafe script code, you can use
the following Script functions.

#### Script.SetImports(modules *vm.ModuleMap)

SetImports sets the import modules with corresponding names. Script **does not**
include any modules by default. You can use this function to include the
[standard library](README.md#standard-library).

```golang
s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(`math := import("math"); a := math.abs(-19.84)`) }), "main.rumo")

s.SetImports(rumo.GetModuleMap("math"))
// or, to include all stdlib at once
s.SetImports(rumo.Modules())
```

You can also include a rumo source module with `vm.SourceModule`.

```golang
s := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(`double := import("double"); a := double(20)`) }), "main.rumo")

mods := vm.NewModuleMap()
mods.AddSourceModule("double", []byte(`export func(x) { return x * 2 }`))
s.SetImports(mods)
```

#### Script.SetMaxAllocs(n int64)

SetMaxAllocs sets the maximum number of object allocations. Note this is a
cumulative metric that tracks only the object creations. Set this to a negative
number (e.g. `-1`) if you don't need to limit the number of allocations.

#### Script.SetMaxStringLen / Script.SetMaxBytesLen

Set the maximum string/bytes length for the compiled script. File imports are
resolved through the `fs.FS` passed to `NewScript`; there is no separate
enable-file-import switch.

### Concurrency

A compiled script (`Program`) can be used to run the code multiple
times by a goroutine. If you want to run the compiled script by multiple
goroutine, you should use `Program.Clone` function to make a copy of Compiled
instances.

#### Program.Clone()

Clone creates a new copy of Compiled instance. Cloned copies are safe for
concurrent use by multiple goroutines. 

```golang
for i := 0; i < concurrency; i++ {
    go func(compiled *rumo.Program) {
        // inputs
        _ = compiled.Set("a", rand.Intn(10))
        _ = compiled.Set("b", rand.Intn(10))
        _ = compiled.Set("c", rand.Intn(10))

        if err := compiled.Run(); err != nil {
            panic(err)
        }

        // outputs
        d = compiled.Get("d").Int()
        e = compiled.Get("e").Int()
    }(compiled.Clone()) // Pass the cloned copy of Compiled
}
```

### Compiler and VM

Although it's not recommended, you can directly create and run the rumo
[Compiler](https://pkg.go.dev/github.com/malivvan/rumo/vm#Compiler) and
[VM](https://pkg.go.dev/github.com/malivvan/rumo/vm#VM) for yourself instead of
using Scripts and Script Variables. It's a bit more involved as you have to manage
the symbol tables and global variables between them, but, basically that's what
Script and Script Variable is doing internally.

### Conventions to be aware of

- **Builtin functions compare equal by name.** `vm.BuiltinFunction.Equals`
  is name-based so that bytecode round-trips keep equality. The builtin
  name space is therefore global: host callables must use unique names and
  must not reuse the name of an existing builtin (e.g. `len`).
- **`module.WrapError(nil)` returns `vm.TrueValue`.** stdlib helpers that
  wrap zero-or-one-error Go functions rely on this so scripts can test
  `if file.close() == true`. "No error" is represented as `true`, an
  error as an `error` value.
- **Permissions deny by default.** The zero-value `vm.Permissions` denies
  every privileged `std/os` operation; grant capabilities explicitly or
  via `vm.UnrestrictedPermissions()`.

## Custom object types

### Rumo objects

In rumo, all object types _(both [runtime types](#runtime-object-types) and
[user types](#user-object-types))_ must implement
[Object](https://godoc.org/github.com/malivvan/rumo#Object) interface.

#### Object interface

```golang
TypeName() string
```

TypeName method should return the name of the type. Type names are not directly
used by the runtime _(except when it reports a run-time error)_, but, it is
generally a good idea to keep it short but distinguishable from other types.

```golang
String() string
```

String method should return a string representation of the underlying value.
The value returned by String method will be used whenever string formatting for
the value is required, most commonly when being converted into String value.

```golang
BinaryOp(op token.Token, rhs Object) (res Object, err error)
```

In rumo, a type can overload binary operators
(`+`, `-`, `*`, `/`, `%`, `&`, `|`, `^`, `&^`, `>>`, `<<`, `>`, `>=`; _note
that `<` and `<=` operators are not overloadable as they're simply implemented
by switching left-hand side and right-hand side of `>`/`>=` operator_) by
implementing BinaryOp method. BinaryOp method takes the operator `op` and the
right-hand side object `rhs`, and, should return a resulting value `res`. 

**Error value vs runtime error**

If BinaryOp method returns an error `err` (the second return value), it will be
treated as a run-time error, which will halt the execution (`VM.Run() error`)
and will return the error to the user. All runtime type implementations, for
example, will return an `ErrInvalidOperator` error when the given operator is
not supported by the type.

Alternatively the method can return an `Error` value as its result `res`
(the first return value), which will not halt the runtime and will be treated
like any other values. As a dynamically typed language, the receiver (another
expression or statement) can determine how to translate `Error` value returned
from binary operator expression.

```golang
IsFalsy() bool
```

IsFalsy method should return true if the underlying value is considered to be
[falsy](README.md#objectisfalsy).

```golang
Equals(o Object) bool
```

Equals method should return true if the underlying value is considered to be
equal to the underlying value of another object `o`. When comparing values of
different types, the runtime does not guarantee or force anything, but, it's
generally a good idea to make the result consistent. For example, a custom
integer type may return true when comparing against String value, but, it
should return the same result for the same inputs.

```golang
Copy() Object
```

Copy method should return a _new_ copy of the object. Builtin function `copy`
uses this method to copy values. Default implementation of all runtime types
return a deep-copy values, but, it's not a requirement by the runtime.

```golang
IndexGet(index Object) (value Object, err error)
```

IndexGet should take an index Object and return a result Object or an error for
indexable objects. Indexable is an object that can take an index and return an
object. If a type is indexable, its values support dot selector
(value = object.index) and indexer (value = object[index]) syntax.

If Object is not indexable, ErrNotIndexable should be returned as error. If nil
is returned as value, it will be converted to Undefined value by the runtime.

If `IndexGet` returns an error (`err`), the VM will treat it as a run-time
error and ignore the returned value.

Array and Map implementation forces the type of index Object to be Int and
String respectively, but, it's not a required behavior of the VM. It is
completely okay to take various index types as long as it is consistent.

By convention, Array or Array-like types and Map or Map-like types return
`Undefined` value when the key does not exist. But, again, this is not a
required behavior.

```golang
IndexSet(index, value Object) error
```

IndexSet should take an index Object and a value Object for index assignable
objects. Index assignable is an object that can take an index and a value on
the left-hand side of the assignment statement. If a type is index assignable,
its values support assignment using dot selector (`object.index = value`) and
indexer (`object[index] = value`) in the assignment statements.

If Object is not index assignable, ErrNotIndexAssignable should be returned as
error. If an error is returned, it will be treated as a run-time error.

Array and Map implementation forces the type of index Object to be Int and
String respectively, but, it's not a required behavior of the VM. It is
completely okay to take various index types as long as it is consistent.

##### Callable objects

If the type is Callable, its values can be invoked as if they were functions.
Two functions need to be implemented for Callable objects.

```golang
CanCall() bool
```

CanCall should return whether the Object can be called. When this function
returns true, the Object is considered Callable.

```golang
Call(args ...Object) (ret Object, err error)
```

Call should take an arbitrary number of arguments and return a return value
and/or an error, which the VM will consider as a run-time error.

##### Iterable objects

If a type is iterable, its values can be used in `for-in` statements
(`for key, value in object { ... }`). Two functions need to be implemented
for Iterable Objects

```golang
CanIterate() bool
```

CanIterate should return whether the Object can be Iterated.

```golang
Iterate() Iterator
```

The Iterate method should return another object that implements
[Iterator](https://godoc.org/github.com/malivvan/rumo#Iterator) interface.

#### Iterator interface

```golang
Next() bool
```

Next method should return true if there are more elements to iterate. When used
with `for-in` statements, the compiler uses Key and Value methods to populate
the current element's key (or index) and value from the object that this
iterator represents. The runtime will stop iterating in `for-in` statement
when this method returns false.

```golang
Key() Object
```

Key method should return a key (or an index) Object for the current element of
the underlying object. It should return the same value until Next method is
called again. By convention, iterators for the map or map-like objects returns
the String key, and, iterators for array or array-like objects returns the Int
ndex. But, it's not a requirement by the VM.

```golang
Value() Object
```

Value method should return a value Object for the current element of the
underlying object. It should return the same value until Next method is called
again.

### Runtime object types

These are the basic types the rumo runtime supports out of the box:

- Primitive value types: [Int](https://godoc.org/github.com/malivvan/rumo#Int),
  [String](https://godoc.org/github.com/malivvan/rumo#String),
  [Float](https://godoc.org/github.com/malivvan/rumo#Float),
  [Bool](https://godoc.org/github.com/malivvan/rumo#ArrayIterator),
  [Char](https://godoc.org/github.com/malivvan/rumo#Char),
  [Bytes](https://godoc.org/github.com/malivvan/rumo#Bytes),
  [Time](https://godoc.org/github.com/malivvan/rumo#Time)
- Composite value types: [Array](https://godoc.org/github.com/malivvan/rumo#Array),
  [Map](https://godoc.org/github.com/malivvan/rumo#Map),
- Functions:
  [CompiledFunction](https://godoc.org/github.com/malivvan/rumo#CompiledFunction),
  [BuiltinFunction](https://godoc.org/github.com/malivvan/rumo#BuiltinFunction),
  [UserFunction](https://godoc.org/github.com/malivvan/rumo#UserFunction)
- [Iterators](https://godoc.org/github.com/malivvan/rumo#Iterator):
  [StringIterator](https://godoc.org/github.com/malivvan/rumo#StringIterator),
  [ArrayIterator](https://godoc.org/github.com/malivvan/rumo#ArrayIterator),
  [MapIterator](https://godoc.org/github.com/malivvan/rumo#MapIterator),
- [Error](https://godoc.org/github.com/malivvan/rumo#Error)
- [Undefined](https://godoc.org/github.com/malivvan/rumo#Undefined)
- Other internal objects: [Break](https://godoc.org/github.com/malivvan/rumo#Break),
  [Continue](https://godoc.org/github.com/malivvan/rumo#Continue),
  [ReturnValue](https://godoc.org/github.com/malivvan/rumo#ReturnValue)

See
[Runtime Types](README.md#types)
for more details on these runtime types.

### User object types

Users can easily extend and add their own types by implementing the same
[Object](https://godoc.org/github.com/malivvan/rumo#Object) interface and the
default `ObjectImpl` implementation. rumo runtime will treat them in the
same way as its runtime types with no performance overhead.

Here's an example user type implementation, `StringArray`:

```golang
type StringArray struct {
    rumo.ObjectImpl
    Value []string
}

func (o *StringArray) String() string {
    return strings.Join(o.Value, ", ")
}

func (o *StringArray) BinaryOp(op token.Token, rhs rumo.Object) (rumo.Object, error) {
    if rhs, ok := rhs.(*StringArray); ok {
        switch op {
        case token.Add:
            if len(rhs.Value) == 0 {
                return o, nil
            }
            return &StringArray{Value: append(o.Value, rhs.Value...)}, nil
        }
    }

    return nil, rumo.ErrInvalidOperator
}

func (o *StringArray) IsFalsy() bool {
    return len(o.Value) == 0
}

func (o *StringArray) Equals(x rumo.Object) bool {
    if x, ok := x.(*StringArray); ok {
        if len(o.Value) != len(x.Value) {
            return false
        }

        for i, v := range o.Value {
            if v != x.Value[i] {
                return false
            }
        }

        return true
    }

    return false
}

func (o *StringArray) Copy() rumo.Object {
    return &StringArray{
        Value: append([]string{}, o.Value...),
    }
}

func (o *StringArray) TypeName() string {
    return "string-array"
}
```

You can use a user type via either
[Script.Add](https://godoc.org/github.com/malivvan/rumo#Script.Add) or by directly
manipulating the symbol table and the global variables. Here's an example code
to add `StringArray` to the script:

```golang
// script that uses 'my_list'
s := rumo.NewScript([]byte(`
    print(my_list + "three")
`))

myList := &StringArray{Value: []string{"one", "two"}}
s.Add("my_list", myList)  // add StringArray value 'my_list'
s.Run()                   // prints "one, two, three"
```

It can also implement `IndexGet` and `IndexSet`:

```golang
func (o *StringArray) IndexGet(index rumo.Object) (rumo.Object, error) {
    intIdx, ok := index.(*rumo.Int)
    if ok {
        if intIdx.Value >= 0 && intIdx.Value < int64(len(o.Value)) {
            return &rumo.String{Value: o.Value[intIdx.Value]}, nil
        }

        return nil, rumo.ErrIndexOutOfBounds
    }

    strIdx, ok := index.(*rumo.String)
    if ok {
        for vidx, str := range o.Value {
            if strIdx.Value == str {
                return &rumo.Int{Value: int64(vidx)}, nil
            }
        }

        return rumo.UndefinedValue, nil
    }

    return nil, rumo.ErrInvalidIndexType
}

func (o *StringArray) IndexSet(index, value rumo.Object) error {
    strVal, ok := rumo.ToString(value)
    if !ok {
        return rumo.ErrInvalidIndexValueType
    }

    intIdx, ok := index.(*rumo.Int)
    if ok {
        if intIdx.Value >= 0 && intIdx.Value < int64(len(o.Value)) {
            o.Value[intIdx.Value] = strVal
            return nil
        }

        return rumo.ErrIndexOutOfBounds
    }

    return rumo.ErrInvalidIndexType
}
```

If we implement `CanCall` and `Call`:

```golang
func (o *StringArray) CanCall() bool {
    return true
}

func (o *StringArray) Call(args ...rumo.Object) (ret rumo.Object, err error) {
    if len(args) != 1 {
        return nil, rumo.ErrWrongNumArguments
    }

    s1, ok := rumo.ToString(args[0])
    if !ok {
        return nil, rumo.ErrInvalidArgumentType{
            Name:     "first",
            Expected: "string",
            Found:    args[0].TypeName(),
        }
    }

    for i, v := range o.Value {
        if v == s1 {
            return &rumo.Int{Value: int64(i)}, nil
        }
    }

    return rumo.UndefinedValue, nil
}
```

Then it can be "invoked":

```golang
s := rumo.NewScript([]byte(`
    print(my_list("two"))
`))

myList := &StringArray{Value: []string{"one", "two", "three"}}
s.Add("my_list", myList)  // add StringArray value 'my_list'
s.Run()                   // prints "1" (index of "two")
```

We can also make `StringArray` iterable:

```golang
func (o *StringArray) CanIterate() bool {
    return true
}

func (o *StringArray) Iterate() rumo.Iterator {
    return &StringArrayIterator{
        strArr: o,
    }
}

type StringArrayIterator struct {
    rumo.ObjectImpl
    strArr *StringArray
    idx    int
}

func (i *StringArrayIterator) TypeName() string {
    return "string-array-iterator"
}

func (i *StringArrayIterator) Next() bool {
    i.idx++
    return i.idx <= len(i.strArr.Value)
}

func (i *StringArrayIterator) Key() rumo.Object {
    return &rumo.Int{Value: int64(i.idx - 1)}
}

func (i *StringArrayIterator) Value() rumo.Object {
    return &rumo.String{Value: i.strArr.Value[i.idx-1]}
}
```

#### ObjectImpl

ObjectImpl represents a default Object Implementation. To defined a new value
type, one can embed ObjectImpl in their type declarations to avoid implementing
all non-significant methods. TypeName() and String() methods still need to be
implemented.
