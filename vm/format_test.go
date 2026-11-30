package vm_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
)

// TestFormatWidthDoS verifies that width and precision specifiers in format
// strings are bounded and cannot be used to trigger large memory allocations.
// Prior to the fix, a format string such as "%999999d" would immediately
// allocate ~1 MB of padding for a single integer without raising any error,
// ignoring both MaxAllocs and MaxStringLen limits on the running VM.  An
// untrusted script could therefore exhaust process memory with a trivially
// short format string.
func TestFormatWidthDoS(t *testing.T) {
	// Width specifier far exceeding MaxFormatWidth must return an error.
	_, err := vm.Format("%999999d", &vm.Int{Value: 1})
	if err == nil {
		t.Error("expected error for width 999999 exceeding MaxFormatWidth, got nil")
	}

	// Precision specifier is subject to the same limit.
	_, err = vm.Format("%.999999f", &vm.Float64{Value: 1.0})
	if err == nil {
		t.Error("expected error for precision 999999 exceeding MaxFormatWidth, got nil")
	}

	// Star-width taken from an argument is also bounded.
	_, err = vm.Format("%*d", &vm.Int{Value: 999999}, &vm.Int{Value: 1})
	if err == nil {
		t.Error("expected error for star-width 999999 exceeding MaxFormatWidth, got nil")
	}
}

// TestFormatWidthNormal verifies that small, legitimate width/precision
// specifiers continue to work correctly after the DoS fix.
func TestFormatWidthNormal(t *testing.T) {
	// Right-pad with width
	s, err := vm.Format("%10d", &vm.Int{Value: 42})
	if err != nil {
		t.Fatalf("unexpected error for %%10d: %v", err)
	}
	if !strings.HasSuffix(s, "42") || len(s) != 10 {
		t.Errorf("%%10d: got %q, want 10-char string ending in '42'", s)
	}

	// Precision on float
	s, err = vm.Format("%.4f", &vm.Float64{Value: 3.14159})
	if err != nil {
		t.Fatalf("unexpected error for %%.4f: %v", err)
	}
	if s != "3.1416" {
		t.Errorf("%%.4f: got %q, want \"3.1416\"", s)
	}

	// Exactly at the default MaxFormatWidth limit should be allowed.
	maxW := vm.DefaultConfig.MaxFormatWidth
	if maxW > 0 {
		fmtStr := "%" + strings.Repeat("", 0) + formatWidthString(maxW) + "d"
		_, err = vm.Format(fmtStr, &vm.Int{Value: 1})
		if err != nil {
			t.Errorf("format with width == MaxFormatWidth (%d) should succeed, got: %v", maxW, err)
		}
	}

	// One over the default limit must fail.
	if maxW > 0 {
		fmtStr := "%" + formatWidthString(maxW+1) + "d"
		_, err = vm.Format(fmtStr, &vm.Int{Value: 1})
		if err == nil {
			t.Errorf("format with width == MaxFormatWidth+1 (%d) should fail", maxW+1)
		}
	}
}

// TestFormatWithConfigMaxFormatWidth verifies that FormatWithConfig respects
// a custom per-call MaxFormatWidth limit independent of DefaultConfig.
func TestFormatWithConfigMaxFormatWidth(t *testing.T) {
	cfg := &vm.Config{
		MaxStringLen:   vm.DefaultConfig.MaxStringLen,
		MaxFormatWidth: 5,
	}

	// Width 6 should exceed the custom limit of 5 and return an error.
	_, err := vm.FormatWithConfig("%6d", cfg, &vm.Int{Value: 1})
	if err == nil {
		t.Error("expected error for width 6 with MaxFormatWidth=5, got nil")
	}

	// Width 5 is right at the limit and should succeed.
	s, err := vm.FormatWithConfig("%5d", cfg, &vm.Int{Value: 1})
	if err != nil {
		t.Fatalf("unexpected error for width 5 with MaxFormatWidth=5: %v", err)
	}
	if len(s) != 5 {
		t.Errorf("expected string of length 5, got %q (len %d)", s, len(s))
	}
}

// formatWidthString converts an integer to its decimal string representation
// without importing strconv (to keep the test self-contained).
func formatWidthString(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 10)
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}

