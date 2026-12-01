//go:build !js || !wasm

package js_test

import (
	"testing"

	"github.com/malivvan/rumo/std/js"
)

func TestAvailableFalseOnHost(t *testing.T) {
	if js.Available {
		t.Fatal("js.Available must be false outside js/wasm")
	}
}
