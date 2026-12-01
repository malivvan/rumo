package vm_test

import "testing"

// TestCapBuiltin covers cap() for arrays, channels, strings and bytes.
func TestCapBuiltin(t *testing.T) {
	expectRun(t, `out = cap([1, 2, 3])`, nil, 3)
	expectRun(t, `ch := chan(5); out = cap(ch)`, nil, 5)
	expectRun(t, `out = cap(chan())`, nil, 0)
	expectRun(t, `out = cap("abc")`, nil, 3)
	expectRun(t, `out = cap(bytes("abc"))`, nil, 3)
	expectError(t, `cap(1)`, nil, "expected array/chan/string/bytes")
}

// TestCopyIsValueCopy pins that copy(x) copies the value (unlike Go's
// copy(dst, src)).
func TestCopyIsValueCopy(t *testing.T) {
	expectRun(t, `
a := [1, 2]
b := copy(a)
b[0] = 9
out = [a[0], b[0]]`, nil, ARR{1, 9})
}
