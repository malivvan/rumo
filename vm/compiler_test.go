package vm_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/parser"
	"github.com/malivvan/rumo/vm/require"
)

func TestCompiler_Compile(t *testing.T) {
	expectCompile(t, `1 + 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1; 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 - 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 12),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 * 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 13),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `2 / 1`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 14),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(2),
				intObject(1))))

	expectCompile(t, `true`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpTrue),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `false`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpFalse),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `1 > 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 39),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 < 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 38),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 >= 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 44),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 <= 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 43),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 == 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpEqual),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `1 != 2`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpNotEqual),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `true == false`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpTrue),
				vm.MakeInstruction(parser.OpFalse),
				vm.MakeInstruction(parser.OpEqual),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `true != false`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpTrue),
				vm.MakeInstruction(parser.OpFalse),
				vm.MakeInstruction(parser.OpNotEqual),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `-1`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpMinus),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1))))

	expectCompile(t, `!true`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpTrue),
				vm.MakeInstruction(parser.OpLNot),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `if true { 10 }; 3333`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpTrue),         // 0000
				vm.MakeInstruction(parser.OpJumpFalsy, 8), // 0001
				vm.MakeInstruction(parser.OpConstant, 0),  // 0004
				vm.MakeInstruction(parser.OpPop),          // 0007
				vm.MakeInstruction(parser.OpConstant, 1),  // 0008
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)), // 0011
			objectsArray(
				intObject(10),
				intObject(3333))))

	expectCompile(t, `if (true) { 10 } else { 20 }; 3333;`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpTrue),          // 0000
				vm.MakeInstruction(parser.OpJumpFalsy, 11), // 0001
				vm.MakeInstruction(parser.OpConstant, 0),   // 0004
				vm.MakeInstruction(parser.OpPop),           // 0007
				vm.MakeInstruction(parser.OpJump, 15),      // 0008
				vm.MakeInstruction(parser.OpConstant, 1),   // 0011
				vm.MakeInstruction(parser.OpPop),           // 0014
				vm.MakeInstruction(parser.OpConstant, 2),   // 0015
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)), // 0018
			objectsArray(
				intObject(10),
				intObject(20),
				intObject(3333))))

	expectCompile(t, `"kami"`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				stringObject("kami"))))

	expectCompile(t, `"ka" + "mi"`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				stringObject("ka"),
				stringObject("mi"))))

	expectCompile(t, `a := 1; b := 2; a += b`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSetGlobal, 1),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `a := 1; b := 2; a /= b`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSetGlobal, 1),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 14),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2))))

	expectCompile(t, `[]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpArray, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `[1, 2, 3]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3))))

	expectCompile(t, `[1 + 2, 3 - 4, 5 * 6]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpBinaryOp, 12),
				vm.MakeInstruction(parser.OpConstant, 4),
				vm.MakeInstruction(parser.OpConstant, 5),
				vm.MakeInstruction(parser.OpBinaryOp, 13),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3),
				intObject(4),
				intObject(5),
				intObject(6))))

	expectCompile(t, `{}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpMap, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `{a: 2, b: 4, c: 6}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpConstant, 4),
				vm.MakeInstruction(parser.OpConstant, 5),
				vm.MakeInstruction(parser.OpMap, 6),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				stringObject("a"),
				intObject(2),
				stringObject("b"),
				intObject(4),
				stringObject("c"),
				intObject(6))))

	expectCompile(t, `{a: 2 + 3, b: 5 * 6}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpConstant, 4),
				vm.MakeInstruction(parser.OpConstant, 5),
				vm.MakeInstruction(parser.OpBinaryOp, 13),
				vm.MakeInstruction(parser.OpMap, 4),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				stringObject("a"),
				intObject(2),
				intObject(3),
				stringObject("b"),
				intObject(5),
				intObject(6))))

	expectCompile(t, `[1, 2, 3][1 + 1]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpIndex),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3))))

	expectCompile(t, `{a: 2}[2 - 1]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpMap, 2),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpBinaryOp, 12),
				vm.MakeInstruction(parser.OpIndex),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				stringObject("a"),
				intObject(2),
				intObject(1))))

	expectCompile(t, `[1, 2, 3][:]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpNull),
				vm.MakeInstruction(parser.OpNull),
				vm.MakeInstruction(parser.OpSliceIndex),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3))))

	expectCompile(t, `[1, 2, 3][0 : 2]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSliceIndex),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3),
				intObject(0))))

	expectCompile(t, `[1, 2, 3][:2]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpNull),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSliceIndex),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3))))

	expectCompile(t, `[1, 2, 3][0:]`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 3),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpNull),
				vm.MakeInstruction(parser.OpSliceIndex),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3),
				intObject(0))))

	expectCompile(t, `f1 := func(a) { return a }; f1([1, 2]...);`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpArray, 2),
				vm.MakeInstruction(parser.OpCall, 1, 1),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpReturn, 1)),
				intObject(1),
				intObject(2))))

	expectCompile(t, `func() { return 5 + 10 }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(5),
				intObject(10),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `func() { 5 + 10 }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(5),
				intObject(10),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `func() { 1; 2 }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `func() { 1; return 2 }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `func() { if(true) { return 1 } else { return 2 } }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpTrue),         // 0000
					vm.MakeInstruction(parser.OpJumpFalsy, 9), // 0001
					vm.MakeInstruction(parser.OpConstant, 0),  // 0004
					vm.MakeInstruction(parser.OpReturn, 1),    // 0007
					vm.MakeInstruction(parser.OpConstant, 1),  // 0009
					vm.MakeInstruction(parser.OpReturn, 1))))) // 0012

	expectCompile(t, `func() { 1; if(true) { 2 } else { 3 }; 4 }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 4),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(1),
				intObject(2),
				intObject(3),
				intObject(4),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),   // 0000
					vm.MakeInstruction(parser.OpPop),           // 0003
					vm.MakeInstruction(parser.OpTrue),          // 0004
					vm.MakeInstruction(parser.OpJumpFalsy, 15), // 0005
					vm.MakeInstruction(parser.OpConstant, 1),   // 0008
					vm.MakeInstruction(parser.OpPop),           // 0011
					vm.MakeInstruction(parser.OpJump, 19),      // 0012
					vm.MakeInstruction(parser.OpConstant, 2),   // 0015
					vm.MakeInstruction(parser.OpPop),           // 0018
					vm.MakeInstruction(parser.OpConstant, 3),   // 0019
					vm.MakeInstruction(parser.OpPop),           // 0022
					vm.MakeInstruction(parser.OpReturn, 0)))))  // 0023

	expectCompile(t, `func() { }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `func() { 24 }()`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpCall, 0, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(24),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `func() { return 24 }()`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpCall, 0, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(24),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `noArg := func() { 24 }; noArg();`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpCall, 0, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(24),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `noArg := func() { return 24 }; noArg();`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpCall, 0, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(24),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `n := 55; func() { n };`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(55),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpGetGlobal, 0),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `func() { n := 55; return n }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(55),
				compiledFunction(1, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `func() { a := 55; b := 77; return a + b }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(55),
				intObject(77),
				compiledFunction(2, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpDefineLocal, 1),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpGetLocal, 1),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `f1 := func(a) { return a }; f1(24);`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpCall, 1, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpReturn, 1)),
				intObject(24))))

	expectCompile(t, `varTest := func(...a) { return a }; varTest(1,2,3);`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpCall, 3, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpReturn, 1)),
				intObject(1), intObject(2), intObject(3))))

	expectCompile(t, `f1 := func(a, b, c) { a; b; return c; }; f1(24, 25, 26);`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpCall, 3, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(3, 3,
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpGetLocal, 1),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpGetLocal, 2),
					vm.MakeInstruction(parser.OpReturn, 1)),
				intObject(24),
				intObject(25),
				intObject(26))))

	expectCompile(t, `func() { n := 55; n = 23; return n }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(55),
				intObject(23),
				compiledFunction(1, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpSetLocal, 0),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpReturn, 1)))))
	expectCompile(t, `len([]);`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpGetBuiltin, 0),
				vm.MakeInstruction(parser.OpArray, 0),
				vm.MakeInstruction(parser.OpCall, 1, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `func() { return len([]) }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpGetBuiltin, 0),
					vm.MakeInstruction(parser.OpArray, 0),
					vm.MakeInstruction(parser.OpCall, 1, 0),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `func(a) { func(b) { return a + b } }`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetFree, 0),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpReturn, 1)),
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetLocalPtr, 0),
					vm.MakeInstruction(parser.OpClosure, 0, 1),
					vm.MakeInstruction(parser.OpPop),
					vm.MakeInstruction(parser.OpReturn, 0)))))

	expectCompile(t, `
func(a) {
	return func(b) {
		return func(c) {
			return a + b + c
		}
	}
}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetFree, 0),
					vm.MakeInstruction(parser.OpGetFree, 1),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpReturn, 1)),
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetFreePtr, 0),
					vm.MakeInstruction(parser.OpGetLocalPtr, 0),
					vm.MakeInstruction(parser.OpClosure, 0, 2),
					vm.MakeInstruction(parser.OpReturn, 1)),
				compiledFunction(1, 1,
					vm.MakeInstruction(parser.OpGetLocalPtr, 0),
					vm.MakeInstruction(parser.OpClosure, 1, 1),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `
g := 55;

func() {
	a := 66;

	return func() {
		b := 77;

		return func() {
			c := 88;

			return g + a + b + c;
		}
	}
}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 6),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(55),
				intObject(66),
				intObject(77),
				intObject(88),
				compiledFunction(1, 0,
					vm.MakeInstruction(parser.OpConstant, 3),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpGetGlobal, 0),
					vm.MakeInstruction(parser.OpGetFree, 0),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpGetFree, 1),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpBinaryOp, 11),
					vm.MakeInstruction(parser.OpReturn, 1)),
				compiledFunction(1, 0,
					vm.MakeInstruction(parser.OpConstant, 2),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpGetFreePtr, 0),
					vm.MakeInstruction(parser.OpGetLocalPtr, 0),
					vm.MakeInstruction(parser.OpClosure, 4, 2),
					vm.MakeInstruction(parser.OpReturn, 1)),
				compiledFunction(1, 0,
					vm.MakeInstruction(parser.OpConstant, 1),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpGetLocalPtr, 0),
					vm.MakeInstruction(parser.OpClosure, 5, 1),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `for i:=0; i<10; i++ {}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 38),
				vm.MakeInstruction(parser.OpJumpFalsy, 31),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpJump, 6),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(0),
				intObject(10),
				intObject(1))))

	expectCompile(t, `m := {}; for k, v in m {}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpMap, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpIteratorInit),
				vm.MakeInstruction(parser.OpSetGlobal, 1),
				vm.MakeInstruction(parser.OpGetGlobal, 1),
				vm.MakeInstruction(parser.OpIteratorNext),
				vm.MakeInstruction(parser.OpJumpFalsy, 37),
				vm.MakeInstruction(parser.OpGetGlobal, 1),
				vm.MakeInstruction(parser.OpIteratorKey),
				vm.MakeInstruction(parser.OpSetGlobal, 2),
				vm.MakeInstruction(parser.OpGetGlobal, 1),
				vm.MakeInstruction(parser.OpIteratorValue),
				vm.MakeInstruction(parser.OpSetGlobal, 3),
				vm.MakeInstruction(parser.OpJump, 13),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray()))

	expectCompile(t, `a := 0; a == 0 && a != 1 || a < 1`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpSetGlobal, 0),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpEqual),
				vm.MakeInstruction(parser.OpAndJump, 23),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpNotEqual),
				vm.MakeInstruction(parser.OpOrJump, 34),
				vm.MakeInstruction(parser.OpGetGlobal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 38),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(0),
				intObject(1))))

	// unknown module name
	expectCompileError(t, `import("user1")`, "module 'user1' not found")

	// too many errors
	expectCompileError(t, `
r["x"] = {
    @a:1,
    @b:1,
    @c:1,
    @d:1,
    @e:1,
    @f:1,
    @g:1,
    @h:1,
    @i:1,
    @j:1,
    @k:1
}
`, "Parse Error: illegal character U+0040 '@'\n\tat test:3:5 (and 10 more errors)")

	expectCompileError(t, `import("")`, "empty module name")

	// https://github.com/d5/tengo/issues/314
	expectCompileError(t, `
(func() {
	fn := fn()
})()	
`, "unresolved reference 'fn")
}

