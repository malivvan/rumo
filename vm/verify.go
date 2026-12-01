package vm

import (
	"fmt"
	"sort"

	"github.com/malivvan/rumo/vm/parser"
)

// VerifyOptions bounds the values a verifier can check without a running VM.
type VerifyOptions struct {
	GlobalsSize  int
	StackSize    int
	MaxFrames    int
	MaxStringLen int
	MaxBytesLen  int
}

type decodedInstr struct {
	pos      int
	op       parser.Opcode
	operands []int
	length   int
}

type verifyState struct {
	depth   int
	unknown bool
}

// VerifyBytecode validates the structural integrity of b. It checks:
// instruction widths, instruction boundaries, jump targets, constant,
// builtin, global, local and free indices, function metadata, source map
// positions, and stack depth (when it can be determined statically).
func VerifyBytecode(b *Bytecode, opts VerifyOptions) error {
	if b == nil {
		return fmt.Errorf("%w: nil bytecode", ErrInvalidBytecode)
	}
	if b.MainFunction == nil {
		return fmt.Errorf("%w: nil main function", ErrInvalidBytecode)
	}
	if opts.GlobalsSize <= 0 {
		opts.GlobalsSize = 1 << 16
	}
	if opts.StackSize <= 0 {
		opts.StackSize = DefaultConfig.StackSize
	}

	requiredFree := collectFreeRequirements(b)
	visited := make(map[*CompiledFunction]bool)
	if err := verifyFunction(b, b.MainFunction, opts, requiredFree, visited, "main"); err != nil {
		return err
	}
	for i, c := range b.Constants {
		fn, ok := c.(*CompiledFunction)
		if !ok {
			continue
		}
		if err := verifyFunction(b, fn, opts, requiredFree, visited, fmt.Sprintf("constant %d", i)); err != nil {
			return err
		}
	}
	// Every static invariant the dispatch loop would otherwise re-check per
	// instruction holds for this bytecode now, so the loop may skip it.
	b.MarkVerified()
	return nil
}

// collectFreeRequirements returns, per compiled function, the number of free
// slots its instructions reference. Function constants do not carry their
// runtime Free cells; an OpClosure supplies them at creation time.
func collectFreeRequirements(b *Bytecode) map[*CompiledFunction]int {
	req := make(map[*CompiledFunction]int)
	add := func(fn *CompiledFunction) {
		if fn == nil {
			return
		}
		for ip := 0; ip < len(fn.Instructions); {
			op := parser.Opcode(fn.Instructions[ip])
			operands, read, err := parser.ReadOperandsChecked(op, fn.Instructions[ip+1:])
			if err != nil {
				return
			}
			switch op {
			case parser.OpGetFree, parser.OpSetFree, parser.OpGetFreePtr, parser.OpSetSelFree:
				if len(operands) > 0 && operands[0]+1 > req[fn] {
					req[fn] = operands[0] + 1
				}
			}
			ip += 1 + read
		}
	}
	add(b.MainFunction)
	for _, c := range b.Constants {
		if fn, ok := c.(*CompiledFunction); ok {
			add(fn)
		}
	}
	return req
}

