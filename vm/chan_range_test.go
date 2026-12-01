package vm_test

import "testing"

// TestRangeOverChannel covers ranging over channels until they close.
func TestRangeOverChannel(t *testing.T) {
	// Buffered values are yielded in order, then the loop ends on close.
	expectRun(t, `
ch := chan(3)
ch <- 1
ch <- 2
close(ch)
out = []
for v := range ch {
	out = append(out, v)
}`, nil, ARR{1, 2})

	// A sent undefined is a value, not a close signal.
	expectRun(t, `
ch := chan(1)
ch <- undefined
close(ch)
n := 0
u := false
for v := range ch {
	n += 1
	u = is_undefined(v)
}
out = [n, u]`, nil, ARR{1, true})

	// for-in receives values too.
	expectRun(t, `
ch := chan(2)
ch <- 10
ch <- 20
close(ch)
out = []
for v in ch { out = append(out, v) }`, nil, ARR{10, 20})

	// A two-position range yields the value in both slots.
	expectRun(t, `
ch := chan(1)
ch <- 7
close(ch)
out = []
for k, v := range ch { out = append(out, [k, v]) }`, nil, ARR{ARR{7, 7}})

	// Discarding both variables still runs once per value.
	expectRun(t, `
ch := chan(2)
ch <- 1
ch <- 2
close(ch)
n := 0
for range ch { n++ }
out = n`, nil, 2)

	// An already-closed channel yields nothing.
	expectRun(t, `
ch := chan(0)
close(ch)
n := 0
for v := range ch { n++ }
out = n`, nil, 0)

	// Channels are iterable.
	expectRun(t, `out = is_iterable(chan())`, nil, true)
}

// TestRangeOverChannelCancel verifies a blocked channel-range receive is
// cancellable and still unwinds defers. Deferred channel sends cannot be used
// here because the routine's context is already cancelled during unwinding, so
// the host record builtin observes the defer.
func TestRangeOverChannelCancel(t *testing.T) {
	_, recordFn, read := makeDeferTestBuiltins()
	expectRun(t, `
start := chan()
work := chan()
r := go func() {
	defer record("deferred")
	start <- true
	for v := range work {
	}
}()
<-start
r.stop()
r.wait()
out = "ok"
`, Opts().Skip2ndPass().Symbol("record", recordFn), "ok")

	if got := read(); len(got) != 1 || got[0] != "deferred" {
		t.Fatalf("expected [deferred], got %v", got)
	}
}
