//go:build js && wasm

package rumo_test

import (
	"testing"

	"github.com/malivvan/rumo"
)

func TestJSModulePresentOnWasm(t *testing.T) {
	found := false
	for _, name := range rumo.AllModuleNames() {
		if name == "js" {
			found = true
		}
	}
	if !found {
		t.Fatal("js module should be listed on js/wasm")
	}
	if rumo.GetModuleMap("js").Get("js") == nil {
		t.Fatal("js module missing from GetModuleMap on js/wasm")
	}
}
