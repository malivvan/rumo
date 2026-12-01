package os

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	stdtime "github.com/malivvan/rumo/std/time"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

var Module = module.NewBuiltin().
	// os.O_* flags are platform-specific syscall values; expose them as zero-arg
	// functions so that bytecode remains portable across operating systems and the
	// correct host value is read at script execution time rather than being baked
	// into the bytecode as a literal integer at compile time.
	Func("o_rdonly() (value int)  open the file read-only", func() int { return os.O_RDONLY }).
	Func("o_wronly() (value int)  open the file write-only", func() int { return os.O_WRONLY }).
	Func("o_rdwr() (value int)    open the file read-write", func() int { return os.O_RDWR }).
	Func("o_append() (value int)  append data to the file when writing", func() int { return os.O_APPEND }).
	Func("o_create() (value int)  create a new file if none exists", func() int { return os.O_CREATE }).
	Func("o_excl() (value int)    fail if the file already exists", func() int { return os.O_EXCL }).
	Func("o_sync() (value int)    open for synchronous I/O", func() int { return os.O_SYNC }).
	Func("o_trunc() (value int)   truncate regular writable file when opened", func() int { return os.O_TRUNC }).
	// os.Mode* bit-fields are Go's portable abstract FileMode values (defined in
	// fs.FileMode with fixed constants) – they are the same on every platform and
	// may safely remain as bytecode constants.
	Const("mode_dir int", int64(os.ModeDir)).
	Const("mode_append int", int64(os.ModeAppend)).
	Const("mode_exclusive int", int64(os.ModeExclusive)).
	Const("mode_temporary int", int64(os.ModeTemporary)).
	Const("mode_symlink int", int64(os.ModeSymlink)).
	Const("mode_device int", int64(os.ModeDevice)).
	Const("mode_named_pipe int", int64(os.ModeNamedPipe)).
	Const("mode_socket int", int64(os.ModeSocket)).
	Const("mode_setuid int", int64(os.ModeSetuid)).
	Const("mode_setgui int", int64(os.ModeSetgid)).
	Const("mode_char_device int", int64(os.ModeCharDevice)).
	Const("mode_sticky int", int64(os.ModeSticky)).
	Const("mode_type int", int64(os.ModeType)).
	Const("mode_perm int", int64(os.ModePerm)).
	// path_separator, path_list_separator, and dev_null differ between operating
	// systems (e.g. '/' vs '\', ':' vs ';', "/dev/null" vs "NUL"). Expose them
	// as zero-arg functions so their values are resolved against the *running*
	// host at call time rather than frozen into bytecode at compile time.
	Func("path_separator() (value string)      OS-specific path element separator", func() string { return string(os.PathSeparator) }).
	Func("path_list_separator() (value string) OS-specific PATH list separator", func() string { return string(os.PathListSeparator) }).
	Func("dev_null() (value string)            OS-specific null device path", func() string { return os.DevNull }).
	// io.Seek* constants are 0, 1, 2 on every platform – safe as bytecode literals.
	Const("seek_set int", int64(io.SeekStart)).
	Const("seek_cur int", int64(io.SeekCurrent)).
	Const("seek_end int", int64(io.SeekEnd)).
	Func("args() (args []string)", osArgs).
	Func("chdir(dir string) error", osChdir).
	Func("chmod(name string, mode int) error", osChmod).
	Func("chown(name string, uid int, gid int) error", osChown).
	Func("clearenv()", osClearenv).
	Func("environ() (env []string)", osEnviron).
	Func("exit(code int)", osExit).
	Func("expand_env(s string) (result string)", osExpandEnv).
	Func("getegid() (egid int)", os.Getegid).
	Func("getenv(s string) (value string)", osGetenv).
	Func("geteuid() (euid int)", os.Geteuid).
	Func("getgid() (gid int)", os.Getgid).
	Func("getpagesize() (size int)", os.Getpagesize).
	Func("getpid() (pid int)", os.Getpid).
	Func("getppid() (ppid int)", os.Getppid).
	Func("getuid() (uid int)", os.Getuid).
	Func("getwd() (dir string)", os.Getwd).
	Func("hostname() (name string)", os.Hostname).
	Func("lchown(name string, uid int, gid int) error", osLchown).
	Func("link(oldname string, newname string) error", osLink).
	Func("lookup_env(key string) (result array(string))", osLookupEnv).
	Func("mkdir(name string, perm int) error", osMkdir).
	Func("mkdir_all(name string, perm int) error", osMkdirAll).
	Func("readlink(name string) (result string)", osReadlink).
	Func("remove(name string) error", osRemove).
	Func("remove_all(name string) error", osRemoveAll).
	Func("rename(oldpath string, newpath string) error", osRename).
	Func("setenv(key string, value string) error", osSetenv).
	Func("symlink(oldname string, newname string) error", osSymlink).
	Func("temp_dir() (dir string)", os.TempDir).
	Func("truncate(name string, size int) error", osTruncate).
	Func("unsetenv(key string) error", osUnsetenv).
	Func("create(name string) (file imap(file))", osCreate).
	Func("open(name string) (file imap(file))", osOpen).
	Func("open_file(name string, flag int, perm int) (file imap(file))", osOpenFile).
	Func("find_process(pid int) (process imap(process))", osFindProcess).
	Func("start_process(name string, argv array(string), dir string, env array(string)) (process imap(process))	starts a process; the child inherits the host's standard streams", osStartProcess).
	Func("exec_look_path(file string) (result string)", module.Func(exec.LookPath)).
	Func("exec(name string, args ...string) (command imap(command))", osExec).
	Func("stat(name string) (fileinfo imap(fileinfo))", osStat).
	Func("read_file(name string) (content bytes)", osReadFile).
	Func("stdin() (content bytes)", osStdin).
	Func("write_file(name string, data bytes|string) error", osWriteFile).
	Func("append_file(name string, data bytes|string) error", osAppendFile).
	Func("glob(pattern string) (matches array(string))", osGlob)