func TestCompilerErrorReport(t *testing.T) {
	expectCompileError(t, `import("user1")`,
		"Compile Error: module 'user1' not found\n\tat test:1:1")

	expectCompileError(t, `a = 1`,
		"Compile Error: unresolved reference 'a'\n\tat test:1:1")
	expectCompileError(t, `a, b := 1`,
		"assignment mismatch")
	expectCompileError(t, `a.b := 1`,
		"not allowed with selector")
	expectCompileError(t, `a:=1; a:=3`,
		"Compile Error: 'a' redeclared in this block\n\tat test:1:7")

	expectCompileError(t, `return 5`,
		"Compile Error: return not allowed outside function\n\tat test:1:1")
	expectCompileError(t, `func() { break }`,
		"Compile Error: break not allowed outside loop\n\tat test:1:10")
	expectCompileError(t, `func() { continue }`,
		"Compile Error: continue not allowed outside loop\n\tat test:1:10")
	expectCompileError(t, `func() { export 5 }`,
		"Compile Error: export not allowed inside function\n\tat test:1:10")
}

func TestCompilerDeferTailCallWarning(t *testing.T) {
	// A function that uses defer AND ends with a call-then-return (tail call
	// pattern) should warn, because the defer suppresses TCO.
	expectCompileWarning(t,
		`f := func(n) { defer func(){}(); return f(n-1) }; f(0)`,
		"tail-call optimisation")

	// Tail call in ExprStmt position (call → pop → return) should also warn.
	expectCompileWarning(t,
		`f := func() { defer func(){}(); f() }; f()`,
		"tail-call optimisation")

	// A function with defer but NO tail call should NOT warn.
	expectNoCompileWarning(t,
		`func(n) { defer func(){}(); a := n + 1; return a }`,
		"tail-call optimisation")

	// A function with a tail call but NO defer should NOT warn.
	expectNoCompileWarning(t,
		`f := func(n) { return f(n-1) }; f(0)`,
		"tail-call optimisation")

	// The named-declaration form drives the same detection.
	expectCompileWarning(t,
		`func f(n) { defer func(){}(); return f(n-1) }; f(0)`,
		"tail-call optimisation")
	expectNoCompileWarning(t,
		`func f(n) { return f(n-1) }; f(0)`,
		"tail-call optimisation")
}

