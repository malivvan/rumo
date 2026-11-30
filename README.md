<picture>
 <source media="(prefers-color-scheme: light)" srcset="doc/img/logo.png">
  <source media="(prefers-color-scheme: dark)" srcset="doc/img/logo_dark.png">
 <img alt="rumo logo" src="doc/img/logo.png" width="600" style="display:block; margin:0 0 12px 0;">
</picture>

[![test](https://github.com/malivvan/rumo/workflows/test/badge.svg)](https://github.com/malivvan/rumo/actions/workflows/test.yml) [![codecov](https://codecov.io/gh/malivvan/rumo/branch/master/graph/badge.svg)](https://codecov.io/gh/malivvan/rumo) [![Release](https://img.shields.io/github/v/release/malivvan/rumo.svg?sort=semver)](https://github.com/malivvan/rumo/releases/latest) [![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

rumo is a small, fast and secure scripting language for Go supporting routines and channels.

- **Embeddable.** Compile a script to portable bytecode once, then clone and run
  an instance per request, per tenant, or per goroutine.
- **Secure by default.** Privileged `os`/`sys` operations are deny-by-default
  and path/limit budgets are enforced by the VM, not by the script.
- **Go-flavoured.** Closures, first-class functions, arrays/maps/structs,
  routines (`start`), channels and `select`, `defer`, `switch`, `goto`, tuple
  assignment and a compile-time type checker.
- **Pure Go.** No cgo, no JIT; the same VM runs on `js/wasm` and 32-bit targets.

## Install

```bash
go get github.com/malivvan/rumo
```

## Usage

### Embedding a script

```golang
package main

import (
	"fmt"

	"github.com/malivvan/rumo"
)

func main() {
	// script code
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

	// create a new script instance
	script := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(src)}), "main.rumo")

	// add variables with default values
	_ = script.Add("a", 0)
	_ = script.Add("b", 0)
	_ = script.Add("c", 0)
	_ = script.Add("d", 0)

	// compile script to program
	program, err := script.Compile()
	if err != nil {
		panic(err)
	}

	// clone a new instance of the program and set values
	instance := program.Clone()
	_ = instance.Set("a", 1)
	_ = instance.Set("b", 9)
	_ = instance.Set("c", 8)
	_ = instance.Set("d", 4)

	// run the instance
	if err := instance.Run(); err != nil {
		panic(err)
	}

	// retrieve variable values
	sum := instance.Get("sum")
	mul := instance.Get("mul")
	fmt.Println(sum, mul) // "22 288"
}
```

### Command line

The repository ships a small CLI in `cmd/`:

```bash
go build -o rumo ./cmd

./rumo script.rumo            # run a source or compiled file
./rumo run script.rumo -- a b # run with script args
./rumo build script.rumo out  # compile to bytecode
./rumo info out               # inspect a compiled file
./rumo repl                   # start a REPL
./rumo version                # print the version
```

See [doc/CLI.md](doc/CLI.md) for the full command reference.

## Language

### Basics

```golang
fmt := import("fmt")

each := func(seq, fn) {
	for x in seq { fn(x) }
}

sum := func(init, seq) {
	each(seq, func(x) { init += x })
	return init
}

fmt.println(sum(0, [1, 2, 3]))   // "6"
fmt.println(sum("", [1, 2, 3]))  // "123"
```

### Values and value types

In rumo, everything is a value, and, all values are associated with a type.

```golang
19 + 84               // int values
"aomame" + `kawa`     // string values
-9.22 + 1e10          // float values
true || false         // bool values
'九' > '9'             // char values
[1, false, "foo"]     // array value
{a: 12.34, b: "bar"}  // map value
func() { /*...*/ }    // function value
```

#### Error values

In rumo, an error can be represented using "error" typed values. An error
value is created using `error` expression, and, it must have an underlying
value. The underlying value of an error value can be access using `.value`
selector.  

```golang
err1 := error("oops")    // error with string value
err2 := error(1+2+3)     // error with int value
if is_error(err1) {      // 'is_error' builtin function
  err_val := err1.value  // get underlying value
}  
```

#### Undefined values

In rumo, an "undefined" value can be used to represent an unexpected or
non-existing value:  

- A function that does not return a value explicitly considered to return
`undefined` value.
- Indexer or selector on composite value types may return `undefined` if the
key or index does not exist.  
- Type conversion builtin functions without a default value will return
`undefined` if conversion fails.

```golang
a := func() { b := 4 }()    // a == undefined
b := [1, 2, 3][10]          // b == undefined
c := {a: "foo"}["b"]        // c == undefined
d := int("foo")             // d == undefined
```

#### Array values

In rumo, array is an ordered list of values of any types. Elements of an array
can be accessed using indexer `[]`.

```golang
[1, 2, 3][0]       // == 1
[1, 2, 3][2]       // == 3
[1, 2, 3][3]       // == undefined

["foo", "bar", [1, 2, 3]]   // ok: array with an array element
```

#### Map values

In rumo, map is a set of key-value pairs where key is string and the value is
of any value types. Value of a map can be accessed using indexer `[]` or
selector '.' operators.

```golang
m := { a: 1, b: false, c: "foo" }
m["b"]                                // == false
m.c                                   // == "foo"
m.x                                   // == undefined

{a: [1,2,3], b: {c: "foo", d: "bar"}} // ok: map with an array element and a map element  
```  

#### Function values

In rumo, function is a callable value with a number of function arguments and
a return value. Just like any other values, functions can be passed into or
returned from another function.

```golang
my_func := func(arg1, arg2) {
  return arg1 + arg2
}

adder := func(base) {
  return func(x) { return base + x }  // capturing 'base'
}
add5 := adder(5)
nine := add5(4)    // == 9
```

Unlike Go, rumo does not have declarations. So the following code is illegal:

```golang
func my_func(arg1, arg2) {  // illegal
  return arg1 + arg2
}
```

rumo also supports variadic functions/closures:

```golang
variadic := func (a, b, ...c) {
  return [a, b, c]
}
variadic(1, 2, 3, 4) // [1, 2, [3, 4]]

variadicClosure := func(a) {
  return func(b, ...c) {
    return [a, b, c]
  }
}
variadicClosure(1)(2, 3, 4) // [1, 2, [3, 4]]
```

Only the last parameter can be variadic. The following code is also illegal:

```golang
// illegal, because a is variadic and is not the last parameter
illegal := func(a..., b) { /*... */ }
```

When calling a function, the number of passing arguments must match that of
function definition.

```golang
f := func(a, b) {}
f(1, 2, 3) // Runtime Error: wrong number of arguments: want=2, got=3
```

Like Go, you can use ellipsis `...` to pass array-type value as its last parameter:

```golang
f1 := func(a, b, c) { return a + b + c }
f1([1, 2, 3]...)    // => 6
f1(1, [2, 3]...)    // => 6
f1(1, 2, [3]...)    // => 6
f1([1, 2]...)       // Runtime Error: wrong number of arguments: want=3, got=2

f2 := func(a, ...b) {}
f2(1)               // valid; a = 1, b = []
f2(1, 2)            // valid; a = 1, b = [2]
f2(1, 2, 3)         // valid; a = 1, b = [2, 3]
f2([1, 2, 3]...)    // valid; a = 1, b = [2, 3]
```

### Variables and scopes

A value can be assigned to a variable using assignment operator `:=` and `=`.

- `:=` operator defines a new variable in the scope and assigns a value.
- `=` operator assigns a new value to an existing variable in the scope.

Variables are defined either in global scope (defined outside function) or in
local scope (defined inside function).

```golang
a := "foo"      // define 'a' in global scope

func() {        // function scope A
  b := 52       // define 'b' in function scope A
  
  func() {      // function scope B
    c := 19.84  // define 'c' in function scope B

    a = "bee"   // ok: assign new value to 'a' from global scope
    b = 20      // ok: assign new value to 'b' from function scope A

    b := true   // ok: define new 'b' in function scope B
                //     (shadowing 'b' from function scope A)
  }
  
  a = "bar"     // ok: assigne new value to 'a' from global scope
  b = 10        // ok: assigne new value to 'b'
  a := -100     // ok: define new 'a' in function scope A
                //     (shadowing 'a' from global scope)
  
  c = -9.1      // illegal: 'c' is not defined
  b := [1, 2]   // illegal: 'b' is already defined in the same scope
}

b = 25          // illegal: 'b' is not defined
a := {d: 2}     // illegal: 'a' is already defined in the same scope
```

Unlike Go, a variable can be assigned a value of different types.

```golang
a := 123        // assigned    'int'
a = "123"       // re-assigned 'string'
a = [1, 2, 3]   // re-assigned 'array'
```

### Type conversions

Although the type is not directly specified in rumo, one can use type
conversion
[builtin functions](doc/BUILTINS.md)
to convert between value types.

```golang
s1 := string(1984)    // "1984"
i2 := int("-999")     // -999
f3 := float(-51)      // -51.0
b4 := bool(1)         // true
c5 := char("X")       // 'X'
```

See [Operators](doc/OPERATORS.md)
for more details on type coercions.

### Operators

#### Unary operators

| Operator | Usage | Types |
| :---: | :---: | :---: |
| `+`   | same as `0 + x` | int, float |
| `-`   | same as `0 - x` | int, float |
| `!`   | logical NOT | all types* |
| `^`   | bitwise complement | int |

_In rumo, all values can be either
[truthy or falsy](doc/TYPES.md#objectisfalsy)._

#### Binary operators

| Operator | Usage | Types |
| :---: | :---: | :---: |
| `==` | equal | all types |
| `!=` | not equal | all types |
| `&&` | logical AND | all types |
| `\|\|` | logical OR | all types |
| `+`   | add/concat | int, float, string, char, array |
| `-`   | subtract | int, float, char |
| `*`   | multiply | int, float |
| `/`   | divide | int, float |
| `&`   | bitwise AND | int |
| `\|`   | bitwise OR | int |
| `^`   | bitwise XOR | int |
| `&^`   | bitclear (AND NOT) | int |
| `<<`   | shift left | int |
| `>>`   | shift right | int |
| `<`   | less than | int, float, char, string |
| `<=`   | less than or equal to | int, float, char, string |
| `>`   | greater than | int, float, char, string |
| `>=`   | greater than or equal to | int, float, char, string |

_See [Operators](doc/OPERATORS.md)
for more details._

#### Ternary operator

rumo has a ternary conditional operator `(condition expression) ? (true expression) : (false expression)`.

```golang
a := true ? 1 : -1    // a == 1

min := func(a, b) {
  return a < b ? a : b
}
b := min(5, 10)      // b == 5
```

#### Assignment and increment operators

| Operator | Usage |
| :---: | :---: |
| `+=` | `(lhs) = (lhs) + (rhs)` |
| `-=` | `(lhs) = (lhs) - (rhs)` |
| `*=` | `(lhs) = (lhs) * (rhs)` |
| `/=` | `(lhs) = (lhs) / (rhs)` |
| `%=` | `(lhs) = (lhs) % (rhs)` |
| `&=` | `(lhs) = (lhs) & (rhs)` |
| `\|=` | `(lhs) = (lhs) \| (rhs)` |
| `&^=` | `(lhs) = (lhs) &^ (rhs)` |
| `^=` | `(lhs) = (lhs) ^ (rhs)` |
| `<<=` | `(lhs) = (lhs) << (rhs)` |
| `>>=` | `(lhs) = (lhs) >> (rhs)` |
| `++` | `(lhs) = (lhs) + 1` |
| `--` | `(lhs) = (lhs) - 1` |

#### Operator precedence

Unary operators have the highest precedence, and, ternary operator has the
lowest precedence. There are five precedence levels for binary operators.
Multiplication operators bind strongest, followed by addition operators,
comparison operators, `&&` (logical AND), and finally `||` (logical OR):

| Precedence | Operator |
| :---: | :---: |
| 5 | `*`  `/`  `%`  `<<`  `>>`  `&`  `&^` |
| 4 | `+`  `-`  `\|`  `^` |
| 3 | `==`  `!=`  `<`  `<=`  `>`  `>=` |
| 2 | `&&` |
| 1 | `\|\|` |

Like Go, `++` and `--` operators form statements, not expressions, they fall
outside the operator hierarchy.

#### Selector and indexer

One can use selector (`.`) and indexer (`[]`) operators to read or write
elements of composite types (array, map, string, bytes).

```golang
["one", "two", "three"][1]  // == "two"

m := {
  a: 1,
  b: [2, 3, 4],
  c: func() { return 10 }
}
m.a              // == 1
m["b"][1]        // == 3
m.c()            // == 10
m.x = 5          // add 'x' to map 'm'
m["b"][5]        // == undefined
m["b"][5].d      // == undefined
m.b[5] = 0       // == undefined
m.x.y.z          // == undefined
```

Like Go, one can use slice operator `[:]` for sequence value types such as
array, string, bytes.

```golang
a := [1, 2, 3, 4, 5][1:3]    // == [2, 3]
b := [1, 2, 3, 4, 5][3:]     // == [4, 5]
c := [1, 2, 3, 4, 5][:3]     // == [1, 2, 3]
d := "hello world"[2:10]     // == "llo worl"
c := [1, 2, 3, 4, 5][-1:10]  // == [1, 2, 3, 4, 5]
```

**Note: Keywords cannot be used as selectors.**

```golang
a := {in: true} // Parse Error: expected map key, found 'in'
a.func = ""     // Parse Error: expected selector, found 'func'
```

Use double quotes and indexer to use keywords with maps.

```golang
a := {"in": true}
a["func"] = ""
```

### Statements

#### If statement

"If" statement is very similar to Go.

```golang
if a < 0 {
  // execute if 'a' is negative
} else if a == 0 {
  // execute if 'a' is zero
} else {
  // execute if 'a' is positive
}
```

Like Go, the condition expression may be preceded by a simple statement,
which executes before the expression is evaluated.

```golang
if a := foo(); a < 0 {
  // execute if 'a' is negative
}
```

#### For statement

"For" statement is very similar to Go.

```golang
// for (init); (condition); (post) {}
for a:=0; a<10; a++ {
  // ...
}

// for (condition) {}
for a < 10 {
  // ...
}

// for {}
for {
  // ...
}
```

#### For-in statement

"For-In" statement is new in rumo. It's similar to Go's `for range` statement.
"For-In" statement can iterate any iterable value types (array, map, bytes,
string, undefined).  

```golang
for v in [1, 2, 3] {          // array: element
  // 'v' is value
}
for i, v in [1, 2, 3] {       // array: index and element
  // 'i' is index
  // 'v' is value  
}
for k, v in {k1: 1, k2: 2} {  // map: key and value
  // 'k' is key
  // 'v' is value
}
```

### Modules

Module is the basic compilation unit in rumo. A module can import another
module using `import` expression.

Main module:

```golang
sum := import("./sum")  // load module from a local file
fmt.print(sum(10))      // module function
```

Another module in `sum.rumo` file:

```golang
base := 5

export func(x) {
  return x + base
}
```

In rumo, modules are very similar to functions.

- `import` expression loads the module code and execute it like a function.
- Module should return a value using `export` statement.
  - Module can return `export` a value of any types: int, map, function, etc.
  - `export` in a module is like `return` in a function: it stops execution and
  return a value to the importing code.
  - `export`-ed values are always immutable.
  - If the module does not have any `export` statement, `import` expression
  simply returns `undefined`. _(Just like the function that has no `return`.)_  
  - Note that `export` statement is completely ignored and not evaluated if
  the code is executed as a main module.  

Also, you can use `import` expression to load the
[standard library](#standard-library) as
well.

```golang
math := import("math")
a := math.abs(-19.84)  // == 19.84
```

### Comments

Like Go, rumo supports line comments (`//...`) and block comments
(`/* ... */`).

```golang
/*
  multi-line block comments
*/

a := 5    // line comments
```

### Routines

```golang
v := 0

f1 := func(a, b) { v = 10; return a + b }
f2 := func(a, b, c) { v = 11; return a + b + c }

rvm1 := start f1(1, 2)
rvm2 := start f2(1, 2, 5)

fmt.println(rvm1.result()) // 3
fmt.println(rvm2.result()) // 8
fmt.println(v)             // 10 or 11
```

A routine is a child VM with its own copy of globals and captured variables, so
writes inside a routine do not race with the parent. Use channels to communicate.

### Channels

```golang
unbufferedChan := chan()
bufferedChan := chan(128)

// Send blocks while the channel is full.
bufferedChan.send("hello")        // send string
bufferedChan.send(55)             // send int
bufferedChan.send([66, chan(1)])  // channel in channel

// Receive blocks while the channel is empty.
obj := bufferedChan.recv()

unbufferedChan.close()
bufferedChan.close()
```

Sending on a closed channel returns an error value; receiving from a closed
channel returns `undefined`. Double close is also an error.

### Routines and channels

```golang
fmt := import("fmt")
time := import("time")

reqChan := chan(8)
repChan := chan(8)

client := func(interval) {
	reqChan.send("hello")
	for i := 0; true; i++ {
		fmt.println(repChan.recv())
		time.sleep(interval * time.second)
		reqChan.send(i)
	}
}

server := func() {
	for {
		req := reqChan.recv()
		if req == "hello" {
			fmt.println(req)
			repChan.send("world")
		} else {
			repChan.send(req + 100)
		}
	}
}

rClient := start client(2)
rServer := start server()

if ok := rClient.wait(5); !ok {
	rClient.stop()
}
rServer.stop()

// output:
// hello
// world
// 100
// 101
```

### Differences from Go

rumo uses Go-like syntax but is not Go-compatible. It has structs, channels,
routines (`start`), switch/select, goto, defer, tuple assignment, and variadic
functions, but it does not have Go's declaration syntax, imaginary values,
Go pointers, panic, or type assertions.

## Standard library

- [`os`](std/os/README.md): platform-independent interface to operating system functionality.
- [`text`](std/text/README.md): regular expressions, string conversion, and manipulation
- [`math`](std/math/README.md): mathematical constants and functions
- [`time`](std/time/README.md): time-related functions
- [`rand`](std/rand/README.md): random functions
- [`fmt`](std/fmt/README.md): formatting functions
- [`json`](std/json/README.md): JSON functions
- [`enum`](std/enum/README.md): enumeration functions
- [`hex`](std/hex/README.md): hex encoding and decoding functions
- [`base64`](std/base64/README.md): base64 encoding and decoding functions
- [`crand`](std/crand/README.md): cryptographic randomness
- [`sort`](std/sort/README.md): sorting helpers
- [`hash`](std/hash/README.md): cryptographic digests and HMAC
- [`url`](std/url/README.md): URL escaping helpers
- [`path`](std/path/README.md): slash-separated path helpers
- [`sys`](std/sys/README.md): operating-system and runtime information

## Sandbox and limits

Scripts are untrusted by default:

- **Permissions.** `vm.Permissions` starts with every capability denied: no file
  read/write/stat, no environment read/write, no `chdir`, no process execution
  and no `os.exit`. Grant capabilities for trusted scripts with
  `script.SetPermissions(vm.UnrestrictedPermissions())`, or build a narrower set
  from `vm.Permissions{...}`.
- **Resource limits.** `SetMaxAllocs`, `SetMaxStringLen` and `SetMaxBytesLen`
  (plus `MaxRoutines`/`MaxFrames`/stack size in `vm.Config`) bound what a script
  can allocate and how deep it can recurse.
- **Interruption.** `Program.RunContext` and `routine.stop()` abort a running
  script; the VM observes context cancellation between instructions.
- **Isolation.** `Program.Clone()` gives every instance its own globals, streams
  and limits, so one compiled program can safely serve concurrent requests.

## Documentation

- [Operators](doc/OPERATORS.md)
- [Types](doc/TYPES.md), [builtins](doc/BUILTINS.md), [objects](doc/OBJECTS.md)
- [Routines](doc/ROUTINE.md), [channels](doc/CHAN.md), [select](doc/SELECT.md), [defer](doc/DEFER.md)
- [Host interop and sandboxing](doc/INTEROP.md), [embedding files](doc/EMBED.md)
- [Standard library](#standard-library)
- [CLI](doc/CLI.md)

## Building

```bash
make test       # run tests (writes build/coverage.out)
make install    # install build/test tools
make build      # build for current platform
make release    # build for all platforms
make stdlib     # regenerate stdlib.go and std/*/README.md
make js         # build the js/wasm runtime + browser bundle into build/web/
make serve/js   # build and serve the js/wasm runtime at http://localhost:8080
make lint       # run go vet
```

The `js/wasm` target produces a plain Go webassembly binary that runs in the
browser like any other Go wasm module (GOMAXPROCS=1 semantics): script routines
are in-process goroutines, and the bundled page hosts the runtime in a worker.
Load `build/web/index.html` through any static file server and use the `rumo`
JavaScript API to run scripts in the browser.

## Fork / Credits

This is a continuation of the [github.com/d5/tengo](https://github.com/d5/tengo)
project starting at [pull request #330](https://github.com/d5/tengo/pull/330)
implementing go routines and channels. Special thanks goes to
[d5](https://github.com/d5/) for his work on the tengo language and
[Bai-Yingjie](https://github.com/Bai-Yingjie) for implementing the foundation of
concurrency while retaining the original tests of the project.