func osExit(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowExit {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	code, ok := vm.ToInt(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "int(compatible)", Found: args[0].TypeName()}
	}
	os.Exit(code)
	return vm.UndefinedValue, nil
}

func osChdir(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowChdir {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	dir, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	return module.WrapError(os.Chdir(dir)), nil
}

func osSetenv(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	k, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	v, ok := vm.ToString(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "string(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Setenv(k, v)), nil
}

func osUnsetenv(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	k, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	return module.WrapError(os.Unsetenv(k)), nil
}

func osClearenv(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 0 {
		return nil, vm.ErrWrongNumArguments
	}
	os.Clearenv()
	return vm.UndefinedValue, nil
}

func osChmod(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	mode, ok := vm.ToInt64(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Chmod(name, os.FileMode(mode))), nil
}

func osChown(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 3 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	uid, ok := vm.ToInt(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	gid, ok := vm.ToInt(args[2])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "third", Expected: "int(compatible)", Found: args[2].TypeName()}
	}
	return module.WrapError(os.Chown(name, uid, gid)), nil
}

func osLchown(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 3 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	uid, ok := vm.ToInt(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	gid, ok := vm.ToInt(args[2])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "third", Expected: "int(compatible)", Found: args[2].TypeName()}
	}
	return module.WrapError(os.Lchown(name, uid, gid)), nil
}

