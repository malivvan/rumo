package vm

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malivvan/rumo/vm/parser"
)

// addChild with nil VM — non-compiled routines unkillable
//
// Non-compiled routines (e.g. BuiltinFunction passed to start()) call
// addChild(nil), which increments the WaitGroup but stores nothing in
// vmMap. When Abort() iterates vmMap to kill children, these routines
// are invisible. Although context cascade from v.stop() currently
// masks this when callCtx derives from the parent, the routines are
// not explicitly tracked and Abort() cannot stop them independently
// of the context tree.
//
// These tests use an independent context (context.Background()) for the
// simulated non-compiled child to bypass cascade and isolate the
// explicit tracking mechanism that Abort() should provide.

func makeTestVM() *VM {
	fs := parser.NewFileSet()
	fs.AddFile("test", -1, 1)
	bytecode := &Bytecode{
		MainFunction: emptyEntry,
		FileSet:      fs,
	}
	return NewVM(context.Background(), bytecode, make([]Object, DefaultConfig.GlobalsSize), nil)
}

// TestTruncatedBytecodeFailsCleanly ensures a hand-crafted instruction
// stream that ends mid-instruction produces ErrTruncatedBytecode instead of
// an out-of-range panic.
func TestTruncatedBytecodeFailsCleanly(t *testing.T) {
	fs := parser.NewFileSet()
	fs.AddFile("test", -1, 1)
	bytecode := &Bytecode{
		MainFunction: &CompiledFunction{
			// OpConstant with a missing 2-byte operand.
			Instructions: []byte{byte(parser.OpConstant)},
			SourceMap:    make(map[int]parser.Pos),
		},
		FileSet: fs,
	}
	v := NewVM(context.Background(), bytecode, make([]Object, DefaultConfig.GlobalsSize), nil)
	if err := v.Run(); err == nil {
		t.Fatal("expected error for truncated bytecode, got nil")
	}
}

func TestAbortDoesNotCancelNonCompiledRoutine(t *testing.T) {
	v := makeTestVM()
	// Create an independent context for a non-compiled routine.
	// This is NOT derived from the parent VM's context, so context
	// cascade from v.stop() will NOT reach it. Only explicit
	// stop tracking in Abort() can stop it.
	routineCtx, routineCancel := context.WithCancel(context.Background())
	defer routineCancel() // safety cleanup

	var cancelled int64
	routineDone := make(chan struct{})

	// Register the non-compiled child with the parent, passing the
	// routine's stop function so Abort() can explicitly stop it.
	tok, err := v.addChild(nil, routineCancel)
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		defer func() {
			v.delChild(nil, tok)
			close(routineDone)
		}()
		<-routineCtx.Done()
		atomic.StoreInt64(&cancelled, 1)
	}()

	// Abort the parent VM. This should explicitly stop the
	// non-compiled routine via the tracked stop function.
	v.Abort()

	select {
	case <-routineDone:
		// The routine was cancelled — Abort() handled it correctly.
	case <-time.After(3 * time.Second):
		routineCancel() // unblock the goroutine for cleanup
		<-routineDone
		t.Fatal("Issue #8: Abort() did not stop non-compiled routine — " +
			"it is unkillable because its stop function is not tracked in vmChildCtl")
	}

	if atomic.LoadInt64(&cancelled) != 1 {
		t.Fatal("Issue #8: non-compiled routine's context was not cancelled by Abort()")
	}
}

func TestAbortCancelsMultipleNonCompiledRoutines(t *testing.T) {
	v := makeTestVM()

	const numRoutines = 5
	var cancelledCount int64
	routineDone := make(chan struct{}, numRoutines)

	cancels := make([]context.CancelFunc, numRoutines)
	for i := 0; i < numRoutines; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancels[i] = cancel
		tok, err := v.addChild(nil, cancel)
		if err != nil {
			t.Fatal(err)
		}
		go func(c context.Context, tok uint64) {
			defer func() {
				v.delChild(nil, tok)
				routineDone <- struct{}{}
			}()
			<-c.Done()
			atomic.AddInt64(&cancelledCount, 1)
		}(ctx, tok)
	}
	defer func() {
		for _, c := range cancels {
			c()
		}
	}()

	v.Abort()

	for i := 0; i < numRoutines; i++ {
		select {
		case <-routineDone:
		case <-time.After(3 * time.Second):
			for _, c := range cancels {
				c()
			}
			t.Fatalf("Issue #8: only %d/%d non-compiled routines cancelled by Abort()",
				atomic.LoadInt64(&cancelledCount), numRoutines)
		}
	}

	if got := atomic.LoadInt64(&cancelledCount); got != numRoutines {
		t.Fatalf("Issue #8: expected %d cancellations, got %d", numRoutines, got)
	}
}

