package vm_test

import (
	"bytes"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/require"
)

func verifyBytecode(t *testing.T, insts []byte, constants ...vm.Object) error {
	t.Helper()
	b := &vm.Bytecode{
		FileSet: parser.NewFileSet(),
		MainFunction: &vm.CompiledFunction{
			Instructions: insts,
		},
		Constants: constants,
	}
	return vm.VerifyBytecode(b, vm.VerifyOptions{GlobalsSize: 8, StackSize: 64})
}

func TestVerifyBytecodeRejectsInvalidOperands(t *testing.T) {
	cases := []struct {
		name string
		inst []byte
	}{
		{"constant", vm.MakeInstruction(parser.OpConstant, 0)},
		{"builtin", vm.MakeInstruction(parser.OpGetBuiltin, 255)},
		{"global", vm.MakeInstruction(parser.OpGetGlobal, 9)},
		{"local", vm.MakeInstruction(parser.OpGetLocal, 0)},
		{"jump", vm.MakeInstruction(parser.OpJump, 99)},
		{"pop-underflow", vm.MakeInstruction(parser.OpPop)},
		{"return-underflow", vm.MakeInstruction(parser.OpReturn, 1)},
		{"map-odd", vm.MakeInstruction(parser.OpMap, 3)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyBytecode(t, tc.inst)
			require.Error(t, err)
		})
	}
}

func TestVerifyBytecodeAcceptsSuspension(t *testing.T) {
	err := verifyBytecode(t, vm.MakeInstruction(parser.OpSuspend))
	require.NoError(t, err)
}

func TestBytecodeHeader(t *testing.T) {
	b := &vm.Bytecode{
		FileSet:      parser.NewFileSet(),
		MainFunction: &vm.CompiledFunction{Instructions: vm.MakeInstruction(parser.OpSuspend)},
	}
	data, err := b.Marshal()
	require.NoError(t, err)
	require.True(t, len(data) > 6)
	require.Equal(t, vm.BytecodeMagic, string(data[:4]))

	// Corrupt the magic.
	bad := append([]byte(nil), data...)
	copy(bad[:4], "NOPE")
	var out vm.Bytecode
	require.Error(t, out.Unmarshal(bad, nil))

	// Corrupt the version.
	badVersion := append([]byte(nil), data...)
	badVersion[4] = 0xFF
	badVersion[5] = 0xFF
	var out2 vm.Bytecode
	require.Error(t, out2.Unmarshal(badVersion, nil))
}

func TestMarshalDeterministicMapOrder(t *testing.T) {
	build := func(reverse bool) []byte {
		m := make(map[string]vm.Object)
		if reverse {
			m["b"] = &vm.Int{Value: 2}
			m["a"] = &vm.Int{Value: 1}
			m["c"] = &vm.Int{Value: 3}
		} else {
			m["a"] = &vm.Int{Value: 1}
			m["b"] = &vm.Int{Value: 2}
			m["c"] = &vm.Int{Value: 3}
		}
		b := &vm.Bytecode{
			FileSet:      parser.NewFileSet(),
			MainFunction: &vm.CompiledFunction{Instructions: vm.MakeInstruction(parser.OpSuspend)},
			Constants:    []vm.Object{&vm.Map{Value: m}},
		}
		data, err := b.Marshal()
		require.NoError(t, err)
		return data
	}
	first := build(false)
	for i := 0; i < 10; i++ {
		require.True(t, bytes.Equal(first, build(i%2 == 1)),
			"bytecode changed with map insertion order")
	}
}

func TestRemoveDuplicatesKeepsFrozenDistinct(t *testing.T) {
	vals := func() map[string]vm.Object {
		return map[string]vm.Object{"a": &vm.Int{Value: 1}}
	}
	b := &vm.Bytecode{
		FileSet:      parser.NewFileSet(),
		MainFunction: &vm.CompiledFunction{Instructions: vm.MakeInstruction(parser.OpSuspend)},
		Constants: []vm.Object{
			&vm.Map{Frozen: true, Value: vals()},
			&vm.Map{Frozen: false, Value: vals()},
		},
	}
	b.RemoveDuplicates()
	require.Equal(t, 2, len(b.Constants))
}

func TestMakeInstructionCheckedOverflow(t *testing.T) {
	_, err := vm.MakeInstructionChecked(parser.OpCall, 300, 0)
	require.Error(t, err)
	_, err = vm.MakeInstructionChecked(parser.OpConstant, 1<<20)
	require.Error(t, err)
	_, err = vm.MakeInstructionChecked(parser.OpCall, 1)
	require.Error(t, err)
}

func FuzzBytecodeUnmarshal(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("BYTC\x01\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var b vm.Bytecode
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Bytecode.Unmarshal panicked: %v", r)
				}
			}()
			_ = b.Unmarshal(data, nil)
		}()
	})
}
