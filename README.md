<picture>
 <source media="(prefers-color-scheme: light)" srcset="doc/img/logo.png">
  <source media="(prefers-color-scheme: dark)" srcset="doc/img/logo_dark.png">
 <img alt="rumo logo" src="doc/img/logo.png" width="600" style="margin-bottom:-50px; padding: 10px 0 -50px 5px;">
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

- [Language overview](doc/INDEX.md) and [operators](doc/OPERATORS.md)
- [Types](doc/TYPES.md), [builtins](doc/BUILTINS.md), [objects](doc/OBJECTS.md)
- [Routines](doc/ROUTINE.md), [channels](doc/CHAN.md), [select](doc/SELECT.md), [defer](doc/DEFER.md)
- [Host interop and sandboxing](doc/INTEROP.md), [embedding files](doc/EMBED.md)
- [Standard library](doc/INDEX.md#std-library)
- [CLI](doc/CLI.md)

## Building

```bash
make test       # run tests (writes build/coverage.out)
make install    # install build/test tools
make build      # build for current platform
make release    # build for all platforms
make stdlib     # regenerate stdlib.go and doc/STD-*.md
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
