package text_test

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"testing"

	text "github.com/malivvan/rumo/std/text"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

func TestTextRE(t *testing.T) {
	// re_match(pattern, text)
	for _, d := range []struct {
		pattern string
		text    string
	}{
		{"abc", ""},
		{"abc", "abc"},
		{"a", "abc"},
		{"b", "abc"},
		{"^a", "abc"},
		{"^b", "abc"},
	} {
		expected := regexp.MustCompile(d.pattern).MatchString(d.text)
		require.Module(t, "text").Call("re_match", d.pattern, d.text).Expect(expected, "pattern: %q, src: %q", d.pattern, d.text)
		require.Module(t, "text").Call("re_compile", d.pattern).Call("match", d.text).Expect(expected, "patter: %q, src: %q", d.pattern, d.text)
	}

	// re_find(pattern, text)
	for _, d := range []struct {
		pattern  string
		text     string
		expected interface{}
	}{
		{"a(b)", "", vm.UndefinedValue},
		{"a(b)", "ab", require.ARR{require.ARR{require.IMAP{"text": "ab", "begin": 0, "end": 2}, require.IMAP{"text": "b", "begin": 1, "end": 2}}}},
		{"a(bc)d", "abcdefgabcd", require.ARR{require.ARR{require.IMAP{"text": "abcd", "begin": 0, "end": 4}, require.IMAP{"text": "bc", "begin": 1, "end": 3}}}},
		{"(a)b(c)d", "abcdefgabcd", require.ARR{require.ARR{require.IMAP{"text": "abcd", "begin": 0, "end": 4}, require.IMAP{"text": "a", "begin": 0, "end": 1}, require.IMAP{"text": "c", "begin": 2, "end": 3}}}},
	} {
		require.Module(t, "text").Call("re_find", d.pattern, d.text).Expect(d.expected, "pattern: %q, text: %q", d.pattern, d.text)
		require.Module(t, "text").Call("re_compile", d.pattern).Call("find", d.text).Expect(d.expected, "pattern: %q, text: %q", d.pattern, d.text)
	}

	// re_find(pattern, text, count))
	for _, d := range []struct {
		pattern  string
		text     string
		count    int
		expected interface{}
	}{
		{"a(b)", "", -1, vm.UndefinedValue},
		{"a(b)", "ab", -1, require.ARR{require.ARR{require.IMAP{"text": "ab", "begin": 0, "end": 2}, require.IMAP{"text": "b", "begin": 1, "end": 2}}}},
		{"a(bc)d", "abcdefgabcd", -1, require.ARR{
			require.ARR{require.IMAP{"text": "abcd", "begin": 0, "end": 4}, require.IMAP{"text": "bc", "begin": 1, "end": 3}},
			require.ARR{require.IMAP{"text": "abcd", "begin": 7, "end": 11}, require.IMAP{"text": "bc", "begin": 8, "end": 10}},
		}},
		{"(a)b(c)d", "abcdefgabcd", -1, require.ARR{
			require.ARR{require.IMAP{"text": "abcd", "begin": 0, "end": 4}, require.IMAP{"text": "a", "begin": 0, "end": 1}, require.IMAP{"text": "c", "begin": 2, "end": 3}},
			require.ARR{require.IMAP{"text": "abcd", "begin": 7, "end": 11}, require.IMAP{"text": "a", "begin": 7, "end": 8}, require.IMAP{"text": "c", "begin": 9, "end": 10}},
		}},
		{"(a)b(c)d", "abcdefgabcd", 0, vm.UndefinedValue},
		{"(a)b(c)d", "abcdefgabcd", 1, require.ARR{require.ARR{require.IMAP{"text": "abcd", "begin": 0, "end": 4}, require.IMAP{"text": "a", "begin": 0, "end": 1}, require.IMAP{"text": "c", "begin": 2, "end": 3}}}},
	} {
		require.Module(t, "text").Call("re_find", d.pattern, d.text, d.count).Expect(d.expected, "pattern: %q, text: %q", d.pattern, d.text)
		require.Module(t, "text").Call("re_compile", d.pattern).Call("find", d.text, d.count).Expect(d.expected, "pattern: %q, text: %q", d.pattern, d.text)
	}

	// re_replace(pattern, text, repl)
	for _, d := range []struct {
		pattern string
		text    string
		repl    string
	}{
		{"a", "", "b"},
		{"a", "a", "b"},
		{"a", "acac", "b"},
		{"b", "acac", "x"},
		{"a", "acac", "123"},
		{"ac", "acac", "99"},
		{"ac$", "acac", "foo"},
		{"a(b)", "ababab", "$1"},
		{"a(b)(c)", "abcabcabc", "$2$1"},
		{"(a(b)c)", "abcabcabc", "$1$2"},
		{"(일(2)삼)", "일2삼12삼일23", "$1$2"},
		{"((일)(2)3)", "일23\n일이3\n일23", "$1$2$3"},
		{"(a(b)c)", "abc\nabc\nabc", "$1$2"},
	} {
		expected := regexp.MustCompile(d.pattern).ReplaceAllString(d.text, d.repl)
		require.Module(t, "text").Call("re_replace", d.pattern, d.text, d.repl).Expect(expected, "pattern: %q, text: %q, repl: %q", d.pattern, d.text, d.repl)
		require.Module(t, "text").Call("re_compile", d.pattern).Call("replace", d.text, d.repl).Expect(expected, "pattern: %q, text: %q, repl: %q", d.pattern, d.text, d.repl)
	}

	// re_split(pattern, text)
	for _, d := range []struct {
		pattern string
		text    string
	}{
		{"a", ""},
		{"a", "abcabc"},
		{"ab", "abcabc"},
		{"^a", "abcabc"},
	} {
		var expected []interface{}
		for _, ex := range regexp.MustCompile(d.pattern).Split(d.text, -1) {
			expected = append(expected, ex)
		}
		require.Module(t, "text").Call("re_split", d.pattern, d.text).Expect(expected, "pattern: %q, text: %q", d.pattern, d.text)
		require.Module(t, "text").Call("re_compile", d.pattern).Call("split", d.text).Expect(expected, "pattern: %q, text: %q", d.pattern, d.text)
	}

	// re_split(pattern, text, count))
	for _, d := range []struct {
		pattern string
		text    string
		count   int
	}{
		{"a", "", -1},
		{"a", "abcabc", -1},
		{"ab", "abcabc", -1},
		{"^a", "abcabc", -1},
		{"a", "abcabc", 0},
		{"a", "abcabc", 1},
		{"a", "abcabc", 2},
		{"a", "abcabc", 3},
		{"b", "abcabc", 1},
		{"b", "abcabc", 2},
		{"b", "abcabc", 3},
	} {
		var expected []interface{}
		for _, ex := range regexp.MustCompile(d.pattern).Split(d.text, d.count) {
			expected = append(expected, ex)
		}
		require.Module(t, "text").Call("re_split", d.pattern, d.text, d.count).Expect(expected, "pattern: %q, text: %q", d.pattern, d.text)
		require.Module(t, "text").Call("re_compile", d.pattern).Call("split", d.text, d.count).Expect(expected, "pattern: %q, text: %q", d.pattern, d.text)
	}
}