// TestDelChildCleansUpCancelFn verifies that delChild calls the stop
// function to release context resources promptly, and that a subsequent Abort()
// (which re-calls idempotent stop) does not panic.
func TestDelChildCleansUpCancelFn(t *testing.T) {
	v := makeTestVM()

	_, routineCancel := context.WithCancel(context.Background())

	tok, err := v.addChild(nil, routineCancel)
	if err != nil {
		t.Fatal(err)
	}

	// delChild should call routineCancel for prompt cleanup.
	v.delChild(nil, tok)

	// Abort after delChild must not panic even though routineCancel was
	// already called — stop functions are idempotent.
	v.Abort()
}

// TestMixedCompiledAndNonCompiledAbort verifies that Abort() handles
// both compiled (VM-tracked) and non-compiled (cancelFn-tracked) children.
func TestMixedCompiledAndNonCompiledAbort(t *testing.T) {
	parent := makeTestVM()

	// Simulate a compiled child by creating a real child VM.
	child := makeTestVM()
	if _, err := parent.addChild(child, nil); err != nil {
		t.Fatal(err)
	}

	// Simulate a non-compiled child with a tracked stop function.
	routineCtx, routineCancel := context.WithCancel(context.Background())
	defer routineCancel()

	rtok, err := parent.addChild(nil, routineCancel)
	if err != nil {
		t.Fatal(err)
	}

	var nonCompiledDone int64
	doneCh := make(chan struct{})
	go func() {
		<-routineCtx.Done()
		atomic.StoreInt64(&nonCompiledDone, 1)
		close(doneCh)
	}()

	parent.Abort()

	// The compiled child should be aborted.
	if atomic.LoadInt64(&child.aborting) == 0 {
		t.Fatal("Issue #8: compiled child was not aborted")
	}

	// The non-compiled child should be cancelled via its stop function.
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("Issue #8: non-compiled routine was not cancelled in mixed scenario")
	}

	if atomic.LoadInt64(&nonCompiledDone) != 1 {
		t.Fatal("Issue #8: non-compiled routine context was not cancelled")
	}

	// Cleanup
	parent.delChild(child, 0)
	parent.delChild(nil, rtok)
}

// TestAddChildAfterAbortReturnsError verifies that addChild with a
// stop function correctly returns ErrVMAborted when the parent is aborting.
func TestAddChildAfterAbortReturnsError(t *testing.T) {
	v := makeTestVM()
	v.Abort()

	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, err := v.addChild(nil, cancel)
	if err != ErrVMAborted {
		t.Fatalf("Issue #8: expected ErrVMAborted after Abort(), got %v", err)
	}
}

// Abort() TOCTOU between atomic.Load and Lock
//
// Abort() first performs an atomic.Load check:
//
//     if atomic.LoadInt64(&v.aborting) != 0 { return }
//     v.childCtl.Lock()
//     atomic.StoreInt64(&v.aborting, 1)
//     v.stop()
//     ...
//     v.childCtl.Unlock()
//
// Two concurrent Abort() callers can both observe aborting==0 at the atomic
// check and both proceed toward the lock. The first goroutine acquires the
// lock, stores aborting=1, calls stop(), iterates children, then unlocks.
// The second goroutine has already passed the check with aborting==0, so it
// acquires the lock next and repeats the entire body — calling stop() and
// every child Abort() a second time.
//
// The fix replaces the load+check+store sequence with an atomic.CompareAndSwap,
// guaranteeing that exactly one goroutine transitions aborting 0→1. All other
// goroutines that lose the CAS exit immediately.

// TestAbortConcurrentTOCTOU reproduces the TOCTOU bug deterministically.
//
// We hold childCtl.Lock() before launching two Abort() goroutines. Both
// goroutines execute the atomic check (aborting==0, passes) and then block
// on Lock(). After a brief sleep — during which both goroutines are provably
// blocked on Lock() — we release the lock. Both goroutines now run the abort
// body in sequence: with the bug, the tracked cancelFn is called twice
// (callCount==2); with the CAS fix, only the first goroutine succeeds and the
// cancelFn is called exactly once (callCount==1).
func TestAbortConcurrentTOCTOU(t *testing.T) {
	var callCount int64
	cancelFn := func() {
		atomic.AddInt64(&callCount, 1)
	}

	v := makeTestVM()
	if _, err := v.addChild(nil, cancelFn); err != nil {
		t.Fatal(err)
	}

	// Hold the mutex BEFORE launching the goroutines.
	// Both goroutines will execute the atomic.Load check (seeing aborting==0),
	// pass the check, and then block at v.childCtl.Lock() — because we hold it.
	v.childCtl.Lock()

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			v.Abort()
		}()
	}

	// Give goroutines time to be scheduled, execute the atomic check, and
	// block at v.childCtl.Lock(). 20 ms is generous for any real system.
	time.Sleep(20 * time.Millisecond)

	// Release the lock. Both goroutines have already passed the atomic check.
	// Without the fix: goroutine 1 runs the body (callCount=1), unlocks;
	// goroutine 2 runs the body again (callCount=2), unlocks.
	// With the fix (CAS): goroutine 1 sets aborting=1 and calls cancelFn;
	// goroutine 2's CAS fails, it returns immediately — callCount stays 1.
	v.childCtl.Unlock()
	wg.Wait()

	got := atomic.LoadInt64(&callCount)
	if got != 1 {
		t.Fatalf("TOCTOU bug: Abort() called cancelFn %d times, expected exactly 1 — "+
			"both goroutines passed the atomic.Load check before the lock was released, "+
			"then both ran the abort body sequentially", got)
	}
}

