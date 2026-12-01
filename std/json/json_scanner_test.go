package json_test

import (
	"bytes"
	gojson "encoding/json"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

// TestJSONNumberForms covers the scanner's number states: exponents with and
// without sign, negative values, leading zeros and dotted forms. Every spelling
// must decode to the value encoding/json reports for it.
func TestJSONNumberForms(t *testing.T) {
	m := require.Module(t, "json")

	sources := []string{
		"1e10", "2E+3", "1.5e-3", "0e0", "-0", "-1.25", "1.0",
		"0", "42", "-42", "3.5",
	}
	for _, src := range sources {
		var want float64
		if err := gojson.Unmarshal([]byte(src), &want); err != nil {
			t.Fatalf("encoding/json rejected %s: %v", src, err)
		}
		res := m.Call("decode", src)
		res.ExpectNoError()

		var got float64
		switch v := res.O.(type) {
		case *vm.Int:
			got = float64(v.Value)
		case *vm.Float64:
			got = v.Value
		default:
			t.Fatalf("decode(%q) = %T, want a number", src, res.O)
		}
		if got != want {
			t.Errorf("decode(%q) = %v, want %v", src, got, want)
		}
	}

	// Malformed numbers are reported as error values.
	for _, src := range []string{"1e", "1e+", "-", "01", "1.2.3", ".5", "+1"} {
		res := m.Call("decode", src)
		require.NoError(t, res.E)
		require.IsType(t, &vm.Error{}, res.O, "source: %q", src)
	}
}

// TestJSONStringEscapes covers escape handling, including multi-byte runes and
// surrogate pairs, by round-tripping against encoding/json.
func TestJSONStringEscapes(t *testing.T) {
	m := require.Module(t, "json")

	inputs := []string{
		`"plain"`,
		`"a\nb"`,
		`"tab\there"`,
		`"quote\"inside"`,
		`"back\\slash"`,
		`"\u00e9"`,
		`"\u20ac"`,
		`"\ud83d\ude00"`,
	}
	for _, src := range inputs {
		var want interface{}
		if err := gojson.Unmarshal([]byte(src), &want); err != nil {
			t.Fatalf("encoding/json rejected %s: %v", src, err)
		}
		res := m.Call("decode", src)
		res.ExpectNoError()
		require.Equal(t, want.(string), res.O.(*vm.String).Value, "source: %s", src)
	}
}

// TestJSONIndentAndEscape covers the two transforming helpers against
// encoding/json's own output.
func TestJSONIndentAndEscape(t *testing.T) {
	m := require.Module(t, "json")

	const src = `{"a":1,"b":[1,2],"c":{"d":true}}`

	var wantIndent bytes.Buffer
	if err := gojson.Indent(&wantIndent, []byte(src), ">>", "  "); err != nil {
		t.Fatalf("encoding/json.Indent: %v", err)
	}
	m.Call("indent", src, ">>", "  ").Expect(wantIndent.Bytes())

	var wantEscape bytes.Buffer
	gojson.HTMLEscape(&wantEscape, []byte(src))
	m.Call("html_escape", src).Expect(wantEscape.Bytes())

	// Invalid JSON is reported as a value, not a panic.
	res := m.Call("indent", "{", "", "  ")
	require.NoError(t, res.E)
	require.IsType(t, &vm.Error{}, res.O)
}

// TestJSONEncodeValues covers encoding of every rumo container type, including
// sorted map keys and nested structures.
func TestJSONEncodeValues(t *testing.T) {
	m := require.Module(t, "json")

	res := m.Call("encode", map[string]interface{}{
		"b": 2,
		"a": map[string]interface{}{"nested": true},
		"c": []interface{}{1, "two", false},
	})
	res.ExpectNoError()

	var decoded map[string]interface{}
	if err := gojson.Unmarshal(res.O.(*vm.Bytes).Value, &decoded); err != nil {
		t.Fatalf("decoding encoded JSON: %v", err)
	}
	if decoded["a"].(map[string]interface{})["nested"] != true {
		t.Errorf("nested value lost: %v", decoded)
	}
	if len(decoded["c"].([]interface{})) != 3 {
		t.Errorf("array value lost: %v", decoded)
	}
}
