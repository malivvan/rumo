package vm

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
)

// Chan is the script-visible channel object. It exposes the same surface as
// the legacy `*Map{send,recv,close}` shape (so existing scripts work without
// changes) but is a dedicated reference type so `select` and future
// operations can recognise channels reliably.
//
// Every Chan is backed by a LocalChanCore, which wraps the objchan
// implementation from routine.go so all close-state and abort semantics
// keep working unchanged. Channels are single-process objects: they are
// backed by a Go channel and never travel across process/worker boundaries.
type Chan struct {
	ObjectImpl
	id   int64
	core ChanCore
}

// ChanCore is the abstract backing for a Chan. LocalChanCore is the only
// implementation; ctx is the caller's VM context - used to abort the call if
// the VM is being torn down.
type ChanCore interface {
	Send(ctx context.Context, val Object) error
	Recv(ctx context.Context) (Object, error)
	// Recv2 receives a value and reports whether it came from an open
	// channel (false means the channel is closed and empty).
	Recv2(ctx context.Context) (Object, bool, error)
	Close() error
	ID() int64
	// Cap reports the channel's buffer capacity.
	Cap() int
}

// nextChanID hands out unique chan ids within the running process.
var nextChanID atomic.Int64

func newChanID() int64 { return nextChanID.Add(1) }

// NewLocalChan creates a buffered chan backed by a local Go channel.
// Negative buffer sizes are clamped to zero; callers that need to report an
// error should validate the size first (see builtinChan).
func NewLocalChan(buf int) *Chan {
	if buf < 0 {
		buf = 0
	}
	id := newChanID()
	return &Chan{
		id: id,
		core: &LocalChanCore{
			id: id,
			oc: &objchan{ch: make(chan Object, buf), doneCh: make(chan struct{})},
		},
	}
}

// ID returns the chan's unique id.
func (c *Chan) ID() int64 { return c.id }

// Core returns the underlying core. Mostly useful for tests.
func (c *Chan) Core() ChanCore { return c.core }

// Cap returns the channel's buffer capacity (0 for an unbuffered channel).
func (c *Chan) Cap() int { return c.core.Cap() }

// TypeName returns "chan".
func (c *Chan) TypeName() string { return "chan" }

func (c *Chan) String() string { return "chan" }

func (c *Chan) IsFalsy() bool { return false }

// Copy returns the same chan; channels are reference-typed.
func (c *Chan) Copy() Object { return c }

// Equals returns true if the two chans share the same id.
func (c *Chan) Equals(other Object) bool {
	if oc, ok := other.(*Chan); ok {
		return c.id == oc.id
	}
	return false
}

// CanIterate returns true; a channel iterates received values until closed.
func (c *Chan) CanIterate() bool { return true }

// Iterate returns a channel iterator. The VM injects its context when it
// creates the iterator (OpIteratorInit) so a blocked receive is cancellable;
// host callers get an iterator without cancellation.
func (c *Chan) Iterate() Iterator {
	return &ChanIterator{core: c.core, cur: UndefinedValue}
}

// ChanIterator ranges over a channel: each Next receives a value and the loop
// ends when the channel is closed (or a receive fails). Key and Value both
// return the received value, so `for v := range ch` and `for v in ch` yield the
// value while a two-position range yields it in both slots.
type ChanIterator struct {
	ObjectImpl
	core ChanCore
	ctx  context.Context
	cur  Object
	err  error
}

// TypeName returns the name of the type.
func (i *ChanIterator) TypeName() string { return "chan-iterator" }

func (i *ChanIterator) String() string { return "<chan-iterator>" }

// IsFalsy returns true if the value of the type is falsy.
func (i *ChanIterator) IsFalsy() bool { return true }

// Equals returns true if the value of the type is equal to the value of
// another object.
func (i *ChanIterator) Equals(Object) bool { return false }

// Copy returns a copy of the type.
func (i *ChanIterator) Copy() Object {
	cp := *i
	return &cp
}

// Next receives the next value and reports whether one was available. A
// closed channel ends the iteration; a receive error is recorded for the VM.
func (i *ChanIterator) Next() bool {
	if i.err != nil {
		return false
	}
	ctx := i.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	val, ok, err := i.core.Recv2(ctx)
	if err != nil {
		i.err = err
		return false
	}
	if !ok {
		i.cur = UndefinedValue
		return false
	}
	if val == nil {
		val = UndefinedValue
	}
	i.cur = val
	return true
}

// Key returns the current value.
func (i *ChanIterator) Key() Object { return i.cur }

// Value returns the current value.
func (i *ChanIterator) Value() Object { return i.cur }

// Err returns a receive error recorded by Next, if any.
func (i *ChanIterator) Err() error { return i.err }

// builtinClose closes a channel. It replaces the former ch.close() method so
// that channels expose only the operator API (ch <- v, <-ch) plus this
// builtin. Closing an already-closed channel returns an error.
func builtinClose(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 1 {
		return nil, ErrWrongNumArguments
	}
	ch, ok := args[0].(*Chan)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name:     "first",
			Expected: "chan",
			Found:    args[0].TypeName(),
		}
	}
	if err := ch.core.Close(); err != nil {
		return nil, err
	}
	return UndefinedValue, nil
}

// LocalChanCore is the in-process backing for a Chan. It re-uses the
// pre-existing objchan struct so that all the existing close-state and abort
// semantics keep working unchanged.
type LocalChanCore struct {
	id int64
	oc *objchan
}

func (l *LocalChanCore) ID() int64 { return l.id }

func (l *LocalChanCore) Cap() int { return cap(l.oc.ch) }

