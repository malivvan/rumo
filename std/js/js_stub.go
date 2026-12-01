//go:build !js || !wasm

// Package js exposes the browser's JavaScript environment to rumo scripts on
// js/wasm builds. On other targets the module is not registered or available;
// this stub keeps the package buildable everywhere.
package js

// Available reports whether the js module can be used in this build.
const Available = false
