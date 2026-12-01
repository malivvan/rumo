package vm

import (
	"context"
	"fmt"
	"math"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// NOTE: builtinStop and builtinChan are registered in builtins.go init()
// to keep ALL builtin indices in one deterministic table (issue 6.6).

type ret struct {
	val Object
	err error
}

type routineVM struct {
	// done is written and read with 64-bit atomics, so it must stay the first
	// field: only the first word of a struct is 8-byte aligned on 32-bit hosts.
	done     int64
	mu       sync.Mutex
	*VM                          // if not nil, run CompiledFunction in VM
	cancelFn context.CancelFunc  // stop for non-compiled callables
	retPtr   atomic.Pointer[ret] // written once before doneChan is closed
	doneChan chan struct{}
}

// Starts a independent concurrent routine which runs fn(arg1, arg2, ...)
//
// If fn is CompiledFunction, the current running VM will be cloned to create
// a new VM in which the CompiledFunction will be running.
//
// The fn can also be any object that has Call() method, such as BuiltinFunction,
// in which case no cloned VM will be created.
//
// Returns a routineVM object that has wait, result, stop methods.
//
// The routineVM will not exit unless:
//  1. All its descendant routineVMs exit
//  2. It calls stop()
//  3. Its routineVM object stop() is called on behalf of its parent VM
//
// The latter 2 cases will trigger aborting procedure of all the descendant routineVMs,
// which will further result in #1 above.
func builtinStart(ctx context.Context, args ...Object) (Object, error) {
	vm, ok := VMFromContext(ctx)
	if !ok {
		return nil, ErrNoVM
	}
	if len(args) == 0 {
		return nil, ErrWrongNumArguments
	}

	fn := args[0]
	if !fn.CanCall() {
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "callable function",
			Found:    fn.TypeName(),
		}
	}

	gvm := &routineVM{
		doneChan: make(chan struct{}),
	}

	var callers []frame
	var callCtx context.Context
	cfn, compiled := fn.(*CompiledFunction)
	if compiled {
		gvm.VM = vm.ShallowClone()
		// Deep-copy the closure's Free variables so the child VM operates
		// on its own isolated *ObjectPtr cells and does not race with the
		// parent (or other children) on closed-over variables. (Issue #2)
		cfn = isolateClosureFree(cfn)
	} else {
		callers = vm.callers()
		// Create an independent derived context so that gvm.stop() can
		// stop non-compiled callables. Without this, the callable
		// receives the parent's context and stop() is a no-op. (Issue #7)
		callCtx, gvm.cancelFn = context.WithCancel(ctx)
	}

	cancelTok, err := vm.addChild(gvm.VM, gvm.cancelFn)
	if err != nil {
		return nil, err
	}
	go func() {
		var val Object
		var err error
		defer func() {
			if perr := recover(); perr != nil {
				if callers != nil {
					err = fmt.Errorf("\nRuntime Panic: %v%s\n%s", perr, vm.callStack(callers), debug.Stack())
				} else {
					err = fmt.Errorf("\nRuntime Panic: %v\n%s", perr, debug.Stack())
				}
			}
			if err != nil {
				vm.addError(err)
			}
			// Store ret atomically before closing doneChan so that any
			// goroutine unblocked by the close sees a fully-written ret
			// without needing an additional mutex acquisition.
			gvm.retPtr.Store(&ret{val, err})
			atomic.StoreInt64(&gvm.done, 1)
			close(gvm.doneChan)
			vm.delChild(gvm.VM, cancelTok)
			gvm.mu.Lock()
			gvm.VM = nil
			gvm.mu.Unlock()
		}()

		if cfn != nil {
			val, err = gvm.RunCompiled(cfn, args[1:]...)
		} else {
			val, err = fn.Call(callCtx, args[1:]...)
		}
	}()

	obj := map[string]Object{
		"result": &BuiltinFunction{Value: gvm.getRet},
		"wait":   &BuiltinFunction{Value: gvm.waitTimeout},
		"stop":   &BuiltinFunction{Value: gvm.stop},
	}
	return &Map{Value: obj}, nil
}