func osLink(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	oldname, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	newname, ok := vm.ToString(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "string(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Link(oldname, newname)), nil
}

func osSymlink(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	oldname, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	newname, ok := vm.ToString(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "string(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Symlink(oldname, newname)), nil
}

func osRename(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	oldpath, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	newpath, ok := vm.ToString(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "string(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Rename(oldpath, newpath)), nil
}

func osMkdir(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	perm, ok := vm.ToInt64(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Mkdir(name, os.FileMode(perm))), nil
}

func osMkdirAll(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	perm, ok := vm.ToInt64(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.MkdirAll(name, os.FileMode(perm))), nil
}

func osRemove(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	return module.WrapError(os.Remove(name)), nil
}

func osRemoveAll(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	return module.WrapError(os.RemoveAll(name)), nil
}

func osTruncate(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	size, ok := vm.ToInt64(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	return module.WrapError(os.Truncate(name, size)), nil
}

func osReadlink(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	res, err := os.Readlink(name)
	if err != nil {
		return module.WrapError(err), nil
	}
	if len(res) > vm.ConfigFromContext(ctx).MaxStringLen {
		return nil, vm.ErrStringLimit
	}
	return &vm.String{Value: res}, nil
}

func osEnviron(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 0 {
		return nil, vm.ErrWrongNumArguments
	}
	env := os.Environ()
	maxLen := vm.ConfigFromContext(ctx).MaxStringLen
	arr := &vm.Array{Value: make([]vm.Object, 0, len(env))}
	for _, entry := range env {
		if len(entry) > maxLen {
			return nil, vm.ErrStringLimit
		}
		arr.Value = append(arr.Value, &vm.String{Value: entry})
	}
	return arr, nil
}

func osGetenv(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	key, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	value := os.Getenv(key)
	if len(value) > vm.ConfigFromContext(ctx).MaxStringLen {
		return nil, vm.ErrStringLimit
	}
	return &vm.String{Value: value}, nil
}

func osStdin(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 0 {
		return nil, vm.ErrWrongNumArguments
	}
	v, ok := vm.VMFromContext(ctx)
	if !ok || v.In == nil {
		return &vm.Bytes{Value: []byte{}}, nil
	}
	limit := vm.ConfigFromContext(ctx).MaxBytesLen
	var data []byte
	var err error
	if limit > 0 {
		data, err = io.ReadAll(io.LimitReader(v.In, int64(limit)+1))
		if err == nil && len(data) > limit {
			return nil, vm.ErrBytesLimit
		}
	} else {
		data, err = io.ReadAll(v.In)
	}
	if err != nil {
		return nil, err
	}
	return &vm.Bytes{Value: data}, nil
}

func osReadFile(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
	if !vm.PermissionsFromContext(ctx).AllowFileRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	fname, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	f, err := os.Open(fname)
	if err != nil {
		return module.WrapError(err), nil
	}
	defer func() { _ = f.Close() }()

	limit := vm.ConfigFromContext(ctx).MaxBytesLen
	var bytes []byte
	if limit > 0 {
		bytes, err = io.ReadAll(io.LimitReader(f, int64(limit)+1))
		if err == nil && len(bytes) > limit {
			return nil, vm.ErrBytesLimit
		}
	} else {
		bytes, err = io.ReadAll(f)
	}
	if err != nil {
		return module.WrapError(err), nil
	}
	return &vm.Bytes{Value: bytes}, nil
}

func osStat(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
	if !vm.PermissionsFromContext(ctx).AllowFileStat {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	fname, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	stat, err := os.Stat(fname)
	if err != nil {
		return module.WrapError(err), nil
	}
	fstat := &vm.Map{Frozen: true, Value: map[string]vm.Object{"name": &vm.String{Value: stat.Name()}, "mtime": stdtime.TimeObject(stat.ModTime()), "size": &vm.Int{Value: stat.Size()}, "mode": &vm.Int{Value: int64(stat.Mode())}}}
	if stat.IsDir() {
		fstat.Value["directory"] = vm.TrueValue
	} else {
		fstat.Value["directory"] = vm.FalseValue
	}
	return fstat, nil
}

func osCreate(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	s1, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	res, err := os.OpenFile(s1, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return module.WrapError(err), nil
	}
	return makeOSFile(res), nil
}

func osOpen(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	s1, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	res, err := os.Open(s1)
	if err != nil {
		return module.WrapError(err), nil
	}
	return makeOSFile(res), nil
}

func osOpenFile(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 3 {
		return nil, vm.ErrWrongNumArguments
	}
	s1, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	i2, ok := vm.ToInt(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "int(compatible)", Found: args[1].TypeName()}
	}
	i3, ok := vm.ToInt(args[2])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "third", Expected: "int(compatible)", Found: args[2].TypeName()}
	}
	perms := vm.PermissionsFromContext(ctx)
	// O_RDONLY is zero, so a handle is readable unless O_WRONLY is set.
	readable := i2&os.O_WRONLY == 0
	// Any write intent, including creation/truncation, requires AllowFileWrite.
	writable := i2&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND|os.O_EXCL) != 0
	if readable && !perms.AllowFileRead {
		return nil, vm.ErrNotPermitted
	}
	if writable && !perms.AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	res, err := os.OpenFile(s1, i2, os.FileMode(i3))
	if err != nil {
		return module.WrapError(err), nil
	}
	return makeOSFile(res), nil
}

func osArgs(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("args() takes no arguments, got %d", len(args))
	}
	v, ok := vm.VMFromContext(ctx)
	if !ok {
		// No VM in context (e.g. direct calls from tests): report no args
		// instead of panicking.
		return &vm.Array{}, nil
	}
	arr := &vm.Array{}
	for _, osArg := range v.Args {
		if len(osArg) > vm.ConfigFromContext(ctx).MaxStringLen {
			return nil, vm.ErrStringLimit
		}
		arr.Value = append(arr.Value, &vm.String{Value: osArg})
	}
	return arr, nil
}