// expectCompileWarning compiles input and asserts that at least one compiler
// warning message contains the expected substring.
func expectCompileWarning(t *testing.T, input, expected string) {
	t.Helper()
	fileSet := parser.NewFileSet()
	file := fileSet.AddFile("test", -1, len(input))
	p := parser.NewParser(file, []byte(input), nil)
	parsed, err := p.ParseFile()
	require.NoError(t, err)

	symTable := vm.NewSymbolTable()
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symTable.DefineBuiltin(idx, fn.Name)
	}
	c := vm.NewCompiler(file, symTable, nil, nil, nil)
	_ = c.Compile(parsed)

	var found bool
	for _, w := range c.Warnings() {
		if strings.Contains(w.Message, expected) {
			found = true
			break
		}
	}
	require.True(t, found,
		"expected compiler warning containing %q, got warnings: %v", expected, c.Warnings())
}

// expectNoCompileWarning compiles input and asserts that no compiler warning
// message contains the given substring.
func expectNoCompileWarning(t *testing.T, input, unexpected string) {
	t.Helper()
	fileSet := parser.NewFileSet()
	file := fileSet.AddFile("test", -1, len(input))
	p := parser.NewParser(file, []byte(input), nil)
	parsed, err := p.ParseFile()
	require.NoError(t, err)

	symTable := vm.NewSymbolTable()
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symTable.DefineBuiltin(idx, fn.Name)
	}
	c := vm.NewCompiler(file, symTable, nil, nil, nil)
	_ = c.Compile(parsed)

	for _, w := range c.Warnings() {
		if strings.Contains(w.Message, unexpected) {
			t.Errorf("unexpected compiler warning: %s", w.String())
		}
	}
}

