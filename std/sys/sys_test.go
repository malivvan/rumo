package sys_test

import (
	"os"
	"runtime"
	"syscall"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

func TestSysRuntime(t *testing.T) {
	require.Module(t, "sys").Call("os").Expect(runtime.GOOS)
	require.Module(t, "sys").Call("arch").Expect(runtime.GOARCH)
	require.Module(t, "sys").Call("compiler").Expect(runtime.Compiler)
	require.Module(t, "sys").Call("go_version").Expect(runtime.Version())
	require.Module(t, "sys").Call("num_cpu").Expect(int64(runtime.NumCPU()))
}

func TestSysProcess(t *testing.T) {
	require.Module(t, "sys").Call("getpid").ExpectNoError()
	require.Module(t, "sys").Call("getppid").ExpectNoError()
	require.Module(t, "sys").Call("getuid").ExpectNoError()
	require.Module(t, "sys").Call("getgid").ExpectNoError()
	require.Module(t, "sys").Call("geteuid").ExpectNoError()
	require.Module(t, "sys").Call("getegid").ExpectNoError()
	require.Module(t, "sys").Call("hostname").ExpectNoError()
	require.Module(t, "sys").Call("page_size").ExpectNoError()
}

func TestSysEnv(t *testing.T) {
	call := func(name string, args ...interface{}) require.CallRes {
		return require.Module(t, "sys").CallWithPermissions(vm.UnrestrictedPermissions(), name, args...)
	}
	call("setenv", "RUMO_SYS_TEST", "hello").ExpectNoError()
	call("getenv", "RUMO_SYS_TEST").Expect("hello")
	call("expand_env", "value=$RUMO_SYS_TEST").Expect("value=hello")
	call("unsetenv", "RUMO_SYS_TEST").ExpectNoError()
	call("getenv", "RUMO_SYS_TEST").Expect("")

	// Deny-all callers cannot read or write the environment.
	require.Module(t, "sys").Call("getenv", "RUMO_SYS_TEST").ExpectError()
	require.Module(t, "sys").Call("setenv", "RUMO_SYS_TEST", "x").ExpectError()
}

func TestSysErrno(t *testing.T) {
	require.Module(t, "sys").Call("errno_str", int64(syscall.ENOENT)).Expect(syscall.ENOENT.Error())
}

func TestSysEnvironAndLookupEnv(t *testing.T) {
	call := func(perms vm.Permissions, name string, args ...interface{}) require.CallRes {
		return require.Module(t, "sys").CallWithPermissions(perms, name, args...)
	}
	read := vm.Permissions{AllowEnvRead: true}
	t.Setenv("RUMO_SYS_ENVIRON", "value")

	env := call(read, "environ")
	env.ExpectNoError()
	arr, ok := env.O.(*vm.Array)
	if !ok {
		t.Fatalf("environ = %T, want *vm.Array", env.O)
	}
	found := false
	for _, e := range arr.Value {
		if s, ok := e.(*vm.String); ok && s.Value == "RUMO_SYS_ENVIRON=value" {
			found = true
		}
	}
	if !found {
		t.Fatal("environ did not include the test variable")
	}

	got := call(read, "lookup_env", "RUMO_SYS_ENVIRON")
	got.ExpectNoError()
	pair, ok := got.O.(*vm.Array)
	if !ok || len(pair.Value) != 2 {
		t.Fatalf("lookup_env = %v, want [value, true]", got.O)
	}
	if s, ok := pair.Value[0].(*vm.String); !ok || s.Value != "value" {
		t.Fatalf("lookup_env value = %v", pair.Value[0])
	}
	if pair.Value[1] != vm.TrueValue {
		t.Fatalf("lookup_env found flag = %v, want true", pair.Value[1])
	}

	missing := call(read, "lookup_env", "RUMO_SYS_ENVIRON_ABSENT")
	missing.ExpectNoError()
	missPair, ok := missing.O.(*vm.Array)
	if !ok || len(missPair.Value) != 2 {
		t.Fatalf("lookup_env missing = %v", missing.O)
	}
	if missPair.Value[0] != vm.UndefinedValue || missPair.Value[1] != vm.FalseValue {
		t.Fatalf("lookup_env missing = %v, want [undefined, false]", missPair.Value)
	}

	// Reading the environment stays denied without AllowEnvRead.
	call(vm.Permissions{}, "environ").ExpectError()
	call(vm.Permissions{}, "lookup_env", "RUMO_SYS_ENVIRON").ExpectError()
}

func TestSysArgumentValidation(t *testing.T) {
	call := func(name string, args ...interface{}) require.CallRes {
		return require.Module(t, "sys").CallWithPermissions(vm.UnrestrictedPermissions(), name, args...)
	}
	call("errno_str").ExpectError()
	call("errno_str", vm.UndefinedValue).ExpectError()
	call("getenv").ExpectError()
	call("setenv", "only-key").ExpectError()
	call("lookup_env").ExpectError()
	call("expand_env").ExpectError()
	call("kill", "not-an-int", int64(0)).ExpectError()
	call("exit", "not-an-int").ExpectError()
}

func TestSysKillDeniedWithoutExec(t *testing.T) {
	require.Module(t, "sys").Call("kill", int64(0), int64(0)).ExpectError()
}

func TestSysKillSignalZero(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal 0 is not a no-op on windows")
	}
	// Signal 0 only checks that the process exists, so this is safe to run
	// against the test process itself.
	require.Module(t, "sys").
		CallWithPermissions(vm.Permissions{AllowExec: true}, "kill", int64(os.Getpid()), int64(0)).
		ExpectNoError()
}