func TestText(t *testing.T) {
	require.Module(t, "text").Call("compare", "", "").Expect(0)
	require.Module(t, "text").Call("compare", "", "a").Expect(-1)
	require.Module(t, "text").Call("compare", "a", "").Expect(1)
	require.Module(t, "text").Call("compare", "a", "a").Expect(0)
	require.Module(t, "text").Call("compare", "a", "b").Expect(-1)
	require.Module(t, "text").Call("compare", "b", "a").Expect(1)
	require.Module(t, "text").Call("compare", "abcde", "abcde").Expect(0)
	require.Module(t, "text").Call("compare", "abcde", "abcdf").Expect(-1)
	require.Module(t, "text").Call("compare", "abcdf", "abcde").Expect(1)

	require.Module(t, "text").Call("contains", "", "").Expect(true)
	require.Module(t, "text").Call("contains", "", "a").Expect(false)
	require.Module(t, "text").Call("contains", "a", "").Expect(true)
	require.Module(t, "text").Call("contains", "a", "a").Expect(true)
	require.Module(t, "text").Call("contains", "abcde", "a").Expect(true)
	require.Module(t, "text").Call("contains", "abcde", "abcde").Expect(true)
	require.Module(t, "text").Call("contains", "abc", "abcde").Expect(false)
	require.Module(t, "text").Call("contains", "ab cd", "bc").Expect(false)

	require.Module(t, "text").Call("replace", "", "", "", -1).Expect("")
	require.Module(t, "text").Call("replace", "abcd", "a", "x", -1).Expect("xbcd")
	require.Module(t, "text").Call("replace", "aaaa", "a", "x", -1).Expect("xxxx")
	require.Module(t, "text").Call("replace", "aaaa", "a", "x", 0).Expect("aaaa")
	require.Module(t, "text").Call("replace", "aaaa", "a", "x", 2).Expect("xxaa")
	require.Module(t, "text").Call("replace", "abcd", "bc", "x", -1).Expect("axd")

	require.Module(t, "text").Call("format_bool", true).Expect("true")
	require.Module(t, "text").Call("format_bool", false).Expect("false")
	require.Module(t, "text").Call("format_float", -19.84, 'f', -1, 64).Expect("-19.84")
	require.Module(t, "text").Call("format_int", -1984, 10).Expect("-1984")
	require.Module(t, "text").Call("format_int", 1984, 8).Expect("3700")
	require.Module(t, "text").Call("parse_bool", "true").Expect(true)
	require.Module(t, "text").Call("parse_bool", "0").Expect(false)
	require.Module(t, "text").Call("parse_float", "-19.84", 64).Expect(-19.84)
	require.Module(t, "text").Call("parse_int", "-1984", 10, 64).Expect(-1984)
}