// TestAbortIdempotentSingleCaller verifies that calling Abort() multiple times
// from a single goroutine does not call the tracked stop function more than once.
func TestAbortIdempotentSingleCaller(t *testing.T) {
	var callCount int64
	cancelFn := func() {
		atomic.AddInt64(&callCount, 1)
	}

	v := makeTestVM()
	if _, err := v.addChild(nil, cancelFn); err != nil {
		t.Fatal(err)
	}

	v.Abort()
	v.Abort()
	v.Abort()

	got := atomic.LoadInt64(&callCount)
	if got != 1 {
		t.Fatalf("Abort() called cancelFn %d times, expected exactly 1", got)
	}
}

// TestAbortConcurrentManyGoroutines stress-tests that many concurrent Abort()
// calls produce exactly one invocation of each tracked stop function.
func TestAbortConcurrentManyGoroutines(t *testing.T) {
	const N = 50

	for iter := 0; iter < 20; iter++ {
		var callCount int64
		cancelFn := func() {
			atomic.AddInt64(&callCount, 1)
		}

		v := makeTestVM()
		if _, err := v.addChild(nil, cancelFn); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(N)
		for i := 0; i < N; i++ {
			go func() {
				defer wg.Done()
				<-start
				v.Abort()
			}()
		}
		close(start)
		wg.Wait()

		got := atomic.LoadInt64(&callCount)
		if got != 1 {
			t.Fatalf("iter %d: Abort() called cancelFn %d times with %d concurrent callers, expected exactly 1",
				iter, got, N)
		}
	}
}

// TestAbortChildAbortedExactlyOnce verifies that a child VM's aborting flag
// is only set once even when the parent Abort() is called concurrently.
func TestAbortChildAbortedExactlyOnce(t *testing.T) {
	parent := makeTestVM()
	child := makeTestVM()

	if _, err := parent.addChild(child, nil); err != nil {
		t.Fatal(err)
	}

	// Hold the lock to force both goroutines past the atomic check simultaneously.
	parent.childCtl.Lock()

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			parent.Abort()
		}()
	}

	time.Sleep(20 * time.Millisecond)
	parent.childCtl.Unlock()
	wg.Wait()

	// cleanup child from parent's WaitGroup so makeTestVM can be GC'd
	parent.delChild(child, 0)

	// The parent flag should be exactly 1.
	if got := atomic.LoadInt64(&parent.aborting); got != 1 {
		t.Fatalf("parent.aborting = %d, expected 1", got)
	}
	// The child flag should be exactly 1.
	if got := atomic.LoadInt64(&child.aborting); got != 1 {
		t.Fatalf("child.aborting = %d, expected 1", got)
	}
}

// checkGrowStack sets v.err but RunCompiled continues to access v.stack
//
// When a CompiledFunction with a very large NumLocals is called via
// RunCompiled, OpCall sets:
//
//   v.sp = v.sp - numArgs + callee.NumLocals
//
// If the jump lands at or beyond StackSize the end-of-loop
// checkGrowStack(0) correctly sets v.err = ErrStackOverflow and returns
// false, causing run() to return.  However the deferred body of
// RunCompiled then contains:
//
//   if fn != nil && atomic.LoadInt64(&v.aborting) == 0 {
//       val = v.stack[v.sp-1]   // ← sp may be >> len(v.stack)
//   }
//
// Because v.err is never consulted here, an OOB access panics when the
// stack was never grown to match the overflowed sp value.
//
// Fix: guard the return-value extraction with `v.err == nil` so that
// a stack overflow exits cleanly with ErrStackOverflow instead of a
// runtime panic.

// bigLocalsFn returns a CompiledFunction whose single call increases sp
// from its current position by exactly numLocals slots.  With
// numLocals == StackSize the very first call pushes sp to StackSize or
// beyond, hitting the overflow check before any stack growth can occur.
func bigLocalsFn(numLocals int) *CompiledFunction {
	return &CompiledFunction{
		// The body only needs to return; locals are never actually used.
		Instructions:  MakeInstruction(parser.OpReturn, 0),
		NumLocals:     numLocals,
		NumParameters: 0,
	}
}

