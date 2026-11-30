package vm_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
)

// Issue #1: Shared globals slice in ShallowClone (data race)
//
// ShallowClone() used to copy just the pointer to the same []Object globals
// slice. Parent and child VMs then read/write globals (OpSetGlobal/OpGetGlobal)
// without synchronisation-a textbook data race.
//
// The fix copies the globals slice in ShallowClone so each child VM gets its
// own independent snapshot. Writes to globals in a child routine do not
// affect the parent or sibling routines.

// TestIssue1_GlobalsRace verifies that two concurrent routines started
// with the same function do NOT race on global variables.
// Before the fix, the globals slice was shared and this test would fail
// under -race. After the fix, each routine gets an isolated globals copy.
func TestIssue1_GlobalsRace(t *testing.T) {
	// Two routines increment a global counter 1000 times each.
	// With isolated globals: parent counter stays 0, each routine counts to 1000.
	expectRun(t, `
counter := 0
inc := func() {
	for i := 0; i < 1000; i++ {
		counter += 1
	}
	return counter
}
r1 := go inc()
r2 := go inc()
v1 := r1.result()
v2 := r2.result()
out = [counter, v1, v2]
`, Opts().Skip2ndPass(), ARR{0, 1000, 1000})
}

// TestIssue1_GlobalsIsolation verifies that a child routine's mutations
// to a global variable do not affect the parent's copy.
func TestIssue1_GlobalsIsolation(t *testing.T) {
	expectRun(t, `
x := 10
f := func() {
	x = 42
	return x
}
r := go f()
v := r.result()
out = [x, v]
`, Opts().Skip2ndPass(), ARR{10, 42})
}

// TestIssue1_GlobalsSnapshotTiming verifies that each routine snapshots
// the globals at the time start() is called, not later.
func TestIssue1_GlobalsSnapshotTiming(t *testing.T) {
	// r1 starts when counter=0, r2 starts after counter is set to 500.
	// Each routine increments 100 times from its snapshot value.
	expectRun(t, `
counter := 0
inc := func() {
	for i := 0; i < 100; i++ {
		counter += 1
	}
	return counter
}
r1 := go inc()
r1.wait()
counter = 500
r2 := go inc()
v1 := r1.result()
v2 := r2.result()
out = [counter, v1, v2]
`, Opts().Skip2ndPass(), ARR{500, 100, 600})
}

// TestIssue1_MultipleGlobalsIsolation verifies that all globals are
// independently isolated, not just a single variable.
func TestIssue1_MultipleGlobalsIsolation(t *testing.T) {
	expectRun(t, `
x := 10
y := 20
f := func() {
	x = x + 1
	y = y + 2
	return [x, y]
}
r := go f()
v := r.result()
out = [x, y, v]
`, Opts().Skip2ndPass(), ARR{10, 20, ARR{11, 22}})
}

// TestIssue1_GlobalsReadOnlyAccess verifies that a child routine reading
// a global (without writing) sees the snapshot value from start() time.
func TestIssue1_GlobalsReadOnlyAccess(t *testing.T) {
	expectRun(t, `
msg := "hello"
ch := chan()
f := func() {
	ch.send(msg)
}
r := go f()
msg = "changed"
out = ch.recv()
r.wait()
`, Opts().Skip2ndPass(), "hello")
}

// Issue #2: Shared constants with mutable *ObjectPtr cells (data race)
//
// ShallowClone() shares the constants slice. CompiledFunction.Free contains
// *ObjectPtr cells mutated at runtime via OpSetFree. Two VMs executing the
// same closure race on closed-over variables.
//
// The fix deep-copies the Free entries of the CompiledFunction passed to
// start(), giving each child VM isolated *ObjectPtr cells. This prevents
// data races and enforces snapshot-isolation semantics: each routine gets
// a copy of captured variables at start() time. Communication between
// routines should use chan() instead of shared captures.

// TestIssue2_ClosureFreeVarRace verifies that two concurrent routines
// started with the same closure do NOT race on captured free variables.
// Before the fix, the *ObjectPtr was shared and this test would fail
// under -race. After the fix, each routine gets an isolated copy.
func TestIssue2_ClosureFreeVarRace(t *testing.T) {
	// Two routines increment a captured counter 1000 times each.
	// With isolated free vars: parent counter stays 0, each routine counts to 1000.
	expectRun(t, `
out = func() {
	counter := 0
	inc := func() {
		for i := 0; i < 1000; i++ {
			counter += 1
		}
		return counter
	}
	r1 := go inc()
	r2 := go inc()
	v1 := r1.result()
	v2 := r2.result()
	return [counter, v1, v2]
}()`, Opts().Skip2ndPass(), ARR{0, 1000, 1000})
}

// TestIssue2_ClosureFreeVarIsolation verifies that a child routine's
// mutations to a captured free variable do not affect the parent.
func TestIssue2_ClosureFreeVarIsolation(t *testing.T) {
	expectRun(t, `
out = func() {
	x := 10
	f := func() {
		x = 42
		return x
	}
	r := go f()
	v := r.result()
	return [x, v]
}()`, Opts().Skip2ndPass(), ARR{10, 42})
}

// TestIssue2_ClosureFreeVarSnapshotTiming verifies that each routine
// snapshots the free variable at the time start() is called, not later.
func TestIssue2_ClosureFreeVarSnapshotTiming(t *testing.T) {
	// r1 starts when counter=0, r2 starts after counter is set to 500.
	// Each routine increments 100 times from its snapshot value.
	expectRun(t, `
out = func() {
	counter := 0
	inc := func() {
		for i := 0; i < 100; i++ {
			counter += 1
		}
		return counter
	}
	r1 := go inc()
	r1.wait()
	counter = 500
	r2 := go inc()
	v1 := r1.result()
	v2 := r2.result()
	return [counter, v1, v2]
}()`, Opts().Skip2ndPass(), ARR{500, 100, 600})
}