func osLookupEnv(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	s1, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "string(compatible)",
			Found:    args[0].TypeName(),
		}
	}
	res, ok := os.LookupEnv(s1)
	if !ok {
		return &vm.Array{Value: []vm.Object{vm.UndefinedValue, vm.FalseValue}}, nil
	}
	if len(res) > vm.ConfigFromContext(ctx).MaxStringLen {
		return nil, vm.ErrStringLimit
	}
	return &vm.Array{Value: []vm.Object{&vm.String{Value: res}, vm.TrueValue}}, nil
}

func osExpandEnv(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowEnvRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	s1, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "string(compatible)",
			Found:    args[0].TypeName(),
		}
	}
	// Use the per-VM MaxStringLen. permsFromCtx already reaches into the VM;
	// we do the same for Config to avoid reading DefaultConfig directly.
	maxLen := vm.ConfigFromContext(ctx).MaxStringLen
	if v, ok2 := vm.VMFromContext(ctx); ok2 {
		if cfg := v.Config(); cfg.MaxStringLen > 0 {
			maxLen = cfg.MaxStringLen
		}
	}

	// Seed the accumulator with the template length as a conservative upper
	// bound: the result is always ≤ len(template) + sum(len(substitutions)).
	// This ensures that a large template with an empty substitution is caught
	// early rather than only by the post-expand check.
	vlen := len(s1)
	var failed bool
	s := os.Expand(s1, func(k string) string {
		if failed {
			return ""
		}
		v := os.Getenv(k)
		vlen += len(v)
		if vlen > maxLen {
			failed = true
			return ""
		}
		return v
	})
	if failed || len(s) > maxLen {
		return nil, vm.ErrStringLimit
	}
	return &vm.String{Value: s}, nil
}

func osExec(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowExec {
		return nil, vm.ErrNotPermitted
	}
	if len(args) == 0 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "string(compatible)",
			Found:    args[0].TypeName(),
		}
	}
	var execArgs []string
	for idx, arg := range args[1:] {
		execArg, ok := vm.ToString(arg)
		if !ok {
			return nil, vm.ErrInvalidArgumentType{
				Name:     fmt.Sprintf("args[%d]", idx),
				Expected: "string(compatible)",
				Found:    args[1+idx].TypeName(),
			}
		}
		execArgs = append(execArgs, execArg)
	}
	return makeOSExecCommand(exec.CommandContext(ctx, name, execArgs...)), nil
}

func osFindProcess(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowExec {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	i1, ok := vm.ToInt(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "int(compatible)",
			Found:    args[0].TypeName(),
		}
	}
	proc, err := os.FindProcess(i1)
	if err != nil {
		return module.WrapError(err), nil
	}
	return makeOSProcess(proc), nil
}