// Triggers the termination process of the current VM and all its descendant VMs.
func builtinStop(ctx context.Context, args ...Object) (Object, error) {
	vm, ok := VMFromContext(ctx)
	if !ok {
		return nil, ErrNoVM
	}
	if len(args) != 0 {
		return nil, ErrWrongNumArguments
	}
	vm.Abort() // aborts self and all descendant VMs
	// The run loop's cheap per-instruction check uses the local mirror; this
	// builtin runs in the VM's own goroutine, so it can set it directly.
	vm.abortingLocal = true
	return nil, nil
}

// wait waits for the routine to finish. A negative timeout waits without a
// deadline. The caller's context aborts the wait.
func (gvm *routineVM) wait(ctx context.Context, seconds int64) (bool, error) {
	if atomic.LoadInt64(&gvm.done) == 1 {
		return true, nil
	}

	var timeout <-chan time.Time
	if seconds >= 0 {
		maxSeconds := int64(math.MaxInt64 / int64(time.Second))
		if seconds > maxSeconds {
			seconds = maxSeconds
		}
		timer := time.NewTimer(time.Duration(seconds) * time.Second)
		defer timer.Stop()
		timeout = timer.C
	}

	select {
	case <-gvm.doneChan:
		return true, nil
	case <-ctx.Done():
		return false, ErrVMAborted
	case <-timeout:
		return false, nil
	}
}

// Waits for the routineVM to complete up to timeout seconds.
// Returns true if the routineVM exited(successfully or not) within the timeout.
// Waits forever if the optional timeout not specified, or timeout < 0.
func (gvm *routineVM) waitTimeout(ctx context.Context, args ...Object) (Object, error) {
	if len(args) > 1 {
		return nil, ErrWrongNumArguments
	}
	timeOut := -1
	if len(args) == 1 {
		t, ok := ToInt(args[0])
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name:     "first",
				Expected: "int(compatible)",
				Found:    args[0].TypeName(),
			}
		}
		timeOut = t
	}

	ok, err := gvm.wait(ctx, int64(timeOut))
	if err != nil {
		return nil, err
	}
	if ok {
		return TrueValue, nil
	}
	return FalseValue, nil
}

// Triggers the termination process of the routineVM and all its descendant VMs.
func (gvm *routineVM) stop(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 0 {
		return nil, ErrWrongNumArguments
	}
	gvm.mu.Lock()
	vm := gvm.VM
	cancel := gvm.cancelFn
	gvm.mu.Unlock()
	if vm != nil {
		vm.Abort()
	} else if cancel != nil {
		cancel()
	}
	return nil, nil
}

// Waits the routineVM to complete, return Error object if any runtime error occurred
// during the execution, otherwise return the result value of fn(arg1, arg2, ...)
func (gvm *routineVM) getRet(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 0 {
		return nil, ErrWrongNumArguments
	}

	if _, err := gvm.wait(ctx, -1); err != nil {
		return nil, err
	}
	// retPtr is stored atomically before doneChan is closed; wait() guarantees
	// the store is visible here without an additional mutex acquisition.
	r := gvm.retPtr.Load()
	if r != nil && r.err != nil {
		return &Error{Value: &String{Value: r.err.Error()}}, nil
	}
	if r != nil {
		return r.val, nil
	}
	return nil, nil
}

// isolateClosureFree returns a copy of fn whose Free *ObjectPtr cells have
// been deep-copied so that OpSetFree in the child VM does not mutate the
// parent's (or sibling routines') closed-over variables.
//
// The alias topology (which Free slots share the same *ObjectPtr) is
// computed once per *CompiledFunction under spawnOnce and reused on every
// subsequent spawn, avoiding a per-spawn hash-map allocation for the
// common case where captured values are simple (non-closure) types.
//
// A cross-function seen map is still threaded through the recursion when
// needed: if a Free cell holds an inner CompiledFunction whose own Free
// cells overlap with the outer function's cells, seen ensures they map to
// the same new *ObjectPtr-preserving intra-routine variable identity while
// isolating inter-routine access.
// IsolateClosureFree returns fn with fresh copies of its captured variable
// cells, so an independent execution context (such as a cloned Program) does
// not share closure state with the original. Functions without captures are
// returned unchanged. It is the exported form of the routine-isolation helper.
func IsolateClosureFree(fn *CompiledFunction) *CompiledFunction {
	return isolateClosureFree(fn)
}

