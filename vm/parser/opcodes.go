package parser

import (
	"errors"
	"fmt"
)

// Opcode represents a single byte operation code.
type Opcode = byte

// ErrInvalidOpcode is returned when an opcode is outside the known table.
var ErrInvalidOpcode = errors.New("invalid opcode")

// List of opcodes
const (
	OpConstant      Opcode = iota // Load constant
	OpBComplement                 // bitwise complement
	OpPop                         // Pop
	OpTrue                        // Push true
	OpFalse                       // Push false
	OpEqual                       // Equal ==
	OpNotEqual                    // Not equal !=
	OpMinus                       // Minus -
	OpLNot                        // Logical not !
	OpJumpFalsy                   // Jump if falsy
	OpAndJump                     // Logical AND jump
	OpOrJump                      // Logical OR jump
	OpJump                        // Jump
	OpNull                        // Push null
	OpArray                       // Array object
	OpMap                         // Map object
	OpError                       // Error object
	OpIndex                       // Index operation
	OpSliceIndex                  // Slice operation
	OpCall                        // Call function
	OpReturn                      // Return
	OpGetGlobal                   // Get global variable
	OpSetGlobal                   // Set global variable
	OpSetSelGlobal                // Set global variable using selectors
	OpGetLocal                    // Get local variable
	OpSetLocal                    // Set local variable
	OpDefineLocal                 // Define local variable
	OpSetSelLocal                 // Set local variable using selectors
	OpGetFreePtr                  // Get free variable pointer object
	OpGetFree                     // Get free variables
	OpSetFree                     // Set free variables
	OpGetLocalPtr                 // Get local variable as a pointer
	OpSetSelFree                  // Set free variables using selectors
	OpGetBuiltin                  // Get builtin function
	OpClosure                     // Push closure
	OpIteratorInit                // Iterator init
	OpIteratorNext                // Iterator next
	OpIteratorKey                 // Iterator key
	OpIteratorValue               // Iterator value
	OpBinaryOp                    // Binary operation
	OpSuspend                     // Suspend VM
	OpRoutine                     // Start routine (go statement)
	OpDefer                       // Defer function call
	OpSliceIndexMax               // Full slice operation (low:high:max)
	OpSendChan                    // Channel send: [chan, value] -> []
	OpRecvChan                    // Channel receive: [chan] -> [value]
	OpRecvChan2                   // Two-result receive: [chan] -> [value, ok]
	OpIndex2                      // Two-result index: [left, index] -> [value, ok]
)

// OpcodeNames are string representation of opcodes.
var OpcodeNames = [...]string{
	OpConstant:      "CONST",
	OpPop:           "POP",
	OpTrue:          "TRUE",
	OpFalse:         "FALSE",
	OpBComplement:   "NEG",
	OpEqual:         "EQL",
	OpNotEqual:      "NEQ",
	OpMinus:         "NEG",
	OpLNot:          "NOT",
	OpJumpFalsy:     "JMPF",
	OpAndJump:       "ANDJMP",
	OpOrJump:        "ORJMP",
	OpJump:          "JMP",
	OpNull:          "NULL",
	OpGetGlobal:     "GETG",
	OpSetGlobal:     "SETG",
	OpSetSelGlobal:  "SETSG",
	OpArray:         "ARR",
	OpMap:           "MAP",
	OpError:         "ERROR",
	OpIndex:         "INDEX",
	OpSliceIndex:    "SLICE",
	OpCall:          "CALL",
	OpReturn:        "RET",
	OpGetLocal:      "GETL",
	OpSetLocal:      "SETL",
	OpDefineLocal:   "DEFL",
	OpSetSelLocal:   "SETSL",
	OpGetBuiltin:    "BUILTIN",
	OpClosure:       "CLOSURE",
	OpGetFreePtr:    "GETFP",
	OpGetFree:       "GETF",
	OpSetFree:       "SETF",
	OpGetLocalPtr:   "GETLP",
	OpSetSelFree:    "SETSF",
	OpIteratorInit:  "ITER",
	OpIteratorNext:  "ITNXT",
	OpIteratorKey:   "ITKEY",
	OpIteratorValue: "ITVAL",
	OpBinaryOp:      "BINARYOP",
	OpSuspend:       "SUSPEND",
	OpRoutine:       "ROUTINE",
	OpDefer:         "DEFER",
	OpSliceIndexMax: "SLICE3",
	OpSendChan:      "SENDCHAN",
	OpRecvChan:      "RECVCHAN",
	OpRecvChan2:     "RECVCHAN2",
	OpIndex2:        "INDEX2",
}

