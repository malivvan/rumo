package vm

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
	"sync"
	"sync/atomic"

	bscalar "github.com/malivvan/binco/pkg/byte/scalar"
	bvalues "github.com/malivvan/binco/pkg/byte/values"
	bvarint "github.com/malivvan/binco/pkg/byte/varint"

	"github.com/malivvan/rumo/vm/parser"
)

// Bytecode is a compiled instructions and constants.
// mu protects concurrent access to MainFunction.Instructions and Constants:
// RemoveDuplicates holds the write lock; Marshal and any read-only inspection
// hold the read lock.
const (
	// BytecodeMagic identifies a serialized Bytecode payload.
	BytecodeMagic = "BYTC"
	// BytecodeVersion is the current Bytecode format version.
	//
	// Version 2 added the typed-collection metadata strings to *Array
	// (element type) and *Map (key and element types).
	BytecodeVersion uint16 = 2
	// bytecodeHeaderSize is the length of the magic+version header.
	bytecodeHeaderSize = 4 + 2
)

type Bytecode struct {
	mu           sync.RWMutex
	FileSet      *parser.SourceFileSet
	MainFunction *CompiledFunction
	Constants    []Object
	// Embeds records every file that was embedded at compile time via an
	// //embed directive, in compilation order.  It is serialized as part of
	// the bytecode body so that tools like rumo.Stat can report embedded
	// files without re-running the compiler.
	Embeds []EmbedFile

	// verified records that this bytecode came out of the compiler in this
	// process or passed VerifyBytecode, which is what lets the VM dispatch loop
	// skip its per-instruction static backstop. Bytecode assembled by hand stays
	// unverified and keeps every check.
	verified atomic.Bool
}

// MarkVerified records that b passed structural verification, or was produced by
// the compiler, so the dispatch loop may run it without the static backstop.
func (b *Bytecode) MarkVerified() {
	if b != nil {
		b.verified.Store(true)
	}
}

// IsVerified reports whether b may be run without the dispatch-side backstop.
func (b *Bytecode) IsVerified() bool {
	return b != nil && b.verified.Load()
}

// EmbedFile describes a single file that was baked into the bytecode by an
// //embed directive at compile time.
type EmbedFile struct {
	// Name is the path of the file relative to the script's import directory,
	// using forward slashes (e.g. "assets/logo.png").
	Name string
	// Size is the byte length of the file's content at compile time.
	Size int
}

// collectBuiltinIndices scans bytecode instructions and returns the set of
// OpGetBuiltin operand values (runtime builtin indices) that are referenced.
func collectBuiltinIndices(insts []byte) map[int]bool {
	used := make(map[int]bool)
	i := 0
	for i < len(insts) {
		op := parser.Opcode(insts[i])
		operands, read, err := parser.ReadOperandsChecked(op, insts[i+1:])
		if err != nil {
			break
		}
		if op == parser.OpGetBuiltin && len(operands) > 0 {
			used[operands[0]] = true
		}
		i += 1 + read
	}
	return used
}