func isolateClosureFree(fn *CompiledFunction) *CompiledFunction {
	if len(fn.Free) == 0 {
		return fn
	}
	// Lazily compute and cache the alias topology (which Free[i] slots
	// reference the same *ObjectPtr as an earlier slot j < i).
	fn.spawnOnce.Do(func() {
		alias := make([]int, len(fn.Free))
		for i, fv := range fn.Free {
			alias[i] = i // assume canonical until a duplicate is found
			for j := 0; j < i; j++ {
				if fn.Free[j] == fv {
					alias[i] = j
					break
				}
			}
		}
		fn.spawnAlias = alias
	})

	// Only allocate the cross-function dedup map when at least one Free
	// cell currently holds an inner closure with its own Free vars. In the
	// common case (captures of ints, strings, etc.) we skip this entirely.
	var seen map[*ObjectPtr]*ObjectPtr
	for _, fv := range fn.Free {
		if inner, ok := (*fv.Value).(*CompiledFunction); ok && len(inner.Free) > 0 {
			_ = inner
			seen = make(map[*ObjectPtr]*ObjectPtr)
			break
		}
	}
	return isolateClosureFreeRec(fn, seen)
}

func isolateClosureFreeRec(fn *CompiledFunction, seen map[*ObjectPtr]*ObjectPtr) *CompiledFunction {
	if len(fn.Free) == 0 {
		return fn
	}
	// Ensure the alias topology is available; this is a no-op if the outer
	// isolateClosureFree already ran it, and handles inner CompiledFunctions
	// encountered during recursion.
	fn.spawnOnce.Do(func() {
		alias := make([]int, len(fn.Free))
		for i, fv := range fn.Free {
			alias[i] = i
			for j := 0; j < i; j++ {
				if fn.Free[j] == fv {
					alias[i] = j
					break
				}
			}
		}
		fn.spawnAlias = alias
	})

	if seen == nil {
		seen = make(map[*ObjectPtr]*ObjectPtr)
	}
	n := len(fn.Free)
	newCells := make([]*ObjectPtr, n) // indexed by canonical (first-occurrence) index
	newFree := make([]*ObjectPtr, n)
	for i, fv := range fn.Free {
		canon := fn.spawnAlias[i]
		if canon < i {
			// Intra-function duplicate: reuse the cell already created for
			// the canonical slot, no further work needed.
			newFree[i] = newCells[canon]
			continue
		}
		// Canonical slot: check the cross-function seen map for sharing
		// between this function's cells and those of any inner closure.
		if dup, ok := seen[fv]; ok {
			newCells[i] = dup
			newFree[i] = dup
			continue
		}
		val := Object(UndefinedValue)
		if fv.Value != nil {
			val = *fv.Value
		}
		// Register the replacement before recursing so a self-referential
		// closure finds its placeholder instead of recursing forever.
		newFV := &ObjectPtr{Value: new(Object)}
		*newFV.Value = UndefinedValue
		seen[fv] = newFV
		if inner, ok := val.(*CompiledFunction); ok && len(inner.Free) > 0 {
			val = isolateClosureFreeRec(inner, seen)
		}
		*newFV.Value = val
		newCells[i] = newFV
		newFree[i] = newFV
	}
	return &CompiledFunction{
		Instructions:  fn.Instructions,
		NumLocals:     fn.NumLocals,
		NumParameters: fn.NumParameters,
		VarArgs:       fn.VarArgs,
		SourceMap:     fn.SourceMap,
		Free:          newFree,
	}
}

