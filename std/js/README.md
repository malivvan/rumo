---
title: Standard Library - js
---

## Import

```golang
js := import("js")
```

## Functions

- `global() => js-value`: returns the JavaScript global object (globalThis)
- `value_of(v object) => js-value`: converts a rumo value to a JavaScript value
- `null() => js-value`: returns the JavaScript null value
- `undefined() => js-value`: returns the JavaScript undefined value
- `func_of(fn func) => js-value`: wraps a rumo function as a JavaScript callback; call release() when done
- `copy_bytes_to_go(v js-value) => bytes`: copies a JavaScript Uint8Array into bytes
- `copy_bytes_to_js(b bytes) => js-value`: creates a JavaScript Uint8Array from bytes
- `value_type(v js-value) => string`: returns the JavaScript type name of a value
