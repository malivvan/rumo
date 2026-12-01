package vm_test

import (
	"testing"
)

// TestArgsFreezeMelt covers the builtins that read VM state or toggle
// mutability: args(), freeze(), melt() and is_frozen().
func TestArgsFreezeMelt(t *testing.T) {
	expectRun(t, `out = [is_frozen([1, 2]), is_frozen(freeze([1, 2]))]`, nil,
		ARR{false, true})
	expectRun(t, `frozen := freeze({a: 1}); melt(frozen); out = is_frozen(frozen)`, nil,
		false)
	expectRun(t, `out = args()`, nil, ARR{})

	expectError(t, `args(1)`, nil, "wrong number of arguments")
	expectError(t, `freeze()`, nil, "wrong number of arguments")
	expectError(t, `freeze(1, 2)`, nil, "wrong number of arguments")
	expectError(t, `melt()`, nil, "wrong number of arguments")
	expectError(t, `is_frozen()`, nil, "wrong number of arguments")
}

// TestFormatDirectives covers the width, precision, flag and argument-number
// handling of the shared formatter.
func TestFormatDirectives(t *testing.T) {
	expectRun(t, `out = format("%5d|%-3d|%05d|%+d|%#x|%.2f|%[2]d/%[1]d|%x",
		42, 7, 42, 42, 255, 3.14159, 1, 2)`, nil,
		"   42|7  |00042|+42|0xff|3.14|7/42|7")
	expectRun(t, `out = format("% d|%6.2f|%v", 42, 2.5, [1, 2])`, nil,
		" 42|  2.50|[1, 2]")
	// Verbs that do not apply to the value are rendered inline instead of
	// aborting the run (the exact marker text is the formatter's, so only the
	// absence of an error is asserted here).
	expectRun(t, `out = len(format("%d", [1])) > 0`, nil, true)
}