func TestCompilerDeadCode(t *testing.T) {
	expectCompile(t, `
func() {
	a := 4
	return a

	b := 5 // dead code from here
	c := a
	return b
}`,
		bytecode(
			concatInsts(
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpSuspend)),
			objectsArray(
				intObject(4),
				intObject(5),
				compiledFunction(0, 0,
					vm.MakeInstruction(parser.OpConstant, 0),
					vm.MakeInstruction(parser.OpDefineLocal, 0),
					vm.MakeInstruction(parser.OpGetLocal, 0),
					vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `
func() {
	if true {
		return 5
		a := 4  // dead code from here
		b := a
		return b
	} else {
		return 4
		c := 5  // dead code from here
		d := c
		return d
	}
}`, bytecode(
		concatInsts(
			vm.MakeInstruction(parser.OpConstant, 2),
			vm.MakeInstruction(parser.OpPop),
			vm.MakeInstruction(parser.OpSuspend)),
		objectsArray(
			intObject(5),
			intObject(4),
			compiledFunction(0, 0,
				vm.MakeInstruction(parser.OpTrue),
				vm.MakeInstruction(parser.OpJumpFalsy, 9),
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpReturn, 1),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `
func() {
	a := 1
	for {
		if a == 5 {
			return 10
		}
		5 + 5
		return 20
		b := a
		return b
	}
}`, bytecode(
		concatInsts(
			vm.MakeInstruction(parser.OpConstant, 4),
			vm.MakeInstruction(parser.OpPop),
			vm.MakeInstruction(parser.OpSuspend)),
		objectsArray(
			intObject(1),
			intObject(5),
			intObject(10),
			intObject(20),
			compiledFunction(0, 0,
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpDefineLocal, 0),
				vm.MakeInstruction(parser.OpGetLocal, 0),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpEqual),
				vm.MakeInstruction(parser.OpJumpFalsy, 19),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpReturn, 1),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpBinaryOp, 11),
				vm.MakeInstruction(parser.OpPop),
				vm.MakeInstruction(parser.OpConstant, 3),
				vm.MakeInstruction(parser.OpReturn, 1)))))

	expectCompile(t, `
func() {
	if true {
		return 5
		a := 4  // dead code from here
		b := a
		return b
	} else {
		return 4
		c := 5  // dead code from here
		d := c
		return d
	}
}`, bytecode(
		concatInsts(
			vm.MakeInstruction(parser.OpConstant, 2),
			vm.MakeInstruction(parser.OpPop),
			vm.MakeInstruction(parser.OpSuspend)),
		objectsArray(
			intObject(5),
			intObject(4),
			compiledFunction(0, 0,
				vm.MakeInstruction(parser.OpTrue),
				vm.MakeInstruction(parser.OpJumpFalsy, 9),
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpReturn, 1),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpReturn, 1)))))
}