func TestReplaceLimit(t *testing.T) {
	curMaxStringLen := vm.DefaultConfig.MaxStringLen
	defer func() { vm.DefaultConfig.MaxStringLen = curMaxStringLen }()
	vm.DefaultConfig.MaxStringLen = 12

	require.Module(t, "text").Call("replace", "123456789012", "1", "x", -1).Expect("x234567890x2")
	require.Module(t, "text").Call("replace", "123456789012", "12", "x", -1).Expect("x34567890x")
	require.Module(t, "text").Call("replace", "123456789012", "1", "xy", -1).ExpectError()
	require.Module(t, "text").Call("replace", "123456789012", "0", "xy", -1).ExpectError()
	require.Module(t, "text").Call("replace", "123456789012", "012", "xyz", -1).Expect("123456789xyz")
	require.Module(t, "text").Call("replace", "123456789012", "012", "xyzz", -1).ExpectError()

	require.Module(t, "text").Call("re_replace", "1", "123456789012", "x").Expect("x234567890x2")
	require.Module(t, "text").Call("re_replace", "12", "123456789012", "x").Expect("x34567890x")
	require.Module(t, "text").Call("re_replace", "1", "123456789012", "xy").ExpectError()
	require.Module(t, "text").Call("re_replace", "1(2)", "123456789012", "x$1").Expect("x234567890x2")
	require.Module(t, "text").Call("re_replace", "(1)(2)", "123456789012", "$2$1").Expect("213456789021")
	require.Module(t, "text").Call("re_replace", "(1)(2)", "123456789012", "${2}${1}x").ExpectError()
}

func TestTextRepeat(t *testing.T) {
	curMaxStringLen := vm.DefaultConfig.MaxStringLen
	defer func() { vm.DefaultConfig.MaxStringLen = curMaxStringLen }()
	vm.DefaultConfig.MaxStringLen = 12

	require.Module(t, "text").Call("repeat", "1234", "3").Expect("123412341234")
	require.Module(t, "text").Call("repeat", "1234", "4").ExpectError()
	require.Module(t, "text").Call("repeat", "1", "12").Expect("111111111111")
	require.Module(t, "text").Call("repeat", "1", "13").ExpectError()
}

