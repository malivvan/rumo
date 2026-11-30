package vm

import "github.com/malivvan/rumo/vm/parser"

// CloneFileSet deep-copies a parser source file set.
func (b *Bytecode) Clone() *Bytecode {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	clone := &Bytecode{
		FileSet:      parser.CloneFileSet(b.FileSet),
		MainFunction: cloneCompiledFunction(b.MainFunction, make(map[Object]Object)),
		Embeds:       append([]EmbedFile(nil), b.Embeds...),
	}
	if b.Constants != nil {
		clone.Constants = make([]Object, len(b.Constants))
		memo := make(map[Object]Object)
		for i, c := range b.Constants {
			clone.Constants[i] = cloneObject(c, memo)
		}
	}
	return clone
}

func cloneCompiledFunction(fn *CompiledFunction, memo map[Object]Object) *CompiledFunction {
	if fn == nil {
		return nil
	}
	if existing, ok := memo[fn]; ok {
		return existing.(*CompiledFunction)
	}
	cp := &CompiledFunction{
		Instructions:  append([]byte(nil), fn.Instructions...),
		NumLocals:     fn.NumLocals,
		NumParameters: fn.NumParameters,
		VarArgs:       fn.VarArgs,
		SourceMap:     make(map[int]parser.Pos, len(fn.SourceMap)),
		Free:          make([]*ObjectPtr, len(fn.Free)),
		ModulePath:    fn.ModulePath,
	}
	memo[fn] = cp
	for k, v := range fn.SourceMap {
		cp.SourceMap[k] = v
	}
	for i, cell := range fn.Free {
		if cell == nil {
			continue
		}
		cp.Free[i] = cloneObject(cell, memo).(*ObjectPtr)
	}
	return cp
}

func cloneObject(o Object, memo map[Object]Object) Object {
	if o == nil {
		return nil
	}
	if existing, ok := memo[o]; ok {
		return existing
	}
	switch v := o.(type) {
	case *CompiledFunction:
		return cloneCompiledFunction(v, memo)
	case *Array:
		v.mu.RLock()
		values := append([]Object(nil), v.Value...)
		frozen := v.Frozen
		v.mu.RUnlock()
		cp := &Array{Value: make([]Object, len(values)), Frozen: frozen}
		memo[o] = cp
		for i, e := range values {
			cp.Value[i] = cloneObject(e, memo)
		}
		return cp
	case *Map:
		v.mu.RLock()
		values := make(map[string]Object, len(v.Value))
		for k, e := range v.Value {
			values[k] = e
		}
		frozen := v.Frozen
		mod := v.moduleName
		v.mu.RUnlock()
		cp := &Map{Value: make(map[string]Object, len(values)), Frozen: frozen, moduleName: mod}
		memo[o] = cp
		for k, e := range values {
			cp.Value[k] = cloneObject(e, memo)
		}
		return cp
	case *StructInstance:
		v.mu.RLock()
		values := make(map[string]Object, len(v.Values))
		for k, e := range v.Values {
			values[k] = e
		}
		frozen := v.Frozen
		v.mu.RUnlock()
		cp := &StructInstance{Type: v.Type, Values: make(map[string]Object, len(values)), Frozen: frozen}
		memo[o] = cp
		for k, e := range values {
			cp.Values[k] = cloneObject(e, memo)
		}
		return cp
	case *ObjectPtr:
		cp := &ObjectPtr{}
		memo[o] = cp
		if v.Value != nil {
			val := cloneObject(*v.Value, memo)
			cp.Value = &val
		}
		return cp
	case *Error:
		cp := &Error{}
		memo[o] = cp
		cp.Value = cloneObject(v.Value, memo)
		return cp
	case *RangeObject:
		cp := *v
		memo[o] = &cp
		return &cp
	case *UserType:
		cp := *v
		cp.Fields = append([]string(nil), v.Fields...)
		cp.FieldTypes = append([]string(nil), v.FieldTypes...)
		cp.Params = append([]string(nil), v.Params...)
		cp.ParamTypes = append([]string(nil), v.ParamTypes...)
		memo[o] = &cp
		return &cp
	case *Bytes:
		cp := &Bytes{Value: append([]byte(nil), v.Value...)}
		memo[o] = cp
		return cp
	default:
		cp := o.Copy()
		if cp == nil {
			return o
		}
		memo[o] = cp
		return cp
	}
}