// gatherBuiltinIndices returns the sorted unique set of builtin indices
// referenced across the entire Bytecode (MainFunction + all compiled-function
// constants).
func (b *Bytecode) gatherBuiltinIndices() []int {
	used := collectBuiltinIndices(b.MainFunction.Instructions)
	for _, c := range b.Constants {
		if fn, ok := c.(*CompiledFunction); ok {
			for k, v := range collectBuiltinIndices(fn.Instructions) {
				used[k] = v
			}
		}
	}
	indices := make([]int, 0, len(used))
	for idx := range used {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	return indices
}

// sizeBuiltinNameTable returns the byte count needed to encode the builtin
// name table for the given sorted slice of builtin indices.
func sizeBuiltinNameTable(indices []int) int {
	n := bvarint.Int.Size(len(indices))
	for _, idx := range indices {
		n += bvarint.Uint8.Size(byte(idx)) + bvalues.String.Size(builtinFuncs[idx].Name)
	}
	return n
}

// marshalBuiltinNameTable writes: [count varint] [(index byte, name string)…]
// into b starting at offset n and returns the new offset.
func marshalBuiltinNameTable(n int, b []byte, indices []int) int {
	n += bvarint.Int.Marshal(len(indices), b[n:])
	for _, idx := range indices {
		n += bvarint.Uint8.Marshal(byte(idx), b[n:])
		n += bvalues.String.Marshal(builtinFuncs[idx].Name, b[n:])
	}
	return n
}

// unmarshalBuiltinNameTable reads the builtin name table produced by
// marshalBuiltinNameTable and returns a remap slice where
// remap[serialized_index] == current_runtime_index.
// An error is returned if a name in the table is not known to this build.
func unmarshalBuiltinNameTable(n int, data []byte) (int, []int, error) {
	// Default identity mapping so indices not listed in the table pass through.
	remap := make([]int, 256)
	for i := range remap {
		remap[i] = i
	}

	var count, read int
	var err error
	count, read, err = bvarint.Int.Unmarshal(data[n:])
	n += read
	if err != nil {
		return n, nil, fmt.Errorf("builtin name table: %w", err)
	}
	// Each entry needs at least an index byte and a name-length byte.
	if count < 0 || count > 256 || count > (len(data)-n)/2 {
		return n, nil, fmt.Errorf("builtin name table: invalid entry count %d", count)
	}

	// Build a name → current runtime-index lookup.
	nameToIdx := make(map[string]int, len(builtinFuncs))
	for idx, fn := range builtinFuncs {
		nameToIdx[fn.Name] = idx
	}

	for i := 0; i < count; i++ {
		var serializedIdx byte
		serializedIdx, read, err = bvarint.Uint8.Unmarshal(data[n:])
		n += read
		if err != nil {
			return n, nil, fmt.Errorf("builtin name table entry %d index: %w", i, err)
		}
		var name string
		name, read, err = bvalues.String.Unmarshal(data[n:])
		n += read
		if err != nil {
			return n, nil, fmt.Errorf("builtin name table entry %d name: %w", i, err)
		}
		runtimeIdx, ok := nameToIdx[name]
		if !ok {
			return n, nil, fmt.Errorf("unknown builtin function: %q", name)
		}
		remap[int(serializedIdx)] = runtimeIdx
	}
	return n, remap, nil
}

// patchBuiltinIndices rewrites all OpGetBuiltin operands in insts using the
// provided remap table (remap[old_index] == new_index).
func patchBuiltinIndices(insts []byte, remap []int) {
	i := 0
	for i < len(insts) {
		op := parser.Opcode(insts[i])
		operands, read, err := parser.ReadOperandsChecked(op, insts[i+1:])
		if err != nil {
			return
		}
		if op == parser.OpGetBuiltin && len(operands) > 0 {
			old := operands[0]
			if old >= 0 && old < len(remap) {
				insts[i+1] = byte(remap[old])
			}
		}
		i += 1 + read
	}
}

// Equals compares two Bytecode instances for equality.
func (b *Bytecode) Equals(other *Bytecode) bool {
	if b == nil || other == nil {
		return b == other
	}
	if !b.FileSet.Equals(other.FileSet) {
		return false
	}
	f1 := FormatInstructions(b.MainFunction.Instructions, 0)
	f2 := FormatInstructions(other.MainFunction.Instructions, 0)
	if len(f1) != len(f2) {
		return false
	}
	for i, l1 := range f1 {
		if l1 != f2[i] {
			return false
		}
	}
	if len(b.Constants) != len(other.Constants) {
		return false
	}
	for i, c := range b.Constants {
		if !c.Equals(other.Constants[i]) {
			return false
		}
	}
	return true
}

// sizeEmbedTable returns the encoded byte size of the embed table.
func sizeEmbedTable(embeds []EmbedFile) int {
	n := bvarint.Int.Size(len(embeds))
	for _, e := range embeds {
		n += bvalues.String.Size(e.Name) + bvarint.Int.Size(e.Size)
	}
	return n
}

// marshalEmbedTable writes the embed table into b starting at offset n.
func marshalEmbedTable(n int, b []byte, embeds []EmbedFile) int {
	n += bvarint.Int.Marshal(len(embeds), b[n:])
	for _, e := range embeds {
		n += bvalues.String.Marshal(e.Name, b[n:])
		n += bvarint.Int.Marshal(e.Size, b[n:])
	}
	return n
}

// unmarshalEmbedTable reads the embed table produced by marshalEmbedTable.
func unmarshalEmbedTable(n int, data []byte) (int, []EmbedFile, error) {
	var count, read int
	var err error
	count, read, err = bvarint.Int.Unmarshal(data[n:])
	n += read
	if err != nil {
		return n, nil, fmt.Errorf("embed table: %w", err)
	}
	// Every entry needs at least one byte for its name length and one for its
	// size, so a larger count cannot be satisfied by the remaining input.
	if count < 0 || count > (len(data)-n)/2 {
		return n, nil, fmt.Errorf("embed table: invalid entry count %d", count)
	}
	embeds := make([]EmbedFile, count)
	for i := range embeds {
		embeds[i].Name, read, err = bvalues.String.Unmarshal(data[n:])
		n += read
		if err != nil {
			return n, nil, fmt.Errorf("embed table entry %d name: %w", i, err)
		}
		embeds[i].Size, read, err = bvarint.Int.Unmarshal(data[n:])
		n += read
		if err != nil {
			return n, nil, fmt.Errorf("embed table entry %d size: %w", i, err)
		}
	}
	return n, embeds, nil
}

// Marshal writes Bytecode data to the writer.
// The encoding begins with a builtin name table that maps the OpGetBuiltin
// indices used in this bytecode to their canonical names.  On Unmarshal the
// names are resolved to the current runtime indices, so compiled bytecode
// remains correct even when new builtins are inserted at arbitrary positions
// in the registration list.
func (b *Bytecode) Marshal() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	// Collect the sorted set of builtin indices referenced by this bytecode.
	indices := b.gatherBuiltinIndices()

	n := 0
	c := make([]byte,
		bytecodeHeaderSize+
			sizeBuiltinNameTable(indices)+
			parser.SizeFileSet(b.FileSet)+SizeOfObject(b.MainFunction)+objectSliceCodec.Size(b.Constants)+
			sizeEmbedTable(b.Embeds))
	copy(c[0:4], BytecodeMagic)
	bscalar.Uint16.Marshal(BytecodeVersion, c[4:6])
	n = bytecodeHeaderSize
	n = marshalBuiltinNameTable(n, c, indices)
	n = parser.MarshalFileSet(n, c, b.FileSet)
	n = MarshalObject(n, c, b.MainFunction)
	n += objectSliceCodec.Marshal(b.Constants, c[n:])
	n = marshalEmbedTable(n, c, b.Embeds)
	if n != len(c) {
		return nil, fmt.Errorf("encoded length mismatch: %d != %d", n, len(c))
	}
	return c, nil
}