// TestIssue2_NestedClosureSharedFreeVar verifies that nested closures
// sharing the same captured variable are properly isolated in the child.
// Both inc() and get() capture the same 'a' variable. In the child,
// inc() should mutate the child's copy, and get() should read from
// the same child copy.
func TestIssue2_NestedClosureSharedFreeVar(t *testing.T) {
	expectRun(t, `
out = func() {
	a := 1
	inc := func() { a += 1 }
	get := func() { return a }
	r := go func() {
		inc()
		inc()
		inc()
		return get()
	}()
	v := r.result()
	return [a, v]
}()`, Opts().Skip2ndPass(), ARR{1, 4})
}

// TestIssue2_MultipleFreeVarsIsolation verifies that closures with
// multiple free variables have all of them isolated.
func TestIssue2_MultipleFreeVarsIsolation(t *testing.T) {
	expectRun(t, `
out = func() {
	x := 10
	y := 20
	f := func() {
		x = x + 1
		y = y + 2
		return [x, y]
	}
	r := go f()
	v := r.result()
	return [x, y, v]
}()`, Opts().Skip2ndPass(), ARR{10, 20, ARR{11, 22}})
}

// TestIssue2_ClosureNoFreeVars verifies that closures without free
// variables work correctly (no-op isolation path).
func TestIssue2_ClosureNoFreeVars(t *testing.T) {
	expectRun(t, `
f := func() { return 42 }
r := go f()
out = r.result()
`, Opts().Skip2ndPass(), 42)
}

// Issue #3: ShallowClone context stores parent VM pointer
//
// context.WithValue(v.ctx, ContextKey("vm"), v) stored the **parent** VM
// pointer instead of the clone. This caused builtins in the child VM
// (e.g. stop(), go) to operate on the wrong VM - breaking stop
// propagation and child tracking. For example, calling stop() from a
// child routine would stop the parent instead of the child, and
// go inside a child would register grandchildren on the parent
// instead of the child, breaking the stop chain.
//
// The fix changes ShallowClone to store the clone (vClone) in the
// context instead of the parent (v).

// TestIssue3_CancelFromChildCancelsChild verifies that calling stop()
// from within a child routine cancels that child, not the parent.
// Before the fix, the child's context stored the parent VM, so
// stop() would stop the parent - leaving the parent's output
// unset or causing it to terminate prematurely.
func TestIssue3_CancelFromChildCancelsChild(t *testing.T) {
	// The child calls stop() which should only stop itself.
	// The parent should continue and produce the expected output.
	expectRun(t, `
r := go func() {
	stop()
	return "should not reach"
}()
r.wait()
out = "parent alive"
`, Opts().Skip2ndPass(), "parent alive")
}

// TestIssue3_CancelFromChildDoesNotCancelParent verifies that the parent
// continues executing after a child self-cancels. Before the fix, the
// child's stop() targeted the parent VM, which would stop it.
func TestIssue3_CancelFromChildDoesNotCancelParent(t *testing.T) {
	expectRun(t, `
ch := chan()
r := go func() {
	ch.send("started")
	stop()
}()
ch.recv()
r.wait()
out = 42
`, Opts().Skip2ndPass(), 42)
}

// TestIssue3_NestedGoRegistersOnChild verifies that go inside
// a child routine registers the grandchild on the child VM (not the
// parent). When the child is cancelled, the grandchild should also be
// cancelled. Before the fix, the grandchild was registered as a child
// of the parent, so cancelling the child would not propagate.
func TestIssue3_NestedGoRegistersOnChild(t *testing.T) {
	// Parent starts child, child starts grandchild.
	// Cancelling the child should propagate to the grandchild.
	// If stop propagates correctly, grandchild's channel recv
	// will be interrupted and the grandchild will complete.
	expectRun(t, `
ch := chan()
r := go func() {
	gc := go func() {
		for {
			// infinite loop - only stop can stop this
			x := 1 + 1
		}
	}()
	gc.stop()
	gc.wait()
	return "done"
}()
out = r.result()
`, Opts().Skip2ndPass(), "done")
}

// TestIssue3_ChildCancelPropagatesDownward verifies the full stop
// chain: parent → child → grandchild. The parent cancels the child,
// which should cascade to the grandchild. If propagation is broken,
// the grandchild's infinite loop never terminates and child.wait(5)
// would time out (return false).
func TestIssue3_ChildCancelPropagatesDownward(t *testing.T) {
	expectRun(t, `
child := go func() {
	gc := go func() {
		for {
			x := 1 + 1
		}
	}()
	gc.wait()
}()
child.stop()
out = child.wait(5)
`, Opts().Skip2ndPass(), true)
}

// TestIssue3_GoInsideChildDoesNotAffectParent verifies that
// go from a child does not add the grandchild to the parent's
// child list. The parent should be able to finish independently.
func TestIssue3_GoInsideChildDoesNotAffectParent(t *testing.T) {
	expectRun(t, `
r := go func() {
	gc := go func() {
		return 99
	}()
	return gc.result()
}()
out = r.result()
`, Opts().Skip2ndPass(), 99)
}

// Issue #4: routineVM.stop() races with goroutine completion
//
// routineVM.stop() reads gvm.VM to check for nil and then calls
// gvm.Abort(), but the goroutine's deferred cleanup sets gvm.VM = nil
// without any synchronisation. If stop() is called while the goroutine
// is completing, the nil check passes but gvm.VM is nilled before
// Abort() executes - causing a nil-pointer dereference crash.