func verifyFunction(b *Bytecode, fn *CompiledFunction, opts VerifyOptions, requiredFree map[*CompiledFunction]int, visited map[*CompiledFunction]bool, label string) error {
	if fn == nil {
		return fmt.Errorf("%w: %s: nil function", ErrInvalidBytecode, label)
	}
	if visited[fn] {
		return nil
	}
	visited[fn] = true

	if fn.NumLocals < 0 || fn.NumParameters < 0 {
		return fmt.Errorf("%w: %s: negative local/parameter count", ErrInvalidBytecode, label)
	}
	if fn.NumParameters > fn.NumLocals && !fn.VarArgs {
		return fmt.Errorf("%w: %s: NumParameters (%d) exceeds NumLocals (%d)",
			ErrInvalidBytecode, label, fn.NumParameters, fn.NumLocals)
	}
	for i, fv := range fn.Free {
		if fv == nil {
			return fmt.Errorf("%w: %s: nil free cell %d", ErrInvalidBytecode, label, i)
		}
	}

	for ip, pos := range fn.SourceMap {
		if ip < 0 || ip > len(fn.Instructions) {
			return fmt.Errorf("%w: %s: source map key %d out of range", ErrInvalidBytecode, label, ip)
		}
		if pos != parser.NoPos && b.FileSet != nil {
			if b.FileSet.File(pos) == nil {
				return fmt.Errorf("%w: %s: source map position %d has no file", ErrInvalidBytecode, label, pos)
			}
		}
	}

	if len(fn.Instructions) == 0 {
		return nil
	}

	// Instructions are decoded once, in program order. A slice keeps the
	// verification deterministic (no map iteration) and needs no second
	// starts map: membership is a binary search on pos.
	instrs := make([]decodedInstr, 0, len(fn.Instructions)/2)
	for ip := 0; ip < len(fn.Instructions); {
		op := parser.Opcode(fn.Instructions[ip])
		operands, read, err := parser.ReadOperandsChecked(op, fn.Instructions[ip+1:])
		if err != nil {
			return fmt.Errorf("%w: %s at %d: %v", ErrInvalidBytecode, label, ip, err)
		}
		instrs = append(instrs, decodedInstr{
			pos: ip, op: op, operands: operands, length: 1 + read,
		})
		ip += 1 + read
	}

	for _, in := range instrs {
		if err := verifyOperands(b, fn, in, opts, requiredFree, label); err != nil {
			return err
		}
	}

	return verifyStack(fn, instrs, opts, label)
}

// findInstr returns the decoded instruction starting at pos. Instructions are
// stored in program order, so a binary search distinguishes an instruction
// boundary from a position in the middle of an instruction.
func findInstr(instrs []decodedInstr, pos int) (decodedInstr, bool) {
	i := sort.Search(len(instrs), func(i int) bool { return instrs[i].pos >= pos })
	if i < len(instrs) && instrs[i].pos == pos {
		return instrs[i], true
	}
	return decodedInstr{}, false
}

func verifyOperands(b *Bytecode, fn *CompiledFunction, in decodedInstr, opts VerifyOptions, requiredFree map[*CompiledFunction]int, label string) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s at %d: %s", ErrInvalidBytecode, label, in.pos,
			fmt.Sprintf(format, args...))
	}
	operand := func(i int) int {
		if i < 0 || i >= len(in.operands) {
			return -1
		}
		return in.operands[i]
	}
	checkIndex := func(name string, idx, limit int) error {
		if idx < 0 || idx >= limit {
			return bad("%s index %d out of range [0,%d)", name, idx, limit)
		}
		return nil
	}

	switch in.op {
	case parser.OpConstant:
		if err := checkIndex("constant", operand(0), len(b.Constants)); err != nil {
			return err
		}
	case parser.OpClosure:
		idx := operand(0)
		if err := checkIndex("constant", idx, len(b.Constants)); err != nil {
			return err
		}
		if n := operand(1); n < 0 {
			return bad("negative closure free count %d", n)
		}
	case parser.OpGetBuiltin:
		if err := checkIndex("builtin", operand(0), len(builtinFuncs)); err != nil {
			return err
		}
	case parser.OpGetGlobal, parser.OpSetGlobal:
		if err := checkIndex("global", operand(0), opts.GlobalsSize); err != nil {
			return err
		}
	case parser.OpSetSelGlobal:
		if err := checkIndex("global", operand(0), opts.GlobalsSize); err != nil {
			return err
		}
		if operand(1) < 0 {
			return bad("negative selector count")
		}
	case parser.OpGetLocal, parser.OpSetLocal, parser.OpDefineLocal, parser.OpGetLocalPtr:
		if err := checkIndex("local", operand(0), fn.NumLocals); err != nil {
			return err
		}
	case parser.OpSetSelLocal:
		if err := checkIndex("local", operand(0), fn.NumLocals); err != nil {
			return err
		}
		if operand(1) < 0 {
			return bad("negative selector count")
		}
	case parser.OpGetFree, parser.OpSetFree, parser.OpGetFreePtr:
		freeLimit := len(fn.Free)
		if need := requiredFree[fn]; need > freeLimit {
			freeLimit = need
		}
		if err := checkIndex("free", operand(0), freeLimit); err != nil {
			return err
		}
	case parser.OpSetSelFree:
		freeLimit := len(fn.Free)
		if need := requiredFree[fn]; need > freeLimit {
			freeLimit = need
		}
		if err := checkIndex("free", operand(0), freeLimit); err != nil {
			return err
		}
		if operand(1) < 0 {
			return bad("negative selector count")
		}
	case parser.OpJump, parser.OpJumpFalsy, parser.OpAndJump, parser.OpOrJump:
		target := operand(0)
		if target < 0 || target >= len(fn.Instructions) {
			return bad("jump target %d out of range [0,%d)", target, len(fn.Instructions))
		}
	case parser.OpArray:
		if operand(0) < 0 {
			return bad("negative array size")
		}
	case parser.OpMap:
		n := operand(0)
		if n < 0 || n%2 != 0 {
			return bad("invalid map element count %d", n)
		}
	case parser.OpCall, parser.OpRoutine, parser.OpDefer:
		if operand(0) < 0 {
			return bad("negative argument count")
		}
		if s := operand(1); s != 0 && s != 1 {
			return bad("invalid spread flag %d", s)
		}
	case parser.OpReturn:
		if v := operand(0); v != 0 && v != 1 {
			return bad("invalid return value flag %d", v)
		}
	}
	return nil
}

