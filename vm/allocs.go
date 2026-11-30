package vm

// CountAllocs returns a conservative count of the object allocations reachable
// from o. It is used to charge aggregate values returned by builtins against
// MaxAllocs. Cycles are counted once.
func CountAllocs(o Object) int64 {
	seen := make(map[Object]bool)
	var count func(Object) int64
	count = func(o Object) int64 {
		if o == nil {
			return 1
		}
		if seen[o] {
			return 0
		}
		seen[o] = true

		n := int64(1)
		switch v := o.(type) {
		case *Array:
			v.mu.RLock()
			values := append([]Object(nil), v.Value...)
			v.mu.RUnlock()
			for _, e := range values {
				n += count(e)
			}
		case *Map:
			v.mu.RLock()
			values := make([]Object, 0, len(v.Value))
			for _, e := range v.Value {
				values = append(values, e)
			}
			v.mu.RUnlock()
			for _, e := range values {
				n += count(e)
			}
		case *StructInstance:
			v.mu.RLock()
			values := make([]Object, 0, len(v.Values))
			for _, e := range v.Values {
				values = append(values, e)
			}
			v.mu.RUnlock()
			for _, e := range values {
				n += count(e)
			}
		case *Error:
			n += count(v.Value)
		case *ObjectPtr:
			if v.Value != nil {
				n += count(*v.Value)
			}
		}
		return n
	}
	return count(o)
}

// AggregateCost returns the top-level allocation cost of an aggregate without
// walking its elements. It is used for cheap per-builtin-call accounting.
func AggregateCost(o Object) int64 {
	if o == nil {
		return 1
	}
	switch v := o.(type) {
	case *Array:
		v.mu.RLock()
		n := int64(len(v.Value))
		v.mu.RUnlock()
		return 1 + n
	case *Map:
		v.mu.RLock()
		n := int64(len(v.Value))
		v.mu.RUnlock()
		return 1 + n
	case *StructInstance:
		v.mu.RLock()
		n := int64(len(v.Values))
		v.mu.RUnlock()
		return 1 + n
	case *Bytes:
		return 1
	default:
		return 1
	}
}