// TestStackOverflowFromLargeNumLocalsDoesNotPanic is the primary
// regression test.  Before the fix, RunCompiled panics with an index
// out of range because the stack was never grown to hold the overflowed
// sp value.  After the fix it must return a wrapped ErrStackOverflow
// error without panicking.
func TestStackOverflowFromLargeNumLocalsDoesNotPanic(t *testing.T) {
	fn := bigLocalsFn(DefaultConfig.StackSize) // one call: sp → ~StackSize+5 (overflow)

	v := makeTestVM()

	var (
		runErr    error
		didPanic  bool
		panicInfo interface{}
	)

	// Wrap the call so that a panic is treated as a test failure rather
	// than crashing the whole test binary.
	func() {
		defer func() {
			if r := recover(); r != nil {
				didPanic = true
				panicInfo = r
			}
		}()
		_, runErr = v.RunCompiled(fn)
	}()

	if didPanic {
		t.Fatalf(
			"RunCompiled panicked with an index-out-of-range error instead of "+
				"returning ErrStackOverflow cleanly.\n"+
				"This reproduces the checkGrowStack-sets-v.err-but-execution-continues bug.\n"+
				"Panic value: %v",
			panicInfo,
		)
	}
	if runErr == nil {
		t.Fatal("expected a stack-overflow error, got nil")
	}
	if !strings.Contains(runErr.Error(), "stack overflow") {
		t.Fatalf("expected 'stack overflow' in error, got: %v", runErr)
	}
}

// TestStackOverflowFromLargeNumLocalsIsIdempotent verifies that calling
// RunCompiled a second time on the same (now-reset) VM also returns a
// clean error.  This guards against any stale sp value leaking between
// runs.
func TestStackOverflowFromLargeNumLocalsIsIdempotent(t *testing.T) {
	fn := bigLocalsFn(DefaultConfig.StackSize)
	v := makeTestVM()

	for i := 0; i < 3; i++ {
		var (
			runErr   error
			didPanic bool
		)
		func() {
			defer func() {
				if recover() != nil {
					didPanic = true
				}
			}()
			_, runErr = v.RunCompiled(fn)
		}()

		if didPanic {
			t.Fatalf("attempt %d: RunCompiled panicked (expected clean ErrStackOverflow)", i+1)
		}
		if runErr == nil {
			t.Fatalf("attempt %d: expected stack overflow error, got nil", i+1)
		}
		if !strings.Contains(runErr.Error(), "stack overflow") {
			t.Fatalf("attempt %d: unexpected error: %v", i+1, runErr)
		}
	}
}

// TestStackOverflowFromDeepRecursionDoesNotPanic is a regression test for
// the MaxFrames code path in run().  It stores the recursive function in
// globals[0] so the function can call itself, driving framesIndex past
// MaxFrames.  An OpNull between OpCall and OpReturn breaks the
// tail-call-optimisation pattern (which would otherwise infinite-loop
// without growing frames) so that each call genuinely pushes a new frame.
//
// Unlike the large-NumLocals tests above, this test does NOT panic before
// the fix — when MaxFrames fires, sp is still within len(v.stack).  It is
// included as a regression guard to ensure clean error handling for deep
// legitimate recursion.
func TestStackOverflowFromDeepRecursionDoesNotPanic(t *testing.T) {
	v := makeTestVM()

	// selfCall body (in pseudo-asm):
	//   GetGlobal 0      ; push self
	//   Call 0 0         ; call self() → result on stack
	//   Null             ; push undefined  (breaks tail-call pattern)
	//   Pop              ; discard it
	//   Return 1         ; return the nested call's result
	selfCall := &CompiledFunction{
		NumLocals:     1,
		NumParameters: 0,
	}
	selfCall.Instructions = concatInsts(
		MakeInstruction(parser.OpGetGlobal, 0),
		MakeInstruction(parser.OpCall, 0, 0),
		MakeInstruction(parser.OpNull), // prevents tail-call optimisation
		MakeInstruction(parser.OpPop),
		MakeInstruction(parser.OpReturn, 1),
	)
	v.globals[0] = selfCall

	var (
		runErr   error
		didPanic bool
		pval     interface{}
	)
	func() {
		defer func() {
			if r := recover(); r != nil {
				didPanic = true
				pval = r
			}
		}()
		_, runErr = v.RunCompiled(selfCall)
	}()

	if didPanic {
		t.Fatalf("RunCompiled panicked during deep recursion: %v", pval)
	}
	if runErr == nil {
		t.Fatal("expected a stack-overflow error from deep recursion, got nil")
	}
	if !strings.Contains(runErr.Error(), "stack overflow") {
		t.Fatalf("expected 'stack overflow' in error, got: %v", runErr)
	}
}

