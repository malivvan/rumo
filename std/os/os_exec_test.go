package os

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
)

// isInvalidArgument reports whether err is the argument-type rejection the
// stdlib returns for a wrong argument.
func isInvalidArgument(err error) bool {
	var argErr vm.ErrInvalidArgumentType
	return errors.As(err, &argErr)
}

// callMapMethod invokes a builtin stored in a returned module map.
func callMapMethod(t *testing.T, ctx context.Context, m *vm.Map, name string, args ...vm.Object) (vm.Object, error) {
	t.Helper()
	fn, ok := m.Value[name].(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("map has no builtin %q", name)
	}
	return fn.Value(ctx, args...)
}

// TestExecPermissionsAndArgs covers exec/find_process/start_process argument
// validation and the deny-by-default permission gate.
func TestExecPermissionsAndArgs(t *testing.T) {
	ctx := ctxWith(vm.UnrestrictedPermissions())
	denied := context.Background()

	if _, err := osExec(denied, str("echo")); err != vm.ErrNotPermitted {
		t.Errorf("exec without permission: err = %v, want ErrNotPermitted", err)
	}
	if _, err := osFindProcess(denied, &vm.Int{Value: 1}); err != vm.ErrNotPermitted {
		t.Errorf("find_process without permission: err = %v, want ErrNotPermitted", err)
	}
	if _, err := osStartProcess(denied, str("echo")); err != vm.ErrNotPermitted {
		t.Errorf("start_process without permission: err = %v, want ErrNotPermitted", err)
	}

	if _, err := osExec(ctx); err != vm.ErrWrongNumArguments {
		t.Errorf("exec(): err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := osExec(ctx, vm.UndefinedValue); !isInvalidArgument(err) {
		t.Errorf("exec(int): err = %v, want invalid argument", err)
	}
	if _, err := osExec(ctx, str("echo"), vm.UndefinedValue); !isInvalidArgument(err) {
		t.Errorf("exec(echo, int): err = %v, want invalid argument", err)
	}

	if _, err := osFindProcess(ctx); err != vm.ErrWrongNumArguments {
		t.Errorf("find_process(): err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := osFindProcess(ctx, str("x")); !isInvalidArgument(err) {
		t.Errorf("find_process(string): err = %v, want invalid argument", err)
	}
	if _, err := osFindProcess(ctx, &vm.Int{Value: int64(os.Getpid())}); err != nil {
		t.Errorf("find_process(pid): %v", err)
	}

	if _, err := osStartProcess(ctx); err != vm.ErrWrongNumArguments {
		t.Errorf("start_process(): err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := osStartProcess(ctx, vm.UndefinedValue, &vm.Array{}, str(""), &vm.Array{}); !isInvalidArgument(err) {
		t.Errorf("start_process(int): err = %v, want invalid argument", err)
	}
	if _, err := osStartProcess(ctx, str("x"), str("a"), str(""), &vm.Array{}); !isInvalidArgument(err) {
		t.Errorf("start_process(argv not array): err = %v, want invalid argument", err)
	}
	if _, err := osStartProcess(ctx, str("x"), &vm.Array{Value: []vm.Object{&vm.Int{Value: 1}}}, str(""), &vm.Array{}); !isInvalidArgument(err) {
		t.Errorf("start_process(argv[int]): err = %v, want invalid argument", err)
	}
	if _, err := osStartProcess(ctx, str("x"), &vm.Array{}, vm.UndefinedValue, &vm.Array{}); !isInvalidArgument(err) {
		t.Errorf("start_process(dir not string): err = %v, want invalid argument", err)
	}
	if _, err := osStartProcess(ctx, str("x"), &vm.Array{}, str(""), &vm.Int{Value: 1}); !isInvalidArgument(err) {
		t.Errorf("start_process(env not array): err = %v, want invalid argument", err)
	}
	// A missing binary is reported as an error value, not a Go error.
	res, err := osStartProcess(ctx, str("/nonexistent/rumo-test-binary"), &vm.Array{}, str(""), &vm.Array{})
	if err != nil {
		t.Fatalf("start_process(missing binary): %v", err)
	}
	if !isErrorObject(res) {
		t.Errorf("start_process(missing binary) = %T, want error value", res)
	}
}

// TestExecRunsCommand covers makeOSExecCommand end to end: the returned map's
// setters and output helpers drive a real command.
func TestExecRunsCommand(t *testing.T) {
	ctx := ctxWith(vm.UnrestrictedPermissions())

	obj, err := osExec(ctx, str("echo"), str("hello"), str("rumo"))
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	cmdMap, ok := obj.(*vm.Map)
	if !ok {
		t.Fatalf("exec returned %T, want *vm.Map", obj)
	}

	// Setter validation.
	if _, err := callMapMethod(t, ctx, cmdMap, "set_path"); err != vm.ErrWrongNumArguments {
		t.Errorf("set_path(): %v", err)
	}
	if _, err := callMapMethod(t, ctx, cmdMap, "set_path", vm.UndefinedValue); !isInvalidArgument(err) {
		t.Errorf("set_path(undefined): %v", err)
	}
	if _, err := callMapMethod(t, ctx, cmdMap, "set_dir", vm.UndefinedValue); !isInvalidArgument(err) {
		t.Errorf("set_dir(undefined): %v", err)
	}
	if _, err := callMapMethod(t, ctx, cmdMap, "set_env", str("x")); !isInvalidArgument(err) {
		t.Errorf("set_env(string): %v", err)
	}
	if _, err := callMapMethod(t, ctx, cmdMap, "set_env", &vm.Array{Value: []vm.Object{&vm.Int{Value: 1}}}); !isInvalidArgument(err) {
		t.Errorf("set_env(array[int]): %v", err)
	}
	if _, err := callMapMethod(t, ctx, cmdMap, "process"); err == nil {
		t.Error("process() before start should fail")
	}
	if _, err := callMapMethod(t, ctx, cmdMap, "output", str("x")); err != vm.ErrWrongNumArguments {
		t.Errorf("output(extra arg): %v", err)
	}

	// combined_output captures stdout and stderr.
	out, err := callMapMethod(t, ctx, cmdMap, "combined_output")
	if err != nil {
		t.Fatalf("combined_output: %v", err)
	}
	got := string(out.(*vm.Bytes).Value)
	if strings.TrimSpace(got) != "hello rumo" {
		t.Errorf("combined_output = %q, want %q", got, "hello rumo\n")
	}

	// A missing binary yields an error value.
	missing, err := osExec(ctx, str("/nonexistent/rumo-test-binary"))
	if err != nil {
		t.Fatalf("exec(missing): %v", err)
	}
	res, err := callMapMethod(t, ctx, missing.(*vm.Map), "combined_output")
	if err != nil {
		t.Fatalf("combined_output(missing): %v", err)
	}
	if !isErrorObject(res) {
		t.Errorf("combined_output(missing) = %T, want error value", res)
	}
}

// TestExecOutputLimitsAndCancellation covers the bounded output buffer, the
// bytes limit and the cancellation path of execOutput.
func TestExecOutputLimitsAndCancellation(t *testing.T) {
	// The limited buffer refuses writes beyond the limit.
	buf := &limitedBuffer{limit: 4}
	if _, err := buf.Write([]byte("ab")); err != nil {
		t.Fatalf("write within limit: %v", err)
	}
	if _, err := buf.Write([]byte("cde")); err != vm.ErrBytesLimit {
		t.Fatalf("write beyond limit: err = %v, want ErrBytesLimit", err)
	}
	if !buf.exceeded {
		t.Error("limitedBuffer.exceeded = false after a rejected write")
	}
	unlimited := &limitedBuffer{}
	if _, err := unlimited.Write([]byte("anything")); err != nil {
		t.Fatalf("unlimited write: %v", err)
	}

	// Executing with a tiny MaxBytesLen fails with the same sentinel.
	cfg := &vm.Config{MaxBytesLen: 2, Permissions: vm.UnrestrictedPermissions()}
	ctx := vmCtx(t, vm.UnrestrictedPermissions(), cfg, nil, "")
	obj, err := osExec(ctx, str("echo"), str("too long"))
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if _, err := callMapMethod(t, ctx, obj.(*vm.Map), "output"); err != vm.ErrBytesLimit {
		t.Errorf("output over MaxBytesLen: err = %v, want ErrBytesLimit", err)
	}

	// A cancelled context aborts before the command runs.
	cancelled, cancel := context.WithCancel(ctxWith(vm.UnrestrictedPermissions()))
	cancel()
	obj, err = osExec(ctxWith(vm.UnrestrictedPermissions()), str("echo"))
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if _, err := callMapMethod(t, cancelled, obj.(*vm.Map), "combined_output"); err != vm.ErrVMAborted {
		t.Errorf("combined_output(cancelled): err = %v, want ErrVMAborted", err)
	}
}

// TestExit covers osExit's permission and argument validation plus the actual
// exit in a child process.
func TestExit(t *testing.T) {
	if os.Getenv("RUMO_TEST_OS_EXIT") != "" {
		code, err := strconv.Atoi(os.Getenv("RUMO_TEST_OS_EXIT"))
		if err != nil {
			code = 3
		}
		_, _ = osExit(ctxWith(vm.UnrestrictedPermissions()), &vm.Int{Value: int64(code)})
		return // not reached
	}

	if _, err := osExit(context.Background(), &vm.Int{}); err != vm.ErrNotPermitted {
		t.Errorf("exit without permission: err = %v, want ErrNotPermitted", err)
	}
	ctx := ctxWith(vm.UnrestrictedPermissions())
	if _, err := osExit(ctx); err != vm.ErrWrongNumArguments {
		t.Errorf("exit(): err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := osExit(ctx, vm.UndefinedValue); !isInvalidArgument(err) {
		t.Errorf("exit(string): err = %v, want invalid argument", err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestExit$")
	cmd.Env = append(os.Environ(), "RUMO_TEST_OS_EXIT=7")
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("child did not exit with an error: %v", err)
	}
	if exitErr.ExitCode() != 7 {
		t.Errorf("child exit code = %d, want 7", exitErr.ExitCode())
	}
}

// TestClearEnv covers clearenv, restoring the environment afterwards.
func TestClearEnv(t *testing.T) {
	saved := os.Environ()
	t.Cleanup(func() {
		os.Clearenv()
		for _, kv := range saved {
			if k, v, ok := strings.Cut(kv, "="); ok {
				_ = os.Setenv(k, v)
			}
		}
	})

	if _, err := osClearenv(context.Background()); err != vm.ErrNotPermitted {
		t.Errorf("clearenv without permission: err = %v, want ErrNotPermitted", err)
	}
	ctx := ctxWith(vm.UnrestrictedPermissions())
	if _, err := osClearenv(ctx, str("x")); err != vm.ErrWrongNumArguments {
		t.Errorf("clearenv(x): err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := osClearenv(ctx); err != nil {
		t.Fatalf("clearenv: %v", err)
	}
	if got := os.Environ(); len(got) != 0 {
		t.Errorf("environment after clearenv has %d entries, want 0", len(got))
	}
}

// TestStartProcessAndProcessMap covers start_process plus the process map's
// kill/release/signal/wait helpers via a real child process. The child is this
// test binary started with a no-op test filter: unlike an external command it
// is guaranteed to exist on every platform, and it inherits the parent's
// environment because an empty environment is not portable (Windows refuses to
// start a process without one).
func TestStartProcessAndProcessMap(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skipf("cannot locate the test binary: %v", err)
	}
	env := make([]vm.Object, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		env = append(env, str(kv))
	}
	ctx := ctxWith(vm.UnrestrictedPermissions())

	obj, ferr := osStartProcess(ctx,
		str(self),
		&vm.Array{Value: []vm.Object{str(self), str("-test.run=^$")}},
		str(""),
		&vm.Array{Value: env},
	)
	if ferr != nil {
		t.Fatalf("start_process: %v", ferr)
	}
	procMap, ok := obj.(*vm.Map)
	if !ok {
		t.Fatalf("start_process returned %T (%v), want *vm.Map", obj, obj)
	}

	if _, err := callMapMethod(t, ctx, procMap, "signal"); err != vm.ErrWrongNumArguments {
		t.Errorf("signal(): %v", err)
	}
	if _, err := callMapMethod(t, ctx, procMap, "signal", str("x")); !isInvalidArgument(err) {
		t.Errorf("signal(string): %v", err)
	}
	if _, err := callMapMethod(t, ctx, procMap, "wait", str("x")); err != vm.ErrWrongNumArguments {
		t.Errorf("wait(extra): %v", err)
	}

	res, err := callMapMethod(t, ctx, procMap, "wait")
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if isErrorObject(res) {
		t.Fatalf("wait returned an error value: %v", res)
	}
	if _, err := callMapMethod(t, ctx, procMap, "release"); err != nil {
		t.Errorf("release: %v", err)
	}
}
