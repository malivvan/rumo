package vm

// Event is a diagnostic event emitted by a VM when an Observer is configured.
type Event struct {
	Kind   string
	Detail any
}

// Observer receives optional execution events. Implementations must be
// non-blocking; the VM recovers from observer panics.
type Observer interface {
	Observe(Event)
}

// FrameState is a read-only snapshot of a call frame.
type FrameState struct {
	Function    string
	IP          int
	BasePointer int
}

// VMState is a read-only snapshot of VM execution state.
type VMState struct {
	Stack   []Object
	Globals []Object
	Frames  []FrameState
	SP      int
	IP      int
}

// emit sends an event to the configured observer, if any.
func (v *VM) emit(kind string, detail any) {
	if v == nil || v.config == nil || v.config.Observer == nil {
		return
	}
	defer func() { _ = recover() }()
	v.config.Observer.Observe(Event{Kind: kind, Detail: detail})
}

// State returns a snapshot of the VM's stack, globals, and frames. It is
// intended for debugging at a safe point (e.g. after a step or when the VM is
// paused); concurrent mutation of the VM is not synchronised.
func (v *VM) State() VMState {
	st := VMState{SP: v.sp, IP: v.ip}
	st.Stack = append([]Object(nil), v.stack[:min(v.sp, len(v.stack))]...)
	st.Globals = append([]Object(nil), v.globals...)
	for i := 0; i < v.framesIndex && i < len(v.frames); i++ {
		f := v.frames[i]
		name := ""
		if f != nil && f.fn != nil {
			name = f.fn.ModulePath
		}
		if f != nil {
			st.Frames = append(st.Frames, FrameState{Function: name, IP: f.ip, BasePointer: f.basePointer})
		}
	}
	return st
}