// TestMakeObjectUnknownTypeDoesNotPanic verifies that MakeObject returns nil
// instead of panicking when it receives a type byte not in _typeMap.
func TestMakeObjectUnknownTypeDoesNotPanic(t *testing.T) {
	var panicked bool
	var panicVal interface{}

	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				panicVal = r
			}
		}()
		// 0xFF is not a valid type code; currently panics with
		// "unknown type code: …"; after the fix it returns nil.
		_ = MakeObject(0xFF)
	}()

	if panicked {
		t.Fatalf("MakeObject panicked instead of returning nil for unknown type code 0xFF: %v", panicVal)
	}
}

// TestUnmarshalObjectUnknownTypeDoesNotPanic verifies that UnmarshalObject
// returns an error (not a panic) when the first byte is an unknown type code.
// Before the fix, MakeObject panics inside UnmarshalObject, crashing the host.
func TestUnmarshalObjectUnknownTypeDoesNotPanic(t *testing.T) {
	const badType = byte(0xFF)
	buf := []byte{badType}

	var panicked bool
	var panicVal interface{}
	var err error

	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				panicVal = r
			}
		}()
		_, _, err = UnmarshalObject(0, buf)
	}()

	if panicked {
		t.Fatalf("UnmarshalObject panicked instead of returning an error for unknown type byte 0xFF: %v", panicVal)
	}
	if err == nil {
		t.Fatal("UnmarshalObject should have returned an error for unknown type byte, got nil")
	}
}

// TestUnmarshalSliceLengthBombDoesNotAllocate verifies that reading an Object
// array constant from a buffer whose varint-encoded length far exceeds the
// remaining bytes does not cause a giant backing-slice allocation.
//
// A varint-encoded claim of 1<<20 Objects in a tiny buffer should be rejected
// immediately.  A decoder that sizes its backing slice from the claimed
// length would allocate ~8 MB of interface{} pointers before discovering the
// buffer is empty.  With a claim of 1<<31-1 the allocation would be ~16 GB
// and crash the host process.
func TestUnmarshalSliceLengthBombDoesNotAllocate(t *testing.T) {
	const claimedLen = 1 << 20 // 1 048 576 elements

	// Encode the claimed length as an unsigned varint into a tiny buffer.
	var rawBuf [10]byte
	n := 0
	v := uint(claimedLen)
	for v >= 0x80 {
		rawBuf[n] = byte(v) | 0x80
		v >>= 7
		n++
	}
	rawBuf[n] = byte(v)
	n++

	// Build a 1+n byte payload: type tag _array + the length varint.
	// No actual element bytes follow — the buffer is intentionally too small.
	arrayPayload := make([]byte, 1+n)
	arrayPayload[0] = _array // type tag for an Array constant
	copy(arrayPayload[1:], rawBuf[:n])

	var ms1, ms2 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&ms1)

	// Before the fix, UnmarshalSlice allocates make([]Object, 1<<20) before
	// discovering the buffer is empty, and then the first element read panics
	// with an index-out-of-bounds (b[n] with n >= len(b)). Wrap in recover.
	func() {
		defer func() { recover() }() //nolint
		_, _, _ = UnmarshalObject(0, arrayPayload)
	}()

	runtime.GC()
	runtime.ReadMemStats(&ms2)

	allocatedBytes := int64(ms2.TotalAlloc - ms1.TotalAlloc)
	// Before fix: make([]Object, 1<<20) allocates at least 8 MB.
	// After fix: immediate ErrBufTooSmall without any significant allocation.
	const maxAllowedAlloc = 1 << 16 // 64 KB generous upper bound
	if allocatedBytes > maxAllowedAlloc {
		t.Errorf(
			"UnmarshalSlice allocated %d bytes for a buffer claiming %d elements — "+
				"length cap missing: should reject s > len(b) without allocating",
			allocatedBytes, claimedLen,
		)
	}
}

// ── 3.3 Map/Array partial locking in encoding ────────────────────────────
//
// SizeOfObject and MarshalObject walk Array.Value and Map.Value without
// acquiring the object's sync.RWMutex. A concurrent IndexSet (or any other
// write that holds the mutex) races with the encoding path. The fix takes a
// snapshot under RLock before processing each mutable collection, preventing
// the data race and ensuring consistent size/marshal views.

func TestMapSizeOfObjectRace(t *testing.T) {
	m := &Map{Value: make(map[string]Object)}
	m.Value["key"] = &Int{Value: 1}

	const N = 80
	var wg sync.WaitGroup
	wg.Add(N * 2)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			SizeOfObject(m)
		}()
		go func() {
			defer wg.Done()
			m.mu.Lock()
			m.Value["extra"] = &Int{Value: 2}
			m.mu.Unlock()
		}()
	}
	wg.Wait()
}

