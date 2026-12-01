//go:build !js || !wasm

package rumo_test

import (
	"testing"

	"github.com/malivvan/rumo"
)

func TestJSModuleAbsentOutsideWasm(t *testing.T) {
	for _, name := range rumo.AllModuleNames() {
		if name == "js" {
			t.Fatal("js module must not be listed outside js/wasm")
		}
	}
	if n := rumo.GetModuleMap("js").Len(); n != 0 {
		t.Fatalf("GetModuleMap(\"js\") has %d modules outside js/wasm", n)
	}
}