func osStartProcess(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowExec {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 4 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "string(compatible)",
			Found:    args[0].TypeName(),
		}
	}
	var argv []string
	var err error
	switch arg1 := args[1].(type) {
	case *vm.Array:
		argv, err = stringArray(arg1.Value, "second")
		if err != nil {
			return nil, err
		}
	default:
		return nil, vm.ErrInvalidArgumentType{
			Name:     "second",
			Expected: "array",
			Found:    arg1.TypeName(),
		}
	}

	dir, ok := vm.ToString(args[2])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "third",
			Expected: "string(compatible)",
			Found:    args[2].TypeName(),
		}
	}

	var env []string
	switch arg3 := args[3].(type) {
	case *vm.Array:
		env, err = stringArray(arg3.Value, "fourth")
		if err != nil {
			return nil, err
		}
	default:
		return nil, vm.ErrInvalidArgumentType{
			Name:     "fourth",
			Expected: "array",
			Found:    arg3.TypeName(),
		}
	}

	// Windows requires three inherited standard handles for StartProcess
	// (syscall.StartProcess returns EINVAL for fewer), and passing the host's
	// streams is the useful default on every platform: the child can read and
	// write like any other process the host starts.
	proc, err := os.StartProcess(name, argv, &os.ProcAttr{
		Dir:   dir,
		Env:   env,
		Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
	})
	if err != nil {
		return module.WrapError(err), nil
	}
	return makeOSProcess(proc), nil
}

func stringArray(arr []vm.Object, argName string) ([]string, error) {
	var sarr []string
	for idx, elem := range arr {
		str, ok := elem.(*vm.String)
		if !ok {
			return nil, vm.ErrInvalidArgumentType{
				Name:     fmt.Sprintf("%s[%d]", argName, idx),
				Expected: "string",
				Found:    elem.TypeName(),
			}
		}
		sarr = append(sarr, str.Value)
	}
	return sarr, nil
}

// limitedBuffer is a Writer that fails once it would exceed the configured
// byte limit. It lets command output be bounded while the process is running.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit > 0 && b.buf.Len()+len(p) > b.limit {
		b.exceeded = true
		return 0, vm.ErrBytesLimit
	}
	return b.buf.Write(p)
}

func execOutput(ctx context.Context, cmd *exec.Cmd, combined bool) (vm.Object, error) {
	if err := ctx.Err(); err != nil {
		return nil, vm.ErrVMAborted
	}
	limit := vm.ConfigFromContext(ctx).MaxBytesLen
	out := &limitedBuffer{limit: limit}
	if combined {
		cmd.Stdout = out
		cmd.Stderr = out
	} else {
		cmd.Stdout = out
	}
	err := cmd.Run()
	if out.exceeded {
		return nil, vm.ErrBytesLimit
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, vm.ErrVMAborted
		}
		return module.WrapError(err), nil
	}
	return &vm.Bytes{Value: out.buf.Bytes()}, nil
}

func makeOSExecCommand(cmd *exec.Cmd) *vm.Map {
	return &vm.Map{Frozen: true,
		Value: map[string]vm.Object{
			// combined_output() => bytes/error
			"combined_output": &vm.BuiltinFunction{Name: "combined_output", Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
				if len(args) != 0 {
					return nil, vm.ErrWrongNumArguments
				}
				return execOutput(ctx, cmd, true)
			}},
			// output() => bytes/error
			"output": &vm.BuiltinFunction{Name: "output", Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
				if len(args) != 0 {
					return nil, vm.ErrWrongNumArguments
				}
				return execOutput(ctx, cmd, false)
			}}, //
			// run() => error
			"run": &vm.BuiltinFunction{Name: "run", Value: module.Func(cmd.Run)}, //
			// start() => error
			"start": &vm.BuiltinFunction{Name: "start", Value: module.Func(cmd.Start)}, //
			// wait() => error
			"wait": &vm.BuiltinFunction{Name: "wait", Value: module.Func(cmd.Wait)}, //
			// set_path(path string)
			"set_path": &vm.BuiltinFunction{
				Name: "set_path",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 1 {
						return nil, vm.ErrWrongNumArguments
					}
					s1, ok := vm.ToString(args[0])
					if !ok {
						return nil, vm.ErrInvalidArgumentType{
							Name:     "first",
							Expected: "string(compatible)",
							Found:    args[0].TypeName(),
						}
					}
					cmd.Path = s1
					return vm.UndefinedValue, nil
				},
			},
			// set_dir(dir string)
			"set_dir": &vm.BuiltinFunction{
				Name: "set_dir",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 1 {
						return nil, vm.ErrWrongNumArguments
					}
					s1, ok := vm.ToString(args[0])
					if !ok {
						return nil, vm.ErrInvalidArgumentType{
							Name:     "first",
							Expected: "string(compatible)",
							Found:    args[0].TypeName(),
						}
					}
					cmd.Dir = s1
					return vm.UndefinedValue, nil
				},
			},
			// set_env(env array(string))
			"set_env": &vm.BuiltinFunction{
				Name: "set_env",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 1 {
						return nil, vm.ErrWrongNumArguments
					}

					var env []string
					var err error
					switch arg0 := args[0].(type) {
					case *vm.Array:
						env, err = stringArray(arg0.Value, "first")
						if err != nil {
							return nil, err
						}
					default:
						return nil, vm.ErrInvalidArgumentType{
							Name:     "first",
							Expected: "array",
							Found:    arg0.TypeName(),
						}
					}
					cmd.Env = env
					return vm.UndefinedValue, nil
				},
			},
			// process() => imap(process)
			"process": &vm.BuiltinFunction{
				Name: "process",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 0 {
						return nil, vm.ErrWrongNumArguments
					}
					if cmd.Process == nil {
						return nil, fmt.Errorf("process has not been started")
					}
					return makeOSProcess(cmd.Process), nil
				},
			},
		},
	}
}