func TestArraySizeOfObjectRace(t *testing.T) {
	arr := &Array{Value: []Object{&Int{Value: 1}}}

	const N = 80
	var wg sync.WaitGroup
	wg.Add(N * 2)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			SizeOfObject(arr)
		}()
		go func() {
			defer wg.Done()
			arr.mu.Lock()
			arr.Value = append(arr.Value, &Int{Value: 2})
			arr.mu.Unlock()
		}()
	}
	wg.Wait()
}

// ── 3.4 vmChildCtl.cancelFns grows without bound ─────────────────────────
//
// addChild appends every non-nil stop function to a flat slice; delChild
// calls the functions for prompt resource release but never removes the
// entries. After N add/del pairs the slice still holds N dead entries.
// Abort() then iterates all N entries on every invocation — O(N) wasted
// work — and the memory is never reclaimed. The fix tracks stop functions
// in a map keyed by a monotonic sequence token; delChild removes the entry,
// keeping the collection bounded.

func TestCancelFnsDoNotGrowAfterDelChild(t *testing.T) {
	v := makeTestVM()
	const N = 100
	for i := 0; i < N; i++ {
		fn := func() {}
		tok, err := v.addChild(nil, fn)
		if err != nil {
			t.Fatal(err)
		}
		v.delChild(nil, tok)
	}
	v.childCtl.Lock()
	n := len(v.childCtl.cancelFns)
	v.childCtl.Unlock()
	if n > 0 {
		t.Fatalf("cancelFns grew to %d after %d add/del cycles; expected 0.\n"+
			"delChild must remove entries instead of leaving them in the slice.", n, N)
	}
}

// Abort() must not invoke any stop function already removed by delChild.
func TestAbortDoesNotCallRemovedCancelFns(t *testing.T) {
	v := makeTestVM()
	var callCount int64
	fn := func() { atomic.AddInt64(&callCount, 1) }

	tok, err := v.addChild(nil, fn)
	if err != nil {
		t.Fatal(err)
	}
	v.delChild(nil, tok) // fn called once here, entry should be removed

	// Reset; Abort must NOT call fn again.
	atomic.StoreInt64(&callCount, 0)
	v.Abort()

	if n := atomic.LoadInt64(&callCount); n != 0 {
		t.Fatalf("Abort() called a stop function %d extra time(s) after delChild removed it", n)
	}
}

// ── 3.7 Routine return value double-locking pattern ───────────────────────
//
// The goroutine in builtinStart previously set gvm.ret under gvm.mu then
// immediately closed doneChan. A reader waiting on doneChan could acquire
// gvm.mu for the ret read between the two separate gvm.mu lock/unlock blocks
// (one for ret, one for VM=nil). Correctness relied on the channel-close
// memory barrier; a future refactor removing the channel would silently break
// the ordering. The fix stores ret through atomic.Pointer[ret], making the
// happens-before guarantee self-contained and explicit.

func TestRoutineVMRetOrderingIsCorrect(t *testing.T) {
	// Exercise the write/read pattern directly without going through the full
	// VM to avoid test-infra overhead, while still validating the ordering.
	const iterations = 500
	for iter := 0; iter < iterations; iter++ {
		gvm := &routineVM{
			doneChan: make(chan struct{}),
		}
		want := &Int{Value: int64(iter)}

		go func() {
			gvm.retPtr.Store(&ret{val: want, err: nil})
			atomic.StoreInt64(&gvm.done, 1)
			close(gvm.doneChan)
		}()

		const readers = 5
		var rg sync.WaitGroup
		rg.Add(readers)
		var bad int64
		for range readers {
			go func() {
				defer rg.Done()
				_, _ = gvm.wait(context.Background(), -1)
				r := gvm.retPtr.Load()
				if r == nil || r.val != want {
					atomic.AddInt64(&bad, 1)
				}
			}()
		}
		rg.Wait()
		if bad != 0 {
			t.Fatalf("iter %d: %d reader(s) saw wrong/nil ret after wait()", iter, bad)
		}
	}
}

// ── 3.5 BuiltinModule.AsFrozenMap shares ObjectPtr references ─────────
//
// ObjectPtr.Copy() returns the receiver itself (same pointer). When
// AsFrozenMap calls v.Copy() for each attribute, ObjectPtr attributes are
// shared across every Map it produces. Two VMs importing the same
// module therefore hold identical ObjectPtr cells; a write through one VM's
// cell is immediately visible in the other, causing a silent data race. The
// fix creates a new ObjectPtr cell containing a Copy() of the pointed-to
// value, so each caller gets an independent cell.

func TestObjectPtrCopyReturnsNewCell(t *testing.T) {
	val := Object(&Int{Value: 42})
	op := &ObjectPtr{Value: &val}

	got := op.Copy().(*ObjectPtr)
	if got == op {
		t.Fatal("ObjectPtr.Copy() returned the same pointer.\n" +
			"Two VMs importing the same module will share a mutable free-variable cell.")
	}
}