// TestFormatMatchesGoFmt checks the formatter against Go's own fmt for the
// values whose rumo type maps directly onto a Go value. Cases that rumo
// customises (%v for its object types) are asserted separately below.
func TestFormatMatchesGoFmt(t *testing.T) {
	type testCase struct {
		spec string
		obj  vm.Object
		val  interface{}
	}
	cases := []testCase{
		// integers
		{"%d", &vm.Int{Value: 42}, int64(42)},
		{"%5d", &vm.Int{Value: 42}, int64(42)},
		{"%-5d|", &vm.Int{Value: 42}, int64(42)},
		{"%05d", &vm.Int{Value: 42}, int64(42)},
		{"%+d", &vm.Int{Value: 42}, int64(42)},
		{"% d", &vm.Int{Value: 42}, int64(42)},
		{"%8.3d", &vm.Int{Value: 42}, int64(42)},
		{"%x", &vm.Int{Value: 255}, int64(255)},
		{"%#x", &vm.Int{Value: 255}, int64(255)},
		{"%X", &vm.Int{Value: 255}, int64(255)},
		{"%o", &vm.Int{Value: 8}, int64(8)},
		{"%#o", &vm.Int{Value: 8}, int64(8)},
		{"%O", &vm.Int{Value: 8}, int64(8)},
		{"%b", &vm.Int{Value: 5}, int64(5)},
		{"%#b", &vm.Int{Value: 5}, int64(5)},
		{"%c", &vm.Int{Value: 97}, int64(97)},
		{"%q", &vm.Int{Value: 97}, int64(97)},
		{"%U", &vm.Int{Value: 65}, int64(65)},
		{"%#U", &vm.Int{Value: 65}, int64(65)},
		{"%d", &vm.Int{Value: -7}, int64(-7)},
		{"%x", &vm.Int{Value: -255}, int64(-255)},
		{"%d", &vm.Int8{Value: -3}, int64(-3)},
		{"%d", &vm.Int16{Value: 300}, int64(300)},
		{"%d", &vm.Uint{Value: 7}, uint32(7)},
		{"%d", &vm.Uint8{Value: 200}, uint8(200)},
		{"%d", &vm.Uint16{Value: 1000}, uint16(1000)},
		{"%d", &vm.Uint64{Value: 99}, uint64(99)},
		{"%x", &vm.Uint64{Value: 99}, uint64(99)},
		// floats
		{"%f", &vm.Float64{Value: 1.5}, float64(1.5)},
		{"%.2f", &vm.Float64{Value: 1.567}, float64(1.567)},
		{"%8.2f", &vm.Float64{Value: 1.5}, float64(1.5)},
		{"%-8.2f|", &vm.Float64{Value: 1.5}, float64(1.5)},
		{"%e", &vm.Float64{Value: 1234.5}, float64(1234.5)},
		{"%E", &vm.Float64{Value: 1234.5}, float64(1234.5)},
		{"%g", &vm.Float64{Value: 1234.5}, float64(1234.5)},
		{"%G", &vm.Float64{Value: 1234.5}, float64(1234.5)},
		{"%F", &vm.Float64{Value: 2.0}, float64(2.0)},
		{"%x", &vm.Float64{Value: 1.5}, float64(1.5)},
		{"%+.2f", &vm.Float64{Value: 1.5}, float64(1.5)},
		// float32 goes through the same path
		{"%f", &vm.Float32{Value: 1.5}, float64(float32(1.5))},
		// strings
		{"%s", &vm.String{Value: "hi"}, "hi"},
		{"%8s|", &vm.String{Value: "hi"}, "hi"},
		{"%-8s|", &vm.String{Value: "hi"}, "hi"},
		{"%.1s", &vm.String{Value: "hi"}, "hi"},
		{"%q", &vm.String{Value: "hi"}, "hi"},
		{"%+q", &vm.String{Value: "hi"}, "hi"},
		{"%#q", &vm.String{Value: "hi"}, "hi"},
		{"%x", &vm.String{Value: "hi"}, "hi"},
		{"%X", &vm.String{Value: "hi"}, "hi"},
		// bytes
		{"%s", &vm.Bytes{Value: []byte("hi")}, []byte("hi")},
		{"%q", &vm.Bytes{Value: []byte("hi")}, []byte("hi")},
		{"%x", &vm.Bytes{Value: []byte{0xab, 0xcd}}, []byte{0xab, 0xcd}},
		{"% X", &vm.Bytes{Value: []byte{0xab, 0xcd}}, []byte{0xab, 0xcd}},
		{"%.1s", &vm.Bytes{Value: []byte("hi")}, []byte("hi")},
		// bools
		{"%t", vm.TrueValue, true},
		{"%t", vm.FalseValue, false},
		// chars behave as their code point for integer verbs
		{"%d", &vm.Char{Value: 'A'}, rune('A')},
		{"%c", &vm.Char{Value: 'A'}, rune('A')},
		{"%q", &vm.Char{Value: 'A'}, rune('A')},
		{"%U", &vm.Char{Value: 'A'}, rune('A')},
	}

	for _, tc := range cases {
		got, err := vm.Format(tc.spec, tc.obj)
		if err != nil {
			t.Fatalf("Format(%q, %v): %v", tc.spec, tc.obj, err)
		}
		want := fmt.Sprintf(tc.spec, tc.val)
		if got != want {
			t.Fatalf("Format(%q, %v) = %q, want %q", tc.spec, tc.obj, got, want)
		}
	}
}

