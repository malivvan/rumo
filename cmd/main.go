//go:build !js

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/malivvan/rumo"
)

func main() {
	os.Exit(execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func execute(args []string, in io.Reader, out, errOut io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, args, in, out, errOut)
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		rumo.RunREPL(ctx, stdin, stdout, stderr, rumo.AllModuleNames())
		return 0
	}

	switch args[0] {
	case "-h", "--help", "help":
		usage(stdout)
		return 0
	case "version":
		if len(args) != 1 {
			_, _ = fmt.Fprintln(stderr, "usage: rumo version")
			return 1
		}
		_, _ = fmt.Fprintln(stdout, rumo.Version())
		return 0
	case "repl":
		rumo.RunREPL(ctx, stdin, stdout, stderr, rumo.AllModuleNames())
		return 0
	case "run":
		if len(args) < 2 {
			_, _ = fmt.Fprintln(stderr, "usage: rumo run <input_file> [-- args...]")
			return 1
		}
		file, scriptArgs := splitArgs(args[1:])
		return runFile(ctx, file, scriptArgs, stdin, stdout, stderr)
	case "build", "compile":
		switch len(args) {
		case 2:
			return buildFile(args[1], "", stdout, stderr)
		case 3:
			return buildFile(args[1], args[2], stdout, stderr)
		default:
			_, _ = fmt.Fprintln(stderr, "usage: rumo build <input_file> [output_file]")
			return 1
		}
	case "info", "stat":
		if len(args) < 2 {
			_, _ = fmt.Fprintln(stderr, "usage: rumo info <compiled_file>")
			return 1
		}
		return infoFile(args[1], stdout, stderr)
	case "-o":
		if len(args) != 3 {
			_, _ = fmt.Fprintln(stderr, "usage: rumo -o <output_file> <input_file>")
			return 1
		}
		return buildFile(args[2], args[1], stdout, stderr)
	default:
		file, scriptArgs := splitArgs(args)
		return runFile(ctx, file, scriptArgs, stdin, stdout, stderr)
	}
}

func usage(out io.Writer) {
	_, _ = fmt.Fprintf(out, `usage: %s [command] [args...]

With no command, starts the REPL.
  rumo <file> [-- args...]        run a source or compiled file
  rumo run <file> [-- args...]    run a source or compiled file
  rumo build <file> [output]      compile a source file (alias: compile)
  rumo -o <output> <file>         compile a source file to output
  rumo info <compiled_file>       show compiled-file metadata (alias: stat)
  rumo repl                       start the REPL
  rumo version                    print the version
`, os.Args[0])
}

func runFile(ctx context.Context, inputFile string, scriptArgs []string, stdin io.Reader, stdout, errOut io.Writer) int {
	data, err := os.ReadFile(inputFile)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error reading input file %s: %s\n", inputFile, err.Error())
		return 1
	}

	// Build the args list: [scriptName, scriptArgs...]
	args := append([]string{inputFile}, scriptArgs...)

	// Compile or decode to a Program rather than using the run-this-file
	// helpers: the Program carries the injected streams, so script output
	// goes to stdout instead of the process's os.Stdout.
	var program *rumo.Program
	if bytes.HasPrefix(data, []byte(rumo.Magic)) {
		program = &rumo.Program{}
		if err := program.UnmarshalWithModules(data, rumo.Modules()); err != nil {
			_, _ = fmt.Fprintf(errOut, "Error running %s: %s\n", inputFile, err.Error())
			return 1
		}
	} else {
		script := rumo.NewScript(nil, inputFile)
		script.SetImports(rumo.Modules())
		compiled, err := script.Compile()
		if err != nil {
			_, _ = fmt.Fprintf(errOut, "Error: %s: %s\n", inputFile, err.Error())
			return 1
		}
		program = compiled
	}

	program.SetArgs(args)
	program.SetStdin(stdin)
	program.SetStdout(stdout)
	if err := program.RunContext(ctx); err != nil {
		_, _ = fmt.Fprintf(errOut, "Error: %s: %s\n", inputFile, err.Error())
		return 1
	}
	return 0
}

// splitArgs separates [file, ...rest] into (file, scriptArgs). If "--" is present,
// everything after it becomes scriptArgs. Otherwise all remaining args after the
// file are treated as script args.
func splitArgs(args []string) (file string, scriptArgs []string) {
	if len(args) == 0 {
		return "", nil
	}
	i := 0
	if args[0] == "--" {
		i++
	}
	if i >= len(args) {
		return "", nil
	}
	file = args[i]
	rest := args[i+1:]
	for j, a := range rest {
		if a == "--" {
			return file, rest[j+1:]
		}
	}
	return file, rest
}

func buildFile(inputFile, outputFile string, out, errOut io.Writer) int {
	if outputFile == "" {
		outputFile = basename(inputFile) + ".out"
	}

	if err := rumo.CompileOnly(inputFile, outputFile); err != nil {
		_, _ = fmt.Fprintf(errOut, "Error compiling %s: %s\n", inputFile, err.Error())
		return 1
	}

	_, _ = fmt.Fprintf(out, "Compiled %s to %s\n", inputFile, outputFile)
	return 0
}

func infoFile(path string, out, errOut io.Writer) int {
	info, err := rumo.Stat(path)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error: %s\n", err.Error())
		return 1
	}
	_, _ = fmt.Fprint(out, info)
	return 0
}

func basename(s string) string {
	s = filepath.Base(s)
	n := strings.LastIndexByte(s, '.')
	if n > 0 {
		return s[:n]
	}
	return s
}
