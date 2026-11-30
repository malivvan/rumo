# rumo CLI

rumo is designed as an embedding script language for Go, but it also ships with a small CLI in `cmd/` for running source files, running compiled bytecode, building compiled bytecode files, and starting a REPL.

## Building the CLI

This repository currently exposes the CLI from `./cmd`, so the most reliable way to install or build a `rumo` binary is:

```bash
go build -o rumo ./cmd
# or
make build
```

`make build` writes the binary to `build/rumo` (`build/rumo.exe` on Windows)
alongside its SBOM. It requires `uuidgen` and `cyclonedx-gomod`; install the
Go tool with `make install/build`.

If you want it on your `PATH`:

```bash
go build -o /usr/local/bin/rumo ./cmd
```

Or, you can download the precompiled binaries from
[the latest release](https://github.com/malivvan/rumo/releases/latest).

## Commands

```bash
rumo <file> [-- args...]
rumo run <file> [-- args...]
rumo build <file> [output_file]   # alias: compile
rumo -o <output_file> <file>
rumo info <compiled_file>         # alias: stat
rumo repl
rumo version
rumo help
```

- `rumo <file>` runs either a `.rumo` source file or compiled rumo bytecode file.
- `rumo run <file>` does the same explicitly.
- `rumo build <file> [output_file]` compiles a source file into rumo bytecode
  (alias: `rumo compile`).
- `rumo -o <output_file> <file>` is a shorthand for choosing the build output file.
- `rumo info <file>` prints metadata for a compiled file (alias: `rumo stat`).
- `rumo version` prints the release version without its `v` prefix. Untagged
  builds use Go module build information when available, or print `devel`.
- `rumo repl` starts the REPL explicitly.
- Running `rumo` with no arguments also starts the REPL.

## Compiling and Executing rumo Code

You can directly execute rumo source code:

```bash
rumo myapp.rumo
# equivalent to
rumo run myapp.rumo
```

You can also compile the code into a rumo bytecode file and execute it later:

```bash
rumo build myapp.rumo myapp.out
rumo myapp.out
```

The `-o` shorthand is also supported:

```bash
rumo -o myapp.out myapp.rumo
rumo myapp.out
```

## Resolving Relative Import Paths

`import("./helper")` is resolved relative to the file that contains the import,
not relative to the process working directory. The CLI enables file imports, and
imports that escape the entrypoint's root directory are rejected, so a script
cannot read files outside the tree it was started from.

## Rumo REPL

You can run the rumo [REPL](https://en.wikipedia.org/wiki/Read%E2%80%93eval%E2%80%93print_loop)
by running `rumo` with no arguments.

```bash
rumo
```

## Inspecting compiled files

`rumo info <file>` (alias `stat`) reports the bytecode format version, body
size, checksum, required modules, source files, and embedded files. Script
arguments after the file (or after `--`) are forwarded to `args()`:

```bash
rumo run script.rumo -- one two
```