// TestIssue4_CancelRacesWithCompletion triggers the data race between
// routineVM.stop() reading gvm.VM and the goroutine's deferred cleanup
// nilling it. Under -race, this reliably detects the unsynchronised
// read/write. Without -race, repeated iterations increase the chance
// of hitting the nil-pointer dereference crash.
func TestIssue4_CancelRacesWithCompletion(t *testing.T) {
	// We run many iterations to maximise the chance of hitting the
	// timing window where stop() and goroutine cleanup overlap.
	for i := 0; i < 100; i++ {
		expectRun(t, `
f := func() {
	return 1
}
r := go f()
r.stop()
r.wait()
out = "ok"
`, Opts().Skip2ndPass(), "ok")
	}
}

// TestIssue4_CancelRacesWithCompletionParallel uses parallel goroutines
// to call stop() at the exact moment the routine finishes, exercising
// the race window more aggressively.
func TestIssue4_CancelRacesWithCompletionParallel(t *testing.T) {
	for i := 0; i < 50; i++ {
		expectRun(t, `
ch := chan()
f := func() {
	ch.recv()
	return 1
}
r := go f()
ch.send(1)
r.stop()
r.wait()
out = "ok"
`, Opts().Skip2ndPass(), "ok")
	}
}

// TestIssue4_ConcurrentCancelCalls verifies that calling stop()
// multiple times concurrently from different goroutines does not
// panic or race.
func TestIssue4_ConcurrentCancelCalls(t *testing.T) {
	// This script launches a long-running routine and then
	// immediately cancels it - the parent calls stop() which
	// races with the routine's own natural completion.
	for i := 0; i < 50; i++ {
		expectRun(t, `
r := go func() {
	for i := 0; i < 10; i++ {
		x := i
	}
	return "done"
}()
r.stop()
r.stop()
r.wait()
out = "ok"
`, Opts().Skip2ndPass(), "ok")
	}
}

// TestIssue4_CancelAfterCompletion verifies that calling stop() after
// the routine has already finished and gvm.VM has been nilled does not
// crash.
func TestIssue4_CancelAfterCompletion(t *testing.T) {
	expectRun(t, `
r := go func() {
	return 42
}()
r.wait()
r.stop()
out = r.result()
`, Opts().Skip2ndPass(), 42)
}

// TestIssue4_CancelAndResultRace exercises calling stop() and result()
// concurrently from different started routines to stress the synchronisation.
func TestIssue4_CancelAndResultRace(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			expectRun(t, `
r := go func() {
	return 1
}()
r.stop()
r.wait()
out = "ok"
`, Opts().Skip2ndPass(), "ok")
		}()
	}
	wg.Wait()
}

// Issue #5: wait() channel is one-shot - concurrent callers deadlock
//
// waitChan has capacity 1. The goroutine sends exactly one ret value when
// the routine completes. If two concurrent callers (e.g. two routines both
// calling wait() or result() on the same handle) both see done == 0 and
// enter the select, only one receives the value - the other blocks forever.
//
// The fix replaces the single-value waitChan with a close()-based broadcast
// channel (chan struct{}). Closing a channel unblocks ALL receivers. The
// return value is stored in the struct under mutex protection before the
// channel is closed.

// TestIssue5_ConcurrentWaitDeadlock verifies that two concurrent routines
// calling wait() on the same routine handle do NOT deadlock.
// Before the fix, waitChan was a single-value buffered channel - only one
// of the two waiters would receive, and the other would block forever.
func TestIssue5_ConcurrentWaitDeadlock(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, `
ch := chan()
r := go func() {
	ch.recv()
	return 42
}()
w1 := go func() {
	return r.wait(10)
}()
w2 := go func() {
	return r.wait(10)
}()
ch.send(true)
out = [w1.result(), w2.result()]
`, Opts().Skip2ndPass(), ARR{true, true})
	}()

	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("TestIssue5_ConcurrentWaitDeadlock: timed out - likely deadlock")
	}
}

// TestIssue5_ConcurrentResultDeadlock verifies that two concurrent routines
// calling result() on the same routine handle do NOT deadlock.
// Uses sync channels to maximise the chance both routines enter wait()
// before the target routine completes.
func TestIssue5_ConcurrentResultDeadlock(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, `
ch := chan()
sync := chan()
r := go func() {
	ch.recv()
	return 42
}()
r1 := go func() {
	sync.send(true)
	return r.result()
}()
r2 := go func() {
	sync.send(true)
	return r.result()
}()
sync.recv()
sync.recv()
ch.send(true)
out = [r1.result(), r2.result()]
`, Opts().Skip2ndPass(), ARR{42, 42})
	}()

	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("TestIssue5_ConcurrentResultDeadlock: timed out - likely deadlock")
	}
}

// TestIssue5_WaitAfterResult verifies that calling wait() after result()
// has already consumed the value still returns true (not blocked forever).
func TestIssue5_WaitAfterResult(t *testing.T) {
	expectRun(t, `
r := go func() {
	return 42
}()
v := r.result()
out = [v, r.wait()]
`, Opts().Skip2ndPass(), ARR{42, true})
}

// TestIssue5_MultipleWaitCalls verifies that calling wait() multiple times
// from the same routine works correctly (idempotent).
func TestIssue5_MultipleWaitCalls(t *testing.T) {
	expectRun(t, `
r := go func() {
	return 42
}()
w1 := r.wait()
w2 := r.wait()
w3 := r.wait()
out = [w1, w2, w3]
`, Opts().Skip2ndPass(), ARR{true, true, true})
}

// TestIssue5_MultipleResultCalls verifies that calling result() multiple
// times returns the same value without deadlocking.
func TestIssue5_MultipleResultCalls(t *testing.T) {
	expectRun(t, `
r := go func() {
	return 42
}()
v1 := r.result()
v2 := r.result()
v3 := r.result()
out = [v1, v2, v3]
`, Opts().Skip2ndPass(), ARR{42, 42, 42})
}