// CountObjects returns the number of objects found in Constants.
func (b *Bytecode) CountObjects() int {
	n := 0
	for _, c := range b.Constants {
		n += CountObjects(c)
	}
	return n
}

// FormatInstructions returns human readable string representations of
// compiled instructions.
func (b *Bytecode) FormatInstructions() []string {
	return FormatInstructions(b.MainFunction.Instructions, 0)
}

// FormatConstants returns human readable string representations of
// compiled constants.
func (b *Bytecode) FormatConstants() (output []string) {
	for cidx, cn := range b.Constants {
		switch cn := cn.(type) {
		case *CompiledFunction:
			output = append(output, fmt.Sprintf(
				"[% 3d] (Compiled Function|%p)", cidx, &cn))
			for _, l := range FormatInstructions(cn.Instructions, 0) {
				output = append(output, fmt.Sprintf("     %s", l))
			}
		default:
			output = append(output, fmt.Sprintf("[% 3d] %s (%p)", cidx, cn, &cn))
		}
	}
	return
}

// Unmarshal decodes Bytecode from the given data.
func (b *Bytecode) Unmarshal(data []byte, modules *ModuleMap) (err error) {
	if modules == nil {
		modules = NewModuleMap()
	}

	if len(data) < bytecodeHeaderSize {
		return fmt.Errorf("%w: bytecode too short (%d bytes)", ErrInvalidBytecode, len(data))
	}
	if string(data[0:4]) != BytecodeMagic {
		return fmt.Errorf("%w: bad bytecode magic %q", ErrInvalidBytecode, string(data[0:4]))
	}
	ver, _, err := bscalar.Uint16.Unmarshal(data[4:6])
	if err != nil {
		return fmt.Errorf("%w: bytecode version: %v", ErrInvalidBytecode, err)
	}
	if ver != BytecodeVersion {
		return fmt.Errorf("%w: incompatible bytecode version: got %d, want %d",
			ErrInvalidBytecode, ver, BytecodeVersion)
	}

	n := bytecodeHeaderSize

	// Read the builtin name table and build a remap from serialized indices
	// to current runtime indices.  This decouples on-disk bytecode from the
	// order of addBuiltinFunction calls, so new builtins may be inserted
	// anywhere in the list without corrupting existing compiled files.
	var remap []int
	n, remap, err = unmarshalBuiltinNameTable(n, data)
	if err != nil {
		return err
	}

	n, b.FileSet, err = parser.UnmarshalFileSet(n, data)
	if err != nil {

		return err
	}

	var mainFuncObj Object
	n, mainFuncObj, err = UnmarshalObject(n, data)
	if err != nil {
		return err
	}
	mainFunc, ok := mainFuncObj.(*CompiledFunction)
	if !ok {
		return fmt.Errorf("main function is not a compiled function")
	}
	b.MainFunction = mainFunc

	var read int
	b.Constants, read, err = objectSliceCodec.Unmarshal(data[n:])
	n += read
	if err != nil {
		return err
	}

	// Embed table (mandatory in the current format).
	if n < len(data) {
		_, b.Embeds, err = unmarshalEmbedTable(n, data)
		if err != nil {
			return err
		}
	}

	// Patch OpGetBuiltin operands in all compiled functions using the remap
	// built from the name table.
	patchBuiltinIndices(b.MainFunction.Instructions, remap)
	for _, c := range b.Constants {
		if fn, ok := c.(*CompiledFunction); ok {
			patchBuiltinIndices(fn.Instructions, remap)
		}
	}

	for i, v := range b.Constants {
		fv, err := fixDecodedObject(v, modules)
		if err != nil {
			return err
		}
		b.Constants[i] = fv
	}

	if len(b.Constants) == 0 {
		b.Constants = nil
	}

	if err := VerifyBytecode(b, VerifyOptions{
		GlobalsSize: 1 << 16,
		StackSize:   DefaultConfig.StackSize,
	}); err != nil {
		return err
	}

	return nil
}