func verifyStack(fn *CompiledFunction, instrs []decodedInstr, opts VerifyOptions, label string) error {
	type verifyItem struct {
		pos int
		st  verifyState
	}
	states := make(map[int]verifyState)
	queue := make([]verifyItem, 0, len(instrs))

	enqueue := func(pos int, st verifyState) error {
		if pos == len(fn.Instructions) {
			return nil
		}
		if pos < 0 || pos >= len(fn.Instructions) {
			return fmt.Errorf("%w: %s: branch target %d is not an instruction boundary",
				ErrInvalidBytecode, label, pos)
		}
		if _, ok := findInstr(instrs, pos); !ok {
			return fmt.Errorf("%w: %s: branch target %d is not an instruction boundary",
				ErrInvalidBytecode, label, pos)
		}
		existing, ok := states[pos]
		if !ok {
			states[pos] = st
			queue = append(queue, verifyItem{pos: pos, st: st})
			return nil
		}
		if existing.unknown {
			return nil
		}
		if st.unknown {
			existing.unknown = true
			states[pos] = existing
			queue = append(queue, verifyItem{pos: pos, st: existing})
			return nil
		}
		if existing.depth != st.depth {
			return fmt.Errorf("%w: %s: inconsistent stack depth at %d: %d vs %d",
				ErrInvalidBytecode, label, pos, existing.depth, st.depth)
		}
		return nil
	}

	if err := enqueue(0, verifyState{}); err != nil {
		return err
	}
	for qi := 0; qi < len(queue); qi++ {
		pos := queue[qi].pos
		st := queue[qi].st
		in, ok := findInstr(instrs, pos)
		if !ok {
			return fmt.Errorf("%w: %s: missing instruction at %d", ErrInvalidBytecode, label, pos)
		}
		if opts.StackSize > 0 && !st.unknown && st.depth > opts.StackSize {
			return fmt.Errorf("%w: %s: stack depth %d exceeds limit %d at %d",
				ErrInvalidBytecode, label, st.depth, opts.StackSize, pos)
		}

		next := st
		switch in.op {
		case parser.OpAndJump, parser.OpOrJump:
			if !st.unknown && st.depth < 1 {
				return fmt.Errorf("%w: %s: stack underflow at %d", ErrInvalidBytecode, label, pos)
			}
			target := in.operands[0]
			if st.unknown {
				if err := enqueue(target, st); err != nil {
					return err
				}
				if err := enqueue(pos+in.length, st); err != nil {
					return err
				}
				continue
			}
			if in.op == parser.OpAndJump {
				if err := enqueue(target, verifyState{depth: st.depth}); err != nil {
					return err
				}
				if err := enqueue(pos+in.length, verifyState{depth: st.depth - 1}); err != nil {
					return err
				}
			} else {
				if err := enqueue(target, verifyState{depth: st.depth - 1}); err != nil {
					return err
				}
				if err := enqueue(pos+in.length, verifyState{depth: st.depth}); err != nil {
					return err
				}
			}
			continue
		case parser.OpJump:
			if err := enqueue(in.operands[0], st); err != nil {
				return err
			}
			continue
		case parser.OpReturn, parser.OpSuspend:
			if in.op == parser.OpReturn && in.operands[0] == 1 && !st.unknown && st.depth < 1 {
				return fmt.Errorf("%w: %s: return of empty stack at %d", ErrInvalidBytecode, label, pos)
			}
			continue
		}

		pops, pushes, unknown, err := instructionStackEffect(in)
		if err != nil {
			return fmt.Errorf("%w: %s at %d: %v", ErrInvalidBytecode, label, pos, err)
		}
		if !st.unknown && st.depth < pops {
			return fmt.Errorf("%w: %s: stack underflow at %d: depth %d, need %d",
				ErrInvalidBytecode, label, pos, st.depth, pops)
		}
		if st.unknown || unknown {
			next = verifyState{depth: st.depth, unknown: true}
		} else {
			next = verifyState{depth: st.depth - pops + pushes}
		}
		if opts.StackSize > 0 && !next.unknown && next.depth > opts.StackSize {
			return fmt.Errorf("%w: %s: stack depth %d exceeds limit %d at %d",
				ErrInvalidBytecode, label, next.depth, opts.StackSize, pos)
		}
		if in.op == parser.OpJumpFalsy {
			if err := enqueue(in.operands[0], next); err != nil {
				return err
			}
		}
		if err := enqueue(pos+in.length, next); err != nil {
			return err
		}
	}
	return nil
}

