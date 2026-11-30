package vm_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
)

func BenchmarkMakeInstruction(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = vm.MakeInstruction(parser.OpConstant, 42)
	}
}

func BenchmarkObjectMarshal(b *testing.B) {
	obj := &vm.Array{Value: []vm.Object{
		&vm.Int{Value: 1}, &vm.String{Value: "two"}, &vm.Bool{},
	}}
	size := vm.SizeOfObject(obj)
	buf := make([]byte, size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if n := vm.MarshalObject(0, buf, obj); n != size {
			b.Fatalf("wrote %d, want %d", n, size)
		}
	}
}

func BenchmarkCountAllocs(b *testing.B) {
	obj := &vm.Array{Value: []vm.Object{
		&vm.Int{Value: 1}, &vm.String{Value: "two"}, &vm.Int{Value: 3},
	}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = vm.CountAllocs(obj)
	}
}