// RemoveDuplicates finds and remove the duplicate values in Constants.
// Note this function mutates Bytecode.
func (b *Bytecode) RemoveDuplicates() {
	b.mu.Lock()
	defer b.mu.Unlock()
	var deduped []Object

	indexMap := make(map[int]int) // mapping from old constant index to new index
	fns := make(map[*CompiledFunction]int)
	ints := make(map[int64]int)
	strings := make(map[string]int)
	floats32 := make(map[uint32]int)
	floats64 := make(map[uint64]int)
	chars := make(map[rune]int)
	modules := make(map[string]int)       // for modules
	bytesConsts := make(map[[32]byte]int) // keyed by SHA-256 of content
	mapConsts := make(map[[32]byte]int)   // keyed by canonical content hash

	// Hashing every Bytes constant is wasteful when no duplication is
	// possible. Count them once up front and only hash when there is more
	// than one.
	bytesTotal := 0
	for _, c := range b.Constants {
		if _, ok := c.(*Bytes); ok {
			bytesTotal++
		}
	}

	for curIdx, c := range b.Constants {
		switch c := c.(type) {
		case *CompiledFunction:
			if newIdx, ok := fns[c]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				fns[c] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *Map:
			// Frozen maps with a module name are deduplicated by module
			// name; all others use canonical content hash so multi-file
			// embed directives matching the same files share one constant.
			if c.IsFrozen() && c.moduleName != "" {
				modName := c.moduleName
				if newIdx, ok := modules[modName]; ok {
					indexMap[curIdx] = newIdx
				} else {
					newIdx := len(deduped)
					modules[modName] = newIdx
					indexMap[curIdx] = newIdx
					deduped = append(deduped, c)
				}
			} else {
				h := mapContentHash(c)
				if newIdx, ok := mapConsts[h]; ok {
					indexMap[curIdx] = newIdx
				} else {
					newIdx := len(deduped)
					mapConsts[h] = newIdx
					indexMap[curIdx] = newIdx
					deduped = append(deduped, c)
				}
			}
		case *Int:
			if newIdx, ok := ints[c.Value]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				ints[c.Value] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *String:
			if newIdx, ok := strings[c.Value]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				strings[c.Value] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *Float32:
			if newIdx, ok := floats32[math.Float32bits(c.Value)]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				floats32[math.Float32bits(c.Value)] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *Float64:
			if newIdx, ok := floats64[math.Float64bits(c.Value)]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				floats64[math.Float64bits(c.Value)] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *Char:
			if newIdx, ok := chars[c.Value]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				chars[c.Value] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *Bytes:
			// Deduplicate by SHA-256 of the raw byte content. Two embed
			// directives that read the same file produce identical Bytes
			// constants; sharing a single constant saves memory without any
			// observable difference (Bytes has no mutable IndexSet path).
			// Skip hashing entirely when the pool contains at most one
			// Bytes constant.
			if bytesTotal <= 1 {
				newIdx := len(deduped)
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
				continue
			}
			h := sha256.Sum256(c.Value)
			if newIdx, ok := bytesConsts[h]; ok {
				indexMap[curIdx] = newIdx
			} else {
				newIdx = len(deduped)
				bytesConsts[h] = newIdx
				indexMap[curIdx] = newIdx
				deduped = append(deduped, c)
			}
		case *UserType:
			// User-defined types are introduced once per `type` statement and
			// referenced by pointer identity; always pass through.
			newIdx := len(deduped)
			indexMap[curIdx] = newIdx
			deduped = append(deduped, c)
		default:
			panic(fmt.Errorf("unsupported top-level constant type: %s",
				c.TypeName()))
		}
	}

	// replace with de-duplicated constants
	b.Constants = deduped

	// update CONST instructions with new indexes
	// main function
	updateConstIndexes(b.MainFunction.Instructions, indexMap)
	// other compiled functions in constants
	for _, c := range b.Constants {
		switch c := c.(type) {
		case *CompiledFunction:
			updateConstIndexes(c.Instructions, indexMap)
		}
	}
}