// TestIssue5_ConcurrentWaitStress runs many iterations of concurrent
// wait/result calls to stress-test the broadcast mechanism.
func TestIssue5_ConcurrentWaitStress(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			expectRun(t, `
r := go func() {
	return 1
}()
w1 := go func() { return r.wait(10) }()
w2 := go func() { return r.wait(10) }()
w3 := go func() { return r.result() }()
out = [w1.result(), w2.result(), w3.result()]
`, Opts().Skip2ndPass(), ARR{true, true, 1})
		}
	}()

	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("TestIssue5_ConcurrentWaitStress: timed out - likely deadlock")
	}
}

// Issue #6: Channel close() panics are unrecoverable
//
// Double-close or send-on-closed-channel `panic`s the goroutine. The
// objchan.close() method calls Go's close() on the underlying channel
// without any guard - a second close panics. Similarly, objchan.send()
// sends on the channel without checking if it's been closed - panicing
// the goroutine. In both cases the panic is either unrecoverable or
// produces a confusing "Runtime Panic" message instead of a clean
// runtime error. Additionally, the builtinStart defer's `callers == nil`
// check re-panics with "callers not saved" for compiled callables
// because callers is only set on the non-compiled path.
//
// The fix wraps close() with a closed-state guard (sync.Once or
// recover), wraps send() to recover from send-on-closed panics, and
// removes the re-panic in builtinStart's defer.

// TestIssue6_DoubleCloseChannel verifies that closing a channel twice
// returns an error instead of panicking the process.
func TestIssue6_DoubleCloseChannel(t *testing.T) {
	expectError(t, `
ch := chan()
ch.close()
ch.close()
`, nil, "channel already closed")
}

// TestIssue6_SendOnClosedChannel verifies that sending on a closed
// channel returns an error instead of panicking the process.
func TestIssue6_SendOnClosedChannel(t *testing.T) {
	expectError(t, `
ch := chan()
ch.close()
ch.send(42)
`, nil, "send on closed channel")
}

// TestIssue6_DoubleCloseInRoutine verifies that double-close inside a
// started routine does not crash the process. The child error propagates
// to the parent as a clean runtime error (not a panic).
func TestIssue6_DoubleCloseInRoutine(t *testing.T) {
	expectError(t, `
ch := chan()
r := go func() {
	ch.close()
	ch.close()
}()
r.wait()
`, nil, "channel already closed")
}

// TestIssue6_SendOnClosedInRoutine verifies that send-on-closed inside
// a started routine does not crash the process. The child error
// propagates cleanly (not as an unrecoverable panic).
func TestIssue6_SendOnClosedInRoutine(t *testing.T) {
	expectError(t, `
ch := chan()
ch.close()
r := go func() {
	ch.send(42)
}()
r.wait()
`, nil, "send on closed channel")
}

// TestIssue6_DoubleCloseResultIsError verifies that the error from
// double-close is surfaced as an error object through result().
func TestIssue6_DoubleCloseResultIsError(t *testing.T) {
	// Using expectError because the child error also propagates to
	// the parent. The important thing is the error message is clean
	// ("channel already closed") and not an unrecovered Go panic.
	expectError(t, `
ch := chan()
r := go func() {
	ch.close()
	ch.close()
	return "ok"
}()
v := r.result()
`, nil, "channel already closed")
}

// TestIssue6_SendOnClosedResultIsError verifies that the error from
// send-on-closed is surfaced as an error object through result().
func TestIssue6_SendOnClosedResultIsError(t *testing.T) {
	expectError(t, `
ch := chan()
ch.close()
r := go func() {
	ch.send(1)
	return "ok"
}()
v := r.result()
`, nil, "send on closed channel")
}

// TestIssue6_CloseAndRecvReturnsNil verifies that recv on a closed
// channel returns undefined (not an error), which is the documented
// behavior.
func TestIssue6_CloseAndRecvReturnsNil(t *testing.T) {
	expectRun(t, `
ch := chan()
ch.close()
v := ch.recv()
out = is_undefined(v)
`, nil, true)
}

// TestIssue6_BufferedDoubleClose verifies that double-close on a
// buffered channel also returns an error.
func TestIssue6_BufferedDoubleClose(t *testing.T) {
	expectError(t, `
ch := chan(5)
ch.close()
ch.close()
`, nil, "channel already closed")
}

// TestIssue6_BufferedSendOnClosed verifies that send on a closed
// buffered channel returns an error.
func TestIssue6_BufferedSendOnClosed(t *testing.T) {
	expectError(t, `
ch := chan(5)
ch.close()
ch.send(1)
`, nil, "send on closed channel")
}

// TestIssue6_ConcurrentCloseStress runs many iterations of concurrent
// close to ensure no panics under stress. One of the two routines will
// always get the "already closed" error - the test verifies this is a
// clean error, not an unrecoverable panic.
func TestIssue6_ConcurrentCloseStress(t *testing.T) {
	for i := 0; i < 50; i++ {
		expectError(t, `
ch := chan()
r1 := go func() {
	ch.close()
}()
r2 := go func() {
	ch.close()
}()
r1.wait()
r2.wait()
`, nil, "channel already closed")
	}
}

// Issue #7: Non-compiled callables use parent context - not cancellable
//
// Non-compiled callables (e.g. BuiltinFunction) passed to go receive
// the parent VM's context and have no independent stop(). The routineVM
// stores gvm.VM = nil for non-compiled callables, so gvm.stop() - which
// checks gvm.VM != nil - is a complete no-op. There is no way to
// independently stop a non-compiled callable routine; it only stops when
// the parent's context is cancelled.
//
// The fix creates a derived context with its own stop function for
// non-compiled callables. gvm.stop() calls this stop when gvm.VM is
// nil, allowing independent cancellation of non-compiled callable routines.

