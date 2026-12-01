<picture>
 <source media="(prefers-color-scheme: dark)" srcset="res/logo-dark.png">
 <img alt="rumo logo" src="res/logo-light.png" width="600" style="display:block; margin:0 0 12px 0;">
</picture>

[![CI](https://github.com/malivvan/rumo/actions/workflows/ci.yml/badge.svg)](https://github.com/malivvan/rumo/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/malivvan/rumo.svg)](https://pkg.go.dev/github.com/malivvan/rumo) [![codecov](https://codecov.io/gh/malivvan/rumo/branch/master/graph/badge.svg)](https://codecov.io/gh/malivvan/rumo) [![Release](https://img.shields.io/github/v/release/malivvan/rumo.svg?sort=semver)](https://github.com/malivvan/rumo/releases/latest) [![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

rumo is a lightweight, embeddable scripting language for Go. It compiles
Go-flavoured source to portable bytecode and runs it in a pure Go virtual
machine, with routines and channels for concurrent scripts.

- **Embeddable** Compile a script to portable bytecode once, then run a clone per
  request, per tenant or per goroutine.
- **Sandboxed** Every privileged `os`/`sys` operation is denied unless the
  host grants it, and allocation/recursion budgets are enforced by the VM rather
  than trusted to the script.
- **Go-like** Closures, named functions, arrays/maps/structs, routines (`go`),
  channels and `select`, `defer`, `switch`, `goto`, tuple assignment, `range`
  loops, channel operators and imports. Type declarations get compile-time
  *structural* checks (names and signatures must be well formed) plus
  *runtime* checks (typed `var`s and function wrappers validate values).
- **Pure Go** No cgo and no JIT, so the same VM runs on `js/wasm` and 32-bit
  targets.
- **TinyGo** The VM and standard library compile with TinyGo for small binaries
  and WebAssembly. One Linux/amd64 build with TinyGo 0.44.0 produced a `728K`
  binary after compression with UPX 5.2.1.

## Contents

- [Install](#install)
- [Quick start](#quick-start)
- [Embedding package](#embedding-package)
- [Language guide](#language-guide)
- [Standard library](#standard-library)
- [Sandbox and limits](#sandbox-and-limits)
- [Browser playground](#browser-playground)
- [Building and testing](#building-and-testing)
- [Documentation](#documentation)
- [Credits](#credits)

## Install

Build the CLI from a repository checkout:

```bash
go build -o rumo ./cmd
```

Alternatively, download a prebuilt CLI from the
[latest release](https://github.com/malivvan/rumo/releases/latest).
To use rumo as a library, add it to your Go module with
`go get github.com/malivvan/rumo`. The required Go version is specified in
[`go.mod`](go.mod).

## Quick start

### Running a script from Go

```golang
package main

import (
	"fmt"

	"github.com/malivvan/rumo"
)

func main() {
	src := `
each := func(seq, fn) {
	for x in seq { fn(x) }
}

sum := 0
mul := 1
each([a, b, c, d], func(x) {
	sum += x
	mul *= x
})`

	script := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(src)}), "main.rumo")
	for _, name := range []string{"a", "b", "c", "d"} {
		if err := script.Add(name, 0); err != nil {
			panic(err)
		}
	}

	program, err := script.Compile()
	if err != nil {
		panic(err)
	}

	// Compile once, instantiate per run; clones are independent.
	instance := program.Clone()
	for name, value := range map[string]int{"a": 1, "b": 9, "c": 8, "d": 4} {
		if err := instance.Set(name, value); err != nil {
			panic(err)
		}
	}

	if err := instance.Run(); err != nil {
		panic(err)
	}

	fmt.Println(instance.Get("sum").Int(), instance.Get("mul").Int()) // 22 288
}
```

### Running a script from the command line

```bash
# From a repository checkout:
go build -o rumo ./cmd

./rumo script.rumo            # run a source or compiled file
./rumo run script.rumo -- a b # run with script arguments
./rumo build script.rumo out  # compile to bytecode
./rumo info out               # inspect a compiled file
./rumo repl                   # start a REPL
./rumo version                # print the version
```

The full command reference lives in [cmd/README.md](cmd/README.md).
Release builds take their version from a `v`-prefixed semantic-version Git tag;
untagged builds report the module version when available, or `devel`.

## Embedding package

`NewScript` reads an entrypoint and its relative imports from an `fs.FS`.
Use `rumo.MapFS` for in-memory sources, or pass an `fs.FS` provided by your
application. Passing `nil` uses the local filesystem as described in the
[`NewScript` documentation](https://pkg.go.dev/github.com/malivvan/rumo#NewScript).

Add host values with `Script.Add`, then call `Compile` once. For concurrent
requests, use `Program.Clone` to create an independent instance per request,
set its inputs with `Set`, and read its outputs with `Get`. Use
`Program.RunContext(ctx)` to cancel an execution when its context expires.
The [Go API reference](https://pkg.go.dev/github.com/malivvan/rumo) documents
the supported host-value conversions and execution methods.

Scripts have no standard library imports by default. Allow only the modules
they need before compiling:

```go
script.SetImports(rumo.GetModuleMap("fmt", "json"))
// For trusted scripts that need every standard module:
// script.SetImports(rumo.Modules())
```

`Program.Marshal` and `Program.Unmarshal` support saving and loading compiled
programs. Bytecode is versioned and is not guaranteed to be compatible across
rumo releases; rebuild it from source when upgrading. Deserialization verifies
bytecode before execution. Permissions are not granted by a serialized program:
the host must explicitly configure them after loading.

## Language guide

### Basics

```golang
fmt := import("fmt")

func double(x) { return x * 2 } // named function declaration
fmt.println(double(21))        // 42

square := func(x) { return x * x } // closures still work
fmt.println(square(6))             // 36
```

A named function is a value like any other: it can be assigned, passed around
and called recursively, and it may be declared inside another function body.
A body may call a function declared later in the same file (mutual recursion).

### Values and types

Everything in rumo is a value, and every value has a type. `type_name(x)` reports
it at run time.

| Constructor | `type_name` | Backing Go type | Notes |
|:--|:--|:--|:--|
| `byte(x)` | `byte` | `byte` | Printed as a signed 8-bit integer. |
| `int8(x)`, `int16(x)`, `int32(x)` | `int8`, `int16`, `int32` | same | |
| `uint8(x)`, `uint16(x)` | `uint8`, `uint16` | same | |
| `uint64(x)` | `uint64` | `uint64` | |
| `int(x)`, `int64(x)` | `int` | `int64` | Default integer type. |
| `uint(x)` | `uint` | `uint32` | |
| `float32(x)` | `float32` | `float32` | |
| `float(x)`, `float64(x)`, `double(x)` | `float64` | `float64` | Literals like `1.5` are `float64`. |
| `bool(x)` | `bool` | `bool` | |
| `char(x)`, `rune(x)` | `char` | `rune` | A Unicode code point. |
| `string(x)` | `string` | `string` | Immutable. |
| `bytes(x)`, `bytes(n)` | `bytes` | `[]byte` | `bytes(n)` allocates n zero bytes. |
| `array(x)` | `array` | `[]Object` | |
| `map(x)` | `map` | `map[string]Object` | Keys are always strings. |
| `error(x)` | `error` | wrapped value | Payload available as `err.value`. |
| - | `chan` | channel object | Created with `chan([size])`. |
| - | `compiled-function` | script function | Functions and closures. |
| - | `builtin-function:<name>` | Go function | Builtins exposed to scripts. |
| `undefined` | `undefined` | singleton | Also returned by functions with no result. |

Conversions never fail hard: an impossible conversion yields `undefined`, or the
optional fallback (`int(x, 0)`). A value is **falsy** when it is numeric zero,
`NaN`, `false`, an empty string/bytes/array/map, or always for `error` and
`undefined`; everything else is truthy.

Type predicates: `is_int`, `is_int8`, `is_int16`, `is_int32`, `is_int64`,
`is_uint`, `is_uint8`, `is_uint16`, `is_uint32`, `is_uint64`, `is_byte`,
`is_float` (either float width), `is_float32`, `is_float64`, `is_double`,
`is_string`, `is_bool`, `is_char`, `is_rune`, `is_bytes`, `is_array`, `is_map`,
`is_error`, `is_undefined`, `is_function`, `is_callable`, `is_iterable`.

### Variables and scope

`:=` declares a variable in the current scope; `=` assigns to an existing one.
Values may change type, unlike Go. A multi-name `:=` follows Go's rule: at
least one name must be new in the current block, and the other names are
assigned (re-validated if they have a declared type). For example,
`x := 1; x, y := 2, 3` sets `x` and declares `y`, while `x := 1; x := 2` is an
error. The `_` placeholder never counts as a new name.

```golang
a := "foo"      // global
func() {
	b := 52     // local to this function
	a = "bar"   // assigns the global
	b := true   // shadows the outer b in this block
}()
a = 123         // now an int
```

`var` declares a variable, optionally with a type annotation. A declared type
is enforced at run time: the initial value and every later assignment must
match it.

```golang
var x                 // undefined
var n int             // 0
var s string          // ""
var count int = 10    // validated against int
var total = 10        // untyped (same as :=)
var a, b int = 1, 2   // names share the declared type
var f func(int) int = func(v) { return v * 2 } // typed function variable
f(21)                 // 42
f("x")                // runtime type error

n = "no"              // runtime type error: want int
```

Function variables are checked on every call: argument types, arity and the
declared result type are all enforced. Grouped declarations are supported:

```golang
var (
	x int
	y = 2
	z
)
```

Grouped `import ( ... )` remains unavailable: `import ( "x" )` is the
expression form; use one `import "x"` per module.

A `const` declaration binds a name to a value evaluated at compile time. An
initializer is required; it may be a literal, another `const`, or a unary or
binary combination of those (no `iota`, no typed constants, and no function
calls). Constants cannot be reassigned: `=`, `:=` (in the same block), compound
assignment and `++`/`--` are compile errors. Defining a new variable that
shadows a constant in an inner block is allowed.

```golang
const answer = 40 + 2
const (
	hello = "a" + "b"
	two   = 1 + 1
)
```

### Structs and type declarations

`type` declares a struct, a typed function signature, or a named value type:

```golang
type Point struct { x, y int }
type Handler func(int) int
type MyInt int

p := Point(1, 2)       // constructor: positional, zero-fills
q := Point{x: 1}       // literal form; y takes its zero value
p.x                    // 1
p == q                 // false (y differs)
```

Struct literals may be **keyed** (`Point{x: 1}`; omitted fields are
zero-filled) or **positional** (`Point{1, 2}`; every field must be supplied,
as in Go). Mixing the two forms is a parse error. The constructor call
`Point(1)` keeps its positional zero-filling. Unknown fields and field type
mismatches are errors. Struct instances are mutable (`p.x = 3`), compare by
value, and iterate as `(field, value)` pairs.

### Methods

Struct types may declare methods. The receiver is an implicit first parameter:

```golang
type Counter struct { n int }

func (c Counter) inc() { c.n += 1 }
func (c Counter) add(n int) int { return c.n + n }

c := Counter{n: 0}
c.inc()
c.add(2)               // 3
f := c.add             // method value: captures this receiver
f(10)                  // 13
```

- Methods exist **only for struct types**. The receiver type must be declared
  before the method, and a method name may not collide with a field of the same
  type; both are compile-time errors.
- The receiver is always **by reference**: `c.inc()` mutates the same
  `Counter` the caller holds. There is no `*T` receiver form and no
  value-receiver copy.
- Methods belong to the exact declared type. Another type with the same name
  has no methods, and named value types (`type MyInt int`) declare no methods.
- A method value (`f := c.add`) captures the receiver by reference, so later
  mutations through the same instance are visible through `f`.
- There are no method expressions (`Counter.add`), no embedding promotion and no
  interfaces.

### Typed collections

Go-shaped collection syntax is available with **runtime** element enforcement:

```golang
xs := []int{1, 2, 3}              // typed array literal
ys := []int{}                     // empty typed array
m  := map[string]int{a: 1}        // typed map literal (keys are strings)
var zs []int                       // zero value: empty typed array
var mm map[string]float            // zero value: empty typed map
type Names []string                // named collection type
type Row struct { xs []int }       // typed struct field

func first(xs []int) int { return xs[0] }
```

The backing values are ordinary arrays and maps; the declared element type is
metadata on the container, checked whenever elements are written:

| Path | Behaviour |
|:--|:--|
| literal construction | `[]int{1, "x"}` is a runtime error |
| index assignment | `xs[0] = "x"` on a `[]int` is a runtime error |
| `append` / `splice` / `+` | inserted elements are validated; the result stays typed |
| `xs[i:j]` and `copy(xs)` | the slice/copy stays typed |
| typed `var` / parameter / field | a dynamic collection is **adopted** if every element passes, otherwise rejected |

Notes:

- A typed collection can be built from a dynamic one by assignment
  (`var xs []int = [1, 2]`); the same object is adopted, so aliases share it.
- Element types nest (`[][]int`, `map[string][]int`).
- Map keys must be `string`; `map[int]V` is a compile error.
- Named collection types are value aliases: `Names(["a"])` and `Names{"a"}`
  construct one, `var n Names` is an empty typed array, and `type_name` still
  reports `array` / `map`.
- `type_name`/`format` keep reporting `array`/`map`; the element type appears
  only in error messages.

### Operators

| Category | Operators |
|:--|:--|
| Arithmetic | `+` `-` `*` `/` `%` |
| Comparison | `==` `!=` `<` `<=` `>` `>=` |
| Logical | `&&` `\|\|` `!` |
| Bitwise | `&` `\|` `^` `&^` `<<` `>>` `^` (unary complement) |
| Assignment | `=` `:=` `+=` `-=` `*=` `/=` `%=` `&=` `\|=` `^=` `&^=` `<<=` `>>=` |
| Increment | `++` `--` (statements, not expressions) |
| Conditional | `cond ? a : b` |
| Access | `.` selector, `[]` indexer, `[:]` slice |

Precedence, strongest first: `* / % << >> & &^`, then `+ - | ^`, then
`== != < <= > >=`, then `&&`, then `||`; unary operators bind tightest and the
ternary operator loosest.

Rules worth knowing:

- Arithmetic stays within the operand type and wraps (`uint8(1) - uint8(2)` is
  `255`); integer widths never mix implicitly (`int + int8` is an error), while
  `int` and a float may mix (result `float64`).
- Division or modulo by zero is a runtime error; `%` is integer-only.
- Equality is type-strict: `1 == 1.0` and `'a' == 97` are `false`. Ordering does
  coerce int/float and char/int. Arrays and maps compare by value (cycle-safe).
- `+` concatenates two strings, two arrays or two bytes values; mixing a string
  with another type is an error.
- Indexing out of range, a negative index or a missing key yields `undefined`; a
  string must be indexed with an int; map literals require string keys.
- `error` values are always falsy; `undefined == undefined` is `true`.

### Control flow

```golang
if x < 0 { /* ... */ } else if x == 0 { /* ... */ } else { /* ... */ }

for i := 0; i < 10; i++ { /* ... */ }
for x < 10 { /* ... */ }
for { break }

for v in [1, 2, 3] { /* value */ }
for i, v in [1, 2, 3] { /* index, value */ }
for k, v in {a: 1} { /* key, value */ }

for i, v := range [1, 2, 3] { /* index, value */ }
for i := range [1, 2, 3] { /* index only */ }
for range [1, 2, 3] { /* discard both */ }
for k, v = range m { /* reassign existing variables */ }
```

`range` iterates arrays, strings, maps, structs, ranges built with `range(...)`
and any other iterable value. The difference from `in` matters: a single
`for v in xs` variable receives the **value**, while a single
`for i := range xs` variable receives the **key**. Use `for i, v := range xs`
for both. Loop variables are captured by reference, as in `for ... in`.

`switch` auto-breaks each case, accepts an optional init statement and tag, and
supports `fallthrough` as the last statement of a non-final case:

```golang
switch n := len(items); {
case n == 0: out = "empty"
case n < 10: out = "small"
default:     out = "big"
}
```

`select` waits on channel operations, with method-style cases and an optional
non-blocking `default`:

```golang
select {
case v := <-ch:      // value (undefined when the channel is closed)
case v, ok := <-ch:  // value plus a "still open" flag
case ch <- value:    // send
case <-ch:           // receive and discard
default:             // runs when nothing else is ready
}
```

Case expressions are evaluated once, in order, before a case is chosen; ready
cases are picked pseudo-randomly. `break` exits the select, `continue` targets
the enclosing loop, and `fallthrough` is rejected.

`defer` schedules a call for when the function returns, running LIFO:

```golang
f := func() {
	defer fmt.println("second")
	defer fmt.println("first")
}
```

Arguments are evaluated when `defer` executes, the return value is fixed before
defers run, and the deferred expression must be a function call. `defer` and
`return` are rejected at module top level.

### Routines

`go fn(args...)` launches the call in a child VM and returns a handle:

```golang
r := go work(42)
r.wait(5)    // wait up to 5s; true when it finished
r.result()   // value, or an error value if it failed
r.stop()     // abort the routine and its descendants
```

A routine works on its own copy of globals and captured variables, so writes
inside it never race with the parent; use channels to communicate. `stop()` may
also be called inside the routine, and aborting a parent aborts its children.

The routine handle object is a deliberate language feature: `go` always returns
this object (with `wait`, `result` and `stop`) rather than a channel or a bare
call. It is kept independently of the channel API.

Functions return at most one value. Like the routine handle, single-return
functions are an intentional language feature - rumo has no Go-style multiple
return values; use an array, map or struct to return several values.

### Channels

```golang
ch := chan(8)      // buffered; chan() is unbuffered
ch <- "hello"      // send; blocks while the buffer is full
v := <-ch          // receive; blocks while the buffer is empty
v, ok := <-ch      // receive plus an "open" flag (false once closed)
close(ch)          // close the channel
```

Channels expose only this operator API; there are no `send`/`recv`/`close`
methods. Sending on a closed channel is a runtime error, receiving from a
closed channel returns `undefined`, and closing twice is an error. Because a
closed channel also yields `undefined`, use the two-result receive to tell a
genuine `undefined` from a closed channel. Channels are single-process objects:
they never cross a process or worker boundary.

### Modules

A module is a script that returns a value with `export`; `import` runs it and
yields that value:

```golang
// sum.rumo
base := 5
export func(x) { return x + base }
```

```golang
fmt := import("fmt")
sum := import("./sum")
fmt.println(sum(10)) // 15
```

Go-style import declarations bind the module value to a variable named after
the module (or an explicit alias):

```golang
import "fmt"
import "path/to/sum"   // binds `sum`
import s "path/to/sum" // binds `s`
fmt.println(s(10))     // 15
```

`import("fmt")` loads a standard-library module instead. Relative imports resolve
against the importing file, and paths escaping the script root are rejected.
Grouped imports are not supported because `import ( "x" )` is the expression
form. `export` at the top level of the main module is ignored, and exported
values are immutable.

### JavaScript interop (js/wasm only)

On `js/wasm` builds (the browser playground and any host compiled for
`js/wasm`), `import("js")` exposes the browser's JavaScript environment. It
mirrors Go's `syscall/js`: JS values are `js-value` objects, and callbacks are
created with `js.func_of` and released with `.release()`. On every other target
the module does not exist and the import fails.

```golang
js := import("js")

console := js.global().get("console")
console.call("log", "hello from rumo")

button := js.global().get("document").call("getElementById", "go")
click := js.func_of(func(this, event) {
	console.call("log", "clicked")
})
button.call("addEventListener", "click", click)
```

A `js-value` resolves reserved names (`get`, `set`, `call`, `invoke`, `new`,
`index`, `length`, `string`, `float`, `int`, `bytes`, `is_*`, `equals`,
`release`, ...) to methods; every other name reads or writes a JS property.
`js.value_of(x)` converts rumo values (`bool`, numbers, `string`, `bytes`,
arrays, maps, errors and callables) to JS. Callback arguments arrive as
`js-value` wrappers; rumo callback results are converted back to JS. JS numbers
are `float64`, so integers above 2^53 lose precision. Callbacks must be
released when no longer needed. The module has full browser access; hosts can
omit or restrict it with `Script.SetImports`/`GetModuleMap`.

### Comments

Line comments start with `//`, block comments are wrapped in `/* ... */`.

### Builtins

| Group | Builtins |
|:--|:--|
| Collections | `len`, `cap`, `copy`, `append`, `delete`, `splice` |
| Conversions | `string`, `int`, `int8`, `int16`, `int32`, `int64`, `uint`, `uint8`, `uint16`, `uint64`, `byte`, `bool`, `float`, `float32`, `float64`, `double`, `char`, `rune`, `bytes`, `error`, `array`, `map` |
| Predicates | the `is_*` functions listed under [values and types](#values-and-types) |
| Formatting | `format`, `type_name` |
| Runtime | `range`, `args`, `stop`, `chan` |
| Mutability | `freeze`, `melt`, `is_frozen` |

`append` and `splice` return or mutate arrays, `delete` removes map keys, `range`
builds an iterable range object, `args` exposes the script arguments, and
`freeze`/`melt` toggle immutability of arrays and maps. `cap` reports an
array/string/bytes length or a channel's buffer capacity (arrays expose no
spare capacity). `copy(x)` copies the value; `make` is not provided - create
channels with `chan(n)`.

### Format verbs

`format(verb, args...)` and the `fmt` module use Go-style verbs:

| Verbs | Meaning |
|:--|:--|
| `%v` `%T` `%%` | default value, Go-style type name, literal percent |
| `%t` | boolean |
| `%b` `%c` `%d` `%o` `%O` `%q` `%x` `%X` `%U` | integer bases, character, quoted, unicode |
| `%e` `%E` `%f` `%F` `%g` `%G` | float notations |
| `%s` `%q` `%x` `%X` | string and bytes |

Width and precision (`%8.2f`, `%-6s`, `%.3s`) and the flags `+ - # 0` and a space
are supported; a width beyond the VM's format limit is an error rather than a
huge allocation.

### Embedded files

`//embed` bakes files into the bytecode at compile time; no file I/O happens at
run time. The placeholder on the right-hand side selects the result type:

| Placeholder | Result |
|:--|:--|
| `""` | one file as a string |
| `bytes("")` | one file as bytes |
| `{}` | many files as a map of strings |
| `bytes({})` | many files as a map of bytes |

```golang
//embed templates/*.html
pages := {}
```

Patterns are globs relative to the source file's directory (recursive `**` is not
supported); map keys use forward slashes. Absolute paths, unmatched patterns and
a multi-file match for a single-file placeholder are compile-time errors.

### Differences from Go

rumo deliberately borrows Go's syntax without copying its semantics. It supports
structs, named functions, `var`, routines (`go`), channels and `select`,
`switch`, `goto`, `defer`, tuple assignment and variadics - to the extent
described above - but is not a Go compiler and does not support Go pointers,
imaginary values, `panic`, or type assertions.

Differences worth knowing for the newer syntax:

- **Type checking is not static.** `type` and `var` annotations are checked
  structurally at compile time and enforced against values at run time. There
  is no Go-style static analysis of value flow.
- **`for i := range xs` binds the key**, while `for v in xs` binds the value.
  Loop variables are captured by reference (no Go 1.22 per-iteration copies).
- **Channel operators.** Channels use `ch <- v`, `<-ch`, `v, ok := <-ch` and
  the `close(ch)` builtin; there are no send/recv/close methods. `ch <- v` is a
  statement and discards no result; `<-ch` yields `undefined` on a closed
  channel; use `v, ok := <-ch` for the open/closed flag. Sending on a closed
  channel is a runtime error.
- **Routines and return values.** `go` returns a routine handle object with
  `wait`, `result` and `stop`, and ordinary functions return at most one value.
  Both are deliberate features: there is no Go-style multiple-return form and no
  `go`-statement-without-a-handle variant. The only sanctioned two-value results
  are the comma-ok forms `v, ok := m[k]` and `v, ok := <-ch` (a two-position
  channel range is not a comma-ok form; see `range`).
- **Strings mix rune and byte views.** Indexing (`s[i]`) and iteration use
  **rune** positions, while `len(s)` and slicing use **bytes**. For `"éa"`,
  `s[0]` is `'é'`, `s[1]` is `'a'`, but `len(s)` is `3` and `s[0:2]` is `"é"`.
- **Concurrency is not Go's shared-memory model.** `go` returns a routine
  handle; child routines isolate captured/global state; channels and
  `stop()`/context cancellation are the interoperability surface.
- **Struct literals support both forms.** Keyed literals zero-fill omitted
  fields; positional literals must supply every field. Keyed and positional
  elements cannot be mixed in one literal.
- **Receivers are always by reference.** `func (c Counter) inc()` mutates the
  caller's value; there is no `*T` form and no value-receiver copy. Methods are
  supported on struct types only, must follow their type declaration, and
  methods, method expressions, embedding promotion and interfaces do not exist
  beyond that.
- **Typed collections are checked at run time, not statically.** `[]T` and
  `map[K]V` annotate and validate the existing arrays and maps rather than
  creating Go slice/map values: no copying on assignment, no zero-value
  semantics beyond an empty typed container, and map keys are always strings.
  Assigning a dynamic collection to a typed variable adopts it (the same object
  keeps the element type). See [Typed collections](#typed-collections).
- **`import "x"` binds through the module map** (or the script filesystem),
  using the last path component as the name. It does not implement Go package
  paths, and grouped imports are not supported.
- **Collection helpers differ.** `cap` reports an array/string/bytes length
  (or a channel's buffer capacity); `copy(x)` deep-copies a value rather than
  copying between slices like Go's `copy(dst, src)`; there is no `make`.
- **`const` is a restricted compile-time binding.** There is no `iota` and no
  typed constants; initializers are folded from literals, other constants and
  unary/binary operators only (integer arithmetic is Go's normal 64-bit
  arithmetic, not arbitrary precision).
- **Struct literals in control-clause conditions** need parentheses
  (`if x == (Point{x: 1}) { ... }`); they work directly in init statements
  (`if p := Point{x: 1}; p.x > 0 { ... }`).

## Standard library

Each module ships with its own reference next to the code:

- [`os`](std/os/README.md) - files, processes, environment
- [`text`](std/text/README.md) - regular expressions and string helpers
- [`math`](std/math/README.md) - constants and mathematical functions
- [`time`](std/time/README.md) - clocks, durations and formatting
- [`rand`](std/rand/README.md) - cryptographically secure randomness
- [`fmt`](std/fmt/README.md) - printing and formatting
- [`json`](std/json/README.md) - JSON encoding and decoding
- [`enum`](std/enum/README.md) - iterable helpers (`each`, `map`, `filter`, ...)
- [`hex`](std/hex/README.md), [`base`](std/base/README.md) - hex and Base64 encodings
- [`sort`](std/sort/README.md) - sorting and binary search
- [`hash`](std/hash/README.md) - digests and HMAC
- [`url`](std/url/README.md), [`path`](std/path/README.md) - escaping and paths
- [`sys`](std/sys/README.md) - OS and runtime information
- [`js`](std/js/README.md) - browser JavaScript interop (**js/wasm only**)

The host controls which modules a script can import with `Script.SetImports`.
Use `rumo.GetModuleMap(...)` to select modules, or `rumo.Modules()` to expose
the complete standard library.

## Sandbox and limits

Scripts are untrusted until the host says otherwise:

- **Permissions.** The zero `vm.Permissions` denies file read/write/stat,
  environment read/write, `chdir`, process execution and `os.exit`. Grant all of
  them with `SetPermissions(vm.UnrestrictedPermissions())`, or build a narrower
  set field by field.
- **Limits.** `SetMaxAllocs`, `SetMaxStringLen` and `SetMaxBytesLen`, plus
  `MaxRoutines`, `MaxFrames` and the stack size in `vm.Config`, bound what a
  script can allocate and how deep it can recurse.
- **Interruption.** `Program.RunContext` and `routine.stop()` abort a running
  script; the VM checks for cancellation between instructions.
- **Isolation.** `Program.Clone()` gives each instance its own globals and
  execution configuration, so one compiled program can serve concurrent
  requests. Configure separate streams on each clone when needed.

The source filesystem passed to `NewScript` is also a trust boundary: source
imports and `//embed` read from it at compile time. Provide only the files
scripts should be able to access; runtime permissions for `std/os` do not
restrict the host-provided source filesystem.

## Browser playground

The [browser playground](https://malivvan.github.io/rumo/) runs rumo in
`js/wasm`. Select an example to load it into the editor (replacing its current
contents), run source or bytecode, and inspect routines and the shared
filesystem. Finished routines remain in the monitor until **clear routines**
is clicked. The deployed playground displays the release tag it was built from.

To run it locally, use `make serve` and open the URL it prints. The bundled
service worker enables cross-origin isolation and `SharedArrayBuffer` on HTTPS
or localhost; the first visit may reload the page. It controls only the
playground directory. Script routines run as in-process Go goroutines; workers
host VM instances rather than moving script objects between workers. Tabs using
the same playground build share its in-memory filesystem and routine monitor;
tabs on different builds use separate workers.

## Building and testing

```bash
make test        # gotestsum + race + coverage + CLI end-to-end
make lint        # gofmt check, go vet, golangci-lint when installed
make stdlib      # regenerate stdlib.go and std/*/README.md
make build       # build the CLI and SBOM in build/
make release     # cross-compile every release target
make cross       # build included Go targets, test-compile a cross-section
make bench       # run the benchmarks (BENCH=Fib, BENCH_COUNT=3, BENCH_TIME=1s)
make report      # render the last bench run as a Markdown table
make wasm        # js/wasm runtime plus the browser bundle in build/web/
make serve       # build then serve build/web/ locally
make docs        # assemble the documentation bundle
make fmt         # gofmt the tree
```

`make test` writes `build/coverage.out`. CI runs the same race and coverage
checks and uploads its coverage profile to Codecov on pushes.

`make cross` builds every package for every
included pair in `go tool dist list`, then compiles — never runs — the test files
on a cross-section covering 32-bit hosts, Windows, the BSDs
and both wasm environments. Android, iOS, illumos, AIX, DragonFly, Solaris and
plan9 are excluded, along with selected Linux and NetBSD architectures (listed
in the Makefile). CI builds those targets in parallel without test-compilation;
`make cross-quick` runs the fast test-compile subset for a local check.

The benchmarks in `bench_test.go` are the workloads the other Go-embeddable
interpreters publish, so their numbers can be read next to tengo's rather than
only against rumo's own history: recursive `fib(35)`, tail-recursive `fibt(35)`,
a million-step loop, a closure, array access, routine starts, channel round
trips, and the compile versus compile-once/run-many split. `make report`
renders the capture as a table of ns/op, µs/op, ops/sec, B/op and allocs/op, so
throughput and allocation pressure are visible next to raw latency. CI writes
that table to the job summary for non-tag runs, and every release body carries it.

Pushing a release tag runs the release and GitHub Pages deployment in parallel
after the required checks pass. Pages can therefore deploy even if release
publication fails. Configure the repository's Pages source as **GitHub Actions**;
the `github-pages` environment must allow deployments from release tags (for
example, a `v*` tag rule). Regular commits do not deploy Pages.

## Documentation

- [Go API reference](https://pkg.go.dev/github.com/malivvan/rumo)
- [CLI reference](cmd/README.md)
- [Standard library](#standard-library) - one `README.md` per module under `std/`
- [Developer guide](AGENTS.md) - host embedding, custom object types, sandbox
  conventions, and repository layout

## Credits

rumo continues [github.com/d5/tengo](https://github.com/d5/tengo) from
[pull request #330](https://github.com/d5/tengo/pull/330), which added Go
routines and channels. Thanks to [d5](https://github.com/d5/) for the tengo
language and to [Bai-Yingjie](https://github.com/Bai-Yingjie) for the foundation
of the concurrency implementation and its tests.