func TestCompilerScopes(t *testing.T) {
	expectCompile(t, `
if a := 1; a {
    a = 2
	b := a
} else {
    a = 3
	b := a
}`, bytecode(
		concatInsts(
			vm.MakeInstruction(parser.OpConstant, 0),
			vm.MakeInstruction(parser.OpSetGlobal, 0),
			vm.MakeInstruction(parser.OpGetGlobal, 0),
			vm.MakeInstruction(parser.OpJumpFalsy, 27),
			vm.MakeInstruction(parser.OpConstant, 1),
			vm.MakeInstruction(parser.OpSetGlobal, 0),
			vm.MakeInstruction(parser.OpGetGlobal, 0),
			vm.MakeInstruction(parser.OpSetGlobal, 1),
			vm.MakeInstruction(parser.OpJump, 39),
			vm.MakeInstruction(parser.OpConstant, 2),
			vm.MakeInstruction(parser.OpSetGlobal, 0),
			vm.MakeInstruction(parser.OpGetGlobal, 0),
			vm.MakeInstruction(parser.OpSetGlobal, 2),
			vm.MakeInstruction(parser.OpSuspend)),
		objectsArray(
			intObject(1),
			intObject(2),
			intObject(3))))

	expectCompile(t, `
func() {
	if a := 1; a {
    	a = 2
		b := a
	} else {
    	a = 3
		b := a
	}
}`, bytecode(
		concatInsts(
			vm.MakeInstruction(parser.OpConstant, 3),
			vm.MakeInstruction(parser.OpPop),
			vm.MakeInstruction(parser.OpSuspend)),
		objectsArray(
			intObject(1),
			intObject(2),
			intObject(3),
			compiledFunction(0, 0,
				vm.MakeInstruction(parser.OpConstant, 0),
				vm.MakeInstruction(parser.OpDefineLocal, 0),
				vm.MakeInstruction(parser.OpGetLocal, 0),
				vm.MakeInstruction(parser.OpJumpFalsy, 22),
				vm.MakeInstruction(parser.OpConstant, 1),
				vm.MakeInstruction(parser.OpSetLocal, 0),
				vm.MakeInstruction(parser.OpGetLocal, 0),
				vm.MakeInstruction(parser.OpDefineLocal, 1),
				vm.MakeInstruction(parser.OpJump, 31),
				vm.MakeInstruction(parser.OpConstant, 2),
				vm.MakeInstruction(parser.OpSetLocal, 0),
				vm.MakeInstruction(parser.OpGetLocal, 0),
				vm.MakeInstruction(parser.OpDefineLocal, 1),
				vm.MakeInstruction(parser.OpReturn, 0)))))
}