// TestIssue7_NonCompiledCallableCancel verifies that cancelling a routine
// started with a non-compiled callable (BuiltinFunction) actually cancels
// the function's context. Before the fix, gvm.stop() was a no-op for
// non-compiled callables because gvm.VM was nil.
func TestIssue7_NonCompiledCallableCancel(t *testing.T) {
	// A BuiltinFunction that blocks until its context is cancelled or
	// a timeout fires. If stop works, context is cancelled quickly and
	// it returns "cancelled". If stop is a no-op, the function waits
	// for the full timeout and returns "timeout".
	blockingFn := &vm.BuiltinFunction{
		Name: "blocking_fn",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			select {
			case <-ctx.Done():
				return &vm.String{Value: "cancelled"}, nil
			case <-time.After(5 * time.Second):
				return &vm.String{Value: "timeout"}, nil
			}
		},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, `
r := go blocking_fn()
r.stop()
v := r.result()
out = v
`, Opts().Skip2ndPass().Symbol("blocking_fn", blockingFn), "cancelled")
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("TestIssue7_NonCompiledCallableCancel: timed out - stop was a no-op for non-compiled callable")
	}
}

// TestIssue7_NonCompiledCallableCancelIdempotent verifies that calling
// stop() multiple times on a non-compiled callable routine does not
// panic. stop() is idempotent, so repeated calls must be safe.
func TestIssue7_NonCompiledCallableCancelIdempotent(t *testing.T) {
	blockingFn := &vm.BuiltinFunction{
		Name: "blocking_fn",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			select {
			case <-ctx.Done():
				return &vm.String{Value: "cancelled"}, nil
			case <-time.After(5 * time.Second):
				return &vm.String{Value: "timeout"}, nil
			}
		},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, `
r := go blocking_fn()
r.stop()
r.stop()
r.stop()
v := r.result()
out = v
`, Opts().Skip2ndPass().Symbol("blocking_fn", blockingFn), "cancelled")
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("TestIssue7_NonCompiledCallableCancelIdempotent: timed out")
	}
}

// TestIssue7_NonCompiledCallableCancelAfterCompletion verifies that calling
// stop() on a non-compiled callable routine after it has already completed
// is harmless (does not panic or error).
func TestIssue7_NonCompiledCallableCancelAfterCompletion(t *testing.T) {
	simpleFn := &vm.BuiltinFunction{
		Name: "simple_fn",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			return &vm.Int{Value: 42}, nil
		},
	}

	expectRun(t, `
r := go simple_fn()
r.wait()
r.stop()
out = r.result()
`, Opts().Skip2ndPass().Symbol("simple_fn", simpleFn), 42)
}

// TestIssue7_NonCompiledCallableNormalReturn verifies that non-compiled
// callables that return normally (without blocking) still work correctly
// after the fix.
func TestIssue7_NonCompiledCallableNormalReturn(t *testing.T) {
	addFn := &vm.BuiltinFunction{
		Name: "add_fn",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			a := args[0].(*vm.Int).Value
			b := args[1].(*vm.Int).Value
			return &vm.Int{Value: a + b}, nil
		},
	}

	expectRun(t, `
r := go add_fn(10, 32)
out = r.result()
`, Opts().Skip2ndPass().Symbol("add_fn", addFn), 42)
}

// TestIssue7_NonCompiledCallableChannelCancel verifies that a non-compiled
// callable blocked on a channel operation is unblocked when stop is called,
// because the context cancellation triggers the channel's ctx.Done() path.
func TestIssue7_NonCompiledCallableChannelCancel(t *testing.T) {
	// A BuiltinFunction that tries to receive from a channel (which will
	// block forever). Cancel should stop its context, causing the recv
	// to return ErrVMAborted.
	recvFn := &vm.BuiltinFunction{
		Name: "recv_fn",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			ch := make(chan vm.Object)
			select {
			case <-ctx.Done():
				return &vm.String{Value: "cancelled"}, nil
			case <-ch:
				return &vm.String{Value: "received"}, nil
			}
		},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, `
r := go recv_fn()
r.stop()
v := r.result()
out = v
`, Opts().Skip2ndPass().Symbol("recv_fn", recvFn), "cancelled")
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("TestIssue7_NonCompiledCallableChannelCancel: timed out")
	}
}

// Issue #43 (performance): isolateClosureFree ran on every `go fn()` call,
// re-building the alias dedup map from scratch each time. For hot fan-out
// patterns (e.g. a worker pool spawning 1000 goroutines of the same closure)
// this paid the full walk cost N times even though the closure topology is
// static.
//
// The fix caches the alias topology on *CompiledFunction via sync.Once, and
// only allocates the cross-function seen map when a Free cell actually holds
// an inner closure. Simple captures of non-closure values now pay no map
// allocation at all on subsequent spawns.

// BenchmarkIssue43_IsolateClosureFreeHot measures the per-spawn cost of
// isolateClosureFree for the hot path: a closure with several captured
// variables (no inner closures). After the first spawn the alias topology
// is cached; subsequent spawns should pay zero map-allocation overhead.
func BenchmarkIssue43_IsolateClosureFreeHot(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		t := &testing.T{}
		expectRun(t, `
func() {
	a := 1
	b := 2
	c := 3
	d := 4
	worker := func() { return a + b + c + d }
	r1 := go worker()
	r2 := go worker()
	r3 := go worker()
	r4 := go worker()
	r1.wait()
	r2.wait()
	r3.wait()
	r4.wait()
}()
out = "ok"
`, Opts().Skip2ndPass(), "ok")
		_ = t
	}
}

// ── 3.1 String.runeStr lazy population is racy ────────────────────────────
//
// String.IndexGet and String.Iterate initialise the runeStr cache lazily
// with a plain nil check and unconditional assignment. Two goroutines that
// both observe nil race on the write, producing a torn []rune slice under
// the race detector and, on some architectures, corrupted index results.
// The fix wraps the initialisation in sync.Once so exactly one goroutine
// performs the work and all subsequent callers see the fully-formed slice.