// mapContentHash computes a deterministic SHA-256 hash of a Map's contents
// for use as a deduplication key in RemoveDuplicates. Keys are sorted before
// hashing so that two maps constructed with the same key-value pairs in
// different insertion orders produce the same hash.
func mapContentHash(m *Map) [32]byte {
	m.mu.RLock()
	keys := make([]string, 0, len(m.Value))
	snap := make(map[string]Object, len(m.Value))
	for k, v := range m.Value {
		keys = append(keys, k)
		snap[k] = v
	}
	frozen := m.Frozen
	m.mu.RUnlock()

	sort.Strings(keys)

	h := sha256.New()
	// Include the object kind and mutability so equal contents with different
	// semantics never deduplicate into one constant.
	h.Write([]byte{_map})
	if frozen {
		h.Write([]byte{1})
	} else {
		h.Write([]byte{0})
	}
	h.Write([]byte{0})
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0}) // NUL separator to prevent key boundary ambiguity
		v := snap[k]
		sz := SizeOfObject(v)
		buf := make([]byte, sz)
		MarshalObject(0, buf, v)
		h.Write(buf)
		h.Write([]byte{0}) // NUL separator between entries
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

func fixDecodedObject(
	o Object,
	modules *ModuleMap,
) (Object, error) {
	switch o := o.(type) {
	case *BuiltinFunction:
		for _, bf := range builtinFuncs {
			if bf.Name == o.Name {
				return bf, nil
			}
		}
		return nil, fmt.Errorf("unknown builtin function: %q", o.Name)
	case *Bool:
		if o.IsFalsy() {
			return FalseValue, nil
		}
		return TrueValue, nil
	case *Undefined:
		return UndefinedValue, nil
	case *Array:
		for i, v := range o.Value {
			fv, err := fixDecodedObject(v, modules)
			if err != nil {
				return nil, err
			}
			o.Value[i] = fv
		}
	case *Map:
		// Frozen map with a module name - restore the live module proxy.
		if o.IsFrozen() && o.moduleName != "" {
			if mod := modules.GetBuiltinModule(o.moduleName); mod != nil {
				return mod.AsFrozenMap(o.moduleName), nil
			}
		}
		for k, v := range o.Value {

			fv, err := fixDecodedObject(v, modules)
			if err != nil {
				return nil, err
			}
			o.Value[k] = fv
		}
	}
	return o, nil
}

func updateConstIndexes(insts []byte, indexMap map[int]int) {
	i := 0
	for i < len(insts) {
		op := parser.Opcode(insts[i])
		_, read, err := parser.ReadOperandsChecked(op, insts[i+1:])
		if err != nil {
			panic(fmt.Errorf("%w: %v", ErrInvalidBytecode, err))
		}

		switch op {
		case parser.OpConstant:
			curIdx := int(insts[i+2]) | int(insts[i+1])<<8
			newIdx, ok := indexMap[curIdx]
			if !ok {
				panic(fmt.Errorf("constant index not found: %d", curIdx))
			}
			inst, err := MakeInstructionChecked(op, newIdx)
			if err != nil {
				panic(fmt.Errorf("%w: %v", ErrInvalidBytecode, err))
			}
			copy(insts[i:], inst)
		case parser.OpClosure:
			curIdx := int(insts[i+2]) | int(insts[i+1])<<8
			numFree := int(insts[i+3])
			newIdx, ok := indexMap[curIdx]
			if !ok {
				panic(fmt.Errorf("constant index not found: %d", curIdx))
			}
			inst, err := MakeInstructionChecked(op, newIdx, numFree)
			if err != nil {
				panic(fmt.Errorf("%w: %v", ErrInvalidBytecode, err))
			}
			copy(insts[i:], inst)
		}

		i += 1 + read
	}
}
