package sys_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

// restoreEnv snapshots the environment and restores it when the test ends, so
// clearenv/unsetenv tests cannot leak into other tests.
func restoreEnv(t *testing.T) {
	t.Helper()
	saved := os.Environ()
	t.Cleanup(func() {
		os.Clearenv()
		for _, kv := range saved {
			if k, v, ok := strings.Cut(kv, "="); ok {
				_ = os.Setenv(k, v)
			}
		}
	})
}

// TestSysEnvPermissions covers the deny-by-default gates and the granted
// paths of the environment helpers.
func TestSysEnvPermissions(t *testing.T) {
	restoreEnv(t)
	m := require.Module(t, "sys")

	// Denied without permissions.
	m.Call("getenv", "PATH").ExpectError()
	m.Call("setenv", "RUMO_SYS_TEST", "1").ExpectError()
	m.Call("unsetenv", "RUMO_SYS_TEST").ExpectError()
	m.Call("environ").ExpectError()
	m.Call("lookup_env", "PATH").ExpectError()
	m.Call("expand_env", "$PATH").ExpectError()
	m.Call("clearenv").ExpectError()
	m.Call("kill", os.Getpid(), 0).ExpectError()
	m.Call("exit", 0).ExpectError()

	perms := vm.UnrestrictedPermissions()

	// setenv/getenv round-trip (no error is reported as true).
	m.CallWithPermissions(perms, "setenv", "RUMO_SYS_TEST", "value").Expect(true)
	m.CallWithPermissions(perms, "getenv", "RUMO_SYS_TEST").Expect("value")
	m.CallWithPermissions(perms, "expand_env", "prefix-$RUMO_SYS_TEST").Expect("prefix-value")

	environ := m.CallWithPermissions(perms, "environ")
	environ.ExpectNoError()
	found := false
	for _, e := range environ.O.(*vm.Array).Value {
		if e.(*vm.String).Value == "RUMO_SYS_TEST=value" {
			found = true
		}
	}
	if !found {
		t.Errorf("environ does not contain the variable set through sys.setenv")
	}

	lookup := m.CallWithPermissions(perms, "lookup_env", "RUMO_SYS_TEST")
	lookup.ExpectNoError()
	pair := lookup.O.(*vm.Array).Value
	if got := pair[0].(*vm.String).Value; got != "value" {
		t.Errorf("lookup_env value = %q, want %q", got, "value")
	}
	if pair[1] != vm.TrueValue {
		t.Errorf("lookup_env found flag = %v, want true", pair[1])
	}

	// A missing variable reports [undefined, false].
	missing := m.CallWithPermissions(perms, "lookup_env", "RUMO_SYS_MISSING")
	missing.ExpectNoError()
	pair = missing.O.(*vm.Array).Value
	if pair[0] != vm.UndefinedValue || pair[1] != vm.FalseValue {
		t.Errorf("lookup_env(missing) = %v, want [undefined false]", pair)
	}

	// unsetenv removes the variable; a missing variable is still "no error".
	m.CallWithPermissions(perms, "unsetenv", "RUMO_SYS_TEST").Expect(true)
	m.CallWithPermissions(perms, "unsetenv", "RUMO_SYS_TEST").Expect(true)
	if _, ok := os.LookupEnv("RUMO_SYS_TEST"); ok {
		t.Error("variable still set after sys.unsetenv")
	}

	// clearenv empties the environment (restoreEnv reinstates it).
	m.CallWithPermissions(perms, "clearenv").ExpectNoError()
	if got := os.Environ(); len(got) != 0 {
		t.Errorf("environment after sys.clearenv has %d entries, want 0", len(got))
	}
}