func TestFormatObjectTypes(t *testing.T) {
	arr := &vm.Array{Value: []vm.Object{&vm.Int{Value: 1}, &vm.String{Value: "a"}}}
	m := &vm.Map{Value: map[string]vm.Object{"k": &vm.Int{Value: 2}}}
	errVal := &vm.Error{Value: &vm.String{Value: "boom"}}

	cases := []struct {
		spec string
		obj  vm.Object
		want string
	}{
		{"%v", arr, "[1, \"a\"]"},
		{"%v", m, "{k: 2}"},
		{"%s", errVal, `error: "boom"`},
		{"%v", vm.UndefinedValue, "<undefined>"},
		{"%T", arr, "array"},
		{"%T", &vm.Int{Value: 1}, "int"},
		{"%v", &vm.String{Value: "x"}, `"x"`},
		{"%v", &vm.Char{Value: 'A'}, "A"},
		{"%v", &vm.Bytes{Value: []byte("ab")}, "ab"},
		{"%v", vm.TrueValue, "true"},
	}
	for _, tc := range cases {
		got, err := vm.Format(tc.spec, tc.obj)
		if err != nil {
			t.Fatalf("Format(%q): %v", tc.spec, err)
		}
		if got != tc.want {
			t.Fatalf("Format(%q, %v) = %q, want %q", tc.spec, tc.obj, got, tc.want)
		}
	}
}

func TestFormatErrorsAndEdgeCases(t *testing.T) {
	// An unknown verb is rendered as the fmt-style badVerb marker.
	got, err := vm.Format("%z", &vm.Int{Value: 1})
	if err != nil {
		t.Fatalf("bad verb: %v", err)
	}
	if !strings.HasPrefix(got, "%!z(") || !strings.HasSuffix(got, ")") {
		t.Fatalf("bad verb rendered as %q", got)
	}

	// A missing argument is reported, not panicked on.
	got, err = vm.Format("%d")
	if err != nil {
		t.Fatalf("missing arg: %v", err)
	}
	if !strings.Contains(got, "%!d(") {
		t.Fatalf("missing arg rendered as %q", got)
	}

	// Excess arguments are flagged.
	got, err = vm.Format("%d", &vm.Int{Value: 1}, &vm.Int{Value: 2})
	if err != nil {
		t.Fatalf("excess arg: %v", err)
	}
	if !strings.Contains(got, "EXTRA") {
		t.Fatalf("excess arg rendered as %q", got)
	}

	// A literal percent survives.
	if got, err := vm.Format("100%%"); err != nil || got != "100%" {
		t.Fatalf("literal percent = %q, %v", got, err)
	}

	// No verbs at all.
	if got, err := vm.Format("plain"); err != nil || got != "plain" {
		t.Fatalf("plain format = %q, %v", got, err)
	}
}