var makeOSFile = func(file *os.File) *vm.Map {
	return &vm.Map{Frozen: true,
		Value: map[string]vm.Object{
			// chdir() => true/error
			"chdir": &vm.BuiltinFunction{
				Name: "chdir",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if !vm.PermissionsFromContext(ctx).AllowChdir {
						return nil, vm.ErrNotPermitted
					}
					if len(args) != 0 {
						return nil, vm.ErrWrongNumArguments
					}
					return module.WrapError(file.Chdir()), nil
				},
			},
			// close() => error
			"close": &vm.BuiltinFunction{Name: "close", Value: module.Func(file.Close)}, //
			// name() => string
			"name": &vm.BuiltinFunction{Name: "name", Value: module.Func(file.Name)}, //
			// readdirnames(n int) => array(string)/error
			"readdirnames": &vm.BuiltinFunction{
				Name: "readdirnames",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if !vm.PermissionsFromContext(ctx).AllowFileRead {
						return nil, vm.ErrNotPermitted
					}
					return module.Func(file.Readdirnames)(ctx, args...)
				},
			},
			// sync() => error
			"sync": &vm.BuiltinFunction{Name: "sync", Value: module.Func(file.Sync)}, //
			// write(bytes) => int/error
			"write": &vm.BuiltinFunction{
				Name: "write",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if !vm.PermissionsFromContext(ctx).AllowFileWrite {
						return nil, vm.ErrNotPermitted
					}
					return module.Func(file.Write)(ctx, args...)
				},
			},
			// write(string) => int/error
			"write_string": &vm.BuiltinFunction{
				Name: "write_string",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if !vm.PermissionsFromContext(ctx).AllowFileWrite {
						return nil, vm.ErrNotPermitted
					}
					return module.Func(file.WriteString)(ctx, args...)
				},
			},
			// read(bytes) => int/error
			"read": &vm.BuiltinFunction{
				Name: "read",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if !vm.PermissionsFromContext(ctx).AllowFileRead {
						return nil, vm.ErrNotPermitted
					}
					return module.Func(file.Read)(ctx, args...)
				},
			},
			// chmod(mode int) => error
			"chmod": &vm.BuiltinFunction{
				Name: "chmod",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if !vm.PermissionsFromContext(ctx).AllowFileWrite {
						return nil, vm.ErrNotPermitted
					}
					if len(args) != 1 {
						return nil, vm.ErrWrongNumArguments
					}
					i1, ok := vm.ToInt64(args[0])
					if !ok {
						return nil, vm.ErrInvalidArgumentType{
							Name:     "first",
							Expected: "int(compatible)",
							Found:    args[0].TypeName(),
						}
					}
					return module.WrapError(file.Chmod(os.FileMode(i1))), nil
				},
			},
			// seek(offset int, whence int) => int/error
			"seek": &vm.BuiltinFunction{
				Name: "seek",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 2 {
						return nil, vm.ErrWrongNumArguments
					}
					i1, ok := vm.ToInt64(args[0])
					if !ok {
						return nil, vm.ErrInvalidArgumentType{
							Name:     "first",
							Expected: "int(compatible)",
							Found:    args[0].TypeName(),
						}
					}
					i2, ok := vm.ToInt(args[1])
					if !ok {
						return nil, vm.ErrInvalidArgumentType{
							Name:     "second",
							Expected: "int(compatible)",
							Found:    args[1].TypeName(),
						}
					}
					res, err := file.Seek(i1, i2)
					if err != nil {
						return module.WrapError(err), nil
					}
					return &vm.Int{Value: res}, nil
				},
			},
			// stat() => imap(fileinfo)/error
			"stat": &vm.BuiltinFunction{
				Name: "stat",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 0 {
						return nil, vm.ErrWrongNumArguments
					}
					return osStat(ctx, &vm.String{Value: file.Name()})
				},
			},
		},
	}
}