// TestRepeatMultiplicationOverflow confirms that text.repeat rejects repeat
// counts that would overflow signed integer multiplication and bypass the
// MaxStringLen guard.
//
// The pre-condition check used to be:
//
//	if len(s1)*i2 > vm.DefaultConfig.MaxStringLen { return error }
//
// Because both operands are signed ints, passing i2 = math.MinInt64 makes the
// product wrap to a large negative number, which is never > MaxStringLen.
// The check therefore silently passed and strings.Repeat then panicked with
// "strings: negative Repeat count".  A two-element string with a count that
// flips the sign bit (math.MaxInt64/2+1) has the same effect.
//
// The fix replaces the check with unsigned arithmetic so that negative and
// overflow-inducing counts are correctly rejected without any multiplication
// that could wrap.
func TestRepeatMultiplicationOverflow(t *testing.T) {
	// math.MinInt64 as the count wraps len("x")*i2 to a large negative
	// number, bypassing the > MaxStringLen check, then panics strings.Repeat.
	require.Module(t, "text").Call("repeat", "x", int64(math.MinInt64)).ExpectError()

	// A count of -1 should also be rejected (negative repeat is meaningless).
	require.Module(t, "text").Call("repeat", "x", int64(-1)).ExpectError()

	// Multi-byte string: len("xy")==2, count = math.MaxInt64/2+1.
	// In signed arithmetic: 2 * (math.MaxInt64/2+1) overflows to a negative
	// number and the guard is bypassed; strings.Repeat would then try to
	// allocate ~8 EiB.
	require.Module(t, "text").Call("repeat", "xy", int64(math.MaxInt64/2+1)).ExpectError()

	// Sanity-check: repeat with count 0 and count 1 must still work.
	require.Module(t, "text").Call("repeat", "x", int64(0)).Expect("")
	require.Module(t, "text").Call("repeat", "x", int64(1)).Expect("x")
}

func TestSubstr(t *testing.T) {
	require.Module(t, "text").Call("substr", "", 0, 0).Expect("")
	require.Module(t, "text").Call("substr", "abcdef", 0, 3).Expect("abc")
	require.Module(t, "text").Call("substr", "abcdef", 0, 6).Expect("abcdef")
	require.Module(t, "text").Call("substr", "abcdef", 0, 10).Expect("abcdef")
	require.Module(t, "text").Call("substr", "abcdef", -10, 10).Expect("abcdef")
	require.Module(t, "text").Call("substr", "abcdef", 0).Expect("abcdef")
	require.Module(t, "text").Call("substr", "abcdef", 3).Expect("def")

	require.Module(t, "text").Call("substr", "", 10, 0).ExpectError()
	require.Module(t, "text").Call("substr", "", "10", 0).ExpectError()
	require.Module(t, "text").Call("substr", "", 10, "0").ExpectError()
	require.Module(t, "text").Call("substr", "", "10", "0").ExpectError()

	require.Module(t, "text").Call("substr", 0, 0, 1).Expect("0")
	require.Module(t, "text").Call("substr", 123, 0, 1).Expect("1")
	require.Module(t, "text").Call("substr", 123.456, 4, 7).Expect("456")
}

func TestPadLeft(t *testing.T) {
	require.Module(t, "text").Call("pad_left", "ab", 7, 0).Expect("00000ab")
	require.Module(t, "text").Call("pad_right", "ab", 7, 0).Expect("ab00000")
	require.Module(t, "text").Call("pad_left", "ab", 7, "+-").Expect("-+-+-ab")
	require.Module(t, "text").Call("pad_right", "ab", 7, "+-").Expect("ab+-+-+")
}

// callText invokes a module function through its registered builtin.
func callText(t *testing.T, name string, args ...vm.Object) (vm.Object, error) {
	t.Helper()
	fn, ok := text.Module.Objects()[name].(*vm.BuiltinFunction)
	if !ok {
		t.Fatalf("%q is not a function", name)
	}
	return fn.Call(context.Background(), args...)
}