// objchan wraps a Go channel with close-state tracking so that
// double-close and send-on-closed return clean errors instead of
// panicking the goroutine.
type objchan struct {
	done   int64 // 1 after close; read with 64-bit atomics, so it stays first
	ch     chan Object
	closed sync.Once

	// mu serialises sender registration with closeChan; senders lets close
	// wait for in-flight sends before closing ch. Together they make a send
	// unable to race with the close, so no per-send recover is needed.
	mu      sync.Mutex
	senders sync.WaitGroup
	doneCh  chan struct{}
}

// Makes a channel to send/receive object
// Returns a chan object that has send, recv, close methods.
func builtinChan(ctx context.Context, args ...Object) (Object, error) {
	var size int
	switch len(args) {
	case 0:
	case 1:
		n, ok := ToInt(args[0])
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name:     "first",
				Expected: "int(compatible)",
				Found:    args[0].TypeName(),
			}
		}
		if n < 0 {
			return nil, ErrInvalidArgumentType{
				Name:     "first",
				Expected: "non-negative int",
				Found:    args[0].TypeName(),
			}
		}
		cfg := ConfigFromContext(ctx)
		if cfg.MaxAllocs > 0 && int64(n) > cfg.MaxAllocs {
			return nil, ErrObjectAllocLimit
		}
		size = n
	default:
		return nil, ErrWrongNumArguments
	}

	// Channels are backed by a local Go channel (see chan.go); the js/wasm
	// target uses the same implementation and behaves like GOMAXPROCS=1.
	return NewLocalChan(size), nil
}

// Sends an obj to the channel, will block if channel is full and the VM has not been aborted.
// Returns an error if the channel has been closed.
func (oc *objchan) send(ctx context.Context, args ...Object) (ret Object, err error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	if err := ctx.Err(); err != nil {
		return nil, ErrVMAborted
	}

	// Register as an in-flight sender. closeChan waits for these before
	// closing the underlying channel, so the send below can never hit a
	// closed channel (which would panic a plain Go channel). The lock makes
	// registration race-free against close without holding it across the
	// potentially blocking send.
	oc.mu.Lock()
	if atomic.LoadInt64(&oc.done) == 1 {
		oc.mu.Unlock()
		return nil, ErrSendOnClosedChannel
	}
	oc.senders.Add(1)
	oc.mu.Unlock()

	select {
	case <-ctx.Done():
		oc.senders.Done()
		return nil, ErrVMAborted
	case <-oc.doneCh:
		// Close started after we registered: back out cleanly.
		oc.senders.Done()
		return nil, ErrSendOnClosedChannel
	case oc.ch <- args[0]:
		oc.senders.Done()
	}
	if err := ctx.Err(); err != nil {
		return nil, ErrVMAborted
	}
	return nil, nil
}

// Receives an obj from the channel, will block if channel is empty and the VM has not been aborted.
// Receives from a closed channel returns undefined value.
func (oc *objchan) recv(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 0 {
		return nil, ErrWrongNumArguments
	}
	obj, _, err := oc.recv2(ctx)
	return obj, err
}

// recv2 receives a value and additionally reports whether the channel was
// still open at the moment of the receive (Go's `v, ok := <-ch` semantics).
func (oc *objchan) recv2(ctx context.Context) (Object, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, ErrVMAborted
	}
	select {
	case <-ctx.Done():
		return nil, false, ErrVMAborted
	case obj, ok := <-oc.ch:
		if err := ctx.Err(); err != nil {
			return nil, false, ErrVMAborted
		}
		return obj, ok, nil
	}
}

// Closes the channel. Returns an error if the channel has already been closed.
func (oc *objchan) closeChan(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 0 {
		return nil, ErrWrongNumArguments
	}
	alreadyClosed := true
	oc.closed.Do(func() {
		alreadyClosed = false
		// Mark closed and wake blocked senders first. They then either
		// complete their send (and are waited for below) or return
		// ErrSendOnClosedChannel, so the close of ch is race-free.
		oc.mu.Lock()
		atomic.StoreInt64(&oc.done, 1)
		close(oc.doneCh)
		oc.mu.Unlock()
		oc.senders.Wait()
		close(oc.ch)
	})
	if alreadyClosed {
		return nil, ErrChannelAlreadyClosed
	}
	return nil, nil
}
