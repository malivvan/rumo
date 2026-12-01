package require

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
)

type errStub struct{}

func (errStub) Error() string { return "stub failure" }

// TestAssertionFailureModes drives every assertion's failure path in a child
// process, so the helpers' reporting (error trace, expected/actual, message
// formatting) is exercised without failing this suite.
func TestAssertionFailureModes(t *testing.T) {
	if mode := os.Getenv("RUMO_REQUIRE_FAIL_MODE"); mode != "" {
		switch mode {
		case "fail":
			Fail(t, "boom")
		case "fail-formatted":
			Fail(t, "boom %d", 7)
		case "equal-int":
			Equal(t, 1, 2)
		case "equal-string":
			Equal(t, "a", "b")
		case "equal-string-message":
			Equal(t, "a", "b", "context %d", 7)
		case "equal-bytes":
			Equal(t, []byte("a"), []byte("b"))
		case "equal-strings":
			Equal(t, []string{"a"}, []string{"b"})
		case "equal-ints":
			Equal(t, []int{1}, []int{2})
		case "equal-object-slice":
			Equal(t, []vm.Object{&vm.Int{Value: 1}}, []vm.Object{&vm.Int{Value: 2}})
		case "noerror":
			NoError(t, errStub{})
		case "error":
			Error(t, nil)
		case "nil":
			Nil(t, 1)
		case "notnil":
			NotNil(t, nil)
		case "true":
			True(t, false)
		case "false":
			False(t, true)
		case "istype":
			IsType(t, 1, "1")
		default:
			t.Fatalf("unknown mode %q", mode)
		}
		return
	}

	modes := []string{
		"fail", "fail-formatted",
		"equal-int", "equal-string", "equal-string-message",
		"equal-bytes", "equal-strings", "equal-ints", "equal-object-slice",
		"noerror", "error", "nil", "notnil", "true", "false", "istype",
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestAssertionFailureModes$")
			cmd.Env = append(os.Environ(), "RUMO_REQUIRE_FAIL_MODE="+mode)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("mode %q did not fail; output:\n%s", mode, out)
			}
			if !strings.Contains(string(out), "Error trace") {
				t.Errorf("mode %q: output has no error trace:\n%s", mode, out)
			}
		})
	}
}

// TestExpect covers the script-running helper: the "out" variable is compared
// against the expected value.
func TestExpect(t *testing.T) {
	Expect(t, `out := 1 + 1`, int64(2)) // Variable.Value() yields int64 for ints
	Expect(t, `out := "a" + "b"`, "ab")
	Expect(t, `out := len([1, 2])`, int64(2))
}

// TestModuleUnknown covers the missing-module path of Module.
func TestModuleUnknown(t *testing.T) {
	res := Module(t, "no-such-module")
	if res.E == nil {
		t.Fatal("expected an error for an unknown module")
	}
	// Chained calls short-circuit once an error is recorded.
	if got := res.Call("anything"); got.E == nil {
		t.Error("Call after a failed Module should keep the error")
	}
}

// TestCallErrors covers CallRes error paths: an unknown function and an
// argument type the module rejects.
func TestCallErrors(t *testing.T) {
	res := Module(t, "text").Call("no_such_function")
	Error(t, res.E)

	// Wrong argument counts and unconvertible types are Go errors.
	res = Module(t, "text").Call("repeat")
	Error(t, res.E)
	res = Module(t, "text").Call("repeat", "a", "not an int")
	Error(t, res.E)
}