func concatInsts(instructions ...[]byte) []byte {
	var concat []byte
	for _, i := range instructions {
		concat = append(concat, i...)
	}
	return concat
}

func bytecode(
	instructions []byte,
	constants []vm.Object,
) *vm.Bytecode {
	return &vm.Bytecode{
		FileSet:      parser.NewFileSet(),
		MainFunction: &vm.CompiledFunction{Instructions: instructions},
		Constants:    constants,
	}
}

func expectCompile(
	t *testing.T,
	input string,
	expected *vm.Bytecode,
) {
	actual, trace, err := traceCompile(input, nil)

	var ok bool
	defer func() {
		if !ok {
			for _, tr := range trace {
				t.Log(tr)
			}
		}
	}()

	require.NoError(t, err)
	equalBytecode(t, expected, actual)
	ok = true
}

func expectCompileError(t *testing.T, input, expected string) {
	_, trace, err := traceCompile(input, nil)

	var ok bool
	defer func() {
		if !ok {
			for _, tr := range trace {
				t.Log(tr)
			}
		}
	}()

	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), expected),
		"expected error string: %s, got: %s", expected, err.Error())
	ok = true
}

func equalBytecode(t *testing.T, expected, actual *vm.Bytecode) {
	require.Equal(t, expected.MainFunction, actual.MainFunction)
	equalConstants(t, expected.Constants, actual.Constants)
}

func equalConstants(t *testing.T, expected, actual []vm.Object) {
	require.Equal(t, len(expected), len(actual))
	for i := 0; i < len(expected); i++ {
		require.Equal(t, expected[i], actual[i])
	}
}

type compileTracer struct {
	Out []string
}

func (o *compileTracer) Write(p []byte) (n int, err error) {
	o.Out = append(o.Out, string(p))
	return len(p), nil
}

func traceCompile(
	input string,
	symbols map[string]vm.Object,
) (res *vm.Bytecode, trace []string, err error) {
	fileSet := parser.NewFileSet()
	file := fileSet.AddFile("test", -1, len(input))

	p := parser.NewParser(file, []byte(input), nil)

	symTable := vm.NewSymbolTable()
	for name := range symbols {
		symTable.Define(name)
	}
	for idx, fn := range vm.GetAllBuiltinFunctions() {
		symTable.DefineBuiltin(idx, fn.Name)
	}

	tr := &compileTracer{}
	c := vm.NewCompiler(file, symTable, nil, nil, tr)
	parsed, err := p.ParseFile()
	if err != nil {
		return
	}

	err = c.Compile(parsed)
	res = c.Bytecode()
	res.RemoveDuplicates()
	{
		trace = append(trace, fmt.Sprintf("Compiler Trace:\n%s",
			strings.Join(tr.Out, "")))
		trace = append(trace, fmt.Sprintf("Compiled Constants:\n%s",
			strings.Join(res.FormatConstants(), "\n")))
		trace = append(trace, fmt.Sprintf("Compiled Instructions:\n%s\n",
			strings.Join(res.FormatInstructions(), "\n")))
	}
	if err != nil {
		return
	}
	return
}

func objectsArray(o ...vm.Object) []vm.Object {
	return o
}

func intObject(v int64) *vm.Int {
	return &vm.Int{Value: v}
}

func stringObject(v string) *vm.String {
	return &vm.String{Value: v}
}

func compiledFunction(
	numLocals, numParams int,
	insts ...[]byte,
) *vm.CompiledFunction {
	return &vm.CompiledFunction{
		Instructions:  concatInsts(insts...),
		NumLocals:     numLocals,
		NumParameters: numParams,
	}
}