var makeOSProcessState = func(state *os.ProcessState) *vm.Map {
	return &vm.Map{Frozen: true,
		Value: map[string]vm.Object{
			"exited":  &vm.BuiltinFunction{Name: "exited", Value: module.Func(state.Exited)},
			"string":  &vm.BuiltinFunction{Name: "string", Value: module.Func(state.String)},
			"success": &vm.BuiltinFunction{Name: "success", Value: module.Func(state.Success)},
		},
	}
}

func makeOSProcess(proc *os.Process) *vm.Map {
	return &vm.Map{Frozen: true,
		Value: map[string]vm.Object{
			"kill":    &vm.BuiltinFunction{Name: "kill", Value: module.Func(proc.Kill)},
			"release": &vm.BuiltinFunction{Name: "release", Value: module.Func(proc.Release)},
			"signal": &vm.BuiltinFunction{
				Name: "signal",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 1 {
						return nil, vm.ErrWrongNumArguments
					}
					i1, ok := vm.ToInt64(args[0])
					if !ok {
						return nil, vm.ErrInvalidArgumentType{
							Name:     "first",
							Expected: "int(compatible)",
							Found:    args[0].TypeName(),
						}
					}
					return module.WrapError(proc.Signal(syscall.Signal(i1))), nil
				},
			},
			"wait": &vm.BuiltinFunction{
				Name: "wait",
				Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
					if len(args) != 0 {
						return nil, vm.ErrWrongNumArguments
					}
					state, err := proc.Wait()
					if err != nil {
						return module.WrapError(err), nil
					}
					return makeOSProcessState(state), nil
				},
			},
		},
	}
}

func osDataArg(o vm.Object) ([]byte, bool) {
	switch v := o.(type) {
	case *vm.Bytes:
		return v.Value, true
	case *vm.String:
		return []byte(v.Value), true
	}
	return nil, false
}

func osWriteFile(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	data, ok := osDataArg(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "bytes/string", Found: args[1].TypeName()}
	}
	if lim := vm.ConfigFromContext(ctx).MaxBytesLen; lim > 0 && len(data) > lim {
		return nil, vm.ErrBytesLimit
	}
	return module.WrapError(os.WriteFile(name, data, 0o644)), nil
}

func osAppendFile(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileWrite {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	name, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	data, ok := osDataArg(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "bytes/string", Found: args[1].TypeName()}
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return module.WrapError(err), nil
	}
	defer func() { _ = f.Close() }()
	_, err = f.Write(data)
	return module.WrapError(err), nil
}

func osGlob(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if !vm.PermissionsFromContext(ctx).AllowFileRead {
		return nil, vm.ErrNotPermitted
	}
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	pattern, ok := vm.ToString(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "string(compatible)", Found: args[0].TypeName()}
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return module.WrapError(err), nil
	}
	maxLen := vm.ConfigFromContext(ctx).MaxStringLen
	arr := &vm.Array{Value: make([]vm.Object, 0, len(matches))}
	for _, m := range matches {
		if len(m) > maxLen {
			return nil, vm.ErrStringLimit
		}
		arr.Value = append(arr.Value, &vm.String{Value: m})
	}
	return arr, nil
}