// instructionStackEffect returns how many values an instruction pops and
// pushes. unknown reports that the exact effect depends on runtime data
// (spread calls with an array of unknown length).
func instructionStackEffect(in decodedInstr) (pops, pushes int, unknown bool, err error) {
	operand := func(i int) int {
		if i < 0 || i >= len(in.operands) {
			return -1
		}
		return in.operands[i]
	}
	switch in.op {
	case parser.OpConstant, parser.OpTrue, parser.OpFalse, parser.OpNull,
		parser.OpGetGlobal, parser.OpGetLocal, parser.OpGetFree,
		parser.OpGetFreePtr, parser.OpGetLocalPtr, parser.OpGetBuiltin:
		return 0, 1, false, nil
	case parser.OpSetGlobal, parser.OpSetLocal, parser.OpDefineLocal, parser.OpSetFree,
		parser.OpPop:
		return 1, 0, false, nil
	case parser.OpSetSelGlobal, parser.OpSetSelLocal, parser.OpSetSelFree:
		return operand(1) + 1, 0, false, nil
	case parser.OpBComplement, parser.OpMinus, parser.OpLNot, parser.OpError,
		parser.OpIteratorInit, parser.OpIteratorNext, parser.OpIteratorKey,
		parser.OpIteratorValue:
		return 1, 1, false, nil
	case parser.OpEqual, parser.OpNotEqual, parser.OpBinaryOp, parser.OpIndex:
		return 2, 1, false, nil
	case parser.OpIndex2:
		return 2, 2, false, nil
	case parser.OpSliceIndex:
		return 3, 1, false, nil
	case parser.OpSliceIndexMax:
		return 4, 1, false, nil
	case parser.OpJumpFalsy:
		return 1, 0, false, nil
	case parser.OpArray, parser.OpMap:
		return operand(0), 1, false, nil
	case parser.OpClosure:
		return operand(1), 1, false, nil
	case parser.OpCall:
		if operand(1) == 1 {
			return operand(0) + 1, 1, true, nil
		}
		return operand(0) + 1, 1, false, nil
	case parser.OpRoutine:
		if operand(1) == 1 {
			return operand(0) + 1, 1, true, nil
		}
		return operand(0) + 1, 1, false, nil
	case parser.OpDefer:
		if operand(1) == 1 {
			return operand(0) + 1, 0, true, nil
		}
		return operand(0) + 1, 0, false, nil
	case parser.OpSendChan:
		return 2, 0, false, nil
	case parser.OpRecvChan:
		return 1, 1, false, nil
	case parser.OpRecvChan2:
		return 1, 2, false, nil
	default:
		return 0, 0, false, fmt.Errorf("unsupported opcode %d", in.op)
	}
}
