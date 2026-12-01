//go:build js && wasm

package js_test

import (
	"testing"

	"github.com/malivvan/rumo/std/js"
)

func TestAvailableTrueOnWasm(t *testing.T) {
	if !js.Available {
		t.Fatal("js.Available must be true on js/wasm")
	}
}

func TestModuleSurface(t *testing.T) {
	objs := js.Module.Objects()
	for _, name := range []string{
		"global", "value_of", "null", "undefined", "func_of",
		"copy_bytes_to_go", "copy_bytes_to_js", "value_type",
	} {
		if objs[name] == nil {
			t.Errorf("module function %q is missing", name)
		}
	}
}