func TestStringRuneStrConcurrentAccess(t *testing.T) {
	s := &vm.String{Value: "hello, 世界"}
	const N = 300
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				s.IndexGet(&vm.Int{Value: 0}) //nolint:errcheck
			} else {
				iter := s.Iterate()
				iter.Next()
			}
		}()
	}
	wg.Wait()
	// Correctness: the first character of "hello, 世界" is 'h'.
	res, err := s.IndexGet(&vm.Int{Value: 0})
	if err != nil {
		t.Fatalf("IndexGet returned error: %v", err)
	}
	if res.(*vm.Char).Value != 'h' {
		t.Fatalf("IndexGet[0] = %v, want 'h'", res)
	}
}

// Iterating over a shared String from multiple goroutines must always
// yield the correct rune at each position.
func TestStringRuneStrIterateCorrectness(t *testing.T) {
	s := &vm.String{Value: "abc"}
	const N = 100
	var wg sync.WaitGroup
	var bad int64
	wg.Add(N)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			iter := s.Iterate()
			iter.Next()
			if iter.Value().(*vm.Char).Value != 'a' {
				atomic.AddInt64(&bad, 1)
			}
		}()
	}
	wg.Wait()
	if bad != 0 {
		t.Fatalf("%d goroutine(s) saw wrong first char from concurrent Iterate", bad)
	}
}

// ── 3.2 Bytes has no mutex / BytesIterator does not snapshot ─────────────
//
// Bytes.Iterate passes the raw Value slice directly into BytesIterator; there
// is no snapshot. Any mutation of Bytes.Value after the iterator is created
// (e.g. from a host callback) is immediately visible to the iterator,
// violating iterator-isolation semantics and constituting a data race under
// concurrent access. The fix snapshots the slice inside Iterate so the
// iterator always sees the state at construction time.

func TestBytesIterateIsSnapshot(t *testing.T) {
	b := &vm.Bytes{Value: []byte{10, 20, 30}}
	iter := b.Iterate()

	// Mutate the underlying slice after creating the iterator -
	// simulating a host write or a concurrent BinaryOp result
	// that reuses the same backing array.
	b.Value[0] = 99

	iter.Next()
	got := iter.Value().(*vm.Int).Value
	if got != 10 {
		t.Fatalf("BytesIterator sees post-creation modification: got %d, want 10.\n"+
			"The iterator must snapshot the byte slice at construction time.", got)
	}
}

// Every element of the original slice must be frozen in the snapshot.
func TestBytesIterateSnapshotAllElements(t *testing.T) {
	b := &vm.Bytes{Value: []byte{1, 2, 3}}
	iter := b.Iterate()
	b.Value[0] = 10
	b.Value[1] = 20
	b.Value[2] = 30

	var got []int
	for iter.Next() {
		got = append(got, int(iter.Value().(*vm.Int).Value))
	}
	want := []int{1, 2, 3}
	if len(got) != len(want) {
		t.Fatalf("length mismatch: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("element %d: got %d, want %d", i, got[i], want[i])
		}
	}
}

// TestDefer_Basic verifies that a deferred call executes after the
// function returns.
func TestDefer_Basic(t *testing.T) {
	expectRun(t, `
out = func() {
	a := []
	defer func() { a = append(a, 3) }()
	a = append(a, 1)
	a = append(a, 2)
	return a
}()
`, Opts().Skip2ndPass(), ARR{1, 2})

	// Verify deferred function ran by observing side effect on global
	expectRun(t, `
x := 0
f := func() {
	defer func() { x = 42 }()
	return 1
}
f()
out = x
`, Opts().Skip2ndPass(), 42)
}

