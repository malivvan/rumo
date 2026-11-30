package vm

import "testing"

func TestValueTypeConverter(t *testing.T) {
	for _, name := range []string{
		"int", "int8", "int16", "int64", "uint", "uint8", "uint16", "uint64",
		"byte", "bool", "float", "float32", "float64", "double", "char", "rune",
		"string", "bytes", "error", "array", "map",
	} {
		fn, ok := valueTypeConverter(name)
		if !ok || fn == nil {
			t.Fatalf("valueTypeConverter(%q) = %v, %v", name, fn, ok)
		}
	}
	if fn, ok := valueTypeConverter("nope"); ok || fn != nil {
		t.Fatalf("valueTypeConverter(nope) = %v, %v; want nil, false", fn, ok)
	}
}

func TestIsOfType(t *testing.T) {
	cases := []struct {
		typeName string
		v        Object
		want     bool
	}{
		{"", &Int{}, true},
		{"int", &Int{}, true},
		{"int", &String{}, false},
		{"int64", &Int{}, true},
		{"int8", &Int8{}, true},
		{"int8", &Int{}, false},
		{"int16", &Int16{}, true},
		{"uint", &Uint{}, true},
		{"uint8", &Uint8{}, true},
		{"uint16", &Uint16{}, true},
		{"uint64", &Uint64{}, true},
		{"byte", &Byte{}, true},
		{"byte", &Uint8{}, false},
		{"bool", TrueValue, true},
		{"bool", &Int{}, false},
		{"float", &Float64{}, true},
		{"float64", &Float64{}, true},
		{"double", &Float64{}, true},
		{"float32", &Float32{}, true},
		{"float32", &Float64{}, false},
		{"char", &Char{}, true},
		{"rune", &Char{}, true},
		{"string", &String{}, true},
		{"string", &Bytes{}, false},
		{"bytes", &Bytes{}, true},
		{"error", &Error{}, true},
		{"array", &Array{}, true},
		{"map", &Map{}, true},
		{"undefined", UndefinedValue, true},
		{"undefined", &Int{}, false},
		{"any", &Int{}, true},
		{"object", &String{}, true},
	}
	for _, tc := range cases {
		if got := isOfType(tc.typeName, tc.v); got != tc.want {
			t.Fatalf("isOfType(%q, %T) = %v, want %v", tc.typeName, tc.v, got, tc.want)
		}
	}

	// A struct instance matches the name of its declared type.
	ut := &UserType{Name: "point", Kind: UserTypeStruct}
	si := &StructInstance{Type: ut, Values: map[string]Object{}}
	if !isOfType("point", si) {
		t.Fatal("struct instance did not match its declared type name")
	}
	// Unknown names stay permissive at run time.
	if !isOfType("mystery", &Int{}) {
		t.Fatal("unknown type name should be permissive")
	}
}

func TestZeroForType(t *testing.T) {
	for _, name := range []string{
		"int", "int64", "int8", "int16", "uint", "uint8", "uint16", "uint64",
		"byte", "bool", "float", "float64", "double", "float32", "char", "rune",
		"string", "bytes", "array", "map",
	} {
		z := zeroForType(name)
		if z == nil {
			t.Fatalf("zeroForType(%q) = nil", name)
		}
		if !isOfType(name, z) {
			t.Fatalf("zeroForType(%q) returned %T, which is not of that type", name, z)
		}
		if name == "map" {
			if m, ok := z.(*Map); !ok || m.Value == nil {
				t.Fatalf("zero map is not initialised: %#v", z)
			}
		}
	}
	if got := zeroForType("nope"); got != UndefinedValue {
		t.Fatalf("zeroForType(nope) = %v, want undefined", got)
	}
}
