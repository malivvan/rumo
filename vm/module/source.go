package module

// SourceModule represents a module defined by source code.
type SourceModule struct {
	export map[string]*Export
	module []byte
}

// Module returns the source code of the module.
func (m *SourceModule) Module() []byte { return m.module }

// Exports returns a snapshot of the export map of the module.
func (m *SourceModule) Exports() map[string]*Export {
	out := make(map[string]*Export, len(m.export))
	for k, v := range m.export {
		out[k] = cloneExport(v)
	}
	return out
}

// NewSource creates a new source module with the given name and data, and registers it in the module map.
func NewSource(module string) *SourceModule {
	m, err := NewSourceChecked(module)
	if err != nil {
		panic(err)
	}
	return m
}

// NewSourceChecked is NewSource with an error instead of a panic.
func NewSourceChecked(module string) (*SourceModule, error) {
	exports, err := ParseExports(module)
	if err != nil {
		return nil, err
	}
	m := &SourceModule{module: []byte(module), export: make(map[string]*Export)}
	for _, export := range exports {
		m.export[export.Name] = export
	}
	return m, nil
}