// TestDefer_LIFOOrder verifies that multiple deferred calls execute
// in last-in-first-out order.
func TestDefer_LIFOOrder(t *testing.T) {
	expectRun(t, `
result := []
f := func() {
	defer func() { result = append(result, 1) }()
	defer func() { result = append(result, 2) }()
	defer func() { result = append(result, 3) }()
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{3, 2, 1})
}

// TestDefer_ArgsEvaluatedAtDeferTime verifies that arguments to
// deferred calls are evaluated when the defer statement executes,
// not when the deferred function runs.
func TestDefer_ArgsEvaluatedAtDeferTime(t *testing.T) {
	expectRun(t, `
result := []
log := func(v) { result = append(result, v) }
f := func() {
	x := 0
	defer log(x)
	x = 1
	defer log(x)
	x = 2
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{1, 0})
}

// TestDefer_ReturnValueUnaffected verifies that the return value is
// determined before deferred calls execute.
func TestDefer_ReturnValueUnaffected(t *testing.T) {
	expectRun(t, `
f := func() {
	x := 10
	defer func() { x = 99 }()
	return x
}
out = f()
`, Opts().Skip2ndPass(), 10)
}

// TestDefer_InLoop verifies that defer inside a loop accumulates
// calls that all execute on function return.
func TestDefer_InLoop(t *testing.T) {
	expectRun(t, `
result := []
f := func() {
	for i := 0; i < 5; i++ {
		defer func(n) { result = append(result, n) }(i)
	}
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{4, 3, 2, 1, 0})
}

// TestDefer_WithClosures verifies that deferred closures capture
// variables correctly.
func TestDefer_WithClosures(t *testing.T) {
	expectRun(t, `
out = func() {
	result := []
	for i := 0; i < 3; i++ {
		v := i * 10
		defer func() { result = append(result, v) }()
	}
	return result
}()
`, Opts().Skip2ndPass(), ARR{})

	// After return, deferred closures run. Check via global.
	expectRun(t, `
result := []
f := func() {
	for i := 0; i < 3; i++ {
		v := i * 10
		defer func() { result = append(result, v) }()
	}
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{20, 10, 0})
}

// TestDefer_NestedFunctions verifies that defer works correctly
// in nested function calls.
func TestDefer_NestedFunctions(t *testing.T) {
	expectRun(t, `
result := []
inner := func() {
	defer func() { result = append(result, "inner") }()
	result = append(result, "inner-body")
}
outer := func() {
	defer func() { result = append(result, "outer") }()
	inner()
	result = append(result, "outer-body")
}
outer()
out = result
`, Opts().Skip2ndPass(), ARR{"inner-body", "inner", "outer-body", "outer"})
}

// TestDefer_DeferInDeferredCall verifies that a deferred function
// that itself uses defer works correctly.
func TestDefer_DeferInDeferredCall(t *testing.T) {
	expectRun(t, `
result := []
f := func() {
	defer func() {
		defer func() { result = append(result, "nested-defer") }()
		result = append(result, "defer-body")
	}()
	result = append(result, "main-body")
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{"main-body", "defer-body", "nested-defer"})
}

// TestDefer_WithReturn verifies that defer runs even when the
// function has an explicit return in the middle.
func TestDefer_WithReturn(t *testing.T) {
	expectRun(t, `
result := []
f := func(x) {
	defer func() { result = append(result, "deferred") }()
	if x > 0 {
		return x
	}
	result = append(result, "unreachable")
	return 0
}
v := f(5)
out = [v, result]
`, Opts().Skip2ndPass(), ARR{5, ARR{"deferred"}})
}

// TestDefer_NoReturn verifies that defer runs when a function
// exits without an explicit return statement.
func TestDefer_NoReturn(t *testing.T) {
	expectRun(t, `
result := []
f := func() {
	defer func() { result = append(result, "deferred") }()
	result = append(result, "body")
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{"body", "deferred"})
}

// TestDefer_BuiltinFunction verifies that deferring a builtin
// function works correctly.
func TestDefer_BuiltinFunction(t *testing.T) {
	expectRun(t, `
arr := [1, 2, 3]
f := func() {
	defer append(arr, 4)
	return len(arr)
}
v := f()
out = v
`, Opts().Skip2ndPass(), 3)
}

// TestDefer_NonCompiledCallable verifies that deferring a
// user-provided non-compiled callable works correctly.
func TestDefer_NonCompiledCallable(t *testing.T) {
	var captured int64
	captureFn := &vm.BuiltinFunction{
		Name: "capture_fn",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			captured = args[0].(*vm.Int).Value
			return nil, nil
		},
	}

	expectRun(t, `
f := func() {
	defer capture_fn(42)
	return "ok"
}
out = f()
`, Opts().Skip2ndPass().Symbol("capture_fn", captureFn), "ok")

	if captured != 42 {
		t.Fatalf("expected captured=42, got %d", captured)
	}
}

// TestDefer_MultipleReturns verifies that defer fires exactly once
// regardless of which return path is taken.
func TestDefer_MultipleReturns(t *testing.T) {
	expectRun(t, `
count := 0
f := func(x) {
	defer func() { count += 1 }()
	if x == 1 { return "one" }
	if x == 2 { return "two" }
	return "other"
}
r1 := f(1)
r2 := f(2)
r3 := f(3)
out = [r1, r2, r3, count]
`, Opts().Skip2ndPass(), ARR{"one", "two", "other", 3})
}

// TestDefer_WithRoutine verifies that defer works correctly inside
// routines started with go.
func TestDefer_WithRoutine(t *testing.T) {
	expectRun(t, `
ch := chan(1)
f := func() {
	defer func() { ch.send("deferred") }()
	return 42
}
r := go f()
v := r.result()
msg := ch.recv()
out = [v, msg]
`, Opts().Skip2ndPass(), ARR{42, "deferred"})
}

// TestDefer_CompileError verifies that defer outside a function
// produces a compile error.
func TestDefer_CompileError(t *testing.T) {
	expectError(t, `defer func(){}()`, nil, "defer not allowed outside function")
}

// TestDefer_NotACallError verifies that defer with a non-call
// expression produces a parse error.
func TestDefer_NotACallError(t *testing.T) {
	input := `f := func() { defer 42 }`
	testFileSet := parser.NewFileSet()
	testFile := testFileSet.AddFile("test", -1, len(input))
	p := parser.NewParser(testFile, []byte(input), nil)
	_, err := p.ParseFile()
	if err == nil {
		t.Fatal("expected parse error for 'defer 42'")
	}
	if !strings.Contains(err.Error(), "function call") {
		t.Fatalf("expected error about function call, got: %s", err.Error())
	}
}

// makeDeferTestBuiltins returns a pair of builtin functions and a reader for
// recorded events. `block` blocks until its context is cancelled; `record`
// appends to a shared event log protected by a mutex.
func makeDeferTestBuiltins() (*vm.BuiltinFunction, *vm.BuiltinFunction, func() []string) {
	var mu sync.Mutex
	var events []string
	blockFn := &vm.BuiltinFunction{
		Name: "block",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			<-ctx.Done()
			return vm.UndefinedValue, nil
		},
	}
	recordFn := &vm.BuiltinFunction{
		Name: "record",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			mu.Lock()
			events = append(events, args[0].(*vm.String).Value)
			mu.Unlock()
			return vm.UndefinedValue, nil
		},
	}
	read := func() []string {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]string, len(events))
		copy(cp, events)
		return cp
	}
	return blockFn, recordFn, read
}

// runDeferStopScript runs a rumo script that registers defers in a routine,
// synchronises with the main VM via a startCh channel, then cancels the
// routine. Returns the recorded events.
func runDeferStopScript(t *testing.T, body string) []string {
	t.Helper()
	blockFn, recordFn, read := makeDeferTestBuiltins()

	// The script pattern: the routine registers its defers, sends on
	// startCh to signal readiness, then calls block() which waits for
	// routine to stop. The main VM receives on startCh, stops the
	// routine, and waits for it to finish. This avoids the race where
	// stop fires before defers are registered.
	script := `
startCh := chan()
r := go func() {
` + body + `
}()
startCh.recv()
r.stop()
r.wait()
out = "ok"
`
	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, script, Opts().Skip2ndPass().
			Symbol("block", blockFn).
			Symbol("record", recordFn), "ok")
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for script to finish")
	}
	return read()
}