func strOf(t *testing.T, o vm.Object) string {
	t.Helper()
	s, ok := o.(*vm.String)
	if !ok {
		t.Fatalf("result %T is not a string", o)
	}
	return s.Value
}

func TestTextStringHelpers(t *testing.T) {
	s := func(v string) vm.Object { return &vm.String{Value: v} }
	i := func(v int64) vm.Object { return &vm.Int{Value: v} }

	stringCases := []struct {
		name string
		args []vm.Object
		want string
	}{
		{"to_lower", []vm.Object{s("AbC")}, "abc"},
		{"to_upper", []vm.Object{s("AbC")}, "ABC"},
		{"to_title", []vm.Object{s("abc")}, "ABC"},
		{"title", []vm.Object{s("hello world")}, "Hello World"},
		{"trim_space", []vm.Object{s("  x  ")}, "x"},
		{"trim", []vm.Object{s("xxaxx"), s("x")}, "a"},
		{"trim_left", []vm.Object{s("xxa"), s("x")}, "a"},
		{"trim_right", []vm.Object{s("axx"), s("x")}, "a"},
		{"trim_prefix", []vm.Object{s("pre-x"), s("pre-")}, "x"},
		{"trim_suffix", []vm.Object{s("x-suf"), s("-suf")}, "x"},
		{"repeat", []vm.Object{s("ab"), i(2)}, "abab"},
		{"replace", []vm.Object{s("aaa"), s("a"), s("b"), i(-1)}, "bbb"},
		{"substr", []vm.Object{s("hello"), i(1), i(3)}, "el"},
		{"quote", []vm.Object{s("a\nb")}, strconv.Quote("a\nb")},
		{"unquote", []vm.Object{s(`"a"`)}, "a"},
		{"itoa", []vm.Object{i(42)}, "42"},
		{"atoi", []vm.Object{s("42")}, "42"},
		{"format_int", []vm.Object{i(255), i(16)}, "ff"},
		{"format_bool", []vm.Object{vm.TrueValue}, "true"},
		{"format_float", []vm.Object{&vm.Float64{Value: 1.5}, &vm.Char{Value: 'f'}, i(1), i(64)}, "1.5"},
		{"parse_int", []vm.Object{s("ff"), i(16), i(64)}, "255"},
		{"parse_float", []vm.Object{s("1.5"), i(64)}, "1.5"},
		{"join", []vm.Object{&vm.Array{Value: []vm.Object{s("a"), s("b")}}, s("-")}, "a-b"},
	}
	for _, tc := range stringCases {
		got, err := callText(t, tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if s, ok := got.(*vm.String); ok {
			if s.Value != tc.want {
				t.Fatalf("%s = %q, want %q", tc.name, s.Value, tc.want)
			}
			continue
		}
		v, ok := vm.ToString(got)
		if !ok || v != tc.want {
			t.Fatalf("%s = %v, want %q", tc.name, got, tc.want)
		}
	}

	// Integer/boolean results.
	intCases := []struct {
		name string
		args []vm.Object
		want int64
	}{
		{"compare", []vm.Object{s("a"), s("b")}, -1},
		{"count", []vm.Object{s("banana"), s("a")}, 3},
		{"index", []vm.Object{s("abc"), s("b")}, 1},
		{"index_any", []vm.Object{s("abc"), s("cb")}, 1},
		{"last_index", []vm.Object{s("abcabc"), s("b")}, 4},
		{"last_index_any", []vm.Object{s("abcabc"), s("cb")}, 5},
		{"index_byte", []vm.Object{s("abc"), &vm.Byte{Value: 'b'}}, 1},
		{"last_index_byte", []vm.Object{s("abcabc"), &vm.Byte{Value: 'b'}}, 4},
		{"atoi", []vm.Object{s("7")}, 7},
		{"parse_int", []vm.Object{s("10"), i(10), i(64)}, 10},
	}
	for _, tc := range intCases {
		got, err := callText(t, tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		n, ok := got.(*vm.Int)
		if !ok || n.Value != tc.want {
			t.Fatalf("%s = %v, want %d", tc.name, got, tc.want)
		}
	}

	boolCases := []struct {
		name string
		args []vm.Object
		want vm.Object
	}{
		{"contains", []vm.Object{s("abc"), s("b")}, vm.TrueValue},
		{"contains_any", []vm.Object{s("abc"), s("xb")}, vm.TrueValue},
		{"equal_fold", []vm.Object{s("AbC"), s("abc")}, vm.TrueValue},
		{"has_prefix", []vm.Object{s("abc"), s("ab")}, vm.TrueValue},
		{"has_suffix", []vm.Object{s("abc"), s("bc")}, vm.TrueValue},
		{"has_prefix", []vm.Object{s("abc"), s("zz")}, vm.FalseValue},
		{"parse_bool", []vm.Object{s("true")}, vm.TrueValue},
	}
	for _, tc := range boolCases {
		got, err := callText(t, tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}

	// Slice results.
	sliceCases := []struct {
		name string
		args []vm.Object
		want []string
	}{
		{"fields", []vm.Object{s(" a  b ")}, []string{"a", "b"}},
		{"split", []vm.Object{s("a,b"), s(",")}, []string{"a", "b"}},
		{"split_n", []vm.Object{s("a,b,c"), s(","), i(2)}, []string{"a", "b,c"}},
		{"split_after", []vm.Object{s("a,b"), s(",")}, []string{"a,", "b"}},
		{"split_after_n", []vm.Object{s("a,b,c"), s(","), i(2)}, []string{"a,", "b,c"}},
	}
	for _, tc := range sliceCases {
		got, err := callText(t, tc.name, tc.args...)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		arr, ok := got.(*vm.Array)
		if !ok {
			t.Fatalf("%s = %T, want array", tc.name, got)
		}
		if len(arr.Value) != len(tc.want) {
			t.Fatalf("%s = %v, want %v", tc.name, arr.Value, tc.want)
		}
		for i, want := range tc.want {
			if v := strOf(t, arr.Value[i]); v != want {
				t.Fatalf("%s[%d] = %q, want %q", tc.name, i, v, want)
			}
		}
	}
}

func TestTextPadding(t *testing.T) {
	got, err := callText(t, "pad_left", &vm.String{Value: "x"}, &vm.Int{Value: 3}, &vm.String{Value: "."})
	if err != nil {
		t.Fatalf("pad_left: %v", err)
	}
	if v := strOf(t, got); v != "..x" {
		t.Fatalf("pad_left = %q", v)
	}
	got, err = callText(t, "pad_right", &vm.String{Value: "x"}, &vm.Int{Value: 3}, &vm.String{Value: "."})
	if err != nil {
		t.Fatalf("pad_right: %v", err)
	}
	if v := strOf(t, got); v != "x.." {
		t.Fatalf("pad_right = %q", v)
	}
}

func TestTextErrors(t *testing.T) {
	if _, err := callText(t, "to_lower"); err == nil {
		t.Fatal("to_lower(): expected an error")
	}
	if _, err := callText(t, "to_lower", vm.UndefinedValue); err == nil {
		t.Fatal("to_lower(undefined): expected an error")
	}
	// Conversions that can fail report the failure as an error value, not a
	// Go-level error (module.WrapError semantics).
	// Conversions that can fail report the failure either as a Go-level error
	// or as an error value, depending on how the wrapper converts it.
	for _, tc := range []struct {
		name string
		arg  vm.Object
	}{
		{"atoi", &vm.String{Value: "not-a-number"}},
		{"parse_bool", &vm.String{Value: "maybe"}},
		{"unquote", &vm.String{Value: `"unterminated`}},
	} {
		got, err := callText(t, tc.name, tc.arg)
		if err != nil {
			continue // reported as a Go error
		}
		if _, ok := got.(*vm.Error); !ok {
			t.Fatalf("%s(bad) = %T, want an error value or a Go error", tc.name, got)
		}
	}
}
