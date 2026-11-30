package vm

import (
	"fmt"

	"github.com/malivvan/rumo/vm/parser"
)

// MakeInstructionChecked encodes an opcode and its operands, validating the
// opcode, operand count and operand widths.
func MakeInstructionChecked(opcode parser.Opcode, operands ...int) ([]byte, error) {
	widths, ok := parser.OpcodeOperandWidths(opcode)
	if !ok {
		return nil, fmt.Errorf("%w: unknown opcode %d", ErrInvalidInstruction, opcode)
	}
	if len(operands) != len(widths) {
		return nil, fmt.Errorf("%w: opcode %d wants %d operands, got %d",
			ErrInvalidInstruction, opcode, len(widths), len(operands))
	}

	totalLen := 1
	for _, w := range widths {
		totalLen += w
	}
	instruction := make([]byte, totalLen)
	instruction[0] = opcode

	offset := 1
	for i, o := range operands {
		width := widths[i]
		switch width {
		case 1:
			if o < 0 || o > 0xFF {
				return nil, fmt.Errorf("%w: operand %d=%d does not fit in 1 byte",
					ErrInvalidInstruction, i, o)
			}
			instruction[offset] = byte(o)
		case 2:
			if o < 0 || o > 0xFFFF {
				return nil, fmt.Errorf("%w: operand %d=%d does not fit in 2 bytes",
					ErrInvalidInstruction, i, o)
			}
			instruction[offset] = byte(o >> 8)
			instruction[offset+1] = byte(o)
		default:
			return nil, fmt.Errorf("%w: unsupported operand width %d", ErrInvalidInstruction, width)
		}
		offset += width
	}
	return instruction, nil
}

// MakeInstruction returns a bytecode for an opcode and the operands.
//
// It panics with ErrInvalidInstruction on programmer error. Compiler paths
// that consume untrusted source must use MakeInstructionChecked instead.
func MakeInstruction(opcode parser.Opcode, operands ...int) []byte {
	instruction, err := MakeInstructionChecked(opcode, operands...)
	if err != nil {
		panic(err)
	}
	return instruction
}

// FormatInstructions returns string representation of bytecode instructions.
func FormatInstructions(b []byte, posOffset int) []string {
	var out []string

	i := 0
	for i < len(b) {
		op := parser.Opcode(b[i])
		operands, read, err := parser.ReadOperandsChecked(op, b[i+1:])
		if err != nil {
			out = append(out, fmt.Sprintf("%04d %-7s <invalid: %v>",
				posOffset+i, "?", err))
			break
		}

		switch len(operands) {
		case 0:
			out = append(out, fmt.Sprintf("%04d %-7s",
				posOffset+i, parser.OpcodeNames[op]))
		case 1:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d",
				posOffset+i, parser.OpcodeNames[op], operands[0]))
		case 2:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d %-5d",
				posOffset+i, parser.OpcodeNames[op],
				operands[0], operands[1]))
		}
		i += 1 + read
	}
	return out
}

// FormatInstructionsChecked is like FormatInstructions but returns an error for
// malformed instruction streams.
func FormatInstructionsChecked(b []byte, posOffset int) ([]string, error) {
	var out []string
	i := 0
	for i < len(b) {
		op := parser.Opcode(b[i])
		operands, read, err := parser.ReadOperandsChecked(op, b[i+1:])
		if err != nil {
			return nil, fmt.Errorf("instruction at %d: %w", posOffset+i, err)
		}
		switch len(operands) {
		case 0:
			out = append(out, fmt.Sprintf("%04d %-7s",
				posOffset+i, parser.OpcodeNames[op]))
		case 1:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d",
				posOffset+i, parser.OpcodeNames[op], operands[0]))
		case 2:
			out = append(out, fmt.Sprintf("%04d %-7s %-5d %-5d",
				posOffset+i, parser.OpcodeNames[op],
				operands[0], operands[1]))
		}
		i += 1 + read
	}
	return out, nil
}