// The copied cell must also be independent: mutating the copy must not
// affect the original, and vice versa.
func TestObjectPtrCopyCellIsIndependent(t *testing.T) {
	orig := Object(&Int{Value: 1})
	op := &ObjectPtr{Value: &orig}

	copied := op.Copy().(*ObjectPtr)
	// Mutate via the copy.
	newVal := Object(&Int{Value: 99})
	copied.Value = &newVal

	// Original must be unaffected.
	if (*op.Value).(*Int).Value != 1 {
		t.Fatal("mutating the copied ObjectPtr cell affected the original")
	}
}

// Two calls to AsFrozenMap must produce independently-celled ObjectPtr
// attributes.
func TestBuiltinModuleObjectPtrAttrsAreIndependent(t *testing.T) {
	val := Object(&Int{Value: 1})
	mod := &BuiltinModule{Attrs: map[string]Object{
		"cell": &ObjectPtr{Value: &val},
	}}
	m1 := mod.AsFrozenMap("mymod")
	m2 := mod.AsFrozenMap("mymod")

	ptr1 := m1.Value["cell"].(*ObjectPtr)
	ptr2 := m2.Value["cell"].(*ObjectPtr)
	if ptr1 == ptr2 {
		t.Fatal("AsFrozenMap returned the same ObjectPtr for two callers.\n" +
			"Concurrent VMs will share a mutable free-variable cell.")
	}
}

// TestCallFuncWithBuiltinFunction verifies that CallFunc correctly
// dispatches to a BuiltinFunction's Call method.
func TestCallFuncWithBuiltinFunction(t *testing.T) {
	called := false
	fn := &BuiltinFunction{
		Name: "test",
		Value: func(ctx context.Context, args ...Object) (Object, error) {
			called = true
			if len(args) != 1 {
				return nil, fmt.Errorf("expected 1 arg, got %d", len(args))
			}
			return args[0], nil
		},
	}

	ctx := context.Background()
	result, err := CallFunc(ctx, fn, &Int{Value: 42})
	if err != nil {
		t.Fatalf("CallFunc with builtin: unexpected error: %v", err)
	}
	if !called {
		t.Fatal("CallFunc with builtin: function was not called")
	}
	intVal, ok := result.(*Int)
	if !ok || intVal.Value != 42 {
		t.Fatalf("CallFunc with builtin: expected Int(42), got %v", result)
	}
}

// TestCallFuncWithCompiledFunctionNoVM verifies that CallFunc returns a
// clear error when asked to run a CompiledFunction but no VM is present
// in the context.
func TestCallFuncWithCompiledFunctionNoVM(t *testing.T) {
	fn := &CompiledFunction{}
	ctx := context.Background()

	_, err := CallFunc(ctx, fn, &Int{Value: 1})
	if err == nil {
		t.Fatal("CallFunc with compiled fn and no VM: expected error, got nil")
	}
}

// TestCallFuncWithNilFunction verifies that CallFunc returns an error
// when called with a nil function object.
func TestCallFuncWithNilFunction(t *testing.T) {
	ctx := context.Background()
	_, err := CallFunc(ctx, nil)
	if err == nil {
		t.Fatal("CallFunc with nil: expected error, got nil")
	}
}

func BenchmarkMakeInstruction(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = MakeInstruction(parser.OpConstant, 42)
	}
}

func BenchmarkObjectMarshal(b *testing.B) {
	obj := &Array{Value: []Object{
		&Int{Value: 1}, &String{Value: "two"}, &Bool{},
	}}
	size := SizeOfObject(obj)
	buf := make([]byte, size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n := MarshalObject(0, buf, obj); n != size {
			b.Fatalf("wrote %d, want %d", n, size)
		}
	}
}

func BenchmarkCountAllocs(b *testing.B) {
	obj := &Array{Value: []Object{
		&Int{Value: 1}, &String{Value: "two"}, &Int{Value: 3},
	}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = CountAllocs(obj)
	}
}

func TestMakeInstructionCheckedValidation(t *testing.T) {
	// Valid: a 2-byte operand fits.
	if _, err := MakeInstructionChecked(parser.OpConstant, 1); err != nil {
		t.Fatalf("valid instruction: %v", err)
	}
	// Unknown opcode.
	if _, err := MakeInstructionChecked(parser.Opcode(250), 0); err == nil {
		t.Fatal("unknown opcode: expected an error")
	}
	// Missing operand.
	if _, err := MakeInstructionChecked(parser.OpConstant); err == nil {
		t.Fatal("missing operand: expected an error")
	}
	// Operand too large for a 2-byte field.
	if _, err := MakeInstructionChecked(parser.OpConstant, 1<<20); err == nil {
		t.Fatal("oversized operand: expected an error")
	}
	// The unchecked variant encodes the same bytes for a valid call.
	if got, want := MakeInstruction(parser.OpConstant, 1), mustChecked(t, parser.OpConstant, 1); string(got) != string(want) {
		t.Fatalf("MakeInstruction = %v, MakeInstructionChecked = %v", got, want)
	}
}

