//go:build js && wasm

package rumo

import "github.com/malivvan/rumo/std/js"

// The js module is wasm-only, so it is registered here instead of in the
// generated stdlib.go. This keeps AllModuleNames/GetModuleMap free of the
// module on every other target, where import("js") is an unknown module.
func init() {
	BuiltinModules["js"] = js.Module
}
