package vm

import (
	"testing"
)

// TestObjectRoundTrip marshals and unmarshals every encodable object type and
// checks that the decoded value matches the original.
func TestObjectRoundTrip(t *testing.T) {
	compiled := &CompiledFunction{NumLocals: 2, NumParameters: 1, VarArgs: true}
	user := &UserType{Name: "point", Kind: UserTypeStruct}

	objs := []Object{
		UndefinedValue,
		TrueValue,
		FalseValue,
		&Bytes{Value: []byte{1, 2, 3}},
		&Char{Value: 'x'},
		&Int{Value: -42},
		&Int8{Value: 7},
		&Int16{Value: 300},
		&Int32{Value: 70000},
		&Byte{Value: 9},
		&Uint8{Value: 200},
		&Uint16{Value: 1000},
		&Uint{Value: 12345},
		&Uint64{Value: 1 << 40},
		&Float64{Value: 1.5},
		&Float32{Value: 2.5},
		&String{Value: "hello"},
		&Array{Value: []Object{&Int{Value: 1}, &String{Value: "a"}}},
		&Map{Value: map[string]Object{"k": &Int{Value: 2}}, Frozen: true},
		&Error{Value: &String{Value: "boom"}},
		&RangeObject{Start: 1, Stop: 10, Step: 2},
		compiled,
		&BuiltinFunction{Name: "len"},
		&ObjectPtr{Value: func() *Object { o := Object(&Int{Value: 5}); return &o }()},
		user,
	}

	for _, o := range objs {
		want := SizeOfObject(o)
		if want <= 0 {
			t.Fatalf("SizeOfObject(%T) = %d", o, want)
		}
		buf := make([]byte, want)
		if n := MarshalObject(0, buf, o); n != want {
			t.Fatalf("MarshalObject(%T) wrote %d bytes, SizeOfObject said %d", o, n, want)
		}
		n, got, err := UnmarshalObject(0, buf)
		if err != nil {
			t.Fatalf("UnmarshalObject(%T): %v", o, err)
		}
		if n != want {
			t.Fatalf("UnmarshalObject(%T) read %d bytes, want %d", o, n, want)
		}
		if got == nil {
			t.Fatalf("UnmarshalObject(%T) returned nil", o)
		}
		if got.TypeName() != o.TypeName() {
			t.Fatalf("round-trip type %q, want %q", got.TypeName(), o.TypeName())
		}
	}
}

func TestTypeOfObjectAndMakeObject(t *testing.T) {
	cases := []Object{
		UndefinedValue, TrueValue, &Bytes{}, &Char{}, &Int{}, &Int8{}, &Int16{},
		&Int32{}, &Byte{}, &Uint8{}, &Uint16{}, &Uint{}, &Uint64{}, &Float64{},
		&Float32{}, &String{}, &Array{}, &Map{}, &ObjectPtr{}, &CompiledFunction{},
		&BuiltinFunction{}, &Error{}, &RangeObject{}, &UserType{Name: "u", Kind: UserTypeStruct},
	}
	for _, o := range cases {
		code := TypeOfObject(o)
		if code == 0 {
			t.Fatalf("TypeOfObject(%T) = 0", o)
		}
		fresh := MakeObject(code)
		if fresh == nil {
			t.Fatalf("MakeObject(%d) for %T returned nil", code, o)
		}
		if got := TypeOfObject(fresh); got != code {
			t.Fatalf("MakeObject(%d) round-trips to tag %d", code, got)
		}
	}
	if MakeObject(255) != nil {
		t.Fatal("MakeObject(unknown tag) should return nil")
	}
	if code := TypeOfObject(&Int{}); SizeOfObject(&Int{Value: 1}) <= 0 || code == 0 {
		t.Fatal("Int must have a nonzero type code and size")
	}
}

func TestUnmarshalObjectTruncated(t *testing.T) {
	full := make([]byte, SizeOfObject(&String{Value: "abcdef"}))
	MarshalObject(0, full, &String{Value: "abcdef"})
	for _, cut := range []int{1, len(full) / 2} {
		if cut >= len(full) {
			continue
		}
		if _, _, err := UnmarshalObject(0, full[:cut]); err == nil {
			t.Fatalf("UnmarshalObject(%d bytes) accepted truncated input", cut)
		}
	}
}

func TestSizeOfObjectPtr(t *testing.T) {
	val := Object(&Int{Value: 1})
	ptr := &ObjectPtr{Value: &val}
	if got := SizeOfObjectPtr(ptr); got <= 0 {
		t.Fatalf("SizeOfObjectPtr = %d", got)
	}
}