// TestSysEnvArgumentValidation covers argument checking for the environment
// helpers.
func TestSysEnvArgumentValidation(t *testing.T) {
	restoreEnv(t)
	perms := vm.UnrestrictedPermissions()
	m := require.Module(t, "sys")

	for _, c := range []struct {
		fn   string
		args []interface{}
	}{
		{"setenv", nil},
		{"setenv", []interface{}{"a"}},
		{"setenv", []interface{}{vm.UndefinedValue, "b"}},
		{"setenv", []interface{}{"a", vm.UndefinedValue}},
		{"getenv", nil},
		{"getenv", []interface{}{vm.UndefinedValue}},
		{"unsetenv", nil},
		{"unsetenv", []interface{}{vm.UndefinedValue}},
		{"lookup_env", nil},
		{"lookup_env", []interface{}{vm.UndefinedValue}},
		{"expand_env", nil},
		{"expand_env", []interface{}{vm.UndefinedValue}},
		{"clearenv", []interface{}{"extra"}},
	} {
		if res := m.CallWithPermissions(perms, c.fn, c.args...); res.E == nil {
			t.Errorf("%s(%v) did not return an error", c.fn, c.args)
		}
	}
}

// TestSysStringLimits covers the MaxStringLen enforcement of expand_env and
// errno_str.
func TestSysStringLimits(t *testing.T) {
	restoreEnv(t)
	_ = os.Setenv("RUMO_LONG", strings.Repeat("x", 32))

	perms := vm.UnrestrictedPermissions()
	m := require.Module(t, "sys")

	// errno_str renders the platform message for an errno.
	want := syscall.Errno(2).Error()
	m.Call("errno_str", 2).Expect(want)
	m.Call("errno_str").ExpectError()
	m.Call("errno_str", vm.UndefinedValue).ExpectError()

	// A truncated limit rejects the expanded string instead of growing it.
	cfg := &vm.Config{MaxStringLen: 4, Permissions: perms}
	machine := vm.NewVM(context.Background(), &vm.Bytecode{MainFunction: &vm.CompiledFunction{}}, nil, cfg)
	ctx := machine.Context()
	res := m.CallWithContext(ctx, "expand_env", "$RUMO_LONG")
	if res.E != vm.ErrStringLimit && !errors.Is(res.E, vm.ErrStringLimit) {
		t.Errorf("expand_env over MaxStringLen: err = %v, want ErrStringLimit", res.E)
	}
}

// TestSysKill covers signal delivery: signal 0 probes a process without
// terminating it, and an invalid signal is reported as an error value.
func TestSysKill(t *testing.T) {
	perms := vm.UnrestrictedPermissions()
	m := require.Module(t, "sys")

	if runtime.GOOS == "windows" || runtime.GOOS == "js" {
		t.Skipf("signals are not supported on %s", runtime.GOOS)
	}

	m.CallWithPermissions(perms, "kill", os.Getpid(), 0).Expect(true)
	m.CallWithPermissions(perms, "kill").ExpectError()
	m.CallWithPermissions(perms, "kill", vm.UndefinedValue, 0).ExpectError()
	m.CallWithPermissions(perms, "kill", os.Getpid(), vm.UndefinedValue).ExpectError()

	// Killing a non-existent process yields an error value.
	res := m.CallWithPermissions(perms, "kill", 1<<30-1, int(syscall.SIGTERM))
	require.NoError(t, res.E)
	require.IsType(t, &vm.Error{}, res.O)
}

// TestSysExit covers exit's validation and the real exit in a child process.
func TestSysExit(t *testing.T) {
	if os.Getenv("RUMO_TEST_SYS_EXIT") != "" {
		// sys.exit terminates the process with the requested code.
		require.Module(t, "sys").CallWithPermissions(vm.UnrestrictedPermissions(), "exit", 5)
		return
	}

	perms := vm.UnrestrictedPermissions()
	m := require.Module(t, "sys")
	m.CallWithPermissions(perms, "exit").ExpectError()
	m.CallWithPermissions(perms, "exit", vm.UndefinedValue).ExpectError()

	cmd := exec.Command(os.Args[0], "-test.run=^TestSysExit$")
	cmd.Env = append(os.Environ(), "RUMO_TEST_SYS_EXIT=1")
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("child did not exit with an error: %v", err)
	}
	if exitErr.ExitCode() != 5 {
		t.Errorf("child exit code = %d, want 5", exitErr.ExitCode())
	}
}
