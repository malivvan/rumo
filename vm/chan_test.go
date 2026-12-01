package vm

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestLocalChanRoundTrip exercises the core Send/Recv/Recv2 surface used by
// the operator API (ch <- v / <-ch).
func TestLocalChanRoundTrip(t *testing.T) {
	c := NewLocalChan(2)
	ctx := context.Background()

	if err := c.Core().Send(ctx, &Int{Value: 7}); err != nil {
		t.Fatalf("send: %v", err)
	}
	got, err := c.Core().Recv(ctx)
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if i, ok := got.(*Int); !ok || i.Value != 7 {
		t.Fatalf("expected Int(7), got %#v", got)
	}

	if err := c.Core().Send(ctx, &Int{Value: 9}); err != nil {
		t.Fatalf("send: %v", err)
	}
	got, ok, err := c.Core().Recv2(ctx)
	if err != nil {
		t.Fatalf("recv2: %v", err)
	}
	if !ok {
		t.Fatalf("recv2 reported a closed channel for an open one")
	}
	if i, ok := got.(*Int); !ok || i.Value != 9 {
		t.Fatalf("expected Int(9), got %#v", got)
	}
}

// TestChanCloseBuiltin checks the close(ch) builtin that replaced the old
// ch.close() method.
func TestChanCloseBuiltin(t *testing.T) {
	ctx := context.Background()
	c := NewLocalChan(0)

	if _, err := builtinClose(ctx, c); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, _, err := c.Core().Recv2(ctx); err != nil {
		t.Fatalf("recv2 after close: %v", err)
	}

	if _, err := builtinClose(ctx, c); !errors.Is(err, ErrChannelAlreadyClosed) {
		t.Fatalf("second close = %v, want ErrChannelAlreadyClosed", err)
	}

	if _, err := builtinClose(ctx, &Int{Value: 1}); err == nil {
		t.Fatal("close(int) must fail")
	}
	if _, err := builtinClose(ctx); err == nil {
		t.Fatal("close() with no args must fail")
	}
}

// TestChanMethodsRemoved verifies that the old send/recv/close methods no
// longer resolve on a channel.
func TestChanMethodsRemoved(t *testing.T) {
	c := NewLocalChan(1)
	for _, name := range []string{"send", "recv", "close"} {
		if _, err := c.IndexGet(&String{Value: name}); !errors.Is(err, ErrNotIndexable) {
			t.Fatalf("IndexGet(%q) = %v, want ErrNotIndexable", name, err)
		}
	}
}

// TestLocalChanIdentity checks reference semantics: copying a chan yields the
// same chan and equality is identity-based.
func TestLocalChanIdentity(t *testing.T) {
	c := NewLocalChan(0)
	if c.Copy() != Object(c) {
		t.Fatalf("Copy must return the same chan")
	}
	other := NewLocalChan(0)
	if c.Equals(other) {
		t.Fatalf("distinct chans must not be equal")
	}
	if c.Equals(&Int{Value: 1}) {
		t.Fatalf("chan must not equal an int")
	}
}

// TestChanCloseUnblocksSender verifies that closing a channel unblocks a
// sender and reports ErrSendOnClosedChannel without panicking.
func TestChanCloseUnblocksSender(t *testing.T) {
	ctx := context.Background()
	c := NewLocalChan(0)
	errCh := make(chan error, 1)
	go func() {
		errCh <- c.Core().Send(ctx, &Int{Value: 1})
	}()

	if err := c.Core().Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, ErrSendOnClosedChannel) {
			t.Fatalf("blocked sender = %v, want ErrSendOnClosedChannel", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked sender did not unblock after close")
	}
}