func (l *LocalChanCore) Send(ctx context.Context, val Object) error {
	_, err := l.oc.send(ctx, val)
	return err
}

func (l *LocalChanCore) Recv(ctx context.Context) (Object, error) {
	return l.oc.recv(ctx)
}

func (l *LocalChanCore) Recv2(ctx context.Context) (Object, bool, error) {
	return l.oc.recv2(ctx)
}

func (l *LocalChanCore) Close() error {
	_, err := l.oc.closeChan(context.Background())
	return err
}

// builtinSelect is the runtime helper that implements Go-style `select`.
// It is invoked by code emitted from the compiler's compileSelectStmt and is
// not intended to be called directly from user scripts.
//
// Arguments:
//
//	args[0] - *Array of *Array case descriptors.  Each descriptor is a 3-tuple
//	          [op:Int, chan:*Chan, val:Object].  op == 0 means recv, op == 1
//	          means send (val is the value to send; ignored for recv).
//	args[1] - *Bool: true if the source select had a `default:` clause.
//
// Return value: *Array of length 3 - [chosenIdx:Int, recvValue:Object,
// recvOk:Bool].  chosenIdx is the position of the case that fired, or
// len(cases) when the default clause was selected.  recvValue / recvOk are
// only meaningful for receive cases; for sends and the default clause they
// are UndefinedValue / FalseValue.
//
// Only channels backed by LocalChanCore can participate in a select. All
// channels created by the `chan` builtin are local Go channels, so this
// always holds for script-created channels.
func builtinSelect(ctx context.Context, args ...Object) (Object, error) {
	if len(args) != 2 {
		return nil, ErrWrongNumArguments
	}
	casesArr, ok := args[0].(*Array)
	if !ok {
		return nil, ErrInvalidArgumentType{
			Name: "first", Expected: "array", Found: args[0].TypeName(),
		}
	}
	hasDefault := args[1] == TrueValue

	n := len(casesArr.Value)
	selCases := make([]reflect.SelectCase, 0, n+2)
	for _, c := range casesArr.Value {
		entry, ok := c.(*Array)
		if !ok || len(entry.Value) != 3 {
			return nil, ErrInvalidArgumentType{
				Name: "case", Expected: "array[3]", Found: c.TypeName(),
			}
		}
		opObj, ok := entry.Value[0].(*Int)
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name: "case op", Expected: "int", Found: entry.Value[0].TypeName(),
			}
		}
		chObj, ok := entry.Value[1].(*Chan)
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name: "case chan", Expected: "chan", Found: entry.Value[1].TypeName(),
			}
		}
		local, ok := chObj.core.(*LocalChanCore)
		if !ok {
			return nil, ErrInvalidArgumentType{
				Name:     "case chan",
				Expected: "local chan",
				Found:    chObj.TypeName(),
			}
		}
		if opObj.Value == 1 && atomic.LoadInt64(&local.oc.done) == 1 {
			return nil, ErrSendOnClosedChannel
		}
		sc := reflect.SelectCase{Chan: reflect.ValueOf(local.oc.ch)}
		switch opObj.Value {
		case 0: // recv
			sc.Dir = reflect.SelectRecv
		case 1: // send
			sc.Dir = reflect.SelectSend
			sc.Send = reflect.ValueOf(entry.Value[2])
		default:
			return nil, ErrInvalidArgumentType{
				Name: "case op", Expected: "0 (recv) or 1 (send)", Found: "other",
			}
		}
		selCases = append(selCases, sc)
	}

	// Append a context-cancellation arm so the select unblocks when the VM
	// is aborted.  The default arm comes last so that reflect.Select chooses
	// it only when none of the user's cases (and the cancellation arm) are
	// immediately ready.
	ctxIdx := len(selCases)
	selCases = append(selCases, reflect.SelectCase{
		Dir:  reflect.SelectRecv,
		Chan: reflect.ValueOf(ctx.Done()),
	})
	defaultIdx := -1
	if hasDefault {
		defaultIdx = len(selCases)
		selCases = append(selCases, reflect.SelectCase{Dir: reflect.SelectDefault})
	}

	if err := ctx.Err(); err != nil {
		return nil, ErrVMAborted
	}
	chosen, recvValue, recvOk, err := selectWithRecover(selCases)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ErrVMAborted
	}

	switch chosen {
	case ctxIdx:
		return nil, ErrVMAborted
	case defaultIdx:
		return &Array{Value: []Object{
			&Int{Value: int64(n)},
			UndefinedValue,
			FalseValue,
		}}, nil
	}

	// chosen ∈ [0, n)
	v := UndefinedValue
	if casesArr.Value[chosen].(*Array).Value[0].(*Int).Value == 0 {
		// recv: extract the value if the channel was open.
		if recvOk {
			if iv, ok := recvValue.Interface().(Object); ok && iv != nil {
				v = iv
			}
		}
	}
	okObj := FalseValue
	if recvOk {
		okObj = TrueValue
	}
	return &Array{Value: []Object{
		&Int{Value: int64(chosen)},
		v,
		okObj,
	}}, nil
}

// selectWithRecover runs reflect.Select and converts its panics (notably
// send-on-closed-channel races) into VM errors.
func selectWithRecover(cases []reflect.SelectCase) (chosen int, recvValue reflect.Value, recvOk bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			if strings.Contains(fmt.Sprint(r), "send on closed channel") {
				err = ErrSendOnClosedChannel
				return
			}
			err = fmt.Errorf("%w: select: %v", ErrInvalidBytecode, r)
		}
	}()
	chosen, recvValue, recvOk = reflect.Select(cases)
	return
}