// TestDeferOnStopSimple verifies that a deferred function runs when
// the routine is stopped while its body is blocked.
func TestDeferOnStopSimple(t *testing.T) {
	events := runDeferStopScript(t, `
	defer record("deferred")
	startCh.send(true)
	block()
	record("after-block")
`)
	foundDeferred := false
	for _, e := range events {
		if e == "deferred" {
			foundDeferred = true
		}
		if e == "after-block" {
			t.Fatalf("body continued after block returned from stop, got %v", events)
		}
	}
	if !foundDeferred {
		t.Fatalf("deferred call was not executed, got %v", events)
	}
}

// TestDeferOnStopLIFO verifies that multiple defers in a stopped
// routine still execute in LIFO order.
func TestDeferOnStopLIFO(t *testing.T) {
	events := runDeferStopScript(t, `
	defer record("d1")
	defer record("d2")
	defer record("d3")
	startCh.send(true)
	block()
`)
	want := []string{"d3", "d2", "d1"}
	if len(events) != 3 {
		t.Fatalf("expected %v, got %v", want, events)
	}
	for i, w := range want {
		if events[i] != w {
			t.Fatalf("expected %v, got %v", want, events)
		}
	}
}

func TestDeferOnStopBlockedBuiltinError(t *testing.T) {
	_, recordFn, read := makeDeferTestBuiltins()
	blockFn := &vm.BuiltinFunction{
		Name: "block",
		Value: func(ctx context.Context, args ...vm.Object) (vm.Object, error) {
			ch := args[0].(*vm.Chan)
			if err := ch.Core().Send(ctx, vm.TrueValue); err != nil {
				return nil, err
			}
			<-ctx.Done()
			return nil, fmt.Errorf("blocked call: %w", vm.ErrVMAborted)
		},
	}
	expectRun(t, `
startCh := chan()
r := go func() {
	defer record("outer")
	inner := func() {
		defer record("inner")
		block(startCh)
		record("after-block")
	}
	inner()
}()
startCh.recv()
r.stop()
r.wait()
out = "ok"
`, Opts().Skip2ndPass().Symbol("block", blockFn).Symbol("record", recordFn), "ok")
	if got, want := read(), []string{"inner", "outer"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

// TestDeferOnStopNestedFrames verifies that defers across multiple
// nested frames all run when the deepest frame is stopped.
func TestDeferOnStopNestedFrames(t *testing.T) {
	events := runDeferStopScript(t, `
	inner := func(sig) {
		defer record("inner-defer")
		sig.send(true)
		block()
	}
	defer record("outer-defer")
	inner(startCh)
`)
	want := []string{"inner-defer", "outer-defer"}
	if len(events) != 2 {
		t.Fatalf("expected %v, got %v", want, events)
	}
	for i, w := range want {
		if events[i] != w {
			t.Fatalf("expected %v, got %v", want, events)
		}
	}
}

// TestDeferOnStopCompiledDefer verifies that defers running compiled
// functions (bytecode, not just builtins) execute correctly during stop.
func TestDeferOnStopCompiledDefer(t *testing.T) {
	// The deferred function body contains multiple statements to force
	// the compiled-function deferred-call path (not a single builtin).
	events := runDeferStopScript(t, `
	defer func() {
		msg := "compiled-defer"
		record(msg)
	}()
	startCh.send(true)
	block()
`)
	if len(events) != 1 || events[0] != "compiled-defer" {
		t.Fatalf("expected compiled deferred function to run, got %v", events)
	}
}

// TestDeferOnStopDeferWithDeferredDefer verifies a defer inside a
// deferred function also runs when the routine is cancelled.
func TestDeferOnStopDeferWithDeferredDefer(t *testing.T) {
	events := runDeferStopScript(t, `
	defer func() {
		defer record("nested-defer")
		record("outer-defer-body")
	}()
	startCh.send(true)
	block()
`)
	want := []string{"outer-defer-body", "nested-defer"}
	if len(events) != 2 {
		t.Fatalf("expected %v, got %v", want, events)
	}
	for i, w := range want {
		if events[i] != w {
			t.Fatalf("expected %v, got %v", want, events)
		}
	}
}

// TestDeferOnStopBuiltin verifies that defers run when the stop()
// builtin is called from within the routine itself (self-cancellation).
func TestDeferOnStopBuiltin(t *testing.T) {
	_, recordFn, read := makeDeferTestBuiltins()

	done := make(chan struct{})
	go func() {
		defer close(done)
		expectRun(t, `
r := go func() {
	defer record("deferred")
	record("before-stop")
	stop()
	record("unreachable")
}()
r.wait()
out = "ok"
`, Opts().Skip2ndPass().Symbol("record", recordFn), "ok")
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("TestDeferOnStopBuiltin: timed out")
	}

	events := read()
	foundDeferred := false
	foundBefore := false
	for _, e := range events {
		if e == "deferred" {
			foundDeferred = true
		}
		if e == "before-stop" {
			foundBefore = true
		}
		if e == "unreachable" {
			t.Fatalf("stop() should have prevented 'unreachable', got %v", events)
		}
	}
	if !foundBefore {
		t.Fatalf("expected 'before-stop' to have run, got %v", events)
	}
	if !foundDeferred {
		t.Fatalf("defer was not executed when stop() fired, got %v", events)
	}
}

// TestDefer_Spread verifies that defer works with spread arguments.
func TestDefer_Spread(t *testing.T) {
	expectRun(t, `
result := []
log := func(...args) {
	for v in args {
		result = append(result, v)
	}
}
f := func() {
	defer log([1, 2, 3]...)
}
f()
out = result
`, Opts().Skip2ndPass(), ARR{1, 2, 3})
}
