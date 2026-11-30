---
title: interop
---


## Table of Contents

- [Using Scripts](#using-scripts)
  - [Type Conversion Table](#type-conversion-table)
  - [User Types](#user-types)
- [Sandbox Environments](#sandbox-environments)
- [Concurrency](#concurrency)
- [Compiler and VM](#compiler-and-vm)
- [Conventions to be aware of](#conventions-to-be-aware-of)

## Using Scripts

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

### Type Conversion Table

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

### User Types

Users can add and use a custom user type in rumo code by implementing
[Object](https://pkg.go.dev/github.com/malivvan/rumo/vm#Object) interface. rumo runtime
will treat the user types in the same way it does to the runtime types with no
performance overhead. See
[Object Types](OBJECTS.md) for
more details.

## Sandbox Environments

To securely compile and execute _potentially_ unsafe script code, you can use
the following Script functions.

### Script.SetImports(modules *vm.ModuleMap)

SetImports sets the import modules with corresponding names. Script **does not**
include any modules by default. You can use this function to include the
[standard library](../README.md#standard-library).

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

### Script.SetMaxAllocs(n int64)

SetMaxAllocs sets the maximum number of object allocations. Note this is a
cumulative metric that tracks only the object creations. Set this to a negative
number (e.g. `-1`) if you don't need to limit the number of allocations.

### Script.SetMaxStringLen / Script.SetMaxBytesLen

Set the maximum string/bytes length for the compiled script. File imports are
resolved through the `fs.FS` passed to `NewScript`; there is no separate
enable-file-import switch.

## Concurrency

A compiled script (`Program`) can be used to run the code multiple
times by a goroutine. If you want to run the compiled script by multiple
goroutine, you should use `Program.Clone` function to make a copy of Compiled
instances.

### Program.Clone()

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

## Compiler and VM

Although it's not recommended, you can directly create and run the rumo
[Compiler](https://pkg.go.dev/github.com/malivvan/rumo/vm#Compiler) and
[VM](https://pkg.go.dev/github.com/malivvan/rumo/vm#VM) for yourself instead of
using Scripts and Script Variables. It's a bit more involved as you have to manage
the symbol tables and global variables between them, but, basically that's what
Script and Script Variable is doing internally.

## Conventions to be aware of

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
