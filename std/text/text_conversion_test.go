package text_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

// TestTextConversions covers the string/number conversion helpers, including
// the parse failures that return an error value rather than a Go error.
func TestTextConversions(t *testing.T) {
	m := require.Module(t, "text")

	// parse_int(str, base, bits)
	m.Call("parse_int", "ff", 16, 64).Expect(255)
	m.Call("parse_int", "-101", 2, 64).Expect(-5)
	m.Call("parse_int", "42", 10, 32).Expect(42)
	require.IsType(t, &vm.Error{}, m.Call("parse_int", "zz", 16, 64).O)
	m.Call("parse_int", 1, 16, 64).ExpectError()
	m.Call("parse_int", "1", "x", 64).ExpectError()
	m.Call("parse_int", "1", 16, "x").ExpectError()
	m.Call("parse_int", "1", 16).ExpectError()

	// parse_float(str, bits)
	m.Call("parse_float", "1.5", 64).Expect(1.5)
	m.Call("parse_float", "2", 32).Expect(2.0)
	require.IsType(t, &vm.Error{}, m.Call("parse_float", "abc", 64).O)
	m.Call("parse_float", 1, 64).ExpectError()
	m.Call("parse_float", "1", "x").ExpectError()
	m.Call("parse_float", "1").ExpectError()

	// format_int(i, base) / format_float(f, fmt, prec, bits)
	m.Call("format_int", 255, 16).Expect("ff")
	m.Call("format_int", 10, 2).Expect("1010")
	m.Call("format_int", "x", 16).ExpectError()
	m.Call("format_int", 1, 99).ExpectError()
	m.Call("format_int", 1, "x").ExpectError()
	m.Call("format_int", 1).ExpectError()

	m.Call("format_float", 1.5, "f", 2, 64).Expect("1.50")
	m.Call("format_float", 1.5, "e", 1, 64).Expect("1.5e+00")
	m.Call("format_float", float32(0.5), "f", 1, 32).Expect("0.5")
	m.Call("format_float", "x", "f", 2, 64).ExpectError()
	m.Call("format_float", 1.5, 1, 2, 64).ExpectError()
	m.Call("format_float", 1.5, "q", 2, 64).ExpectError()
	m.Call("format_float", 1.5, "f", "x", 64).ExpectError()
	m.Call("format_float", 1.5, "f", 2, 16).ExpectError()
	m.Call("format_float", 1.5, "f", 2).ExpectError()

	// atoi / itoa / format_bool
	m.Call("atoi", "42").Expect(42)
	m.Call("itoa", 42).Expect("42")
	m.Call("format_bool", true).Expect("true")
	m.Call("format_bool", false).Expect("false")
	m.Call("format_bool", 1).ExpectError() // int is not bool
	m.Call("format_bool").ExpectError()
}

// TestTextStringHelpers covers the string manipulation helpers' happy paths
// and their argument validation.
func TestTextStringHelpersValidation(t *testing.T) {
	m := require.Module(t, "text")

	m.Call("repeat", "ab", 3).Expect("ababab")
	m.Call("repeat", "ab", 0).Expect("")
	m.Call("repeat", "ab", -1).ExpectError()
	m.Call("repeat", vm.UndefinedValue, 2).ExpectError()
	m.Call("repeat").ExpectError()

	m.Call("join", []interface{}{"a", "b"}, "-").Expect("a-b")
	m.Call("join", []interface{}{}, "-").Expect("")
	m.Call("join", "a", "-").ExpectError() // string is not an array
	m.Call("join", []interface{}{vm.UndefinedValue}, "-").ExpectError()

	m.Call("substr", "hello", 1, 3).Expect("el")
	m.Call("substr", "hello", 1).Expect("ello")
	m.Call("substr", "hello", 3, 1).ExpectError()
	m.Call("substr", "hello", -1, 2).Expect("he") // negative lower clamps to 0
	m.Call("substr", "hello", 1, 99).Expect("ello")
	m.Call("substr", vm.UndefinedValue, 0).ExpectError()

	m.Call("pad_left", "7", 3, "0").Expect("007")
	m.Call("pad_left", "7", 3).Expect("  7")
	m.Call("pad_left", "abcd", 2, "0").Expect("abcd")
	m.Call("pad_left", vm.UndefinedValue, 3, "0").ExpectError()
	m.Call("pad_left", "7", "x", "0").ExpectError()
	m.Call("pad_left", "7", 3, vm.UndefinedValue).ExpectError()

	m.Call("pad_right", "7", 3, "0").Expect("700")
	m.Call("pad_right", "7", 3).Expect("7  ")
	m.Call("pad_right", vm.UndefinedValue, 3, "0").ExpectError()

	m.Call("index_byte", "abc", 'b').Expect(1)
	m.Call("index_byte", "abc", 'z').Expect(-1)
	m.Call("index_byte", "abc", vm.UndefinedValue).ExpectError()
	m.Call("last_index_byte", "abcb", 'b').Expect(3)
	m.Call("last_index_byte", "abc", 'z').Expect(-1)
	m.Call("last_index_byte", vm.UndefinedValue, 'b').ExpectError()
}

// TestTextRegexpErrors covers regular-expression compilation failures for both
// the one-shot helpers and re_compile.
func TestTextRegexpErrors(t *testing.T) {
	m := require.Module(t, "text")

	for _, fn := range []string{"re_match", "re_find", "re_replace", "re_split", "re_compile"} {
		res := m.Call(fn, "([a-z", "text")
		if fn == "re_replace" {
			res = m.Call(fn, "([a-z", "text", "x")
		}
		if res.E != nil {
			continue // rejected outright, also acceptable
		}
		require.IsType(t, &vm.Error{}, res.O, "fn: %s", fn)
	}

	// Argument validation.
	m.Call("re_match").ExpectError()
	m.Call("re_match", vm.UndefinedValue, "a").ExpectError()
	m.Call("re_find", "a", vm.UndefinedValue).ExpectError()
	m.Call("re_replace", "a", "b").ExpectError()
	m.Call("re_split", "a", vm.UndefinedValue).ExpectError()
	m.Call("re_compile", vm.UndefinedValue).ExpectError()
	m.Call("re_compile", "a").ExpectNoError()
}
