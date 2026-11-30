package os

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
)

// vmCtx returns a context backed by a VM with the given permissions, limits,
// args and stdin, so helpers that read VM state (args/stdin/limits) can be
// exercised the same way a script would.
func vmCtx(t *testing.T, perms vm.Permissions, cfg *vm.Config, args []string, stdin string) context.Context {
	t.Helper()
	if cfg == nil {
		cfg = &vm.Config{}
	}
	cfg.Permissions = perms
	v := vm.NewVM(context.Background(), &vm.Bytecode{MainFunction: &vm.CompiledFunction{}}, nil, cfg)
	v.Args = args
	if stdin != "" {
		v.In = strings.NewReader(stdin)
	}
	return v.Context()
}

func str(s string) vm.Object { return &vm.String{Value: s} }

// isErrorObject reports whether o is the error value produced by
// module.WrapError for a failed syscall.
func isErrorObject(o vm.Object) bool {
	_, ok := o.(*vm.Error)
	return ok
}

func TestFileLifecycleGranted(t *testing.T) {
	ctx := ctxWith(vm.UnrestrictedPermissions())
	dir := t.TempDir()

	file := filepath.Join(dir, "f.txt")
	if _, err := osWriteFile(ctx, str(file), str("hello")); err != nil {
		t.Fatalf("write_file: %v", err)
	}
	if _, err := osAppendFile(ctx, str(file), &vm.Bytes{Value: []byte(" world")}); err != nil {
		t.Fatalf("append_file: %v", err)
	}

	got, err := osReadFile(ctx, str(file))
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	if b, ok := got.(*vm.Bytes); !ok || string(b.Value) != "hello world" {
		t.Fatalf("read_file = %v, want %q", got, "hello world")
	}

	stat, err := osStat(ctx, str(file))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	m, ok := stat.(*vm.Map)
	if !ok {
		t.Fatalf("stat = %T, want *vm.Map", stat)
	}
	if size, ok := m.Value["size"].(*vm.Int); !ok || size.Value != 11 {
		t.Fatalf("stat size = %v, want 11", m.Value["size"])
	}
	if m.Value["directory"] != vm.FalseValue {
		t.Fatalf("stat directory = %v, want false", m.Value["directory"])
	}

	dirStat, err := osStat(ctx, str(dir))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if dirStat.(*vm.Map).Value["directory"] != vm.TrueValue {
		t.Fatalf("stat dir directory flag = %v, want true", dirStat.(*vm.Map).Value["directory"])
	}

	matches, err := osGlob(ctx, str(filepath.Join(dir, "*.txt")))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if arr, ok := matches.(*vm.Array); !ok || len(arr.Value) != 1 {
		t.Fatalf("glob = %v, want one match", matches)
	}

	if _, err := osChmod(ctx, str(file), &vm.Int{Value: 0o600}); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	renamed := filepath.Join(dir, "g.txt")
	if _, err := osRename(ctx, str(file), str(renamed)); err != nil {
		t.Fatalf("rename: %v", err)
	}

	// Symlink creation needs a privilege on Windows; exercise it where the
	// platform allows it and skip those assertions otherwise.
	link := filepath.Join(dir, "link.txt")
	if obj, err := osSymlink(ctx, str(renamed), str(link)); err != nil {
		t.Fatalf("symlink: %v", err)
	} else if isErrorObject(obj) {
		t.Logf("skipping symlink checks: %v", obj)
	} else {
		target, err := osReadlink(ctx, str(link))
		if err != nil {
			t.Fatalf("readlink: %v", err)
		}
		if s, ok := target.(*vm.String); !ok || s.Value != renamed {
			t.Fatalf("readlink = %v, want %q", target, renamed)
		}
	}

	hard := filepath.Join(dir, "hard.txt")
	if obj, err := osLink(ctx, str(renamed), str(hard)); err != nil {
		t.Fatalf("link: %v", err)
	} else if isErrorObject(obj) {
		t.Logf("skipping hard-link checks: %v", obj)
	}

	if _, err := osTruncate(ctx, str(renamed), &vm.Int{Value: 5}); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if info, err := os.Stat(renamed); err != nil || info.Size() != 5 {
		t.Fatalf("truncate: size = %v, err = %v", info, err)
	}

	nested := filepath.Join(dir, "nested")
	if _, err := osMkdir(ctx, str(nested), &vm.Int{Value: 0o755}); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	deep := filepath.Join(dir, "a", "b", "c")
	if _, err := osMkdirAll(ctx, str(deep), &vm.Int{Value: 0o755}); err != nil {
		t.Fatalf("mkdir_all: %v", err)
	}
	if _, err := osRemove(ctx, str(link)); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := osRemoveAll(ctx, str(filepath.Join(dir, "a"))); err != nil {
		t.Fatalf("remove_all: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !os.IsNotExist(err) {
		t.Fatalf("remove_all left the tree behind: %v", err)
	}
}

func TestFileOperationsReturnErrorObjects(t *testing.T) {
	ctx := ctxWith(vm.UnrestrictedPermissions())
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	read, err := osReadFile(ctx, str(missing))
	if err != nil || !isErrorObject(read) {
		t.Fatalf("read_file(missing) = %v, %v; want error object", read, err)
	}
	st, err := osStat(ctx, str(missing))
	if err != nil || !isErrorObject(st) {
		t.Fatalf("stat(missing) = %v, %v; want error object", st, err)
	}
	if _, err := osChmod(ctx, str(missing), &vm.Int{Value: 0o600}); err != nil {
		t.Fatalf("chmod(missing): unexpected Go error %v", err)
	}
	if _, err := osRename(ctx, str(missing), str(missing+".x")); err != nil {
		t.Fatalf("rename(missing): unexpected Go error %v", err)
	}
	if _, err := osRemove(ctx, str(missing)); err != nil {
		t.Fatalf("remove(missing): unexpected Go error %v", err)
	}
	if _, err := osOpen(ctx, str(missing)); err != nil {
		t.Fatalf("open(missing): unexpected Go error %v", err)
	}
	if _, err := osChown(ctx, str(missing), &vm.Int{Value: 0}, &vm.Int{Value: 0}); err != nil {
		t.Fatalf("chown(missing): unexpected Go error %v", err)
	}
	if _, err := osLchown(ctx, str(missing), &vm.Int{Value: 0}, &vm.Int{Value: 0}); err != nil {
		t.Fatalf("lchown(missing): unexpected Go error %v", err)
	}
}

func TestFileOperationArgumentValidation(t *testing.T) {
	ctx := ctxWith(vm.UnrestrictedPermissions())

	cases := []struct {
		name string
		call func() (vm.Object, error)
	}{
		{"write_file args", func() (vm.Object, error) { return osWriteFile(ctx) }},
		{"write_file type", func() (vm.Object, error) { return osWriteFile(ctx, vm.UndefinedValue, str("x")) }},
		{"write_file data", func() (vm.Object, error) { return osWriteFile(ctx, str("x"), &vm.Int{Value: 1}) }},
		{"append_file args", func() (vm.Object, error) { return osAppendFile(ctx) }},
		{"read_file args", func() (vm.Object, error) { return osReadFile(ctx) }},
		{"read_file type", func() (vm.Object, error) { return osReadFile(ctx, vm.UndefinedValue) }},
		{"stat args", func() (vm.Object, error) { return osStat(ctx) }},
		{"mkdir args", func() (vm.Object, error) { return osMkdir(ctx, str("x")) }},
		{"mkdir perm", func() (vm.Object, error) { return osMkdir(ctx, str("x"), str("y")) }},
		{"mkdir_all args", func() (vm.Object, error) { return osMkdirAll(ctx) }},
		{"truncate args", func() (vm.Object, error) { return osTruncate(ctx, str("x")) }},
		{"readlink args", func() (vm.Object, error) { return osReadlink(ctx) }},
		{"symlink args", func() (vm.Object, error) { return osSymlink(ctx, str("x")) }},
		{"link args", func() (vm.Object, error) { return osLink(ctx, str("x")) }},
		{"rename args", func() (vm.Object, error) { return osRename(ctx, str("x")) }},
		{"chmod args", func() (vm.Object, error) { return osChmod(ctx, str("x")) }},
		{"chmod type", func() (vm.Object, error) { return osChmod(ctx, str("x"), str("y")) }},
		{"glob args", func() (vm.Object, error) { return osGlob(ctx) }},
		{"glob type", func() (vm.Object, error) { return osGlob(ctx, vm.UndefinedValue) }},
		{"open args", func() (vm.Object, error) { return osOpen(ctx) }},
		{"open type", func() (vm.Object, error) { return osOpen(ctx, vm.UndefinedValue) }},
		{"create args", func() (vm.Object, error) { return osCreate(ctx) }},
		{"create type", func() (vm.Object, error) { return osCreate(ctx, vm.UndefinedValue) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.call(); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestEnvGranted(t *testing.T) {
	ctx := ctxWith(vm.Permissions{AllowEnvRead: true, AllowEnvWrite: true})
	t.Setenv("RUMO_OS_ENV", "value")

	if _, err := osSetenv(ctx, str("RUMO_OS_SET"), str("1")); err != nil {
		t.Fatalf("setenv: %v", err)
	}
	// Register the key with the test framework before unsetting so the
	// original (absent) value is restored when the test ends.
	_ = os.Unsetenv("RUMO_OS_SET")
	if _, err := osUnsetenv(ctx, str("RUMO_OS_SET")); err != nil {
		t.Fatalf("unsetenv: %v", err)
	}

	env, err := osEnviron(ctx)
	if err != nil {
		t.Fatalf("environ: %v", err)
	}
	found := false
	if arr, ok := env.(*vm.Array); ok {
		for _, e := range arr.Value {
			if s, ok := e.(*vm.String); ok && s.Value == "RUMO_OS_ENV=value" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("environ did not contain the test variable: %v", env)
	}

	got, err := osLookupEnv(ctx, str("RUMO_OS_ENV"))
	if err != nil {
		t.Fatalf("lookup_env: %v", err)
	}
	arr, ok := got.(*vm.Array)
	if !ok || len(arr.Value) != 2 {
		t.Fatalf("lookup_env = %v, want [value, true]", got)
	}
	if v, ok := arr.Value[0].(*vm.String); !ok || v.Value != "value" {
		t.Fatalf("lookup_env value = %v", arr.Value[0])
	}
	if arr.Value[1] != vm.TrueValue {
		t.Fatalf("lookup_env found flag = %v", arr.Value[1])
	}

	missing, err := osLookupEnv(ctx, str("RUMO_OS_ENV_ABSENT"))
	if err != nil {
		t.Fatalf("lookup_env missing: %v", err)
	}
	missArr := missing.(*vm.Array)
	if missArr.Value[0] != vm.UndefinedValue {
		t.Fatalf("lookup_env missing value = %v, want undefined", missArr.Value[0])
	}
	if missArr.Value[1] != vm.FalseValue {
		t.Fatalf("lookup_env missing flag = %v, want false", missArr.Value[1])
	}

	expanded, err := osExpandEnv(ctx, str("v=$RUMO_OS_ENV"))
	if err != nil {
		t.Fatalf("expand_env: %v", err)
	}
	if s, ok := expanded.(*vm.String); !ok || s.Value != "v=value" {
		t.Fatalf("expand_env = %v, want %q", expanded, "v=value")
	}
}

func TestEnvLimits(t *testing.T) {
	ctx := vmCtx(t, vm.Permissions{AllowEnvRead: true}, &vm.Config{MaxStringLen: 3}, nil, "")
	t.Setenv("RUMO_OS_ENV_LIMIT", "toolong")

	if _, err := osExpandEnv(ctx, str(strings.Repeat("a", 10))); err != vm.ErrStringLimit {
		t.Fatalf("expand_env limit: got %v, want ErrStringLimit", err)
	}
	if _, err := osLookupEnv(ctx, str("RUMO_OS_ENV_LIMIT")); err != vm.ErrStringLimit {
		t.Fatalf("lookup_env limit: got %v, want ErrStringLimit", err)
	}
}

func TestArgsAndStdin(t *testing.T) {
	ctx := vmCtx(t, vm.Permissions{}, nil, []string{"script.rumo", "one"}, "input data")

	args, err := osArgs(ctx)
	if err != nil {
		t.Fatalf("args: %v", err)
	}
	arr := args.(*vm.Array)
	if len(arr.Value) != 2 {
		t.Fatalf("args = %v, want 2 entries", args)
	}
	if s, ok := arr.Value[1].(*vm.String); !ok || s.Value != "one" {
		t.Fatalf("args[1] = %v", arr.Value[1])
	}

	data, err := osStdin(ctx)
	if err != nil {
		t.Fatalf("stdin: %v", err)
	}
	if b, ok := data.(*vm.Bytes); !ok || string(b.Value) != "input data" {
		t.Fatalf("stdin = %v", data)
	}

	// Without a VM the helpers degrade to empty values instead of panicking.
	bare, err := osArgs(context.Background())
	if err != nil {
		t.Fatalf("args(no vm): %v", err)
	}
	if arr := bare.(*vm.Array); len(arr.Value) != 0 {
		t.Fatalf("args(no vm) = %v, want empty", bare)
	}
	bareIn, err := osStdin(context.Background())
	if err != nil {
		t.Fatalf("stdin(no vm): %v", err)
	}
	if b := bareIn.(*vm.Bytes); len(b.Value) != 0 {
		t.Fatalf("stdin(no vm) = %v, want empty", bareIn)
	}
}

func TestChdirGranted(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir) // restores the original working directory after the test

	target := t.TempDir()
	ctx := ctxWith(vm.Permissions{AllowChdir: true})
	if _, err := osChdir(ctx, str(target)); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	// Compare resolved paths: on macOS the temp root is a symlink
	// (/var -> /private/var), so Getwd reports the resolved form while
	// TempDir returns the unresolved one.
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatalf("resolving target: %v", err)
	}
	got, err := filepath.EvalSymlinks(wd)
	if err != nil {
		t.Fatalf("resolving cwd: %v", err)
	}
	if got != want {
		t.Fatalf("cwd = %q, want %q", got, want)
	}
}

// handleMethod fetches a method from the frozen map returned by os.open /
// os.create, failing the test when it is missing.
func handleMethod(t *testing.T, handle vm.Object, name string) *vm.BuiltinFunction {
	t.Helper()
	m, ok := handle.(*vm.Map)
	if !ok {
		t.Fatalf("handle = %T, want *vm.Map", handle)
	}
	fn, ok := m.Value[name].(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("handle has no %q", name)
	}
	return fn
}

func TestFileHandleMethods(t *testing.T) {
	ctx := ctxWith(vm.UnrestrictedPermissions())
	dir := t.TempDir()
	path := filepath.Join(dir, "handle.txt")

	handle, err := osCreate(ctx, str(path))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if name, err := handleMethod(t, handle, "name").Call(ctx); err != nil {
		t.Fatalf("name: %v", err)
	} else if s, ok := name.(*vm.String); !ok || s.Value != path {
		t.Fatalf("name = %v, want %q", name, path)
	}

	written, err := handleMethod(t, handle, "write_string").Call(ctx, str("abc"))
	if err != nil {
		t.Fatalf("write_string: %v", err)
	}
	if n, ok := written.(*vm.Int); !ok || n.Value != 3 {
		t.Fatalf("write_string = %v, want 3", written)
	}
	if _, err := handleMethod(t, handle, "write").Call(ctx, &vm.Bytes{Value: []byte("de")}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := handleMethod(t, handle, "sync").Call(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := handleMethod(t, handle, "chmod").Call(ctx, &vm.Int{Value: 0o600}); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if st, err := handleMethod(t, handle, "stat").Call(ctx); err != nil {
		t.Fatalf("stat: %v", err)
	} else if m, ok := st.(*vm.Map); !ok || m.Value["size"].(*vm.Int).Value != 5 {
		t.Fatalf("stat = %v, want size 5", st)
	}
	if _, err := handleMethod(t, handle, "close").Call(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Re-open for reading and verify read/seek.
	ro, err := osOpen(ctx, str(path))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	buf := &vm.Bytes{Value: make([]byte, 3)}
	n, err := handleMethod(t, ro, "read").Call(ctx, buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if cnt, ok := n.(*vm.Int); !ok || cnt.Value != 3 || string(buf.Value) != "abc" {
		t.Fatalf("read = %v (%q), want 3 (\"abc\")", n, buf.Value)
	}
	if pos, err := handleMethod(t, ro, "seek").Call(ctx, &vm.Int{Value: 0}, &vm.Int{Value: 0}); err != nil {
		t.Fatalf("seek: %v", err)
	} else if p, ok := pos.(*vm.Int); !ok || p.Value != 0 {
		t.Fatalf("seek = %v, want 0", pos)
	}
	if _, err := handleMethod(t, ro, "close").Call(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}

	// readdirnames on a directory handle.
	dirHandle, err := osOpen(ctx, str(dir))
	if err != nil {
		t.Fatalf("open dir: %v", err)
	}
	names, err := handleMethod(t, dirHandle, "readdirnames").Call(ctx, &vm.Int{Value: 10})
	if err != nil {
		t.Fatalf("readdirnames: %v", err)
	}
	if arr, ok := names.(*vm.Array); !ok || len(arr.Value) != 1 {
		t.Fatalf("readdirnames = %v, want one entry", names)
	}
	if _, err := handleMethod(t, dirHandle, "close").Call(ctx); err != nil {
		t.Fatalf("close dir: %v", err)
	}
}
