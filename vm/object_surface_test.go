package vm_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
)

// TestChanObjectMethods covers the exported channel object surface: identity,
// type name, truthiness, copy/equality semantics and iteration.
func TestChanObjectMethods(t *testing.T) {
	ch := vm.NewLocalChan(2)

	if ch.ID() == 0 {
		t.Error("chan ID is zero")
	}
	if got := ch.TypeName(); got != "chan" {
		t.Errorf("TypeName() = %q, want %q", got, "chan")
	}
	if got := ch.String(); got != "chan" {
		t.Errorf("String() = %q, want %q", got, "chan")
	}
	if ch.IsFalsy() {
		t.Error("channels must be truthy")
	}
	if got := ch.Cap(); got != 2 {
		t.Errorf("Cap() = %d, want 2", got)
	}
	if !ch.CanIterate() {
		t.Error("channels must be iterable")
	}
	if ch.Copy() != vm.Object(ch) {
		t.Error("Copy() must return the same channel")
	}
	if !ch.Equals(ch) {
		t.Error("a channel must equal itself")
	}
	if ch.Equals(vm.NewLocalChan(2)) {
		t.Error("distinct channels must not compare equal")
	}
	if ch.Equals(&vm.Int{Value: int64(ch.ID())}) {
		t.Error("a channel must not equal a non-channel")
	}
	if ch.Core().ID() != ch.ID() {
		t.Error("core ID differs from channel ID")
	}

	it := ch.Iterate()
	if got := it.TypeName(); got != "chan-iterator" {
		t.Errorf("iterator TypeName() = %q, want %q", got, "chan-iterator")
	}
	if !it.IsFalsy() {
		t.Error("channel iterators are falsy")
	}
	if it.Equals(it) {
		t.Error("iterators never compare equal")
	}
	if it.Copy() == nil {
		t.Error("iterator Copy() returned nil")
	}
	if str, ok := it.(*vm.ChanIterator); ok {
		if got := str.String(); got != "<chan-iterator>" {
			t.Errorf("iterator String() = %q, want %q", got, "<chan-iterator>")
		}
	}
}

// TestBytecodeEquals covers bytecode comparison, which the tests and the
// cache use to decide whether a compiled program is unchanged.
func TestBytecodeEquals(t *testing.T) {
	fileSet := parser.NewFileSet()
	newBytecode := func(op parser.Opcode, constants ...vm.Object) *vm.Bytecode {
		return &vm.Bytecode{
			FileSet: fileSet,
			MainFunction: &vm.CompiledFunction{
				Instructions: vm.MakeInstruction(op),
			},
			Constants: constants,
		}
	}

	a := newBytecode(parser.OpNull)
	b := newBytecode(parser.OpNull)
	if !a.Equals(b) {
		t.Error("identical bytecode must compare equal")
	}

	if a.Equals(newBytecode(parser.OpTrue)) {
		t.Error("bytecode with different instructions must not compare equal")
	}
	if a.Equals(newBytecode(parser.OpNull, &vm.String{Value: "x"})) {
		t.Error("bytecode with different constants must not compare equal")
	}
	if !(*vm.Bytecode)(nil).Equals(nil) {
		t.Error("two nil bytecodes must compare equal")
	}
	if a.Equals(nil) || (*vm.Bytecode)(nil).Equals(a) {
		t.Error("nil and non-nil bytecode must not compare equal")
	}
}

// TestObjectCodecSkip covers the codec's skip helper, which walks one encoded
// object without materialising it.
func TestObjectCodecSkip(t *testing.T) {
	codec := vm.ObjectCodec{}
	obj := &vm.String{Value: "hello"}
	buf := make([]byte, codec.Size(obj))
	if n := codec.Marshal(obj, buf); n != len(buf) {
		t.Fatalf("Marshal wrote %d bytes, want %d", n, len(buf))
	}

	n, err := codec.Skip(buf)
	if err != nil {
		t.Fatalf("Skip: %v", err)
	}
	if n != len(buf) {
		t.Errorf("Skip consumed %d bytes, want %d", n, len(buf))
	}

	// Skipping truncated input reports an error instead of panicking.
	if _, err := codec.Skip(buf[:len(buf)-1]); err == nil {
		t.Error("Skip on truncated input returned no error")
	}
}