func mustChecked(t *testing.T, op parser.Opcode, operands ...int) []byte {
	t.Helper()
	b, err := MakeInstructionChecked(op, operands...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFormatInstructions(t *testing.T) {
	code := append(mustChecked(t, parser.OpConstant, 7), mustChecked(t, parser.OpPop)...)
	lines := FormatInstructions(code, 0)
	if len(lines) == 0 {
		t.Fatal("FormatInstructions returned nothing")
	}
	if _, err := FormatInstructionsChecked(code, 0); err != nil {
		t.Fatalf("FormatInstructionsChecked valid: %v", err)
	}
	// A stray opcode byte must be reported instead of panicking.
	if _, err := FormatInstructionsChecked([]byte{250}, 0); err == nil {
		t.Fatal("FormatInstructionsChecked(unknown opcode): expected an error")
	}
}

func TestModuleMapOperations(t *testing.T) {
	m := NewModuleMap()
	attrs := map[string]Object{"f": &BuiltinFunction{Name: "f"}}
	m.AddBuiltinModule("builtin", attrs)
	m.AddSourceModule("source", []byte(`export 1`))

	if got := m.Get("builtin"); got == nil {
		t.Fatal("Get(builtin) = nil")
	}
	if got := m.GetBuiltinModule("builtin"); got == nil || got.Attrs["f"] == nil {
		t.Fatal("GetBuiltinModule(builtin) missing")
	}
	if got := m.GetBuiltinModule("source"); got != nil {
		t.Fatal("GetBuiltinModule(source) should be nil")
	}
	if got := m.GetSourceModule("source"); got == nil || len(got.Src) == 0 {
		t.Fatal("GetSourceModule(source) missing")
	}
	if got := m.GetSourceModule("builtin"); got != nil {
		t.Fatal("GetSourceModule(builtin) should be nil")
	}
	if got := m.Get("nope"); got != nil {
		t.Fatal("Get(nope) should be nil")
	}

	seen := 0
	m.Each(func(name string, mod Importable) {
		seen++
		if name == "" || mod == nil {
			t.Errorf("Each yielded %q/%v", name, mod)
		}
	})
	if seen != 2 {
		t.Fatalf("Each visited %d modules, want 2", seen)
	}

	c := m.Copy()
	if c.Get("builtin") == nil || c.Get("source") == nil {
		t.Fatal("Copy lost a module")
	}
	m.Remove("builtin")
	if m.Get("builtin") != nil {
		t.Fatal("Remove did not remove the module")
	}
	if c.Get("builtin") == nil {
		t.Fatal("Remove affected the copy")
	}
}

func TestCountAllocsAndAggregateCost(t *testing.T) {
	inner := &Array{Value: []Object{&Int{Value: 1}, &String{Value: "s"}}}
	outer := &Array{Value: []Object{inner, &Map{Value: map[string]Object{"k": inner}}}}
	if got := CountAllocs(outer); got <= 0 {
		t.Fatalf("CountAllocs = %d", got)
	}
	if got := AggregateCost(outer); got <= 0 {
		t.Fatalf("AggregateCost = %d", got)
	}

	// A cycle must terminate and be counted once.
	cyclic := &Array{}
	cyclic.Value = []Object{cyclic, &Int{Value: 1}}
	if got := CountAllocs(cyclic); got <= 0 {
		t.Fatalf("CountAllocs(cycle) = %d", got)
	}
	if got := AggregateCost(cyclic); got <= 0 {
		t.Fatalf("AggregateCost(cycle) = %d", got)
	}
}

func TestCallFunc(t *testing.T) {
	fn := &BuiltinFunction{Name: "double", Value: func(ctx context.Context, args ...Object) (Object, error) {
		return &Int{Value: 2}, nil
	}}
	got, err := CallFunc(context.Background(), fn)
	if err != nil {
		t.Fatalf("CallFunc: %v", err)
	}
	if v, ok := got.(*Int); !ok || v.Value != 2 {
		t.Fatalf("CallFunc = %v", got)
	}
	if _, err := CallFunc(context.Background(), nil); err == nil {
		t.Fatal("CallFunc(nil): expected an error")
	}
	// A compiled function needs a VM in the context to clone.
	if _, err := CallFunc(context.Background(), &CompiledFunction{}); err == nil {
		t.Fatal("CallFunc(compiled, no VM): expected an error")
	}
}