// OpcodeOperands is the number of operands.
var OpcodeOperands = [...][]int{
	OpConstant:      {2},
	OpPop:           {},
	OpTrue:          {},
	OpFalse:         {},
	OpBComplement:   {},
	OpEqual:         {},
	OpNotEqual:      {},
	OpMinus:         {},
	OpLNot:          {},
	OpJumpFalsy:     {2},
	OpAndJump:       {2},
	OpOrJump:        {2},
	OpJump:          {2},
	OpNull:          {},
	OpGetGlobal:     {2},
	OpSetGlobal:     {2},
	OpSetSelGlobal:  {2, 1},
	OpArray:         {2},
	OpMap:           {2},
	OpError:         {},
	OpIndex:         {},
	OpSliceIndex:    {},
	OpCall:          {1, 1},
	OpReturn:        {1},
	OpGetLocal:      {1},
	OpSetLocal:      {1},
	OpDefineLocal:   {1},
	OpSetSelLocal:   {1, 1},
	OpGetBuiltin:    {1},
	OpClosure:       {2, 1},
	OpGetFreePtr:    {1},
	OpGetFree:       {1},
	OpSetFree:       {1},
	OpGetLocalPtr:   {1},
	OpSetSelFree:    {1, 1},
	OpIteratorInit:  {},
	OpIteratorNext:  {},
	OpIteratorKey:   {},
	OpIteratorValue: {},
	OpBinaryOp:      {1},
	OpSuspend:       {},
	OpRoutine:       {1, 1},
	OpDefer:         {1, 1},
	OpSliceIndexMax: {},
	OpSendChan:      {},
	OpRecvChan:      {},
	OpRecvChan2:     {},
	OpIndex2:        {},
}

// OpcodeOperandWidths returns the operand widths for op and reports whether
// the opcode is known.
func OpcodeOperandWidths(op Opcode) ([]int, bool) {
	i := int(op)
	if i < 0 || i >= len(OpcodeOperands) {
		return nil, false
	}
	return OpcodeOperands[i], true
}

// InstructionLength returns the encoded length of op (opcode plus operands)
// and reports whether the opcode is known.
func InstructionLength(op Opcode) (int, bool) {
	widths, ok := OpcodeOperandWidths(op)
	if !ok {
		return 0, false
	}
	n := 1
	for _, width := range widths {
		n += width
	}
	return n, true
}

// ReadOperands reads operands from the bytecode.
//
// Deprecated: use ReadOperandsChecked for untrusted or possibly truncated
// input. This helper assumes the operand widths fit in ins.
func ReadOperands(numOperands []int, ins []byte) (operands []int, offset int) {
	for _, width := range numOperands {
		switch width {
		case 1:
			operands = append(operands, int(ins[offset]))
		case 2:
			operands = append(operands, int(ins[offset+1])|int(ins[offset])<<8)
		}
		offset += width
	}
	return
}

// MaxOperands is the largest number of operands any opcode carries. The VM
// dispatch loop decodes into locals of this bound, so it neither allocates per
// instruction nor grows.
const MaxOperands = 2

// OpcodeLayout is one instruction's operand layout, precomputed from
// OpcodeOperands so the VM dispatch loop can size and decode an instruction
// with a single array load instead of walking a slice per instruction.
type OpcodeLayout struct {
	Size   uint8 // opcode byte plus operand bytes; 0 marks an unknown opcode
	Count  uint8 // number of operands
	Width0 uint8 // byte width of the first operand
	Width1 uint8 // byte width of the second operand
}

// OpcodeLayouts is indexed by opcode byte, so a lookup is always in range.
var OpcodeLayouts [256]OpcodeLayout

func init() {
	for op, widths := range OpcodeOperands {
		layout := OpcodeLayout{Size: 1, Count: uint8(len(widths))}
		for i, width := range widths {
			layout.Size += uint8(width)
			switch i {
			case 0:
				layout.Width0 = uint8(width)
			case 1:
				layout.Width1 = uint8(width)
			}
		}
		OpcodeLayouts[op] = layout
	}
}

// ReadOperandsChecked validates the opcode and that ins contains all operand
// bytes before reading them.
func ReadOperandsChecked(op Opcode, ins []byte) (operands []int, offset int, err error) {
	layout := OpcodeLayouts[op]
	if layout.Size == 0 {
		return nil, 0, fmt.Errorf("%w: %d", ErrInvalidOpcode, op)
	}
	payload := int(layout.Size) - 1
	if len(ins) < payload {
		return nil, 0, fmt.Errorf("%w: opcode %d needs %d operand bytes, have %d",
			ErrInvalidOpcode, op, payload, len(ins))
	}
	operands = make([]int, 0, layout.Count)
	// At most two operands exist (MaxOperands), so the decode is unrolled rather
	// than looped.
	take := func(width uint8) {
		if width == 1 {
			operands = append(operands, int(ins[offset]))
		} else {
			operands = append(operands, int(ins[offset+1])|int(ins[offset])<<8)
		}
		offset += int(width)
	}
	if layout.Count > 0 {
		take(layout.Width0)
	}
	if layout.Count > 1 {
		take(layout.Width1)
	}
	return operands, offset, nil
}
